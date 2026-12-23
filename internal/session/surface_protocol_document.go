package session

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/rainchan/webmux/internal/contract"
)

const surfaceDepth = 64

type surfaceNode struct {
	ID       string         `json:"id"`
	Kind     string         `json:"k"`
	Props    map[string]any `json:"p,omitempty"`
	Children []*surfaceNode `json:"c,omitempty"`

	parent    *surfaceNode
	stream    *strings.Builder
	size      int            // This node's encoded fields, excluding descendants.
	itemIndex map[string]int // Picker catalog id to position in Props["items"].
	settled   bool
}

type surfaceCredit struct {
	seq      uint64
	revision uint64
}

type surfaceDocument struct {
	sheets    []surfaceSheet
	cssBytes  int
	evicted   []string
	open      surfaceOpen
	opened    uint64
	root      *surfaceNode
	index     map[string]*surfaceNode
	size      int
	focus     string
	suspended bool
	closed    bool
	framed    bool
	seq       uint64
	// Only the two advertised credits can be outstanding. A sender that
	// outruns them can still be acknowledged cumulatively at the latest s.
	pending [2]surfaceCredit
}

func newSurfaceDocument(o surfaceOpen, size int, rev uint64) *surfaceDocument {
	root := &surfaceNode{ID: o.ID, Kind: "col"}
	return &surfaceDocument{
		open: o, opened: rev, root: root, size: size,
		index: map[string]*surfaceNode{o.ID: root},
	}
}

func (d *surfaceDocument) closeMessage(keep bool) surfaceMessage {
	return surfaceMessage{Verb: "x", Body: contract.SurfaceBody(map[string]any{"id": d.open.ID, "keep": keep})}
}

func (d *surfaceDocument) close() {
	for _, id := range []string{"dock", "layer"} {
		if n := d.index[id]; n != nil && n != d.root {
			d.remove(n)
		}
	}
	d.pending = [2]surfaceCredit{}
	d.closed, d.suspended, d.focus = true, false, ""
}

func (h *surfaceHost) frame(p []byte, reply func([]byte), publish func([]surfaceMessage)) {
	var f struct {
		SF  string            `json:"sf"`
		Seq *uint64           `json:"s"`
		Ops []json.RawMessage `json:"ops"`
	}
	if json.Unmarshal(p, &f) != nil || f.SF == "" {
		h.failure(reply, "malformed f body")
		return
	}
	slot, d := h.find(f.SF)
	listening := !h.quiet && (d == nil || d.open.Listen)
	if d == nil || f.Seq == nil || *f.Seq > 1<<53-1 || f.Ops == nil {
		if listening {
			msg := "invalid frame"
			if d == nil {
				msg = "unknown surface"
			}
			e := map[string]any{"ev": "error", "sf": f.SF, "msg": msg}
			if f.Seq != nil {
				e["s"] = *f.Seq
			}
			reply(surfaceAPC('e', e))
		}
		return
	}
	accepted := f.Ops[:0]
	var evicted []string
	for i, raw := range f.Ops {
		var op []any
		reason := "invalid op"
		if json.Unmarshal(raw, &op) == nil {
			reason = h.apply(d, op)
		}
		if reason != "" {
			if listening {
				reply(surfaceAPC('e', map[string]any{"ev": "error", "sf": f.SF, "s": *f.Seq, "op": i, "msg": reason}))
			}
			continue
		}
		if len(d.evicted) != 0 {
			// Synthetic deletes can make the output longer than the source.
			if len(evicted) == 0 {
				accepted = slices.Clip(accepted)
			}
			for _, id := range d.evicted {
				accepted = append(accepted, contract.SurfaceBody([]string{"del", id}))
			}
			evicted = append(evicted, d.evicted...)
			d.evicted = nil
		}
		if op[0] != "settle" && len(op) > 1 {
			for n := d.index[surfaceString(op[1])]; n != nil; n = n.parent {
				n.settled = false
			}
		}
		if op[0] == "add" {
			// A subsequent op may edit this subtree in the same frame.
			raw = contract.SurfaceBody(op)
		}
		accepted = append(accepted, raw)
	}
	if listening && len(evicted) != 0 {
		reply(surfaceAPC('e', map[string]any{"ev": "gone", "sf": f.SF, "ids": evicted}))
	}
	d.framed, d.seq = true, *f.Seq
	if d.open.Listen {
		d.pending[0], d.pending[1] = d.pending[1], surfaceCredit{d.seq, h.revision + 1}
	}
	if h.projected(slot) {
		f.Ops = accepted
		h.emit([]surfaceMessage{{Verb: "f", Body: contract.SurfaceBody(f)}}, publish)
	}
}

func surfaceString(v any) string {
	s, _ := v.(string)
	return s
}

func (h *surfaceHost) apply(d *surfaceDocument, op []any) string {
	if len(op) == 1 && (op[0] == "suspend" || op[0] == "resume") {
		d.suspended = op[0] == "suspend"
		return ""
	}
	if len(op) < 2 {
		return "invalid op"
	}
	name, id := surfaceString(op[0]), surfaceString(op[1])
	if name == "focus" && len(op) == 2 && op[1] == nil {
		d.focus = ""
		return ""
	}
	n := d.index[id]
	if name == "add" || name == "move" {
		return h.insert(d, op, id, n)
	}
	if n == nil || n == d.root {
		return "invalid target"
	}
	switch name {
	case "del":
		if len(op) == 2 {
			d.remove(n)
			return ""
		}
	case "focus":
		if len(op) == 2 && (n.Kind == "editor" || n.Kind == "input" || n.Kind == "prefs") {
			d.focus = id
			return ""
		}
	case "settle":
		if len(op) == 2 {
			n.settled = true
			return ""
		}
	case "scroll":
		if len(op) == 3 {
			switch op[2] {
			case "line-up", "line-down", "page-up", "page-down", "start", "end":
				return ""
			}
		}
	case "reveal":
		if len(op) == 3 && (op[2] == "start" || op[2] == "end" || op[2] == "nearest") {
			return ""
		}
	case "set":
		if len(op) == 3 {
			if props, ok := op[2].(map[string]any); ok {
				return h.setProps(d, n, props)
			}
		}
	case "text", "splice":
		switch n.Kind {
		case "text", "md", "code", "ansi", "editor", "input", "shimmer", "el", "math", "doc":
			return h.editText(d, n, op)
		}
	}
	return "invalid op"
}

func surfacePropSize(key string, v any) int {
	if v == nil {
		return 0
	}
	return len(contract.SurfaceBody(key)) + len(contract.SurfaceBody(v)) + 2
}

func (h *surfaceHost) setProps(d *surfaceDocument, n *surfaceNode, patch map[string]any) string {
	delta := 0
	var catalog *surfaceCatalogPatch
	if n.Kind == "picker" {
		var ok bool
		catalog, ok = n.prepareCatalog(patch)
		if !ok {
			return "invalid picker catalog"
		}
		if catalog != nil {
			delta = catalog.delta
		}
	}
	for key, v := range patch {
		delta += surfacePropSize(key, v) - surfacePropSize(key, n.Props[key])
	}
	if !h.reserve(d, n, nil, delta, 0) {
		return "document limit"
	}
	if catalog != nil {
		catalog.apply(n)
	}
	for key, v := range patch {
		if key == "text" {
			n.stream = nil
		}
		if v == nil {
			delete(n.Props, key)
		} else {
			n.Props[key] = v
		}
	}
	d.size += delta
	n.size += delta
	return ""
}

func (h *surfaceHost) editText(d *surfaceDocument, n *surfaceNode, op []any) string {
	text, ok := op[len(op)-1].(string)
	if !ok {
		return "invalid text"
	}
	old, exists := n.Props["text"].(string)
	switch {
	case op[0] == "text" && len(op) == 4 && op[2] == "append":
		if exists {
			// Charge and copy only the fragment on the hot streaming path.
			delta := len(contract.SurfaceBody(text)) - 2
			if !h.reserve(d, n, nil, delta, 0) {
				return "document limit"
			}
			if n.stream == nil {
				n.stream = &strings.Builder{}
				n.stream.Grow(len(old) + len(text))
				n.stream.WriteString(old)
			}
			n.stream.WriteString(text)
			n.Props["text"] = n.stream.String()
			d.size += delta
			n.size += delta
			return ""
		}
	case op[0] == "text" && len(op) == 4 && op[2] == "replace":
	case op[0] == "splice" && len(op) == 5:
		at, aok := op[2].(float64)
		del, dok := op[3].(float64)
		if !aok || !dok || at < 0 || del < 0 || at+del > float64(len(old)) || at != float64(int(at)) || del != float64(int(del)) {
			return "invalid splice range"
		}
		start := surfaceUTF16Index(old, int(at))
		if start < 0 {
			return "invalid splice start"
		}
		width := surfaceUTF16Index(old[start:], int(del))
		if width < 0 {
			return "invalid splice end"
		}
		text = old[:start] + text + old[start+width:]
	default:
		return "invalid text op"
	}
	return h.setProps(d, n, map[string]any{"text": text})
}

func surfaceUTF16Index(s string, units int) int {
	for i, r := range s {
		if units == 0 {
			return i
		}
		units -= utf16.RuneLen(r)
		if units < 0 {
			return -1
		}
	}
	if units == 0 {
		return len(s)
	}
	return -1
}

func isSurfaceRegion(id string) bool {
	return id == "main" || id == "dock" || id == "layer"
}

func (h *surfaceHost) insert(d *surfaceDocument, op []any, id string, n *surfaceNode) string {
	add := op[0] == "add"
	if id == "" || (add && (len(op) != 5 || n != nil)) || (!add && (len(op) != 4 || n == nil || n == d.root)) {
		return "invalid insert"
	}
	parent := d.index[surfaceString(op[2])]
	if parent == nil || (parent == d.root) != isSurfaceRegion(id) {
		return "invalid parent"
	}
	var before *surfaceNode
	if op[3] != nil {
		before = d.index[surfaceString(op[3])]
		if before == nil || before == n || before.parent != parent {
			return "invalid sibling"
		}
	}
	depth := 0
	for p := parent; p != nil; p = p.parent {
		if p == n {
			return "cycle"
		}
		depth++
	}
	if add {
		// Stage every descendant before publishing a single id. No later op
		// can see a partial subtree, including after an over-budget add.
		staged := make(map[string]*surfaceNode)
		size := 0
		n = d.stage(op[4], parent, depth, staged, &size)
		if n == nil || n.ID != id {
			return "invalid subtree"
		}
		if !h.reserve(d, parent, before, size, len(staged)) {
			return "document limit"
		}
		maps.Copy(d.index, staged)
		d.size += size
		op[4] = n
	} else {
		if parent != n.parent && !n.fitsDepth(depth) {
			return "depth limit"
		}
		for p := n.parent; p != nil; p = p.parent {
			p.settled = false
		}
		n.detach()
		n.parent = parent
	}
	if before == nil {
		parent.Children = append(parent.Children, n)
	} else {
		parent.Children = slices.Insert(parent.Children, slices.Index(parent.Children, before), n)
	}
	return ""
}

func (n *surfaceNode) fitsDepth(depth int) bool {
	if depth > surfaceDepth {
		return false
	}
	for _, child := range n.Children {
		if !child.fitsDepth(depth + 1) {
			return false
		}
	}
	return true
}

func (d *surfaceDocument) stage(value any, parent *surfaceNode, depth int, staged map[string]*surfaceNode, size *int) *surfaceNode {
	obj, _ := value.(map[string]any)
	id, kind := surfaceString(obj["id"]), surfaceString(obj["k"])
	if depth > surfaceDepth || id == "" || d.index[id] != nil || staged[id] != nil || !slices.Contains(surfaceKinds, kind) {
		return nil
	}
	if (parent == d.root) != isSurfaceRegion(id) {
		return nil
	}
	props, ok := obj["p"].(map[string]any)
	if !ok {
		if obj["p"] != nil {
			return nil
		}
		props = make(map[string]any)
	}
	for key, v := range props {
		if v == nil {
			delete(props, key)
		}
	}
	n := &surfaceNode{ID: id, Kind: kind, parent: parent}
	if kind == "picker" {
		// The initial tree can already include changes to omp's base catalog.
		catalog, valid := n.prepareCatalog(props)
		if !valid {
			return nil
		}
		n.Props = props
		if catalog != nil {
			catalog.apply(n)
		}
	} else {
		n.Props = props
	}
	// Include id/k, props and the child array delimiters, allowing both
	// collections to grow later without walking the unchanged subtree.
	n.size = len(contract.SurfaceBody(n)) + len(`,"c":[]`) + 1
	if len(props) == 0 {
		n.size += len(`,"p":{}`)
	} else {
		n.size++
	}
	*size += n.size
	staged[id] = n
	children, ok := obj["c"].([]any)
	if !ok && obj["c"] != nil {
		return nil
	}
	if len(children) > 0 {
		n.Children = make([]*surfaceNode, len(children))
		for i, child := range children {
			c := d.stage(child, n, depth+1, staged, size)
			if c == nil {
				return nil
			}
			n.Children[i] = c
		}
	}
	return n
}

func (n *surfaceNode) detach() {
	p := n.parent
	i := slices.Index(p.Children, n)
	p.Children = slices.Delete(p.Children, i, i+1)
}

func (d *surfaceDocument) remove(n *surfaceNode) {
	for p := n.parent; p != nil; p = p.parent {
		p.settled = false
	}
	n.detach()
	d.forget(n)
}

func (d *surfaceDocument) forget(n *surfaceNode) {
	if d.focus == n.ID {
		d.focus = ""
	}
	delete(d.index, n.ID)
	d.size -= n.size
	for _, c := range n.Children {
		d.forget(c)
	}
}
