package workspace

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// PreviewRebasePlan lists the commits after a base commit for the user to
// reorder, reword, combine or drop. It changes nothing.
func (s *Service) PreviewRebasePlan(ctx context.Context, req RebasePlanPreviewRequest) (RebasePlanPreview, error) {
	if !isObjectID(req.BaseOID) {
		return RebasePlanPreview{}, problemf(ErrInvalid, "必须提供完整的基底提交哈希 (baseOid)")
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	loc, err := s.locateEditableWorktree(ctx, req.RepositoryID, req.WorktreeID)
	if err != nil {
		return RebasePlanPreview{}, err
	}
	r, err := s.repository(req.RepositoryID)
	if err != nil {
		return RebasePlanPreview{}, err
	}
	if err := acquire(ctx, r); err != nil {
		return RebasePlanPreview{}, err
	}
	defer release(r)
	if err := s.acquireWorktreeWrite(ctx, loc.Path); err != nil {
		return RebasePlanPreview{}, err
	}
	defer s.releaseWorktreeWrite(loc.Path)

	state, err := s.buildRebasePlanState(ctx, r, loc, req.BaseOID)
	if err != nil {
		return RebasePlanPreview{}, err
	}
	preview := state.preview(req.RepositoryID, req.WorktreeID)
	if len(state.blockers) > 0 {
		return preview, nil
	}
	id, expires, err := s.confirm(confirmation{purpose: purposeRebasePlan, repositoryID: req.RepositoryID, worktreeID: req.WorktreeID, rebasePlan: &state})
	if err != nil {
		return RebasePlanPreview{}, err
	}
	preview.ConfirmationID = id
	preview.ExpiresAt = &expires
	return preview, nil
}

func (st *rebasePlanState) preview(repositoryID, worktreeID string) RebasePlanPreview {
	preview := RebasePlanPreview{
		RepositoryID: repositoryID, WorktreeID: worktreeID, WorktreePath: st.worktreePath,
		CurrentBranch: st.branch, HeadOID: st.headOID, BaseOID: st.baseOID, BaseSubject: st.baseSubject,
		Commits: make([]RebasePlanCommit, 0, len(st.commits)),
		Push:    st.push, Sessions: st.sessions, Blockers: st.blockers, Warnings: st.warnings,
	}
	if st.upstream.Commits > 0 {
		preview.Upstream = &st.upstream
	}
	for _, commit := range st.commits {
		preview.Commits = append(preview.Commits, RebasePlanCommit{
			Hash: commit.oid, Subject: strings.ToValidUTF8(commit.subject, "\uFFFD"), Message: strings.ToValidUTF8(commit.message, "\uFFFD"),
			AuthorName: strings.ToValidUTF8(commit.name, "\uFFFD"), AuthorEmail: strings.ToValidUTF8(commit.email, "\uFFFD"), AuthoredAt: commit.authored,
			Pushed: commit.pushed, Empty: commit.empty, Signed: commit.signed, MessageLossy: commit.lossy,
		})
	}
	if st.headOID != "" {
		preview.RecoveryHint = fmt.Sprintf(
			"执行前会把当前 HEAD %s 记录到 refs/webmux/recovery/<操作 ID>，至少保留 %d 天。中途停下时可以中止并回到该提交，完成后给出恢复命令。",
			shortOID(st.headOID), int(RecoveryRefTTL.Hours()/24),
		)
	}
	return preview
}

// buildRebasePlanState reads everything a plan preview shows and its
// execution verifies. It runs under the repository and worktree gates.
func (s *Service) buildRebasePlanState(ctx context.Context, r *repositoryState, loc WorktreeLocation, baseOID string) (rebasePlanState, error) {
	state := rebasePlanState{
		commonDir: loc.CommonDir, worktreePath: loc.Path,
		push:     PushCheck{State: PushUnknown, Branches: []string{}},
		sessions: s.runningSessions(loc.Path),
		blockers: []Issue{}, warnings: []Issue{},
	}
	if err := verifyWorktreeSameOnDisk(loc); err != nil {
		return state, err
	}
	gitDir, err := worktreeGitDir(loc.Path)
	if err != nil {
		return state, problemf(ErrStale, "无法定位工作树 Git 目录: %v", err)
	}
	if err := checkWorktreeIndexLock(gitDir); err != nil {
		state.block("locked", err.Error())
	}
	if issue := s.survivingGit(loc.Path); issue != nil {
		state.blockers = append(state.blockers, *issue)
	}
	if op := detectOperation(loc.Path); op != nil {
		state.block("operation_in_progress", fmt.Sprintf("工作树存在未完成的 %s 操作，请先继续完成或中止", *op))
	}
	if err := s.checkRebasePlanGit(ctx, loc.Path, &state); err != nil {
		return state, err
	}

	branch, detached, err := s.symbolicRefHead(ctx, loc.Path)
	if err != nil {
		return state, err
	}
	state.branch = branch
	if detached || branch == "" {
		state.block("detached_head", "当前工作树处于游离 HEAD 状态，没有可改写的分支，请先切换到本地分支")
	}
	if state.headOID, err = s.resolveCommitReadOnly(ctx, loc.Path, "HEAD"); err != nil {
		return state, err
	}
	if state.headOID == "" {
		state.block("unborn_head", "当前分支还没有任何提交")
		return state, nil
	}
	resolved, err := s.resolveCommitReadOnly(ctx, loc.Path, baseOID)
	if err != nil {
		return state, err
	}
	if resolved != baseOID {
		return state, problemf(ErrNotFound, "基底提交不存在: %s", shortOID(baseOID))
	}
	state.baseOID = baseOID
	state.baseSubject = s.readCommitSubjectBestEffort(ctx, loc.Path, baseOID)

	overview, err := s.inspectStagingLocked(ctx, loc)
	if err != nil {
		return state, err
	}
	checkCleanWorktree(overview, &state)
	if err := s.checkRebaseRange(ctx, loc.Path, &state); err != nil {
		return state, err
	}
	if len(state.blockers) > 0 {
		return state, nil
	}

	if state.commits, err = s.readPlanCommits(ctx, loc.Path, state.baseOID, state.headOID); err != nil {
		return state, err
	}
	elsewhere, err := s.branchCheckoutsElsewhere(ctx, r, loc, state.branch)
	if err != nil {
		return state, err
	}
	state.blockers = append(state.blockers, elsewhere...)
	if err := s.checkRebaseOverwrites(ctx, loc.Path, overview, &state); err != nil {
		return state, err
	}
	if err := s.describeRebaseRange(ctx, r, loc.Path, &state); err != nil {
		return state, err
	}
	return state, ctx.Err()
}

// checkRebasePlanGit requires what running a plan depends on: "fixup -C" and
// "git hook run", and an identity for the rewritten commits.
func (s *Service) checkRebasePlanGit(ctx context.Context, cwd string, state *rebasePlanState) error {
	out, err := s.git(ctx, cwd, "version")
	if err != nil {
		return err
	}
	if !gitVersionAtLeast(string(out), 2, 36) {
		state.block("git_too_old", fmt.Sprintf("交互式变基需要 Git 2.36 或更新版本，当前为 %s", strings.TrimSpace(string(out))))
	}
	identity, err := s.readCommitIdentity(ctx, cwd)
	if err != nil {
		return err
	}
	if strings.TrimSpace(identity.CommitterName) == "" || strings.TrimSpace(identity.CommitterEmail) == "" {
		state.block("missing_identity", "缺少 Git user.name 或 user.email 配置，无法改写提交")
	}
	return nil
}

// gitVersionAtLeast parses "git version 2.47.3" and its vendor variants. An
// unreadable version passes: Git then reports what it lacks.
func gitVersionAtLeast(output string, major, minor int) bool {
	fields := strings.Fields(output)
	if len(fields) < 3 {
		return true
	}
	parts := strings.SplitN(fields[2], ".", 3)
	if len(parts) < 2 {
		return true
	}
	gotMajor, majorErr := strconv.Atoi(parts[0])
	gotMinor, minorErr := strconv.Atoi(parts[1])
	if majorErr != nil || minorErr != nil {
		return true
	}
	return gotMajor > major || gotMajor == major && gotMinor >= minor
}

func checkCleanWorktree(overview StagingOverview, state *rebasePlanState) {
	if len(overview.Conflicted) > 0 {
		state.block("conflicted", fmt.Sprintf("工作树存在 %d 个未解决的冲突文件，请先解决冲突", len(overview.Conflicted)))
	}
	unstaged := 0
	for _, entry := range overview.Unstaged {
		if entry.Status != "?" {
			unstaged++
		}
	}
	if len(overview.Staged)+unstaged > 0 {
		state.block("dirty_worktree", fmt.Sprintf("工作树有 %d 项已暂存和 %d 项未暂存修改。变基会反复改写文件，请先提交或贮藏它们；WebMux 不会自动贮藏", len(overview.Staged), unstaged))
	}
}

// checkRebaseRange accepts only a linear, bounded range between an ancestor
// and HEAD.
func (s *Service) checkRebaseRange(ctx context.Context, cwd string, state *rebasePlanState) error {
	if state.baseOID == state.headOID {
		state.block("empty_range", "所选提交就是当前 HEAD，其后没有可整理的提交；请选择更早的提交作为基底")
		return nil
	}
	if !s.isAncestorReadOnly(ctx, cwd, state.baseOID, state.headOID) {
		state.block("base_not_ancestor", fmt.Sprintf("所选提交 %s 不在分支 %s 的历史中，不能作为整理的基底", shortOID(state.baseOID), firstNonEmpty(state.branch, "HEAD")))
		return nil
	}
	merges, err := s.countCommits(ctx, cwd, state.headOID, "^"+state.baseOID, "--merges")
	if err != nil {
		return err
	}
	if merges > 0 {
		state.block("merge_commits", fmt.Sprintf("范围内有 %d 个合并提交，整理会丢失合并关系；请选择最近一次合并或更晚的提交作为基底", merges))
	}
	total, err := s.countCommits(ctx, cwd, state.headOID, "^"+state.baseOID)
	if err != nil {
		return err
	}
	if total > maxRebasePlanCommits {
		state.block("too_many_commits", fmt.Sprintf("范围内有 %d 个提交，一次最多整理 %d 个；请选择更晚的提交作为基底", total, maxRebasePlanCommits))
	}
	return nil
}

func (s *Service) countCommits(ctx context.Context, cwd string, args ...string) (int, error) {
	out, err := ReadGit(ctx, cwd, 256, append([]string{"rev-list", "--count"}, args...)...)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, problemf(ErrInternal, "无法解析提交数量")
	}
	return n, nil
}

// checkRebaseOverwrites blocks a plan whose steps would write over files Git
// does not track or does not report as modified. Replaying a commit replaces
// ignored files without a word.
func (s *Service) checkRebaseOverwrites(ctx context.Context, cwd string, overview StagingOverview, state *rebasePlanState) error {
	diff, err := readRangeDiff(ctx, cwd, state.commits)
	if err != nil {
		return err
	}
	guard, err := s.newPathGuard(ctx, cwd, diff)
	if err != nil {
		return err
	}
	hidden, err := s.readHiddenChanges(ctx, cwd, ResetHard, diff, guard)
	if err != nil {
		return err
	}
	state.blockers = append(state.blockers, hidden.issues("变基")...)
	inTheWay, err := untrackedInTheWay(guard, diff, overview, hidden.replaced)
	if err != nil {
		return err
	}
	if len(inTheWay) > 0 {
		state.block("untracked_overwrite", "范围内的提交曾包含同名路径，以下未跟踪或被忽略的文件会在变基时被覆盖："+listPaths(inTheWay)+"；请先移走它们，或选择更晚的提交作为基底")
	}
	return nil
}

// describeRebaseUpstream counts the commits of the range the branch's upstream
// holds. In a linear range these are always the oldest ones.
func (s *Service) describeRebaseUpstream(ctx context.Context, anchor string, state *rebasePlanState) error {
	b, err := s.readBranch(ctx, anchor, state.branch)
	if err != nil || b.upstreamCommit == "" {
		return err
	}
	missing, err := s.countCommits(ctx, anchor, state.headOID, "^"+state.baseOID, "^"+b.upstreamCommit)
	if err != nil {
		return err
	}
	if held := len(state.commits) - missing; held > 0 {
		state.upstream = RebasePlanUpstream{Name: b.upstreamShort, Commits: held}
	}
	return nil
}

// describeRebaseRange marks the pushed commits and warns about everything the
// rewritten commits leave behind.
func (s *Service) describeRebaseRange(ctx context.Context, r *repositoryState, cwd string, state *rebasePlanState) error {
	pushed, err := s.readPushedCommits(ctx, r, state.headOID, state.baseOID)
	if err != nil {
		return err
	}
	state.push = pushed.head
	total, signed, lossy, newestPushed := 0, 0, 0, ""
	for i := range state.commits {
		commit := &state.commits[i]
		if commit.pushed = pushed.contains(commit.oid); commit.pushed {
			total++
			newestPushed = commit.oid
		}
		if commit.signed {
			signed++
		}
		if commit.lossy {
			lossy++
		}
	}
	if total > 0 {
		state.push = s.checkPushed(ctx, r, newestPushed)
		state.warn("pushed", fmt.Sprintf("范围内有 %d 个提交已推送到远端（%s）。改写或移除它们只影响本地分支，远端不会撤回", total, strings.Join(state.push.Branches, "、")))
		if err := s.describeRebaseUpstream(ctx, r.entry.AnchorPath, state); err != nil {
			return err
		}
	} else if state.push.State == PushUnknown {
		state.warn("push_unknown", "无法确认这些提交是否已推送，请按已推送处理：远端不会随本地改写更新")
	}

	others, more, err := s.branchesContaining(ctx, r.entry.AnchorPath, state.commits[0].oid, "refs/heads/", state.branch)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		names := strings.Join(others, "、")
		if more > 0 {
			names += fmt.Sprintf(" 等另外 %d 个", more)
		}
		state.warn("other_branches", fmt.Sprintf("其他本地分支也包含范围内的提交：%s；它们不会移动，仍指向改写前的提交", names))
	}

	identity, err := s.readCommitIdentity(ctx, cwd)
	if err != nil {
		return err
	}
	switch {
	case identity.SignEnabled:
		state.warn("signing", "已启用提交签名，改写的提交会用当前密钥重新签名；签名失败时变基会停下")
	case signed > 0:
		state.warn("signatures_lost", fmt.Sprintf("范围内有 %d 个提交带签名，当前未启用提交签名，被改写的提交将不再带签名", signed))
	}
	if lossy > 0 {
		state.warn("message_encoding", fmt.Sprintf("有 %d 个提交的说明含有无法按其编码解读的字节，编辑框中以替代字符显示；不改说明的提交保留 Git 原有处理", lossy))
	}
	if len(state.sessions) > 0 {
		state.warn(issueSessions, fmt.Sprintf("有 %d 个运行中的会话；它们不会被关闭，但变基期间会看到文件反复变化", len(state.sessions)))
	}
	return nil
}
