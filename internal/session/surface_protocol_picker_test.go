package session

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestTernPickerRange(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[["add","pick","layer",null,{"id":"pick","k":"picker","p":{
		"items":[{"id":"a"},{"id":"b"}],"order":["a","b"],"window":{"at":4,"size":10}
	}}]]}`)
	check := func(fields string, want bool) {
		t.Helper()
		p.event(t, p.revision, `{"sf":"s:1","id":"pick","ev":"range",`+fields+`}`, want)
	}
	check(`"from":0,"to":5`, true)
	check(`"from":5,"to":10`, true)
	check(`"from":6,"to":7`, true)
	for _, fields := range []string{
		`"from":4,"to":6`, `"from":-1,"to":1`, `"from":0,"to":11`, `"from":0,"to":0`,
		`"from":2,"to":1`, `"from":0.5,"to":1`, `"from":0,"to":1.5`, `"to":1`,
		`"from":0,"to":1,"item":"a"`,
	} {
		check(fields, false)
	}
	for i, patch := range []string{
		`{"layout":"tiles"}`, `{"layout":"rows","flow":"up"}`,
		`{"flow":null,"window":{"at":4,"size":5}}`,
		`{"window":{"at":0,"size":1048577}}`, `{"window":null}`,
	} {
		p.send(fmt.Sprintf(`f;{"sf":"s:1","s":%d,"ops":[["set","pick",%s]]}`, i+3, patch))
		check(`"from":0,"to":3`, false)
	}
}

func TestTernPickerItemAndScopeGuards(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[["add","pick","layer",null,{"id":"pick","k":"picker","p":{
		"items":[{"id":"online"},{"id":"offline","disabled":"Not running"},{"id":"locked","disabled":true},{"id":"private","hidden":true},{"id":"other"}],
		"order":[{"group":"other","label":"Other"},"online","offline","locked","private","unknown"],
		"scopeStyle":"rail","scope":"provider:a","scopes":[{"id":"provider:a"},{"id":"provider:b","disabled":"Locked"},{"id":"provider:c","hidden":true}],
		"actions":[{"id":"assign","disabled":"Locked"},{"id":"close","hidden":true}],
		"strip":{"items":[{"id":"role:1"},{"id":"role:2","disabled":true}]},
		"level":{"steps":[{"id":"medium"},{"id":"high","hidden":true}]}
	}}]]}`)
	for _, item := range []string{"online", "offline", "locked", "private", "other", "unknown"} {
		for _, ev := range []string{"select", "activate"} {
			want := item == "online" || ev == "select" && (item == "offline" || item == "locked")
			p.event(t, p.revision, fmt.Sprintf(`{"sf":"s:1","id":"pick","ev":%q,"item":%q}`, ev, item), want)
		}
	}
	action := func(act, value string, want bool) {
		t.Helper()
		p.event(t, p.revision, fmt.Sprintf(`{"ev":"action","sf":"s:1","id":"pick","act":%q,"value":%q}`, act, value), want)
	}
	action("scope", "provider:a", true)
	action("scope", "all", true)
	for _, id := range []string{"provider:b", "provider:c", "provider:d"} {
		action("scope", id, false)
	}
	action("level", "medium", true)
	action("level", "high", false)
	action("strip", "role:1", true)
	action("strip", "role:2", false)
	p.event(t, p.revision, `{"ev":"action","sf":"s:1","id":"pick","act":"assign"}`, false)
	p.event(t, p.revision, `{"ev":"action","sf":"s:1","id":"pick","act":"close"}`, false)
	p.send(`f;{"sf":"s:1","s":3,"ops":[["set","pick",{"scopes":[{"id":"all","hidden":true},{"id":"a"}],"level":{"disabled":"Unavailable","steps":[{"id":"medium"}]}}]]}`)
	action("scope", "all", false)
	action("level", "medium", false)
	p.send(`f;{"sf":"s:1","s":4,"ops":[["set","pick",{"scopes":[]}]]}`)
	action("scope", "all", false)
}

func TestTernPickerScatterSelection(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[["add","pick","layer",null,{"id":"pick","k":"picker","p":{"items":[{"id":"model"}]},"c":[{"id":"pick/frontier","k":"chart","p":{
		"kind":"scatter","xLog":true,"actions":{"click":"run"},"points":[
		{"id":"dot","x":1,"y":0},{"id":"hidden","x":1,"y":1,"hidden":true},{"id":"locked","x":2,"y":2,"disabled":true},
		{"id":"zero","x":0,"y":1},{"id":"bad","x":1,"y":"2"},{"label":"label","x":1,"y":1}]
	}}]}]]}`)
	if !strings.Contains(p.replies[0], `"chart"`) {
		t.Fatal("scatter capability not negotiated")
	}
	const selectDot = `{"ev":"select","sf":"s:1","id":"pick/frontier","item":"dot"}`
	p.event(t, p.revision, selectDot, true)
	for _, item := range []string{"model", "hidden", "locked", "zero", "bad", "label", "pick/frontier"} {
		p.event(t, p.revision, strings.Replace(selectDot, `"dot"`, `"`+item+`"`, 1), false)
	}
	p.event(t, p.revision, strings.Replace(selectDot, "select", "activate", 1), false)
	p.event(t, p.revision, `{"ev":"action","sf":"s:1","id":"pick/frontier","act":"run"}`, false)
	p.event(t, p.revision, `{"ev":"select","sf":"s:1","id":"pick/frontier","item":"dot","value":"extra"}`, false)
	rev := p.revision
	p.send(`f;{"sf":"s:1","s":3,"ops":[["set","pick",{"preview":"none"}]]}`)
	p.event(t, p.revision, selectDot, false)
	p.send(`f;{"sf":"s:1","s":4,"ops":[["set","pick",{"preview":"side","disabled":true}]]}`)
	p.event(t, p.revision, selectDot, false)
	p.send(`f;{"sf":"s:1","s":5,"ops":[["set","pick",{"disabled":null}],["set","pick/frontier",{"points":[{"id":"next","x":2,"y":3}]}]]}`)
	p.event(t, rev, selectDot, false)
	p.event(t, p.revision, selectDot, false)
	p.event(t, p.revision, strings.Replace(selectDot, "dot", "next", 1), true)
}

func TestTernPickerCatalogReplay(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[["add","pick","layer",null,{"id":"pick","k":"picker","p":{"items":[{"id":"a"},{"id":"b"}],"itemsAdd":[{"id":"c"}],"itemsDel":["b"]}}]]}`)
	const activate = `{"ev":"activate","sf":"s:1","id":"pick","item":"a"}`
	first := p.revision
	p.event(t, first, activate, true)
	p.event(t, first, strings.Replace(activate, `"a"`, `"b"`, 1), false)
	p.event(t, first, strings.Replace(activate, `"a"`, `"c"`, 1), true)
	p.send(`f;{"sf":"s:1","s":3,"ops":[["set","pick",{"itemsAdd":[{"id":"a","disabled":true}],"itemsDel":["c"]}]]}`)
	p.event(t, p.revision, activate, false)
	p.send(`f;{"sf":"s:1","s":4,"ops":[["set","pick",{"itemsAdd":[{"id":"a"},{"id":"b"}],"itemsDel":["c"]}],["set","pick",{"selected":"a"}]]}`)
	p.event(t, first, activate, false)
	p.event(t, p.revision, activate, true)
	if !bytes.Contains(p.published[len(p.published)-1][0].Body, []byte(`"itemsAdd"`)) {
		t.Fatal("live delta lost the catalog update")
	}
	snapshot := p.snapshot()
	if !bytes.Contains(snapshot[1].Body, []byte(`"items":[{"id":"a"},{"id":"b"}]`)) || bytes.Contains(snapshot[1].Body, []byte(`"itemsAdd"`)) || bytes.Contains(snapshot[1].Body, []byte(`"itemsDel"`)) {
		t.Fatalf("replay contains stale rows or patches: %s", snapshot[1].Body)
	}
	// A lagging viewer reattaches from the snapshot, then sees the same deltas.
	r := newTernPeer()
	r.send(ternHello, "o;"+string(snapshot[0].Body), "f;"+string(snapshot[1].Body))
	for _, peer := range []*ternPeer{p, r} {
		peer.event(t, peer.revision, activate, true)
		peer.send(`f;{"sf":"s:1","s":5,"ops":[["set","pick",{"items":[{"id":"d"}],"itemsAdd":null,"itemsDel":null}],["set","pick",{"itemsAdd":[{"id":"e"}],"itemsDel":["d"]}]]}`)
		peer.event(t, peer.revision, activate, false)
		peer.event(t, peer.revision, strings.Replace(activate, `"a"`, `"e"`, 1), true)
	}
	if !bytes.Equal(p.snapshot()[1].Body, r.snapshot()[1].Body) || p.visible().size != r.visible().size {
		t.Fatal("replay diverged from uninterrupted picker")
	}
}

func TestTernPickerCatalogLimit(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, ternOpenFrame, `f;{"sf":"s:1","s":2,"ops":[["add","pick","layer",null,{"id":"pick","k":"picker","p":{"items":[{"id":"old"}]}}]]}`)
	d := p.visible()
	// Reserve the remaining budget without generating a multi-megabyte frame.
	d.size = tspMessageLimit
	p.send(`f;{"sf":"s:1","s":3,"ops":[["set","pick",{"itemsAdd":[{"id":"new","label":"too big"}],"itemsDel":["old"],"hidden":true}]]}`)
	if len(p.replies) != 2 || !strings.Contains(p.replies[1], "document limit") {
		t.Fatal("over-budget picker was not rejected")
	}
	p.event(t, p.revision, `{"ev":"activate","sf":"s:1","id":"pick","item":"old"}`, true)
	p.event(t, p.revision, `{"ev":"activate","sf":"s:1","id":"pick","item":"new"}`, false)
	p.send(`f;{"sf":"s:1","s":4,"ops":[["set","pick",{"itemsDel":["old"]}],["set","pick",{"itemsAdd":[{"id":"new"}]}]]}`)
	p.event(t, p.revision, `{"ev":"activate","sf":"s:1","id":"pick","item":"new"}`, true)
	if d.size != tspMessageLimit {
		t.Fatal("delete and re-add leaked catalog budget")
	}
}
