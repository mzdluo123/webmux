//go:build linux || darwin

package ptyd

import (
	"bytes"
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

func testSpec(t *testing.T, id string, argv []string) ptyproto.LaunchSpec {
	t.Helper()
	dir := t.TempDir()
	sock, pid := runtime.PTYSocketPath(dir, id)
	return ptyproto.LaunchSpec{
		ID:              id,
		Generation:      "0123456789abcdef",
		Kind:            ptyproto.KindOrdinary,
		Cwd:             dir,
		Argv:            argv,
		Env:             append(os.Environ(), "TERM=xterm-256color", "WEBMUX_SESSION_ID="+id),
		Cols:            80,
		Rows:            24,
		ScrollbackBytes: 256 * 1024,
		SocketPath:      sock,
		PIDPath:         pid,
		ProgramStatus:   true,
		CreatedAtUnix:   time.Now().UnixMilli(),
	}
}

func dialHello(t *testing.T, sock string) (net.Conn, ptyproto.WelcomeResp) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, err := ptyproto.Dial(ctx, sock)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := runtime.ProcessIdentity(os.Getpid())
	if err := ptyproto.WriteJSON(conn, ptyproto.FrameHello, ptyproto.HelloReq{
		Version:        ptyproto.Version1,
		Role:           ptyproto.RoleController,
		MasterPID:      os.Getpid(),
		MasterIdentity: id,
	}); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	f, err := ptyproto.ReadFrame(conn)
	if err != nil || f.Type != ptyproto.FrameWelcome {
		_ = conn.Close()
		t.Fatalf("expected FrameWelcome, got %+v err=%v", f, err)
	}
	var welcome ptyproto.WelcomeResp
	if err := ptyproto.DecodeJSON(f.Payload, &welcome); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	return conn, welcome
}

func TestDaemonDetachReattachAndOfflineOutput(t *testing.T) {
	spec := testSpec(t, "sess0001", []string{"/bin/sh", "-c", "printf 'first-line\\n'; sleep 0.3; printf 'offline-line\\n'; sleep 10"})
	d, err := Start(spec, Options{AllowSamePID: true, AllowSessionMarker: true})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(true)

	conn1, w1 := dialHello(t, spec.SocketPath)
	if w1.ID != spec.ID || w1.ChildPID != d.ChildPID() {
		t.Fatalf("welcome = %+v", w1)
	}
	if err := ptyproto.WriteJSON(conn1, ptyproto.FrameAttachStream, ptyproto.AttachReq{FromOffset: 0}); err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	var lastEnd uint64
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(got.String(), "first-line") && time.Now().Before(deadline) {
		_ = conn1.SetReadDeadline(time.Now().Add(time.Second))
		f, err := ptyproto.ReadFrame(conn1)
		if err != nil {
			t.Fatal(err)
		}
		if f.Type == ptyproto.FrameOutput {
			off, data, err := ptyproto.DecodeOutput(f.Payload)
			if err != nil {
				t.Fatal(err)
			}
			got.Write(data)
			lastEnd = off + uint64(len(data))
		}
	}
	if !strings.Contains(got.String(), "first-line") {
		t.Fatalf("missing first-line: %q", got.String())
	}

	// Second controller must be rejected while conn1 is alive.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	connBusy, err := ptyproto.Dial(ctx, spec.SocketPath)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	selfID, _ := runtime.ProcessIdentity(os.Getpid())
	_ = ptyproto.WriteJSON(connBusy, ptyproto.FrameHello, ptyproto.HelloReq{
		Version: ptyproto.Version1, Role: ptyproto.RoleController, MasterPID: os.Getpid(), MasterIdentity: selfID,
	})
	fBusy, err := ptyproto.ReadFrame(connBusy)
	_ = connBusy.Close()
	if err != nil || fBusy.Type != ptyproto.FrameError {
		t.Fatalf("expected busy error frame, got %+v err=%v", fBusy, err)
	}

	// Detach cleanly, let offline output arrive, then reattach from lastEnd.
	if err := ptyproto.WriteFrame(conn1, ptyproto.FrameDetach, 0, nil); err != nil {
		t.Fatal(err)
	}
	for {
		_ = conn1.SetReadDeadline(time.Now().Add(time.Second))
		f, err := ptyproto.ReadFrame(conn1)
		if err != nil {
			t.Fatal(err)
		}
		if f.Type == ptyproto.FrameDetachAck {
			break
		}
	}
	_ = conn1.Close()
	time.Sleep(500 * time.Millisecond)

	conn2, w2 := dialHello(t, spec.SocketPath)
	defer func() { _ = conn2.Close() }()
	if w2.RingEnd <= lastEnd {
		t.Fatalf("expected ring to advance offline: lastEnd=%d ringEnd=%d", lastEnd, w2.RingEnd)
	}
	if err := ptyproto.WriteJSON(conn2, ptyproto.FrameAttachStream, ptyproto.AttachReq{FromOffset: lastEnd}); err != nil {
		t.Fatal(err)
	}
	var tail bytes.Buffer
	deadline = time.Now().Add(3 * time.Second)
	for !strings.Contains(tail.String(), "offline-line") && time.Now().Before(deadline) {
		_ = conn2.SetReadDeadline(time.Now().Add(time.Second))
		f, err := ptyproto.ReadFrame(conn2)
		if err != nil {
			t.Fatal(err)
		}
		if f.Type == ptyproto.FrameOutput {
			_, data, err := ptyproto.DecodeOutput(f.Payload)
			if err != nil {
				t.Fatal(err)
			}
			tail.Write(data)
		}
	}
	if !strings.Contains(tail.String(), "offline-line") {
		t.Fatalf("missing offline-line: %q", tail.String())
	}
}

func TestDaemonOfflineExitAndSubmissionDedupe(t *testing.T) {
	spec := testSpec(t, "sess0002", []string{"/bin/sh", "-c", "cat"})
	d, err := Start(spec, Options{AllowSamePID: true, AllowSessionMarker: true})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(true)

	conn, _ := dialHello(t, spec.SocketPath)
	if err := ptyproto.WriteJSON(conn, ptyproto.FrameSubmitReq, ptyproto.SubmitReq{
		ReqID: 1, ID: "sub-1", Client: "c1", Generation: spec.Generation, Body: []byte("hello"), Submit: []byte("\n"),
	}); err != nil {
		t.Fatal(err)
	}
	f, err := ptyproto.ReadFrame(conn)
	if err != nil || f.Type != ptyproto.FrameSubmitResp {
		t.Fatalf("expected SubmitResp, got %+v err=%v", f, err)
	}
	var resp ptyproto.SubmitResp
	if err := ptyproto.DecodeJSON(f.Payload, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status.State != ptycore.SubmissionWritten {
		t.Fatalf("status = %+v", resp.Status)
	}
	// Disconnect and reconnect: duplicate submission ID must return written without re-writing.
	_ = conn.Close()
	time.Sleep(50 * time.Millisecond)

	conn2, w2 := dialHello(t, spec.SocketPath)
	defer func() { _ = conn2.Close() }()
	if len(w2.Submissions) != 1 || w2.Submissions[0].Status.ID != "sub-1" {
		t.Fatalf("welcome submissions = %+v", w2.Submissions)
	}
	if err := ptyproto.WriteJSON(conn2, ptyproto.FrameSubmitReq, ptyproto.SubmitReq{
		ReqID: 2, ID: "sub-1", Client: "c1", Generation: spec.Generation, Body: []byte("SHOULD_NOT_WRITE"),
	}); err != nil {
		t.Fatal(err)
	}
	f2, err := ptyproto.ReadFrame(conn2)
	if err != nil || f2.Type != ptyproto.FrameSubmitResp {
		t.Fatalf("expected SubmitResp, got %+v err=%v", f2, err)
	}
	var resp2 ptyproto.SubmitResp
	_ = ptyproto.DecodeJSON(f2.Payload, &resp2)
	if resp2.Status.State != ptycore.SubmissionWritten {
		t.Fatalf("dedupe status = %+v", resp2.Status)
	}
	if strings.Contains(string(d.ring.Snapshot()), "SHOULD_NOT_WRITE") {
		t.Fatal("duplicate submission wrote to PTY")
	}
}

func TestDaemonInitialHandshakeTimeoutAndPostExitRetention(t *testing.T) {
	spec := testSpec(t, "sess0003", []string{"/bin/sh", "-c", "sleep 10"})
	d, err := Start(spec, Options{
		InitialHandshakeTimeout: 150 * time.Millisecond,
		AllowSamePID:            true,
		AllowSessionMarker:      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-d.Done():
	case <-time.After(3 * time.Second):
		d.Shutdown(true)
		t.Fatal("daemon did not exit after initial handshake timeout")
	}
	if _, err := os.Stat(spec.SocketPath); !os.IsNotExist(err) {
		t.Fatalf("socket not cleaned up: %v", err)
	}

	spec2 := testSpec(t, "sess0004", []string{"/bin/sh", "-c", "printf 'bye'; exit 7"})
	d2, err := Start(spec2, Options{
		PostExitRetention:  200 * time.Millisecond,
		AllowSamePID:       true,
		AllowSessionMarker: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	conn, _ := dialHello(t, spec2.SocketPath)
	_ = conn.Close()
	select {
	case <-d2.Done():
	case <-time.After(3 * time.Second):
		d2.Shutdown(true)
		t.Fatal("daemon did not exit after post-exit retention")
	}
}

func TestDaemonRejectsSessionInternalPeer(t *testing.T) {
	// Spawn a separate process carrying WEBMUX_SESSION_ID=other123 trying to
	// dial a ptyd socket; Linux PeerCred + SessionMarker must reject it.
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 required for cross-process peer test")
	}
	spec := testSpec(t, "sess0005", []string{"/bin/sh", "-c", "sleep 10"})
	d, err := Start(spec, Options{AllowSamePID: false, AllowSessionMarker: false})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(true)

	script := `import socket, struct, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.settimeout(2.0)
s.connect(sys.argv[1])
payload = b'{"version":1,"role":"controller","masterPid":1}'
try:
    s.sendall(struct.pack('>BBHI', 1, 1, 0, len(payload)) + payload)
    data = s.recv(1024)
    sys.exit(0 if len(data) == 0 else 1)
except (ConnectionResetError, BrokenPipeError):
    sys.exit(0)
`
	cmd := exec.Command("python3", "-c", script, spec.SocketPath)
	cmd.Env = append(os.Environ(), "WEBMUX_SESSION_ID=other999")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("expected peer with WEBMUX_SESSION_ID to be closed with EOF: err=%v out=%s", err, out)
	}
	// Verify socket file and pid file stay intact in temp dir.
	if _, err := os.Stat(filepath.Clean(spec.SocketPath)); err != nil {
		t.Fatalf("socket unexpectedly removed: %v", err)
	}
}

func TestDaemonRejectsRoleCleanupWhileMasterAliveAndUnknownRole(t *testing.T) {
	spec := testSpec(t, "sess0006", []string{"/bin/sh", "-c", "sleep 10"})
	d, err := Start(spec, Options{AllowSamePID: true, AllowSessionMarker: true})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(true)

	masterConn, _ := dialHello(t, spec.SocketPath)
	selfID, _ := runtime.ProcessIdentity(os.Getpid())

	// RoleCleanup must be rejected with ErrCodeBusy while a live master is attached.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	cleanupConn, err := ptyproto.Dial(ctx, spec.SocketPath)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	_ = ptyproto.WriteJSON(cleanupConn, ptyproto.FrameHello, ptyproto.HelloReq{
		Version: ptyproto.Version1, Role: ptyproto.RoleCleanup, MasterPID: os.Getpid(), MasterIdentity: selfID,
	})
	f, err := ptyproto.ReadFrameLimit(cleanupConn, ptyproto.MaxControlFramePayload)
	_ = cleanupConn.Close()
	if err != nil || f.Type != ptyproto.FrameError {
		t.Fatalf("RoleCleanup while busy: frame=%+v err=%v, want FrameError", f, err)
	}
	var errResp ptyproto.ErrorResp
	_ = ptyproto.DecodeJSON(f.Payload, &errResp)
	if errResp.Code != ptyproto.ErrCodeBusy {
		t.Fatalf("RoleCleanup error code = %q, want %q", errResp.Code, ptyproto.ErrCodeBusy)
	}

	// Unknown role must be rejected with ErrCodeInvalid.
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	badRoleConn, err := ptyproto.Dial(ctx2, spec.SocketPath)
	cancel2()
	if err != nil {
		t.Fatal(err)
	}
	_ = ptyproto.WriteJSON(badRoleConn, ptyproto.FrameHello, ptyproto.HelloReq{
		Version: ptyproto.Version1, Role: "observer", MasterPID: os.Getpid(), MasterIdentity: selfID,
	})
	f2, err := ptyproto.ReadFrameLimit(badRoleConn, ptyproto.MaxControlFramePayload)
	_ = badRoleConn.Close()
	if err != nil || f2.Type != ptyproto.FrameError {
		t.Fatalf("unknown role: frame=%+v err=%v, want FrameError", f2, err)
	}
	var errResp2 ptyproto.ErrorResp
	_ = ptyproto.DecodeJSON(f2.Payload, &errResp2)
	if errResp2.Code != ptyproto.ErrCodeInvalid {
		t.Fatalf("unknown role error code = %q, want %q", errResp2.Code, ptyproto.ErrCodeInvalid)
	}

	// After master detaches, RoleCleanup succeeds with FrameAck (not FrameWelcome).
	_ = ptyproto.WriteFrame(masterConn, ptyproto.FrameDetach, 0, nil)
	_ = masterConn.Close()
	time.Sleep(50 * time.Millisecond)

	ctx3, cancel3 := context.WithTimeout(context.Background(), time.Second)
	cleanupConn2, err := ptyproto.Dial(ctx3, spec.SocketPath)
	cancel3()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cleanupConn2.Close() }()
	_ = ptyproto.WriteJSON(cleanupConn2, ptyproto.FrameHello, ptyproto.HelloReq{
		Version: ptyproto.Version1, Role: ptyproto.RoleCleanup, MasterPID: os.Getpid(), MasterIdentity: selfID,
	})
	f3, err := ptyproto.ReadFrameLimit(cleanupConn2, ptyproto.MaxControlFramePayload)
	if err != nil || f3.Type != ptyproto.FrameAck {
		t.Fatalf("RoleCleanup after detach: frame=%+v err=%v, want FrameAck", f3, err)
	}
}

func TestDaemonLargeOutputBeforeExitNoTruncation(t *testing.T) {
	// Emit >200 KiB of deterministic lines and exit with status 5; all bytes
	// must reach the streaming master strictly before FrameExited.
	script := `i=0; while [ $i -lt 3000 ]; do printf 'LINE-%05d-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ\n' $i; i=$((i+1)); done; printf 'FINAL-SENTINEL-OK\n'; exit 5`
	spec := testSpec(t, "sess0007", []string{"/bin/sh", "-c", script})
	spec.ScrollbackBytes = 1 << 20
	d, err := Start(spec, Options{AllowSamePID: true, AllowSessionMarker: true})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Shutdown(true)

	conn, _ := dialHello(t, spec.SocketPath)
	defer func() { _ = conn.Close() }()
	if err := ptyproto.WriteJSON(conn, ptyproto.FrameAttachStream, ptyproto.AttachReq{FromOffset: 0}); err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	var exited ptyproto.ExitedEvent
	gotExit := false
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		f, err := ptyproto.ReadFrame(conn)
		if err != nil {
			t.Fatalf("ReadFrame after %d bytes: %v", got.Len(), err)
		}
		switch f.Type {
		case ptyproto.FrameOutput:
			_, data, err := ptyproto.DecodeOutput(f.Payload)
			if err != nil {
				t.Fatal(err)
			}
			got.Write(data)
		case ptyproto.FrameExited:
			if err := ptyproto.DecodeJSON(f.Payload, &exited); err != nil {
				t.Fatal(err)
			}
			gotExit = true
		}
		if gotExit {
			break
		}
	}
	if !gotExit || exited.ExitCode != 5 {
		t.Fatalf("gotExit=%v exited=%+v, want exitCode=5", gotExit, exited)
	}
	text := got.String()
	if got.Len() < 200*1024 {
		t.Fatalf("received only %d bytes before FrameExited, want >= 200 KiB", got.Len())
	}
	if !strings.Contains(text, "LINE-00000-") || !strings.Contains(text, "LINE-02999-") || !strings.Contains(text, "FINAL-SENTINEL-OK") {
		t.Fatalf("output truncated before FrameExited (len=%d)", got.Len())
	}
}
