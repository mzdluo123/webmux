package workspace

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

type catFileWorker struct {
	key        catFileKey
	generation uint64
	cmd        *exec.Cmd
	wait       func() error
	stdin      io.WriteCloser
	stdoutPipe io.Closer
	stdout     *bufio.Reader
	lastUsed   time.Time
	closed     atomic.Bool
	done       chan struct{}
}

func (p *catFilePool) spawn(key catFileKey, gen uint64) (*catFileWorker, error) {
	modeFlag := "--batch-check"
	if key.mode == catFileModeBatch {
		modeFlag = "--batch"
	}
	cmd := exec.Command(
		key.gitPath,
		"--no-pager",
		"-c", "core.fsmonitor=false",
		"-c", "core.quotepath=false",
		"--git-dir="+key.commonDir,
		"cat-file",
		modeFlag,
	)
	// Run from a neutral directory so pooled workers never hold a linked
	// worktree directory open (which would block worktree removal on Windows).
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"LC_ALL=C",
	)
	cmd.SysProcAttr = gitProcAttr()
	cmd.Stderr = io.Discard

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	wait, err := session.StartCommand(cmd)
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	if p.spawnHook != nil {
		p.spawnHook(key)
	}
	return &catFileWorker{
		key:        key,
		generation: gen,
		cmd:        cmd,
		wait:       wait,
		stdin:      stdin,
		stdoutPipe: stdout,
		stdout:     bufio.NewReaderSize(stdout, catFileStdoutBufSize),
		done:       make(chan struct{}),
	}, nil
}

func (w *catFileWorker) execute(ctx context.Context, oid string, limit int) (data []byte, keep bool, retry bool, err error) {
	abortDone := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(abortDone)
		_ = killGitProcessGroup(w.cmd)
	})

	data, keep, retry, err = w.runQuery(oid, limit)

	if !stop() {
		<-abortDone
		return nil, false, false, problemf(ErrTimeout, "Git 读取取消或超时")
	}
	return data, keep, retry, err
}

func (w *catFileWorker) runQuery(oid string, limit int) (data []byte, keep bool, retry bool, err error) {
	if _, err := io.WriteString(w.stdin, oid+"\n"); err != nil {
		return nil, false, true, errCatFileFallback
	}
	header, err := w.stdout.ReadString('\n')
	if err != nil {
		return nil, false, true, errCatFileFallback
	}
	header = strings.TrimRight(header, "\r\n")
	fields := strings.Fields(header)
	if len(fields) == 2 && fields[1] == "missing" {
		return nil, true, true, errCatFileMissing
	}
	if len(fields) == 2 && fields[1] == "ambiguous" {
		return nil, true, false, fmt.Errorf("执行 Git 读取失败: fatal: ambiguous object name %s", oid)
	}
	if len(fields) != 3 {
		return nil, false, true, errCatFileFallback
	}
	objType := fields[1]
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil || size < 0 {
		return nil, false, true, errCatFileFallback
	}

	if w.key.mode == catFileModeCheck {
		out := []byte(fields[2] + "\n")
		if len(out) > limit {
			return nil, true, false, problemf(ErrTooLarge, "Git 输出超过读取限制")
		}
		return out, true, false, nil
	}

	// --batch always emits <size> bytes plus a trailing '\n' after the header.
	// Annotated tags pointing to blobs are peeled by one-shot `git cat-file blob`,
	// so fall back on tag objects to preserve identical semantics.
	if objType == "tag" {
		return nil, false, false, errCatFileFallback
	}
	if objType != "blob" {
		return nil, false, false, fmt.Errorf("执行 Git 读取失败: fatal: git cat-file %s: bad file", oid)
	}
	if size > int64(limit) {
		return nil, false, false, problemf(ErrTooLarge, "Git 输出超过读取限制")
	}
	buf := make([]byte, int(size))
	if _, err := io.ReadFull(w.stdout, buf); err != nil {
		return nil, false, true, errCatFileFallback
	}
	delim, err := w.stdout.ReadByte()
	if err != nil || delim != '\n' {
		return nil, false, true, errCatFileFallback
	}
	return buf, true, false, nil
}

func (w *catFileWorker) close(graceful bool) {
	if !w.closed.CompareAndSwap(false, true) {
		<-w.done
		return
	}
	defer close(w.done)
	_ = w.stdin.Close()
	if !graceful {
		_ = killGitProcessGroup(w.cmd)
		_ = w.stdoutPipe.Close()
		_ = w.wait()
		return
	}
	eof := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, w.stdout)
		close(eof)
	}()
	timer := time.NewTimer(catFileShutdownWait)
	select {
	case <-eof:
		timer.Stop()
	case <-timer.C:
		_ = killGitProcessGroup(w.cmd)
		select {
		case <-eof:
		case <-time.After(500 * time.Millisecond):
			_ = w.stdoutPipe.Close()
			<-eof
		}
	}
	_ = w.wait()
}
