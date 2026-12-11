//go:build linux || darwin

package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"syscall"
)

// maxPTYFileName is the longest socket filename inside the PTY runtime
// directory: 8-char session ID + ".sock" = 13 bytes (plus "/" separator = 14).
const maxPTYFileName = 16

// PTYDir resolves the single runtime directory holding per-session ptyd
// sockets for stateDir. Directory choice is made once at the directory level
// using maxPTYFileName so every session of the instance lands in one place.
// Fallback order when <state_dir>/run/pty exceeds sun_path:
//  1. $XDG_RUNTIME_DIR/webmux/<stateHash>/p
//  2. (macOS) $TMPDIR/webmux-<uid>/<stateHash>/p
//  3. /tmp/webmux-<uid>/<stateHash>/p
func PTYDir(stateDir string, getenv func(string) string) (string, error) {
	if stateDir == "" {
		return "", fmt.Errorf("%w: state directory is empty", ErrNoSocketPath)
	}
	primary := filepath.Join(Dir(stateDir), "pty")
	if len(primary)+1+maxPTYFileName <= maxSocketPath {
		return primary, nil
	}
	hash := stateDirHash(stateDir)
	uid := strconv.Itoa(os.Geteuid())
	candidates := make([]string, 0, 3)
	if base := getenv("XDG_RUNTIME_DIR"); base != "" {
		candidates = append(candidates, filepath.Join(base, "webmux", hash, "p"))
	}
	if goruntime.GOOS == "darwin" {
		if tmp := getenv("TMPDIR"); tmp != "" {
			candidates = append(candidates, filepath.Join(tmp, "webmux-"+uid, hash, "p"))
		}
	}
	candidates = append(candidates, filepath.Join("/tmp", "webmux-"+uid, hash, "p"))
	for _, cand := range candidates {
		if len(cand)+1+maxPTYFileName > maxSocketPath {
			continue
		}
		if err := validatePrivateBase(filepath.Dir(filepath.Dir(cand))); err != nil {
			continue
		}
		return cand, nil
	}
	return "", fmt.Errorf("%w: no PTY socket directory within %d bytes", ErrNoSocketPath, maxSocketPath)
}

// PTYSocketPath returns the socket and companion .pid paths for session id
// inside ptyDir.
func PTYSocketPath(ptyDir, id string) (sockPath, pidPath string) {
	sockPath = filepath.Join(ptyDir, id+".sock")
	pidPath = filepath.Join(ptyDir, id+".pid")
	return sockPath, pidPath
}

func stateDirHash(stateDir string) string {
	clean := stateDir
	if abs, err := filepath.Abs(stateDir); err == nil {
		clean = abs
	}
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		clean = real
	}
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:])[:12]
}

// validatePrivateBase ensures a fallback parent directory is either not yet
// created or is a real (non-symlink) 0700 directory owned by the current euid.
func validatePrivateBase(dir string) error {
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%s is not a real directory", dir)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("%s is not owned by current user", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s permissions %04o are too open", dir, info.Mode().Perm())
	}
	return nil
}
