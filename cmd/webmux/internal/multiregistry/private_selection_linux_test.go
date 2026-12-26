//go:build linux

package multiregistry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/session"
)

type selectionProbe struct{ start, stop int }

func (p *selectionProbe) TrackSelectedRun(*session.Session, string) error {
	p.start++
	return ErrAttachment
}
func (p *selectionProbe) StopSelectedRun(terminal, run string) error {
	if terminal != "pty" || run != "run" {
		return ErrAttachment
	}
	p.stop++
	return nil
}

func TestPrivateSelectionRejectsBrowserAndAbsentRun(t *testing.T) {
	const gen = "0123456789abcdef0123456789abcdef"
	target := PrivateWorkerSelectionPath + "?worker=" + gen + "&terminal=pty&run=run"
	var probe selectionProbe
	lookups := 0
	lookup := func(string) (*session.Session, error) {
		lookups++
		return nil, ErrAttachment
	}
	check := func(method, path, header string, peer bool, want int) {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		r.Host = privateWorkerHost
		if header != "" {
			r.Header.Set(header, "fixture")
		}
		if peer {
			r = r.WithContext(context.WithValue(r.Context(), privateWorkerPeer{}, true))
		}
		w := httptest.NewRecorder()
		privateWorkerSelection(w, r, gen, lookup, &probe, make(chan struct{}, 1))
		if w.Code != want {
			t.Fatalf("selection %s got %d, want %d", method, w.Code, want)
		}
	}
	check("POST", target, "", false, http.StatusNotFound)
	for _, header := range []string{"Origin", "Cookie", "Authorization", "Sec-Fetch-Site"} {
		check("POST", target, header, true, http.StatusNotFound)
	}
	check("GET", target, "", true, http.StatusNotFound)
	check("POST", target+"&terminal=other", "", true, http.StatusNotFound)
	check("POST", target+"&grant=other", "", true, http.StatusNotFound)
	check("POST", strings.Replace(target, gen, strings.Repeat("a", 32), 1), "", true, http.StatusNotFound)
	if lookups != 0 || probe.start != 0 || probe.stop != 0 {
		t.Fatal("rejected requests touched session or publication state")
	}
	check("POST", target, "", true, http.StatusNotFound)
	check("DELETE", target, "", true, http.StatusNoContent)
	if lookups != 1 || probe.start != 0 || probe.stop != 1 {
		t.Fatal("missing-session selection or exact withdrawal did not preserve state")
	}
}
