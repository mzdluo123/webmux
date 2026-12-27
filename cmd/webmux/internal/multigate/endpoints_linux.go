//go:build linux

package multigate

import (
	"errors"
	"net/http"
	"sort"
	"strings"
)

// NewEndpoints returns the administrative handle and the public handler.
// All mounts share revocation, login limits, worker checks and connection
// accounting. Cookie sessions and OIDC flows belong to their issuing mount.
func NewEndpoints(options []Options) (*Gateway, http.Handler, error) {
	if len(options) == 0 {
		return nil, nil, errors.New("at least one gateway endpoint is required")
	}
	hosts := make(map[string][]*Gateway)
	var first *Gateway
	for _, opt := range options {
		g, err := New(opt)
		if err != nil {
			return nil, nil, err
		}
		if g.gateOrigin.ForceQuery || strings.Contains(opt.Origin, "#") || g.gateOrigin.Hostname() == "" || strings.HasSuffix(g.gateOrigin.Host, ":") {
			return nil, nil, errors.New("invalid endpoint origin")
		}
		host := strings.ToLower(g.gateOrigin.Host)
		for _, prev := range hosts[host] {
			if prev.base == g.base {
				return nil, nil, errors.New("duplicate gateway endpoint")
			}
		}
		if first == nil {
			first = g
		} else {
			g.gatewayState = first.gatewayState
		}
		hosts[host] = append(hosts[host], g)
	}
	for _, mounts := range hosts {
		sort.Slice(mounts, func(i, j int) bool { return len(mounts[i].base) > len(mounts[j].base) })
	}
	return first, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, g := range hosts[strings.ToLower(r.Host)] {
			base := string(g.base)
			if r.URL.Path == base || strings.HasPrefix(r.URL.Path, base+"/") {
				g.ServeHTTP(w, r)
				return
			}
		}
		http.NotFound(w, r)
	}), nil
}
