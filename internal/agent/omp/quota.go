package omp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"time"

	ap "github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/historysource"
	_ "modernc.org/sqlite" // registers the driver that reads omp's agent.db
)

const (
	maxQuotaReports     = 64
	maxQuotaReportBytes = 1 << 20
)

// reportKey splits a usage cache key into provider and account. The optional
// number is omp's cache format version, which changes across omp upgrades.
var reportKey = regexp.MustCompile(`^usage_cache:(?:guarded-)?report:(?:\d+:)?([^:]+):(.*)$`)

// usageReport holds the parts of omp's cached UsageReport that WebMux shows.
// Account metadata in the same document is left undecoded.
type usageReport struct {
	FetchedAt float64      `json:"fetchedAt"`
	Limits    []usageLimit `json:"limits"`
}

type usageLimit struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Window struct {
		DurationMs float64 `json:"durationMs"`
		ResetsAt   float64 `json:"resetsAt"`
	} `json:"window"`
	Amount struct {
		Used              *float64 `json:"used"`
		Limit             *float64 `json:"limit"`
		UsedFraction      *float64 `json:"usedFraction"`
		RemainingFraction *float64 `json:"remainingFraction"`
		Unit              string   `json:"unit"`
	} `json:"amount"`
}

type accountReport struct {
	provider, account string
	report            usageReport
}

// ProbeQuota reports the provider limits omp last cached for its signed-in
// accounts. Without a cached limit (API keys, or none fetched in omp's 24 hour
// retention) it aggregates local token usage from omp's session files.
func (adapter) ProbeQuota(ctx context.Context, env ap.QuotaEnv) ap.QuotaSnapshot {
	now := time.Now().UTC()
	if env.Now != nil {
		now = env.Now().UTC()
	}
	dir := agentDir(env)
	if dir == "" {
		return ap.QuotaSnapshot{Mode: ap.QuotaModeLocalUsage, Status: ap.QuotaStatusUnavailable}
	}
	// A missing, busy or unrecognized database leaves local usage available.
	reports, err := cachedReports(ctx, filepath.Join(dir, "agent.db"), now)
	if err == nil {
		if windows, sampledAt := quotaWindows(reports); len(windows) > 0 {
			return ap.QuotaSnapshot{
				Mode:      ap.QuotaModeExactQuota,
				Status:    ap.QuotaStatusAvailable,
				SampledAt: &sampledAt,
				Windows:   windows,
			}
		}
	}
	return localUsage(ctx, filepath.Join(dir, "sessions"), now)
}

func agentDir(env ap.QuotaEnv) string {
	if env.Getenv != nil {
		if dir := env.Getenv("PI_CODING_AGENT_DIR"); dir != "" {
			return dir
		}
	}
	if env.UserHome == "" {
		return ""
	}
	return filepath.Join(env.UserHome, ".omp", "agent")
}

// cachedReports reads unexpired usage reports, newest per account, ordered by
// provider and account. It queries only the cache table: agent.db also stores
// credentials.
func cachedReports(ctx context.Context, path string, now time.Time) (_ []accountReport, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, historysource.ErrUnavailable
	}
	u, err := historysource.SQLiteFileURL(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", u.String()+"?mode=ro&_pragma=query_only(1)&_pragma=trusted_schema(0)&_pragma=busy_timeout(100)")
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM cache
		WHERE (key >= 'usage_cache:report:' AND key < 'usage_cache:report;'
			OR key >= 'usage_cache:guarded-report:' AND key < 'usage_cache:guarded-report;')
			AND expires_at > ? AND length(value) <= ?
		ORDER BY key LIMIT ?`, now.Unix(), maxQuotaReportBytes, maxQuotaReports)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()

	var out []accountReport
	index := map[[2]string]int{}
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		match := reportKey.FindStringSubmatch(key)
		// omp stores a null value after a reset or an invalidation.
		var entry struct {
			Value *usageReport `json:"value"`
		}
		if match == nil || json.Unmarshal(value, &entry) != nil || entry.Value == nil || entry.Value.FetchedAt <= 0 {
			continue
		}
		item := accountReport{provider: match[1], account: match[2], report: *entry.Value}
		id := [2]string{item.provider, item.account}
		if i, ok := index[id]; ok {
			if item.report.FetchedAt > out[i].report.FetchedAt {
				out[i] = item
			}
			continue
		}
		index[id] = len(out)
		out = append(out, item)
	}
	return out, rows.Err()
}

// quotaWindows flattens reports into windows grouped by account. Accounts of
// one provider are numbered, which keeps their emails and IDs on the host. The
// returned time is the oldest sample shown.
func quotaWindows(reports []accountReport) ([]ap.QuotaWindow, time.Time) {
	accounts := map[string]int{}
	for _, r := range reports {
		accounts[r.provider]++
	}
	var out []ap.QuotaWindow
	oldest := math.Inf(1)
	numbered := map[string]int{}
	for _, r := range reports {
		group := r.provider
		if accounts[r.provider] > 1 {
			numbered[r.provider]++
			group = fmt.Sprintf("%s #%d", r.provider, numbered[r.provider])
		}
		seen := map[string]bool{}
		for _, limit := range r.report.Limits {
			fraction, ok := usedFraction(limit)
			if !ok || limit.ID == "" || seen[limit.ID] {
				continue
			}
			seen[limit.ID] = true
			used := math.Round(min(max(fraction, 0), 1)*1000) / 10
			remaining := math.Round((100-used)*10) / 10
			w := ap.QuotaWindow{
				ID:               group + "/" + limit.ID,
				Group:            group,
				Label:            limit.Label,
				WindowMinutes:    int(math.Round(max(limit.Window.DurationMs, 0) / 60_000)),
				UsedPercent:      &used,
				RemainingPercent: &remaining,
			}
			if limit.Window.ResetsAt > 0 {
				at := time.UnixMilli(int64(limit.Window.ResetsAt)).UTC()
				w.ResetsAt = &at
			}
			out = append(out, w)
			oldest = min(oldest, r.report.FetchedAt)
		}
	}
	if len(out) == 0 {
		return nil, time.Time{}
	}
	return out, time.UnixMilli(int64(oldest)).UTC()
}

// usedFraction follows omp's resolveUsedFraction precedence. Limits without a
// known allowance, such as unlimited request counters, have no fraction.
func usedFraction(limit usageLimit) (float64, bool) {
	a := limit.Amount
	switch {
	case a.UsedFraction != nil:
		return *a.UsedFraction, true
	case a.Used != nil && a.Limit != nil && *a.Limit > 0:
		return *a.Used / *a.Limit, true
	case a.Used != nil && a.Unit == "percent":
		return *a.Used / 100, true
	case a.RemainingFraction != nil:
		return 1 - *a.RemainingFraction, true
	}
	return 0, false
}
