package session

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const (
	ternHello       = `q;{"q":"hello","v":[1],"app":"omp","features":["edit","undo","send","live-audio"],"ver":"19.8.6"}`
	ternOpenCommand = `o;{"id":"s:1","mode":"inline","title":"omp","role":"omp.session"}`
	ternOpenFrame   = `f;{"sf":"s:1","s":1,"ops":[["add","main","s:1",null,{"id":"main","k":"col"}],["add","dock","s:1",null,{"id":"dock","k":"col"}],["add","layer","s:1",null,{"id":"layer","k":"col"}],["add","ed","dock",null,{"id":"ed","k":"editor","p":{"text":"A🍊中"}}],["focus","ed"]]}`
)

type ternPeer struct {
	*surfaceHost
	grid      bytes.Buffer
	replies   []string
	published [][]surfaceMessage
}

func newTernPeer() *ternPeer {
	return &ternPeer{surfaceHost: newSurfaceHost(113, "omp")}
}

func (p *ternPeer) publish(batch []surfaceMessage) {
	p.published = append(p.published, batch)
}

func (p *ternPeer) read(data []byte) {
	p.feed(data, func(b []byte) { p.grid.Write(b) }, func(b []byte) { p.replies = append(p.replies, string(b)) }, p.publish)
}

func (p *ternPeer) send(messages ...string) {
	for _, message := range messages {
		p.read([]byte("\x1b_tsp;" + message + "\x1b\\"))
	}
}

func (p *ternPeer) event(t *testing.T, rev uint64, body string, want bool) {
	t.Helper()
	data, ok := p.validate(json.RawMessage(body), rev)
	if ok != want {
		t.Fatalf("event %s accepted=%v, want %v", body, ok, want)
	}
	if !ok {
		if len(data) != 0 {
			t.Fatal("rejected event wrote bytes")
		}
		return
	}
	var event map[string]any
	if err := json.Unmarshal([]byte(body), &event); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, surfaceAPC('e', event)) {
		t.Fatalf("event not a single APC: %q", data)
	}
}

func TestTernScannerKeepsGridAndProbeOrder(t *testing.T) {
	grid := "中文\x1b[31mred\x1b[0m\x1b_Ga=T;abcd\x1b\\\x1b]7501;state=idle\a" +
		"\x1bP\x1b_tsp;" + ternHello + "\x1b\\\x1b]2;\x1b_tsp;" + ternHello + "\a\x1b_tsz\x1b\\"
	data := grid + "\x1b_tsp;" + ternHello + "\x1b\\\x1b[c"
	for _, step := range []int{1, 2, 7, len(data)} {
		h := newSurfaceHost(113, "omp")
		var out bytes.Buffer
		var reply []byte
		for block := range slices.Chunk([]byte(data), step) {
			h.feed(block, func(b []byte) { out.Write(b) }, func(b []byte) {
				if out.String() != grid || reply != nil {
					t.Fatal("hello outside probe/DA1 boundary")
				}
				reply = b
			}, func([]surfaceMessage) { t.Fatal("probe published as document") })
		}
		if out.String() != grid+"\x1b[c" || !bytes.HasPrefix(reply, []byte("\x1b_tsp;r;")) || !bytes.Contains(reply, []byte(`"cols":113`)) || !bytes.Contains(reply, []byte(`"credits":2`)) {
			t.Fatalf("step %d: grid %q reply %q", step, out.String(), reply)
		}
	}
}

func TestTernNegotiatesDockAndTray(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello)
	if len(p.replies) != 1 {
		t.Fatalf("hello replies: %q", p.replies)
	}
	var hello struct {
		Features []string `json:"features"`
	}
	body := strings.TrimSuffix(strings.TrimPrefix(p.replies[0], "\x1b_tsp;r;"), "\x1b\\")
	if err := json.Unmarshal([]byte(body), &hello); err != nil {
		t.Fatal(err)
	}
	for _, feature := range []string{"dock", "tray", "jobs"} {
		if !slices.Contains(hello.Features, feature) {
			t.Fatalf("missing %s in hello: %v", feature, hello.Features)
		}
	}
}

func TestTernChunksAndResynchronization(t *testing.T) {
	p := newTernPeer()
	p.send(`q;{"q":"hello","app":"other","v":[1]}`, `q;{"q":"hello","app":"omp","v":[2]}`, ternOpenCommand)
	if len(p.replies) != 0 || len(p.snapshot()) != 0 {
		t.Fatal("accepted unnegotiated document")
	}
	p.send(ternHello)
	open := `{"id":"s:1","title":"中文;x=y;Ü"}`
	split := strings.Index(open, "中") + 1
	p.send("o;unused=a;c=1;m=1;" + open[:split])
	p.read([]byte("\x1b_tsp;o;c=1;" + open[split:] + "\a"))
	if len(p.snapshot()) != 1 || !bytes.Contains(p.snapshot()[0].Body, []byte("中文;x=y;Ü")) {
		t.Fatal("split UTF-8 or parameter-shaped title corrupted")
	}
	p.send("f;c=x;m=1;{", ternOpenFrame, "z;garbage")
	if len(p.replies) != 2 || !strings.Contains(p.replies[1], "interrupted") || len(p.snapshot()) != 2 {
		t.Fatal("chunk interruption lost next frame")
	}
	p.send("f;" + strings.Repeat("x", 262145))
	const after = "\x1b_G;ok\x1b\\\x1b[32mready"
	p.read([]byte(after))
	if p.grid.String() != after || len(p.replies) != 3 || len(p.snapshot()) != 2 {
		t.Fatal("oversize APC corrupted grid or document")
	}
	chunk := "f;c=big;m=1;" + strings.Repeat("x", 65536)
	for range 65 {
		p.send(chunk)
	}
	p.send("f;c=big;{}", `f;{"sf":"s:1","s":2,"ops":[["text","ed","append","done"]]}`)
	if len(p.replies) != 4 || !bytes.Contains(p.snapshot()[1].Body, []byte("中done")) {
		t.Fatal("joined limit did not discard exactly one sequence")
	}
}

func TestTernLiveThinkingRateSurvivesReplay(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[
		["add","head","main",null,{"id":"head","k":"row","c":[
			{"id":"thought","k":"text","p":{"text":"Thinking…"}},
			{"id":"rate","k":"rate","p":{"value":1.2,"unit":"tok/s"}}]}],
		["set","rate",{"value":32.8}]]}`)
	body := string(p.snapshot()[1].Body)
	if !strings.Contains(body, "Thinking…") || !strings.Contains(body, `"value":32.8`) || !strings.Contains(body, "tok/s") {
		t.Fatalf("live thinking row or latest throughput lost on reattach: %s", body)
	}
}

func TestTernAtomicSubtreesAndPartialFrames(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[
		["add","a","main",null,{"id":"a","k":"row","c":[{"id":"b","k":"md"},{"id":"ed","k":"text"}]}],
		["add","a","main",null,{"id":"a","k":"row","c":[{"id":"b","k":"md"}]}],
		["move","a","b",null], ["move","main","a",null],
		["splice","ed",2,0,"BAD"], ["splice","ed",1,1,"BAD"], ["splice","ed",1,2,"ok"],
		["add","x","main",null,{"id":"x","k":"unknown"}], ["text","b","append","first"],
		["set","b",{"hidden":true}], ["set","b",{"hidden":null}], ["settle","a"],
		["move","b","main","a"], ["del","a"], ["text","b","append"," last"], ["suspend"]]}`)
	if len(p.replies) != 7 || p.revision != 3 || len(p.published) != 3 {
		t.Fatalf("expected 6 rejected ops and one publication: %v", p.replies)
	}
	for i, op := range []int{0, 2, 3, 4, 5, 7} {
		if !strings.Contains(p.replies[i+1], fmt.Sprintf(`"op":%d,`, op)) {
			t.Errorf("wrong error index: %s", p.replies[i+1])
		}
	}
	delta := string(p.published[2][0].Body)
	if strings.Contains(delta, "BAD") || strings.Contains(delta, `"unknown"`) || strings.Contains(delta, "first last") {
		t.Fatalf("rejected ops or post-mutation add leaked into delta: %s", delta)
	}
	snapshot := p.snapshot()
	body := string(snapshot[1].Body)
	for _, want := range []string{"Aok中", "first last", `["focus","ed"]`, `["suspend"]`, `"s":2`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s from %s", want, body)
		}
	}
	if strings.Contains(body, "hidden") || strings.Contains(body, `"id":"a"`) {
		t.Fatal("deleted values in snapshot")
	}
	q := newTernPeer()
	q.send(ternHello)
	for _, m := range snapshot {
		q.send(m.Verb + ";" + string(m.Body))
	}
	if len(q.replies) != 1 || !bytes.Equal(q.snapshot()[1].Body, snapshot[1].Body) {
		t.Fatal("snapshot failed to rebuild the same document")
	}
}

func TestTernDocumentLimitsAreTransactional(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame)
	subtree := `{"id":"leaf","k":"text"}`
	for i := range 64 {
		subtree = fmt.Sprintf(`{"id":"r%d","k":"col","c":[%s]}`, i, subtree)
	}
	p.send(`f;{"sf":"s:1","s":2,"ops":[["add","r63","main",null,` + subtree + `]]}`)
	if len(p.replies) != 2 || bytes.Contains(p.snapshot()[1].Body, []byte("leaf")) {
		t.Fatal("partial subtree survived depth rejection")
	}
	fragment := strings.Repeat("z", 65536)
	for i := range 64 {
		p.send(fmt.Sprintf(`f;{"sf":"s:1","s":%d,"ops":[["text","ed","append","%s"]]}`, i+3, fragment))
	}
	p.send(`f;{"sf":"s:1","s":67,"ops":[["text","ed","append","end"]]}`)
	if len(p.replies) != 3 || !bytes.Contains(p.snapshot()[1].Body, []byte("zend")) {
		t.Fatal("document limit failed to preserve valid text and remaining capacity")
	}
}
