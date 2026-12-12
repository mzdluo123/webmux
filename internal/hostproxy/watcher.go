package hostproxy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/wsl"
)

const (
	watchRetryInitial = 1 * time.Second
	watchRetryMax     = 15 * time.Second
	watchDialTimeout  = 10 * time.Second
)

type remoteAttentionKey struct {
	kind  contract.AttentionKind
	since int64
}

type remoteAlertTracker struct {
	seen     map[string]remoteAttentionKey
	baseline bool
}

func newRemoteAlertTracker() *remoteAlertTracker {
	return &remoteAlertTracker{seen: make(map[string]remoteAttentionKey)}
}

func (t *remoteAlertTracker) observe(ev contract.SessionEvent) []contract.SessionInfo {
	switch ev.Type {
	case "snapshot":
		if !t.baseline {
			t.baseline = true
			for _, info := range ev.Sessions {
				t.seen[info.ID] = remoteKeyOf(info)
			}
			return nil
		}
		present := make(map[string]bool, len(ev.Sessions))
		var alerted []contract.SessionInfo
		for _, info := range ev.Sessions {
			present[info.ID] = true
			if t.update(info) {
				alerted = append(alerted, info)
			}
		}
		for id := range t.seen {
			if !present[id] {
				delete(t.seen, id)
			}
		}
		return alerted
	case "created", "updated":
		if ev.Session == nil {
			return nil
		}
		if t.update(*ev.Session) {
			return []contract.SessionInfo{*ev.Session}
		}
	case "removed":
		delete(t.seen, ev.ID)
	}
	return nil
}

func (t *remoteAlertTracker) update(info contract.SessionInfo) bool {
	key := remoteKeyOf(info)
	prev, known := t.seen[info.ID]
	t.seen[info.ID] = key
	return info.Attention != nil && (!known || prev != key)
}

func remoteKeyOf(info contract.SessionInfo) remoteAttentionKey {
	if info.Attention == nil {
		return remoteAttentionKey{}
	}
	return remoteAttentionKey{
		kind:  info.Attention.Kind,
		since: info.Attention.Since.UnixNano(),
	}
}

func (a *Aggregator) watchRemote(rh *remoteHost) {
	defer a.wg.Done()
	backoff := watchRetryInitial
	tracker := newRemoteAlertTracker()

	for {
		if a.ctx.Err() != nil {
			return
		}
		establishedAt, err := a.streamRemoteOnce(rh, tracker)
		if a.ctx.Err() != nil {
			return
		}
		if !establishedAt.IsZero() && time.Since(establishedAt) > 10*time.Second {
			backoff = watchRetryInitial
		}
		msg := safeWatcherError(err)
		a.updateSummary(rh.cfg.ID, func(s *contract.HostSummary) {
			s.Online = false
			s.SessionCount = 0
			s.AttentionCount = 0
			s.Capabilities = nil
			s.Error = msg
		})
		timer := time.NewTimer(backoff)
		select {
		case <-a.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, watchRetryMax)
	}
}

func (a *Aggregator) streamRemoteOnce(rh *remoteHost, tracker *remoteAlertTracker) (time.Time, error) {
	dialCtx, cancel := context.WithTimeout(a.ctx, watchDialTimeout)
	defer cancel()

	wsURL := *rh.target
	if wsURL.Scheme == "https" {
		wsURL.Scheme = "wss"
	} else {
		wsURL.Scheme = "ws"
	}
	wsURL.Path = "/ws/sessions"
	wsURL.RawQuery = ""

	headers := http.Header{}
	headers.Set("Origin", rh.target.Scheme+"://"+rh.target.Host)

	wsTransport := rh.wsTransport
	if wsTransport == nil {
		wsTransport = newLoopbackTransport()
	}
	conn, _, err := websocket.Dial(dialCtx, wsURL.String(), &websocket.DialOptions{
		HTTPClient:   &http.Client{Transport: wsTransport},
		HTTPHeader:   headers,
		Subprotocols: wsProtocols(rh.cfg.Token),
	})
	if err != nil {
		return time.Time{}, err
	}
	establishedAt := time.Now()
	defer func() { _ = conn.CloseNow() }()
	conn.SetReadLimit(4 << 20)

	capCtx, cancelCaps := context.WithCancel(a.ctx)
	capDone := make(chan struct{})
	go func() {
		defer close(capDone)
		a.syncRemoteCapabilities(capCtx, rh)
	}()
	defer func() {
		cancelCaps()
		<-capDone
	}()

	sessions := make(map[string]contract.SessionInfo)
	cacheScheduler := newRemoteCacheAlertScheduler(rh.cfg.ID, rh.cfg.Name, a.onCacheExpiring)
	defer cacheScheduler.stopAll()
	publish := func() {
		total, attention := countRemoteSessions(sessions)
		a.updateSummary(rh.cfg.ID, func(s *contract.HostSummary) {
			s.Online = true
			s.SessionCount = total
			s.AttentionCount = attention
			s.Error = ""
		})
	}

	for {
		msgType, data, err := conn.Read(a.ctx)
		if err != nil {
			return establishedAt, err
		}
		if msgType != websocket.MessageText {
			continue
		}
		var ev contract.SessionEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "snapshot":
			clear(sessions)
			for _, item := range ev.Sessions {
				if isActiveRemoteSession(item) {
					sessions[item.ID] = item
				}
			}
			publish()
		case "created", "updated":
			if ev.Session != nil {
				if isActiveRemoteSession(*ev.Session) {
					sessions[ev.Session.ID] = *ev.Session
				} else {
					delete(sessions, ev.Session.ID)
				}
				publish()
			}
		case "removed":
			delete(sessions, ev.ID)
			publish()
		default:
			continue
		}
		if a.onAlert != nil {
			for _, alerted := range tracker.observe(ev) {
				a.onAlert(remoteAttentionAlert(rh.cfg.ID, rh.cfg.Name, alerted))
			}
		}
		cacheScheduler.observe(ev)
	}
}

func isActiveRemoteSession(info contract.SessionInfo) bool {
	return info.State == "" || info.State == contract.SessionStateActive
}

func countRemoteSessions(items map[string]contract.SessionInfo) (int, int) {
	total := len(items)
	attention := 0
	for _, item := range items {
		if item.Status != contract.SessionStatusExited && (item.Attention != nil || item.Status == contract.SessionStatusWaiting) {
			attention++
		}
	}
	return total, attention
}

func wsProtocols(token string) []string {
	if token == "" {
		return []string{"webmux"}
	}
	return []string{"webmux", "webmux.token." + base64.RawURLEncoding.EncodeToString([]byte(token))}
}

func (a *Aggregator) syncRemoteCapabilities(ctx context.Context, rh *remoteHost) {
	retry := 2 * time.Second
	for attempt := 0; attempt < 5; attempt++ {
		if caps, ok := a.fetchRemoteCapabilities(ctx, rh); ok {
			if ctx.Err() != nil {
				return
			}
			distro := a.fetchRemoteDistro(ctx, rh)
			if ctx.Err() != nil {
				return
			}
			a.updateSummary(rh.cfg.ID, func(s *contract.HostSummary) {
				s.Capabilities = caps
				if distro != "" {
					s.Distro = distro
				}
			})
			return
		}
		if ctx.Err() != nil {
			return
		}
		timer := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		retry = min(retry*2, watchRetryMax)
	}
}

func (a *Aggregator) fetchRemoteDistro(ctx context.Context, rh *remoteHost) string {
	if rh.client == nil {
		return ""
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	targetOrigin := rh.target.Scheme + "://" + rh.target.Host
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetOrigin+"/api/hosts", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Origin", targetOrigin)
	if rh.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+rh.cfg.Token)
	}
	resp, err := rh.client.Do(req)
	if err != nil {
		return ""
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var catalog contract.HostListResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&catalog); err != nil {
		return ""
	}
	for _, host := range catalog.Hosts {
		if host.Local || host.ID == catalog.LocalID {
			return wsl.NormalizeDistro(host.Distro)
		}
	}
	return ""
}

func (a *Aggregator) fetchRemoteCapabilities(ctx context.Context, rh *remoteHost) ([]string, bool) {
	if rh.client == nil {
		return nil, false
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	targetOrigin := rh.target.Scheme + "://" + rh.target.Host
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetOrigin+"/api/capabilities", nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Origin", targetOrigin)
	if rh.cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+rh.cfg.Token)
	}
	resp, err := rh.client.Do(req)
	if err != nil {
		return nil, false
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var caps contract.Capabilities
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&caps); err != nil {
		return nil, false
	}
	return enabledFeatureIDs(caps), true
}
