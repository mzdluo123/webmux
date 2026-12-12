package codex

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ap "github.com/rainchan/webmux/internal/agentprofile"
)

func TestProbeQuotaParsesVariableWindowsAndSkipsNullAndSymlinks(t *testing.T) {
	home := t.TempDir()
	sessionsDir := filepath.Join(home, "sessions", "2026", "12")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Older file with valid primary (7d) + null secondary.
	older := filepath.Join(sessionsDir, "rollout-old.jsonl")
	oldLine := `{"timestamp":"2026-12-11T10:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":48.0,"window_minutes":10080,"resets_at":1797100000.0},"secondary":null}}}` + "\n"
	if err := os.WriteFile(older, []byte(oldLine), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	_ = os.Chtimes(older, oldTime, oldTime)

	// Newer file whose only token_count has rate_limits: null (API-key mode).
	newer := filepath.Join(sessionsDir, "rollout-new.jsonl")
	newLine := `{"timestamp":"2026-12-11T11:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":null}}` + "\n"
	if err := os.WriteFile(newer, []byte(newLine), 0o600); err != nil {
		t.Fatal(err)
	}
	newTime := time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC)
	_ = os.Chtimes(newer, newTime, newTime)

	// Symlink to external file must be ignored.
	external := filepath.Join(t.TempDir(), "external.jsonl")
	extLine := `{"timestamp":"2026-12-11T12:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":99.0,"window_minutes":300,"resets_at":1797200000.0}}}}` + "\n"
	if err := os.WriteFile(external, []byte(extLine), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(sessionsDir, "rollout-link.jsonl")); err != nil {
		t.Fatal(err)
	}

	probe := Agent.(ap.QuotaProbe)
	snap := probe.ProbeQuota(context.Background(), ap.QuotaEnv{
		Getenv: func(k string) string {
			if k == "CODEX_HOME" {
				return home
			}
			return ""
		},
	})
	if snap.Mode != ap.QuotaModeExactQuota || snap.Status != ap.QuotaStatusAvailable {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if len(snap.Windows) != 1 || snap.Windows[0].ID != "7d" || snap.Windows[0].WindowMinutes != 10080 {
		t.Fatalf("windows = %+v", snap.Windows)
	}
	if *snap.Windows[0].UsedPercent != 48.0 || *snap.Windows[0].RemainingPercent != 52.0 {
		t.Fatalf("percentages = used:%v rem:%v", *snap.Windows[0].UsedPercent, *snap.Windows[0].RemainingPercent)
	}
	if snap.Windows[0].ResetsAt == nil || snap.Windows[0].ResetsAt.Unix() != 1797100000 {
		t.Fatalf("resetsAt = %v", snap.Windows[0].ResetsAt)
	}
}

func TestProbeQuotaLargeFileTailDiscardsPartialFirstLine(t *testing.T) {
	home := t.TempDir()
	sessionsDir := filepath.Join(home, "sessions")
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(sessionsDir, "rollout-big.jsonl")
	padding := strings.Repeat(`{"type":"noise","payload":"`+strings.Repeat("x", 1024)+`"}`+"\n", 300)
	tail := `{"timestamp":"2026-12-11T12:00:00Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":38.5,"window_minutes":300,"resets_at":1797100000.5},"secondary":{"used_percent":12.0,"window_minutes":10080,"resets_at":1797500000.0}}}}` + "\n"
	if err := os.WriteFile(big, []byte(padding+tail), 0o600); err != nil {
		t.Fatal(err)
	}

	probe := Agent.(ap.QuotaProbe)
	snap := probe.ProbeQuota(context.Background(), ap.QuotaEnv{
		Getenv: func(k string) string {
			if k == "CODEX_HOME" {
				return home
			}
			return ""
		},
	})
	if snap.Status != ap.QuotaStatusAvailable || !snap.Truncated || len(snap.Windows) != 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Windows[0].ID != "5h" || *snap.Windows[0].RemainingPercent != 61.5 || snap.Windows[1].ID != "7d" || *snap.Windows[1].RemainingPercent != 88.0 {
		t.Fatalf("windows = %+v", snap.Windows)
	}
}
