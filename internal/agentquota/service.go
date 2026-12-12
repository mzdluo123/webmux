// Package agentquota collects offline, read-only local quota and rolling usage
// snapshots from registered CLI agent adapters, with in-memory TTL caching and
// singleflight deduplication. It never performs outbound network requests.
package agentquota

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/agentprofile"
)

const (
	defaultTTL         = 30 * time.Second
	defaultProbeBudget = 1500 * time.Millisecond
	defaultTotalBudget = 4 * time.Second
)

// Entry is one agent's offline quota or local-usage report.
type Entry struct {
	ID        string
	Title     string
	Icon      string
	Mode      agentprofile.QuotaMode
	Status    agentprofile.QuotaStatus
	SampledAt *time.Time
	Truncated bool
	Windows   []agentprofile.QuotaWindow
}

// Report is a point-in-time snapshot of all quota-capable registered agents.
type Report struct {
	CheckedAt time.Time
	Agents    []Entry
}

// Options configures a Service. Zero values choose safe defaults.
type Options struct {
	Agents      *agentprofile.Registry
	UserHome    string
	Getenv      func(string) string
	TTL         time.Duration
	ProbeBudget time.Duration
	TotalBudget time.Duration
	Now         func() time.Time
}

type flight struct {
	done   chan struct{}
	report Report
}

// Service caches offline read-only agent quota snapshots in memory and
// coalesces concurrent scans.
type Service struct {
	agents      *agentprofile.Registry
	userHome    string
	getenv      func(string) string
	ttl         time.Duration
	probeBudget time.Duration
	totalBudget time.Duration
	now         func() time.Time

	mu     sync.Mutex
	cached *Report
	active *flight
}

// New constructs an in-memory offline agent quota inspection service.
func New(opts Options) *Service {
	home := opts.UserHome
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	getenv := opts.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	probeBudget := opts.ProbeBudget
	if probeBudget <= 0 {
		probeBudget = defaultProbeBudget
	}
	totalBudget := opts.TotalBudget
	if totalBudget <= 0 {
		totalBudget = defaultTotalBudget
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Service{
		agents:      opts.Agents,
		userHome:    home,
		getenv:      getenv,
		ttl:         ttl,
		probeBudget: probeBudget,
		totalBudget: totalBudget,
		now:         nowFn,
	}
}

// Inspect returns a cached snapshot or runs a coalesced offline probe. A
// caller cancelling ctx stops waiting without aborting the shared flight for
// concurrent callers.
func (s *Service) Inspect(ctx context.Context, refresh bool) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	now := s.now().UTC()

	s.mu.Lock()
	if !refresh && s.cached != nil && now.Sub(s.cached.CheckedAt) < s.ttl {
		report := cloneReport(*s.cached)
		s.mu.Unlock()
		return report, nil
	}
	if s.active != nil {
		fl := s.active
		s.mu.Unlock()
		select {
		case <-fl.done:
			return cloneReport(fl.report), nil
		case <-ctx.Done():
			return Report{}, ctx.Err()
		}
	}
	fl := &flight{done: make(chan struct{})}
	s.active = fl
	s.mu.Unlock()

	go s.runFlight(context.WithoutCancel(ctx), fl)

	select {
	case <-fl.done:
		return cloneReport(fl.report), nil
	case <-ctx.Done():
		return Report{}, ctx.Err()
	}
}

func (s *Service) runFlight(parent context.Context, fl *flight) {
	ctx, cancel := context.WithTimeout(parent, s.totalBudget)
	defer cancel()

	report := s.scan(ctx)

	s.mu.Lock()
	copyReport := cloneReport(report)
	s.cached = &copyReport
	fl.report = report
	if s.active == fl {
		s.active = nil
	}
	close(fl.done)
	s.mu.Unlock()
}

func (s *Service) scan(ctx context.Context) Report {
	var registered []agentprofile.Agent
	if s.agents != nil {
		registered = s.agents.Agents()
	}
	type probeTarget struct {
		agent agentprofile.Agent
		probe agentprofile.QuotaProbe
	}
	var targets []probeTarget
	for _, agent := range registered {
		if probe, ok := agent.(agentprofile.QuotaProbe); ok {
			targets = append(targets, probeTarget{agent: agent, probe: probe})
		}
	}

	entries := make([]Entry, len(targets))
	env := agentprofile.QuotaEnv{
		UserHome: s.userHome,
		Getenv:   s.getenv,
		Now:      s.now,
	}
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Go(func() {
			pctx, cancel := context.WithTimeout(ctx, s.probeBudget)
			defer cancel()
			profile := target.agent.Profile()
			snap := target.probe.ProbeQuota(pctx, env)
			windows := snap.Windows
			if windows == nil {
				windows = []agentprofile.QuotaWindow{}
			}
			entries[i] = Entry{
				ID:        profile.Name,
				Title:     profile.Title,
				Icon:      profile.Icon,
				Mode:      snap.Mode,
				Status:    snap.Status,
				SampledAt: snap.SampledAt,
				Truncated: snap.Truncated,
				Windows:   windows,
			}
		})
	}
	wg.Wait()
	return Report{
		CheckedAt: s.now().UTC(),
		Agents:    entries,
	}
}

func cloneReport(in Report) Report {
	out := Report{
		CheckedAt: in.CheckedAt,
		Agents:    make([]Entry, len(in.Agents)),
	}
	for i, e := range in.Agents {
		copied := e
		if e.SampledAt != nil {
			t := *e.SampledAt
			copied.SampledAt = &t
		}
		copied.Windows = make([]agentprofile.QuotaWindow, len(e.Windows))
		for j, w := range e.Windows {
			cw := w
			if w.UsedPercent != nil {
				v := *w.UsedPercent
				cw.UsedPercent = &v
			}
			if w.RemainingPercent != nil {
				v := *w.RemainingPercent
				cw.RemainingPercent = &v
			}
			if w.ResetsAt != nil {
				t := *w.ResetsAt
				cw.ResetsAt = &t
			}
			if w.InputTokens != nil {
				v := *w.InputTokens
				cw.InputTokens = &v
			}
			if w.OutputTokens != nil {
				v := *w.OutputTokens
				cw.OutputTokens = &v
			}
			if w.CacheReadTokens != nil {
				v := *w.CacheReadTokens
				cw.CacheReadTokens = &v
			}
			if w.CacheWriteTokens != nil {
				v := *w.CacheWriteTokens
				cw.CacheWriteTokens = &v
			}
			if w.Turns != nil {
				v := *w.Turns
				cw.Turns = &v
			}
			if w.Sessions != nil {
				v := *w.Sessions
				cw.Sessions = &v
			}
			copied.Windows[j] = cw
		}
		out.Agents[i] = copied
	}
	return out
}
