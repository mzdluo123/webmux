package workspace

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/pathutil"
)

// ExecuteRebasePlan runs a confirmed plan. It ends finished, stopped at a step
// the user has to resolve, or refused with nothing changed.
func (s *Service) ExecuteRebasePlan(ctx context.Context, req ExecuteRebasePlanRequest) (DivergenceResult, error) {
	parts := []string{
		GitOpRebasePlan, req.RepositoryID, req.WorktreeID, req.ConfirmationID,
		fmtBool(req.AcknowledgeSessions), fmtBool(req.AcknowledgePushed),
	}
	for _, step := range req.Steps {
		parts = append(parts, step.OID, step.Action, step.Message)
	}
	reqHash := hashOperationRequest(parts...)
	return runIdempotentOperation(
		ctx, s, req.RepositoryID, req.ClientRequestID, GitOpRebasePlan, reqHash,
		func(op GitOperation) (DivergenceResult, error) {
			return s.replayDivergenceOperation(ctx, req.RepositoryID, req.WorktreeID, op)
		},
		func(opID string) (DivergenceResult, error) {
			return s.executeRebasePlanOnce(ctx, req, opID, reqHash)
		},
	)
}

func (s *Service) executeRebasePlanOnce(ctx context.Context, req ExecuteRebasePlanRequest, opID, reqHash string) (DivergenceResult, error) {
	if req.ConfirmationID == "" {
		return DivergenceResult{}, problemf(ErrInvalid, "缺少预览确认凭证")
	}
	c, ok := s.takeConfirmation(req.ConfirmationID, purposeRebasePlan, req.RepositoryID, req.WorktreeID)
	if !ok || c.rebasePlan == nil {
		return DivergenceResult{}, problemf(ErrStale, "操作预览确认已过期或失效，请重新预览")
	}
	loc, err := s.locateEditableWorktree(ctx, req.RepositoryID, req.WorktreeID)
	if err != nil {
		return DivergenceResult{}, err
	}
	r, err := s.repository(req.RepositoryID)
	if err != nil {
		return DivergenceResult{}, err
	}
	checkCtx, checkCancel := context.WithTimeout(ctx, writeTimeout)
	defer checkCancel()
	if err := acquire(checkCtx, r); err != nil {
		return DivergenceResult{}, err
	}
	defer release(r)
	if err := s.acquireWorktreeWrite(checkCtx, loc.Path); err != nil {
		return DivergenceResult{}, err
	}
	defer s.releaseWorktreeWrite(loc.Path)

	state, err := s.buildRebasePlanState(checkCtx, r, loc, c.rebasePlan.baseOID)
	if err != nil {
		return DivergenceResult{}, err
	}
	if err := verifyRebasePlanConfirmation(c.rebasePlan, &state); err != nil {
		return DivergenceResult{}, err
	}
	plan, err := resolveRebasePlan(state.commits, req.Steps)
	if err != nil {
		return DivergenceResult{}, err
	}
	switch {
	case len(state.sessions) > 0 && !req.AcknowledgeSessions:
		return DivergenceResult{}, problemf(ErrBlocked, "工作树中存在活跃会话，请确认会话影响后再执行")
	case plan.rewritesPushed(&state) && !req.AcknowledgePushed:
		return DivergenceResult{}, problemf(ErrBlocked, "计划会改写可能已推送的提交，请确认远端不会撤回后再执行")
	}

	// From here on a disconnected client must not leave the work half done.
	prepareCtx, prepareCancel := context.WithTimeout(context.WithoutCancel(ctx), divergenceTimeout)
	defer prepareCancel()
	if err := s.checkPlanMessages(prepareCtx, loc.Path, &plan); err != nil {
		return DivergenceResult{}, err
	}
	if err := s.createRecoveryRef(prepareCtx, loc.Path, recoveryRefPrefix+opID, state.headOID); err != nil {
		return DivergenceResult{}, problemf(ErrConflict, "无法保存恢复引用，未做任何改动: %v", err)
	}
	stored, err := s.saveRebasePlan(prepareCtx, loc.Path, opID, &state, plan)
	if err != nil {
		return DivergenceResult{}, problemf(ErrConflict, "无法保存变基计划，未做任何改动: %v", err)
	}
	s.pruneRecoveryRefsBestEffort(prepareCtx, loc.Path, time.Now())

	if err := s.recordOperationStart(GitOperation{
		ID: opID, RepositoryID: req.RepositoryID, WorktreeID: req.WorktreeID,
		ClientRequestID: req.ClientRequestID, RequestHash: reqHash,
		Kind: GitOpRebasePlan, Status: GitOpRunning, ConfirmationID: req.ConfirmationID, StartedAt: stored.StartedAt,
		Summary:     fmt.Sprintf("正在整理分支 %s 上 %s 之后的 %d 个提交", state.branch, shortOID(state.baseOID), len(state.commits)),
		RecoveryOID: state.headOID, RecoveryRef: stored.recoveryRef(),
		Preview: GitOperationPreview{
			WorktreePath: loc.Path, Branch: state.branch, HeadOID: state.headOID,
			Target: shortOID(state.baseOID), TargetOID: state.baseOID,
		},
	}); err != nil {
		return DivergenceResult{}, err
	}
	if shouldAbortBeforeGit(ctx, opID) {
		return DivergenceResult{}, errSimulatedCrash
	}
	run := withPlanTodo(opID, stored.todo(), func(env []string) gitExit {
		return s.runPlanGit(ctx, loc.Path, rebasePlanReflogTag(opID), env,
			"rebase", "--quiet", "--interactive", "--keep-empty", "--empty=keep", "--no-autostash", "--end-of-options", state.baseOID)
	})
	if shouldAbortAfterGit(ctx, opID) {
		return DivergenceResult{}, errSimulatedCrash
	}
	return s.settleRebasePlanRun(r, loc, opID, GitOpRebasePlan, stored, run)
}

func rebasePlanReflogTag(opID string) string { return "webmux-" + GitOpRebasePlan + ":" + opID }

func verifyRebasePlanConfirmation(confirmed, current *rebasePlanState) error {
	if len(current.blockers) > 0 {
		return problemf(ErrBlocked, "操作被最新状态阻止：%s；请重新预览", issueMessages(current.blockers))
	}
	// The range is immutable once its two ends are.
	if current.commonDir != confirmed.commonDir || current.worktreePath != confirmed.worktreePath ||
		current.branch != confirmed.branch || current.headOID != confirmed.headOID || current.baseOID != confirmed.baseOID {
		return problemf(ErrStale, "工作树分支或 HEAD 已变化，请重新预览")
	}
	if !sameSessions(confirmed.sessions, current.sessions) {
		return problemf(ErrStale, "活跃会话已变化，请重新预览")
	}
	if current.push.State != confirmed.push.State || current.upstream != confirmed.upstream {
		return problemf(ErrStale, "提交的推送状态已变化，请重新预览")
	}
	for i := range current.commits {
		if current.commits[i].pushed != confirmed.commits[i].pushed {
			return problemf(ErrStale, "提交的推送状态已变化，请重新预览")
		}
	}
	return nil
}

// checkPlanMessages runs the commit-msg hook on every message the user wrote,
// which Git's rebase does not do. A rejection comes before anything changed,
// and what the hook adds, such as a Change-Id, becomes part of the plan.
func (s *Service) checkPlanMessages(ctx context.Context, cwd string, plan *rebasePlan) error {
	tmp, err := pathutil.MakeTemporaryDirectory("", "webmux-message-")
	if err != nil {
		return fmt.Errorf("创建提交说明临时目录: %w", err)
	}
	defer func() { _ = tmp.Remove() }()
	for i := range plan.groups {
		group := &plan.groups[i]
		if !group.authored {
			continue
		}
		path, err := tmp.WriteFile("COMMIT_EDITMSG", []byte(group.message))
		if err != nil {
			return fmt.Errorf("写入提交说明临时文件: %w", err)
		}
		if _, stderr, err := s.gitInputOutput(ctx, cwd, nil, []string{"GIT_EDITOR=:"}, "hook", "run", "--ignore-missing", "commit-msg", "--", path); err != nil {
			if errorKind(err) != ErrInternal {
				return err
			}
			return problemf(ErrHookFailed, "commit-msg 钩子拒绝了提交 %s 的新说明，未做任何改动: %s", shortOID(group.leader.oid), firstNonEmpty(firstGitLine(redactLine(stderr)), "钩子没有输出"))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return problemf(ErrHookFailed, "commit-msg 钩子移除了提交说明文件，未做任何改动")
		}
		message, err := normalizePlanMessage(group.leader, string(data))
		if err != nil || message == "" {
			return problemf(ErrHookFailed, "commit-msg 钩子把提交 %s 的说明改成了无法使用的内容，未做任何改动", shortOID(group.leader.oid))
		}
		group.message = message
	}
	return nil
}

// settleRebasePlanRun reads what a run left behind and closes its ledger entry
// opID, and with it the plan's own entry when a continue ran.
func (s *Service) settleRebasePlanRun(r *repositoryState, loc WorktreeLocation, opID, kind string, stored *storedRebasePlan, run gitExit) (DivergenceResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	inProg, inErr := s.inspectInProgressLocked(ctx, loc)
	tree := s.refreshWorktreeLocked(ctx, r, loc.WorktreeID)
	output := strings.TrimSpace(run.stderr)

	var outcome rebasePlanOutcome
	switch {
	case inErr != nil:
		outcome = rebasePlanOutcome{status: GitOpUncertain, failure: "internal", summary: "变基已运行，但无法读取工作树状态，请刷新核对"}
	case inProg.Active && inProg.plan != nil && inProg.plan.stored != nil && inProg.plan.stored.OperationID == stored.OperationID:
		outcome = pausedRebasePlan(&inProg, run)
	case inProg.Active:
		outcome = rebasePlanOutcome{status: GitOpUncertain, failure: "conflict", summary: fmt.Sprintf("工作树处于另一个 %s 操作中，无法确认计划的结果；原提交为 %s", inProg.Kind, stored.HeadOID)}
	case run.err != nil && inProg.HeadOID == stored.HeadOID && inProg.CurrentBranch == stored.Branch:
		outcome = refusedRebasePlan(run)
	default:
		outcome = s.finishedRebasePlan(ctx, loc.Path, stored, inProg.HeadOID, inProg.CurrentBranch, run)
	}

	apply := func(op *GitOperation) { outcome.record(op, stored, &inProg, output) }
	s.finalizeOperation(opID, apply)
	if opID != stored.OperationID {
		s.finalizeOperation(stored.OperationID, apply)
	}
	if outcome.err != nil {
		return DivergenceResult{}, outcome.err
	}
	if outcome.status == GitOpUncertain {
		return DivergenceResult{}, problemf(ErrUncertain, "%s", outcome.summary)
	}
	result := DivergenceResult{
		OperationID: opID, Kind: kind, Outcome: DivergenceOutcomeCompleted, Summary: outcome.summary,
		HeadOID: inProg.HeadOID, Subject: inProg.HeadSubject, RecoveryRef: stored.recoveryRef(),
		InProgress: inProg, Worktree: tree, ReviewReasons: outcome.reasons,
	}
	switch {
	case outcome.failure == "conflicted":
		result.Outcome = DivergenceOutcomeConflicted
	case outcome.status == GitOpNeedsReview:
		result.Outcome = DivergenceOutcomeNeedsReview
	}
	if outcome.finished {
		expires := stored.StartedAt.Add(RecoveryRefTTL)
		result.PreviousHeadOID = stored.HeadOID
		result.RecoveryCommand = stored.recoveryCommand()
		result.RecoveryExpiresAt = &expires
	}
	return result, nil
}

// rebasePlanOutcome is what one run of a plan ended in.
type rebasePlanOutcome struct {
	status   string
	failure  string
	summary  string
	reasons  []string
	finished bool // the branch now holds the rewritten commits
	err      error
}

func (o rebasePlanOutcome) record(op *GitOperation, stored *storedRebasePlan, inProg *InProgressOperation, output string) {
	op.Status, op.FailureKind, op.Summary, op.ReviewReasons = o.status, o.failure, o.summary, o.reasons
	op.ActualOID, op.Subject = inProg.HeadOID, inProg.HeadSubject
	op.SanitizedOutput = output
	op.RecoveryRef, op.RecoveryOID, op.RecoveryCommand = stored.recoveryRef(), stored.HeadOID, ""
	switch {
	case o.finished:
		op.RecoveryCommand = stored.recoveryCommand()
	case o.status == GitOpFailed:
		op.RecoveryOID = ""
	}
}

// pausedRebasePlan describes a plan waiting for the user.
func pausedRebasePlan(inProg *InProgressOperation, run gitExit) rebasePlanOutcome {
	where := fmt.Sprintf("交互式变基停在第 %d/%d 步", inProg.StepCurrent, inProg.StepTotal)
	outcome := rebasePlanOutcome{status: GitOpNeedsReview, failure: "paused"}
	switch {
	case inProg.ConflictedCount > 0:
		outcome.failure = "conflicted"
		outcome.summary = fmt.Sprintf("%s，有 %d 个冲突文件；解决后可继续，或中止并回到原提交 %s", where, inProg.ConflictedCount, shortOID(inProg.OrigHeadOID))
	case run.ctxErr != nil:
		outcome.summary = fmt.Sprintf("%s：执行超时。可继续，或中止并回到原提交 %s", where, shortOID(inProg.OrigHeadOID))
	default:
		cause := planGitLine(run.stderr)
		if len(inProg.ContinueBlockers) > 0 {
			cause = issueMessages(inProg.ContinueBlockers)
		}
		outcome.summary = fmt.Sprintf("%s：%s。处理后可继续，或中止并回到原提交 %s", where, firstNonEmpty(strings.TrimRight(cause, "。.:"), "Git 未说明原因"), shortOID(inProg.OrigHeadOID))
	}
	outcome.reasons = []string{outcome.summary}
	return outcome
}

// planGitLine picks the line that says why Git stopped.
func planGitLine(output string) string {
	for _, prefix := range []string{"error: ", "fatal: "} {
		for line := range strings.Lines(output) {
			if text, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
				return redactLine(text)
			}
		}
	}
	return firstGitLine(redactLine(output))
}

// refusedRebasePlan describes a run that left the branch and files as before.
func refusedRebasePlan(run gitExit) rebasePlanOutcome {
	err := problemf(ErrHookFailed, "Git 拒绝开始变基，未做任何改动: %s", firstNonEmpty(planGitLine(run.stderr), "没有输出（可能由 pre-rebase 钩子拒绝）"))
	switch {
	case isGitLockBusy(run.stderr):
		err = problemf(ErrLocked, "仓库正被其他进程占用（Git 锁冲突），未删除任何锁文件，请稍后重试")
	case run.ctxErr != nil:
		err = problemf(ErrTimeout, "变基在开始前超时，未做任何改动")
	}
	return rebasePlanOutcome{status: GitOpFailed, failure: classifyFailureKind(err), summary: err.Error(), err: err}
}
