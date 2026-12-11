//go:build linux || darwin

package ptyd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/ptyproto"
	"github.com/rainchan/webmux/internal/runtime"
)

const (
	defaultInitialHandshakeTimeout = 15 * time.Second
	defaultPostExitRetention       = 24 * time.Hour
	defaultWriteTimeout            = 5 * time.Second
	maxPendingReplies              = 16
	maxAcceptConcurrency           = 8
	inputQueueCapacity             = 64
	maxSubmitDelayMs               = 5000
	maxSideChannelLabels           = 64
	maxSideChannelLabelBytes       = 16 << 10
)

type inputWork struct {
	master *masterConn
	ctx    context.Context
	isSub  bool
	seq    uint32
	data   []byte
	submit ptyproto.SubmitReq
}

// Options tunes Daemon timings and security checks (mainly for tests).
type Options struct {
	InitialHandshakeTimeout time.Duration
	PostExitRetention       time.Duration
	WriteTimeout            time.Duration
	// AllowSessionMarker disables rejecting peers carrying WEBMUX_SESSION_ID.
	// AllowSamePID permits in-process unit tests to dial their own Daemon.
	// Production Run() leaves both false.
	AllowSessionMarker bool
	AllowSamePID       bool
}

// Daemon hosts a single persistent PTY session and serves one active webmux
// serve controller at a time over a same-UID Unix domain socket.
type Daemon struct {
	spec     ptyproto.LaunchSpec
	opts     Options
	cmd      *exec.Cmd
	term     *os.File
	ring     *ptycore.RingBuffer
	listener net.Listener
	childPID int
	childID  runtime.Identity

	inputGate chan struct{}
	replyWake chan struct{}
	acceptSem chan struct{}
	inputQ    chan inputWork

	lifetime    context.Context
	endLifetime context.CancelFunc

	readerDone  chan struct{}
	cleanupDone chan struct{}
	repliesDone chan struct{}
	inputDone   chan struct{}
	childDone   chan struct{}
	done        chan struct{}

	closeOnce    sync.Once
	shutdownOnce sync.Once

	mu                sync.Mutex
	shuttingDown      bool
	cols              uint16
	rows              uint16
	lastActiveAt      time.Time
	everAttached      bool
	sideChannel       ptyproto.SideChannelState
	submissions       ptycore.SubmissionLog
	probe             ptycore.ProbeScanner
	replies           [][]byte
	hasReplies        atomic.Bool
	repaintTimer      *time.Timer
	exited            bool
	exitCode          int
	exitedAt          time.Time
	master            *masterConn
	hadFirstHandshake bool
	handshakeTimer    *time.Timer
	retentionTimer    *time.Timer
}

// Run executes the internal `webmux ptyd --spec-stdin` lifecycle: reads one
// LaunchSpec from stdin, starts the PTY and Unix listener, writes one
// LaunchReceipt line to stdout, detaches stdio, and serves until removed,
// terminated, or expired.
func Run(stdin io.Reader, stdout io.Writer) error {
	syscall.Umask(0o077)
	// Catch SIGHUP with a Go handler instead of SIG_IGN so the child PTY
	// process inherits SIG_DFL across exec and responds promptly to hangup.
	sighupCh := make(chan os.Signal, 1)
	signal.Notify(sighupCh, syscall.SIGHUP)
	defer signal.Stop(sighupCh)
	spec, err := ptyproto.ReadLaunchSpec(stdin)
	if err != nil {
		_ = ptyproto.WriteLaunchReceipt(stdout, ptyproto.LaunchReceipt{OK: false, Error: err.Error()})
		return err
	}
	d, err := Start(spec, Options{})
	if err != nil {
		_ = ptyproto.WriteLaunchReceipt(stdout, ptyproto.LaunchReceipt{OK: false, Error: err.Error()})
		return err
	}
	receipt := ptyproto.LaunchReceipt{
		OK:            true,
		PtydPID:       os.Getpid(),
		ChildPID:      d.childPID,
		ChildIdentity: d.childID,
		SocketPath:    spec.SocketPath,
		PIDPath:       spec.PIDPath,
	}
	if err := ptyproto.WriteLaunchReceipt(stdout, receipt); err != nil {
		d.Shutdown(true)
		return err
	}
	detachStdio()
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGTERM, os.Interrupt)
	defer signal.Stop(sigCh)
	select {
	case <-d.Done():
	case <-sigCh:
		d.Shutdown(true)
	}
	return nil
}

// Start launches a Daemon for spec. Callers use Done() to wait for exit and
// Shutdown() to terminate.
func Start(spec ptyproto.LaunchSpec, opts Options) (*Daemon, error) {
	if spec.ID == "" || spec.Generation == "" || len(spec.Argv) == 0 || spec.Argv[0] == "" || spec.SocketPath == "" {
		return nil, errors.New("invalid ptyd launch spec")
	}
	if spec.Kind == "" {
		spec.Kind = ptyproto.KindOrdinary
	}
	if spec.Cols == 0 || spec.Rows == 0 {
		spec.Cols, spec.Rows = 80, 24
	}
	if spec.ScrollbackBytes < 1 {
		spec.ScrollbackBytes = 2 << 20
	}
	if spec.ScrollbackBytes > ptyproto.MaxFramePayload-64 {
		return nil, fmt.Errorf("scrollbackBytes %d exceeds protocol limit", spec.ScrollbackBytes)
	}
	if opts.InitialHandshakeTimeout <= 0 {
		opts.InitialHandshakeTimeout = defaultInitialHandshakeTimeout
	}
	if opts.PostExitRetention <= 0 {
		opts.PostExitRetention = defaultPostExitRetention
	}
	if opts.WriteTimeout <= 0 {
		opts.WriteTimeout = defaultWriteTimeout
	}
	if err := ptycore.EnableReaper(); err != nil {
		return nil, fmt.Errorf("enable subreaper: %w", err)
	}
	ring, err := ptycore.NewRingBuffer(spec.ScrollbackBytes)
	if err != nil {
		return nil, err
	}
	listener, err := ptyproto.ListenSocket(spec.SocketPath)
	if err != nil {
		return nil, err
	}
	selfID, err := runtime.ProcessIdentity(os.Getpid())
	if err != nil {
		_ = listener.Close()
		ptyproto.RemoveFiles(spec.SocketPath, spec.PIDPath)
		return nil, fmt.Errorf("resolve ptyd identity: %w", err)
	}
	if err := ptyproto.WritePIDFile(spec.PIDPath, os.Getpid(), selfID); err != nil {
		_ = listener.Close()
		ptyproto.RemoveFiles(spec.SocketPath, spec.PIDPath)
		return nil, err
	}
	cmd, term, err := ptycore.StartRunTerminal(spec.ID, spec.Cwd, spec.Argv, spec.Env, spec.Cols, spec.Rows)
	// Clear session environment secrets from heap immediately after spawn.
	spec.Env = nil
	if err != nil {
		_ = listener.Close()
		ptyproto.RemoveFiles(spec.SocketPath, spec.PIDPath)
		return nil, err
	}
	childPID := cmd.Process.Pid
	childID, _ := runtime.ProcessIdentity(childPID)
	created := time.Now()
	if spec.CreatedAtUnix > 0 {
		created = time.UnixMilli(spec.CreatedAtUnix)
	}
	lifetime, endLifetime := context.WithCancel(context.Background())
	d := &Daemon{
		spec:         spec,
		opts:         opts,
		cmd:          cmd,
		term:         term,
		ring:         ring,
		listener:     listener,
		childPID:     childPID,
		childID:      childID,
		inputGate:    make(chan struct{}, 1),
		replyWake:    make(chan struct{}, 1),
		acceptSem:    make(chan struct{}, maxAcceptConcurrency),
		inputQ:       make(chan inputWork, inputQueueCapacity),
		lifetime:     lifetime,
		endLifetime:  endLifetime,
		readerDone:   make(chan struct{}),
		cleanupDone:  make(chan struct{}),
		repliesDone:  make(chan struct{}),
		inputDone:    make(chan struct{}),
		childDone:    make(chan struct{}),
		done:         make(chan struct{}),
		cols:         spec.Cols,
		rows:         spec.Rows,
		lastActiveAt: created,
		sideChannel: ptyproto.SideChannelState{
			UserTitle: spec.Name,
			ParentID:  spec.ParentID,
			Labels:    maps.Clone(spec.Labels),
		},
	}
	d.inputGate <- struct{}{}
	d.mu.Lock()
	d.handshakeTimer = time.AfterFunc(opts.InitialHandshakeTimeout, func() {
		d.mu.Lock()
		connected := d.hadFirstHandshake
		d.mu.Unlock()
		if !connected {
			d.Shutdown(true)
		}
	})
	d.mu.Unlock()
	go d.readLoop()
	go d.replyLoop()
	go d.inputLoop()
	go d.waitLoop()
	go d.acceptLoop()
	return d, nil
}

func (d *Daemon) Done() <-chan struct{} { return d.done }

func (d *Daemon) ChildPID() int { return d.childPID }

func (d *Daemon) SocketPath() string { return d.spec.SocketPath }

func (d *Daemon) hangupAndCleanup() {
	d.closeOnce.Do(func() {
		if d.childPID > 0 {
			_ = syscall.Kill(-d.childPID, syscall.SIGHUP)
		}
		go func() {
			defer close(d.cleanupDone)
			ptycore.CleanupOwnedProcesses(d.childPID, d.spec.ID)
		}()
	})
}

func (d *Daemon) forceKill() {
	ptycore.ForceOwnedSession(d.childPID, d.spec.ID)
}

func (d *Daemon) startRetentionLocked() {
	if !d.exited || d.master != nil || d.shuttingDown {
		return
	}
	if d.retentionTimer != nil {
		d.retentionTimer.Stop()
	}
	d.retentionTimer = time.AfterFunc(d.opts.PostExitRetention, func() {
		d.mu.Lock()
		expired := d.exited && d.master == nil && !d.shuttingDown
		d.mu.Unlock()
		if expired {
			d.Shutdown(false)
		}
	})
	go debug.FreeOSMemory()
}

// Shutdown stops accepting connections, optionally kills the child process
// tree, removes the socket and PID files, and closes Done().
func (d *Daemon) Shutdown(killChild bool) {
	d.shutdownOnce.Do(func() {
		d.mu.Lock()
		d.shuttingDown = true
		if d.handshakeTimer != nil {
			d.handshakeTimer.Stop()
			d.handshakeTimer = nil
		}
		if d.retentionTimer != nil {
			d.retentionTimer.Stop()
			d.retentionTimer = nil
		}
		if d.repaintTimer != nil {
			d.repaintTimer.Stop()
			d.repaintTimer = nil
		}
		master := d.master
		d.master = nil
		d.mu.Unlock()
		d.endLifetime()
		if master != nil {
			master.close()
		}
		_ = d.listener.Close()
		if killChild {
			d.hangupAndCleanup()
			select {
			case <-d.childDone:
			case <-time.After(8 * time.Second):
				d.forceKill()
				select {
				case <-d.childDone:
				case <-time.After(2 * time.Second):
				}
			}
		}
		ptyproto.RemoveFiles(d.spec.SocketPath, d.spec.PIDPath)
		close(d.done)
	})
}

func detachStdio() {
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		return
	}
	defer func() { _ = devNull.Close() }()
	fd := int(devNull.Fd())
	_ = dup2(fd, 0)
	_ = dup2(fd, 1)
	_ = dup2(fd, 2)
}
