package session

import (
	"strconv"
	"strings"
)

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
