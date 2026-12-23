package omp

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	ap "github.com/rainchan/webmux/internal/agentprofile"
	"github.com/rainchan/webmux/internal/jsonutil"
)

const (
	maxUsageVisits    = 20000
	maxUsageFiles     = 500
	maxUsageBytes     = 64 << 20
	maxUsageLineBytes = 4 << 20
)

type usageLine struct {
	Type      string    `json:"type"`
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Message   struct {
		Role  string `json:"role"`
		Usage *struct {
			Input      int64 `json:"input"`
			Output     int64 `json:"output"`
			CacheRead  int64 `json:"cacheRead"`
			CacheWrite int64 `json:"cacheWrite"`
		} `json:"usage"`
	} `json:"message"`
}

type usageFile struct {
	path, session string
	modTime       time.Time
}

// usageEntry identifies a response: forked sessions copy entries verbatim.
type usageEntry struct {
	id string
	at int64
}

type usageBucket struct {
	since                                time.Time
	input, output, cacheRead, cacheWrite int64
	turns                                int
	sessions                             map[string]struct{}
}

type usageScan struct {
	buckets   [2]usageBucket
	seen      map[usageEntry]struct{}
	until     time.Time
	latest    time.Time
	remaining int64
	truncated bool
}

// localUsage sums assistant responses of the last 5 hours and 7 days from
// omp's session files, newest file first. A subagent's file sits in its parent
// session's directory and counts toward that session.
func localUsage(ctx context.Context, root string, now time.Time) ap.QuotaSnapshot {
	out := ap.QuotaSnapshot{Mode: ap.QuotaModeLocalUsage, Status: ap.QuotaStatusUnavailable}
	scan := usageScan{
		buckets: [2]usageBucket{
			{since: now.Add(-5 * time.Hour), sessions: map[string]struct{}{}},
			{since: now.Add(-7 * 24 * time.Hour), sessions: map[string]struct{}{}},
		},
		seen:      map[usageEntry]struct{}{},
		until:     now.Add(5 * time.Minute),
		remaining: maxUsageBytes,
	}
	files, truncated := usageFiles(ctx, root, scan.buckets[1].since.Add(-time.Minute))
	scan.truncated = truncated
	for _, file := range files {
		if ctx.Err() != nil || scan.remaining <= 0 {
			scan.truncated = true
			break
		}
		scan.file(ctx, file)
	}
	out.Truncated = scan.truncated
	if scan.latest.IsZero() {
		return out
	}
	out.Status = ap.QuotaStatusAvailable
	out.SampledAt = &scan.latest
	out.Windows = []ap.QuotaWindow{
		scan.buckets[0].window("5h", 300),
		scan.buckets[1].window("7d", 10080),
	}
	return out
}

func usageFiles(ctx context.Context, root string, since time.Time) ([]usageFile, bool) {
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return nil, false
	}
	var files []usageFile
	visits, truncated := 0, false
	// The callback skips unreadable entries, so WalkDir itself returns nil.
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		visits++
		if ctx.Err() != nil || visits > maxUsageVisits {
			truncated = true
			return filepath.SkipAll
		}
		if walkErr != nil {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		fi, err := d.Info()
		if err != nil || fi.ModTime().Before(since) {
			return nil
		}
		files = append(files, usageFile{path: path, session: sessionKey(root, path), modTime: fi.ModTime()})
		return nil
	})
	slices.SortFunc(files, func(a, b usageFile) int {
		return cmp.Or(b.modTime.Compare(a.modTime), cmp.Compare(a.path, b.path))
	})
	if len(files) > maxUsageFiles {
		files, truncated = files[:maxUsageFiles], true
	}
	return files, truncated
}

// sessionKey maps <project>/<session>.jsonl and everything below
// <project>/<session>/ to the same key.
func sessionKey(root, path string) string {
	rel := strings.TrimPrefix(path, root+string(filepath.Separator))
	parts := strings.SplitN(rel, string(filepath.Separator), 3)
	if len(parts) > 2 {
		parts = parts[:2]
	}
	return strings.TrimSuffix(filepath.Join(parts...), ".jsonl")
}

func (s *usageScan) file(ctx context.Context, file usageFile) {
	before, err := os.Lstat(file.path)
	if err != nil || !before.Mode().IsRegular() {
		return
	}
	f, err := os.Open(file.path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		return
	}
	if info.Size() > s.remaining {
		s.truncated = true
	}
	limited := &io.LimitedReader{R: f, N: s.remaining}
	defer func() { s.remaining = limited.N }()
	reader := bufio.NewReaderSize(limited, 64<<10)
	for {
		if ctx.Err() != nil {
			s.truncated = true
			return
		}
		line, err := jsonutil.ReadLine(reader, maxUsageLineBytes)
		if bytes.Contains(line, []byte(`"usage"`)) {
			s.line(line, file.session)
		}
		if err != nil {
			return
		}
	}
}

func (s *usageScan) line(data []byte, session string) {
	var line usageLine
	if json.Unmarshal(data, &line) != nil || line.Type != "message" || line.Message.Role != "assistant" || line.Message.Usage == nil {
		return
	}
	at := line.Timestamp.UTC()
	if at.Before(s.buckets[1].since) || at.After(s.until) {
		return
	}
	entry := usageEntry{id: line.ID, at: at.UnixNano()}
	if _, ok := s.seen[entry]; ok {
		return
	}
	s.seen[entry] = struct{}{}
	if at.After(s.latest) {
		s.latest = at
	}
	u := line.Message.Usage
	for i := range s.buckets {
		b := &s.buckets[i]
		if at.Before(b.since) {
			continue
		}
		b.input += max(0, u.Input)
		b.output += max(0, u.Output)
		b.cacheRead += max(0, u.CacheRead)
		b.cacheWrite += max(0, u.CacheWrite)
		b.turns++
		b.sessions[session] = struct{}{}
	}
}

func (b *usageBucket) window(id string, minutes int) ap.QuotaWindow {
	sessions := len(b.sessions)
	return ap.QuotaWindow{
		ID:               id,
		WindowMinutes:    minutes,
		InputTokens:      &b.input,
		OutputTokens:     &b.output,
		CacheReadTokens:  &b.cacheRead,
		CacheWriteTokens: &b.cacheWrite,
		Turns:            &b.turns,
		Sessions:         &sessions,
	}
}
