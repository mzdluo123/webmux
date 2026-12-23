package omp

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ap "github.com/rainchan/webmux/internal/agentprofile"
)

var quotaNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

func probe(t *testing.T, home string, env map[string]string) ap.QuotaSnapshot {
	t.Helper()
	return Agent.(ap.QuotaProbe).ProbeQuota(context.Background(), ap.QuotaEnv{
		UserHome: home,
		Getenv:   func(k string) string { return env[k] },
		Now:      func() time.Time { return quotaNow },
	})
}

type cacheRow struct {
	key, value string
	expires    time.Time
}

func writeCache(t *testing.T, dir string, rows ...cacheRow) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE cache (key TEXT PRIMARY KEY, value TEXT NOT NULL, expires_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO cache VALUES (?, ?, ?)`, r.key, r.value, r.expires.Unix()); err != nil {
			t.Fatal(err)
		}
	}
}

func report(fetched time.Time, limits string) string {
	return fmt.Sprintf(`{"value":{"provider":"p","fetchedAt":%d,"limits":[%s],"metadata":{"email":"private@example.com","accountId":"private-account"}},"expiresAt":1}`, fetched.UnixMilli(), limits)
}

func limit(id, label, window, amount string) string {
	return fmt.Sprintf(`{"id":%q,"label":%q,"window":{%s},"amount":{%s}}`, id, label, window, amount)
}

func writeSession(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, quotaNow, quotaNow); err != nil {
		t.Fatal(err)
	}
}

func assistant(id string, at time.Time, input int) string {
	return fmt.Sprintf(`{"type":"message","id":%q,"timestamp":%q,"message":{"role":"assistant","content":[],"usage":{"input":%d,"output":10,"cacheRead":100,"cacheWrite":5}}}`, id, at.Format(time.RFC3339Nano), input)
}

func TestProbeQuotaReadsCachedReportsPerAccount(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".omp", "agent")
	valid := quotaNow.Add(time.Hour)
	reset := quotaNow.Add(48 * time.Hour)
	week := fmt.Sprintf(`"durationMs":604800000,"resetsAt":%d`, reset.UnixMilli())
	const key = "usage_cache:report:"
	writeCache(t, dir,
		// The version 2 row was left by an older omp for the same account.
		cacheRow{key + "2:anthropic:default:oauth|account:a", report(quotaNow.Add(-9*time.Hour), limit("anthropic:7d", "Old", week, `"usedFraction":0.9`)), valid},
		cacheRow{key + "3:anthropic:default:oauth|account:a", report(quotaNow.Add(-time.Hour), strings.Join([]string{
			limit("anthropic:7d", "Claude 7 Day", week, `"usedFraction":0.264`),
			limit("anthropic:7d:opus", "Claude 7 Day (Opus)", week, `"used":130,"limit":100,"unit":"percent"`),
		}, ",")), valid},
		cacheRow{key + "1:openai-codex:https://chatgpt.com/backend-api:oauth|account:a", report(quotaNow.Add(-2*time.Hour), limit("primary", "5 hours", `"durationMs":18000000`, `"used":40,"unit":"percent"`)), valid},
		cacheRow{key + "1:openai-codex:https://chatgpt.com/backend-api:oauth|account:b", report(quotaNow, limit("primary", "5 hours", `"durationMs":18000000`, `"remainingFraction":0.25`)), valid},
		cacheRow{"usage_cache:guarded-report:cursor:default:oauth|account:a", report(quotaNow, strings.Join([]string{
			limit("cursor:requests", "gpt-4 requests", "", `"used":3,"unit":"requests"`),
			limit("cursor:usd", "Cursor Models", "", `"used":5,"limit":20,"unit":"usd"`),
		}, ",")), valid},
		cacheRow{key + "expired:default:x", report(quotaNow, limit("x", "Expired", week, `"usedFraction":0.1`)), quotaNow.Add(-time.Second)},
		cacheRow{key + "reset:default:x", `{"value":null,"expiresAt":1}`, valid},
		cacheRow{key + "broken:default:x", `{"value":`, valid},
		cacheRow{"usage_cache:reports:abc", report(quotaNow, limit("x", "Aggregate", week, `"usedFraction":0.1`)), valid},
	)

	snap := probe(t, home, nil)
	if snap.Mode != ap.QuotaModeExactQuota || snap.Status != ap.QuotaStatusAvailable || !snap.SampledAt.Equal(quotaNow.Add(-2*time.Hour)) {
		t.Fatalf("snapshot = %+v", snap)
	}
	var got []string
	for _, w := range snap.Windows {
		got = append(got, fmt.Sprintf("%s|%s|%s|%d|%v|%v", w.ID, w.Group, w.Label, w.WindowMinutes, *w.UsedPercent, *w.RemainingPercent))
	}
	want := []string{
		"cursor/cursor:usd|cursor|Cursor Models|0|25|75",
		"openai-codex #1/primary|openai-codex #1|5 hours|300|40|60",
		"openai-codex #2/primary|openai-codex #2|5 hours|300|75|25",
		"anthropic/anthropic:7d|anthropic|Claude 7 Day|10080|26.4|73.6",
		"anthropic/anthropic:7d:opus|anthropic|Claude 7 Day (Opus)|10080|100|0",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("windows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if at := snap.Windows[3].ResetsAt; at == nil || !at.Equal(reset) {
		t.Fatalf("resetsAt = %v", at)
	}
	encoded, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "private") || strings.Contains(string(encoded), "account:") {
		t.Fatalf("snapshot leaks account identity: %s", encoded)
	}
}

func TestProbeQuotaFallsBackToLocalUsage(t *testing.T) {
	recent, older := quotaNow.Add(-time.Hour), quotaNow.Add(-48*time.Hour)
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, dir string)
	}{
		{"no database", func(*testing.T, string) {}},
		{"expired report", func(t *testing.T, dir string) {
			writeCache(t, dir, cacheRow{"usage_cache:report:anthropic:default:x", report(older, limit("a", "A", "", `"usedFraction":0.5`)), quotaNow.Add(-time.Hour)})
		}},
		{"unreadable database", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "agent.db"), []byte("not a database"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// PI_CODING_AGENT_DIR relocates both the database and the sessions.
			dir := t.TempDir()
			project := filepath.Join(dir, "sessions", "-project")
			first := assistant("a1", recent, 1000)
			writeSession(t, filepath.Join(project, "s1.jsonl"),
				`{"type":"session","id":"s1","version":3}`,
				`{"type":"message","id":"u1","timestamp":"2026-12-23T11:00:00Z","message":{"role":"user","content":"\"usage\""}}`,
				first,
				assistant("a2", older, 200),
				assistant("a3", quotaNow.Add(-8*24*time.Hour), 9999),
				`{"type":"message","id":"torn","usage"`)
			writeSession(t, filepath.Join(project, "s1", "Worker.jsonl"), assistant("b1", recent, 30))
			// A fork repeats the entries it was made from.
			writeSession(t, filepath.Join(project, "s2.jsonl"), first, assistant("c1", older, 4))
			outside := filepath.Join(t.TempDir(), "outside.jsonl")
			writeSession(t, outside, assistant("z1", recent, 7777))
			if err := os.Symlink(outside, filepath.Join(project, "link.jsonl")); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, dir)

			snap := probe(t, "", map[string]string{"PI_CODING_AGENT_DIR": dir})
			if snap.Mode != ap.QuotaModeLocalUsage || snap.Status != ap.QuotaStatusAvailable || snap.Truncated || !snap.SampledAt.Equal(recent) || len(snap.Windows) != 2 {
				t.Fatalf("snapshot = %+v", snap)
			}
			w5, w7 := snap.Windows[0], snap.Windows[1]
			if w5.WindowMinutes != 300 || *w5.InputTokens != 1030 || *w5.OutputTokens != 20 || *w5.CacheReadTokens != 200 || *w5.CacheWriteTokens != 10 || *w5.Turns != 2 {
				t.Fatalf("5h input=%d turns=%d", *w5.InputTokens, *w5.Turns)
			}
			if w7.WindowMinutes != 10080 || *w7.InputTokens != 1234 || *w7.Turns != 4 || *w7.Sessions != 2 {
				t.Fatalf("7d input=%d turns=%d sessions=%d", *w7.InputTokens, *w7.Turns, *w7.Sessions)
			}
		})
	}
}

func TestProbeQuotaWithoutData(t *testing.T) {
	if snap := probe(t, t.TempDir(), nil); snap.Status != ap.QuotaStatusUnavailable || len(snap.Windows) != 0 {
		t.Fatalf("snapshot = %+v", snap)
	}
}
