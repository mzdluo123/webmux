package featureapi

import (
	"context"
	"net/http"
	"time"

	"github.com/rainchan/webmux/internal/contract"
	wire "github.com/rainchan/webmux/internal/featurewire"
	"github.com/rainchan/webmux/internal/transport"
	"github.com/rainchan/webmux/internal/workspace"
)

// serveGitPost serves one Git preview or write whose body is a Req.
func serveGitPost[Req, Res any](mux transport.Registrar, pattern string, timeout time.Duration, fn func(context.Context, *http.Request, Req) (Res, error)) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var req Req
		if !decode(w, r, &req) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		res, err := fn(ctx, r, req)
		if err != nil {
			gitFailure(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		reply(w, http.StatusOK, res)
	})
}

func (s *Server) gitResetRoutes(mux transport.Registrar) {
	const base = "POST /api/repositories/{id}/worktrees/{worktreeId}/git"

	serveGitPost(mux, base+"/undo-commit-preview", gitReadTimeout, func(ctx context.Context, r *http.Request, _ contract.GitUndoCommitPreviewRequest) (contract.GitResetPreview, error) {
		preview, err := s.Workspace.PreviewUndoCommit(ctx, workspace.UndoCommitPreviewRequest{
			RepositoryID: r.PathValue("id"),
			WorktreeID:   r.PathValue("worktreeId"),
		})
		return wire.GitResetPreview(preview, s.sessionSnapshot), err
	})

	serveGitPost(mux, base+"/undo-commit", gitDivergenceTimeout, func(ctx context.Context, r *http.Request, req contract.GitUndoCommitRequest) (contract.GitResetResult, error) {
		res, err := s.Workspace.ExecuteUndoCommit(ctx, workspace.ExecuteUndoCommitRequest{
			RepositoryID:        r.PathValue("id"),
			WorktreeID:          r.PathValue("worktreeId"),
			ConfirmationID:      req.ConfirmationID,
			ClientRequestID:     req.ClientRequestID,
			AcknowledgeSessions: req.AcknowledgeSessions,
			AcknowledgePushed:   req.AcknowledgePushed,
			DraftAction:         req.DraftAction,
		})
		return wire.GitResetResult(res), err
	})

	serveGitPost(mux, base+"/reset-preview", gitReadTimeout, func(ctx context.Context, r *http.Request, req contract.GitResetPreviewRequest) (contract.GitResetPreview, error) {
		preview, err := s.Workspace.PreviewReset(ctx, workspace.ResetPreviewRequest{
			RepositoryID: r.PathValue("id"),
			WorktreeID:   r.PathValue("worktreeId"),
			TargetOID:    req.TargetOID,
			Mode:         req.Mode,
		})
		return wire.GitResetPreview(preview, s.sessionSnapshot), err
	})

	serveGitPost(mux, base+"/reset", gitDivergenceTimeout, func(ctx context.Context, r *http.Request, req contract.GitResetRequest) (contract.GitResetResult, error) {
		res, err := s.Workspace.ExecuteReset(ctx, workspace.ExecuteResetRequest{
			RepositoryID:        r.PathValue("id"),
			WorktreeID:          r.PathValue("worktreeId"),
			ConfirmationID:      req.ConfirmationID,
			ClientRequestID:     req.ClientRequestID,
			AcknowledgeSessions: req.AcknowledgeSessions,
			AcknowledgePushed:   req.AcknowledgePushed,
			AcknowledgeHard:     req.AcknowledgeHard,
		})
		return wire.GitResetResult(res), err
	})

	serveGitPost(mux, base+"/rebase-plan-preview", gitReadTimeout, func(ctx context.Context, r *http.Request, req contract.GitRebasePlanPreviewRequest) (contract.GitRebasePlanPreview, error) {
		preview, err := s.Workspace.PreviewRebasePlan(ctx, workspace.RebasePlanPreviewRequest{
			RepositoryID: r.PathValue("id"),
			WorktreeID:   r.PathValue("worktreeId"),
			BaseOID:      req.BaseOID,
		})
		return wire.GitRebasePlanPreview(preview, s.sessionSnapshot), err
	})

	serveGitPost(mux, base+"/rebase-plan", gitDivergenceTimeout, func(ctx context.Context, r *http.Request, req contract.GitRebasePlanRequest) (contract.GitDivergenceResult, error) {
		res, err := s.Workspace.ExecuteRebasePlan(ctx, workspace.ExecuteRebasePlanRequest{
			RepositoryID:        r.PathValue("id"),
			WorktreeID:          r.PathValue("worktreeId"),
			ConfirmationID:      req.ConfirmationID,
			ClientRequestID:     req.ClientRequestID,
			Steps:               wire.GitRebasePlanSteps(req.Steps),
			AcknowledgeSessions: req.AcknowledgeSessions,
			AcknowledgePushed:   req.AcknowledgePushed,
		})
		return wire.GitDivergenceResult(res), err
	})
}
