//go:build linux

package multigate

import (
	"context"
	"net/http"
	"net/netip"
)

// WithVerifiedUnixProxy is for a listener whose accepted AF_UNIX connections
// already checked SO_PEERCRED against the configured reverse proxy kernel UID.
func WithVerifiedUnixProxy(c context.Context) context.Context {
	return context.WithValue(c, authenticatedProxyKey{}, true)
}

func (g *Gateway) clientAddr(r *http.Request) netip.Addr {
	return requestClientAddr(r, g.opt.TrustedProxies)
}
