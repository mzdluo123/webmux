// Package worktreefs performs descriptor-relative regular file writes and
// removals inside a verified Git worktree directory without following symlinks
// or entering Git control directories.
package worktreefs

import (
	"errors"
	"fmt"
	"path"
	"runtime"
	"strings"
)

var (
	// ErrInvalid marks a malformed or forbidden worktree-relative path.
	ErrInvalid = errors.New("invalid worktree file path")
	// ErrSymlink marks a symlink or nested Git boundary encountered along the path.
	ErrSymlink = errors.New("worktree path traverses symlink or git boundary")
	// ErrStale marks an unexpected on-disk file state compared to the caller's snapshot.
	ErrStale = errors.New("worktree file changed on disk")
)

func cleanSegments(relPath string) ([]string, string, error) {
	if relPath == "" || strings.ContainsRune(relPath, 0) || strings.HasPrefix(relPath, "/") || strings.ContainsRune(relPath, '\\') {
		return nil, "", fmt.Errorf("%w: empty or absolute path", ErrInvalid)
	}
	if runtime.GOOS == "windows" && strings.ContainsRune(relPath, ':') {
		return nil, "", fmt.Errorf("%w: forbidden colon in path", ErrInvalid)
	}
	cleaned := path.Clean(relPath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || cleaned != relPath {
		return nil, "", fmt.Errorf("%w: non-canonical path", ErrInvalid)
	}
	segs := strings.Split(cleaned, "/")
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || strings.EqualFold(seg, ".git") {
			return nil, "", fmt.Errorf("%w: forbidden segment", ErrInvalid)
		}
		if runtime.GOOS == "windows" && isWindowsForbiddenSegment(seg) {
			return nil, "", fmt.Errorf("%w: forbidden Windows segment", ErrInvalid)
		}
	}
	return segs[:len(segs)-1], segs[len(segs)-1], nil
}

// isWindowsForbiddenSegment rejects NTFS aliases of .git (trailing dots/spaces
// such as ".git." or ".git ", and 8.3 short names such as "GIT~1") following
// Git's NTFS dotgit rules.
func isWindowsForbiddenSegment(seg string) bool {
	trimmed := strings.TrimRight(seg, ". ")
	if trimmed == "" || trimmed != seg {
		return true
	}
	if strings.EqualFold(trimmed, ".git") {
		return true
	}
	if len(trimmed) >= 5 && strings.EqualFold(trimmed[:4], "git~") {
		for i := 4; i < len(trimmed); i++ {
			if trimmed[i] < '0' || trimmed[i] > '9' {
				return false
			}
		}
		return true
	}
	return false
}
