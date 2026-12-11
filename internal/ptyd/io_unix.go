//go:build linux || darwin

package ptyd

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/rainchan/webmux/internal/ptycore"
	"github.com/rainchan/webmux/internal/ptyproto"
)

func (d *Daemon) readLoop() {
	defer close(d.readerDone)
	buf := make([]byte, 32768)
	for {
		n, err := d.term.Read(buf)
		if n > 0 {
			p := buf[:n]
			d.mu.Lock()
			d.ring.Write(p)
			d.lastActiveAt = time.Now()
			d.probe.Feed(p, func() {
				if d.spec.ProgramStatus {
					d.queueReplyLocked(ptycore.ProgramStatusReplyBytes)
				}
			}, func() {
				if !d.everAttached {
					d.queueReplyLocked(ptycore.PrimaryAttrsReplyBytes)
				}
			})
			master := d.master
			d.mu.Unlock()
			if master != nil {
				master.wakeOutput()
			}
		}
		if err != nil {
			return
		}
	}
}

func (d *Daemon) queueReplyLocked(reply []byte) {
	if len(d.replies) >= maxPendingReplies {
		return
	}
	d.replies = append(d.replies, reply)
	d.hasReplies.Store(true)
	select {
	case d.replyWake <- struct{}{}:
	default:
	}
}

func (d *Daemon) replyLoop() {
	defer close(d.repliesDone)
	for {
		select {
		case <-d.lifetime.Done():
			return
		case <-d.replyWake:
			if !d.hasReplies.Load() {
				continue
			}
			ctx, cancel := context.WithTimeout(d.lifetime, 10*time.Second)
			_ = d.flushRepliesOnly(ctx)
			cancel()
		}
	}
}

func (d *Daemon) flushRepliesOnly(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-d.childDone:
		return os.ErrClosed
	case <-d.inputGate:
	}
	defer func() { d.inputGate <- struct{}{} }()
	return d.flushRepliesGated(ctx)
}

func (d *Daemon) flushRepliesGated(ctx context.Context) error {
	for {
		d.mu.Lock()
		if len(d.replies) == 0 {
			d.hasReplies.Store(false)
			d.mu.Unlock()
			return nil
		}
		reply := d.replies[0]
		d.replies = d.replies[1:]
		if len(d.replies) == 0 {
			d.hasReplies.Store(false)
		}
		d.mu.Unlock()
		if n, err := ptycore.WriteTerminal(ctx, d.term, reply); err != nil {
			if n == 0 && !errors.Is(err, os.ErrClosed) && d.lifetime.Err() == nil {
				d.mu.Lock()
				if len(d.replies) < maxPendingReplies {
					d.replies = append([][]byte{reply}, d.replies...)
					d.hasReplies.Store(true)
				}
				d.mu.Unlock()
			}
			return err
		}
	}
}

func (d *Daemon) writePartsGated(ctx context.Context, delay time.Duration, parts ...[]byte) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-d.childDone:
		return 0, os.ErrClosed
	case <-d.inputGate:
	}
	defer func() { d.inputGate <- struct{}{} }()
	replyCtx, replyCancel := context.WithTimeout(d.lifetime, 10*time.Second)
	err := d.flushRepliesGated(replyCtx)
	replyCancel()
	if err != nil {
		return 0, err
	}
	written := 0
	for _, p := range parts {
		if len(p) == 0 {
			continue
		}
		if written > 0 && delay > 0 {
			select {
			case <-ctx.Done():
				return written, ctx.Err()
			case <-d.childDone:
				return written, os.ErrClosed
			case <-time.After(delay):
			}
		}
		if err := ctx.Err(); err != nil {
			return written, err
		}
		n, err := ptycore.WriteTerminal(ctx, d.term, p)
		written += n
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

func (d *Daemon) waitLoop() {
	err := d.cmd.Wait()
	ptycore.ReleaseLeader(d.childPID)
	code := ptycore.ExitCode(d.cmd, err)
	d.hangupAndCleanup()
	<-d.cleanupDone
	drain := time.NewTimer(time.Second)
	select {
	case <-d.readerDone:
		drain.Stop()
	case <-drain.C:
		_ = d.term.Close()
		<-d.readerDone
	}
	_ = d.term.Close()

	now := time.Now()
	d.mu.Lock()
	if d.repaintTimer != nil {
		d.repaintTimer.Stop()
		d.repaintTimer = nil
	}
	d.exited = true
	d.exitCode = code
	d.exitedAt = now
	master := d.master
	streaming := master != nil && master.isStreaming()
	if master == nil {
		d.startRetentionLocked()
	}
	d.mu.Unlock()

	d.endLifetime()
	close(d.childDone)
	<-d.repliesDone

	if master != nil && streaming {
		master.wakeOutput()
		master.enqueueJSON(ptyproto.FrameExited, ptyproto.ExitedEvent{
			ExitCode:     code,
			ExitedAtUnix: now.UnixMilli(),
		})
	}
}
