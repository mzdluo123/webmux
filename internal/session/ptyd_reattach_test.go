//go:build linux || darwin

package session

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/ptyd"
	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

func TestMain(m *testing.M) {
	if len(os.Args) >= 2 && os.Args[1] == "ptyd" {
		if err := ptyd.Run(os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// ensureCleanSessionEnv re-execs just this test without WEBMUX_SESSION_ID when
// invoked from inside an existing WebMux terminal session, because Linux ptyd
// reads /proc/<peer>/environ and rejects peers carrying WEBMUX_SESSION_ID.
func ensureCleanSessionEnv(t *testing.T) bool {
	t.Helper()
	if os.Getenv(contract.SessionIDEnv) == "" || os.Getenv("WEBMUX_TEST_PTYD_SUB") == "1" {
		return false
	}
	exe := testSelfExecutable(t)
	cmd := exec.Command(exe, "-test.run=^"+t.Name()+"$")
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, contract.SessionIDEnv+"=") {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "WEBMUX_TEST_PTYD_SUB=1")
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("clean-env re-exec of %s failed: %v\n%s", t.Name(), err, string(out))
	}
	return true
}

func testSelfExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	return exe
}

func newSidecarManager(t *testing.T, stateDir string) *Manager {
	t.Helper()
	return NewManager(Options{
		PTYBackend:      "sidecar",
		StateDir:        stateDir,
		Executable:      testSelfExecutable(t),
		ScrollbackBytes: 256 << 10,
	})
}

func waitForBufferContains(t *testing.T, s *Session, needle string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if bytes.Contains(s.Buffer(), []byte(needle)) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q in buffer; got %q", needle, string(s.Buffer()))
}

func drainInitialMessages(t *testing.T, sub *Subscriber) (Position, []byte) {
	t.Helper()
	var pos Position
	var gotPos bool
	var data []byte
	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-sub.Out:
			if msg.Position != nil {
				pos = *msg.Position
				gotPos = true
			}
			if len(msg.Frame) > 1 && (msg.Frame[0] == 0 || msg.Frame[0] == 1) {
				data = append(data, msg.Frame[1:]...)
			}
			sub.Release(msg)
			if msg.Info != nil && gotPos {
				return pos, data
			}
		case <-deadline:
			t.Fatalf("timed out waiting for initial subscriber messages (gotPos=%v)", gotPos)
		}
	}
}

func sessionControllerID(s *Session) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.control == nil {
		return ""
	}
	return s.control.ClientID
}

func TestPtydBackendCreateDetachReattachAppendAndGrace(t *testing.T) {
	if ensureCleanSessionEnv(t) {
		return
	}
	stateDir := t.TempDir()
	m1 := newSidecarManager(t, stateDir)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		m1.ShutdownWithOptions(ctx, ShutdownOptions{KillSessions: true})
	})

	s1, err := m1.Create(CreateInput{
		Cmd:  []string{"/bin/sh", "-c", "printf 'BEFORE_DETACH\\n'; sleep 0.35; printf 'WHILE_DETACHED\\n'; exec cat"},
		Cwd:  stateDir,
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	waitForBufferContains(t, s1, "BEFORE_DETACH", 5*time.Second)

	snap1 := s1.Info()
	id := snap1.ID
	gen1 := snap1.Generation

	// Original controller attaches and receives initial position.
	c1, err := s1.AttachClient(AttachOptions{Client: "ctrl-1", Label: "Browser 1"})
	if err != nil {
		t.Fatalf("AttachClient ctrl-1: %v", err)
	}
	pos1, _ := drainInitialMessages(t, c1)
	if got := sessionControllerID(s1); got != "ctrl-1" {
		t.Fatalf("Controller = %q, want ctrl-1", got)
	}

	if got := m1.PreservedSidecarCount(); got != 1 {
		t.Fatalf("PreservedSidecarCount = %d, want 1", got)
	}

	// Mark detaching before stopping so Controller is preserved in ptyd.
	m1.MarkDetaching()
	s1.Detach(c1)
	detachCtx, detachCancel := context.WithTimeout(context.Background(), 5*time.Second)
	m1.ShutdownWithOptions(detachCtx, ShutdownOptions{KillSessions: false})
	detachCancel()

	// Let the child emit WHILE_DETACHED while server is down.
	time.Sleep(500 * time.Millisecond)

	// New Manager takes over the surviving sidecar.
	m2 := newSidecarManager(t, stateDir)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		m2.ShutdownWithOptions(ctx, ShutdownOptions{KillSessions: true})
	})

	reattachCtx, reattachCancel := context.WithTimeout(context.Background(), 5*time.Second)
	count := m2.ReattachAll(reattachCtx)
	reattachCancel()
	if count != 1 {
		t.Fatalf("ReattachAll = %d, want 1", count)
	}

	s2, err := m2.Get(id)
	if err != nil {
		t.Fatalf("reattached session %s not found: %v", id, err)
	}
	snap2 := s2.Info()
	if snap2.Status != StatusRunning {
		t.Fatalf("reattached status = %q, want running", snap2.Status)
	}
	if snap2.Generation != gen1 {
		t.Fatalf("reattached generation = %q, want %q", snap2.Generation, gen1)
	}
	if got := sessionControllerID(s2); got != "ctrl-1" {
		t.Fatalf("reattached Controller = %q, want ctrl-1", got)
	}

	// Observer reconnects FIRST: must NOT steal control during grace period,
	// and script resize without Take must be refused with ErrNotController.
	obs, err := s2.AttachClient(AttachOptions{Client: "obs-2", Label: "Observer"})
	if err != nil {
		t.Fatalf("AttachClient obs-2: %v", err)
	}
	defer s2.Detach(obs)
	if got := sessionControllerID(s2); got != "ctrl-1" {
		t.Fatalf("observer stole control during grace: Controller = %q", got)
	}
	if err := s2.ResizeScript(ScriptResize{Cols: 100, Rows: 30, Take: false}); !errors.Is(err, ErrNotController) {
		t.Fatalf("ResizeScript without Take during grace err = %v, want ErrNotController", err)
	}

	// Original controller returns with Resume offset: must get append resume and keep control.
	c2, err := s2.AttachClient(AttachOptions{
		Client: "ctrl-1",
		Label:  "Browser 1",
		Resume: &ResumePoint{Generation: gen1, Offset: pos1.End},
	})
	if err != nil {
		t.Fatalf("AttachClient ctrl-1 after restart: %v", err)
	}
	defer s2.Detach(c2)
	pos2, delta2 := drainInitialMessages(t, c2)
	if pos2.Mode != "append" {
		t.Fatalf("ResumeMode = %q, want append", pos2.Mode)
	}
	if !bytes.Contains(delta2, []byte("WHILE_DETACHED")) {
		t.Fatalf("append delta missing WHILE_DETACHED; got %q", string(delta2))
	}
	if got := sessionControllerID(s2); got != "ctrl-1" {
		t.Fatalf("Controller after ctrl-1 return = %q, want ctrl-1", got)
	}

	// Verify live input/output after reattach.
	if err := s2.Write([]byte("PING_AFTER_REATTACH\n")); err != nil {
		t.Fatalf("Write after reattach: %v", err)
	}
	waitForBufferContains(t, s2, "PING_AFTER_REATTACH", 5*time.Second)

	// KillSessions=true should clean up sidecar socket and pid file.
	killCtx, killCancel := context.WithTimeout(context.Background(), 5*time.Second)
	m2.ShutdownWithOptions(killCtx, ShutdownOptions{KillSessions: true})
	killCancel()

	ptyDir, err := runtime.PTYDir(stateDir, os.Getenv)
	if err != nil {
		t.Fatalf("PTYDir: %v", err)
	}
	sockPath := filepath.Join(ptyDir, id+".sock")
	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected sidecar socket %s removed after KillSessions=true, stat err=%v", sockPath, err)
	}
}

func TestPtydBackendControlGraceTimeout(t *testing.T) {
	if ensureCleanSessionEnv(t) {
		return
	}
	stateDir := t.TempDir()
	m1 := newSidecarManager(t, stateDir)
	s1, err := m1.Create(CreateInput{
		Cmd:  []string{"/bin/sh", "-c", "exec cat"},
		Cwd:  stateDir,
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := s1.Info().ID
	c1, err := s1.AttachClient(AttachOptions{Client: "ctrl-1"})
	if err != nil {
		t.Fatalf("AttachClient: %v", err)
	}
	m1.MarkDetaching()
	s1.Detach(c1)
	m1.ShutdownWithOptions(context.Background(), ShutdownOptions{KillSessions: false})

	m2 := newSidecarManager(t, stateDir)
	t.Cleanup(func() {
		m2.ShutdownWithOptions(context.Background(), ShutdownOptions{KillSessions: true})
	})
	if n := m2.ReattachAll(context.Background()); n != 1 {
		t.Fatalf("ReattachAll = %d, want 1", n)
	}
	s2, err := m2.Get(id)
	if err != nil {
		t.Fatalf("session %s missing: %v", id, err)
	}
	// Replace the default 15s grace timer with a short timer to verify timeout clears controller.
	s2.mu.Lock()
	s2.startControlGraceForLocked(120 * time.Millisecond)
	s2.mu.Unlock()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if sessionControllerID(s2) == "" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected controller grace to clear, still %q", sessionControllerID(s2))
}

func TestPtydBackendProcessSessionsContainsSidecarAndOrphan(t *testing.T) {
	if ensureCleanSessionEnv(t) {
		return
	}
	stateDir := t.TempDir()
	pidFile := filepath.Join(stateDir, "orphan.pid")
	m1 := newSidecarManager(t, stateDir)
	s1, err := m1.Create(CreateInput{
		Cmd:  []string{"/bin/sh", "-c", "(sleep 30 & echo $! > " + strconv.Quote(pidFile) + "); printf 'ORPHAN_READY\\n'; exec sleep 30"},
		Cwd:  stateDir,
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := s1.Info().ID
	waitForBufferContains(t, s1, "ORPHAN_READY", 5*time.Second)

	var orphanPID int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, rerr := os.ReadFile(pidFile)
		if rerr == nil {
			if p, perr := strconv.Atoi(strings.TrimSpace(string(data))); perr == nil && p > 0 {
				orphanPID = p
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if orphanPID <= 0 {
		t.Fatalf("failed to capture orphan PID")
	}

	m1.MarkDetaching()
	m1.ShutdownWithOptions(context.Background(), ShutdownOptions{KillSessions: false})

	m2 := newSidecarManager(t, stateDir)
	t.Cleanup(func() {
		m2.ShutdownWithOptions(context.Background(), ShutdownOptions{KillSessions: true})
	})
	if n := m2.ReattachAll(context.Background()); n != 1 {
		t.Fatalf("ReattachAll = %d, want 1", n)
	}

	gotID, inside := m2.ProcessSession(orphanPID)
	if !inside || gotID != id {
		t.Fatalf("ProcessSession(%d) = (%q, %v), want (%q, true)", orphanPID, gotID, inside, id)
	}
	if !m2.ContainsProcess(orphanPID) {
		t.Fatalf("expected ContainsProcess(%d) to be true", orphanPID)
	}
	// Also verify ptyd's own PID is mapped to the session.
	s2, err := m2.Get(id)
	if err != nil {
		t.Fatalf("Get(%s): %v", id, err)
	}
	s2.mu.Lock()
	hostPID := s2.run.backend.HostPID()
	s2.mu.Unlock()
	if hostPID <= 0 {
		t.Fatalf("expected positive ptyd hostPID, got %d", hostPID)
	}
	if gotHostID, ok := m2.ProcessSession(hostPID); !ok || gotHostID != id {
		t.Fatalf("ProcessSession(hostPID=%d) = (%q, %v), want (%q, true)", hostPID, gotHostID, ok, id)
	}
}

func TestPtydBackendAutoReconnectAfterTransientDrop(t *testing.T) {
	if ensureCleanSessionEnv(t) {
		return
	}
	stateDir := t.TempDir()
	m := newSidecarManager(t, stateDir)
	t.Cleanup(func() {
		m.ShutdownWithOptions(context.Background(), ShutdownOptions{KillSessions: true})
	})

	s, err := m.Create(CreateInput{
		Cmd:  []string{"/bin/sh", "-c", "printf 'INIT_OK\\n'; exec cat"},
		Cwd:  stateDir,
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	waitForBufferContains(t, s, "INIT_OK", 5*time.Second)

	// Force-close the underlying Unix socket connection to simulate a slow-master disconnect.
	s.mu.Lock()
	b, ok := s.run.backend.(*ptydBackend)
	s.mu.Unlock()
	if !ok || b == nil {
		t.Fatalf("expected *ptydBackend")
	}
	b.mu.Lock()
	if b.conn != nil {
		_ = b.conn.Close()
	}
	b.mu.Unlock()

	// Wait for reconnect loop to restore the connection and accept input.
	deadline := time.Now().Add(5 * time.Second)
	var wrote bool
	for time.Now().Before(deadline) {
		if err := s.Write([]byte("AFTER_RECONNECT\n")); err == nil {
			wrote = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !wrote {
		t.Fatalf("failed to write after transient ptyd socket drop")
	}
	waitForBufferContains(t, s, "AFTER_RECONNECT", 5*time.Second)
	if s.Info().Status != StatusRunning {
		t.Fatalf("session status = %q, want running", s.Info().Status)
	}
}

func TestPtydReattachCleansStaleSocketFiles(t *testing.T) {
	stateDir := t.TempDir()
	ptyDir, err := runtime.PTYDir(stateDir, os.Getenv)
	if err != nil {
		t.Fatalf("PTYDir: %v", err)
	}
	if err := os.MkdirAll(ptyDir, 0700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	sockPath := filepath.Join(ptyDir, "stale-1.sock")
	pidPath := filepath.Join(ptyDir, "stale-1.pid")
	l, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen stale sock: %v", err)
	}
	if ul, ok := l.(*net.UnixListener); ok {
		ul.SetUnlinkOnClose(false)
	}
	_ = l.Close()
	if err := ptyproto.WritePIDFile(pidPath, 999999, runtime.Identity{Start: "12345"}); err != nil {
		t.Fatalf("write stale pid: %v", err)
	}
	// A non-socket regular file ending in .sock must be left untouched.
	nonSockPath := filepath.Join(ptyDir, "regular.sock")
	if err := os.WriteFile(nonSockPath, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write regular file: %v", err)
	}

	m := newSidecarManager(t, stateDir)
	if n := m.ReattachAll(context.Background()); n != 0 {
		t.Fatalf("ReattachAll = %d, want 0", n)
	}
	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected stale sock cleaned, stat err=%v", err)
	}
	if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
		t.Fatalf("expected stale pid cleaned, stat err=%v", err)
	}
	if _, err := os.Stat(nonSockPath); err != nil {
		t.Fatalf("expected non-socket file untouched, stat err=%v", err)
	}
}

func TestPtydBackendFastExitPreservesOutputAndRemoveNeverDeadlocks(t *testing.T) {
	if ensureCleanSessionEnv(t) {
		return
	}
	stateDir := t.TempDir()
	m := newSidecarManager(t, stateDir)
	defer m.Shutdown(context.Background())

	// Fast-exiting command must deliver its output to Buffer/Preview before exit.
	s, err := m.Create(CreateInput{
		Cmd: []string{"/bin/sh", "-c", "printf 'FAST_EXIT_OUTPUT_12345\\n'; exit 0"},
	})
	if err != nil {
		t.Fatalf("Create fast-exit: %v", err)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("fast-exit session did not finish")
	}
	if buf := string(s.Buffer()); !strings.Contains(buf, "FAST_EXIT_OUTPUT_12345") {
		t.Fatalf("fast-exit Buffer() = %q, want FAST_EXIT_OUTPUT_12345", buf)
	}
	if preview := s.Info().Preview; !strings.Contains(preview, "FAST_EXIT_OUTPUT_12345") {
		t.Fatalf("fast-exit Preview = %q, want FAST_EXIT_OUTPUT_12345", preview)
	}

	// Removing the backend directly while running must close exitCh and never
	// deadlock waitBackend.
	s2, err := m.Create(CreateInput{
		Cmd: []string{"/bin/sh", "-c", "sleep 30"},
	})
	if err != nil {
		t.Fatalf("Create sleep: %v", err)
	}
	s2.mu.Lock()
	b2 := s2.run.backend
	s2.mu.Unlock()
	if err := b2.Remove(context.Background()); err != nil {
		t.Fatalf("backend.Remove running sidecar: %v", err)
	}
	select {
	case <-s2.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("waitBackend deadlocked after backend.Remove")
	}
}

func TestPtydBackendConcurrentBurstAttachNoDuplicateOrGap(t *testing.T) {
	if ensureCleanSessionEnv(t) {
		return
	}
	stateDir := t.TempDir()
	m := newSidecarManager(t, stateDir)
	defer m.Shutdown(context.Background())

	// Emit 400 numbered lines continuously while attaching mid-stream.
	script := `i=0; while [ $i -lt 400 ]; do printf 'BURST-%04d\n' $i; i=$((i+1)); done; printf 'BURST-END\n'; exit 0`
	s, err := m.Create(CreateInput{
		Cmd: []string{"/bin/sh", "-c", script},
	})
	if err != nil {
		t.Fatalf("Create burst: %v", err)
	}
	time.Sleep(15 * time.Millisecond)
	sub, err := s.AttachClient(AttachOptions{Client: "burst-client"})
	if err != nil {
		t.Fatalf("AttachClient: %v", err)
	}
	defer s.Detach(sub)

	var combined bytes.Buffer
	deadline := time.After(10 * time.Second)
	for {
		select {
		case msg := <-sub.Out:
			if len(msg.Frame) > 1 && (msg.Frame[0] == 0 || msg.Frame[0] == 1) {
				combined.Write(msg.Frame[1:])
			}
			exited := msg.Exit != nil
			sub.Release(msg)
			if exited {
				goto done
			}
		case <-deadline:
			t.Fatalf("timed out draining burst session; got %d bytes", combined.Len())
		}
	}
done:
	text := strings.ReplaceAll(combined.String(), "\r\n", "\n")
	for i := range 400 {
		needle := "BURST-" + strings.Repeat("0", 4-len(strconv.Itoa(i))) + strconv.Itoa(i) + "\n"
		if count := strings.Count(text, needle); count != 1 {
			t.Fatalf("line %q appeared %d times (want 1)", strings.TrimSpace(needle), count)
		}
	}
	if !strings.Contains(text, "BURST-END") {
		t.Fatalf("missing BURST-END in combined stream")
	}
}
