//go:build windows

package session

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/rainchan/webmux/internal/pathutil"
	"golang.org/x/sys/windows"
)

type ptyHandle = *conptyTerminal

var (
	modKernel32                   = windows.NewLazySystemDLL("kernel32.dll")
	procUpdateProcThreadAttribute = modKernel32.NewProc("UpdateProcThreadAttribute")
)

const conptyCleanupGraceMS = 2000

// conptyTerminal owns one Windows ConPTY session: its HPCON pseudo console,
// overlapped input pipe (for cancellable WriteContext), synchronous output
// pipe, leader process handle, and KILL_ON_JOB_CLOSE Job Object.
type conptyTerminal struct {
	pid     uint32
	proc    windows.Handle
	outFile *os.File

	mu        sync.Mutex
	hpc       windows.Handle
	hpcClosed bool
	job       windows.Handle
	jobClosed bool

	inMu     sync.RWMutex
	inWrite  windows.Handle
	inClosed bool

	closeOnce sync.Once
}

func clampCoord(v uint16) int16 {
	if v == 0 {
		return 1
	}
	if v > math.MaxInt16 {
		return math.MaxInt16
	}
	return int16(v)
}

func startRunTerminal(_ string, cwd string, argv, env []string, cols, rows uint16) (*exec.Cmd, ptyHandle, error) {
	if len(argv) == 0 || argv[0] == "" {
		return nil, nil, fmt.Errorf("%w: command requires an executable", ErrInvalid)
	}
	resolved, err := lookPath(argv[0], cwd, env)
	if err != nil {
		return nil, nil, err
	}
	inRead, inWrite, err := createConPTYInputPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("create conpty input pipe: %w", err)
	}
	var outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		_ = windows.CloseHandle(inRead)
		_ = windows.CloseHandle(inWrite)
		return nil, nil, fmt.Errorf("create conpty output pipe: %w", err)
	}

	coord := windows.Coord{X: clampCoord(cols), Y: clampCoord(rows)}
	var hpc windows.Handle
	if err := windows.CreatePseudoConsole(coord, inRead, outWrite, 0, &hpc); err != nil {
		_ = windows.CloseHandle(inRead)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		_ = windows.CloseHandle(outWrite)
		return nil, nil, fmt.Errorf("create pseudo console: %w", err)
	}
	// ConPTY holds its own duplicates of the slave pipe ends.
	_ = windows.CloseHandle(inRead)
	_ = windows.CloseHandle(outWrite)

	job, err := createKillOnCloseJob()
	if err != nil {
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		windows.ClosePseudoConsole(hpc)
		return nil, nil, fmt.Errorf("create job object: %w", err)
	}

	pi, err := spawnConPTYProcess(hpc, resolved, argv, cwd, env)
	if err != nil {
		_ = windows.CloseHandle(job)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		windows.ClosePseudoConsole(hpc)
		return nil, nil, err
	}
	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		_ = windows.TerminateProcess(pi.Process, 1)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		_ = windows.CloseHandle(job)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		windows.ClosePseudoConsole(hpc)
		return nil, nil, fmt.Errorf("assign process to job object: %w", err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(pi.Thread)
		_ = windows.CloseHandle(pi.Process)
		_ = windows.CloseHandle(job)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		windows.ClosePseudoConsole(hpc)
		return nil, nil, fmt.Errorf("resume process: %w", err)
	}
	_ = windows.CloseHandle(pi.Thread)

	term := &conptyTerminal{
		pid:     pi.ProcessId,
		proc:    pi.Process,
		outFile: os.NewFile(uintptr(outRead), "conpty-out"),
		hpc:     hpc,
		job:     job,
		inWrite: inWrite,
	}
	return nil, term, nil
}

func spawnConPTYProcess(hpc windows.Handle, resolved string, argv []string, cwd string, env []string) (windows.ProcessInformation, error) {
	var pi windows.ProcessInformation
	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return pi, fmt.Errorf("alloc proc thread attribute list: %w", err)
	}
	defer attrList.Delete()

	// Call UpdateProcThreadAttribute directly with uintptr(hpc) so the HPCON
	// handle value is never stored in a Go []unsafe.Pointer slice.
	r1, _, callErr := procUpdateProcThreadAttribute.Call(
		uintptr(unsafe.Pointer(attrList.List())),
		0,
		windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		uintptr(hpc),
		unsafe.Sizeof(hpc),
		0,
		0,
	)
	if r1 == 0 {
		return pi, fmt.Errorf("update pseudo console attribute: %w", callErr)
	}

	var appName *uint16
	var rawCmdLine string
	ext := filepath.Ext(resolved)
	if strings.EqualFold(ext, ".bat") || strings.EqualFold(ext, ".cmd") {
		comspec := pathutil.EnvValue(env, "COMSPEC")
		if comspec == "" {
			comspec = os.Getenv("COMSPEC")
		}
		if comspec == "" {
			comspec = filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
		}
		appName, err = windows.UTF16PtrFromString(comspec)
		if err != nil {
			return pi, err
		}
		rawCmdLine, err = buildBatchCommandLine(comspec, resolved, argv[1:])
		if err != nil {
			return pi, err
		}
	} else {
		appName, err = windows.UTF16PtrFromString(resolved)
		if err != nil {
			return pi, err
		}
		rawCmdLine = windows.ComposeCommandLine(argv)
	}
	cmdLine, err := windows.UTF16PtrFromString(rawCmdLine)
	if err != nil {
		return pi, err
	}
	var dirPtr *uint16
	if cwd != "" {
		dirPtr, err = windows.UTF16PtrFromString(cwd)
		if err != nil {
			return pi, err
		}
	}
	envBlock, err := encodeWindowsEnvBlock(env)
	if err != nil {
		return pi, err
	}

	var siEx windows.StartupInfoEx
	siEx.Cb = uint32(unsafe.Sizeof(siEx))
	// STARTF_USESTDHANDLES with zeroed StdInput/StdOutput/StdError prevents
	// CreateProcessW from inheriting the parent's redirected pipes/log files
	// when attaching the child to a ConPTY.
	siEx.Flags = windows.STARTF_USESTDHANDLES
	siEx.ProcThreadAttributeList = attrList.List()

	flags := uint32(windows.CREATE_SUSPENDED | windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	err = windows.CreateProcess(appName, cmdLine, nil, nil, false, flags, &envBlock[0], dirPtr, &siEx.StartupInfo, &pi)
	runtime.KeepAlive(envBlock)
	runtime.KeepAlive(&siEx)
	runtime.KeepAlive(attrList)
	if err != nil {
		return pi, fmt.Errorf("create process %s: %w", resolved, err)
	}
	return pi, nil
}

func (t *conptyTerminal) Read(p []byte) (int, error) {
	return t.outFile.Read(p)
}

func (t *conptyTerminal) WriteContext(ctx context.Context, p []byte) (int, error) {
	t.inMu.RLock()
	defer t.inMu.RUnlock()
	if t.inClosed || t.inWrite == 0 {
		return 0, os.ErrClosed
	}
	total := 0
	for len(p) > 0 {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		ioEv, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			return total, err
		}
		cancelEv, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			_ = windows.CloseHandle(ioEv)
			return total, err
		}
		var ol windows.Overlapped
		ol.HEvent = ioEv
		var pinner runtime.Pinner
		pinner.Pin(unsafe.SliceData(p))
		pinner.Pin(&ol)
		var written uint32
		writeErr := windows.WriteFile(t.inWrite, p, &written, &ol)
		if writeErr == nil {
			err := windows.GetOverlappedResult(t.inWrite, &ol, &written, false)
			pinner.Unpin()
			_ = windows.CloseHandle(ioEv)
			_ = windows.CloseHandle(cancelEv)
			if err != nil {
				return total, err
			}
		} else if errors.Is(writeErr, windows.ERROR_IO_PENDING) {
			cancelled := make(chan struct{})
			stop := context.AfterFunc(ctx, func() {
				defer close(cancelled)
				_ = windows.SetEvent(cancelEv)
			})
			r, waitErr := windows.WaitForMultipleObjects([]windows.Handle{ioEv, cancelEv}, false, windows.INFINITE)
			if !stop() {
				<-cancelled
			}
			if waitErr != nil || r != windows.WAIT_OBJECT_0 {
				_ = windows.CancelIoEx(t.inWrite, &ol)
				_ = windows.GetOverlappedResult(t.inWrite, &ol, &written, true)
				pinner.Unpin()
				total += int(written)
				_ = windows.CloseHandle(ioEv)
				_ = windows.CloseHandle(cancelEv)
				if ctx.Err() != nil {
					return total, ctx.Err()
				}
				if waitErr != nil {
					return total, waitErr
				}
				return total, os.ErrClosed
			}
			err := windows.GetOverlappedResult(t.inWrite, &ol, &written, false)
			pinner.Unpin()
			_ = windows.CloseHandle(ioEv)
			_ = windows.CloseHandle(cancelEv)
			if err != nil {
				return total, err
			}
		} else {
			pinner.Unpin()
			_ = windows.CloseHandle(ioEv)
			_ = windows.CloseHandle(cancelEv)
			return total, writeErr
		}
		if written == 0 {
			return total, os.ErrClosed
		}
		total += int(written)
		p = p[written:]
	}
	return total, nil
}

func (t *conptyTerminal) Resize(cols, rows uint16) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hpcClosed || t.hpc == 0 {
		return os.ErrClosed
	}
	return windows.ResizePseudoConsole(t.hpc, windows.Coord{X: clampCoord(cols), Y: clampCoord(rows)})
}

func (t *conptyTerminal) closePseudoConsole() {
	t.mu.Lock()
	if t.hpcClosed || t.hpc == 0 {
		t.mu.Unlock()
		return
	}
	hpc := t.hpc
	t.hpc = 0
	t.hpcClosed = true
	t.mu.Unlock()
	windows.ClosePseudoConsole(hpc)
}

func (t *conptyTerminal) terminateJob() {
	t.mu.Lock()
	if t.jobClosed || t.job == 0 {
		t.mu.Unlock()
		return
	}
	job := t.job
	t.job = 0
	t.jobClosed = true
	t.mu.Unlock()
	_ = windows.TerminateJobObject(job, 1)
	_ = windows.CloseHandle(job)
}

func (t *conptyTerminal) Wait() int {
	r, err := windows.WaitForSingleObject(t.proc, windows.INFINITE)
	if err != nil || r != windows.WAIT_OBJECT_0 {
		return -1
	}
	var code uint32
	if err := windows.GetExitCodeProcess(t.proc, &code); err != nil {
		return -1
	}
	return int(code)
}

func (t *conptyTerminal) Cleanup() {
	_, _ = windows.WaitForSingleObject(t.proc, conptyCleanupGraceMS)
	t.terminateJob()
}

func (t *conptyTerminal) Force() {
	t.terminateJob()
	go t.closePseudoConsole()
}

func (t *conptyTerminal) Close() error {
	t.closeOnce.Do(func() {
		t.inMu.RLock()
		h := t.inWrite
		t.inMu.RUnlock()
		if h != 0 {
			_ = windows.CancelIoEx(h, nil)
		}
		t.inMu.Lock()
		if !t.inClosed && t.inWrite != 0 {
			_ = windows.CloseHandle(t.inWrite)
			t.inWrite = 0
			t.inClosed = true
		}
		t.inMu.Unlock()
		// Close outFile and terminate the Job Object BEFORE ClosePseudoConsole
		// so conhost.exe never deadlocks waiting to flush into an unread pipe.
		if t.outFile != nil {
			_ = t.outFile.Close()
		}
		t.terminateJob()
		t.closePseudoConsole()
		if t.proc != 0 {
			_ = windows.CloseHandle(t.proc)
			t.proc = 0
		}
	})
	return nil
}

func abortRunTerminal(_ *exec.Cmd, term ptyHandle, _ string) {
	if term != nil {
		term.Force()
		_ = term.Close()
	}
}

func writeTerminal(ctx context.Context, term ptyHandle, p []byte) (int, error) {
	return term.WriteContext(ctx, p)
}

func (r *run) pid() int {
	if r == nil || r.terminal == nil {
		return 0
	}
	return int(r.terminal.pid)
}

func (r *run) hangup(_ string) {
	if r != nil && r.terminal != nil {
		// Run asynchronously so a child ignoring CTRL_CLOSE_EVENT cannot block
		// Session.Close or EndRun before Cleanup/Force terminates the job.
		go r.terminal.closePseudoConsole()
	}
}

func (r *run) cleanup(_ string) {
	if r != nil && r.terminal != nil {
		r.terminal.Cleanup()
	}
}

func (r *run) force(_ string) {
	if r != nil && r.terminal != nil {
		r.terminal.Force()
	}
}

func (r *run) waitProcess() int {
	return r.terminal.Wait()
}

func exitCode(cmd *exec.Cmd, err error) int {
	if err == nil {
		return 0
	}
	if cmd.ProcessState == nil {
		return -1
	}
	return cmd.ProcessState.ExitCode()
}

func sidecarAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW,
	}
}
