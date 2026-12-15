package handoff

import (
	"context"
	"fmt"
	"strings"

	"github.com/rainchan/webmux/internal/historysource"
	"github.com/rainchan/webmux/internal/hybrid"
)

func handoffImageFileName(page ImagePage) string {
	prefix := page.SHA256
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	if prefix == "" {
		return fmt.Sprintf("page-%02d.png", page.Index+1)
	}
	return fmt.Sprintf("page-%02d-%s.png", page.Index+1, prefix)
}

func handoffPrompt(header, snapshotID, userText string, imagePaths []string) string {
	var b strings.Builder
	b.WriteString(header)
	if len(imagePaths) > 0 {
		b.WriteString("History image files (read these PNG files in page order first using your image/file reading tool for higher information density; a black cell marks a newline):\n")
		for i, path := range imagePaths {
			fmt.Fprintf(&b, "%d. %s\n", i+1, path)
		}
		fmt.Fprintf(&b, "Fallback: only if you cannot read the image files, or need exact code indentation, full tool output, or omitted history, call thread_read with view=activity snapshotId=%s.\n", snapshotID)
	} else {
		fmt.Fprintf(&b, "Fallback: call thread_read with view=activity snapshotId=%s if you need frozen source history.\n", snapshotID)
	}
	b.WriteString("\n当前用户任务：\n")
	b.WriteString(userText)
	return b.String()
}

func (s *Service) preparePreview(ctx context.Context, in Request, doc historysource.Document, header, snapshotID string, budget Budget) (*Preview, error) {
	p := &Preview{
		Format:      in.Format,
		Capability:  "supported",
		SnapshotID:  snapshotID,
		UserText:    in.UserText,
		Budget:      budget,
		header:      header,
		Pages:       []ImagePage{},
		ImageBudget: ImageBudget{MaxPages: in.MaxPages, MaxBytes: int(hybrid.MaxPromptAttachmentBytes), MaxRequestBytes: int(min(s.options.MaxPromptWireBytes, hybrid.MaxPromptWireBytes))},
	}
	if err := s.prepareArchive(ctx, in, doc, header, snapshotID, p); err != nil {
		return nil, err
	}
	if err := hybrid.ValidatePromptText(p.Text, 0); err != nil || int64(len(p.Text)) > s.options.MaxPromptBytes || jsonBytes(p.Text) > s.options.MaxPromptWireBytes {
		p.BlockedReason = "交接文本超过提示长度限制，请缩短任务后重新预览"
	}
	p.Budget.OverBudget = p.Budget.OverBudget || p.Budget.Used > p.Budget.History
	if p.Budget.OverBudget {
		p.BlockedReason = "交接内容超过目标上下文预算，请调整后重新预览"
	}
	return p, nil
}
