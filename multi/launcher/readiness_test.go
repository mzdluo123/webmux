//go:build linux

package launcher

import (
	"os"
	"testing"
	"time"
)

func TestPrivateWorkerReadiness(t *testing.T) {
	for _, tc := range []struct {
		label string
		bytes string
		live  bool
		want  byte
	}{
		{"ready", "Y", false, 'Y'},
		{"home", "H", false, 'H'},
		{"router", "R", false, 'R'},
		{"untrusted", "D", false, 'X'},
		{"eof", "", false, 'X'},
		{"timeout", "", true, 'T'},
	} {
		t.Run(tc.label, func(t *testing.T) {
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = r.Close() }()
			defer func() { _ = w.Close() }()
			if tc.bytes != "" {
				if _, err := w.WriteString(tc.bytes); err != nil {
					t.Fatal(err)
				}
			}
			if !tc.live {
				_ = w.Close()
			}
			if got := workerReadiness(r, 30*time.Millisecond); got != tc.want {
				t.Fatalf("readiness=%q want %q", got, tc.want)
			}
		})
	}
}
