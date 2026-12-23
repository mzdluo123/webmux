package session

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestTernAdoptRetainsOnlyTranscript(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame,
		`f;{"sf":"s:1","s":2,"ops":[["add","message","main",null,{"id":"message","k":"md","p":{"text":"original"}}],["settle","message"]]}`,
		`s;{"name":"first","css":".note{color:red}"}`,
		`o;{"id":"new"}`, `o;{"id":"cover","mode":"screen"}`,
		`o;{"id":"s:1","mode":"screen","adopt":true,"font":"sans"}`)
	snapshot := p.snapshot()
	if len(snapshot) != 3 || snapshot[1].Verb != "s" || !bytes.Contains(snapshot[0].Body, []byte(`"font":"sans"`)) || !bytes.Contains(snapshot[0].Body, []byte(`"role":"omp.session"`)) {
		t.Fatalf("incorrectly restored options or sheets: %v", snapshot)
	}
	body := string(snapshot[2].Body)
	if strings.Contains(body, "dock") || strings.Contains(body, "layer") || !strings.Contains(body, `["settle","message"]`) || !strings.Contains(body, `"acked":true`) {
		t.Fatalf("restored transient state or lost settle: %s", body)
	}
	p.send(`f;{"sf":"s:1","s":3,"ops":[["text","message","append"," plus"],["scroll","message","page-down"],["scroll","message","sideways"]]}`)
	if len(p.replies) != 2 || !strings.Contains(p.replies[1], `"op":2`) || !bytes.Contains(p.published[len(p.published)-1][0].Body, []byte("page-down")) {
		t.Fatalf("scroll validation: %v", p.replies)
	}
	body = string(p.snapshot()[2].Body)
	if strings.Contains(body, "settle") || strings.Contains(body, "scroll") || !strings.Contains(body, "original plus") {
		t.Fatalf("settled text did not wake or scroll replayed: %s", body)
	}
	p.send(`o;{"id":"missing","adopt":true}`, `o;{"id":"missing","adopt":true,"listen":false}`)
	if len(p.replies) != 3 || !strings.Contains(p.replies[2], `"ev":"gone"`) || !strings.Contains(p.replies[2], `"ids":["missing"]`) {
		t.Fatalf("missing adoption: %q", p.replies)
	}
}

func TestTernSettleEvictsOnlyUntouchedBlocks(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[
		["add","first","main",null,{"id":"first","k":"col","c":[{"id":"text","k":"md"}]}],
		["add","old","main",null,{"id":"old","k":"md","p":{"text":"previous text"}}],
		["settle","first"],["settle","old"],["text","text","append","recent"]]}`)
	d := p.visible()
	d.size = tspMessageLimit
	p.send(`f;{"sf":"s:1","s":3,"ops":[["text","ed","append","a"],["text","text","append"," edit"]]}`)
	delta := string(p.published[len(p.published)-1][0].Body)
	if len(p.replies) != 2 || !strings.Contains(p.replies[1], `"ids":["old"]`) || !strings.Contains(delta, `["del","old"]`) || d.index["old"] != nil || d.index["text"].Props["text"] != "recent edit" {
		t.Fatalf("settle eviction: %v %s", p.replies, delta)
	}
}

func TestTernFlowHistoryPromptAndReset(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello)
	for i := range 35 {
		p.send(`o;{"id":"output","mode":"flow","listen":false}`, fmt.Sprintf(`f;{"sf":"output","s":1,"ops":[["add","main","output",null,{"id":"main","k":"text","p":{"text":"line %d"}}]]}`, i))
	}
	p.send(ternOpenCommand, ternOpenFrame)
	p.read([]byte("\x1b]133;A\a"))
	snapshot := p.snapshot()
	if len(snapshot) != 33*3 || !bytes.Contains(snapshot[1].Body, []byte(`"line 2"`)) || !bytes.Contains(snapshot[len(snapshot)-2].Body, []byte(`"line 34"`)) || snapshot[len(snapshot)-1].Verb != "x" || len(p.replies) != 1 {
		t.Fatalf("lost or unbounded output: %d messages, replies %v", len(snapshot), p.replies)
	}
	p.read([]byte("\x1bc"))
	if len(p.snapshot()) != 0 || len(p.published[len(p.published)-1]) != 0 {
		t.Fatal("reset kept command output")
	}
}

func TestTernStylesReplaceInPlaceAndRejectOverflow(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, `s;{"name":"a","css":"old"}`, `s;{"sf":"s:1","name":"b","css":"second"}`, `s;{"name":"a","css":"new"}`, `s;{"name":"bad name","css":"bad"}`, `s;{"name":"b","css":42}`)
	part := strings.Repeat("x", 128<<10)
	p.send(`s;c=1;m=1;{"name":"a","css":"`+part, `s;c=1;`+part+`"}`)
	got := p.snapshot()
	if len(p.replies) != 4 || len(got) != 3 || !bytes.Contains(got[1].Body, []byte(`"new"`)) || !bytes.Contains(got[2].Body, []byte(`"second"`)) {
		t.Fatalf("invalid sheet mutation: %v %v", p.replies, got)
	}
	p.send(`s;{"name":"b","css":null}`, `s;{"name":"a"}`)
	if len(p.snapshot()) != 1 {
		t.Fatal("removed sheets replayed")
	}
}
