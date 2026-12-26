//go:build linux

package multigate

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/nodegrant"
	"github.com/rainchan/webmux/internal/fleetpubipc"
)

func TestNodeSelectionTwoPhaseAuthorization(t *testing.T) {
	for _, kind := range []string{"active", "missing", "wrong-run", "revoked", "foreign", "status-denied"} {
		t.Run(kind, func(t *testing.T) {
			service, stop := context.WithCancel(context.Background())
			defer stop()
			const generation = "00000000000000000000000000000001"
			account := nodegrant.Account{Name: "user-b", UID: 16701, GID: 16702}
			i := &adapterInventory{owner: account, done: make(chan struct{})}
			g := &NodeGrantTerminals{node: "node-b", inventory: i, items: make(map[grantTerminalKey]*grantTerminal)}
			p, err := fleetpubipc.New(service, generation)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			var child *os.File
			if err := p.StartChild(func(f *os.File) error {
				fd, err := syscall.Dup(int(f.Fd()))
				if err == nil {
					child = os.NewFile(uintptr(fd), "fixture-worker")
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			defer child.Close()
			var lease *fleetpubipc.Lease
			receiver := &fleetpubipc.Receiver{}
			if err := p.HandoffNode(func(life context.Context, generation string, fd *os.File) error {
				var err error
				lease, err = receiver.Start(life, generation, fd)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			frame := func(f fleetpubipc.Frame) error {
				p, e := fleetpubipc.EncodeFrame(f)
				if e != nil {
					return e
				}
				_, e = child.Write(p)
				return e
			}
			if err := frame(fleetpubipc.Frame{Kind: fleetpubipc.Hello, Generation: generation}); err != nil {
				t.Fatal(err)
			}
			spec := multiregistry.DataSpec{Worker: "node-b", Principal: "grant-b", Terminal: "terminal-b", RunGeneration: "run-b", SourceIP: netip.MustParseAddr("192.0.2.42")}
			checks, posts := 0, 0
			n := &NodeSelection{
				grants: g, lease: lease, busy: make(chan struct{}, 1),
				worker: fleetpubipc.WorkerIdentity{Name: account.Name, UID: account.UID, GID: account.GID, Generation: generation},
				check: func(_ context.Context, s multiregistry.DataSpec, u User, gen string) (string, error) {
					checks++
					if s != spec || u.Name != account.Name || gen != generation || kind == "status-denied" {
						return "", errors.New("status not current")
					}
					return "/private/synthetic.sock", nil
				},
				post: func(ctx context.Context, _, g, terminal, run string) error {
					posts++
					if ctx.Err() != nil || g != generation || terminal != spec.Terminal || run != spec.RunGeneration {
						t.Fatal("unbound FD5 request")
					}
					switch kind {
					case "missing":
						return nil
					case "revoked":
						i.mu.Lock()
						close(i.done)
						i.done = make(chan struct{})
						i.mu.Unlock()
					case "wrong-run":
						run = "other-run"
					}
					return frame(fleetpubipc.Frame{Kind: fleetpubipc.Live, Sequence: 1, Terminal: terminal, Run: run})
				},
			}
			if _, err := g.Policy(service, spec.Principal, spec.Terminal); err == nil {
				t.Fatal("unpublished terminal already visible")
			}
			if kind == "foreign" {
				spec.Principal = "foreign-grant"
			}
			ctx, cancel := context.WithTimeout(service, 500*time.Millisecond)
			if kind == "missing" {
				cancel()
				ctx, cancel = context.WithTimeout(service, 30*time.Millisecond)
			}
			err = n.Select(ctx, spec)
			cancel() // browser lifetime is separate from authoritative publication
			result, policyErr := g.Policy(service, spec.Principal, spec.Terminal)
			if kind == "active" {
				if err != nil || policyErr != nil || checks != 2 || posts != 1 || result.Lifetime.Err() != nil {
					t.Fatalf("normal selection failed: %v %v %d %d", err, policyErr, checks, posts)
				}
				if err := n.Select(service, spec); err != nil || posts != 1 {
					t.Fatalf("existing live terminal was sent a second POST: %v", err)
				}
				if err := frame(fleetpubipc.Frame{Kind: fleetpubipc.End, Sequence: 2, Terminal: spec.Terminal, Run: spec.RunGeneration}); err != nil {
					t.Fatal(err)
				}
				select {
				case <-result.Lifetime.Done():
				case <-time.After(time.Second):
					t.Fatal("run end did not revoke")
				}
				if _, err := g.Policy(service, spec.Principal, spec.Terminal); err == nil {
					t.Fatal("retired exact run still authorized")
				}
			} else if err == nil || policyErr == nil || (kind == "foreign" || kind == "status-denied") && posts != 0 {
				t.Fatalf("invalid selection not refused: %v %v %d", err, policyErr, posts)
			}
		})
	}
}

func TestNodeSelectionStatusDerivesFD5FromOrdinarySocket(t *testing.T) {
	gen := "00000000000000000000000000000001"
	owner := User{UID: 1001, GID: 1001, Name: "fixture"}
	spec := multiregistry.DataSpec{SourceIP: netip.MustParseAddr("192.0.2.42")}
	path := "/run/webmux-multi/workers/1001-" + gen + ".sock"
	n := &NodeBrokerLookup{dir: "/run/webmux-multi/workers", launcher: nodeLauncherFunc(func(_ context.Context, q LaunchRequest) (LaunchReply, error) {
		if q.Op != "status" || q.UID != owner.UID || q.Username != owner.Name || q.Generation != gen || q.RemoteAddr != spec.SourceIP.String() {
			t.Fatal("authority or source drift")
		}
		return LaunchReply{OK: true, UID: owner.UID, GID: owner.GID, Username: owner.Name, Generation: gen, WorkerSocket: path}, nil
	})}
	got, err := n.checkSelectionWorker(context.Background(), spec, owner, gen)
	want := "/run/webmux-multi/node-workers/1001-" + gen + ".sock"
	if err != nil || got != want {
		t.Fatalf("ordinary broker status did not bind FD5: %q %v", got, err)
	}
	path = want
	if _, err := n.checkSelectionWorker(context.Background(), spec, owner, gen); err == nil {
		t.Fatal("direct broker substitution of FD5 path accepted")
	}
}
