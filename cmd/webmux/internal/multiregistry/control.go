// Package multiregistry owns fleet control-connection state. It does not
// implement transport authentication, launch workers, or relay traffic.
package multiregistry

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxWorkers          = 10000
	MaxPending          = 4096
	MaxPendingPerWorker = 32
	AttachmentTTL       = 30 * time.Second
)

var (
	ErrInvalid     = errors.New("invalid fleet configuration or request")
	ErrUnavailable = errors.New("fleet worker unavailable")
	ErrBusy        = errors.New("fleet request limit reached")
	ErrAttachment  = errors.New("attachment unavailable")
	identifier     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
)

// Worker describes operator-enrolled metadata. It contains no routable
// worker endpoint, user credential, or connection details.
type Worker struct {
	ID    string
	Label string
}

// Control is the identity of one live, authenticated control connection.
// This process-local handle is not a credential and is never serialized.
type Control struct {
	worker  Worker
	pending map[string]struct{}
}

// Attachment correlates an already-authorized master-side user request
// with a separately authenticated outgoing worker data connection. Session
// and Request are opaque local references; they are not sent to the worker.
type Attachment struct {
	Session string
	Request string
}

type pending struct {
	control    *Control
	attachment Attachment
	deadline   time.Time
}

// Registry surfaces only live, pre-enrolled workers. The transport must call
// Connect only after authenticating a configured worker identity and must
// authenticate the data connection independently before calling Claim.
type Registry struct {
	mu       sync.Mutex
	enrolled map[string]Worker
	live     map[string]*Control
	pending  map[string]pending
}

func New(workers []Worker) (*Registry, error) {
	if len(workers) == 0 || len(workers) > MaxWorkers {
		return nil, ErrInvalid
	}
	r := &Registry{
		enrolled: make(map[string]Worker, len(workers)),
		live:     make(map[string]*Control),
		pending:  make(map[string]pending),
	}
	for _, w := range workers {
		if !identifier.MatchString(w.ID) || !cleanRef(w.Label) {
			return nil, ErrInvalid
		}
		if _, exists := r.enrolled[w.ID]; exists {
			return nil, ErrInvalid
		}
		r.enrolled[w.ID] = w
	}
	return r, nil
}

func cleanRef(s string) bool {
	return len(s) > 0 && len(s) <= 128 && utf8.ValidString(s) &&
		strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) == -1
}

// Connect adds a worker validated by the control transport. A duplicate
// connection never silently replaces the current control owner.
func (r *Registry) Connect(workerID string) (*Control, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w, enrolled := r.enrolled[workerID]
	if !enrolled {
		return nil, ErrUnavailable
	}
	if r.live[workerID] != nil {
		return nil, ErrBusy
	}
	c := &Control{worker: w, pending: make(map[string]struct{})}
	r.live[workerID] = c
	return c, nil
}

// Disconnect removes precisely the provided connection generation. Late
// cleanup by the old handle cannot remove a replacement.
func (r *Registry) Disconnect(c *Control) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.current(c) {
		return
	}
	for token := range c.pending {
		r.erase(token)
	}
	delete(r.live, c.worker.ID)
}

func (r *Registry) current(c *Control) bool {
	return c != nil && r.live[c.worker.ID] == c
}

func (r *Registry) Lookup(workerID string) *Control {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.live[workerID]
}

func (r *Registry) LiveWorkers() []Worker {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Worker, 0, len(r.live))
	for _, c := range r.live {
		out = append(out, c.worker)
	}
	slices.SortFunc(out, func(a, b Worker) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Issue stores a single pending attachment after authorization. The worker
// receives only the opaque token and fields separately approved by its
// eventual fixed operation schema, not arbitrary addresses or commands.
func (r *Registry) Issue(c *Control, a Attachment, now time.Time) (string, error) {
	if !cleanRef(a.Session) || !cleanRef(a.Request) {
		return "", ErrInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.current(c) {
		return "", ErrUnavailable
	}
	if len(r.pending) >= MaxPending || len(c.pending) >= MaxPendingPerWorker {
		r.expire(now)
		if len(r.pending) >= MaxPending || len(c.pending) >= MaxPendingPerWorker {
			return "", ErrBusy
		}
	}
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", ErrUnavailable
	}
	token := base64.RawURLEncoding.EncodeToString(buf[:])
	if _, exists := r.pending[token]; exists {
		return "", ErrUnavailable
	}
	r.pending[token] = pending{control: c, attachment: a, deadline: now.Add(AttachmentTTL)}
	c.pending[token] = struct{}{}
	return token, nil
}

// Claim consumes a token for the same live connection generation. A claim
// by another worker does not alter the authorized worker's attachment.
// The caller must still verify that the browser session may attach before
// pairing any transports and must close active streams on local revocation.
func (r *Registry) Claim(c *Control, token string, now time.Time) (Attachment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(token) != 43 || !r.current(c) {
		return Attachment{}, ErrAttachment
	}
	p, ok := r.pending[token]
	if !ok || p.control != c {
		return Attachment{}, ErrAttachment
	}
	r.erase(token)
	if !now.Before(p.deadline) {
		return Attachment{}, ErrAttachment
	}
	return p.attachment, nil
}

func (r *Registry) CancelSession(session string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for token, p := range r.pending {
		if p.attachment.Session == session {
			r.erase(token)
		}
	}
}

// Expire is optional periodic housekeeping for the transport. Claim always
// enforces the deadline even if this sweep has not run.
func (r *Registry) Expire(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expire(now)
}

func (r *Registry) expire(now time.Time) {
	for token, p := range r.pending {
		if !now.Before(p.deadline) {
			r.erase(token)
		}
	}
}

func (r *Registry) erase(token string) {
	p := r.pending[token]
	delete(p.control.pending, token)
	delete(r.pending, token)
}
