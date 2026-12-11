package historyimport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/historysource"
)

func TestHashValueMatchesJSONMarshalAndEnforcesLimit(t *testing.T) {
	samples := []any{
		historysource.Document{
			Source:        historysource.Source{Agent: "codex", NativeID: "abc", Path: "/tmp/a.jsonl"},
			ParserVersion: "1",
			FormatVersion: "1",
			Fingerprint:   "fp",
			Cursor:        "c1",
			Records: []historysource.Record{
				{ID: "r1", Role: "user", Text: "hello <world> & 日本語\nline2"},
				{ID: "r2", Role: "assistant", Text: "ok"},
			},
		},
		map[string]any{"k": "v", "n": 42},
		"plain-string",
		0,
	}
	for _, sample := range samples {
		got, err := hashValue(sample)
		if err != nil {
			t.Fatalf("hashValue failed: %v", err)
		}
		raw, err := json.Marshal(sample)
		if err != nil {
			t.Fatalf("json.Marshal failed: %v", err)
		}
		sum := sha256.Sum256(raw)
		want := hex.EncodeToString(sum[:])
		if got != want {
			t.Fatalf("hashValue = %s, want %s", got, want)
		}
	}

	oversized := strings.Repeat("a", historysource.MaxBytes*2+1)
	if _, err := hashValue(oversized); !errors.Is(err, historysource.ErrLimit) {
		t.Fatalf("oversized error = %v, want ErrLimit", err)
	}
}
