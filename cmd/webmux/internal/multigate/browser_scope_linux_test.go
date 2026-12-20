//go:build linux

package multigate

import (
	"net/url"
	"testing"

	"github.com/rainchan/webmux/internal/webbase"
)

func TestBrowserScopeSeparatesVerifiedActorAndWorkerLifetime(t *testing.T) {
	t.Parallel()
	g := Gateway{gateOrigin: &url.URL{Scheme: "https", Host: "fleet.example"}, base: "/lab", browserScopeKey: [32]byte{1}}
	user := User{Name: "fixture"}
	actor := verifiedActor{issuer: "https://issuer.example", subject: "synthetic-a"}
	lookup := func(a verifiedActor, gen string) string {
		t.Helper()
		scope, ok := g.browserScope(a, user, gen)
		if !ok || !webbase.ValidBrowserScope(scope) {
			t.Fatal("scope must be opaque and canonical")
		}
		return scope
	}
	first := lookup(actor, "generation-one")
	if first != lookup(actor, "generation-one") {
		t.Fatal("same verified identity and worker changed scope")
	}
	next := actor
	next.subject = "synthetic-b"
	if first == lookup(next, "generation-one") || first == lookup(actor, "generation-two") {
		t.Fatal("subject change or retired worker reused scope")
	}
	g.base = "/other"
	if first == lookup(actor, "generation-one") {
		t.Fatal("deployment path reused scope")
	}
	if lookup(verifiedActor{}, "generation-one") == lookup(verifiedActor{}, "generation-one") {
		t.Fatal("two independent PAM sessions reused scope")
	}
}
