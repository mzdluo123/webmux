//go:build windows

package session

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func windowsPowerShell(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"powershell.exe", "pwsh.exe"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	t.Skip("neither powershell.exe nor pwsh.exe found on PATH")
	return ""
}

func waitForReplayContains(t *testing.T, s *Session, needle string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		snap := s.Buffer()
		if bytes.Contains(snap, []byte(needle)) {
			return string(snap)
		}
		time.Sleep(50 * time.Millisecond)
	}
	snap := s.Buffer()
	t.Fatalf("timed out waiting for %q in ConPTY output; got:\n%s", needle, string(snap))
	return ""
}

func TestWindowsConPTYCommandOutputAndExitCode(t *testing.T) {
	ps := windowsPowerShell(t)
	m := NewManager(Options{})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.Shutdown(ctx)
	}()

	s, err := m.Create(CreateInput{
		Cwd:  t.TempDir(),
		Cmd:  []string{ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "Write-Output 'WEBMUX_WIN_FINAL_OK'; exit 7"},
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	select {
	case <-s.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("session did not exit")
	}
	info := s.Info()
	if info.Status != StatusExited || info.ExitCode == nil || *info.ExitCode != 7 {
		t.Fatalf("exit info = status:%s code:%v, want exited/7", info.Status, info.ExitCode)
	}
	snap := s.Buffer()
	if !bytes.Contains(snap, []byte("WEBMUX_WIN_FINAL_OK")) {
		t.Fatalf("final output was not drained before exit; replay:\n%s", string(snap))
	}
}

func TestWindowsConPTYInteractiveInputResizeCtrlCAndReplay(t *testing.T) {
	ps := windowsPowerShell(t)
	m := NewManager(Options{})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.Shutdown(ctx)
	}()

	s, err := m.Create(CreateInput{
		Cwd:  t.TempDir(),
		Cmd:  []string{ps, "-NoLogo", "-NoProfile"},
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	writeLine := func(line string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.WriteContext(ctx, []byte(line+"\r\n")); err != nil {
			t.Fatalf("WriteContext(%q): %v", line, err)
		}
	}

	// Verify initial ConPTY grid size.
	writeLine(`Write-Output ('WM_SIZE_A=' + $Host.UI.RawUI.WindowSize.Width + 'x' + $Host.UI.RawUI.WindowSize.Height)`)
	waitForReplayContains(t, s, "WM_SIZE_A=80x24", 15*time.Second)

	// Verify ResizePseudoConsole propagates to PowerShell.
	resizeSub, err := s.AttachClient(AttachOptions{Client: "win-resize"})
	if err != nil {
		t.Fatalf("AttachClient for resize: %v", err)
	}
	if err := s.ResizeFrom(resizeSub, 120, 40); err != nil {
		s.Detach(resizeSub)
		t.Fatalf("ResizeFrom(120, 40): %v", err)
	}
	s.Detach(resizeSub)
	writeLine(`Write-Output ('WM_SIZE_B=' + $Host.UI.RawUI.WindowSize.Width + 'x' + $Host.UI.RawUI.WindowSize.Height)`)
	waitForReplayContains(t, s, "WM_SIZE_B=120x40", 15*time.Second)

	// Verify Ctrl+C interrupts a running command and subsequent input works.
	writeLine(`Write-Output 'SLEEP_STARTING'; Start-Sleep -Seconds 30`)
	waitForReplayContains(t, s, "SLEEP_STARTING", 15*time.Second)
	time.Sleep(300 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := s.WriteContext(ctx, []byte{0x03}); err != nil {
		cancel()
		t.Fatalf("WriteContext Ctrl+C: %v", err)
	}
	cancel()
	time.Sleep(300 * time.Millisecond)
	writeLine(`Write-Output 'WM_AFTER_CTRL_C'`)
	waitForReplayContains(t, s, "WM_AFTER_CTRL_C", 15*time.Second)

	// Verify disconnect + reconnect replay continuity.
	writeLine(`Write-Output 'WM_REPLAY_CHECK'`)
	waitForReplayContains(t, s, "WM_REPLAY_CHECK", 15*time.Second)
	sub, err := s.AttachClient(AttachOptions{Client: "win-test"})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	var replayBuf bytes.Buffer
	deadline := time.After(5 * time.Second)
	for !bytes.Contains(replayBuf.Bytes(), []byte("WM_REPLAY_CHECK")) {
		select {
		case msg := <-sub.Out:
			sub.Release(msg)
			if len(msg.Frame) > 1 {
				replayBuf.Write(msg.Frame[1:])
			}
		case <-deadline:
			s.Detach(sub)
			t.Fatalf("attached subscriber missed replay marker; got:\n%s", replayBuf.String())
		}
	}
	s.Detach(sub)

	// Verify cancelled context fails without writing.
	cancelledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if err := s.WriteContext(cancelledCtx, []byte("noop\r\n")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled WriteContext = %v, want context.Canceled", err)
	}

	writeLine("exit 0")
	select {
	case <-s.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("interactive session did not exit after exit 0")
	}
	if info := s.Info(); info.ExitCode == nil || *info.ExitCode != 0 {
		t.Fatalf("exit code = %v, want 0", info.ExitCode)
	}
}

func TestWindowsConPTYJobObjectCleansUpDescendants(t *testing.T) {
	ps := windowsPowerShell(t)
	m := NewManager(Options{})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.Shutdown(ctx)
	}()

	cmd := `$p = Start-Process -FilePath '` + ps + `' -ArgumentList '-NoLogo','-NoProfile','-Command','Start-Sleep 60' -PassThru -WindowStyle Hidden; Write-Output ('CHILD_PID=' + $p.Id); Start-Sleep 60`
	s, err := m.Create(CreateInput{
		Cwd:  t.TempDir(),
		Cmd:  []string{ps, "-NoLogo", "-NoProfile", "-Command", cmd},
		Cols: 80,
		Rows: 24,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	out := waitForReplayContains(t, s, "CHILD_PID=", 15*time.Second)
	re := regexp.MustCompile(`CHILD_PID=(\d+)`)
	matches := re.FindStringSubmatch(out)
	if len(matches) != 2 {
		t.Fatalf("could not parse CHILD_PID from:\n%s", out)
	}
	childPID, err := strconv.Atoi(matches[1])
	if err != nil || childPID <= 0 {
		t.Fatalf("invalid child PID %q", matches[1])
	}
	childHandle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(childPID))
	if err != nil {
		t.Fatalf("child process %d not running before Close: %v", childPID, err)
	}
	defer func() { _ = windows.CloseHandle(childHandle) }()

	if err := m.Close(s.Info().ID); err != nil {
		t.Fatalf("Manager.Close: %v", err)
	}
	select {
	case <-s.Done():
	case <-time.After(15 * time.Second):
		t.Fatal("session did not finish after Close")
	}
	r, waitErr := windows.WaitForSingleObject(childHandle, 5000)
	if waitErr != nil || r != windows.WAIT_OBJECT_0 {
		t.Fatalf("descendant PID %d survived Job Object cleanup (wait=%d err=%v)", childPID, r, waitErr)
	}
}

func TestWindowsSidecarOutput(t *testing.T) {
	ps := windowsPowerShell(t)
	m := NewManager(Options{})
	shell, err := m.ProbeShell(CreateInput{Cwd: t.TempDir()})
	if err != nil {
		t.Fatalf("ProbeShell: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, code, err := shell.Output(ctx, []string{ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "Write-Output 'WM_SIDECAR_OK'"}, 4096)
	if err != nil {
		t.Fatalf("Output: %v", err)
	}
	if code != 0 || !strings.Contains(string(out), "WM_SIDECAR_OK") {
		t.Fatalf("sidecar output = code:%d out:%q", code, string(out))
	}
}

func TestWindowsBatchCommandLineSafety(t *testing.T) {
	line, err := buildBatchCommandLine(`C:\Windows\System32\cmd.exe`, `C:\Program Files\tool\run.cmd`, []string{"hello world", "--flag=1"})
	if err != nil {
		t.Fatalf("buildBatchCommandLine valid: %v", err)
	}
	if !strings.Contains(line, `/d /v:off /s /c ""C:\Program Files\tool\run.cmd" "hello world" "--flag=1""`) {
		t.Fatalf("unexpected batch command line: %q", line)
	}
	for _, bad := range []string{`a" & calc.exe`, `%COMSPEC%`, "a\nb", "a\rb", "boom!", `C:\my dir\`} {
		if _, err := buildBatchCommandLine(`C:\Windows\System32\cmd.exe`, `C:\tool\run.cmd`, []string{bad}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("buildBatchCommandLine(%q) err = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestWindowsEnvBlockAndReservedCaseInsensitive(t *testing.T) {
	for _, forged := range []string{"webmux_session_id", "WebMux_Socket", "webmux_bin"} {
		if err := ValidateEnv(map[string]string{forged: "x"}); err == nil {
			t.Fatalf("ValidateEnv(%q) succeeded, want error", forged)
		}
	}
	block, err := encodeWindowsEnvBlock([]string{"", "NOEQUALS", "=D:=D:\\b", "=C:=C:\\a", "path=first", "PATH=second", "alpha=1"})
	if err != nil {
		t.Fatalf("encodeWindowsEnvBlock: %v", err)
	}
	if len(block) < 2 || block[len(block)-1] != 0 || block[len(block)-2] != 0 {
		t.Fatalf("env block missing double NUL terminator: %v", block)
	}
	decoded := windows.UTF16ToString(block)
	if decoded != "=C:=C:\\a" {
		t.Fatalf("first env entry = %q, want =C:=C:\\a", decoded)
	}
}
