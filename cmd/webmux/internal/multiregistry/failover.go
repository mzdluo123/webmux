package multiregistry

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const failbackMaxCooldown = 5 * time.Minute

var failbackProbeInterval = 30 * time.Second
var failbackDrainDelay = 3 * time.Second

// DataEndpointTarget pairs one controller's outbound control and data endpoints.
type DataEndpointTarget struct {
	Control WorkerControl
	DataURL string
}

type pendingStreamDrain struct {
	idx    int
	cancel context.CancelFunc
}

type drainTracker struct {
	mu      sync.Mutex
	nextID  uint64
	entries map[uint64]struct {
		timer  *time.Timer
		cancel context.CancelFunc
	}
}

func (d *drainTracker) schedule(delay time.Duration, cancel context.CancelFunc) {
	d.mu.Lock()
	if d.entries == nil {
		d.entries = make(map[uint64]struct {
			timer  *time.Timer
			cancel context.CancelFunc
		})
	}
	id := d.nextID
	d.nextID++
	timer := time.AfterFunc(delay, func() {
		cancel()
		d.mu.Lock()
		delete(d.entries, id)
		d.mu.Unlock()
	})
	d.entries[id] = struct {
		timer  *time.Timer
		cancel context.CancelFunc
	}{timer: timer, cancel: cancel}
	d.mu.Unlock()
}

func (d *drainTracker) stopAll() {
	d.mu.Lock()
	entries := d.entries
	d.entries = nil
	d.mu.Unlock()
	for _, e := range entries {
		e.timer.Stop()
		e.cancel()
	}
}

func (w WorkerControl) dialTLSConfig() (*tls.Config, string, error) {
	u, err := url.Parse(w.URL)
	if err != nil || u.Hostname() == "" {
		return nil, "", ErrInvalid
	}
	var tlsCfg *tls.Config
	if w.TLSConfig != nil {
		tlsCfg = w.TLSConfig.Clone()
	} else {
		tlsCfg = &tls.Config{}
	}
	if tlsCfg.MinVersion < tls.VersionTLS12 {
		tlsCfg.MinVersion = tls.VersionTLS12
	}
	if tlsCfg.ServerName == "" {
		tlsCfg.ServerName = u.Hostname()
	}
	dialTarget := w.DialAddress
	if dialTarget == "" {
		port := u.Port()
		if port == "" {
			port = "443"
		}
		dialTarget = net.JoinHostPort(u.Hostname(), port)
	}
	return tlsCfg, dialTarget, nil
}

func (w WorkerControl) probeTLS(ctx context.Context) bool {
	tlsCfg, dialTarget, err := w.dialTLSConfig()
	if err != nil {
		return false
	}
	probeCtx, cancel := context.WithTimeout(ctx, ioLimit)
	defer cancel()
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: ioLimit},
		Config:    tlsCfg,
	}
	conn, err := dialer.DialContext(probeCtx, "tcp", dialTarget)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// RunDataEndpoints runs outbound control+data connections across one or more
// controller endpoints. strategy must be "", "failover" (default: ordered
// primary/standby switching on connect failure or disconnect, with preemptive
// failback when a higher-priority endpoint recovers) or "all" (active-active
// across all targets).
func RunDataEndpoints(ctx context.Context, targets []DataEndpointTarget, strategy string, prepare PrepareData) error {
	if len(targets) == 0 || prepare == nil {
		return ErrInvalid
	}
	switch strategy {
	case "", "failover", "all":
	default:
		return ErrInvalid
	}
	snapshot := make([]DataEndpointTarget, len(targets))
	for i, target := range targets {
		if err := target.Control.validateDataURL(target.DataURL); err != nil {
			return err
		}
		snapshot[i] = target
	}
	if strategy == "all" {
		var wg sync.WaitGroup
		for _, target := range snapshot {
			t := target
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = t.Control.RunData(ctx, t.DataURL, prepare)
			}()
		}
		wg.Wait()
		return ctx.Err()
	}
	return runFailover(ctx, snapshot, prepare)
}

func runFailover(ctx context.Context, snapshot []DataEndpointTarget, prepare PrepareData) error {
	clients := make([]*http.Client, len(snapshot))
	closers := make([]func(), len(snapshot))
	actives := make([]chan struct{}, len(snapshot))
	for i, target := range snapshot {
		client, closeIdle := target.Control.httpClient()
		clients[i] = client
		closers[i] = closeIdle
		actives[i] = make(chan struct{}, MaxPendingPerWorker)
	}
	defer func() {
		for _, closeIdle := range closers {
			closeIdle()
		}
	}()

	probeInterval := failbackProbeInterval
	if probeInterval <= 0 {
		probeInterval = 30 * time.Second
	}
	drainDelay := failbackDrainDelay
	if drainDelay < 0 {
		drainDelay = 0
	}

	var drains drainTracker
	var pendingDrains []pendingStreamDrain
	defer func() {
		drains.stopAll()
		for _, p := range pendingDrains {
			p.cancel()
		}
	}()

	cooldownCount := make([]uint, len(snapshot))
	cooldownUntil := make([]time.Time, len(snapshot))
	preferredIdx := -1
	delay := time.Second

	for ctx.Err() == nil {
		order := failoverOrder(len(snapshot), preferredIdx)
		attemptedFailback := preferredIdx
		preferredIdx = -1

		anyRegistered := false
		for _, idx := range order {
			if ctx.Err() != nil {
				break
			}
			controlCtx, controlCancel := context.WithCancel(ctx)
			dataCtx := ctx
			var streamCancel context.CancelFunc
			if idx > 0 {
				dataCtx, streamCancel = context.WithCancel(ctx)
			}

			var probeWG sync.WaitGroup
			var failbackMu sync.Mutex
			failbackTarget := -1

			onRegistered := func() {
				// Schedule graceful drain for lingering streams from lower-priority endpoints.
				remaining := pendingDrains[:0]
				for _, p := range pendingDrains {
					if p.idx > idx {
						drains.schedule(drainDelay, p.cancel)
					} else {
						remaining = append(remaining, p)
					}
				}
				pendingDrains = remaining

				if idx == 0 {
					return
				}
				deadlines := make([]time.Time, idx)
				copy(deadlines, cooldownUntil[:idx])
				probeWG.Add(1)
				go func() {
					defer probeWG.Done()
					ticker := time.NewTicker(probeInterval)
					defer ticker.Stop()
					for {
						select {
						case <-controlCtx.Done():
							return
						case <-ticker.C:
							now := time.Now()
							for j := 0; j < idx; j++ {
								if controlCtx.Err() != nil {
									return
								}
								if now.Before(deadlines[j]) {
									continue
								}
								if snapshot[j].Control.probeTLS(controlCtx) {
									failbackMu.Lock()
									failbackTarget = j
									failbackMu.Unlock()
									controlCancel()
									return
								}
							}
						}
					}
				}()
			}

			registered, _ := snapshot[idx].Control.runDataOnce(controlCtx, dataCtx, clients[idx], snapshot[idx].DataURL, actives[idx], prepare, nil, onRegistered)
			controlCancel()
			probeWG.Wait()

			if registered {
				if streamCancel != nil {
					pendingDrains = append(pendingDrains, pendingStreamDrain{idx: idx, cancel: streamCancel})
				}
				cooldownCount[idx] = 0
				cooldownUntil[idx] = time.Time{}
				anyRegistered = true
				delay = time.Second
				failbackMu.Lock()
				fb := failbackTarget
				failbackMu.Unlock()
				if fb >= 0 {
					preferredIdx = fb
				}
				break
			}
			if streamCancel != nil {
				streamCancel()
			}
			if idx == attemptedFailback {
				cooldownCount[idx]++
				shift := min(cooldownCount[idx], 10)
				cooldown := probeInterval << shift
				if cooldown <= 0 || cooldown > failbackMaxCooldown {
					cooldown = failbackMaxCooldown
				}
				cooldownUntil[idx] = time.Now().Add(cooldown)
			}
		}
		if ctx.Err() != nil {
			break
		}
		if anyRegistered {
			continue
		}
		timer := time.NewTimer(delay + jitter(delay/2))
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
		delay = min(delay*2, 30*time.Second)
	}
	return ctx.Err()
}

func failoverOrder(n, preferredIdx int) []int {
	order := make([]int, 0, n)
	if preferredIdx >= 0 && preferredIdx < n {
		order = append(order, preferredIdx)
		for i := range n {
			if i != preferredIdx {
				order = append(order, i)
			}
		}
		return order
	}
	for i := range n {
		order = append(order, i)
	}
	return order
}

func (w WorkerControl) runDataOnce(controlCtx, dataCtx context.Context, client *http.Client, dataURL string, active chan struct{}, prepare PrepareData, selectExisting func(context.Context, DataSpec) error, onRegistered func()) (bool, error) {
	registered := false
	err := w.onceRegistered(controlCtx, client, func(token string) bool {
		select {
		case active <- struct{}{}:
		default:
			return false
		}
		go func() {
			defer func() { <-active }()
			w.dataOne(dataCtx, client, dataURL, token, prepare, selectExisting)
		}()
		return true
	}, func() {
		registered = true
		if onRegistered != nil {
			onRegistered()
		}
	})
	return registered, err
}
