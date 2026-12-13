package wsl

import (
	"bytes"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
)

const procMountsPath = "/proc/mounts"

// WindowsDriveMounts returns the cleaned mount roots of Windows drives
// (DrvFs / 9p aname=drvfs) when running inside WSL on Linux.
// On non-WSL hosts it returns nil.
func WindowsDriveMounts() []string {
	if runtime.GOOS != "linux" || !Detected() {
		return nil
	}
	data, err := os.ReadFile(procMountsPath)
	if err != nil {
		return nil
	}
	return ParseWindowsDriveMounts(data)
}

// ParseWindowsDriveMounts extracts deduplicated, sorted Windows drive mount
// points from /proc/mounts content. It matches both WSL1 (fstype "drvfs") and
// WSL2 (fstype "9p" with an "aname=drvfs" mount option).
func ParseWindowsDriveMounts(procMounts []byte) []string {
	var mounts []string
	seen := make(map[string]bool)
	for line := range bytes.SplitSeq(procMounts, []byte("\n")) {
		fields := strings.Fields(string(line))
		if len(fields) < 4 {
			continue
		}
		fstype := fields[2]
		options := fields[3]
		if !isDrvFSMount(fstype, options) {
			continue
		}
		target := path.Clean(unescapeMountField(fields[1]))
		if target == "" || target == "." || target == "/" || seen[target] {
			continue
		}
		seen[target] = true
		mounts = append(mounts, target)
	}
	slices.Sort(mounts)
	return mounts
}

func isDrvFSMount(fstype, options string) bool {
	if fstype == "drvfs" {
		return true
	}
	if fstype != "9p" {
		return false
	}
	for opt := range strings.SplitSeq(options, ",") {
		if opt == "aname=drvfs" || strings.HasPrefix(opt, "aname=drvfs;") {
			return true
		}
	}
	return false
}

// unescapeMountField decodes the standard /proc/mounts octal escape sequences.
func unescapeMountField(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	replacer := strings.NewReplacer(
		`\040`, " ",
		`\011`, "\t",
		`\012`, "\n",
		`\134`, `\`,
	)
	return replacer.Replace(s)
}

// IsPathUnderAny reports whether p equals or resides inside any directory root
// in roots (using POSIX slash semantics).
func IsPathUnderAny(p string, roots []string) bool {
	if p == "" || len(roots) == 0 {
		return false
	}
	cleanP := path.Clean(p)
	for _, root := range roots {
		r := path.Clean(root)
		if r == "" || r == "." || r == "/" {
			continue
		}
		if cleanP == r || strings.HasPrefix(cleanP, r+"/") {
			return true
		}
	}
	return false
}

// FilterPathList removes PATH entries located under any root in roots while
// preserving the order of all other entries.
func FilterPathList(pathEnv string, roots []string) string {
	if pathEnv == "" || len(roots) == 0 {
		return pathEnv
	}
	sep := string(os.PathListSeparator)
	parts := strings.Split(pathEnv, sep)
	kept := make([]string, 0, len(parts))
	for _, dir := range parts {
		if dir != "" && IsPathUnderAny(dir, roots) {
			continue
		}
		kept = append(kept, dir)
	}
	return strings.Join(kept, sep)
}
