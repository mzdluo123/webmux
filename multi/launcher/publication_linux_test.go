//go:build linux

package launcher

import (
	"context"
	"os"
	"os/exec"
	"testing"

	"github.com/rainchan/webmux/internal/fleetpubipc"
)

func TestPublicationSupervisorStockNoExtraDescriptor(t *testing.T) {
	f, err := os.Open("/dev/null")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	cmd := exec.Command("/bin/true")
	cmd.ExtraFiles = []*os.File{f, f}
	if err := startPublicationSupervisor(nil, cmd); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if len(cmd.ExtraFiles) != 2 {
		t.Fatal("stock descriptor table changed")
	}
}

func TestPublicationSupervisorRejectsMissingFD5(t *testing.T) {
	p, err := fleetpubipc.New(context.Background(), "00000000000000000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	cmd := exec.Command("/bin/true")
	cmd.ExtraFiles = make([]*os.File, 2)
	if err := startPublicationSupervisor(p, cmd); err == nil || cmd.Process != nil {
		t.Fatal("misaligned optional FD6 allowed")
	}
}
