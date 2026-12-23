package session

import (
	"slices"
	"strings"
)

func (d *surfaceDocument) diagnostic(e surfaceEvent) bool {
	msg := surfaceString(e["msg"])
	if len(e) != 4 || msg == "" || len(msg) > 4096 {
		return false
	}
	if name := surfaceString(e["sheet"]); name != "" {
		return slices.ContainsFunc(d.sheets, func(sheet surfaceSheet) bool { return sheet.Name == name })
	}
	n := d.index[surfaceString(e["id"])]
	return n != nil && n.Kind == "el" && strings.HasPrefix(msg, "unknown el tag ")
}

func (n *surfaceNode) documentEvent(e surfaceEvent) bool {
	switch e["ev"] {
	case "change":
		_, ok := e["text"].(string)
		return len(e) == 4 && ok && n.Props["edit"] == true
	case "editing":
		_, ok := e["on"].(bool)
		return len(e) == 4 && ok && n.Props["edit"] == true
	case "comment", "uncomment":
		if n.Props["comment"] != true {
			return false
		}
		if e["ev"] == "comment" && surfaceString(e["note"]) == "" {
			return false
		}
		if id := surfaceString(e["comment"]); id != "" {
			return (e["ev"] == "comment" && len(e) == 5 || e["ev"] == "uncomment" && len(e) == 4) && surfaceOption(n.Props["comments"], "id", id)
		}
		text, quote := surfaceString(n.Props["text"]), surfaceString(e["quote"])
		at, ok := e["at"].(float64)
		if e["ev"] != "comment" || len(e) != 6 || !ok || at < 0 || at > float64(len(text)) || float64(int(at)) != at || quote == "" {
			return false
		}
		start := surfaceUTF16Index(text, int(at))
		return start >= 0 && strings.HasPrefix(text[start:], quote)
	}
	return false
}

func (n *surfaceNode) controlValue() string {
	if v, ok := n.Props["value"].(string); ok {
		return v
	}
	return "on"
}

func (n *surfaceNode) inputChange(e surfaceEvent) bool {
	checked, ok := e["checked"].(bool)
	validToggle := n.Props["type"] == "checkbox" || (n.Props["type"] == "radio" && checked)
	if !ok || n.Props["tag"] != "input" || !validToggle || e["value"] != n.controlValue() {
		return false
	}
	name := surfaceString(n.Props["name"])
	return name == "" && len(e) == 5 || name != "" && len(e) == 6 && e["name"] == name
}

type formGroup struct{ radio, boxes []string }

func (n *surfaceNode) collectFields(groups map[string]*formGroup) {
	for _, child := range n.Children {
		if child.Kind == "el" {
			switch child.Props["tag"] {
			case "form", "hr":
				continue
			case "input":
				name := surfaceString(child.Props["name"])
				kind := child.Props["type"]
				if name == "" || child.Props["disabled"] == true || (kind != "checkbox" && kind != "radio") {
					continue
				}
				group := groups[name]
				if group == nil {
					group = &formGroup{}
					groups[name] = group
				}
				if kind == "radio" {
					group.radio = append(group.radio, child.controlValue())
				} else {
					group.boxes = append(group.boxes, child.controlValue())
				}
				continue
			}
		}
		child.collectFields(groups)
	}
}

func (g *formGroup) accepts(value any) bool {
	if len(g.radio) != 0 {
		v, ok := value.(string)
		return value == nil || ok && slices.Contains(g.radio, v)
	}
	if len(g.boxes) == 1 {
		_, ok := value.(bool)
		return ok
	}
	selected, ok := value.([]any)
	if !ok {
		return false
	}
	for _, v := range g.boxes {
		if len(selected) > 0 && selected[0] == v {
			selected = selected[1:]
		}
	}
	return len(selected) == 0
}

// Only the closest form contributes values. A nested form's controls cannot
// smuggle extra fields into its parent, even if their names overlap.
func (n *surfaceNode) validForm(e surfaceEvent, values map[string]any) bool {
	switch e["ev"] {
	case "change", "action", "select", "activate":
	default:
		return false
	}
	for n != nil && (n.Kind != "el" || n.Props["tag"] != "form") {
		n = n.parent
	}
	if n == nil || values == nil {
		return false
	}
	groups := make(map[string]*formGroup)
	n.collectFields(groups)
	if len(groups) != len(values) {
		return false
	}
	for name, group := range groups {
		if v, ok := values[name]; !ok || !group.accepts(v) {
			return false
		}
	}
	return true
}
