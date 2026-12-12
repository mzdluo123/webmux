package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	ap "github.com/rainchan/webmux/internal/agentprofile"
)

func TestProbeQuotaDeduplicatesBlocksAndBucketsWindows(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	cfgDir := t.TempDir()
	projDir := filepath.Join(cfgDir, "projects", "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Same message.id appears twice (thinking + tool_use blocks) and must count once.
	// Second message is a sidechain entry 1h ago (included in both 5h and 7d).
	// Third message is 2d ago (included in 7d only).
	// Fourth message is 10d ago (excluded).
	lines := "" +
		`{"type":"assistant","isSidechain":false,"uuid":"u1","requestRef":"r1","sessionId":"s1","timestamp":"2026-12-11T11:30:00Z","message":{"id":"m1","role":"assistant","usage":{"input_tokens":100,"output_tokens":50,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200}}}` + "\n" +
		`{"type":"assistant","isSidechain":false,"uuid":"u2","requestRef":"r1","sessionId":"s1","timestamp":"2026-12-11T11:30:01Z","message":{"id":"m1","role":"assistant","usage":{"input_tokens":100,"output_tokens":80,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200}}}` + "\n" +
		`{"type":"assistant","isSidechain":true,"uuid":"u3","requestRef":"r2","sessionId":"s1","timestamp":"2026-12-11T11:00:00Z","message":{"id":"m2","role":"assistant","usage":{"input_tokens":20,"output_tokens":10,"cache_read_input_tokens":50,"cache_creation_input_tokens":0}}}` + "\n" +
		`{"type":"assistant","isSidechain":false,"uuid":"u4","requestRef":"r3","sessionId":"s2","timestamp":"2026-12-09T12:00:00Z","message":{"id":"m3","role":"assistant","usage":{"input_tokens":500,"output_tokens":200,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n" +
		`{"type":"assistant","isSidechain":false,"uuid":"u5","requestRef":"r4","sessionId":"s3","timestamp":"2026-12-01T12:00:00Z","message":{"id":"m4","role":"assistant","usage":{"input_tokens":9999,"output_tokens":9999,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}` + "\n"

	file := filepath.Join(projDir, "session.jsonl")
	if err := os.WriteFile(file, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(file, now, now)

	// Symlinked file must be skipped.
	ext := filepath.Join(t.TempDir(), "ext.jsonl")
	if err := os.WriteFile(ext, []byte(`{"type":"assistant","uuid":"ux","sessionId":"sx","timestamp":"2026-12-11T11:50:00Z","message":{"id":"mx","role":"assistant","usage":{"input_tokens":88888,"output_tokens":1}}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ext, filepath.Join(projDir, "link.jsonl")); err != nil {
		t.Fatal(err)
	}

	probe := Agent.(ap.QuotaProbe)
	snap := probe.ProbeQuota(context.Background(), ap.QuotaEnv{
		Getenv: func(k string) string {
			if k == "CLAUDE_CONFIG_DIR" {
				return cfgDir
			}
			return ""
		},
		Now: func() time.Time { return now },
	})
	if snap.Mode != ap.QuotaModeLocalUsage || snap.Status != ap.QuotaStatusAvailable || len(snap.Windows) != 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	w5, w7 := snap.Windows[0], snap.Windows[1]
	if w5.ID != "5h" || *w5.InputTokens != 120 || *w5.OutputTokens != 90 || *w5.CacheReadTokens != 1050 || *w5.CacheWriteTokens != 200 || *w5.Turns != 2 || *w5.Sessions != 1 {
		t.Fatalf("5h window = %+v", w5)
	}
	if w7.ID != "7d" || *w7.InputTokens != 620 || *w7.OutputTokens != 290 || *w7.Turns != 3 || *w7.Sessions != 2 {
		t.Fatalf("7d window = %+v", w7)
	}
	if w5.UsedPercent != nil || w5.RemainingPercent != nil {
		t.Fatalf("local_usage must not fabricate official percentages: %+v", w5)
	}
}
