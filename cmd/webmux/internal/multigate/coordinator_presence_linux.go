//go:build linux

package multigate

import (
	"context"
	"net/http"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

// CoordinatorPresencePolicy supplies a verified subject's server-side node
// visibility. On authorization change it must cancel Lifetime so callers can
// reauthorize. It must never return access based on another node's login.
type CoordinatorPresencePolicy func(ctx context.Context, issuer, subject string) (nodes []string, lifetime context.Context, err error)

// SubscribePresence verifies the same coordinator session, origin and source
// used for attachment. This does not install a public route; the caller must
// enforce same-origin transport and ensure each session has a short lifetime.
func (c *CoordinatorSessions) SubscribePresence(r *http.Request, hub *multiregistry.PresenceHub, policy CoordinatorPresencePolicy) (<-chan []multiregistry.FleetPresence, error) {
	if c == nil || r == nil || !c.sameOrigin(r) || hub == nil || policy == nil {
		return nil, multiregistry.ErrAttachment
	}
	id, s := c.session(r)
	if s.lifetime == nil || !multiregistry.ValidSourceIP(s.sourceIP) || requestClientAddr(r, c.trustedProxies) != s.sourceIP {
		return nil, multiregistry.ErrAttachment
	}
	nodes, lifetime, err := policy(r.Context(), s.actor.issuer, s.actor.subject)
	if err != nil {
		return nil, multiregistry.ErrAttachment
	}
	return hub.SubscribeAuthorized(r.Context(), s.lifetime, lifetime, id, nodes)
}
