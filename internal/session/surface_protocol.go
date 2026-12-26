package session

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/rainchan/webmux/internal/contract"
)

var surfaceKinds = []string{
	"col", "row", "text", "rows", "ansi", "md", "code", "diff", "card", "section",
	"rule", "spacer", "badge", "kbd", "icon", "spinner", "shimmer", "elapsed", "progress",
	"list", "item", "tabs", "menu", "editor", "input", "button", "status", "seg", "overlay", "toast",
	"picker", "tool", "checklist", "agent", "effort", "image", "meter",
	"shell", "kv", "prefs", "rate", "chart",
	"math", "media", "web", "attachment", "table", "tree", "json", "buttons", "doc", "el",
}

const (
	surfaceFlow = iota
	surfaceInline
	surfaceScreen
	surfaceAlternate
	surfaceSlots
)

// A host lives on exactly one run. The reader, replay and event writer share
// the session lock; a revision names the state after a complete publication.
type surfaceHost struct {
	surfaceBlobs
	transcripts []*surfaceDocument
	output      []*surfaceDocument
	app         string
	cols        uint16
	revision    uint64
	scan        surfaceScanner
	negotiated  bool
	edit        bool // the program applies native edit events
	quiet       bool
	alternate   bool
	docs        [surfaceSlots]*surfaceDocument
}

func newSurfaceHost(cols uint16, app string) *surfaceHost {
	return &surfaceHost{cols: cols, app: app}
}

func (h *surfaceHost) emit(messages []surfaceMessage, publish func([]surfaceMessage)) {
	h.revision++
	publish(messages)
}

func surfaceAPC(verb byte, value any) []byte {
	body := contract.SurfaceBody(value)
	p := make([]byte, 0, len(tspPrefix)+len(body)+4)
	p = append(p, tspPrefix...)
	p = append(p, verb, ';')
	p = append(p, body...)
	return append(p, 27, '\\')
}

func (h *surfaceHost) failure(reply func([]byte), reason string) {
	if h.negotiated && !h.quiet {
		reply(surfaceAPC('e', map[string]any{"ev": "error", "msg": reason}))
	}
}

func (h *surfaceHost) message(verb byte, p []byte, reply func([]byte), publish func([]surfaceMessage)) {
	if !utf8.Valid(p) {
		h.failure(reply, "invalid UTF-8")
		return
	}
	if verb == 'q' {
		var q struct {
			IDs      []string `json:"ids"`
			Query    string   `json:"q"`
			Versions []int    `json:"v"`
			App      string   `json:"app"`
			Features []string `json:"features"`
		}
		if json.Unmarshal(p, &q) != nil {
			h.failure(reply, "malformed q body")
			return
		}
		if q.Query == "blobs" && h.negotiated {
			h.quiet = false
			h.queryBlobs(q.IDs, reply)
			return
		}
		if q.Query != "hello" || q.App != h.app || !slices.Contains(q.Versions, 1) {
			return
		}
		h.negotiated, h.quiet = true, false
		h.edit = slices.Contains(q.Features, "edit")
		reply(surfaceAPC('r', map[string]any{
			"r": "hello", "v": 1, "term": "webmux", "cols": h.cols,
			"kinds": surfaceKinds, "apc": 65536, "credits": 2,
			"features": []string{"dock", "tray", "jobs", "blobs", "settle", "adopt", "aside", "scroll", "styles", "flow", "font", "pace", "annotate", "window"},
		}))
		return
	}
	if !h.negotiated {
		return
	}
	switch verb {
	case 'o':
		h.open(p, reply, publish)
	case 'f':
		h.frame(p, reply, publish)
	case 's':
		h.stylesheet(p, reply, publish)
	case 'x':
		var x struct {
			ID   string `json:"id"`
			Keep bool   `json:"keep"`
		}
		x.Keep = true
		if json.Unmarshal(p, &x) != nil || x.ID == "" {
			h.failure(reply, "malformed x body")
			return
		}
		slot, doc := h.find(x.ID)
		if doc == nil {
			h.failure(reply, "unknown surface")
			return
		}
		x.Keep = x.Keep && (slot == surfaceInline || slot == surfaceFlow)
		if x.Keep {
			doc.close()
		} else {
			h.docs[slot] = nil
		}
		if h.projected(slot) {
			h.emit([]surfaceMessage{{Verb: "x", Body: contract.SurfaceBody(x)}}, publish)
		}
	}
}

type surfaceOpen struct {
	ID      string `json:"id"`
	Mode    string `json:"mode"`
	Title   string `json:"title,omitempty"`
	Role    string `json:"role,omitempty"`
	Listen  bool   `json:"listen"`
	Adopt   bool   `json:"adopt,omitempty"`
	Chat    bool   `json:"chat,omitempty"`
	Edit    bool   `json:"edit,omitempty"` // host-set from the hello
	Font    string `json:"font,omitempty"`
	History int    `json:"history,omitempty"`
}

func (h *surfaceHost) open(p []byte, reply func([]byte), publish func([]surfaceMessage)) {
	o := surfaceOpen{Mode: "inline", Listen: true}
	if json.Unmarshal(p, &o) != nil {
		h.failure(reply, "malformed o body")
		return
	}
	h.quiet = !o.Listen
	o.History, o.Edit = 0, h.edit
	if o.Adopt && o.ID != "" && !h.alternate {
		h.adopt(o, p, reply, publish)
		return
	}
	slot := surfaceInline
	switch {
	case o.ID == "" || o.Adopt:
		h.failure(reply, "invalid open")
		return
	case o.Mode == "screen":
		slot = surfaceScreen
		if h.alternate {
			slot = surfaceAlternate
		}
	case o.Mode == "flow" && !h.alternate:
		slot = surfaceFlow
	case o.Mode != "inline" || h.alternate:
		h.failure(reply, "invalid surface mode")
		return
	}
	if i, d := h.find(o.ID); d != nil && i != slot && (slot != surfaceInline || i != surfaceScreen) {
		h.failure(reply, "duplicate surface id")
		return
	}
	body := contract.SurfaceBody(o)
	doc := newSurfaceDocument(o, len(body), h.revision+1)
	// A rejected replacement must leave both original documents intact.
	old := h.docs
	h.docs[slot] = doc
	if slot == surfaceInline {
		h.docs[surfaceScreen] = nil
	}
	if !h.fits(0, 0) {
		h.docs = old
		h.failure(reply, "document limit")
		return
	}
	if previous := old[slot]; previous != nil {
		h.retain(slot, previous)
	}
	if slot == surfaceFlow && len(h.output) > 0 {
		o.History = len(h.output)
		body = contract.SurfaceBody(o)
	}
	h.emit([]surfaceMessage{{Verb: "o", Body: body}}, publish)
}

func (h *surfaceHost) find(id string) (int, *surfaceDocument) {
	for i, doc := range h.docs {
		if doc != nil && !doc.closed && doc.open.ID == id {
			return i, doc
		}
	}
	return -1, nil
}

func (h *surfaceHost) projected(slot int) bool {
	return (slot == surfaceAlternate) == h.alternate
}

func (h *surfaceHost) fits(size, nodes int) bool {
	for _, doc := range h.docs {
		if doc != nil {
			size += doc.size
			nodes += len(doc.index)
		}
	}
	return size <= tspMessageLimit && nodes <= 200000
}

func (h *surfaceHost) snapshot() []surfaceMessage {
	return h.projectDocuments(h.blobSnapshot())
}

func (h *surfaceHost) projectDocuments(messages []surfaceMessage) []surfaceMessage {
	if !h.alternate {
		for _, d := range h.output {
			messages = d.snapshot(messages)
		}
	}
	for slot, doc := range h.docs {
		if doc != nil && h.projected(slot) {
			messages = doc.snapshot(messages)
		}
	}
	return messages
}

func (h *surfaceHost) reset(publish func([]surfaceMessage)) {
	active := h.negotiated || h.docs[surfaceFlow] != nil || len(h.output) > 0
	*h = surfaceHost{app: h.app, cols: h.cols, revision: h.revision}
	if active {
		h.emit(nil, publish)
	}
}

func (h *surfaceHost) finish(publish func([]surfaceMessage)) {
	var messages []surfaceMessage
	if h.alternate {
		h.alternate = false
		if d := h.docs[surfaceAlternate]; d != nil {
			messages = append(messages, d.closeMessage(false))
		}
		h.docs[surfaceScreen] = nil
		messages = h.projectDocuments(messages)
	} else if d := h.docs[surfaceScreen]; d != nil {
		messages = append(messages, d.closeMessage(false))
	}
	h.docs[surfaceScreen], h.docs[surfaceAlternate] = nil, nil
	for _, d := range h.docs[:surfaceScreen] {
		if d != nil && !d.closed {
			d.close()
			messages = append(messages, d.closeMessage(true))
		}
	}
	h.scan, h.negotiated = surfaceScanner{}, false
	if len(messages) > 0 {
		h.emit(messages, publish)
	}
}

// The browser consumes one buffer at a time. On a buffer change remove the
// old projection only; the underlying main-screen trees are still editable.
func (h *surfaceHost) screenControl(args string, final byte, reply func([]byte), publish func([]surfaceMessage)) {
	if final == 'J' {
		if !h.alternate || args != "2" || h.docs[surfaceAlternate] == nil {
			return
		}
	} else {
		if !strings.HasPrefix(args, "?") || (final == 'h') == h.alternate {
			return
		}
		modes := strings.Split(args[1:], ";")
		if !slices.Contains(modes, "47") && !slices.Contains(modes, "1047") && !slices.Contains(modes, "1049") {
			return
		}
	}
	var messages []surfaceMessage
	for i, d := range h.docs {
		if d != nil && h.projected(i) {
			messages = append(messages, d.closeMessage(false))
		}
	}
	if d := h.docs[surfaceAlternate]; d != nil {
		h.docs[surfaceAlternate] = nil
		if d.open.Listen && !h.quiet {
			reply(surfaceAPC('e', map[string]any{"ev": "gone", "sf": d.open.ID, "ids": []string{d.open.ID}}))
		}
	}
	if len(h.output) != 0 && !h.alternate {
		messages = append(messages, surfaceMessage{Verb: "clear", Body: contract.SurfaceBody(struct{}{})})
	}
	h.alternate = final != 'l'
	messages = h.projectDocuments(messages)
	if len(messages) > 0 {
		h.emit(messages, publish)
	}
}
