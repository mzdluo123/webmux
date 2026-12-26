//go:build linux

package nodegrant

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/rainchan/webmux/internal/fleetbootstrap"
)

func TestFleetNodeProtectedInventory(t *testing.T) {
	p := os.Getenv("WEBMUX_FLEET_POLICY_TEST_DIR")
	if os.Geteuid() != 0 || p == "" {
		t.Skip("explicit root-owned isolated fixture dir required")
	}
	const uid, gid = 65534, 65534
	d, err := os.MkdirTemp(p, "node-policy-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	if err := os.Chmod(d, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string, mode os.FileMode) string {
		f := filepath.Join(d, name)
		if err := os.WriteFile(f, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(f, 0, gid); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(f, mode); err != nil {
			t.Fatal(err)
		}
		return f
	}
	inventory := write("grants.json", `{"node":"node-a","grants":[]}`, 0640)
	config := write("node.json", `{"version":1}`, 0640)
	rootOnly := write("root.json", `{"node":"node-a","grants":[]}`, 0600)
	i, err := New("node-a")
	if err != nil {
		t.Fatal(err)
	}
	if i.ReloadFile(inventory) == nil || i.ReloadFile(rootOnly) != nil || i.ReloadNodeFile(inventory, gid) != nil || i.ReloadNodeFile(rootOnly, gid) == nil {
		t.Fatal("stock root-only or opt-in group projection changed")
	}
	alias := filepath.Join(d, "linked.json")
	if err := os.Symlink(inventory, alias); err != nil {
		t.Fatal(err)
	}
	if _, err := fleetbootstrap.ReadNodePolicyFile(alias, gid, 8192); err == nil {
		t.Fatal("symlink accepted")
	}
	for _, f := range []string{inventory, config} {
		for _, op := range []string{`test -r "$1" && ! test -w "$1"`, `! (printf 'changed' > "$1")`} {
			cmd := exec.CommandContext(context.Background(), "/bin/sh", "-ec", op, "sh", f)
			cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: gid, Groups: []uint32{}}}
			if err := cmd.Run(); err != nil {
				t.Fatalf("dropped policy mode check failed: %v", err)
			}
		}
	}
}
