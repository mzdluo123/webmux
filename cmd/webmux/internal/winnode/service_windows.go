//go:build windows

package winnode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// DefaultServiceName is the default Windows SCM service name for a cluster node.
const DefaultServiceName = "WebMuxNode"

const (
	serviceAcceptedCmds = svc.AcceptStop | svc.AcceptShutdown | svc.AcceptPauseAndContinue
	serviceWaitTimeout  = 15 * time.Second
	serviceStopTimeout  = 10 * time.Second
)

// IsWindowsService reports whether the current process is running under the
// Windows Service Control Manager.
func IsWindowsService() (bool, error) {
	return svc.IsWindowsService()
}

// RunService executes the cluster node under Windows SCM control.
// Pausing cancels only the active outbound tunnel runner while keeping local
// worker sessions intact. Continuing restarts the outbound tunnel runner.
// Stopping or shutting down cancels the tunnel runner and invokes onShutdown.
func RunService(name string, runTunnel func(context.Context) error, onShutdown func()) error {
	if strings.TrimSpace(name) == "" {
		name = DefaultServiceName
	}
	if runTunnel == nil {
		return errors.New("tunnel runner callback is required")
	}
	return svc.Run(name, &nodeServiceHandler{
		runTunnel:  runTunnel,
		onShutdown: onShutdown,
	})
}

type nodeServiceHandler struct {
	runTunnel  func(context.Context) error
	onShutdown func()
}

func (h *nodeServiceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	s <- svc.Status{State: svc.StartPending}

	serviceCtx, serviceCancel := context.WithCancel(context.Background())
	defer serviceCancel()

	var (
		tunnelCancel context.CancelFunc
		tunnelDone   chan error
		paused       bool
	)

	startTunnel := func() {
		tctx, cancel := context.WithCancel(serviceCtx)
		done := make(chan error, 1)
		tunnelCancel = cancel
		tunnelDone = done
		go func() {
			done <- h.runTunnel(tctx)
		}()
	}

	stopTunnel := func(timeout time.Duration) {
		if tunnelCancel != nil {
			tunnelCancel()
			tunnelCancel = nil
		}
		if tunnelDone != nil {
			select {
			case <-tunnelDone:
			case <-time.After(timeout):
				slog.Warn("winnode service timed out waiting for tunnel runner to pause/stop")
			}
			tunnelDone = nil
		}
	}

	runShutdown := func() {
		serviceCancel()
		if h.onShutdown == nil {
			return
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			h.onShutdown()
		}()
		select {
		case <-done:
		case <-time.After(serviceStopTimeout):
			slog.Warn("winnode service timed out waiting for worker shutdown")
		}
	}

	startTunnel()
	s <- svc.Status{State: svc.Running, Accepts: serviceAcceptedCmds}

	for {
		var doneCh <-chan error
		if !paused {
			doneCh = tunnelDone
		}
		select {
		case err := <-doneCh:
			tunnelDone = nil
			if tunnelCancel != nil {
				tunnelCancel()
				tunnelCancel = nil
			}
			s <- svc.Status{State: svc.StopPending}
			runShutdown()
			s <- svc.Status{State: svc.Stopped}
			if err != nil && serviceCtx.Err() == nil {
				slog.Error("winnode tunnel runner exited unexpectedly", "err", err)
				return false, 1
			}
			return false, 0

		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Pause:
				if paused {
					s <- svc.Status{State: svc.Paused, Accepts: serviceAcceptedCmds}
					continue
				}
				s <- svc.Status{State: svc.PausePending}
				stopTunnel(serviceWaitTimeout)
				paused = true
				s <- svc.Status{State: svc.Paused, Accepts: serviceAcceptedCmds}
			case svc.Continue:
				if !paused {
					s <- svc.Status{State: svc.Running, Accepts: serviceAcceptedCmds}
					continue
				}
				s <- svc.Status{State: svc.ContinuePending}
				paused = false
				startTunnel()
				s <- svc.Status{State: svc.Running, Accepts: serviceAcceptedCmds}
			case svc.Stop, svc.Shutdown:
				s <- svc.Status{State: svc.StopPending}
				stopTunnel(serviceStopTimeout)
				runShutdown()
				s <- svc.Status{State: svc.Stopped}
				return false, 0
			}
		}
	}
}

// InstallService registers the cluster node as an automatic-start Windows
// service running under LocalSystem (NT AUTHORITY\SYSTEM).
func InstallService(name, displayName, desc, exePath string, args []string) error {
	if strings.TrimSpace(name) == "" {
		name = DefaultServiceName
	}
	if displayName == "" {
		displayName = name
	}
	if exePath == "" {
		return errors.New("executable path is required")
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect Windows service manager: %w", err)
	}
	defer func() { _ = m.Disconnect() }()

	if existing, err := m.OpenService(name); err == nil {
		_ = existing.Close()
		return fmt.Errorf("service %q already exists", name)
	}

	// Empty ServiceStartName instructs Windows SCM to run as LocalSystem.
	cfg := mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		ServiceStartName: "",
		DisplayName:      displayName,
		Description:      desc,
	}
	s, err := m.CreateService(name, exePath, cfg, args...)
	if err != nil {
		return fmt.Errorf("create service %q: %w", name, err)
	}
	defer func() { _ = s.Close() }()

	recovery := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}
	_ = s.SetRecoveryActions(recovery, 86400)
	return nil
}

// UninstallService gracefully stops the service if running and deletes it from SCM.
func UninstallService(name string) error {
	if strings.TrimSpace(name) == "" {
		name = DefaultServiceName
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect Windows service manager: %w", err)
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		return fmt.Errorf("open service %q: %w", name, err)
	}
	defer func() { _ = s.Close() }()

	if status, err := s.Query(); err == nil && status.State != svc.Stopped {
		if _, err := s.Control(svc.Stop); err == nil {
			_ = waitForServiceState(s, svc.Stopped, serviceWaitTimeout)
		}
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("delete service %q: %w", name, err)
	}
	return nil
}

// ControlService sends start, stop, pause, or continue to an installed Windows service.
func ControlService(name, action string) error {
	if strings.TrimSpace(name) == "" {
		name = DefaultServiceName
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect Windows service manager: %w", err)
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		return fmt.Errorf("open service %q: %w", name, err)
	}
	defer func() { _ = s.Close() }()

	switch strings.ToLower(strings.TrimSpace(action)) {
	case "start":
		if err := s.Start(); err != nil {
			return fmt.Errorf("start service %q: %w", name, err)
		}
		return waitForServiceState(s, svc.Running, serviceWaitTimeout)
	case "stop":
		if _, err := s.Control(svc.Stop); err != nil {
			return fmt.Errorf("stop service %q: %w", name, err)
		}
		return waitForServiceState(s, svc.Stopped, serviceWaitTimeout)
	case "pause":
		if _, err := s.Control(svc.Pause); err != nil {
			return fmt.Errorf("pause service %q: %w", name, err)
		}
		return waitForServiceState(s, svc.Paused, serviceWaitTimeout)
	case "continue":
		if _, err := s.Control(svc.Continue); err != nil {
			return fmt.Errorf("continue service %q: %w", name, err)
		}
		return waitForServiceState(s, svc.Running, serviceWaitTimeout)
	default:
		return fmt.Errorf("unsupported service action %q", action)
	}
}

// ServiceStatus returns the current SCM state of an installed Windows service.
func ServiceStatus(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		name = DefaultServiceName
	}
	m, err := mgr.Connect()
	if err != nil {
		return "", fmt.Errorf("connect Windows service manager: %w", err)
	}
	defer func() { _ = m.Disconnect() }()

	s, err := m.OpenService(name)
	if err != nil {
		return "", fmt.Errorf("open service %q: %w", name, err)
	}
	defer func() { _ = s.Close() }()

	status, err := s.Query()
	if err != nil {
		return "", fmt.Errorf("query service %q: %w", name, err)
	}
	return formatServiceState(status.State), nil
}

func waitForServiceState(s *mgr.Service, want svc.State, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		status, err := s.Query()
		if err != nil {
			return err
		}
		if status.State == want {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for service state %s (current: %s)", formatServiceState(want), formatServiceState(status.State))
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func formatServiceState(state svc.State) string {
	switch state {
	case svc.Stopped:
		return "stopped"
	case svc.StartPending:
		return "start_pending"
	case svc.StopPending:
		return "stop_pending"
	case svc.Running:
		return "running"
	case svc.ContinuePending:
		return "continue_pending"
	case svc.PausePending:
		return "pause_pending"
	case svc.Paused:
		return "paused"
	default:
		return fmt.Sprintf("unknown(%d)", state)
	}
}
