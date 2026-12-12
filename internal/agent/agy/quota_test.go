package agy

import (
	"context"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	ap "github.com/rainchan/webmux/internal/agentprofile"
	_ "modernc.org/sqlite"
)

func pbVarint(field int, val uint64) []byte {
	var b []byte
	b = binary.AppendUvarint(b, uint64(field<<3))
	b = binary.AppendUvarint(b, val)
	return b
}

func pbBytes(field int, payload []byte) []byte {
	var b []byte
	b = binary.AppendUvarint(b, uint64(field<<3|2))
	b = binary.AppendUvarint(b, uint64(len(payload)))
	b = append(b, payload...)
	return b
}

func pbMetadata(ts time.Time, inTok, outTok, cacheRead uint64, respID string) []byte {
	tsMsg := pbVarint(1, uint64(ts.Unix()))
	usage := append([]byte{}, pbVarint(2, inTok)...)
	usage = append(usage, pbVarint(3, outTok)...)
	usage = append(usage, pbVarint(5, cacheRead)...)
	if respID != "" {
		usage = append(usage, pbBytes(11, []byte(respID))...)
	}
	out := pbBytes(8, tsMsg)
	out = append(out, pbBytes(9, usage)...)
	return out
}

func TestProbeQuotaReadsSQLiteMetadataAndWALModTime(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	home := t.TempDir()
	convDir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
	if err := os.MkdirAll(convDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(convDir, "conv1.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER, metadata BLOB);`); err != nil {
		t.Fatal(err)
	}
	m5 := pbMetadata(now.Add(-time.Hour), 4000, 300, 1200, "resp-1")
	m5b := pbMetadata(now.Add(-30*time.Minute), 1000, 50, 500, "resp-3")
	m7 := pbMetadata(now.Add(-48*time.Hour), 2000, 150, 0, "resp-2")
	mOld := pbMetadata(now.Add(-10*24*time.Hour), 9999, 9999, 0, "resp-old")
	for i, blob := range [][]byte{m5, m5b, m7, mOld} {
		if _, err := db.Exec(`INSERT INTO steps(idx, step_type, metadata) VALUES (?, 15, ?)`, i, blob); err != nil {
			t.Fatal(err)
		}
	}
	// Make main .db look older than 7d while -wal has recent mtime.
	stale := now.Add(-10 * 24 * time.Hour)
	_ = os.Chtimes(dbPath, stale, stale)
	_ = os.Chtimes(dbPath+"-wal", now, now)

	probe := Agent.(ap.QuotaProbe)
	snap := probe.ProbeQuota(context.Background(), ap.QuotaEnv{
		UserHome: home,
		Now:      func() time.Time { return now },
	})
	if snap.Mode != ap.QuotaModeLocalUsage || snap.Status != ap.QuotaStatusAvailable || len(snap.Windows) != 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	w5, w7 := snap.Windows[0], snap.Windows[1]
	if *w5.InputTokens != 5000 || *w5.OutputTokens != 350 || *w5.CacheReadTokens != 1700 || *w5.Turns != 2 || *w5.Sessions != 1 {
		t.Fatalf("5h window = %+v", w5)
	}
	if *w7.InputTokens != 7000 || *w7.OutputTokens != 500 || *w7.Turns != 3 || *w7.Sessions != 1 {
		t.Fatalf("7d window = %+v", w7)
	}
}
