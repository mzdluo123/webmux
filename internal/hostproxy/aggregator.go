// Package hostproxy aggregates configured loopback WebMux hosts behind the
// primary instance's single origin: it exposes the read-only host catalog,
// streams lightweight cross-host status and attention counts, proxies
// /hosts/<id>/api/* and /hosts/<id>/ws/* with server-held downstream tokens,
// and isolates /hosts/<id>/forward/{port}/ behind the primary forward gateway.
package hostproxy

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/rainchan/webmux/internal/attentionkind"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/forward"
	"github.com/rainchan/webmux/internal/hub"
	"github.com/rainchan/webmux/internal/push"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/transport"
	"github.com/rainchan/webmux/internal/wsl"
)

const subscriberQueueCapacity = 64

// Options configures an Aggregator instance constructed by cmd/webmux.
type Options struct {
	LocalID         string
	LocalName       string
	LocalPlatform   string
	Config          config.Config
	Manager         *session.Manager
	Public          *transport.PublicOrigins
	Forward         *forward.Service
	Capabilities    func() contract.Capabilities
	AuthRequired    func() bool
	OnAlert         func(push.Alert)
	OnCacheExpiring func(push.CacheExpiryAlert)
	Log             *slog.Logger
}

type remoteHost struct {
	cfg          config.HostConfig
	target       *url.URL
	apiProxy     *httputil.ReverseProxy
	forwardProxy *httputil.ReverseProxy
	client       *http.Client
	wsTransport  *http.Transport

	cookieMu      sync.Mutex
	forwardCookie string
}

type hostSubscriber struct {
	out    chan contract.HostStreamEvent
	slow   chan struct{}
	failed bool
}

// Aggregator owns host catalog state, background remote watchers, and the
// same-origin reverse proxies mounted under /hosts/{hostId}/*.
type Aggregator struct {
	localID         string
	cfg             config.Config
	manager         *session.Manager
	public          *transport.PublicOrigins
	forward         *forward.Service
	capabilitiesFn  func() contract.Capabilities
	authRequiredFn  func() bool
	onAlert         func(push.Alert)
	onCacheExpiring func(push.CacheExpiryAlert)
	log             *slog.Logger

	order   []string
	remotes map[string]*remoteHost

	mu          sync.RWMutex
	summaries   map[string]contract.HostSummary
	subscribers map[*hostSubscriber]struct{}

	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	startOnce sync.Once
	closeOnce sync.Once
}

// New constructs an Aggregator. Call Start to begin watching local and remote
// session streams, and Close during shutdown.
func New(opts Options) *Aggregator {
	localID := strings.TrimSpace(opts.LocalID)
	if localID == "" {
		localID = config.LocalHostID
	}
	localName := strings.TrimSpace(opts.LocalName)
	if localName == "" {
		if h, err := os.Hostname(); err == nil && strings.TrimSpace(h) != "" {
			localName = strings.TrimSpace(h)
		} else {
			localName = defaultPlatformName(detectLocalPlatform(opts.LocalPlatform))
		}
	}
	localPlatform := detectLocalPlatform(opts.LocalPlatform)
	logger := opts.Log
	if logger == nil {
		logger = slog.Default()
	}

	a := &Aggregator{
		localID:         localID,
		cfg:             opts.Config,
		manager:         opts.Manager,
		public:          opts.Public,
		forward:         opts.Forward,
		capabilitiesFn:  opts.Capabilities,
		authRequiredFn:  opts.AuthRequired,
		onAlert:         opts.OnAlert,
		onCacheExpiring: opts.OnCacheExpiring,
		log:             logger,
		order:           []string{localID},
		remotes:         make(map[string]*remoteHost, len(opts.Config.Hosts)),
		summaries:       make(map[string]contract.HostSummary, len(opts.Config.Hosts)+1),
		subscribers:     make(map[*hostSubscriber]struct{}),
	}

	localSessions, localAttention := localCounts(opts.Manager)
	var localCaps []string
	if opts.Capabilities != nil {
		localCaps = enabledFeatureIDs(opts.Capabilities())
	}
	a.summaries[localID] = contract.HostSummary{
		ID:             localID,
		Name:           localName,
		Platform:       localPlatform,
		BaseURL:        "",
		Local:          true,
		Online:         true,
		SessionCount:   localSessions,
		AttentionCount: localAttention,
		Capabilities:   localCaps,
	}

	for _, hc := range opts.Config.Hosts {
		parsed, err := url.Parse(hc.URL)
		if err != nil {
			continue
		}
		rh := &remoteHost{
			cfg:         hc,
			target:      parsed,
			client:      newLoopbackClient(),
			wsTransport: newLoopbackTransport(),
		}
		rh.apiProxy = a.newAPIProxy(rh)
		rh.forwardProxy = a.newForwardProxy(rh)
		a.order = append(a.order, hc.ID)
		a.remotes[hc.ID] = rh
		platform := hc.Platform
		if platform == "" {
			platform = "linux"
		}
		a.summaries[hc.ID] = contract.HostSummary{
			ID:       hc.ID,
			Name:     hc.Name,
			Platform: platform,
			BaseURL:  "/hosts/" + hc.ID,
			Local:    false,
			Online:   false,
		}
	}
	return a
}

// Start launches the local and remote host summary watchers. Safe to call once.
func (a *Aggregator) Start(ctx context.Context) {
	a.startOnce.Do(func() {
		a.ctx, a.cancel = context.WithCancel(ctx)
		if a.manager != nil {
			a.wg.Add(1)
			go a.watchLocal()
		}
		for _, id := range a.order {
			if rh, ok := a.remotes[id]; ok {
				a.wg.Add(1)
				go a.watchRemote(rh)
			}
		}
	})
}

// Close stops all background watchers and waits for them to exit.
func (a *Aggregator) Close() {
	a.closeOnce.Do(func() {
		if a.cancel != nil {
			a.cancel()
		}
		a.wg.Wait()
		for _, rh := range a.remotes {
			if rh.wsTransport != nil {
				rh.wsTransport.CloseIdleConnections()
			}
			if rh.client != nil {
				rh.client.CloseIdleConnections()
			}
		}
	})
}

// HasRemote reports whether id names a configured remote host.
func (a *Aggregator) HasRemote(id string) bool {
	if a == nil {
		return false
	}
	_, ok := a.remotes[id]
	return ok
}

// List returns the ordered host catalog snapshot.
func (a *Aggregator) List() contract.HostListResponse {
	a.refreshLocalCapabilities()
	a.mu.RLock()
	hosts := a.snapshotLocked()
	a.mu.RUnlock()
	return contract.HostListResponse{
		LocalID: a.localID,
		Hosts:   hosts,
	}
}

func (a *Aggregator) refreshLocalCapabilities() {
	if a.capabilitiesFn == nil {
		return
	}
	caps := enabledFeatureIDs(a.capabilitiesFn())
	a.updateSummary(a.localID, func(s *contract.HostSummary) {
		s.Capabilities = caps
	})
}

func (a *Aggregator) snapshotLocked() []contract.HostSummary {
	hosts := make([]contract.HostSummary, 0, len(a.order))
	for _, id := range a.order {
		if summary, ok := a.summaries[id]; ok {
			hosts = append(hosts, cloneHostSummary(summary))
		}
	}
	return hosts
}

// ServeStream delivers the initial host list snapshot followed by live updates
// on GET /ws/hosts. Slow clients are closed so host watchers never block.
func (a *Aggregator) ServeStream(ctx context.Context, conn hub.MessageConn) {
	ctx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		_ = conn.CloseNow()
	}()
	reader := conn.CloseRead(ctx)

	sub := &hostSubscriber{
		out:  make(chan contract.HostStreamEvent, subscriberQueueCapacity),
		slow: make(chan struct{}),
	}
	a.refreshLocalCapabilities()
	a.mu.Lock()
	snapshot := a.snapshotLocked()
	a.subscribers[sub] = struct{}{}
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.subscribers, sub)
		a.mu.Unlock()
	}()

	send := func(event contract.HostStreamEvent) bool {
		data, err := json.Marshal(event)
		if err != nil || hub.Write(ctx, conn, hub.MessageText, data) != nil {
			_ = conn.Close(hub.StatusSlowClient, "write timeout")
			return false
		}
		return true
	}

	if !send(contract.HostStreamEvent{Type: "snapshot", Hosts: snapshot}) {
		return
	}
	for {
		select {
		case <-reader.Done():
			return
		case <-sub.slow:
			_ = conn.Close(hub.StatusSlowClient, "slow client")
			return
		case event := <-sub.out:
			if !send(event) {
				return
			}
		}
	}
}

func (a *Aggregator) updateSummary(id string, mutate func(*contract.HostSummary)) {
	a.mu.Lock()
	current, ok := a.summaries[id]
	if !ok {
		a.mu.Unlock()
		return
	}
	next := cloneHostSummary(current)
	mutate(&next)
	if hostSummaryEqual(next, current) {
		a.mu.Unlock()
		return
	}
	a.summaries[id] = cloneHostSummary(next)
	copyHost := cloneHostSummary(next)
	event := contract.HostStreamEvent{Type: "updated", Host: &copyHost}
	for sub := range a.subscribers {
		if sub.failed {
			continue
		}
		select {
		case sub.out <- event:
		default:
			sub.failed = true
			close(sub.slow)
		}
	}
	a.mu.Unlock()
}

func (a *Aggregator) watchLocal() {
	defer a.wg.Done()
	sessions := make(map[string]session.Info)
	applyCounts := func() {
		total, attention := countLocalSessions(sessions)
		var caps []string
		if a.capabilitiesFn != nil {
			caps = enabledFeatureIDs(a.capabilitiesFn())
		}
		a.updateSummary(a.localID, func(s *contract.HostSummary) {
			s.Online = true
			s.SessionCount = total
			s.AttentionCount = attention
			if a.capabilitiesFn != nil {
				s.Capabilities = caps
			}
			s.Error = ""
		})
	}
	for {
		sub := a.manager.Subscribe()
		lagged := false
		for !lagged {
			select {
			case <-a.ctx.Done():
				a.manager.Unsubscribe(sub)
				return
			case <-sub.Slow:
				a.manager.Unsubscribe(sub)
				lagged = true
			case ev := <-sub.Out:
				switch ev.Type {
				case "snapshot":
					clear(sessions)
					for _, item := range ev.Sessions {
						sessions[item.ID] = item
					}
					applyCounts()
				case "created", "updated":
					if ev.Session != nil {
						sessions[ev.Session.ID] = *ev.Session
						applyCounts()
					}
				case "removed":
					delete(sessions, ev.ID)
					applyCounts()
				}
			}
		}
	}
}

func localCounts(m *session.Manager) (int, int) {
	if m == nil {
		return 0, 0
	}
	list := m.List()
	byID := make(map[string]session.Info, len(list))
	for _, item := range list {
		byID[item.ID] = item
	}
	return countLocalSessions(byID)
}

func countLocalSessions(items map[string]session.Info) (int, int) {
	total := len(items)
	attention := 0
	for _, item := range items {
		if item.Status != session.StatusExited && (item.Attention != nil || item.Status == session.StatusWaiting) {
			attention++
		}
	}
	return total, attention
}

func detectLocalPlatform(explicit string) string {
	if p := strings.ToLower(strings.TrimSpace(explicit)); p != "" {
		return p
	}
	if runtime.GOOS == "linux" && wsl.Detected() {
		return "wsl"
	}
	return runtime.GOOS
}

func defaultPlatformName(platform string) string {
	switch platform {
	case "windows":
		return "Windows"
	case "wsl":
		return "WSL"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	default:
		return "Local"
	}
}

// ParseHostPrefix splits /hosts/{hostId}{subpath}. It returns ok=false when
// path is not under /hosts/{validHostId}.
func ParseHostPrefix(path string) (hostID, subpath string, ok bool) {
	rest, found := strings.CutPrefix(path, "/hosts/")
	if !found || rest == "" {
		return "", "", false
	}
	hostID, tail, hasSlash := strings.Cut(rest, "/")
	if !contract.ValidHostID(hostID) {
		return "", "", false
	}
	if !hasSlash {
		return hostID, "/", true
	}
	return hostID, "/" + tail, true
}

// IsControlRoute reports whether path targets a proxied remote API or WebSocket
// route (/hosts/{id}/api/* or /hosts/{id}/ws/*) that requires primary auth.
func IsControlRoute(path string) bool {
	_, subpath, ok := ParseHostPrefix(path)
	if !ok {
		return false
	}
	return strings.HasPrefix(subpath, "/api/") || strings.HasPrefix(subpath, "/ws/")
}

// IsForwardRoute reports whether path targets a proxied remote port forward
// route (/hosts/{id}/forward or /hosts/{id}/forward/*).
func IsForwardRoute(path string) bool {
	_, subpath, ok := ParseHostPrefix(path)
	if !ok {
		return false
	}
	return subpath == "/forward" || strings.HasPrefix(subpath, "/forward/")
}

// IsForwardAuthPost reports whether path is /hosts/{id}/forward/_auth.
func IsForwardAuthPost(path string) bool {
	_, subpath, ok := ParseHostPrefix(path)
	return ok && subpath == "/forward/_auth"
}

func remoteAttentionAlert(hostID, hostName string, info contract.SessionInfo) push.Alert {
	return push.Alert{
		HostID:    hostID,
		HostName:  hostName,
		SessionID: info.ID,
		Kind:      attentionkind.Kind(info.Attention.Kind),
		Source:    session.AttentionSource(info.Attention.Source),
		Since:     info.Attention.Since,
		Title:     info.Title,
		Message:   info.Attention.Message,
	}
}
