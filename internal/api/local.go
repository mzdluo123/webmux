package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/auth"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/runtime"
	"github.com/rainchan/webmux/internal/transport"
)

// Local supplies the server-side state behind /local/v1/*.
type Local struct {
	Configuration func() contract.Configuration
	// Status describes the running instance; record and localApi are true.
	Status func() contract.StatusV1
	// Shutdown takes the SIGTERM path (or kills all sessions when killSessions
	// is true). It runs after the 202 is flushed.
	Shutdown func(killSessions bool)
	// PreservedSessions reports how many live Sidecar sessions will survive a
	// detach shutdown. Nil reports 0.
	PreservedSessions func() int
	// InSession reports whether a peer PID runs inside a WebMux session.
	InSession func(pid int) bool
	// Tunnel starts (true) or stops (false) the Cloudflare Tunnel and returns
	// its state at once. Enable preconditions answer 409; storage failures
	// answer 503, including an emergency stop that was not persisted.
	// Nil leaves /local/v1/tunnel unrouted.
	Tunnel        func(enabled bool) (contract.TunnelStatus, error)
	TunnelFailure func(http.ResponseWriter, error)
}

type peerKey struct{}

type peerIdentityKey struct{}

type peerIdentityRecord struct {
	identity runtime.Identity
	failed   bool
}

// LocalConnContext stores the peer PID and initial process identity of a
// runtime.PeerConn; use it as the local http.Server's ConnContext.
func LocalConnContext(ctx context.Context, c net.Conn) context.Context {
	if peer, ok := c.(*runtime.PeerConn); ok {
		ctx = context.WithValue(ctx, peerKey{}, peer.PID)
		ctx = context.WithValue(ctx, peerIdentityKey{}, peerIdentityRecord{
			identity: peer.Identity,
			failed:   peer.IdentityFailed,
		})
	}
	return ctx
}

// NewLocal builds the Unix-socket handler. The socket's peer-UID check is
// the authentication, and browsers cannot reach a Unix socket, so token,
// Host and Origin checks are skipped. Ordinary API routes match the TCP
// handler plus /local/v1/*; the network-only MCP endpoint is never exposed.
func NewLocal(d Deps, local Local) http.Handler {
	c := d.Config
	d.Public, d.Tunnel = nil, nil
	if local.Status != nil {
		d.Tunnel = func() contract.TunnelStatus {
			if status := local.Status(); status.Tunnel != nil {
				return *status.Tunnel
			}
			return contract.TunnelStatus{State: contract.TunnelOff}
		}
	}
	s := newServer(d)
	s.local = true
	routes := s.routes(transport.Local)
	mux := http.NewServeMux()
	mux.Handle(contract.PathP2PDiagnostics, routes)
	if local.Configuration != nil {
		mux.HandleFunc("GET "+contract.PathConfiguration, func(w http.ResponseWriter, r *http.Request) { reply(w, 200, local.Configuration()) })
	}
	mux.HandleFunc("GET "+contract.PathStatus, func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, local.Status())
	})
	if d.Perf != nil {
		mountLocalPprof(mux)
	}
	mux.HandleFunc("POST "+contract.PathShutdown, func(w http.ResponseWriter, r *http.Request) {
		if local.fromSession(r) {
			failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot stop the server"))
			return
		}
		var req contract.ShutdownRequest
		if !decodeOptional(w, r, &req) {
			return
		}
		if hint := runtime.ManagerHint(d.Launcher); hint != "" && !req.Force {
			if req.KillSessions {
				failure(w, http.StatusConflict, fmt.Errorf("WebMux is managed by %s; use `%s` (or --force --kill-sessions)", d.Launcher, hint))
			} else {
				failure(w, http.StatusConflict, fmt.Errorf("WebMux is managed by %s; use `%s` (or --force)", d.Launcher, hint))
			}
			return
		}
		preserved := 0
		if !req.KillSessions && local.PreservedSessions != nil {
			preserved = local.PreservedSessions()
		}
		reply(w, http.StatusAccepted, contract.ShutdownResponse{OK: true, PreservedSessions: preserved})
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if local.Shutdown != nil {
			local.Shutdown(req.KillSessions)
		}
	})
	mux.HandleFunc("GET "+contract.PathToken, func(w http.ResponseWriter, r *http.Request) {
		if local.fromSession(r) {
			failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot read the token"))
			return
		}
		token := c.Token
		if token == "" && d.Auth != nil {
			token = d.Auth.AccessKey()
		}
		if token == "" {
			failure(w, http.StatusNotFound, errors.New("no token configured"))
			return
		}
		reply(w, http.StatusOK, contract.TokenResponse{Token: token})
	})
	if d.Auth != nil {
		mux.HandleFunc("POST "+contract.PathAuthSetup, func(w http.ResponseWriter, r *http.Request) {
			if local.fromSession(r) {
				failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot manage auth setup"))
				return
			}
			var req contract.LocalAuthSetupRequest
			if !decodeOptional(w, r, &req) {
				return
			}
			var grant auth.SetupGrant
			var err error
			if req.Refresh {
				grant, err = d.Auth.RefreshSetupCode()
			} else {
				grant, err = d.Auth.SetupInfo()
			}
			if err != nil {
				authFailure(w, err)
				return
			}
			setupURL := ""
			if d.LocalURL != "" {
				setupURL = strings.TrimRight(d.LocalURL, "/") + "/setup#code=" + url.QueryEscape(grant.Code)
			}
			reply(w, http.StatusOK, contract.LocalAuthSetupResponse{
				Code:        grant.Code,
				DisplayCode: grant.DisplayCode,
				SetupURL:    setupURL,
				ExpiresAt:   grant.ExpiresAt.UTC().Format(time.RFC3339Nano),
			})
		})
		mux.HandleFunc("POST "+contract.PathAuthPair, func(w http.ResponseWriter, r *http.Request) {
			if local.fromSession(r) {
				failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot create pairing codes"))
				return
			}
			var req contract.PairCreateRequest
			if !decodeOptional(w, r, &req) {
				return
			}
			grant, err := d.Auth.CreatePairingCode(req.TargetURL)
			if err != nil {
				authFailure(w, err)
				return
			}
			reply(w, http.StatusOK, pairResponse(grant))
		})
		mux.HandleFunc("POST "+contract.PathAuthReset, func(w http.ResponseWriter, r *http.Request) {
			if local.fromSession(r) {
				failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot reset auth"))
				return
			}
			var req contract.LocalAuthResetRequest
			if !decode(w, r, &req) {
				return
			}
			if !req.Confirm {
				failure(w, http.StatusBadRequest, errors.New("confirm: true is required to reset authentication"))
				return
			}
			grant, err := d.Auth.Reset()
			if err != nil {
				authFailure(w, err)
				return
			}
			setupURL := ""
			if d.LocalURL != "" {
				setupURL = strings.TrimRight(d.LocalURL, "/") + "/setup#code=" + url.QueryEscape(grant.Code)
			}
			reply(w, http.StatusOK, contract.LocalAuthSetupResponse{
				Code:        grant.Code,
				DisplayCode: grant.DisplayCode,
				SetupURL:    setupURL,
				ExpiresAt:   grant.ExpiresAt.UTC().Format(time.RFC3339Nano),
			})
		})
	}
	if local.Tunnel != nil && c.Features.Has("cloudflare") {
		mux.HandleFunc("POST "+contract.PathTunnel, func(w http.ResponseWriter, r *http.Request) {
			if local.fromSession(r) {
				failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot control the tunnel"))
				return
			}
			var req contract.TunnelRequest
			if !decode(w, r, &req) {
				return
			}
			if req.Enabled == nil {
				failure(w, http.StatusBadRequest, errors.New("enabled is required"))
				return
			}
			status, err := local.Tunnel(*req.Enabled)
			if err != nil {
				if local.TunnelFailure != nil {
					local.TunnelFailure(w, err)
				} else {
					failure(w, http.StatusConflict, err)
				}
				return
			}
			reply(w, http.StatusAccepted, status)
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer baseHeaders(w)()
		r = r.WithContext(transport.LocalContext(r.Context()))
		if r.URL.Path == "/mcp" || strings.HasPrefix(r.URL.Path, "/mcp/") {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/local/") {
			mux.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/auth/") && r.Method != http.MethodGet && local.fromSession(r) {
			failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot modify authentication"))
			return
		}
		if (r.URL.Path == "/api/relay" || strings.HasPrefix(r.URL.Path, "/api/relay/")) && local.fromSession(r) {
			failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot control Relay"))
			return
		}
		if c.Features.Has("cloudflare") && (r.URL.Path == "/api/tunnel" || strings.HasPrefix(r.URL.Path, "/api/tunnel/")) && local.fromSession(r) {
			failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot control the tunnel"))
			return
		}
		if c.Features.Has("tailscale") && strings.HasPrefix(r.URL.Path, "/api/tailscale/") && local.fromSession(r) {
			failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot change Tailscale settings"))
			return
		}
		if c.Features.Has("p2p") && (r.URL.Path == "/api/p2p" || strings.HasPrefix(r.URL.Path, "/api/p2p/")) && local.fromSession(r) {
			failure(w, http.StatusForbidden, errors.New("processes inside a WebMux session cannot control P2P"))
			return
		}
		routes.ServeHTTP(w, r)
	})
}

// fromSession fails closed: a peer without a known PID, or whose process
// exited or changed identity since Accept, counts as inside.
func (l Local) fromSession(r *http.Request) bool {
	pid, ok := r.Context().Value(peerKey{}).(int)
	if !ok || pid <= 0 {
		return true
	}
	if rec, ok := r.Context().Value(peerIdentityKey{}).(peerIdentityRecord); ok {
		if rec.failed {
			return true
		}
		if rec.identity.Start != "" {
			cur, err := runtime.ProcessIdentity(pid)
			if err != nil || cur.Start != rec.identity.Start || (rec.identity.Exe != "" && cur.Exe != rec.identity.Exe) {
				return true
			}
		}
	}
	return l.InSession != nil && l.InSession(pid)
}
