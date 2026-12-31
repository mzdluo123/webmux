package featureapi

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"

	"github.com/rainchan/webmux/internal/contract"
	wire "github.com/rainchan/webmux/internal/featurewire"
	"github.com/rainchan/webmux/internal/transport"
	"github.com/rainchan/webmux/internal/workspace"
)

const (
	// A selection lists up to workspace.MaxPatchFiles identities and a
	// changelist update up to workspace.MaxChangelistPaths paths.
	gitSelectionBodyLimit   = 512 << 10
	gitChangelistsBodyLimit = 2 << 20
)

// gitPatchBodyLimit fits the largest patch in base64 plus its envelope.
var gitPatchBodyLimit = int64(base64.StdEncoding.EncodedLen(workspace.MaxPatchBytes)) + 1024

var errGitPatchBody = errors.New("请求内容过大或格式无效")

// serveGitBody answers a JSON request whose body may exceed the common limit.
func serveGitBody[Req, Res any](mux transport.Registrar, pattern string, limit int64, fn func(context.Context, *http.Request, Req) (Res, error)) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var req Req
		if !decodeStrict(w, r, &req, limit, errGitPatchBody) {
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), gitCommitTimeout)
		defer cancel()
		value, err := fn(ctx, r, req)
		if err != nil {
			gitFailure(w, err)
			return
		}
		reply(w, http.StatusOK, value)
	})
}

func (s *Server) gitPatchRoutes(mux transport.Registrar) {
	const (
		shelves  = " /api/repositories/{id}/git/shelves"
		worktree = " /api/repositories/{id}/worktrees/{worktreeId}/git"
	)

	serveGit(mux, "GET"+shelves, func(ctx context.Context, r *http.Request) (contract.GitShelfList, error) {
		v, err := s.Workspace.ListShelves(ctx, r.PathValue("id"))
		return wire.GitShelfList(v), err
	})
	serveGit(mux, "GET"+shelves+"/{shelfId}", func(ctx context.Context, r *http.Request) (contract.GitShelfDetail, error) {
		v, err := s.Workspace.GetShelf(ctx, r.PathValue("id"), r.PathValue("shelfId"))
		return wire.GitShelfDetail(v), err
	})
	serveGit(mux, "GET"+shelves+"/{shelfId}/patch", func(ctx context.Context, r *http.Request) (contract.GitPatchExport, error) {
		v, err := s.Workspace.ExportShelf(ctx, r.PathValue("id"), r.PathValue("shelfId"))
		return wire.GitPatchExport(v), err
	})
	serveGitBody(mux, "POST"+shelves+"/{shelfId}/delete", 4<<10, func(ctx context.Context, r *http.Request, req contract.GitShelfDeleteRequest) (contract.GitShelfDeleteResult, error) {
		v, err := s.Workspace.DeleteShelf(ctx, workspace.ShelfDeleteRequest{
			RepositoryID: r.PathValue("id"), ShelfID: r.PathValue("shelfId"),
			PatchSHA256: req.PatchSHA256, ClientRequestID: req.ClientRequestID,
		})
		return contract.GitShelfDeleteResult(v), err
	})

	serveGitBody(mux, "POST"+worktree+"/patch-export", gitSelectionBodyLimit, func(ctx context.Context, r *http.Request, req contract.GitChangeSelection) (contract.GitPatchExport, error) {
		v, err := s.Workspace.ExportPatch(ctx, r.PathValue("id"), r.PathValue("worktreeId"), wire.GitChangeSelection(req))
		return wire.GitPatchExport(v), err
	})
	preview := func(v workspace.PatchPreview, err error) (contract.GitPatchPreview, error) {
		return wire.GitPatchPreview(v, s.sessionSnapshot), err
	}
	serveGitBody(mux, "POST"+worktree+"/shelf-preview", gitSelectionBodyLimit, func(ctx context.Context, r *http.Request, req contract.GitChangeSelection) (contract.GitPatchPreview, error) {
		return preview(s.Workspace.PreviewShelfCreate(ctx, r.PathValue("id"), r.PathValue("worktreeId"), wire.GitChangeSelection(req)))
	})
	serveGitBody(mux, "POST"+worktree+"/shelf-apply-preview", 4<<10, func(ctx context.Context, r *http.Request, req contract.GitShelfApplyPreviewRequest) (contract.GitPatchPreview, error) {
		return preview(s.Workspace.PreviewShelfApply(ctx, r.PathValue("id"), r.PathValue("worktreeId"), req.ShelfID))
	})
	serveGitBody(mux, "POST"+worktree+"/patch-preview", gitPatchBodyLimit, func(ctx context.Context, r *http.Request, req contract.GitPatchPreviewRequest) (contract.GitPatchPreview, error) {
		patch, err := base64.StdEncoding.DecodeString(req.PatchBase64)
		if err != nil {
			return contract.GitPatchPreview{}, &badRequest{err: errGitPatchBody}
		}
		return preview(s.Workspace.PreviewPatchApply(ctx, r.PathValue("id"), r.PathValue("worktreeId"), patch, req.UpdateIndex))
	})
	for path, execute := range map[string]func(context.Context, workspace.PatchWriteRequest) (workspace.PatchWriteResult, error){
		"/shelf":       s.Workspace.ExecuteShelfCreate,
		"/shelf-apply": s.Workspace.ExecuteShelfApply,
		"/patch-apply": s.Workspace.ExecutePatchApply,
	} {
		serveGitBody(mux, "POST"+worktree+path, 4<<10, func(ctx context.Context, r *http.Request, req contract.GitPatchWriteRequest) (contract.GitPatchWriteResult, error) {
			v, err := execute(ctx, wire.GitPatchWriteRequest(r.PathValue("id"), r.PathValue("worktreeId"), req))
			return wire.GitPatchWriteResult(v), err
		})
	}

	serveGit(mux, "GET"+worktree+"/changelists", func(ctx context.Context, r *http.Request) (contract.GitChangelists, error) {
		v, err := s.Workspace.GetChangelists(ctx, r.PathValue("id"), r.PathValue("worktreeId"))
		return wire.GitChangelists(v), err
	})
	serveGitBody(mux, "PUT"+worktree+"/changelists", gitChangelistsBodyLimit, func(ctx context.Context, r *http.Request, req contract.GitChangelistsRequest) (contract.GitChangelists, error) {
		v, err := s.Workspace.UpdateChangelists(ctx, r.PathValue("id"), r.PathValue("worktreeId"), req.BaseRevision, wire.GitChangelistInputs(req.Lists))
		return wire.GitChangelists(v), err
	})
}
