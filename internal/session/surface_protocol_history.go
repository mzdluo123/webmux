package session

import (
	"encoding/json"
	"slices"

	"github.com/rainchan/webmux/internal/contract"
)

// Keep completed output separate from the live document budget. A long
// transcript must not prevent the next command from opening its surface.
func (h *surfaceHost) retain(slot int, d *surfaceDocument) {
	var history *[]*surfaceDocument
	switch slot {
	case surfaceFlow:
		history = &h.output
	case surfaceInline:
		history = &h.transcripts
	default:
		return
	}
	if !d.closed {
		d.close()
	}
	list := append(*history, d)
	remaining := tspMessageLimit
	for i := len(list) - 1; i >= 0; i-- {
		remaining -= list[i].size
		if remaining < 0 || len(list)-i > 32 {
			list = slices.Delete(list, 0, i+1)
			break
		}
	}
	*history = list
}

func (h *surfaceHost) adopt(o surfaceOpen, raw []byte, reply func([]byte), publish func([]surfaceMessage)) {
	old := h.docs[surfaceInline]
	if old != nil && !old.closed && old.open.ID == o.ID {
		h.quiet = !old.open.Listen
		return
	}
	var d *surfaceDocument
	index := -1
	if old != nil && old.closed && old.open.ID == o.ID {
		d = old
	} else {
		for i := len(h.transcripts) - 1; i >= 0; i-- {
			if h.transcripts[i].open.ID == o.ID {
				d, index = h.transcripts[i], i
				break
			}
		}
	}
	if d == nil {
		if o.Listen {
			reply(surfaceAPC('e', map[string]any{"ev": "gone", "ids": []string{o.ID}}))
		}
		return
	}
	if slot, _ := h.find(o.ID); slot == surfaceFlow {
		h.failure(reply, "duplicate surface id")
		return
	}
	// Decode over just the inheritable fields; explicit empty strings clear them.
	next := surfaceOpen{Title: d.open.Title, Role: d.open.Role, Listen: true}
	if json.Unmarshal(raw, &next) != nil {
		h.failure(reply, "malformed o body")
		return
	}
	next.Mode, next.Adopt, next.History, next.Edit = "inline", false, 0, h.edit
	delta := len(contract.SurfaceBody(next)) - len(contract.SurfaceBody(d.open))
	previous := h.docs
	h.docs[surfaceInline], h.docs[surfaceScreen] = d, nil
	if !h.fits(delta, 0) {
		h.docs = previous
		h.failure(reply, "document limit")
		return
	}
	if index >= 0 {
		h.transcripts = slices.Delete(h.transcripts, index, index+1)
		if old != nil {
			h.retain(surfaceInline, old)
		}
	}
	d.open, d.opened, d.closed = next, h.revision+1, false
	d.size += delta
	h.emit(d.snapshot(nil), publish)
}

func (h *surfaceHost) prompt(publish func([]surfaceMessage)) {
	flow := h.docs[surfaceFlow]
	if flow == nil && len(h.output) == 0 {
		h.reset(publish)
		return
	}
	if flow != nil && !flow.closed {
		flow.close()
	}
	// Drop pending input and the previous program's negotiation. Completed
	// flow output and its media stay readable until a hard reset.
	*h = surfaceHost{app: h.app, cols: h.cols, revision: h.revision, output: h.output, surfaceBlobs: h.surfaceBlobs}
	h.docs[surfaceFlow] = flow
	h.emit(nil, publish)
	h.emit(h.snapshot(), publish)
}

func (d *surfaceDocument) snapshot(messages []surfaceMessage) []surfaceMessage {
	messages = append(messages, surfaceMessage{Verb: "o", Body: contract.SurfaceBody(d.open)})
	for _, sheet := range d.sheets {
		messages = append(messages, sheet.message())
	}
	if d.framed {
		ops := make([]any, 0, len(d.root.Children)+2)
		for _, n := range d.root.Children {
			ops = append(ops, []any{"add", n.ID, d.open.ID, nil, n})
			ops = n.settledOps(ops)
		}
		if d.focus != "" {
			ops = append(ops, []any{"focus", d.focus})
		}
		if d.suspended {
			ops = append(ops, []any{"suspend"})
		}
		body := map[string]any{"sf": d.open.ID, "s": d.seq, "ops": ops}
		if d.pending[1].revision == 0 {
			body["acked"] = true
		}
		messages = append(messages, surfaceMessage{Verb: "f", Body: contract.SurfaceBody(body)})
	}
	if d.closed {
		messages = append(messages, d.closeMessage(true))
	}
	return messages
}

// Only evict settled top-level blocks, and only after proving that the
// operation will fit. Preserve its insertion point and the subtree being edited.
func (h *surfaceHost) reserve(d *surfaceDocument, target, before *surfaceNode, size, nodes int) bool {
	if h.fits(size, nodes) {
		return true
	}
	main := d.index["main"]
	if main == nil || size > tspMessageLimit {
		return false
	}
	for target != nil && target.parent != main {
		target = target.parent
	}
	var drop []*surfaceNode
	for _, n := range main.Children {
		if !n.settled || n == target || n == before {
			continue
		}
		drop = append(drop, n)
		size, nodes = n.discount(size, nodes)
		if h.fits(size, nodes) {
			i := 0
			main.Children = slices.DeleteFunc(main.Children, func(child *surfaceNode) bool {
				if i == len(drop) || child != drop[i] {
					return false
				}
				i++
				d.evicted = append(d.evicted, child.ID)
				d.forget(child)
				return true
			})
			main.settled = false
			return true
		}
	}
	return false
}

func (n *surfaceNode) discount(size, nodes int) (int, int) {
	for _, child := range n.Children {
		size, nodes = child.discount(size, nodes)
	}
	return size - n.size, nodes - 1
}

func (n *surfaceNode) settledOps(ops []any) []any {
	for _, child := range n.Children {
		ops = child.settledOps(ops)
	}
	if n.settled {
		ops = append(ops, []any{"settle", n.ID})
	}
	return ops
}
