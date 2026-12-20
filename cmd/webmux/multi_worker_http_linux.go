//go:build linux

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/rainchan/webmux/cmd/internal/assemble"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/agentguide"
	"github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/agentprofile/agents"
	"github.com/rainchan/webmux/internal/api"
	"github.com/rainchan/webmux/internal/clicmd"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/fleetpubipc"
	"github.com/rainchan/webmux/internal/runtime"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/settings"
	"github.com/rainchan/webmux/internal/transport"
	"github.com/rainchan/webmux/internal/webbase"
)

func serveMultiWorker(parent context.Context, listener net.Listener, publicURL *url.URL, stateDir string, private *net.UnixListener, gatewayUID uint32, publication *fleetpubipc.Emitter) error {
	// An absent path selects upstream defaults without loading user standalone
	// settings, including any stored tunnel, relay or account configuration.
	cfg, err := config.Load("", false)
	if err != nil {
		return err
	}
	cfg.StateDir = stateDir
	cfg.Token = ""
	cfg.AllowedOrigins = []string{publicURL.String()}
	// Preserve the read-only launch catalog API, but avoid composing other
	// features whose routes the multi-user gateway does not expose yet.
	cfg.Features.Enabled = []string{"launch"}
	cfg.ScrollbackBytes = multiWorkerScrollbackBytes
	cfg.AgentPretrust = false
	if err := cfg.Validate(); err != nil {
		return err
	}
	// No legacy local API is opened. Lock the dedicated state and only reattach
	// matching ptyd records in this generation; a gateway restart doesn't stop us.
	rt := &localRuntime{dir: runtime.Dir(cfg.StateDir)}
	if err := runtime.EnsureDir(rt.dir); err != nil {
		return err
	}
	rt.lock, err = runtime.AcquireLock(rt.dir)
	if err != nil {
		return err
	}
	rt.primary = true
	defer rt.releaseLock()

	registry := agents.Default()
	opts := assemble.SessionOptions(cfg, registry)
	opts.TerminalVersion = version
	opts.MaxSessions = multiWorkerTerminalLimit
	opts.Executable = serverExecutable()
	m := session.NewManager(opts)
	prefs := settings.Open(cfg.StateDir)
	defer prefs.Close()

	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	defer cancel()
	rt.reattached = m.ReattachAll(ctx)
	features := &featureServices{agents: registry, authReady: func() bool { return true }}
	defer func() {
		shutdown, finish := context.WithTimeout(context.Background(), 10*time.Second)
		defer finish()
		m.MarkDetaching()
		cancel()
		m.DetachSidecars(shutdown)
		features.stop()
		m.ShutdownWithOptions(shutdown, session.ShutdownOptions{})
		features.release()
	}()

	public := &transport.PublicOrigins{}
	guide := &agentguide.Instance{
		Guide: agentguide.New(clicmd.Directory(commandRegistry())), Version: version,
		LocalURL: publicURL.String(), Bin: serverExecutable(),
	}
	var bridge transport.Bridge
	if err := features.open(ctx, serverRun{Config: cfg}, m, prefs, public,
		listener.Addr(), guide, rt, func() *localRuntime { return nil }, &bridge, io.Discard); err != nil {
		return err
	}
	deps := features.bind(cfg, m, prefs, public, guide, publicURL.String())
	deps.Capabilities = func() contract.Capabilities { return multiWorkerCapabilities(features, cfg) }
	deps.DefaultShell = agentprofile.DefaultShell(os.Getenv("SHELL"))
	deps.LocalURL = publicURL.String()
	deps.Guide = guide
	// No legacy auth service and no token: only the validated gateway peer is
	// allowed onto this HTTP transport. No standalone bind, relay or update.
	bridge = api.NewBridge(deps)
	server := &http.Server{
		Handler:           workerHandler(publicURL.Host, publicURL.String(), bridge.HTTPHandler),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	var fleetFinished <-chan struct{}
	if private != nil {
		done := make(chan struct{})
		fleetFinished = done
		// The private listener has already been validated. Use this worker's
		// existing manager and lifetime, never a new session or a public route.
		go func() {
			defer close(done)
			// Only the lifetime is shared; report a generic failure on unexpected exit.
			if publication == nil {
				_ = multiregistry.ServePrivateWorker(ctx, private, gatewayUID, os.Getenv("USER"), m)
				return
			}
			_ = multiregistry.ServePrivateWorkerWithSelection(ctx, private, gatewayUID, os.Getenv("USER"), m, publication)
		}()
		defer func() { _ = server.Close() }()
	}

	finished := make(chan error, 1)
	go func() { finished <- server.Serve(listener) }()
	select {
	case err := <-finished:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-fleetFinished:
		if parent.Err() != nil {
			return nil
		}
		return errors.New("private worker service stopped")
	case <-parent.Done():
		defer func() { _ = server.Close() }()
		drain, finish := context.WithTimeout(context.Background(), 5*time.Second)
		defer finish()
		_ = server.Shutdown(drain)
		return nil
	}
}

// Do not advertise launch management in the web UI while only its scoped
// list and details are exposed. In particular, the stock launch UI probes
// agent-tools as part of setup and offers writes that the gateway denies.
func multiWorkerCapabilities(features *featureServices, cfg config.Config) contract.Capabilities {
	cfg.Features.Enabled = []string{}
	return features.capabilities(cfg)
}

func workerHandler(host, origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Host, host) {
			http.Error(w, "host not allowed", http.StatusForbidden)
			return
		}
		origins := r.Header.Values("Origin")
		if len(origins) > 1 || (len(origins) == 1 && origins[0] != origin) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		p := r.URL.Path
		lower := strings.ToLower(p)
		raw := strings.ToLower(r.URL.RawPath)
		if strings.ContainsAny(p, "\\") || strings.Contains(raw, "%2f") || strings.Contains(raw, "%5c") ||
			path.Clean(p) != p || !strings.HasPrefix(p, "/") {
			http.NotFound(w, r)
			return
		}
		for _, blocked := range []string{"/local", "/mcp", "/api/auth", "/api/relay", "/api/perf",
			"/api/update", "/api/updates", "/api/tunnel", "/api/tailscale", "/api/p2p", "/api/hosts",
			"/ws/hosts", "/ws/relay", "/forward", "/forward-auth", "/hosts", "/setup", "/__webmux"} {
			if lower == blocked || strings.HasPrefix(lower, blocked+"/") {
				http.NotFound(w, r)
				return
			}
		}
		// Only a private credential-checked Unix worker receives this header.
		// The public gateway strips all client X-WebMux fields before inserting it.
		if raw := r.Header.Values(webbase.WorkerHeader); len(raw) > 0 {
			if len(raw) != 1 {
				http.NotFound(w, r)
				return
			}
			prefix, err := webbase.Parse(raw[0])
			if err != nil || string(prefix) != raw[0] {
				http.NotFound(w, r)
				return
			}
			r.Header.Del(webbase.WorkerHeader)
			r = webbase.WithPrefix(r, prefix)
		}
		rawScope := r.Header.Values(webbase.BrowserScopeHeader)
		scope := ""
		if len(rawScope) == 1 && webbase.ValidBrowserScope(rawScope[0]) {
			scope = rawScope[0]
		}
		r.Header.Del(webbase.BrowserScopeHeader)
		rawExpected := r.Header.Values(webbase.BrowserExpectedHeader)
		expected := ""
		if len(rawExpected) == 1 && webbase.ValidBrowserScope(rawExpected[0]) {
			expected = rawExpected[0]
		}
		r.Header.Del(webbase.BrowserExpectedHeader)
		next.ServeHTTP(w, webbase.WithWorkerBrowserScope(r, scope, expected))
	})
}
