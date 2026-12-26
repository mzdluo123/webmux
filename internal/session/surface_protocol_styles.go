package session

import (
	"encoding/json"
	"regexp"
	"slices"

	"github.com/rainchan/webmux/internal/contract"
)

var surfaceSheetName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type surfaceSheet struct {
	SF   string `json:"sf"`
	Name string `json:"name"`
	CSS  string `json:"css"`
}

func (s surfaceSheet) message() surfaceMessage {
	return surfaceMessage{Verb: "s", Body: contract.SurfaceBody(s)}
}

func (h *surfaceHost) stylesheet(raw []byte, reply func([]byte), publish func([]surfaceMessage)) {
	var sheet surfaceSheet
	if json.Unmarshal(raw, &sheet) != nil || !surfaceSheetName.MatchString(sheet.Name) {
		h.failure(reply, "invalid stylesheet")
		return
	}
	if sheet.SF == "" {
		if live := h.visible(); live != nil {
			sheet.SF = live.open.ID
		}
	}
	slot, d := h.find(sheet.SF)
	if d == nil {
		h.failure(reply, "unknown surface")
		return
	}
	i := slices.IndexFunc(d.sheets, func(s surfaceSheet) bool { return s.Name == sheet.Name })
	cssDelta := len(sheet.CSS)
	msg := sheet.message()
	delta := 0
	if sheet.CSS != "" {
		delta = len(msg.Body)
	}
	if i >= 0 {
		cssDelta -= len(d.sheets[i].CSS)
		delta -= len(d.sheets[i].message().Body)
	} else if sheet.CSS == "" {
		return
	}
	if d.cssBytes+cssDelta > 256<<10 || !h.fits(delta, 0) {
		h.failure(reply, "stylesheet limit")
		return
	}
	switch {
	case sheet.CSS == "":
		d.sheets = slices.Delete(d.sheets, i, i+1)
	case i >= 0:
		d.sheets[i] = sheet
	default:
		d.sheets = append(d.sheets, sheet)
	}
	d.size += delta
	d.cssBytes += cssDelta
	if h.projected(slot) {
		h.emit([]surfaceMessage{msg}, publish)
	}
}
