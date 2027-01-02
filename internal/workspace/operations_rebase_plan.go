package workspace

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// finishedRebasePlan compares the branch with the confirmed plan.
func (s *Service) finishedRebasePlan(ctx context.Context, cwd string, stored *storedRebasePlan, tipOID, branch string, run gitExit) rebasePlanOutcome {
	outcome := rebasePlanOutcome{status: GitOpSucceeded, finished: true}
	if run.err != nil {
		outcome.reasons = append(outcome.reasons, "变基已结束，但 Git 报告了错误："+firstNonEmpty(planGitLine(run.stderr), run.err.Error()))
	}
	if branch != stored.Branch {
		outcome.reasons = append(outcome.reasons, fmt.Sprintf("当前检出的是 %s，而不是计划所在的分支 %s", firstNonEmpty(branch, "游离 HEAD"), stored.Branch))
	}
	outcome.reasons = append(outcome.reasons, s.compareRebaseResult(ctx, cwd, stored, tipOID)...)

	outcome.summary = fmt.Sprintf("已整理分支 %s：%d 个提交变为 %d 个", stored.Branch, len(stored.Steps), len(stored.Results))
	before, beforeErr := s.readTreeOIDForCommit(ctx, cwd, stored.HeadOID)
	after, afterErr := s.readTreeOIDForCommit(ctx, cwd, tipOID)
	switch {
	case beforeErr != nil || afterErr != nil:
	case before == after:
		outcome.summary += "，最终文件内容与整理前一致"
	default:
		outcome.summary += "，最终文件内容与整理前不同"
	}
	if len(outcome.reasons) > 0 {
		outcome.status = GitOpNeedsReview
		outcome.summary += "；请核对：" + strings.Join(outcome.reasons, "；")
	}
	return outcome
}

// compareRebaseResult lists where the commits up to tipOID differ from what the
// plan promised: their number, authors and messages.
func (s *Service) compareRebaseResult(ctx context.Context, cwd string, stored *storedRebasePlan, tipOID string) []string {
	const unreadable = "无法读取整理后的提交，未能核对结果"
	if !s.isAncestorReadOnly(ctx, cwd, stored.BaseOID, tipOID) {
		return []string{fmt.Sprintf("当前提交 %s 不在基底 %s 之后，分支可能又被移动", shortOID(tipOID), shortOID(stored.BaseOID))}
	}
	got, err := s.readPlanCommits(ctx, cwd, stored.BaseOID, tipOID)
	if err != nil {
		return []string{unreadable}
	}
	if len(got) != len(stored.Results) {
		return []string{fmt.Sprintf("基底之后有 %d 个提交，计划应为 %d 个", len(got), len(stored.Results))}
	}
	original, err := s.readPlanCommits(ctx, cwd, stored.BaseOID, stored.HeadOID)
	if err != nil {
		return []string{unreadable}
	}
	leaders := make(map[string]planCommit, len(original))
	for _, commit := range original {
		leaders[commit.oid] = commit
	}
	var reasons []string
	for i, result := range stored.Results {
		leader := leaders[result.Leader]
		want := leader.message
		if result.Carrier != "" {
			carrier, err := s.readCommitFullMeta(ctx, cwd, result.Carrier)
			if err != nil {
				return []string{unreadable}
			}
			want = strings.TrimPrefix(carrier.Message, planCarrierPrefix)
		}
		if got[i].author != leader.author || got[i].date != leader.date {
			reasons = append(reasons, fmt.Sprintf("提交 %s 的作者或作者日期与原提交不同", shortOID(got[i].oid)))
		}
		if got[i].message != want {
			reasons = append(reasons, fmt.Sprintf("提交 %s 的说明与计划不同（可能由 Git 钩子修改）", shortOID(got[i].oid)))
		}
	}
	return reasons
}

// reconcileRebasePlanOperation settles a plan the previous process did not
// finish recording. It only reads: a plan is never started again or continued
// on its own.
func (s *Service) reconcileRebasePlanOperation(ctx context.Context, r *repositoryState, op *GitOperation) {
	uncertain := func(reason string) {
		op.Status = GitOpUncertain
		op.Summary = "服务重启后" + reason
		op.ReviewReasons = []string{op.Summary}
	}
	cwd := op.Preview.WorktreePath
	if info, err := os.Stat(cwd); cwd == "" || err != nil || !info.IsDir() {
		uncertain("工作树不可达，无法确认变基结果")
		return
	}
	loc := WorktreeLocation{RepositoryID: op.RepositoryID, WorktreeID: op.WorktreeID, CommonDir: r.entry.CommonDir, Path: cwd, Available: true}
	inProg, inErr := s.inspectInProgressLocked(ctx, loc)
	moves, movesErr := s.scanReflogRef(ctx, cwd, "refs/heads/"+op.Preview.Branch, rebasePlanReflogTag(op.ID))
	stored, storedErr := s.loadRebasePlan(ctx, cwd, op.ID)
	if inErr != nil || movesErr != nil {
		uncertain("无法读取工作树状态或引用日志，不能确认变基结果")
		return
	}
	op.ActualOID, op.Subject = inProg.HeadOID, inProg.HeadSubject
	switch {
	case inProg.plan != nil && inProg.plan.stored != nil && inProg.plan.stored.OperationID == op.ID:
		outcome := pausedRebasePlan(&inProg, gitExit{stderr: "服务曾重启"})
		outcome.record(op, inProg.plan.stored, &inProg, op.SanitizedOutput)
	case inProg.Active:
		uncertain(fmt.Sprintf("检测到进行中的 %s 操作，不能确认计划的结果", inProg.Kind))
	case len(moves) > 0 && storedErr == nil:
		outcome := s.finishedRebasePlan(ctx, cwd, stored, moves[0], stored.Branch, gitExit{})
		outcome.record(op, stored, &inProg, op.SanitizedOutput)
		op.ActualOID = moves[0]
	case len(moves) == 0 && inProg.HeadOID == op.Preview.HeadOID && inProg.CurrentBranch == op.Preview.Branch:
		op.Status = GitOpFailed
		op.FailureKind = "conflict"
		op.Summary = "服务中断时变基尚未开始或已中止，对账确认分支仍在原提交"
		op.RecoveryOID = ""
	default:
		uncertain("未找到本次变基的完整记录，且分支位置已变化，不能确认结果")
	}
}

// settleRebasePlanEntry carries the reconciled result of a continue or abort
// over to the entry of the plan it acted on.
func settleRebasePlanEntry(operations []GitOperation, op GitOperation) {
	finished := op.Status == GitOpSucceeded || op.RecoveryCommand != ""
	if op.PlanOperationID == "" || !finished {
		return
	}
	for i := range operations {
		plan := &operations[i]
		if plan.ID != op.PlanOperationID || plan.Status != GitOpNeedsReview {
			continue
		}
		if op.Kind == GitOpAbort {
			plan.markAborted(op.Summary)
			return
		}
		plan.Status, plan.FailureKind = op.Status, ""
		plan.Summary, plan.ReviewReasons = op.Summary, op.ReviewReasons
		plan.ActualOID, plan.Subject = op.ActualOID, op.Subject
		plan.RecoveryCommand = op.RecoveryCommand
	}
}

// markAborted closes a plan whose rebase was aborted. Repeating its request
// then reports the abort instead of running the plan.
func (op *GitOperation) markAborted(summary string) {
	op.Status, op.FailureKind = GitOpFailed, "aborted"
	op.Summary, op.ReviewReasons = summary, nil
	op.RecoveryOID, op.RecoveryCommand = "", ""
}
