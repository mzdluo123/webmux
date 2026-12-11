//go:build linux

package procpeek

import (
	"bytes"
	"os"
	"strconv"
)

// SessionMarker returns pid's WEBMUX_SESSION_ID, or "" without one.
func SessionMarker(pid int) string {
	marker, _ := readSessionMarker(pid)
	return marker
}

// CheckPeerSessionMarker inspects pid's own environ (failing closed on EACCES
// or ENOENT, and blocking on any WEBMUX_SESSION_ID), then walks pid's ancestor
// chain in table and blocks if any ancestor carries a WEBMUX_SESSION_ID that
// belongs to this instance (reported by ownSession). Checking ownSession on
// ancestors stops `env -u WEBMUX_SESSION_ID` bypasses from sibling sessions
// without blocking nested/test WebMux instances launched inside an unrelated
// outer WebMux terminal.
func CheckPeerSessionMarker(table Table, pid int, ownSession func(string) bool) (string, bool) {
	if pid <= 0 {
		return "", true
	}
	marker, err := readSessionMarker(pid)
	if marker != "" {
		return marker, true
	}
	if err != nil {
		return "", true
	}
	state, ok := table[pid]
	if !ok || state.State == 'Z' {
		return "", true
	}
	if ownSession == nil {
		return "", false
	}
	seen := map[int]bool{pid: true}
	for current := state.PPID; current > 1 && !seen[current]; {
		seen[current] = true
		if m, mErr := readSessionMarker(current); mErr == nil && m != "" && ownSession(m) {
			return m, true
		}
		st, exists := table[current]
		if !exists {
			return "", false
		}
		current = st.PPID
	}
	return "", false
}

func readSessionMarker(pid int) (string, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return "", err
	}
	for entry := range bytes.SplitSeq(data, []byte{0}) {
		if value, ok := bytes.CutPrefix(entry, []byte("WEBMUX_SESSION_ID=")); ok {
			return string(value), nil
		}
	}
	return "", nil
}
