//go:build linux

package multigate

import (
	"context"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

func TestCoordinatorPresenceBoundToVerifiedSession(t *testing.T) {
	svc, stop := context.WithCancel(context.Background())
	defer stop()
	origin, _ := url.Parse("https://coordinator.example")
	base, _ := webbase.Parse("/lab")
	c := newCoordinatorSessions(svc, origin, base, nil)
	f, err := multiregistry.NewPrivateFleet("/lab", []multiregistry.Enrollment{{
		Worker: multiregistry.Worker{ID: "node", Label: "Lab Node"}, ControlDigest: [32]byte{1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	h, err := f.StartPresenceHub(svc)
	if err != nil {
		t.Fatal(err)
	}
	actor := verifiedActor{issuer: "https://issuer.example", subject: "verified-user"}
	resp := httptest.NewRecorder()
	if err = c.create(resp, actor, netip.MustParseAddr("192.0.2.1")); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", origin.String()+"/lab/test", nil)
	req.RemoteAddr = "192.0.2.1:1222"
	req.Header.Set("Origin", origin.String())
	calls := 0
	policy := func(_ context.Context, issuer, subject string) ([]string, context.Context, error) {
		calls++
		if issuer != actor.issuer || subject != actor.subject {
			t.Fatal("unexpected actor")
		}
		return []string{"node"}, svc, nil
	}
	if _, err = c.SubscribePresence(req, h, policy); err == nil || calls != 0 {
		t.Fatal("unauthenticated policy invocation")
	}
	req.AddCookie(resp.Result().Cookies()[0])
	req.Header.Set("Origin", "https://invalid.example")
	if _, err = c.SubscribePresence(req, h, policy); err == nil || calls != 0 {
		t.Fatal("cross-origin policy invocation")
	}
	req.Header.Set("Origin", origin.String())
	req.RemoteAddr = "192.0.2.2:1222"
	req.Header.Set("X-Forwarded-For", "192.0.2.1")
	if _, err = c.SubscribePresence(req, h, policy); err == nil || calls != 0 {
		t.Fatal("unexpected source policy invocation")
	}
	req.RemoteAddr = "192.0.2.1:1222"
	out, err := c.SubscribePresence(req, h, policy)
	if err != nil || calls != 1 {
		t.Fatalf("%v %d", err, calls)
	}
	select {
	case update := <-out:
		if len(update) != 1 || update[0].ID != "node" {
			t.Fatal(update)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no initial presence")
	}
	_, session := c.session(req)
	session.cancel()
	select {
	case _, ok := <-out:
		if ok {
			t.Fatal("not closed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("session cancellation did not close")
	}
}
