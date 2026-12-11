//go:build linux || darwin

package procpeek

import "testing"

func TestTreeOwnerFailsClosedOnMissingOrZombiePeer(t *testing.T) {
	table := Table{
		100: {PPID: 1, State: 'S', SID: 100},
		200: {PPID: 1, State: 'Z', SID: 200},
	}
	leaders := map[int]string{500: "sess-a"}

	if id, inside := TreeOwner(table, 0, 10, leaders); !inside || id != "" {
		t.Fatalf("pid=0: got (%q, %v), want (\"\", true)", id, inside)
	}
	if id, inside := TreeOwner(table, 999, 10, leaders); !inside || id != "" {
		t.Fatalf("missing pid: got (%q, %v), want (\"\", true)", id, inside)
	}
	if id, inside := TreeOwner(table, 200, 10, leaders); !inside || id != "" {
		t.Fatalf("zombie pid: got (%q, %v), want (\"\", true)", id, inside)
	}
	if id, inside := TreeOwner(table, 100, 10, leaders); inside || id != "" {
		t.Fatalf("healthy outside pid: got (%q, %v), want (\"\", false)", id, inside)
	}
}
