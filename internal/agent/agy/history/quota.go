package history

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	agyFiveHourWindow = 5 * time.Hour
	agySevenDayWindow = 7 * 24 * time.Hour
	maxAgyQuotaFiles  = 100
	maxAgyQuotaSteps  = 5000
)

// UsageBucket holds aggregated local token and turn counts for one window.
type UsageBucket struct {
	InputTokens     int64
	OutputTokens    int64
	CacheReadTokens int64
	Turns           int
	Sessions        int
}

// UsageSummary is the offline 5h/7d local usage aggregation for Antigravity CLI.
type UsageSummary struct {
	Available bool
	SampledAt *time.Time
	Truncated bool
	FiveHour  UsageBucket
	SevenDay  UsageBucket
}

var (
	timestampSpec  = map[int]int{1: 0, 2: 0}
	modelUsageSpec = map[int]int{
		1:  0, // model
		2:  0, // input_tokens
		3:  0, // output_tokens
		5:  0, // cache_read_tokens
		6:  0, // api_provider
		7:  2, // message_id
		8:  2, // response_header
		9:  0, // thinking_output_tokens
		10: 0, // response_output_tokens
		11: 2, // response_id
	}
)

type agyCandidate struct {
	path    string
	modTime time.Time
}

// SummarizeUsage scans local Antigravity SQLite conversation stores using the
// package's read-only open() helper, accounting for WAL modification times and
// decoding CortexStepMetadata timestamps and ModelUsageStats token metrics.
func SummarizeUsage(ctx context.Context, root string, now time.Time) UsageSummary {
	var out UsageSummary
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return out
	}
	now = now.UTC()
	cutoff7d := now.Add(-agySevenDayWindow)
	cutoff5h := now.Add(-agyFiveHourWindow)
	modCutoff := cutoff7d.Add(-time.Minute)

	entries, err := os.ReadDir(root)
	if err != nil {
		return out
	}
	var candidates []agyCandidate
	for _, entry := range entries {
		if ctx.Err() != nil {
			out.Truncated = true
			break
		}
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || filepath.Ext(entry.Name()) != ".db" {
			continue
		}
		path := filepath.Join(root, entry.Name())
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		mtime := fi.ModTime()
		if wal, err := os.Lstat(path + "-wal"); err == nil && wal.Mode().IsRegular() && wal.ModTime().After(mtime) {
			mtime = wal.ModTime()
		}
		if mtime.Before(modCutoff) {
			continue
		}
		candidates = append(candidates, agyCandidate{path: path, modTime: mtime})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].modTime.Equal(candidates[j].modTime) {
			return candidates[i].modTime.After(candidates[j].modTime)
		}
		return candidates[i].path > candidates[j].path
	})
	if len(candidates) > maxAgyQuotaFiles {
		candidates = candidates[:maxAgyQuotaFiles]
		out.Truncated = true
	}

	var latest time.Time
	for _, cand := range candidates {
		if ctx.Err() != nil {
			out.Truncated = true
			break
		}
		in5, in7, stepLatest, truncated := scanAgyDB(ctx, cand.path, cutoff5h, cutoff7d, now.Add(5*time.Minute))
		if truncated {
			out.Truncated = true
		}
		if in7.Turns > 0 {
			out.Available = true
			out.SevenDay.InputTokens += in7.InputTokens
			out.SevenDay.OutputTokens += in7.OutputTokens
			out.SevenDay.CacheReadTokens += in7.CacheReadTokens
			out.SevenDay.Turns += in7.Turns
			out.SevenDay.Sessions++
		}
		if in5.Turns > 0 {
			out.FiveHour.InputTokens += in5.InputTokens
			out.FiveHour.OutputTokens += in5.OutputTokens
			out.FiveHour.CacheReadTokens += in5.CacheReadTokens
			out.FiveHour.Turns += in5.Turns
			out.FiveHour.Sessions++
		}
		if stepLatest.After(latest) {
			latest = stepLatest
		}
	}
	if out.Available && !latest.IsZero() {
		out.SampledAt = &latest
	}
	return out
}

func scanAgyDB(ctx context.Context, path string, cutoff5h, cutoff7d, maxTime time.Time) (UsageBucket, UsageBucket, time.Time, bool) {
	var b5, b7 UsageBucket
	var latest time.Time
	db, _, err := open(ctx, path)
	if err != nil {
		return b5, b7, latest, true
	}
	defer func() { _ = db.Close() }()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return b5, b7, latest, true
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `SELECT coalesce(metadata, x'') FROM steps ORDER BY idx DESC LIMIT ?`, maxAgyQuotaSteps+1)
	if err != nil {
		return b5, b7, latest, true
	}
	defer func() { _ = rows.Close() }()

	truncated := false
	seenResp := make(map[string]struct{})
	count := 0
	for rows.Next() {
		if ctx.Err() != nil {
			return b5, b7, latest, true
		}
		count++
		if count > maxAgyQuotaSteps {
			truncated = true
			break
		}
		var raw []byte
		if err := rows.Scan(&raw); err != nil || len(raw) == 0 {
			continue
		}
		ts, usage, respID, ok := decodeStepUsage(raw)
		if !ok || ts.Before(cutoff7d) || ts.After(maxTime) {
			continue
		}
		if respID != "" {
			if _, dup := seenResp[respID]; dup {
				continue
			}
			seenResp[respID] = struct{}{}
		}
		if ts.After(latest) {
			latest = ts
		}
		b7.InputTokens += usage.InputTokens
		b7.OutputTokens += usage.OutputTokens
		b7.CacheReadTokens += usage.CacheReadTokens
		b7.Turns++
		if !ts.Before(cutoff5h) {
			b5.InputTokens += usage.InputTokens
			b5.OutputTokens += usage.OutputTokens
			b5.CacheReadTokens += usage.CacheReadTokens
			b5.Turns++
		}
	}
	return b5, b7, latest, truncated
}

func decodeStepUsage(raw []byte) (time.Time, UsageBucket, string, bool) {
	meta, err := decode(raw, metadataSpec)
	if err != nil {
		return time.Time{}, UsageBucket{}, "", false
	}
	usageBytes := meta.fields[9]
	if len(usageBytes) == 0 {
		return time.Time{}, UsageBucket{}, "", false
	}
	ts, ok := decodeTimestamp(meta.fields[8])
	if !ok {
		ts, ok = decodeTimestamp(meta.fields[1])
	}
	if !ok {
		return time.Time{}, UsageBucket{}, "", false
	}
	u, err := decode(usageBytes[0], modelUsageSpec)
	if err != nil {
		return time.Time{}, UsageBucket{}, "", false
	}
	inTok := int64(u.ints[2])
	outTok := int64(u.ints[3])
	cacheRead := int64(u.ints[5])
	if outTok == 0 {
		outTok = int64(u.ints[9] + u.ints[10])
	}
	respID, _ := u.text(11)
	if respID == "" {
		respID, _ = u.text(7)
	}
	return ts, UsageBucket{
		InputTokens:     inTok,
		OutputTokens:    outTok,
		CacheReadTokens: cacheRead,
	}, respID, true
}

func decodeTimestamp(blobs [][]byte) (time.Time, bool) {
	if len(blobs) == 0 {
		return time.Time{}, false
	}
	msg, err := decode(blobs[0], timestampSpec)
	if err != nil {
		return time.Time{}, false
	}
	sec := int64(msg.ints[1])
	nanos := int64(msg.ints[2])
	if sec <= 0 {
		return time.Time{}, false
	}
	return time.Unix(sec, nanos).UTC(), true
}
