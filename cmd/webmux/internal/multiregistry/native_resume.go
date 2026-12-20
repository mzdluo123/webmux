package multiregistry

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

// TerminalBinding is created and retained by the worker after validating
// a trusted broker request. Neither it nor the owner is accepted from the browser.
type TerminalBinding struct {
	Worker, Principal, Terminal, RunGeneration string
}

// ResolveOwner is called afresh at the target worker on every attachment.
// It must enforce target-local NSS/PAM/account policy before returning the
// exact authorized principal's worker-scoped Manager, never a global manager.
type ResolveOwner func(context.Context, TerminalBinding) (*session.Manager, error)

// NativeTerminalResume holds only one worker-local attachment. The existing
// Session owns all terminal output and handles native snapshot and byte replay.
type NativeTerminalResume struct {
	mu                   sync.Mutex
	binding              TerminalBinding
	client               string
	authorizing, revoked bool
	active               *NativeSubscription
}

type NativeSubscription struct {
	sub      *session.Subscriber
	terminal *session.Session
	parent   *NativeTerminalResume
	stop     func() bool
	once     sync.Once
	done     chan struct{}
}

func NewNativeTerminalResume(b TerminalBinding) (*NativeTerminalResume, error) {
	if !identifier.MatchString(b.Worker) || !cleanRef(b.Principal) || !cleanRef(b.Terminal) || !cleanRef(b.RunGeneration) {
		return nil, ErrInvalid
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, ErrUnavailable
	}
	return &NativeTerminalResume{binding: b, client: base64.RawURLEncoding.EncodeToString(raw[:])}, nil
}

// Attach advances only an existing run. The underlying native ring is the
// sole history source. It emits position/reset control before replay bytes,
// so the caller must preserve native Ordering, Generation and Offset.
func (r *NativeTerminalResume) Attach(ctx context.Context, b TerminalBinding, offset uint64, authorize ResolveOwner) (*NativeSubscription, error) {
	if b != r.binding || authorize == nil || ctx.Err() != nil {
		return nil, ErrUnavailable
	}
	r.mu.Lock()
	if r.revoked || r.authorizing || r.active != nil {
		r.mu.Unlock()
		return nil, ErrUnavailable
	}
	r.authorizing = true
	r.mu.Unlock()
	authorizationCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	owner, err := authorize(authorizationCtx, r.binding)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.authorizing = false
	if r.revoked || authorizationCtx.Err() != nil || err != nil || owner == nil {
		return nil, ErrUnavailable
	}
	terminal, err := owner.Get(r.binding.Terminal)
	if err != nil {
		return nil, ErrUnavailable
	}
	sub, err := terminal.AttachClientForRun(session.AttachOptions{Client: r.client, Resume: &session.ResumePoint{
		Generation: r.binding.RunGeneration, Offset: offset,
	}}, r.binding.RunGeneration)
	if err != nil {
		return nil, ErrUnavailable
	}
	if ctx.Err() != nil {
		terminal.Detach(sub)
		return nil, ErrUnavailable
	}
	out := &NativeSubscription{sub: sub, terminal: terminal, parent: r, done: make(chan struct{})}
	r.active = out
	out.stop = context.AfterFunc(ctx, out.Close)
	return out, nil
}

// Revoke disables this binding and cancels its display subscription. It does
// not call Stop/EndRun, and cannot execute or resend any input.
func (r *NativeTerminalResume) Revoke() {
	r.mu.Lock()
	r.revoked = true
	a := r.active
	r.mu.Unlock()
	if a != nil {
		a.Close()
	}
}

// Done closes on detach/revocation; consumers must stop relaying output
// immediately and discard any queue remaining after Done.
func (a *NativeSubscription) Done() <-chan struct{}          { return a.done }
func (a *NativeSubscription) Output() <-chan session.Message { return a.sub.Out }
func (a *NativeSubscription) Slow() <-chan struct{}          { return a.sub.Slow }
func (a *NativeSubscription) Release(m session.Message)      { a.sub.Release(m) }

// Close detaches only this exact subscriber and releases its queue.
func (a *NativeSubscription) Close() {
	a.once.Do(func() {
		r := a.parent
		r.mu.Lock()
		defer r.mu.Unlock()
		if a.stop != nil {
			a.stop()
		}
		close(a.done)
		a.terminal.Detach(a.sub)
		if r.active == a {
			r.active = nil
		}
	})
}
