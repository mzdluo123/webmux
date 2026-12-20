//go:build linux

package multigate

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

type nodeLauncherFunc func(context.Context, LaunchRequest) (LaunchReply, error)

func (f nodeLauncherFunc) Call(ctx context.Context, q LaunchRequest) (LaunchReply, error) {
	return f(ctx, q)
}

func TestNodeBrokerAuthorizesExactExistingTerminalWithoutLogin(t *testing.T) {
	ctx := context.Background()
	uidA := uint32(11001)
	uidB := uint32(11002)
	aLifetime, revokeA := context.WithCancel(ctx)
	defer revokeA()
	bLifetime, revokeB := context.WithCancel(ctx)
	defer revokeB()
	d := t.TempDir()
	runA, runB := "run-a", "run-b"
	generationA, generationB := strings.Repeat("a", 32), strings.Repeat("b", 32)
	a := LocalTerminalGrant{NodeID: "node-a", Subject: "opaque-a", Owner: User{uidA, 41001, "local-a"}, WorkerGeneration: generationA, TerminalID: "tty-a", RunGeneration: runA, Lifetime: aLifetime}
	b := LocalTerminalGrant{NodeID: "node-b", Subject: "opaque-b", Owner: User{uidB, 41002, "local-b"}, WorkerGeneration: generationB, TerminalID: "tty-b", RunGeneration: runB, Lifetime: bLifetime}
	policy := func(_ context.Context, subject, terminal string) (LocalTerminalGrant, error) {
		for _, x := range []LocalTerminalGrant{a, b} {
			if x.Subject == subject && x.TerminalID == terminal {
				return x, nil
			}
		}
		return LocalTerminalGrant{}, errors.New("not granted")
	}
	source := netip.MustParseAddr("2001:db8::52")
	calls := 0
	changed := false
	launch := nodeLauncherFunc(func(_ context.Context, q LaunchRequest) (LaunchReply, error) {
		calls++
		if q.Op != "status" || q.Mode != "" || q.Password != "" || q.RemoteAddr != source.String() {
			t.Fatalf("unexpected broker request %+v", q)
		}
		for i, x := range []LocalTerminalGrant{a, b} {
			if q.Generation == x.WorkerGeneration && q.Username == x.Owner.Name && q.UID == x.Owner.UID {
				v := LaunchReply{OK: true, UID: x.Owner.UID, GID: x.Owner.GID, Username: x.Owner.Name, Generation: x.WorkerGeneration, WorkerSocket: filepath.Join(d, []string{"11001", "11002"}[i]+"-"+x.WorkerGeneration+".sock")}
				if changed {
					v.GID++
				}
				return v, nil
			}
		}
		return LaunchReply{}, errors.New("identity missing")
	})
	nodeA := &NodeBrokerLookup{node: "node-a", dir: d, launcher: launch, policy: policy}
	nodeB := &NodeBrokerLookup{node: "node-b", dir: d, launcher: launch, policy: policy}
	specA := multiregistry.DataSpec{SourceIP: source, Worker: "node-a", Principal: a.Subject, Terminal: a.TerminalID, RunGeneration: a.RunGeneration}
	specB := multiregistry.DataSpec{SourceIP: source, Worker: "node-b", Principal: b.Subject, Terminal: b.TerminalID, RunGeneration: b.RunGeneration}
	unsigned := specA
	unsigned.SourceIP = netip.Addr{}
	if _, e := nodeA.ResolveAttached(ctx, unsigned); e == nil {
		t.Fatal("non-attested source accepted")
	}
	unsigned.SourceIP = netip.MustParseAddr("127.0.0.1")
	if _, e := nodeA.ResolveAttached(ctx, unsigned); e == nil {
		t.Fatal("loopback substituted for source")
	}
	if _, e := nodeA.ResolveAttached(ctx, specB); e == nil {
		t.Fatal("wrong destination accepted")
	}
	wrong := specA
	wrong.Principal = b.Subject
	if _, e := nodeA.ResolveAttached(ctx, wrong); e == nil {
		t.Fatal("foreign subject accepted")
	}
	wrong = specA
	wrong.RunGeneration = runB
	if _, e := nodeA.ResolveAttached(ctx, wrong); e == nil {
		t.Fatal("foreign PTY generation accepted")
	}
	if calls != 0 {
		t.Fatal("untrusted targets reached the broker")
	}
	op, e := nodeA.ResolveAttached(ctx, specA)
	if e != nil || op.owner.UID != uidA || op.Binding().RunGeneration != runA {
		t.Fatal("exact owner A didn't open", e)
	}
	if _, e = nodeB.ResolveAttached(ctx, specB); e != nil {
		t.Fatal("exact owner B didn't open", e)
	}
	if _, e = nodeA.ResolveAttached(ctx, specA); e != nil || calls != 3 {
		t.Fatal("fresh broker status not performed", e, calls)
	}
	changed = true
	if _, e = nodeA.ResolveAttached(ctx, specA); e == nil {
		t.Fatal("changed principal/GID accepted")
	}
	changed = false
	revokeA()
	select {
	case <-op.Lifetime().Done():
	default:
		t.Fatal("known node revocation did not invalidate existing proof")
	}
	if _, e = nodeA.ResolveAttached(ctx, specA); e == nil {
		t.Fatal("revoked grant opened")
	}
	if _, e = nodeB.ResolveAttached(ctx, specB); e != nil {
		t.Fatal("node A revoke changed node B", e)
	}
	if calls != 5 {
		t.Fatalf("unexpected broker calls %d", calls)
	}
}
