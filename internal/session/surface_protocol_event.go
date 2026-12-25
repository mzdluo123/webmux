package session

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// validate runs with the PTY input gate held. Only re-encoded, allowlisted
// events reach the PTY: no copied JSON bytes or unvalidated extra fields.
func (h *surfaceHost) validate(event json.RawMessage, revision uint64) ([]byte, bool) {
	if !h.negotiated || h.quiet || revision > h.revision || len(event) > 900<<10 || !utf8.Valid(event) {
		return nil, false
	}
	var e surfaceEvent
	if json.Unmarshal(event, &e) != nil || (len(event) > 65536 && e["ev"] != "change") {
		return nil, false
	}
	if e["ev"] == "theme" {
		_, ok := e["dark"].(bool)
		d := h.visible()
		if !ok || len(e) != 2 || d == nil || !d.open.Listen || revision < d.opened {
			return nil, false
		}
		return surfaceAPC('e', e), true
	}
	slot, d := h.find(surfaceString(e["sf"]))
	if d == nil || !h.projected(slot) || !d.open.Listen || revision < d.opened {
		return nil, false
	}
	switch e["ev"] {
	case "ack":
		seq, ok := e["s"].(float64)
		if !ok || len(e) != 3 || !d.ack(seq, revision) {
			return nil, false
		}
	case "resize", "visible":
		if d != h.visible() || !e.validView() {
			return nil, false
		}
	default:
		// Streaming output and caret moves advance the revision constantly.
		// An edit carries the length of the text it saw instead.
		stale := revision != h.revision && e["ev"] != "edit"
		if stale || d != h.visible() || !d.interaction(e) {
			return nil, false
		}
	}
	return surfaceAPC('e', e), true
}

func (h *surfaceHost) visible() *surfaceDocument {
	for i := len(h.docs) - 1; i >= 0; i-- {
		if d := h.docs[i]; d != nil && h.projected(i) && !d.closed && !d.suspended {
			return d
		}
	}
	return nil
}

func (d *surfaceDocument) ack(seq float64, revision uint64) bool {
	for i := len(d.pending) - 1; i >= 0; i-- {
		c := d.pending[i]
		if c.revision != 0 && c.revision <= revision && seq == float64(c.seq) {
			clear(d.pending[:i+1])
			return true
		}
	}
	return false
}

type surfaceEvent map[string]any

func (e surfaceEvent) validView() bool {
	if _, ok := e["visible"].(bool); !ok {
		return false
	}
	if e["ev"] == "visible" {
		return len(e) == 3
	}
	cols, _ := e["cols"].(float64)
	cell, _ := e["cell"].(map[string]any)
	w, _ := cell["w"].(float64)
	h, _ := cell["h"].(float64)
	return len(e) == 5 && len(cell) == 2 && cols > 0 && cols <= 65535 && cols == math.Trunc(cols) && w > 0 && h > 0
}

func (n *surfaceNode) interactive() bool {
	if n == nil || n.parent == nil {
		return false
	}
	for p := n; p != nil; p = p.parent {
		if p != n && p.Kind == "picker" && p.Props["preview"] == "none" {
			return false
		}
		if !surfaceEnabled(p.Props) || p.Props["folded"] == true || p.Props["readonly"] == true {
			return false
		}
	}
	return true
}

func (d *surfaceDocument) interaction(e surfaceEvent) bool {
	if e["ev"] == "error" {
		return d.diagnostic(e)
	}
	n := d.index[surfaceString(e["id"])]
	if !n.interactive() {
		return false
	}
	if layer := d.index["layer"]; layer != nil && layer != d.root {
		for _, top := range layer.Children {
			if top.Props["hidden"] != true && (top.Kind == "picker" || top.Kind == "prefs" && d.open.Mode != "inline" || top.Kind == "overlay" && (top.Props["modal"] == true || top.Props["size"] == "full")) {
				p := n
				for p != nil && p != top {
					p = p.parent
				}
				if p == nil {
					return false
				}
			}
		}
	}
	if values, present := e["values"]; present {
		if !n.validForm(e, surfaceObject(values)) {
			return false
		}
		e = maps.Clone(e)
		delete(e, "values")
	}
	item := surfaceString(e["item"])
	switch n.Kind {
	case "doc":
		return n.documentEvent(e)
	case "table":
		return n.tableEvent(e)
	case "tree":
		_, ok := e["collapsed"].(bool)
		return e["ev"] == "toggle" && len(e) == 5 && ok && treeBranch(n.Props["nodes"], surfaceString(e["key"]))
	case "image":
		if e["ev"] == "change" {
			return len(e) == 4 && n.annotation(surfaceObject(e["value"]))
		}
	case "attachment":
		act := surfaceString(e["act"])
		return e["ev"] == "action" && len(e) == 4 && act != "" && ((act == "remove" && n.Props["removable"] == true) || (act == "retry" && n.Props["state"] == "error") || surfaceOption(n.Props["actions"], "act", act))
	case "el":
		if e["ev"] == "change" {
			return n.inputChange(e)
		}
	case "picker":
		if e["ev"] == "range" {
			return n.validRange(e)
		}
	}
	switch e["ev"] {
	case "focus":
		return len(e) == 3 && (n.Kind == "input" || n.Kind == "editor" || n.Kind == "prefs")
	case "edit":
		return d.open.Edit && n.editEvent(e)
	case "toggle":
		if _, ok := e["collapsed"].(bool); !ok {
			return false
		}
		if len(e) != 4 && (len(e) != 5 || surfaceString(e["key"]) == "" || n.Props["key"] != e["key"]) {
			return false
		}
		switch n.Kind {
		case "card", "section", "tool", "agent", "checklist":
			return n.Props["collapsible"] != false
		}
	case "select", "activate":
		if len(e) != 4 || item == "" {
			return false
		}
		if n.Kind == "prefs" {
			return n.preference(e, item)
		}
		return d.selectable(n, item, surfaceString(e["ev"]))
	case "action":
		act := surfaceString(e["act"])
		value, hasValue := e["value"]
		if act == "tray.peek" && value == "" {
			return len(e) == 5 && n.trayPeekClose()
		}
		if act == "" || (!hasValue && len(e) != 4) || (hasValue && (len(e) != 5 || surfaceString(value) == "")) {
			return false
		}
		return n.action(act, surfaceString(value), e)
	case "change":
		_, ok := e["value"]
		return ok && len(e) == 5 && item != "" && n.Kind == "prefs" && n.preference(e, item)
	}
	return false
}

// editEvent checks UTF-16 offsets against the current text.
func (n *surfaceNode) editEvent(e surfaceEvent) bool {
	text, ok := e["text"].(string)
	if !ok || len(e) != 8 || (n.Kind != "editor" && n.Kind != "input") || surfaceString(n.Props["mode"]) != "" {
		return false
	}
	var at [4]int
	for i, key := range []string{"from", "to", "cursor", "len"} {
		v, ok := e[key].(float64)
		if !ok || v < 0 || v > tspMessageLimit || v != math.Trunc(v) {
			return false
		}
		at[i] = int(v)
	}
	from, to, cursor, size := at[0], at[1], at[2], at[3]
	return size == surfaceUTF16Len(surfaceString(n.Props["text"])) &&
		from <= to && to <= size && cursor <= size-(to-from)+surfaceUTF16Len(text)
}

func surfaceUTF16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func surfaceObject(v any) map[string]any {
	obj, _ := v.(map[string]any)
	return obj
}

func surfaceEnabled(obj map[string]any) bool {
	return obj["hidden"] != true && obj["disabled"] != true && surfaceString(obj["disabled"]) == ""
}

func surfaceOption(options any, field, id string) bool {
	rows, _ := options.([]any)
	for _, row := range rows {
		obj := surfaceObject(row)
		if obj[field] == id && surfaceEnabled(obj) {
			return true
		}
	}
	return false
}

func (d *surfaceDocument) selectable(n *surfaceNode, item, ev string) bool {
	switch n.Kind {
	case "tabs":
		return ev == "select" && surfaceOption(n.Props["items"], "id", item)
	case "picker":
		i, found := n.itemIndex[item]
		if !found {
			return false
		}
		if order, ok := n.Props["order"].([]any); ok && !slices.Contains(order, any(item)) {
			return false
		}
		row := surfaceObject(n.Props["items"].([]any)[i])
		// Disabled rows may still be inspected, never activated.
		return row["hidden"] != true && (ev == "select" || surfaceEnabled(row))
	case "chart":
		if ev != "select" || n.Props["kind"] != "scatter" {
			return false
		}
		points, _ := n.Props["points"].([]any)
		for _, point := range points {
			p := surfaceObject(point)
			if p["id"] == item && surfaceEnabled(p) {
				x, xok := p["x"].(float64)
				_, yok := p["y"].(float64)
				return xok && yok && (n.Props["xLog"] != true || x > 0)
			}
		}
		return false
	case "list":
		child := d.index[item]
		if !child.interactive() || child.Kind != "item" || child.parent != n {
			return false
		}
		n = child
	case "checklist":
		return ev == "activate" && item == "hud" && (n.Props["mode"] == "hud" || n.Props["hud"] == true)
	default:
		if item != n.ID {
			return false
		}
	}
	gesture := "click"
	if ev == "activate" {
		gesture = "dblclick"
	}
	binding := surfaceObject(n.Props["actions"])[gesture]
	return binding == ev || (binding == nil && n.Kind == "item")
}

func (n *surfaceNode) action(act, value string, e surfaceEvent) bool {
	if n.Kind == "button" && n.Props["busy"] == true {
		return false
	}
	if n.Kind == "menu" {
		source, ok := strings.CutPrefix(act, "source:")
		return ok && source != "" && value == "" && n.parent.Kind == "row" &&
			n.parent.Props["role"] == "omp.jobs.source" && surfaceOption(n.Props["items"], "id", act)
	}
	switch act {
	case "toggle", "select", "activate", "copy", "open", "zoom", "annotate":
		return false
	case "jobs.cancel":
		return n.jobCancel(value)
	}
	if n.Kind == "tool" && (act == "allow" || act == "always" || act == "deny") {
		return n.approval(act, value)
	}
	if n.Kind == "chart" {
		return false
	}
	if n.Kind == "picker" {
		return n.pickerAction(act, value)
	}
	actions := surfaceObject(n.Props["actions"])
	if (n.Kind == "el" || n.Kind == "image") && act != "-" {
		menu, _ := actions["menu"].([]any)
		binding := act
		if value != "" {
			binding += "=" + value
		}
		if slices.Contains(menu, any(binding)) || surfaceOption(menu, "id", binding) {
			return true
		}
	}
	if n.Kind == "card" && value == "" && surfaceOption(actions["hold"], "id", act) {
		return true
	}
	for _, gesture := range []string{"click", "dblclick"} {
		name, v, present := strings.Cut(surfaceString(actions[gesture]), "=")
		if name == act && value == v && present == (value != "") {
			return true
		}
	}
	switch n.Kind {
	case "col":
		return n.trayAction(act, value)
	case "button":
		return act == "click" && value == "" && actions["click"] == nil
	case "tool":
		return value == "" && surfaceOption(n.Props["tools"], "id", act)
	case "prefs":
		switch act {
		case "close":
			return value == "" || surfaceObject(n.Props["editing"])["row"] == value
		case "page":
			return surfaceOption(n.Props["pages"], "id", value)
		default:
			return n.preference(e, value)
		}
	}
	return false
}

func (n *surfaceNode) inDock() bool {
	for p := n.parent; p != nil && p.parent != nil; p = p.parent {
		if p.ID == "dock" {
			return true
		}
	}
	return false
}

func (n *surfaceNode) jobCancel(ref string) bool {
	if ref == "" || n.Kind != "row" || n.Props["role"] != "omp.hud.job" ||
		n.parent.Kind != "col" || n.parent.Props["role"] != "omp.hud.jobs" || !n.inDock() {
		return false
	}
	actions := surfaceObject(n.Props["actions"])
	id, ok := strings.CutPrefix(surfaceString(actions["click"]), "jobs.open=")
	return ok && id == ref && surfaceOption(actions["menu"], "id", "jobs.cancel="+ref)
}

func (n *surfaceNode) trayPeekClose() bool {
	if n.Kind != "button" || surfaceObject(n.Props["actions"])["click"] != "tray.peek=" {
		return false
	}
	for p := n.parent; p != nil && p.parent != nil; p = p.parent {
		if p.Kind == "col" && p.Props["role"] == "omp.tray.peek" {
			return p.parent.Kind == "col" && p.parent.Props["role"] == "omp.tray" && p.parent.inDock()
		}
	}
	return false
}

// Tray gestures target the dock's tray, not the card whose ref they carry.
func (n *surfaceNode) trayAction(act, ref string) bool {
	if n.Props["role"] != "omp.tray" || ref == "" || !n.inDock() {
		return false
	}
	for _, card := range n.Children {
		p := card.Props
		if card.Kind != "col" || p["role"] != "omp.tray.card" || p["ref"] != ref || !card.interactive() {
			continue
		}
		status := p["status"]
		switch p["item"] {
		case "done":
			return act == "tray.peek" && status == "done" && p["look"] != false
		case "agent", "job":
			switch status {
			case "queued", "running":
				return act == "tray.open" || act == "tray.stop"
			case "failed", "done", "stopped":
				return act == "tray.open"
			}
		}
	}
	return false
}

func (n *surfaceNode) approval(act, value string) bool {
	if n.Props["status"] != "ask" {
		return false
	}
	ask := surfaceObject(n.Props["ask"])
	style := surfaceString(n.Props["confirm"])
	if act == "always" && (ask["always"] == false || (style != "" && style != "card")) {
		return false
	}
	if style != "scopes" {
		return value == surfaceString(ask["scope"])
	}
	if scopes := ask["scopes"]; scopes != nil {
		return surfaceOption(scopes, "id", value)
	}
	return value == "once" || value == "session" || value == "always"
}

func (n *surfaceNode) preference(e surfaceEvent, item string) bool {
	if item == "" {
		return false
	}
	id, option, preview := strings.Cut(item, "=")
	sections, _ := n.Props["sections"].([]any)
	for _, section := range sections {
		rows, _ := surfaceObject(section)["rows"].([]any)
		for _, r := range rows {
			row := surfaceObject(r)
			if row["id"] != id || row["disabled"] == true || row["hidden"] == true {
				continue
			}
			control := surfaceObject(row["control"])
			if preview {
				return e["ev"] == "select" && control["k"] == "choice" && surfaceOption(control["options"], "value", option)
			}
			switch e["ev"] {
			case "select":
				return true
			case "activate":
				return control["k"] == "text" || control["k"] == "choice"
			case "action":
				return control["k"] == "action" && (control["act"] == e["act"] || control["act"] == nil && e["act"] == "edit")
			case "change":
				if e["value"] == nil {
					return row["changed"] == true && control["k"] != "action" && control["k"] != "keys"
				}
				return validPreferenceChange(control, e["value"])
			}
		}
	}
	return false
}

func validPreferenceChange(control map[string]any, v any) bool {
	switch control["k"] {
	case "switch":
		_, ok := v.(bool)
		return ok
	case "choice":
		value, ok := v.(string)
		return ok && surfaceOption(control["options"], "value", value)
	case "multi":
		values, ok := v.([]any)
		if !ok {
			return false
		}
		options, _ := control["options"].([]any)
		available := make(map[string]bool, len(options))
		for _, o := range options {
			opt := surfaceObject(o)
			if opt["disabled"] != true {
				available[surfaceString(opt["value"])] = true
			}
		}
		for _, v := range values {
			value, ok := v.(string)
			if !ok || !available[value] {
				return false
			}
			delete(available, value)
		}
		return true
	case "number":
		value, ok := v.(float64)
		if !ok {
			return false
		}
		if labels := surfaceObject(control["labels"]); labels != nil {
			_, found := labels[strconv.FormatFloat(value, 'f', -1, 64)]
			return found
		}
		old, _ := control["value"].(float64)
		step, ok := control["step"].(float64)
		if !ok {
			step = 1
		}
		lo, hi := old-step, old+step
		if lower, ok := control["min"].(float64); ok {
			lo = max(lo, lower)
		}
		if upper, ok := control["max"].(float64); ok {
			hi = min(hi, upper)
		}
		return value == lo || value == hi
	}
	return false
}
