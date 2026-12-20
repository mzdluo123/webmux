//go:build linux

package multigate

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
)

func TestManagedEmbeddedBootBurstIsSeparateFromWorkerSlots(t *testing.T) {
	g, _ := gatewayFixture(t, true)
	const addr = "198.51.100.1:1"
	cookie := login(t, g, "alice", addr)
	probe := "/_app/immutable/chunks/entry-Ab0c.js"
	g.opt.Permitted = TerminalRoutes
	var responses atomic.Int32
	g.opt.EmbeddedBundle = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != probe {
			t.Errorf("unexpected bundle path %q", r.URL.Path)
		}
		responses.Add(1)
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.WriteHeader(http.StatusOK)
	}
	g.mu.Lock()
	session := g.sessions[cookie.Value]
	session.active = 32
	g.active[session.user.UID] = 64
	g.mu.Unlock()
	if got := request(g, "GET", probe, "", "", addr, nil); got.Code != 401 {
		t.Fatalf("bundle not protected before auth: %d", got.Code)
	}
	if got := request(g, "GET", "/_app/immutable/chunks/user.html", "", "", addr, cookie); got.Code != 404 {
		t.Fatalf("non-bundle path routed to embedded responder: %d", got.Code)
	}
	var work sync.WaitGroup
	for range 108 {
		work.Go(func() {
			got := request(g, "GET", probe, "", "", addr, cookie)
			if got.Code != 200 || got.Header().Get("Cache-Control") != "no-store" ||
				got.Header().Get("X-Content-Type-Options") != "nosniff" || got.Header().Get("Set-Cookie") != "" {
				t.Errorf("unexpected protected embedded response %d", got.Code)
			}
		})
	}
	work.Wait()
	if responses.Load() != 108 {
		t.Fatalf("got %d immutable responses, want 108", responses.Load())
	}
	if got := request(g, "GET", "/", "", "", addr, cookie); got.Code != 429 {
		t.Fatalf("private worker slot limit changed: %d", got.Code)
	}
}
