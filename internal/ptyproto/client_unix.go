//go:build !windows

package ptyproto

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/runtime"
)

// Dial connects to a ptyd Unix domain socket within ctx's deadline.
func Dial(ctx context.Context, socketPath string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", socketPath)
}

// DialVerified connects to socketPath and verifies via kernel peer credentials
// that the listening process runs as the current effective UID with a valid
// peer PID.
func DialVerified(ctx context.Context, socketPath string) (net.Conn, int, error) {
	conn, err := Dial(ctx, socketPath)
	if err != nil {
		return nil, 0, err
	}
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		_ = conn.Close()
		return nil, 0, errors.New("ptyproto socket is not a Unix domain connection")
	}
	uid, pid, err := runtime.PeerCred(unixConn)
	if err != nil || uid != os.Geteuid() || pid <= 0 {
		_ = conn.Close()
		if err != nil {
			return nil, 0, fmt.Errorf("verify ptyd peer credentials: %w", err)
		}
		return nil, 0, fmt.Errorf("unexpected ptyd peer credentials (uid=%d pid=%d)", uid, pid)
	}
	return conn, pid, nil
}

// ensurePrivatePTYDir creates and verifies the WebMux-owned private directory
// components for dir without following symlinks.
func ensurePrivatePTYDir(dir string) error {
	clean := filepath.Clean(dir)
	components := []string{clean}
	if filepath.Base(clean) == "p" {
		hashDir := filepath.Dir(clean)
		baseDir := filepath.Dir(hashDir)
		if strings.HasPrefix(filepath.Base(baseDir), "webmux") {
			components = []string{baseDir, hashDir, clean}
		}
	}
	parent := filepath.Dir(components[0])
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	for _, comp := range components {
		if err := ensurePrivateComponent(comp); err != nil {
			return err
		}
	}
	return nil
}

func ensurePrivateComponent(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(dir)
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
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
		info, err = os.Lstat(dir)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
			return fmt.Errorf("%s permissions %04o are too open", dir, info.Mode().Perm())
		}
	}
	return nil
}

// ListenSocket creates a 0700 directory and binds a 0600 Unix domain socket at
// socketPath, removing any leftover socket file first.
func ListenSocket(socketPath string) (net.Listener, error) {
	if err := ensurePrivatePTYDir(filepath.Dir(socketPath)); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(socketPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%s exists and is not a socket", socketPath)
		}
		if err := os.Remove(socketPath); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		_ = l.Close()
		_ = os.Remove(socketPath)
		return nil, err
	}
	return l, nil
}

// WritePIDFile records "<pid> <identityStart>\n" as a plain-text companion
// file using O_NOFOLLOW so symlinks are never overwritten.
func WritePIDFile(pidPath string, pid int, identity runtime.Identity) error {
	if pidPath == "" {
		return nil
	}
	if err := ensurePrivatePTYDir(filepath.Dir(pidPath)); err != nil {
		return err
	}
	f, err := os.OpenFile(pidPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	info, statErr := f.Stat()
	if statErr != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		if statErr != nil {
			return statErr
		}
		return fmt.Errorf("%s is not a regular file", pidPath)
	}
	body := fmt.Sprintf("%d %s\n", pid, identity.Start)
	if _, err := f.WriteString(body); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// ReadPIDFile parses the companion PID file written by WritePIDFile.
func ReadPIDFile(pidPath string) (int, runtime.Identity, error) {
	data, err := os.ReadFile(pidPath)
	if err != nil {
		return 0, runtime.Identity{}, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 1 {
		return 0, runtime.Identity{}, errors.New("empty pid file")
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil || pid <= 0 {
		return 0, runtime.Identity{}, errors.New("invalid pid")
	}
	var id runtime.Identity
	if len(fields) >= 2 {
		id.Start = fields[1]
	}
	return pid, id, nil
}

// LiveSidecarPIDs scans ptyDir for companion .pid files whose recorded process
// identity is still alive and returns map[ptydPID]sessionID.
func LiveSidecarPIDs(ptyDir string) map[int]string {
	if ptyDir == "" {
		return nil
	}
	entries, err := os.ReadDir(ptyDir)
	if err != nil {
		return nil
	}
	out := make(map[int]string)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".pid") {
			continue
		}
		pidPath := filepath.Join(ptyDir, entry.Name())
		pid, recorded, err := ReadPIDFile(pidPath)
		if err != nil || recorded.Start == "" {
			continue
		}
		current, idErr := runtime.ProcessIdentity(pid)
		if idErr != nil || current.Start != recorded.Start {
			continue
		}
		out[pid] = strings.TrimSuffix(entry.Name(), ".pid")
	}
	return out
}

// RemoveFiles removes the socket and companion PID file if present and of the
// expected non-symlink file type.
func RemoveFiles(socketPath, pidPath string) {
	if socketPath != "" {
		if info, err := os.Lstat(socketPath); err == nil && info.Mode()&os.ModeSocket != 0 {
			_ = os.Remove(socketPath)
		}
	}
	if pidPath != "" {
		if info, err := os.Lstat(pidPath); err == nil && info.Mode().IsRegular() {
			_ = os.Remove(pidPath)
		}
	}
}

// CleanStale removes socketPath and pidPath when the recorded ptyd process is
// confirmed dead or PID-reused. Returns true when stale files were removed.
func CleanStale(socketPath, pidPath string) bool {
	if pidPath == "" {
		pidPath = strings.TrimSuffix(socketPath, ".sock") + ".pid"
	}
	pid, recorded, err := ReadPIDFile(pidPath)
	if err == nil && recorded.Start != "" {
		current, idErr := runtime.ProcessIdentity(pid)
		if idErr == nil && current.Start == recorded.Start {
			return false
		}
	}
	// Verify socket is not actively accepting connections before removing.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	conn, dialErr := Dial(ctx, socketPath)
	cancel()
	if dialErr == nil {
		_ = conn.Close()
		return false
	}
	if !errors.Is(dialErr, syscall.ECONNREFUSED) && !errors.Is(dialErr, os.ErrNotExist) {
		return false
	}
	RemoveFiles(socketPath, pidPath)
	return true
}

// IsSocketEntry reports whether entry represents a Unix socket (falling back
// to Lstat when the filesystem returns DT_UNKNOWN).
func IsSocketEntry(dir string, entry os.DirEntry) bool {
	if entry.IsDir() {
		return false
	}
	typ := entry.Type()
	if typ&os.ModeSocket != 0 {
		return true
	}
	if typ != 0 {
		return false
	}
	info, err := os.Lstat(filepath.Join(dir, entry.Name()))
	return err == nil && info.Mode()&os.ModeSocket != 0
}

// CleanupAll scans ptyDir for surviving ptyd sockets, sends Close + Remove to
// each live Sidecar concurrently, and cleans stale sockets. Returns how many
// live Sidecars were terminated.
func CleanupAll(ctx context.Context, ptyDir string) int {
	entries, err := os.ReadDir(ptyDir)
	if err != nil {
		return 0
	}
	var socks []string
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sock") || !IsSocketEntry(ptyDir, entry) {
			continue
		}
		socks = append(socks, filepath.Join(ptyDir, entry.Name()))
	}
	if len(socks) == 0 {
		return 0
	}
	workers := min(len(socks), 16)
	jobs := make(chan string, len(socks))
	for _, sock := range socks {
		jobs <- sock
	}
	close(jobs)
	var cleaned atomic.Int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for sock := range jobs {
				pidFile := strings.TrimSuffix(sock, ".sock") + ".pid"
				if ok, _ := cleanupOne(ctx, sock, pidFile); ok {
					cleaned.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	return int(cleaned.Load())
}

func cleanupOne(ctx context.Context, socketPath, pidPath string) (bool, error) {
	dialCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	conn, _, err := DialVerified(dialCtx, socketPath)
	cancel()
	if err != nil {
		CleanStale(socketPath, pidPath)
		return false, err
	}
	defer func() { _ = conn.Close() }()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	}
	id, _ := runtime.ProcessIdentity(os.Getpid())
	if err := WriteJSON(conn, FrameHello, HelloReq{
		Version:        Version1,
		Role:           RoleCleanup,
		MasterPID:      os.Getpid(),
		MasterIdentity: id,
	}); err != nil {
		return false, err
	}
	f, err := ReadFrameLimit(conn, MaxControlFramePayload)
	if err != nil || f.Type == FrameError {
		return false, err
	}
	if f.Type != FrameAck && f.Type != FrameWelcome {
		return false, fmt.Errorf("unexpected cleanup hello response frame %d", f.Type)
	}
	_ = WriteFrame(conn, FrameClose, 0, nil)
	_ = WriteFrame(conn, FrameRemove, 0, nil)
	// Wait briefly for Ack or EOF so ptyd finishes cleanup before returning.
	for range 4 {
		resp, rerr := ReadFrameLimit(conn, MaxControlFramePayload)
		if rerr != nil || resp.Type == FrameAck {
			break
		}
	}
	return true, nil
}
