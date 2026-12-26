package session

import (
	"math"
	"slices"

	"github.com/rainchan/webmux/internal/contract"
)

// A picker has one catalog; order is only a view of it. omp can repeat
// upserts and deletions relative to the last whole catalog. They are commands,
// not persistent props: snapshots must not reapply an old change. The raw set
// delta still goes to live clients, avoiding a full catalog per keystroke.
type surfaceCatalogPatch struct {
	rows  []any
	index map[string]int
	add   []any
	del   []any
	delta int
}

// Consume catalog fields from a decoded operation. Do not touch the live
// rows or index until the entire set, including other fields, fits.
func (n *surfaceNode) prepareCatalog(props map[string]any) (*surfaceCatalogPatch, bool) {
	if order := props["order"]; order != nil {
		if _, ok := order.([]any); !ok {
			return nil, false
		}
	}
	base, replace := props["items"]
	add, aok := props["itemsAdd"].([]any)
	del, dok := props["itemsDel"].([]any)
	if !aok && props["itemsAdd"] != nil || !dok && props["itemsDel"] != nil {
		return nil, false
	}
	delete(props, "itemsAdd")
	delete(props, "itemsDel")
	if !replace && !aok && !dok {
		return nil, true
	}
	delete(props, "items")
	c := &surfaceCatalogPatch{add: add, del: del}
	if replace {
		var ok bool
		c.rows, ok = base.([]any)
		if !ok && base != nil {
			return nil, false
		}
		if n.Props != nil {
			c.delta = surfacePropSize("items", base) - surfacePropSize("items", n.Props["items"])
		}
		c.index = make(map[string]int, len(c.rows))
		for i, row := range c.rows {
			id := surfaceString(surfaceObject(row)["id"])
			if _, exists := c.index[id]; exists || id == "" {
				return nil, false
			}
			c.index[id] = i
		}
	} else {
		c.rows, _ = n.Props["items"].([]any)
		c.index = n.itemIndex
	}
	if !aok && !dok {
		return c, true
	}
	if c.rows == nil {
		c.rows = []any{}
		c.index = make(map[string]int, len(add))
		c.delta += surfacePropSize("items", c.rows)
	}
	// Only charge changed rows, including the exact change in separators.
	count := len(c.rows)
	seen := make(map[string]bool, len(add)+len(del))
	for _, row := range add {
		id := surfaceString(surfaceObject(row)["id"])
		if id == "" || seen[id] {
			return nil, false
		}
		seen[id] = true
		c.delta += len(contract.SurfaceBody(row))
		if i, exists := c.index[id]; exists {
			c.delta -= len(contract.SurfaceBody(c.rows[i]))
		} else {
			count++
		}
	}
	for _, raw := range del {
		id := surfaceString(raw)
		if id == "" || seen[id] {
			return nil, false
		}
		seen[id] = true
		if i, exists := c.index[id]; exists {
			c.delta -= len(contract.SurfaceBody(c.rows[i]))
			count--
		}
	}
	c.delta += max(0, count-1) - max(0, len(c.rows)-1)
	return c, true
}

func (c *surfaceCatalogPatch) apply(n *surfaceNode) {
	for _, row := range c.add {
		id := surfaceObject(row)["id"].(string)
		if i, exists := c.index[id]; exists {
			c.rows[i] = row
		} else {
			c.index[id] = len(c.rows)
			c.rows = append(c.rows, row)
		}
	}
	first := len(c.rows)
	for _, raw := range c.del {
		id := raw.(string)
		if i, exists := c.index[id]; exists {
			delete(c.index, id)
			c.rows[i] = nil
			first = min(first, i)
		}
	}
	if first < len(c.rows) {
		tail := slices.DeleteFunc(c.rows[first:], func(row any) bool { return row == nil })
		c.rows = c.rows[:first+len(tail)]
		if cap(c.rows) > 4*len(c.rows) {
			// Do not pin a large backing store or index after removals.
			c.rows = slices.Clone(c.rows)
			c.index = make(map[string]int, len(c.rows))
			first = 0
		}
		for i, row := range c.rows[first:] {
			c.index[surfaceObject(row)["id"].(string)] = first + i
		}
	}
	n.itemIndex = c.index
	if c.rows == nil {
		delete(n.Props, "items")
	} else {
		n.Props["items"] = c.rows
	}
}

// A range covers the entire mounted span (including overscan), but at least
// one entry must fall outside the slice the program has already supplied.
func (n *surfaceNode) validRange(e surfaceEvent) bool {
	if len(e) != 5 || n.Props["flow"] == "up" || n.Props["layout"] == "tiles" {
		return false
	}
	w := surfaceObject(n.Props["window"])
	at, aok := w["at"].(float64)
	size, sok := w["size"].(float64)
	from, fok := e["from"].(float64)
	to, tok := e["to"].(float64)
	if !aok || !sok || !fok || !tok || at != math.Trunc(at) || size != math.Trunc(size) ||
		from != math.Trunc(from) || to != math.Trunc(to) || at < 0 || size > 1<<20 ||
		from < 0 || to <= from || to > size {
		return false
	}
	order, ordered := n.Props["order"].([]any)
	count := len(n.itemIndex)
	if ordered {
		count = len(order)
	}
	end := at + float64(count)
	if end > size || (from >= at && to <= end) {
		return false
	}
	for _, id := range order {
		if surfaceString(id) == "" {
			return false
		}
	}
	return true
}

func (n *surfaceNode) pickerAction(act, value string) bool {
	if value == "" {
		confirm := surfaceObject(n.Props["confirm"])
		if confirm != nil && (act == "cancel" || confirm["act"] == act || (confirm["act"] == nil && act == "confirm")) {
			return surfaceEnabled(confirm)
		}
		for _, key := range []string{"actions", "headActions"} {
			actions, _ := n.Props[key].([]any)
			for _, raw := range actions {
				action := surfaceObject(raw)
				if action["id"] == act {
					return surfaceEnabled(action)
				}
			}
		}
		return act == "close"
	}
	switch act {
	case "scope":
		// omp's provider rail omits its implicit reset target. Never
		// override an explicit disabled/hidden all option.
		scopes, _ := n.Props["scopes"].([]any)
		available := false
		for _, raw := range scopes {
			scope := surfaceObject(raw)
			if scope["id"] == value {
				return surfaceEnabled(scope)
			}
			available = available || surfaceString(scope["id"]) != "" && surfaceEnabled(scope)
		}
		return value == "all" && n.Props["scopeStyle"] == "rail" && available
	case "tab":
		return surfaceOption(n.Props["tabs"], "id", value)
	case "strip":
		strip := surfaceObject(n.Props["strip"])
		return surfaceEnabled(strip) && surfaceOption(strip["items"], "id", value)
	case "level":
		level := surfaceObject(n.Props["level"])
		return surfaceEnabled(level) && surfaceOption(level["steps"], "id", value)
	}
	return false
}
