package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"

	ap "github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/codexrollout"
)

const (
	maxCodexQuotaFiles  = 5
	maxCodexQuotaVisits = 20000
	maxCodexTailBytes   = 256 << 10
)

type codexCandidate struct {
	path    string
	modTime time.Time
}

type codexRolloutLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexTokenCountPayload struct {
	Type       string           `json:"type"`
	RateLimits *codexRateLimits `json:"rate_limits"`
}

type codexRateLimits struct {
	Primary   *codexRateWindow `json:"primary"`
	Secondary *codexRateWindow `json:"secondary"`
}

type codexRateWindow struct {
	UsedPercent   *float64 `json:"used_percent"`
	WindowMinutes int      `json:"window_minutes"`
	ResetsAt      *float64 `json:"resets_at"`
}

// ProbeQuota reads the newest non-null token_count rate_limits snapshot from
// local Codex rollout JSONL files without network calls or credential access.
func (adapter) ProbeQuota(ctx context.Context, env ap.QuotaEnv) ap.QuotaSnapshot {
	out := ap.QuotaSnapshot{
		Mode:    ap.QuotaModeExactQuota,
		Status:  ap.QuotaStatusUnavailable,
		Windows: []ap.QuotaWindow{},
	}
	root := resolveCodexRoot(env)
	if root == "" {
		return out
	}
	candidates, truncated := discoverCodexRollouts(ctx, root)
	out.Truncated = truncated
	for _, cand := range candidates {
		if ctx.Err() != nil {
			out.Truncated = true
			break
		}
		windows, sampledAt, fileTruncated, ok := readCodexRateLimits(cand.path, cand.modTime)
		if fileTruncated {
			out.Truncated = true
		}
		if ok {
			out.Status = ap.QuotaStatusAvailable
			out.SampledAt = &sampledAt
			out.Windows = windows
			return out
		}
	}
	return out
}

func resolveCodexRoot(env ap.QuotaEnv) string {
	if env.Getenv != nil {
		if root := env.Getenv("CODEX_HOME"); root != "" {
			return root
		}
	}
	if env.UserHome == "" {
		return ""
	}
	return filepath.Join(env.UserHome, ".codex")
}

func discoverCodexRollouts(ctx context.Context, root string) ([]codexCandidate, bool) {
	var candidates []codexCandidate
	visits := 0
	truncated := false
	for _, sub := range []string{"sessions", "archived_sessions"} {
		dir := filepath.Join(root, sub)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, walkErr error) error {
			if ctx.Err() != nil {
				truncated = true
				return filepath.SkipAll
			}
			visits++
			if visits > maxCodexQuotaVisits {
				truncated = true
				return filepath.SkipAll
			}
			if walkErr != nil {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || d.Type()&os.ModeType != 0 || filepath.Ext(path) != ".jsonl" {
				return nil
			}
			fi, err := d.Info()
			if err != nil || !fi.Mode().IsRegular() {
				return nil
			}
			candidates = append(candidates, codexCandidate{path: path, modTime: fi.ModTime()})
			return nil
		})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].modTime.Equal(candidates[j].modTime) {
			return candidates[i].modTime.After(candidates[j].modTime)
		}
		return candidates[i].path > candidates[j].path
	})
	if len(candidates) > maxCodexQuotaFiles {
		candidates = candidates[:maxCodexQuotaFiles]
	}
	return candidates, truncated
}

func readCodexRateLimits(path string, fallbackTime time.Time) ([]ap.QuotaWindow, time.Time, bool, bool) {
	lstat, err := os.Lstat(path)
	if err != nil || !lstat.Mode().IsRegular() {
		return nil, time.Time{}, false, false
	}
	f, err := codexrollout.OpenFile(path)
	if err != nil {
		return nil, time.Time{}, false, false
	}
	defer func() { _ = f.Close() }()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || !os.SameFile(lstat, stat) {
		return nil, time.Time{}, false, false
	}
	size := stat.Size()
	truncated := false
	if size > maxCodexTailBytes {
		truncated = true
		if _, err := f.Seek(size-maxCodexTailBytes, io.SeekStart); err != nil {
			return nil, time.Time{}, true, false
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCodexTailBytes))
	if err != nil {
		return nil, time.Time{}, truncated, false
	}
	if truncated {
		// Discard the first potentially mid-line fragment after seeking.
		if idx := bytes.IndexByte(data, '\n'); idx >= 0 {
			data = data[idx+1:]
		} else {
			return nil, time.Time{}, true, false
		}
	}
	lines := bytes.Split(data, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		line := bytes.TrimSpace(lines[i])
		if len(line) == 0 || !bytes.Contains(line, []byte("token_count")) || !bytes.Contains(line, []byte("rate_limits")) {
			continue
		}
		var ev codexRolloutLine
		if json.Unmarshal(line, &ev) != nil || ev.Type != "event_msg" {
			continue
		}
		var payload codexTokenCountPayload
		if json.Unmarshal(ev.Payload, &payload) != nil || payload.Type != "token_count" || payload.RateLimits == nil {
			continue
		}
		windows := parseCodexRateWindows(payload.RateLimits)
		if len(windows) == 0 {
			continue
		}
		sampled := fallbackTime.UTC()
		if parsed, err := time.Parse(time.RFC3339Nano, ev.Timestamp); err == nil {
			sampled = parsed.UTC()
		}
		return windows, sampled, truncated, true
	}
	return nil, time.Time{}, truncated, false
}

func parseCodexRateWindows(rl *codexRateLimits) []ap.QuotaWindow {
	if rl == nil {
		return nil
	}
	var out []ap.QuotaWindow
	seen := make(map[string]int, 2)
	for _, raw := range []*codexRateWindow{rl.Primary, rl.Secondary} {
		if raw == nil || raw.UsedPercent == nil || raw.WindowMinutes <= 0 {
			continue
		}
		used := clampPercent(*raw.UsedPercent)
		remaining := clampPercent(100 - used)
		id := formatWindowID(raw.WindowMinutes)
		seen[id]++
		if seen[id] > 1 {
			id = fmt.Sprintf("%s-%d", id, seen[id])
		}
		w := ap.QuotaWindow{
			ID:               id,
			WindowMinutes:    raw.WindowMinutes,
			UsedPercent:      &used,
			RemainingPercent: &remaining,
		}
		if raw.ResetsAt != nil && !math.IsNaN(*raw.ResetsAt) && !math.IsInf(*raw.ResetsAt, 0) && *raw.ResetsAt > 0 {
			sec, frac := math.Modf(*raw.ResetsAt)
			ts := time.Unix(int64(sec), int64(frac*float64(time.Second))).UTC()
			w.ResetsAt = &ts
		}
		out = append(out, w)
	}
	return out
}

func clampPercent(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return math.Round(v*10) / 10
}

func formatWindowID(minutes int) string {
	switch {
	case minutes%1440 == 0:
		return fmt.Sprintf("%dd", minutes/1440)
	case minutes%60 == 0:
		return fmt.Sprintf("%dh", minutes/60)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}
