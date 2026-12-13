package wire

import (
	"testing"

	"github.com/rainchan/webmux/internal/hoststat"
)

func TestHealthMapsPlatformMetrics(t *testing.T) {
	win := Health(3, hoststat.Snapshot{
		CPU:    &hoststat.CPU{Percent: 24.5, CPUs: 16},
		Memory: &hoststat.Memory{Total: 32 << 30, Available: 18 << 30},
		Swap:   &hoststat.Swap{Total: 8 << 30, Used: 1 << 30},
	})
	if !win.OK || win.Sessions != 3 || win.Load != nil {
		t.Fatalf("unexpected windows health header: %+v", win)
	}
	if win.CPU == nil || win.CPU.Percent != 24.5 || win.CPU.CPUs != 16 {
		t.Fatalf("unexpected windows cpu: %+v", win.CPU)
	}
	if win.Memory == nil || win.Memory.Total != 32<<30 || win.Memory.Available != 18<<30 {
		t.Fatalf("unexpected windows memory: %+v", win.Memory)
	}
	if win.Swap == nil || win.Swap.Total != 8<<30 || win.Swap.Used != 1<<30 {
		t.Fatalf("unexpected windows swap: %+v", win.Swap)
	}

	wsl := Health(2, hoststat.Snapshot{
		Load:   &hoststat.Load{One: 0.75, Five: 0.5, Fifteen: 0.25, CPUs: 8},
		Memory: &hoststat.Memory{Total: 16 << 30, Available: 10 << 30},
	})
	if wsl.CPU != nil || wsl.Swap != nil {
		t.Fatalf("expected nil cpu/swap on linux snapshot: %+v", wsl)
	}
	if wsl.Load == nil || wsl.Load.One != 0.75 || wsl.Load.CPUs != 8 {
		t.Fatalf("unexpected linux load: %+v", wsl.Load)
	}
}
