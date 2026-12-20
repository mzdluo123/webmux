//go:build linux

package multigate

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"
)

const (
	discoveryMinBackoff = 2 * time.Second
	discoveryMaxBackoff = 30 * time.Second
)

var errOIDCUnavailable = errors.New("OIDC is not ready")

// lazyOIDC validates local settings at startup, but only starts network
// discovery on an explicit login request. At most one discovery runs at a time.
type lazyOIDC struct {
	discover func() (OIDC, error)
	now      func() time.Time

	mu       sync.Mutex
	client   OIDC
	starting bool
	next     time.Time
	backoff  time.Duration
}

// NewLazyOIDC serves an adapter that discovers its provider on demand.
// ctx must be the service lifetime, not a request context: the provider
// retains it for subsequent signing-key retrieval.
func NewLazyOIDC(ctx context.Context, o OIDCOptions) (OIDC, error) {
	if o.Resolver == nil {
		return nil, errors.New("invalid OIDC configuration")
	}
	if err := validateOIDCOptions(o); err != nil {
		return nil, err
	}
	return &lazyOIDC{
		discover: func() (OIDC, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return NewOIDC(ctx, o)
		},
		now: time.Now,
	}, nil
}

func (o *lazyOIDC) beginClient() OIDC {
	o.mu.Lock()
	if o.client != nil || o.starting || o.now().Before(o.next) {
		c := o.client
		o.mu.Unlock()
		return c
	}
	o.starting = true
	o.mu.Unlock()

	c, err := o.discover()

	o.mu.Lock()
	defer o.mu.Unlock()
	o.starting = false
	if err == nil && c != nil {
		o.client = c
		return c
	}
	if o.backoff == 0 {
		o.backoff = discoveryMinBackoff
	} else {
		o.backoff = min(2*o.backoff, discoveryMaxBackoff)
	}
	o.next = o.now().Add(o.backoff)
	return nil
}

func (o *lazyOIDC) Begin(w http.ResponseWriter, r *http.Request) {
	c := o.beginClient()
	if c == nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "统一身份登录暂时不可用，请稍后重试。", http.StatusServiceUnavailable)
		return
	}
	c.Begin(w, r)
}

func (o *lazyOIDC) Finish(w http.ResponseWriter, r *http.Request) (User, error) {
	o.mu.Lock()
	c := o.client
	o.mu.Unlock()
	if c == nil {
		return User{}, errOIDCUnavailable
	}
	return c.Finish(w, r)
}
