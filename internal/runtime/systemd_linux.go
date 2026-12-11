//go:build linux

package runtime

import (
	"os"
	"path"
	"strings"
)

// InSystemdServiceCgroup reports whether the current process runs inside a
// systemd .service unit cgroup. Used to gate systemd-run --user --scope so
// manual invocations and tests never pollute the user's systemd instance.
func InSystemdServiceCgroup() bool {
	if os.Getenv("INVOCATION_ID") != "" {
		return true
	}
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return false
	}
	return parseSystemdServiceCgroup(string(data))
}

func parseSystemdServiceCgroup(data string) bool {
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 {
			continue
		}
		leaf := path.Base(strings.TrimRight(parts[2], "/"))
		if strings.HasSuffix(leaf, ".service") && !strings.HasPrefix(leaf, "user@") {
			return true
		}
	}
	return false
}
