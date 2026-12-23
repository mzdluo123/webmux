package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

func TestTernBlobChunksAndQuery(t *testing.T) {
	p := newTernPeer()
	data := []byte("sample bytes")
	id := fmt.Sprintf("%x", sha256.Sum256(data))
	encoded := base64.StdEncoding.EncodeToString(data)
	p.send(ternHello, "b;mime=image/png;id=ignored;c=x;m=1;"+encoded[:5], "b;c=x;"+encoded[5:], `q;{"q":"blobs","ids":["ignored","`+id+`"]}`)
	if len(p.replies) != 2 || !strings.Contains(p.replies[1], `"have":["`+id+`"]`) {
		t.Fatalf("blob query %v", p.replies)
	}
	snapshot := p.snapshot()
	if len(snapshot) != 1 || snapshot[0].Verb != "b" || !bytes.Contains(snapshot[0].Body, []byte("data:image/png;base64,"+encoded)) {
		t.Fatalf("blob replay: %v", snapshot)
	}
	p.send("b;"+encoded, "b;not+valid!", "b;YX==", "b;YQ==YQ==", "b;YQ==\n")
	if len(p.replies) != 6 || p.revision != 1 {
		t.Fatalf("invalid blobs or duplicate published: %v", p.replies)
	}
	p.read([]byte("\x1bc"))
	p.send(ternHello, `q;{"q":"blobs","ids":["`+id+`"]}`)
	if !strings.Contains(p.replies[len(p.replies)-1], `"have":[]`) {
		t.Fatal("blob survived reset")
	}
}

func TestTernDataActionsAreScoped(t *testing.T) {
	p := newTernPeer()
	p.send(ternHello, ternOpenCommand, `f;{"sf":"s:1","s":1,"ops":[["add","main","s:1",null,{"id":"main","k":"col","c":[
	{"id":"tab","k":"table","p":{"multi":true,"selectable":true,"bar":[{"act":"archive"}],"cols":[{"id":"name","sortable":true}],"rows":[{"id":"a","cells":{"name":{"button":{"act":"go"}}}},{"id":"b","disabled":true}]}},
	{"id":"tree","k":"tree","p":{"nodes":[{"id":"branch","children":[{"id":"leaf"}]}]}},
	{"id":"file","k":"attachment","p":{"actions":[{"act":"download"}]}},
	{"id":"doc","k":"doc","p":{"edit":true,"comment":true,"text":"🍊test","comments":[{"id":"note"}]}},
	{"id":"form","k":"el","p":{"tag":"form"},"c":[{"id":"cb","k":"el","p":{"tag":"input","type":"checkbox","name":"show"}},{"id":"nested","k":"el","p":{"tag":"form"},"c":[{"id":"inner","k":"el","p":{"tag":"input","name":"other","type":"radio"}}]},{"id":"btn","k":"button"}]},
	{"id":"pic","k":"image","p":{"actions":{"click":"annotate"}}}]}]]}`)
	for _, pair := range []struct{ body, from, to string }{
		{`"id":"tab","ev":"select","item":"a"`, `"a"`, `"b"`},
		{`"id":"tab","ev":"action","act":"archive","value":["a"]`, `["a"]`, `["a","a"]`},
		{`"id":"tab","ev":"action","act":"go","item":"a"`, `"go"`, `"archive"`},
		{`"id":"tab","ev":"action","act":"sort","value":{"col":"name","dir":"asc"}`, `"name"`, `"other"`},
		{`"id":"tree","ev":"toggle","key":"branch","collapsed":true`, `branch`, `leaf`},
		{`"id":"file","ev":"action","act":"download"`, `download`, `remove`},
		{`"id":"doc","ev":"comment","at":2,"quote":"test","note":"check"`, `at":2`, `at":1`},
		{`"id":"doc","ev":"uncomment","comment":"note"`, `note`, `missing`},
		{`"id":"doc","ev":"change","text":"revision"`, `text`, `value`},
		{`"id":"btn","ev":"action","act":"click","values":{"show":true}`, `show`, `other`},
		{`"id":"cb","ev":"change","checked":true,"name":"show","value":"on","values":{"show":true}`, `"on"`, `"no"`},
		{`"id":"pic","ev":"change","value":{"mime":"image/png","w":1,"h":1,"data":"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="}`, `"w":1`, `"w":3`},
	} {
		event := `{"sf":"s:1",` + pair.body + `}`
		p.event(t, p.revision, event, true)
		p.event(t, p.revision, strings.Replace(event, pair.from, pair.to, 1), false)
	}
}
