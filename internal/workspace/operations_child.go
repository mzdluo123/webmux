package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/runtime"
)

const gitChildPollInterval = 500 * time.Millisecond

// gitChild identifies the last Git process an operation started. Git runs in
// its own process group and systemd stops only the server (KillMode=process),
// so a commit waiting for a hook can outlive the server and still land.
type gitChild struct {
	PID int `json:"pid"`
	// Start tells the process apart from a later one that reuses its PID.
	// Empty means the process had already exited when it was looked up.
	Start string `json:"start"`
}

// running is true unless the process has certainly exited.
func (c gitChild) running() bool {
	if c.Start == "" {
		return false
	}
	start, err := runtime.ProcessStart(c.PID)
	if err != nil {
		return !errors.Is(err, runtime.ErrNoProcess)
	}
	return start == c.Start
}

type gitChildKey struct{}

type gitChildTracker struct {
	service *Service
	opID    string
}

// trackGitChild makes Git writes run with the returned context record their
// process in the ledger entry of opID.
func (s *Service) trackGitChild(ctx context.Context, opID string) context.Context {
	return context.WithValue(ctx, gitChildKey{}, &gitChildTracker{service: s, opID: opID})
}

// untrackedGit is ctx for helper reads made on behalf of a tracked write.
func untrackedGit(ctx context.Context) context.Context {
	return context.WithValue(ctx, gitChildKey{}, (*gitChildTracker)(nil))
}

func gitChildTrackerFrom(ctx context.Context) *gitChildTracker {
	tracker, _ := ctx.Value(gitChildKey{}).(*gitChildTracker)
	return tracker
}

// forget drops the previous step's process before the next one starts, so
// that a restart in between never takes the finished step for the last one.
func (t *gitChildTracker) forget() {
	if t == nil {
		return
	}
	if op, ok := t.service.operationByID(t.opID); ok && op.GitChild != nil {
		t.save(nil)
	}
}

func (t *gitChildTracker) remember(pid int) {
	if t == nil {
		return
	}
	start, err := runtime.ProcessStart(pid)
	if err != nil && !errors.Is(err, runtime.ErrNoProcess) {
		slog.Warn("failed to identify git process", "operation", t.opID, "pid", pid, "err", err)
		return
	}
	t.save(&gitChild{PID: pid, Start: start})
}

func (t *gitChildTracker) save(child *gitChild) {
	if err := t.service.updateOperationProgress(t.opID, func(op *GitOperation) { op.GitChild = child }); err != nil {
		slog.Warn("failed to record git process", "operation", t.opID, "err", err)
	}
}

// operationIDFromReflogTag returns the operation ID that ends every
// "webmux-<action>:<operationId>" reflog tag.
func operationIDFromReflogTag(tag string) string {
	return tag[strings.LastIndexByte(tag, ':')+1:]
}

func (s *Service) operationByID(id string) (GitOperation, bool) {
	s.opsMu.Lock()
	defer s.opsMu.Unlock()
	for i := len(s.operations) - 1; i >= 0; i-- {
		if s.operations[i].ID == id {
			return cloneGitOperation(s.operations[i]), true
		}
	}
	return GitOperation{}, false
}

// survivingGit describes a Git command that outlived a restart and still works
// in the worktree. The locks of this process do not cover it.
func (s *Service) survivingGit(worktreePath string) *Issue {
	var children []gitChild
	s.opsMu.Lock()
	for i := range s.operations {
		op := &s.operations[i]
		if op.GitChild != nil && op.Preview.WorktreePath == worktreePath && !isTerminalOpStatus(op.Status) {
			children = append(children, *op.GitChild)
		}
	}
	s.opsMu.Unlock()
	for _, child := range children {
		if child.running() {
			return &Issue{Code: "git_running", Message: fmt.Sprintf("服务重启前的 Git 命令（PID %d）仍在此工作树中运行，请等它结束后再操作", child.PID)}
		}
	}
	return nil
}

func gitChildRunningSummary(child gitChild) string {
	return fmt.Sprintf("服务已重启，原 Git 命令（PID %d）仍在运行，可能在等待钩子；命令结束后自动核对结果", child.PID)
}

// settleWhenGitExits reconciles opID once its surviving Git process has
// exited. It only waits: the process keeps running and nothing is retried.
func (s *Service) settleWhenGitExits(opID string, child gitChild) {
	s.swrWG.Add(1)
	go func() {
		defer s.swrWG.Done()
		ticker := time.NewTicker(gitChildPollInterval)
		defer ticker.Stop()
		for child.running() {
			select {
			case <-s.swrCtx.Done():
				return
			case <-ticker.C:
			}
		}
		s.settleOperation(s.swrCtx, opID)
	}()
}

func (s *Service) settleOperation(ctx context.Context, opID string) {
	op, ok := s.operationByID(opID)
	if !ok || isTerminalOpStatus(op.Status) {
		return
	}
	r, err := s.repository(op.RepositoryID)
	if err == nil {
		if acquire(ctx, r) != nil {
			return
		}
		defer release(r)
	}
	if path := op.Preview.WorktreePath; path != "" {
		if s.acquireWorktreeWrite(ctx, path) != nil {
			return
		}
		defer s.releaseWorktreeWrite(path)
	}
	s.reconcileSingleOperation(&op, r, time.Now().UTC())
	s.finalizeOperationInLedger(opID, func(operations []GitOperation, i int) {
		operations[i] = op
		settleRebasePlanEntry(operations, op)
	})
	if r != nil {
		r.markSnapshotDirty()
	}
	s.notifyWorkspaces()
}

// commitDraftEditedSince reports whether the worktree's draft was saved after
// t: text written while an earlier commit was still settling is not its message.
func (s *Service) commitDraftEditedSince(repositoryID, worktreeID string, t time.Time) bool {
	s.collabMu.Lock()
	defer s.collabMu.Unlock()
	for i := range s.collabDrafts {
		draft := &s.collabDrafts[i]
		if draft.RepositoryID == repositoryID && draft.WorktreeID == worktreeID {
			return draft.UpdatedAt.After(t)
		}
	}
	return false
}
