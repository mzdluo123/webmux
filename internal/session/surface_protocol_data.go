package session

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
)

// An annotation returns to the program as one APC. Only inspect the header;
// decoding pixels under the session lock would let a large image stall the PTY.
func (n *surfaceNode) annotation(v map[string]any) bool {
	actions := surfaceObject(n.Props["actions"])
	menu, _ := actions["menu"].([]any)
	if actions["click"] != "annotate" && actions["dblclick"] != "annotate" && !slices.Contains(menu, any("annotate")) && !surfaceOption(menu, "id", "annotate") {
		return false
	}
	data := surfaceString(v["data"])
	if len(v) != 4 || len(data) == 0 || len(data) > 880<<10 || (v["mime"] != "image/png" && v["mime"] != "image/jpeg") {
		return false
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(data)
	if err != nil {
		return false
	}
	var config image.Config
	if v["mime"] == "image/png" {
		config, err = png.DecodeConfig(bytes.NewReader(decoded))
	} else {
		config, err = jpeg.DecodeConfig(bytes.NewReader(decoded))
	}
	return err == nil && config.Width > 0 && config.Height > 0 && config.Width <= 4096 && config.Height <= 4096 && v["w"] == float64(config.Width) && v["h"] == float64(config.Height)
}

func treeBranch(nodes any, key string) bool {
	rows, _ := nodes.([]any)
	for _, row := range rows {
		item := surfaceObject(row)
		children, _ := item["children"].([]any)
		if !surfaceEnabled(item) || len(children) == 0 {
			continue
		}
		if key != "" && item["id"] == key || treeBranch(children, key) {
			return true
		}
	}
	return false
}

func tableButton(v any, act string) bool {
	button := surfaceObject(v)
	if button == nil || !surfaceEnabled(button) {
		return false
	}
	name := surfaceString(button["act"])
	return name == act || name == "" && act == "click"
}

func (n *surfaceNode) tableEvent(e surfaceEvent) bool {
	act, id := surfaceString(e["act"]), surfaceString(e["item"])
	multi := n.Props["multi"] == true
	rows, _ := n.Props["rows"].([]any)
	if id != "" {
		for _, raw := range rows {
			row := surfaceObject(raw)
			if row["id"] != id || !surfaceEnabled(row) {
				continue
			}
			switch e["ev"] {
			case "select", "activate":
				return len(e) == 4 && (n.Props["selectable"] == true || multi && e["ev"] == "activate")
			case "action":
				if len(e) != 5 || act == "" || act == "-" {
					return false
				}
				menu, _ := row["menu"].([]any)
				if slices.Contains(menu, any(act)) {
					return true
				}
				for _, cell := range surfaceObject(row["cells"]) {
					if tableButton(surfaceObject(cell)["button"], act) {
						return true
					}
				}
			}
			return false
		}
		return false
	}
	if e["ev"] == "action" && act == "sort" && len(e) == 5 {
		v := surfaceObject(e["value"])
		if len(v) != 2 || (v["dir"] != "asc" && v["dir"] != "desc") || surfaceString(v["col"]) == "" {
			return false
		}
		cols, _ := n.Props["cols"].([]any)
		for _, raw := range cols {
			col := surfaceObject(raw)
			if col["id"] == v["col"] && col["sortable"] == true && surfaceEnabled(col) {
				return true
			}
		}
		return false
	}
	selection, ok := e["value"].([]any)
	if !multi || !ok || len(selection) > len(rows) {
		return false
	}
	wanted := make(map[string]bool, len(selection))
	for _, raw := range selection {
		key := surfaceString(raw)
		if key == "" || wanted[key] {
			return false
		}
		wanted[key] = true
	}
	for _, raw := range rows {
		row := surfaceObject(raw)
		if surfaceEnabled(row) {
			delete(wanted, surfaceString(row["id"]))
		}
	}
	if len(wanted) != 0 {
		return false
	}
	if e["ev"] == "change" {
		return len(e) == 4
	}
	if e["ev"] != "action" || len(e) != 5 || act == "" || len(selection) == 0 {
		return false
	}
	bar, _ := n.Props["bar"].([]any)
	return slices.ContainsFunc(bar, func(v any) bool { return tableButton(v, act) })
}
