package handoff

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rainchan/webmux/internal/historysource"
	"github.com/rainchan/webmux/internal/hybrid"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/sessioncreate"
)

func useLongImageHistory(b *testBackend) {
	b.body = "early constraint\n" + strings.Repeat("archive_line(x <= 7); ", 950) +
		"MIDDLE_ONLY_SENTINEL " + strings.Repeat("second_half(x != 9); ", 950) + "\nlatest correction\n  code()"
	target := b.records["target"]
	target.Config = map[string]string{"model": "openai-codex/gpt-6-astra"}
	b.records["target"] = target
}

func extractPromptPaths(text string) []string {
	var paths []string
	for _, line := range strings.Split(text, "\n") {
		if idx := strings.Index(line, ". "); idx > 0 {
			candidate := strings.TrimSpace(line[idx+2:])
			if strings.HasSuffix(candidate, ".png") && filepath.IsAbs(candidate) {
				paths = append(paths, candidate)
			}
		}
	}
	return paths
}

func TestDefaultImagePreviewSendsFrozenImagePaths(t *testing.T) {
	s, b := newTestService(t)
	useLongImageHistory(b)
	task := "当前任务\n\tkeep  spacing\n"
	p, err := s.Preview(context.Background(), "source", Request{TargetSessionID: "target", UserText: task})
	if err != nil {
		t.Fatal(err)
	}
	if p.Format != "image" || p.Request.Format != "image" || p.Capability != "supported" || p.BlockedReason != "" || len(p.Pages) == 0 || p.ImageBudget.MaxPages != maxImagePages {
		t.Fatalf("preview format=%s capability=%s blocked=%q pages=%d budget=%+v", p.Format, p.Capability, p.BlockedReason, len(p.Pages), p.ImageBudget)
	}
	if strings.Contains(p.Text, "early constraint") || strings.Contains(p.Text, "latest correction") || strings.Contains(p.Text, "MIDDLE_ONLY_SENTINEL") || !strings.Contains(p.HistoryText, "MIDDLE_ONLY_SENTINEL") || !strings.Contains(p.Text, "snapshotId="+p.SnapshotID) || !strings.Contains(p.Text, "Fallback:") || !strings.HasSuffix(p.Text, task) {
		t.Fatalf("text=%q history=%q", p.Text, p.HistoryText)
	}
	var total int
	for i, page := range p.Pages {
		data, err := base64.StdEncoding.DecodeString(page.Data)
		if err != nil {
			t.Fatal(err)
		}
		dimensions, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if page.Index != i || page.Bytes != len(data) || page.MimeType != "image/png" || page.SHA256 != hex.EncodeToString(sum[:]) || page.Width != dimensions.Width || page.Height != dimensions.Height {
			t.Fatalf("invalid page metadata at %d", i)
		}
		total += len(data)
	}
	if p.ImageBudget.Bytes != total || p.ImageBudget.Pages != len(p.Pages) {
		t.Fatalf("image budget %+v", p.ImageBudget)
	}
	original := p.Pages[0]
	p.Pages[0].Data = "caller mutation"
	frozen, err := s.Get(context.Background(), p.ID)
	if err != nil || frozen.Pages[0] != original {
		t.Fatalf("preview mutation changed frozen data: %v", err)
	}
	b.mu.Lock()
	b.body += "\n新增历史不会改变冻结图片"
	b.mu.Unlock()
	if _, err := s.Deliver(context.Background(), p.ID, p.OperationID); err != nil {
		t.Fatal(err)
	}
	if op := awaitOperation(t, s, p.OperationID); op.State != "succeeded" {
		t.Fatalf("operation %+v", op)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.images) != 0 {
		t.Fatalf("expected no inline ACP image blocks, got %d", len(b.images))
	}
	paths := extractPromptPaths(b.text)
	if len(paths) != len(frozen.Pages) {
		t.Fatalf("expected %d image paths in prompt, got %d: %q", len(frozen.Pages), len(paths), b.text)
	}
	if !strings.Contains(b.text, "read these PNG files in page order first") || !strings.Contains(b.text, "Fallback:") || !strings.Contains(b.text, "snapshotId="+frozen.SnapshotID) || !strings.HasSuffix(b.text, task) {
		t.Fatalf("unexpected prompt text: %q", b.text)
	}
	for i, path := range paths {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read saved page %d (%s): %v", i, path, err)
		}
		want, err := base64.StdEncoding.DecodeString(frozen.Pages[i].Data)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("saved page %d differs from frozen preview", i)
		}
	}
}

func TestImagePageBudgetReportsOmissions(t *testing.T) {
	s, b := newTestService(t)
	useLongImageHistory(b)
	for i := range 6 {
		b.history = append(b.history, historysource.Record{ID: fmt.Sprintf("record-%d", i), Role: "user", Kind: "structured", Text: fmt.Sprintf("start_marker_%d\n", i) + strings.Repeat("  code_line()\n", 800) + fmt.Sprintf("end_marker_%d\n", i)})
	}
	p, err := s.Preview(context.Background(), "source", Request{TargetSessionID: "target", MaxPages: 1})
	if err != nil {
		t.Fatal(err)
	}
	if p.BlockedReason != "" || len(p.Pages) != 1 || p.OmittedCount == 0 || strings.Contains(p.Text, "marker_") || !strings.Contains(p.HistoryText, "end_marker_5") || p.ImageBudget.RetainedRunes >= p.ImageBudget.ProjectedRunes {
		t.Fatalf("selection=%d omitted=%d pages=%d blocked=%q budget=%+v", p.SelectedCount, p.OmittedCount, len(p.Pages), p.BlockedReason, p.ImageBudget)
	}
}

func TestImageFailureBlocksTextFallback(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Service, *testBackend)
	}{
		{"missing-glyph", func(_ *Service, b *testBackend) {
			b.body = strings.Replace(b.body, "MIDDLE_ONLY_SENTINEL", strings.Repeat("\U0010ffff", 5000), 1)
		}},
		{"wire-limit", func(s *Service, _ *testBackend) { s.options.MaxPromptWireBytes = 128 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, b := newTestService(t)
			useLongImageHistory(b)
			tt.change(s, b)
			p, err := s.Preview(context.Background(), "source", Request{TargetSessionID: "target"})
			if err != nil {
				t.Fatal(err)
			}
			if p.BlockedReason == "" {
				t.Fatal("unsafe image preview was not blocked")
			}
			if _, err := s.Deliver(context.Background(), p.ID, p.OperationID); !errors.Is(err, ErrInvalid) {
				t.Fatalf("blocked delivery: %v", err)
			}
			if _, err := s.Preview(context.Background(), "source", Request{TargetSessionID: "target", Format: "text"}); !errors.Is(err, ErrInvalid) {
				t.Fatalf("text format accepted: %v", err)
			}
			if b.promptCalls != 0 {
				t.Fatal("blocked preview sent a prompt")
			}
		})
	}
}

func TestDeliverySucceedsWithoutACPImageCapability(t *testing.T) {
	s, b := newTestService(t)
	useLongImageHistory(b)
	b.image = false
	p, err := s.Preview(context.Background(), "source", Request{TargetSessionID: "target"})
	if err != nil || p.BlockedReason != "" || p.Capability != "supported" {
		t.Fatalf("preview capability=%q blocked=%q err=%v", p.Capability, p.BlockedReason, err)
	}
	if _, err := s.Deliver(context.Background(), p.ID, p.OperationID); err != nil {
		t.Fatal(err)
	}
	if op := awaitOperation(t, s, p.OperationID); op.State != "succeeded" {
		t.Fatalf("operation %+v", op)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.promptCalls != 1 || len(b.images) != 0 || len(extractPromptPaths(b.text)) != len(p.Pages) {
		t.Fatalf("calls=%d images=%d text=%q", b.promptCalls, len(b.images), b.text)
	}
}

func TestNewSessionDeliverySavesImagesToTargetFolder(t *testing.T) {
	for _, supported := range []bool{false, true} {
		t.Run(fmt.Sprint(supported), func(t *testing.T) {
			s, b := newTestService(t)
			useLongImageHistory(b)
			manager := session.NewManager(session.Options{})
			t.Cleanup(func() { manager.Shutdown(context.Background()) })
			created, err := manager.CreateShell(session.ShellInput{CreateInput: session.CreateInput{Cmd: []string{"test-agent"}, Cwd: t.TempDir()}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			id := created.Info().ID
			b.records[id] = hybrid.Record{ID: id, ConfigID: "config", Agent: "test", AgentSessionID: "new-native", State: hybrid.StateActive, Side: hybrid.SideACP}
			b.image = supported
			calls := 0
			s.options.Create = func(context.Context, sessioncreate.Input) (sessioncreate.Result, error) {
				calls++
				return sessioncreate.Result{Session: created}, nil
			}
			p, err := s.Preview(context.Background(), "source", Request{ConfigID: "config"})
			if err != nil || p.Capability != "supported" || p.BlockedReason != "" {
				t.Fatalf("capability=%q blocked=%q err=%v", p.Capability, p.BlockedReason, err)
			}
			if _, err := s.Deliver(context.Background(), p.ID, p.OperationID); err != nil {
				t.Fatal(err)
			}
			op := awaitOperation(t, s, p.OperationID)
			b.mu.Lock()
			defer b.mu.Unlock()
			paths := extractPromptPaths(b.text)
			if calls != 1 || op.TargetSessionID != id || op.State != "succeeded" || b.promptCalls != 1 || len(b.images) != 0 || len(paths) != len(p.Pages) {
				t.Fatalf("operation=%+v creates=%d prompts=%d paths=%d", op, calls, b.promptCalls, len(paths))
			}
			for _, path := range paths {
				if !strings.Contains(path, filepath.Join(id, "handoff")) {
					t.Fatalf("expected path under target session %q, got %q", id, path)
				}
			}
		})
	}
}

func TestImageTokensParticipateInHistoryBudget(t *testing.T) {
	s, b := newTestService(t)
	useLongImageHistory(b)
	s.options.TokenCap = 200
	p, err := s.Preview(context.Background(), "source", Request{TargetSessionID: "target", UserText: "preserve task"})
	if err != nil {
		t.Fatal(err)
	}
	if p.BlockedReason == "" || !strings.HasSuffix(p.Text, "preserve task") {
		t.Fatalf("budget=%+v blocked=%q", p.Budget, p.BlockedReason)
	}
	if _, err := s.Deliver(context.Background(), p.ID, p.OperationID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("over-budget archive accepted: %v", err)
	}
}

func TestShortArchiveSendsOnlyImagePathHistory(t *testing.T) {
	s, b := newTestService(t)
	b.body = "sentinel_short_history"
	p := previewTarget(t, s)
	if len(p.Pages) != 1 || strings.Contains(p.Text, b.body) || !strings.Contains(p.HistoryText, b.body) || p.ImageBudget.RetainedRunes != p.ImageBudget.ProjectedRunes {
		t.Fatalf("short history: pages=%d text=%q audit=%q", len(p.Pages), p.Text, p.HistoryText)
	}
	if _, err := s.Deliver(context.Background(), p.ID, p.OperationID); err != nil {
		t.Fatal(err)
	}
	if op := awaitOperation(t, s, p.OperationID); op.State != "succeeded" || len(b.images) != 0 || len(extractPromptPaths(b.text)) != 1 {
		t.Fatalf("short archive operation: %+v text=%q", op, b.text)
	}
}

func TestImageRequestValidation(t *testing.T) {
	s, _ := newTestService(t)
	for _, request := range []Request{{Format: "unknown"}, {MaxPages: -1}, {MaxPages: maxImagePages + 1}} {
		request.TargetSessionID = "target"
		if _, err := s.Preview(context.Background(), "source", request); !errors.Is(err, ErrInvalid) {
			t.Fatalf("request=%+v err=%v", request, err)
		}
	}
}
