//go:build linux

package nodegrant

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const validFile = `{"node":"B","grants":[{"controller":"master","issuer":"https://issuer.example/tenant","subject":"exact","id":"opaque","name":"linux-user","uid":1050,"gid":1051}]}`

func fixtureLookup(_ context.Context, a Account) (Account, Account, error) { return a, a, nil }

func TestGrantInventory(t *testing.T) {
	ctx := context.Background()
	i, e := New("B")
	if e != nil {
		t.Fatal(e)
	}
	if err := i.replaceJSON([]byte(validFile)); err != nil {
		t.Fatal(err)
	}
	id, ok := i.Resolve(Identity{"master", "https://issuer.example/tenant", "exact"})
	if !ok || id != "opaque" {
		t.Fatal("exact binding unavailable")
	}
	for _, k := range []Identity{{"other", "https://issuer.example/tenant", "exact"}, {"master", "https://issuer.example/tenant/", "exact"}, {"master", "https://issuer.example/tenant", "Exact"}} {
		if _, ok := i.Resolve(k); ok {
			t.Fatal("imprecise binding")
		}
	}
	if _, _, e = i.Check(ctx, "A", id, fixtureLookup); e == nil {
		t.Fatal("wrong node")
	}
	ticket, _, e := i.Check(ctx, "B", id, fixtureLookup)
	if e != nil {
		t.Fatal(e)
	}
	done, e := i.Register(ticket)
	if e != nil {
		t.Fatal(e)
	}
	if e = i.replaceJSON([]byte(validFile)); e != nil {
		t.Fatal(e)
	}
	select {
	case <-done:
		t.Fatal("identical reload revoked valid grant")
	default:
	}
	if e = i.replaceJSON([]byte(`{"node":"B","grants":[]}`)); e != nil {
		t.Fatal(e)
	}
	select {
	case <-done:
	default:
		t.Fatal("removal did not revoke live grant")
	}
	if e = i.replaceJSON([]byte(validFile)); e != nil {
		t.Fatal(e)
	}
	if _, e = i.Register(ticket); e == nil {
		t.Fatal("re-add resurrected revoked handle")
	}
	for _, bad := range []string{
		strings.Replace(validFile, `"uid":1050`, `"uid":0`, 1),
		strings.Replace(validFile, `"uid":1050`, `"uid":1,"uid":1050`, 1),
		strings.Replace(validFile, `"uid":1050`, `"UID":1050`, 1),
		strings.Replace(validFile, `"uid":1050`, `"uid":null`, 1),
		strings.Replace(validFile, `"node":"B"`, `"node":"A"`, 1),
		strings.Replace(validFile, `"grants":[`, `"grants":null,"redundant":[`, 1),
		validFile + "{}",
	} {
		if e = i.replaceJSON([]byte(bad)); e == nil {
			t.Fatal("unsafe inventory accepted", bad)
		}
		if _, ok := i.Resolve(Identity{"master", "https://issuer.example/tenant", "exact"}); ok {
			t.Fatal("unsafe reload retained authorization")
		}
	}
}
func TestConcurrentReloadAndNSSDenial(t *testing.T) {
	i, e := New("B")
	if e != nil {
		t.Fatal(e)
	}
	if e = i.replaceJSON([]byte(validFile)); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	for _, bad := range []CheckAccount{
		func(context.Context, Account) (Account, Account, error) { return Account{}, Account{}, errDenied },
		func(_ context.Context, a Account) (Account, Account, error) {
			b := a
			b.Name = "ambiguous-alias"
			return a, b, nil
		},
	} {
		if _, _, e = i.Check(ctx, "B", "opaque", bad); e == nil {
			t.Fatal("missing/ambiguous NSS accepted")
		}
	}
	entered, release := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, _, err := i.Check(ctx, "B", "opaque", func(_ context.Context, a Account) (Account, Account, error) {
			close(entered)
			<-release
			return a, a, nil
		})
		result <- err
	}()
	<-entered
	if e = i.replaceJSON([]byte(strings.Replace(validFile, `"gid":1051`, `"gid":1052`, 1))); e != nil {
		t.Fatal(e)
	}
	close(release)
	if <-result == nil {
		t.Fatal("stale in-flight lookup registered")
	}
}
func TestProtectedPathRefusesUnsafe(t *testing.T) {
	base := t.TempDir()
	file := filepath.Join(base, "inventory")
	if err := os.WriteFile(file, []byte(validFile), 0600); err != nil {
		t.Fatal(err)
	}
	sym := filepath.Join(base, "link")
	if err := os.Symlink(file, sym); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"inventory", sym, file, base, base + "/../" + filepath.Base(base) + "/inventory"} {
		if _, err := protectedFile(p); err == nil {
			t.Fatal("unsafe path accepted", p)
		}
	}
}
