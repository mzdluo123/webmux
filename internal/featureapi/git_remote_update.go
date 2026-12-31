package featureapi

import (
	"context"
	"net/http"

	"github.com/rainchan/webmux/internal/contract"
	wire "github.com/rainchan/webmux/internal/featurewire"
	"github.com/rainchan/webmux/internal/transport"
	"github.com/rainchan/webmux/internal/workspace"
)

// gitRemoteUpdateRoutes serves the two updates that discard commits at a
// remote. Like a push they go on when the client leaves, and a refusal by the
// remote answers 200 with its outcome.
func (s *Server) gitRemoteUpdateRoutes(mux transport.Registrar) {
	const base = "POST /api/repositories/{id}/git"

	serveGitPost(mux, base+"/force-push-preview", gitReadTimeout, func(ctx context.Context, r *http.Request, req contract.GitForcePushPreviewRequest) (contract.GitForcePushPreview, error) {
		preview, err := s.Workspace.PreviewForcePush(ctx, r.PathValue("id"), req.Branch)
		return wire.GitForcePushPreview(preview, s.sessionSnapshot), err
	})

	serveGitPost(mux, base+"/force-push", gitDivergenceTimeout, func(ctx context.Context, r *http.Request, req contract.GitForcePushRequest) (contract.GitRemoteUpdateResult, error) {
		res, err := s.Workspace.ForcePush(ctx, workspace.ForcePushRequest{
			RepositoryID:        r.PathValue("id"),
			WorktreeID:          req.WorktreeID,
			ConfirmationID:      req.ConfirmationID,
			ClientRequestID:     req.ClientRequestID,
			AcknowledgeReplaced: req.AcknowledgeReplaced,
			AcknowledgeUnknown:  req.AcknowledgeUnknown,
			AcknowledgeSessions: req.AcknowledgeSessions,
			BranchName:          req.BranchName,
		})
		return wire.GitRemoteUpdateResult(res), err
	})

	serveGitPost(mux, base+"/remote-branch-delete-preview", gitReadTimeout, func(ctx context.Context, r *http.Request, req contract.GitRemoteBranchDeletePreviewRequest) (contract.GitRemoteBranchDeletePreview, error) {
		preview, err := s.Workspace.PreviewRemoteBranchDelete(ctx, r.PathValue("id"), req.TrackingRef)
		return wire.GitRemoteBranchDeletePreview(preview, s.sessionSnapshot), err
	})

	serveGitPost(mux, base+"/remote-branch-delete", gitDivergenceTimeout, func(ctx context.Context, r *http.Request, req contract.GitRemoteBranchDeleteRequest) (contract.GitRemoteUpdateResult, error) {
		res, err := s.Workspace.DeleteRemoteBranch(ctx, workspace.RemoteBranchDeleteRequest{
			RepositoryID:        r.PathValue("id"),
			WorktreeID:          req.WorktreeID,
			ConfirmationID:      req.ConfirmationID,
			ClientRequestID:     req.ClientRequestID,
			AcknowledgeDelete:   req.AcknowledgeDelete,
			AcknowledgeUnmerged: req.AcknowledgeUnmerged,
			AcknowledgeSessions: req.AcknowledgeSessions,
		})
		return wire.GitRemoteUpdateResult(res), err
	})
}
