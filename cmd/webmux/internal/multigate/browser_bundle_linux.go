//go:build linux

package multigate

import "net/http"

const maxDirectBundleResponses = 256

func (g *Gateway) serveSignedInBundle(w http.ResponseWriter, r *http.Request, s *clientSession) {
	if s.ctx.Err() != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	if g.opt.EmbeddedBundle == nil {
		http.NotFound(w, r)
		return
	}
	select {
	case g.bundleSlots <- struct{}{}:
		defer func() { <-g.bundleSlots }()
	default:
		http.Error(w, "frontend temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	g.opt.EmbeddedBundle(w, r)
}
