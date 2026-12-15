package handoff

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"

	snapcompact "github.com/mzdluo123/snapcompact-go"
	"github.com/rainchan/webmux/internal/historyprojection"
	"github.com/rainchan/webmux/internal/historysource"
	"github.com/rainchan/webmux/internal/hybrid"
)

func (s *Service) archiveModel(in Request) (string, error) {
	if in.TargetSessionID == "" {
		return in.AgentConfig["model"], nil
	}
	record, err := s.options.Hybrid.Record(in.TargetSessionID)
	if err != nil {
		return "", err
	}
	return record.Config["model"], nil
}

func (s *Service) prepareArchive(ctx context.Context, in Request, doc historysource.Document, header, snapshotID string, p *Preview) error {
	model, err := s.archiveModel(in)
	if err != nil {
		return err
	}
	p.Text = handoffPrompt(header, snapshotID, in.UserText, nil)
	p.Budget.Used = historyprojection.ArchiveTextTokens(handoffPrompt(header, snapshotID, "", nil))
	tokens := p.Budget.History - p.Budget.Used
	if tokens <= 0 {
		p.Budget.OverBudget = true
		return nil
	}
	projected, err := s.options.HistoryProjection.ProjectDocument(ctx, doc, "", s.options.HistoryProjection.Config(), false)
	if err != nil {
		return err
	}
	projection := projected.Projection
	p.OmittedCount = len(projection.Omissions)
	if len(projection.Segments) == 0 {
		return nil
	}
	// Reserve token budget for the image path guide before rasterizing pages.
	estimatedPaths := make([]string, in.MaxPages)
	for i := range estimatedPaths {
		estimatedPaths[i] = fmt.Sprintf("/tmp/webmux-artifacts-user-00000000/session0/handoff/page-%02d-000000000000.png", i+1)
	}
	guideTokens := historyprojection.ArchiveTextTokens(handoffPrompt(header, snapshotID, "", estimatedPaths))
	tokens = p.Budget.History - guideTokens
	if tokens <= 0 {
		p.Budget.Used = guideTokens
		p.Budget.OverBudget = true
		return nil
	}
	// Snapcompact uses zero for the default text budget. A one-byte budget
	// leaves only this record terminator outside the rasterized pages.
	last := &projection.Segments[len(projection.Segments)-1]
	last.Text += "\n"
	renderer, err := imageArchiveRenderer()
	if err != nil {
		return err
	}
	archive, err := renderer.Compact(ctx, projection, snapcompact.ArchiveConfig{
		Model: model, MaxPages: in.MaxPages, MaxImageTokens: tokens, MaxTextBytes: 1,
		MaxImageBytes: hybrid.MaxPromptAttachmentBytes,
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch {
	case errors.Is(err, snapcompact.ErrMissingGlyph):
		p.BlockedReason = "历史包含图片字体无法显示的字符"
		return nil
	case err != nil:
		p.BlockedReason = "历史图片渲染失败或超过资源限制"
		return nil
	case archive.TextHead != "" || archive.TextTail != "\n":
		p.BlockedReason = "历史正文未完整转为图片"
		return nil
	}
	applyArchive(archive, p)
	if len(p.Pages) == 0 {
		p.BlockedReason = "当前预算无法容纳历史图片"
		return nil
	}
	placeholders := make([]string, len(p.Pages))
	for i, page := range p.Pages {
		placeholders[i] = fmt.Sprintf("<temp:%s>", handoffImageFileName(page))
		if page.Bytes > int(hybrid.MaxAttachmentBytes) {
			p.BlockedReason = "历史图片超过大小限制，请减少图片页数后重新预览"
		}
	}
	if p.ImageBudget.Bytes > int(hybrid.MaxPromptAttachmentBytes) {
		p.BlockedReason = "历史图片超过大小限制，请减少图片页数后重新预览"
	}
	p.Text = handoffPrompt(header, snapshotID, in.UserText, placeholders)
	p.Budget.Used = historyprojection.ArchiveTextTokens(handoffPrompt(header, snapshotID, "", placeholders)) + archive.ImageTokens
	return ctx.Err()
}

var imageArchiveRenderer = sync.OnceValues(snapcompact.NewArchiveRenderer)

func applyArchive(archive snapcompact.Archive, p *Preview) {
	selected := make(map[string]bool)
	for _, page := range archive.Render.Pages {
		for _, r := range page.Ranges {
			selected[r.SourceID] = true
		}
		sum := sha256.Sum256(page.PNG)
		p.Pages = append(p.Pages, ImagePage{
			Index: page.Index, MimeType: "image/png", Data: base64.StdEncoding.EncodeToString(page.PNG),
			SHA256: hex.EncodeToString(sum[:]), Width: page.Width, Height: page.Height, Bytes: len(page.PNG),
		})
		p.ImageBudget.Bytes += len(page.PNG)
	}
	p.SelectedCount = len(selected)
	p.OmittedCount += len(archive.Omitted)
	p.ImageBudget.ProjectedRunes = archive.SourceRunes - 1
	p.ImageBudget.RetainedRunes = archive.RetainedRunes - 1
	p.ImageBudget.Pages = len(p.Pages)
	p.ImageBudget.EstimatedTokens = archive.ImageTokens
	p.ImageBudget.TokenEstimateKnown = archive.TokenEstimateKnown
	p.ImageBudget.TokenBasis = archive.TokenBasis
	p.ImageBudget.Shape = archive.Shape
	p.HistoryText = archive.HistoryText
}
