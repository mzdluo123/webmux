package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/rainchan/webmux/internal/agent/claudecode/history"
	ap "github.com/rainchan/webmux/internal/agentprofile"
)

const (
	claudeFiveHourWindow = 5 * time.Hour
	claudeSevenDayWindow = 7 * 24 * time.Hour
	maxClaudeQuotaVisits = 20000
	maxClaudeQuotaFiles  = 200
	maxClaudeQuotaBytes  = 32 << 20
	maxClaudeLineBytes   = 4 << 20
)

type claudeUsageLine struct {
	Type       string `json:"type"`
	UUID       string `json:"uuid"`
	SessionID  string `json:"sessionId"`
	RequestRef string `json:"requestRef"`
	Timestamp  string `json:"timestamp"`
	Message    struct {
		ID    string `json:"id"`
		Role  string `json:"role"`
		Usage *struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

type claudeDedupUsage struct {
	at         time.Time
	sessionKey string
	input      int64
	output     int64
	cacheRead  int64
	cacheWrite int64
}

// ProbeQuota aggregates offline 5h and 7d local token usage from Claude Code
// transcripts, deduplicating per-block repeated usage entries by message ID.
func (adapter) ProbeQuota(ctx context.Context, env ap.QuotaEnv) ap.QuotaSnapshot {
	out := ap.QuotaSnapshot{
		Mode:    ap.QuotaModeLocalUsage,
		Status:  ap.QuotaStatusUnavailable,
		Windows: []ap.QuotaWindow{},
	}
	if env.UserHome == "" && (env.Getenv == nil || env.Getenv("CLAUDE_CONFIG_DIR") == "") {
		return out
	}
	getenv := env.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	root := history.Root(env.UserHome, getenv)
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return out
	}

	now := time.Now().UTC()
	if env.Now != nil {
		now = env.Now().UTC()
	}
	cutoff7d := now.Add(-claudeSevenDayWindow)
	cutoff5h := now.Add(-claudeFiveHourWindow)
	modCutoff := cutoff7d.Add(-time.Minute)

	dedup := make(map[string]claudeDedupUsage)
	visits, files := 0, 0
	remainingBytes := int64(maxClaudeQuotaBytes)
	truncated := false

	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			truncated = true
			return filepath.SkipAll
		}
		visits++
		if visits > maxClaudeQuotaVisits {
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
		if err != nil || !fi.Mode().IsRegular() || fi.ModTime().Before(modCutoff) {
			return nil
		}
		if files >= maxClaudeQuotaFiles || remainingBytes <= 0 {
			truncated = true
			return filepath.SkipAll
		}
		files++
		fileTruncated := scanClaudeFile(ctx, path, files, cutoff7d, now.Add(5*time.Minute), &remainingBytes, dedup)
		if fileTruncated {
			truncated = true
		}
		return nil
	})

	out.Truncated = truncated
	if len(dedup) == 0 {
		return out
	}

	type bucket struct {
		input, output, cacheRead, cacheWrite int64
		turns                                int
		sessions                             map[string]struct{}
	}
	b5 := bucket{sessions: make(map[string]struct{})}
	b7 := bucket{sessions: make(map[string]struct{})}
	var latest time.Time
	for _, rec := range dedup {
		if rec.at.After(latest) {
			latest = rec.at
		}
		b7.input += rec.input
		b7.output += rec.output
		b7.cacheRead += rec.cacheRead
		b7.cacheWrite += rec.cacheWrite
		b7.turns++
		b7.sessions[rec.sessionKey] = struct{}{}
		if !rec.at.Before(cutoff5h) {
			b5.input += rec.input
			b5.output += rec.output
			b5.cacheRead += rec.cacheRead
			b5.cacheWrite += rec.cacheWrite
			b5.turns++
			b5.sessions[rec.sessionKey] = struct{}{}
		}
	}
	makeWindow := func(id string, minutes int, b bucket) ap.QuotaWindow {
		in, outTok, cr, cw := b.input, b.output, b.cacheRead, b.cacheWrite
		turns, sess := b.turns, len(b.sessions)
		return ap.QuotaWindow{
			ID:               id,
			WindowMinutes:    minutes,
			InputTokens:      &in,
			OutputTokens:     &outTok,
			CacheReadTokens:  &cr,
			CacheWriteTokens: &cw,
			Turns:            &turns,
			Sessions:         &sess,
		}
	}
	out.Status = ap.QuotaStatusAvailable
	out.SampledAt = &latest
	out.Windows = []ap.QuotaWindow{
		makeWindow("5h", 300, b5),
		makeWindow("7d", 10080, b7),
	}
	return out
}

func scanClaudeFile(ctx context.Context, path string, fileIndex int, minTime, maxTime time.Time, remaining *int64, dedup map[string]claudeDedupUsage) bool {
	lstat, err := os.Lstat(path)
	if err != nil || !lstat.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || !os.SameFile(lstat, stat) {
		return false
	}
	limit := *remaining
	if limit <= 0 {
		return true
	}
	truncated := stat.Size() > limit
	reader := bufio.NewReaderSize(io.LimitReader(f, limit), 64<<10)
	lineNo := 0
	for {
		if ctx.Err() != nil {
			return true
		}
		line, err := readBoundedLine(reader, maxClaudeLineBytes)
		*remaining -= int64(len(line))
		if len(line) > 0 {
			lineNo++
			if bytes.Contains(line, []byte(`"usage"`)) {
				parseClaudeUsageLine(line, fileIndex, lineNo, minTime, maxTime, dedup)
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				truncated = true
			}
			break
		}
		if *remaining <= 0 {
			truncated = true
			break
		}
	}
	return truncated
}

func readBoundedLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var buf []byte
	discarding := false
	for {
		frag, err := r.ReadSlice('\n')
		if !discarding {
			if len(buf)+len(frag) > maxBytes {
				buf = nil
				discarding = true
			} else {
				buf = append(buf, frag...)
			}
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return buf, err
		}
	}
}

func parseClaudeUsageLine(line []byte, fileIndex, lineNo int, minTime, maxTime time.Time, dedup map[string]claudeDedupUsage) {
	var entry claudeUsageLine
	if json.Unmarshal(line, &entry) != nil {
		return
	}
	if entry.Type != "assistant" && entry.Message.Role != "assistant" {
		return
	}
	u := entry.Message.Usage
	if u == nil {
		return
	}
	ts, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
	if err != nil {
		return
	}
	ts = ts.UTC()
	if ts.Before(minTime) || ts.After(maxTime) {
		return
	}
	key := entry.Message.ID
	if key == "" {
		key = entry.RequestRef
	}
	if key == "" {
		key = entry.UUID
	}
	if key == "" {
		key = "file:" + strconv.Itoa(fileIndex) + ":line:" + strconv.Itoa(lineNo)
	}
	sessionKey := entry.SessionID
	if sessionKey == "" {
		sessionKey = "file:" + strconv.Itoa(fileIndex)
	}
	rec := claudeDedupUsage{
		at:         ts,
		sessionKey: sessionKey,
		input:      max(0, u.InputTokens),
		output:     max(0, u.OutputTokens),
		cacheRead:  max(0, u.CacheReadInputTokens),
		cacheWrite: max(0, u.CacheCreationInputTokens),
	}
	if prev, ok := dedup[key]; ok {
		// Retain the most complete snapshot for the same API response.
		if rec.output < prev.output || (rec.output == prev.output && rec.at.Before(prev.at)) {
			return
		}
	}
	dedup[key] = rec
}
