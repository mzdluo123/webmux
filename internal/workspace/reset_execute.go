package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type resetRequest struct {
	kind                string
	purpose             purpose
	repositoryID        string
	worktreeID          string
	confirmationID      string
	clientRequestID     string
	acknowledgeSessions bool
	acknowledgePushed   bool
	acknowledgeHard     bool
	draftAction         string
}

// ExecuteUndoCommit moves the branch to its previous commit, keeps the index
// and the working tree, and hands the commit message back as a draft.
func (s *Service) ExecuteUndoCommit(ctx context.Context, req ExecuteUndoCommitRequest) (ResetResult, error) {
	switch req.DraftAction {
	case "", DraftActionKeep, DraftActionReplace, DraftActionMerge:
	default:
		return ResetResult{}, problemf(ErrInvalid, "草稿处理方式必须为 keep、replace 或 merge")
	}
	return s.executeReset(ctx, resetRequest{
		kind: GitOpUndoCommit, purpose: purposeUndoCommit,
		repositoryID: req.RepositoryID, worktreeID: req.WorktreeID,
		confirmationID: req.ConfirmationID, clientRequestID: req.ClientRequestID,
		acknowledgeSessions: req.AcknowledgeSessions, acknowledgePushed: req.AcknowledgePushed,
		draftAction: req.DraftAction,
	})
}

// ExecuteReset moves the branch to the previewed target.
func (s *Service) ExecuteReset(ctx context.Context, req ExecuteResetRequest) (ResetResult, error) {
	return s.executeReset(ctx, resetRequest{
		kind: GitOpReset, purpose: purposeReset,
		repositoryID: req.RepositoryID, worktreeID: req.WorktreeID,
		confirmationID: req.ConfirmationID, clientRequestID: req.ClientRequestID,
		acknowledgeSessions: req.AcknowledgeSessions, acknowledgePushed: req.AcknowledgePushed,
		acknowledgeHard: req.AcknowledgeHard,
	})
}

func (s *Service) executeReset(ctx context.Context, req resetRequest) (ResetResult, error) {
	reqHash := hashOperationRequest(
		req.kind, req.repositoryID, req.worktreeID, req.confirmationID,
		fmtBool(req.acknowledgeSessions), fmtBool(req.acknowledgePushed), fmtBool(req.acknowledgeHard), req.draftAction,
	)
	return runIdempotentOperation(
		ctx, s, req.repositoryID, req.clientRequestID, req.kind, reqHash,
		func(op GitOperation) (ResetResult, error) {
			return s.replayResetOperation(ctx, req.repositoryID, req.worktreeID, op)
		},
		func(opID string) (ResetResult, error) {
			return s.executeResetOnce(ctx, req, opID, reqHash)
		},
	)
}

func (s *Service) executeResetOnce(ctx context.Context, req resetRequest, opID, reqHash string) (ResetResult, error) {
	if req.confirmationID == "" {
		return ResetResult{}, problemf(ErrInvalid, "缺少预览确认凭证")
	}
	c, ok := s.takeConfirmation(req.confirmationID, req.purpose, req.repositoryID, req.worktreeID)
	if !ok || c.reset == nil {
		return ResetResult{}, problemf(ErrStale, "操作预览确认已过期或失效，请重新预览")
	}
	loc, err := s.locateEditableWorktree(ctx, req.repositoryID, req.worktreeID)
	if err != nil {
		return ResetResult{}, err
	}
	r, err := s.repository(req.repositoryID)
	if err != nil {
		return ResetResult{}, err
	}
	checkCtx, checkCancel := context.WithTimeout(ctx, writeTimeout)
	defer checkCancel()
	if err := acquire(checkCtx, r); err != nil {
		return ResetResult{}, err
	}
	defer release(r)
	if err := s.acquireWorktreeWrite(checkCtx, loc.Path); err != nil {
		return ResetResult{}, err
	}
	defer s.releaseWorktreeWrite(loc.Path)

	state, err := s.buildResetState(checkCtx, r, loc, c.reset.kind, c.reset.mode, c.reset.targetOID)
	if err != nil {
		return ResetResult{}, err
	}
	if err := verifyResetConfirmation(c.reset, &state, req); err != nil {
		return ResetResult{}, err
	}
	draft, err := planUndoDraft(state.draft, req.draftAction)
	if err != nil {
		return ResetResult{}, err
	}

	// From here on a disconnected client must not leave the work half done.
	execCtx, execCancel := context.WithTimeout(context.WithoutCancel(ctx), divergenceTimeout)
	defer execCancel()
	startedAt := time.Now().UTC()
	saved, err := s.saveResetRecovery(execCtx, loc, opID, &state)
	if err != nil {
		return ResetResult{}, err
	}
	if err := s.recordOperationStart(GitOperation{
		ID: opID, RepositoryID: req.repositoryID, WorktreeID: req.worktreeID,
		ClientRequestID: req.clientRequestID, RequestHash: reqHash,
		Kind: req.kind, Status: GitOpRunning, ConfirmationID: req.confirmationID, StartedAt: startedAt,
		Summary:     state.summary("正在"),
		RecoveryOID: state.headOID, RecoveryRef: saved.ref,
		SnapshotOID: saved.snapshotOID, SnapshotRef: saved.snapshotRef,
		RecoveryCommand: saved.command,
		Preview: GitOperationPreview{
			WorktreePath: loc.Path, Branch: state.branch, HeadOID: state.headOID,
			Target: shortOID(state.targetOID), TargetOID: state.targetOID, ResetMode: state.mode,
		},
	}); err != nil {
		return ResetResult{}, err
	}
	if shouldAbortBeforeGit(ctx, opID) {
		return ResetResult{}, errSimulatedCrash
	}

	review, err := s.applyReset(s.trackGitChild(execCtx, opID), loc, opID, &state)
	if errors.Is(err, errSimulatedCrash) {
		return ResetResult{}, err
	}
	if err != nil {
		s.finalizeOperation(opID, func(op *GitOperation) {
			op.Summary = err.Error()
			op.FailureKind = classifyFailureKind(err)
			if isSubkind(err, ErrUncertain) {
				op.Status = GitOpUncertain
				op.ReviewReasons = []string{op.Summary}
				return
			}
			op.Status = GitOpFailed
			op.RecoveryOID, op.RecoveryCommand = "", ""
		})
		return ResetResult{}, err
	}
	if shouldAbortAfterGit(ctx, opID) {
		return ResetResult{}, errSimulatedCrash
	}
	return s.finishReset(r, loc, opID, startedAt, &state, saved, draft, review), nil
}

// verifyResetConfirmation rejects an execution whose repository no longer
// matches the preview, or whose consequences the user did not accept.
func verifyResetConfirmation(confirmed, current *resetState, req resetRequest) error {
	if len(current.blockers) > 0 {
		return problemf(ErrBlocked, "操作被最新状态阻止：%s；请重新预览", issueMessages(current.blockers))
	}
	if current.commonDir != confirmed.commonDir || current.worktreePath != confirmed.worktreePath ||
		current.branch != confirmed.branch || current.headOID != confirmed.headOID || current.targetOID != confirmed.targetOID {
		return problemf(ErrStale, "工作树分支、HEAD 或目标提交已变化，请重新预览")
	}
	if current.content.indexDigest != confirmed.content.indexDigest ||
		(current.mode == ResetHard && current.content.worktreeDigest != confirmed.content.worktreeDigest) {
		return problemf(ErrStale, "暂存区或工作区修改已变化，请重新预览")
	}
	if !sameSessions(confirmed.sessions, current.sessions) {
		return problemf(ErrStale, "活跃会话已变化，请重新预览")
	}
	if current.push.State != confirmed.push.State || current.leaving.Pushed != confirmed.leaving.Pushed {
		return problemf(ErrStale, "提交的推送状态已变化，请重新预览")
	}
	if current.draft != nil && current.draft.stored.Revision != confirmed.draft.stored.Revision {
		return problemf(ErrStale, "提交草稿已在预览后更新，请重新预览")
	}
	switch {
	case len(current.sessions) > 0 && !req.acknowledgeSessions:
		return problemf(ErrBlocked, "工作树中存在活跃会话，请确认会话影响后再执行")
	case current.pushedRisk() && !req.acknowledgePushed:
		return problemf(ErrBlocked, "移出的提交可能已推送，请确认远端不会撤回后再执行")
	case current.mode == ResetHard && !req.acknowledgeHard:
		return problemf(ErrBlocked, "硬重置会移除未提交修改，请明确确认后再执行")
	case current.draft != nil && current.draft.state == UndoDraftConflict && req.draftAction == "":
		return problemf(ErrBlocked, "已有内容不同的提交草稿，请选择保留、替换或合并")
	}
	return nil
}

func resetReflogTag(kind, opID string) string { return "webmux-" + kind + ":" + opID }

func resetRollbackTag(opID string) string { return "webmux-reset-rollback:" + opID }

// applyReset moves the branch first, by compare-and-swap, and then the index
// and working tree without touching any ref, so a commit another process adds
// at any moment is never removed from the branch. An error means nothing
// changed unless it is ErrUncertain; review explains a partial result.
func (s *Service) applyReset(ctx context.Context, loc WorktreeLocation, opID string, state *resetState) (review string, err error) {
	if state.targetOID != state.headOID {
		tag := resetReflogTag(state.kind, opID)
		if err := s.moveBranchRef(ctx, loc.Path, state.branch, state.headOID, state.targetOID, tag); err != nil {
			if err := s.settleBranchMove(loc.Path, state, tag, err); err != nil {
				return "", err
			}
		}
	}
	if hook, ok := ctx.Value(afterResetMoveHookKey{}).(func(string) bool); ok && !hook(opID) {
		return "", errSimulatedCrash
	}
	if state.mode == ResetSoft {
		return "", nil
	}
	args := []string{"read-tree", "--reset"}
	if state.mode == ResetHard {
		args = append(args, "-u", "--no-recurse-submodules")
	}
	if _, _, err := s.gitInputOutput(ctx, loc.Path, nil, nil, append(args, state.targetOID)...); err != nil {
		return s.settleContentUpdate(loc, opID, state, err)
	}
	if state.mode == ResetMixed {
		// Refreshing cached stat data only saves later commands work.
		_, _ = s.git(ctx, loc.Path, "update-index", "-q", "--refresh")
	}
	return "", nil
}

// afterResetMoveHookKey lets tests act between the ref move and the index and
// working tree update; returning false simulates a crash there.
type afterResetMoveHookKey struct{}

// settleBranchMove reads whether a failed ref update took effect after all;
// nil means this operation moved the branch.
func (s *Service) settleBranchMove(cwd string, state *resetState, tag string, moveErr error) error {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	ref := "refs/heads/" + state.branch
	tip, err := s.resolveCommitReadOnly(ctx, cwd, ref)
	if err != nil {
		return problemf(ErrUncertain, "移动分支未返回结果，也无法读取当前位置；请核对分支 %s，原位置为 %s", state.branch, state.headOID)
	}
	if tip != state.targetOID {
		return moveErr
	}
	if moves, err := s.scanReflogRef(ctx, cwd, ref, tag); err != nil || len(moves) == 0 {
		return problemf(ErrStale, "分支 %s 已被其他进程移动，未做任何改动，请重新预览", state.branch)
	}
	return nil
}

// settleContentUpdate reads what a failed index and working tree update left
// behind. When it changed nothing the branch returns to its old commit;
// anything else stays as it is and is described for review.
func (s *Service) settleContentUpdate(loc WorktreeLocation, opID string, state *resetState, cause error) (review string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if errorKind(cause) == ErrInternal {
		cause = problemf(ErrConflict, "Git 拒绝更新文件: %s", firstGitLine(redactLine(cause.Error())))
	}
	content, _, readErr := s.fingerprintContent(ctx, loc)
	targetTree, treeErr := s.readTreeOIDForCommit(ctx, loc.Path, state.targetOID)
	if readErr == nil && treeErr == nil && content.indexTree == targetTree && state.content.indexTree != targetTree {
		return "", nil // Git writes the index last: the update had finished.
	}
	untouched := readErr == nil && content.indexDigest == state.content.indexDigest &&
		(state.mode == ResetMixed || content.worktreeDigest == state.content.worktreeDigest)
	if untouched {
		if state.targetOID == state.headOID {
			return "", cause
		}
		if s.moveBranchRef(s.trackGitChild(ctx, opID), loc.Path, state.branch, state.targetOID, state.headOID, resetRollbackTag(opID)) == nil {
			return "", problemf(errorSubkind(cause), "%s；分支已回到原提交，未提交修改保持不变", cause.Error())
		}
	}
	return fmt.Sprintf("分支已移动到 %s，但暂存区或工作区未完成更新：%s。未再做其他改动，请核对文件状态；%s", shortOID(state.targetOID), cause.Error(), recoveryCaveat(state.mode)), nil
}

// recoveryCaveat tells how the recovery command behaves after a partial
// update: git reset --keep never overwrites files that match neither commit.
func recoveryCaveat(mode string) string {
	if mode == ResetHard {
		return "原提交与快照均已保留，恢复命令遇到内容不一致的文件会拒绝执行而不会覆盖它们"
	}
	return "需要时用恢复命令回到原位置"
}

func errorSubkind(err error) error {
	var e *Error
	if errors.As(err, &e) && e.subkind != nil {
		return e.subkind
	}
	return errorKind(err)
}

// finishReset verifies the final state, restores the draft and closes the
// ledger entry.
func (s *Service) finishReset(r *repositoryState, loc WorktreeLocation, opID string, startedAt time.Time, state *resetState, saved resetRecovery, draft undoDraftPlan, review string) ResetResult {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	reasons := []string{}
	if review != "" {
		reasons = append(reasons, review)
	}
	branch, _, branchErr := s.symbolicRefHead(ctx, loc.Path)
	headOID, headErr := s.resolveCommitReadOnly(ctx, loc.Path, "HEAD")
	switch {
	case branchErr != nil || headErr != nil:
		reasons = append(reasons, "操作已执行，但无法读取最新 HEAD，请刷新核对")
	case branch != state.branch || headOID != state.targetOID:
		reasons = append(reasons, fmt.Sprintf("操作完成后 HEAD 又被其他进程移动到 %s（%s），请核对提交历史", shortOID(headOID), firstNonEmpty(branch, "游离 HEAD")))
	}

	result := ResetResult{
		OperationID: opID, Kind: state.kind, Mode: state.mode,
		Outcome: ResetOutcomeCompleted, Summary: state.summary("已"),
		Branch: state.branch, PreviousHeadOID: state.headOID, HeadOID: firstNonEmpty(headOID, state.targetOID),
		RecoveryRef: saved.ref, SnapshotOID: saved.snapshotOID, SnapshotRef: saved.snapshotRef,
		RecoveryCommand: saved.command, RecoveryExpiresAt: startedAt.Add(RecoveryRefTTL),
	}
	if state.draft != nil {
		result.CommitMessage = state.draft.message
		result.DraftOutcome = s.restoreUndoneMessage(loc, state.draft, draft)
	}
	if state.leaving.Pushed > 0 {
		result.Summary += "；远端上的提交未撤回"
	}
	if len(reasons) > 0 {
		result.Outcome = ResetOutcomeNeedsReview
		result.Summary = strings.Join(reasons, "；")
	}
	result.ReviewReasons = reasons
	s.finalizeOperation(opID, func(op *GitOperation) {
		op.Status = GitOpSucceeded
		if len(reasons) > 0 {
			op.Status = GitOpNeedsReview
			op.ReviewReasons = reasons
		}
		op.Summary = result.Summary
		op.ActualOID = result.HeadOID
		op.DraftOutcome = result.DraftOutcome
	})
	result.Worktree = s.refreshWorktreeLocked(ctx, r, loc.WorktreeID)
	return result
}

func (st *resetState) summary(prefix string) string {
	if st.kind == GitOpUndoCommit {
		return fmt.Sprintf("%s撤销提交 %s（%s），分支 %s 回到 %s，改动保留在暂存区", prefix, shortOID(st.headOID), st.headSubject, st.branch, shortOID(st.targetOID))
	}
	effect := map[string]string{
		ResetSoft:  "暂存区与工作区保持不变",
		ResetMixed: "暂存区改为目标提交内容，工作区保持不变",
		ResetHard:  "暂存区与工作区改为目标提交内容",
	}[st.mode]
	if st.targetOID == st.headOID {
		return fmt.Sprintf("%s在分支 %s 的当前提交 %s 上执行 %s 重置，%s", prefix, st.branch, shortOID(st.headOID), st.mode, effect)
	}
	return fmt.Sprintf("%s将分支 %s 从 %s 重置到 %s（%s），%s", prefix, st.branch, shortOID(st.headOID), shortOID(st.targetOID), st.mode, effect)
}

// undoDraftPlan is the draft to store after an undo; save is false when the
// stored draft stays as it is, which outcome then explains.
type undoDraftPlan struct {
	save    bool
	subject string
	body    string
	outcome string
}

func planUndoDraft(draft *undoDraftState, action string) (undoDraftPlan, error) {
	if draft == nil {
		return undoDraftPlan{}, nil
	}
	subject, body := splitCommitMessage(draft.message)
	switch draft.state {
	case UndoDraftUnavailable:
		return undoDraftPlan{outcome: DraftOutcomeFailed}, nil
	case UndoDraftSame:
		return undoDraftPlan{outcome: DraftOutcomeRestored}, nil
	case UndoDraftEmpty:
		return undoDraftPlan{save: true, subject: subject, body: body, outcome: DraftOutcomeRestored}, nil
	}
	switch action {
	case DraftActionReplace:
		return undoDraftPlan{save: true, subject: subject, body: body, outcome: DraftOutcomeReplaced}, nil
	case DraftActionMerge:
		current := draft.stored
		plan := undoDraftPlan{save: true, subject: current.Subject, body: joinParagraphs(current.Body, draft.message), outcome: DraftOutcomeMerged}
		if strings.TrimSpace(current.Subject) == "" {
			plan.subject, plan.body = subject, joinParagraphs(current.Body, body)
		}
		if len(plan.subject)+len(plan.body) > MaxCommitDraftBytes {
			return undoDraftPlan{}, problemf(ErrBlocked, "合并后的草稿超过 %d KiB，请选择保留或替换", MaxCommitDraftBytes>>10)
		}
		return plan, nil
	default:
		return undoDraftPlan{outcome: DraftOutcomeKept}, nil
	}
}

func joinParagraphs(first, second string) string {
	first = strings.TrimRight(first, "\r\n")
	if first == "" {
		return second
	}
	if second == "" {
		return first
	}
	return first + "\n\n" + second
}

// restoreUndoneMessage stores the planned draft on top of the revision the
// user confirmed. A draft saved meanwhile wins: the message stays available
// in the result and in the recovery commit.
func (s *Service) restoreUndoneMessage(loc WorktreeLocation, draft *undoDraftState, plan undoDraftPlan) string {
	if !plan.save {
		return plan.outcome
	}
	if _, err := s.storeCommitDraft(loc.RepositoryID, loc.WorktreeID, PutCommitDraftRequest{
		Subject: plan.subject, Body: plan.body, BaseRevision: draft.stored.Revision,
	}); err != nil {
		return DraftOutcomeFailed
	}
	return plan.outcome
}
