package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/localclient"
	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

// DefaultStopTimeout is how long stop waits before SIGKILL.
const DefaultStopTimeout = 15 * time.Second

// StopOptions configures `webmux stop`.
type StopOptions struct {
	Force        bool
	KillSessions bool
	Timeout      time.Duration
}

// Stop implements `webmux stop`. Without a live record and local API it
// never signals anything. It returns the result and exit code.
func Stop(ctx context.Context, t Target, force bool, timeout time.Duration) (contract.StopV1, int) {
	return StopWithOptions(ctx, t, StopOptions{Force: force, Timeout: timeout})
}

// StopWithOptions implements `webmux stop` with optional --kill-sessions.
func StopWithOptions(ctx context.Context, t Target, opts StopOptions) (contract.StopV1, int) {
	if t.ConfigErr != nil {
		return stopResult(contract.StopError, "configuration: "+t.ConfigErr.Error())
	}
	local := t.LocalClient()
	defer local.Close()
	statusCtx, cancel := context.WithTimeout(ctx, RequestTimeout)
	status, err := local.Status(statusCtx)
	cancel()
	if err == nil && status.PID != nil {
		identity, idErr := runtime.ProcessIdentity(*status.PID)
		shutdownCtx, cancel := context.WithTimeout(ctx, RequestTimeout)
		resp, err := local.ShutdownWithOptions(shutdownCtx, contract.ShutdownRequest{
			Force:        opts.Force,
			KillSessions: opts.KillSessions,
		})
		cancel()
		var apiErr *localclient.APIError
		switch {
		case err == nil && idErr == nil:
			res, code := wait(ctx, *status.PID, identity, opts.Timeout)
			if opts.KillSessions {
				cleanupOfflineSidecars(ctx, t)
			} else if res.Result == contract.StopStopped {
				res.PreservedSessions = resp.PreservedSessions
			}
			return res, code
		case err == nil:
			res, code := stopResult(contract.StopStopped, "stopped")
			if opts.KillSessions {
				cleanupOfflineSidecars(ctx, t)
			} else {
				res.PreservedSessions = resp.PreservedSessions
			}
			return res, code
		case errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict:
			return stopResult(contract.StopRefused, apiErr.Message)
		case errors.As(err, &apiErr):
			return stopResult(contract.StopError, apiErr.Message)
		}
		// The API stopped answering mid-request: fall back to signals.
	}
	if t.Record != nil {
		if hint := runtime.ManagerHint(t.Record.Launcher); hint != "" && !opts.Force {
			if opts.KillSessions {
				return stopResult(contract.StopRefused, fmt.Sprintf("WebMux is managed by %s; use `%s` (or --force --kill-sessions)", t.Record.Launcher, hint))
			}
			return stopResult(contract.StopRefused, fmt.Sprintf("WebMux is managed by %s; use `%s` (or --force)", t.Record.Launcher, hint))
		}
		if err := t.Record.Alive(); err != nil {
			if opts.KillSessions {
				if cleaned := cleanupOfflineSidecars(ctx, t); cleaned > 0 {
					return stopResult(contract.StopStopped, fmt.Sprintf("stopped %d surviving terminal session(s)", cleaned))
				}
			}
			return stopResult(contract.StopNotRunning, "not running")
		}
		if err := terminateProcess(t.Record.PID, t.Record.Identity); err != nil {
			if errors.Is(err, runtime.ErrNoProcess) {
				if opts.KillSessions {
					if cleaned := cleanupOfflineSidecars(ctx, t); cleaned > 0 {
						return stopResult(contract.StopStopped, fmt.Sprintf("stopped %d surviving terminal session(s)", cleaned))
					}
				}
				return stopResult(contract.StopNotRunning, "not running")
			}
			return stopResult(contract.StopError, fmt.Sprintf("signal PID %d: %v", t.Record.PID, err))
		}
		res, code := wait(ctx, t.Record.PID, t.Record.Identity, opts.Timeout)
		if opts.KillSessions {
			cleanupOfflineSidecars(ctx, t)
		}
		return res, code
	}
	health, _ := ProbeConfigured(ctx, t)
	switch health.Status {
	case contract.HealthOK, contract.HealthUnauthorized:
		return stopResult(contract.StopError, "a WebMux on "+t.Config.Listen+" has no runtime record or local API (an older version or another state directory); no stoppable instance found")
	}
	if opts.KillSessions {
		if cleaned := cleanupOfflineSidecars(ctx, t); cleaned > 0 {
			return stopResult(contract.StopStopped, fmt.Sprintf("stopped %d surviving terminal session(s)", cleaned))
		}
	}
	return stopResult(contract.StopNotRunning, "not running")
}

func cleanupOfflineSidecars(ctx context.Context, t Target) int {
	if t.Config.StateDir == "" {
		return 0
	}
	ptyDir, err := runtime.PTYDir(t.Config.StateDir, os.Getenv)
	if err != nil {
		return 0
	}
	cleanCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return ptyproto.CleanupAll(cleanCtx, ptyDir)
}

// wait polls until the identified process is gone, then SIGKILLs it.
func wait(ctx context.Context, pid int, identity runtime.Identity, timeout time.Duration) (contract.StopV1, int) {
	record := runtime.Record{PID: pid, Identity: identity}
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for time.Now().Before(deadline) {
		if record.Alive() != nil {
			return stopResult(contract.StopStopped, "stopped")
		}
		select {
		case <-ctx.Done():
			return stopResult(contract.StopError, ctx.Err().Error())
		case <-ticker.C:
		}
	}
	if record.Alive() != nil {
		return stopResult(contract.StopStopped, "stopped")
	}
	_ = killProcess(pid, identity)
	return stopResult(contract.StopKilled, fmt.Sprintf("PID %d did not exit within %s and was killed", pid, timeout))
}

func stopResult(result, message string) (contract.StopV1, int) {
	code := contract.ExitOK
	if result == contract.StopRefused || result == contract.StopError {
		code = contract.ExitError
	}
	return contract.StopV1{V: contract.V, Result: result, Message: message}, code
}
