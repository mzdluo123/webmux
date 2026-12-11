//go:build linux || darwin

package session

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

func findSystemdRun() string {
	for _, candidate := range []string{"/usr/bin/systemd-run", "/bin/systemd-run"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
			return candidate
		}
	}
	return ""
}

func spawnSidecar(spec ptyproto.LaunchSpec, exe, stateDir string) (*ptydBackend, ptyproto.WelcomeResp, error) {
	if runtime.InSystemdServiceCgroup() {
		if sr := findSystemdRun(); sr != "" {
			unit := "webmux-pty-" + spec.ID + ".scope"
			cmd := exec.Command(sr, "--user", "--scope", "--quiet", "--collect", "--unit="+unit, "--", exe, "ptyd", "--spec-stdin")
			if err := startAndReceiveReceipt(cmd, spec, stateDir); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				return attachSidecar(ctx, spec.SocketPath, spec.PIDPath, true)
			} else {
				slog.Warn("systemd-run scope launch failed; falling back to direct ptyd spawn", "id", spec.ID, "error", err)
			}
		}
	}
	cmd := exec.Command(exe, "ptyd", "--spec-stdin")
	if err := startAndReceiveReceipt(cmd, spec, stateDir); err != nil {
		return nil, ptyproto.WelcomeResp{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return attachSidecar(ctx, spec.SocketPath, spec.PIDPath, true)
}

func startAndReceiveReceipt(cmd *exec.Cmd, spec ptyproto.LaunchSpec, _ string) error {
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Env = sidecarHostEnv(spec.ScrollbackBytes)

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		return err
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		return err
	}
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW

	if err := startChild(cmd); err != nil {
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return err
	}
	// Close child-owned pipe ends in the parent immediately so EOF propagates
	// cleanly and cmd.Wait() never races with ReadLaunchReceipt(stdoutR).
	_ = stdinR.Close()
	_ = stdoutW.Close()
	go func() {
		pid := cmd.Process.Pid
		_ = cmd.Wait()
		releaseLeader(pid)
	}()

	writeErr := ptyproto.WriteLaunchSpec(stdinW, spec)
	_ = stdinW.Close()
	if writeErr != nil {
		_ = stdoutR.Close()
		return writeErr
	}

	type receiptRes struct {
		r   ptyproto.LaunchReceipt
		err error
	}
	ch := make(chan receiptRes, 1)
	go func() {
		r, rerr := ptyproto.ReadLaunchReceipt(stdoutR)
		_ = stdoutR.Close()
		ch <- receiptRes{r: r, err: rerr}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			return fmt.Errorf("read ptyd launch receipt: %w", res.err)
		}
		if !res.r.OK {
			return errors.New(res.r.Error)
		}
		return nil
	case <-time.After(10 * time.Second):
		_ = stdoutR.Close()
		if cmd.Process != nil {
			_ = syscall.Kill(cmd.Process.Pid, syscall.SIGKILL)
		}
		return errors.New("timed out waiting for ptyd startup receipt")
	}
}

func sidecarHostEnv(scrollbackBytes int) []string {
	if scrollbackBytes < 1 {
		scrollbackBytes = 2 << 20
	}
	memLimit := scrollbackBytes + (16 << 20)
	base := os.Environ()
	out := make([]string, 0, 16)
	for _, entry := range base {
		name, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if allowSidecarHostEnvVar(name) {
			out = append(out, entry)
		}
	}
	out = append(out,
		"GOMAXPROCS=1",
		"GOGC=50",
		fmt.Sprintf("GOMEMLIMIT=%dB", memLimit),
	)
	return out
}

func allowSidecarHostEnvVar(name string) bool {
	switch name {
	case "PATH", "HOME", "USER", "LOGNAME", "TMPDIR",
		"XDG_RUNTIME_DIR", "XDG_STATE_HOME", "XDG_CONFIG_HOME",
		"DBUS_SESSION_BUS_ADDRESS", "LANG", "TZ":
		return true
	}
	return strings.HasPrefix(name, "LC_") || strings.HasPrefix(name, "SYSTEMD_")
}

func attachSidecar(ctx context.Context, socketPath, pidPath string, startFromZero bool) (*ptydBackend, ptyproto.WelcomeResp, error) {
	backoffs := []time.Duration{0, 50 * time.Millisecond, 150 * time.Millisecond, 300 * time.Millisecond}
	var lastErr error
	for _, wait := range backoffs {
		if wait > 0 {
			select {
			case <-ctx.Done():
				return nil, ptyproto.WelcomeResp{}, ctx.Err()
			case <-time.After(wait):
			}
		}
		conn, welcome, busy, err := dialAndHello(ctx, socketPath)
		if err == nil {
			b := newPTYDBackend(socketPath, pidPath, conn, welcome)
			if startFromZero {
				b.lastOffset = 0
			}
			go b.readLoop()
			return b, welcome, nil
		}
		lastErr = err
		if !busy {
			break
		}
	}
	return nil, ptyproto.WelcomeResp{}, lastErr
}

func dialAndHello(ctx context.Context, socketPath string) (net.Conn, ptyproto.WelcomeResp, bool, error) {
	conn, peerPID, err := ptyproto.DialVerified(ctx, socketPath)
	if err != nil {
		return nil, ptyproto.WelcomeResp{}, false, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	}
	selfID, _ := runtime.ProcessIdentity(os.Getpid())
	if err := ptyproto.WriteJSON(conn, ptyproto.FrameHello, ptyproto.HelloReq{
		Version:        ptyproto.Version1,
		Role:           ptyproto.RoleController,
		MasterPID:      os.Getpid(),
		MasterIdentity: selfID,
	}); err != nil {
		_ = conn.Close()
		return nil, ptyproto.WelcomeResp{}, false, err
	}
	f, err := ptyproto.ReadFrameLimit(conn, ptyproto.MaxControlFramePayload)
	if err != nil {
		_ = conn.Close()
		return nil, ptyproto.WelcomeResp{}, false, err
	}
	_ = conn.SetDeadline(time.Time{})
	if f.Type == ptyproto.FrameError {
		var er ptyproto.ErrorResp
		_ = ptyproto.DecodeJSON(f.Payload, &er)
		_ = conn.Close()
		return nil, ptyproto.WelcomeResp{}, er.Code == ptyproto.ErrCodeBusy, fmt.Errorf("ptyd %s: %s", er.Code, er.Message)
	}
	if f.Type != ptyproto.FrameWelcome {
		_ = conn.Close()
		return nil, ptyproto.WelcomeResp{}, false, fmt.Errorf("unexpected ptyd handshake frame %d", f.Type)
	}
	var welcome ptyproto.WelcomeResp
	if err := ptyproto.DecodeJSON(f.Payload, &welcome); err != nil {
		_ = conn.Close()
		return nil, ptyproto.WelcomeResp{}, false, err
	}
	if welcome.PtydPID != peerPID {
		_ = conn.Close()
		return nil, ptyproto.WelcomeResp{}, false, fmt.Errorf("ptyd welcome PID %d does not match peer PID %d", welcome.PtydPID, peerPID)
	}
	return conn, welcome, false, nil
}
