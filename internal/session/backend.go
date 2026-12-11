package session

import (
	"context"
	"time"

	"github.com/rainchan/webmux/internal/ptycore"
)

// runBackend abstracts the process and PTY hosting layer beneath a session run.
// Local in-process runs keep terminal/ring directly on *run (backend == nil);
// external Sidecar runs provide a non-nil runBackend implementation.
type runBackend interface {
	// ChildPID returns the root child process PID of the PTY session.
	ChildPID() int
	// HostPID returns the Sidecar daemon PID (0 for in-process runs).
	HostPID() int
	// Resize updates the PTY window grid.
	Resize(cols, rows uint16) error
	// Repaint requests a transient 100ms width pulse inside the host without
	// altering the logical grid.
	Repaint() error
	// Write writes raw input bytes to the PTY with context cancellation.
	Write(ctx context.Context, p []byte) (int, error)
	// Submit writes body + submit with optional delay inside the host's
	// serialized input gate and deduplication log.
	Submit(ctx context.Context, id, client, generation string, delay time.Duration, body, submit []byte) (ptycore.SubmissionStatus, error)
	// Snapshot returns up to maxBytes retained ring bytes (all retained bytes
	// when maxBytes <= 0) starting at fromOffset (0 for full snapshot), along
	// with the current [start, end] range and whether fromOffset was still
	// retained. Must be called without holding Session.mu.
	Snapshot(ctx context.Context, fromOffset uint64, wantAppend bool, maxBytes int) (data []byte, start, end uint64, ok bool, err error)
	// Hangup initiates graceful SIGHUP shutdown of the hosted process tree.
	Hangup()
	// Cleanup waits for process cleanup after Hangup.
	Cleanup()
	// ForceKill escalates immediately to SIGKILL.
	ForceKill()
	// Detach disconnects from the Sidecar while keeping the PTY alive.
	Detach(ctx context.Context) error
	// Remove instructs an exited Sidecar to delete its socket and exit.
	Remove(ctx context.Context) error
	// ExitCh closes once the hosted process has exited or the backend stops
	// unexpectedly without a graceful detach.
	ExitCh() <-chan struct{}
	// ExitCode returns the hosted process's exit code after ExitCh closes.
	ExitCode() int
	// Wait blocks until the hosted process exits and returns its exit code.
	Wait() int
	// CloseStream stops reading output from the host connection (e.g. after Detach).
	CloseStream() error
	// ReadChunk returns the next output chunk with its starting absolute offset.
	ReadChunk() (offset uint64, data []byte, err error)
	// SyncMeta pushes lightweight metadata/side-channel summary updates to the host.
	SyncMeta(patch any)
	// SetCallbacks registers optional asynchronous notifications from the host.
	SetCallbacks(onRingJump func(start, end uint64), onSubmit func(ptycore.SubmissionStatus))
}
