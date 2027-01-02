package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const gitlinkMode = "160000"

// PreviewUndoCommit previews moving the checked-out branch to the parent of
// its last commit while the index and the working tree keep the content.
func (s *Service) PreviewUndoCommit(ctx context.Context, req UndoCommitPreviewRequest) (ResetPreview, error) {
	return s.previewReset(ctx, purposeUndoCommit, GitOpUndoCommit, ResetSoft, req.RepositoryID, req.WorktreeID, "")
}

// PreviewReset previews moving the checked-out branch to a selected commit.
func (s *Service) PreviewReset(ctx context.Context, req ResetPreviewRequest) (ResetPreview, error) {
	if req.Mode != ResetSoft && req.Mode != ResetMixed && req.Mode != ResetHard {
		return ResetPreview{}, problemf(ErrInvalid, "重置方式必须为 soft、mixed 或 hard")
	}
	if !isObjectID(req.TargetOID) {
		return ResetPreview{}, problemf(ErrInvalid, "必须提供完整的目标提交哈希 (targetOid)")
	}
	return s.previewReset(ctx, purposeReset, GitOpReset, req.Mode, req.RepositoryID, req.WorktreeID, req.TargetOID)
}

func (s *Service) previewReset(ctx context.Context, p purpose, kind, mode, repositoryID, worktreeID, targetOID string) (ResetPreview, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	loc, err := s.locateEditableWorktree(ctx, repositoryID, worktreeID)
	if err != nil {
		return ResetPreview{}, err
	}
	r, err := s.repository(repositoryID)
	if err != nil {
		return ResetPreview{}, err
	}
	if err := acquire(ctx, r); err != nil {
		return ResetPreview{}, err
	}
	defer release(r)
	if err := s.acquireWorktreeWrite(ctx, loc.Path); err != nil {
		return ResetPreview{}, err
	}
	defer s.releaseWorktreeWrite(loc.Path)

	state, err := s.buildResetState(ctx, r, loc, kind, mode, targetOID)
	if err != nil {
		return ResetPreview{}, err
	}
	preview := state.preview(repositoryID, worktreeID)
	if len(state.blockers) > 0 {
		return preview, nil
	}
	id, expires, err := s.confirm(confirmation{purpose: p, repositoryID: repositoryID, worktreeID: worktreeID, reset: &state})
	if err != nil {
		return ResetPreview{}, err
	}
	preview.ConfirmationID = id
	preview.ExpiresAt = &expires
	return preview, nil
}

func (st *resetState) preview(repositoryID, worktreeID string) ResetPreview {
	preview := ResetPreview{
		Kind: st.kind, Mode: st.mode,
		RepositoryID: repositoryID, WorktreeID: worktreeID, WorktreePath: st.worktreePath,
		CurrentBranch: st.branch,
		HeadOID:       st.headOID, HeadSubject: st.headSubject,
		TargetOID: st.targetOID, TargetSubject: st.targetSubject,
		Leaving: st.leaving, Joining: st.joining,
		Push: st.push, OtherBranches: st.otherBranches, OtherBranchesMore: st.otherBranchesMore,
		StagedCount: st.stagedCount, UnstagedCount: st.unstagedCount, UntrackedCount: st.untrackedCount,
		DiscardedPaths: st.discardedPaths, DiscardedTotal: len(st.discardedPaths),
		SnapshotPlanned: st.needsSnapshot(),
		RecoveryHint:    st.recoveryHint(),
		Sessions:        st.sessions,
		Blockers:        st.blockers,
		Warnings:        st.warnings,
	}
	if len(preview.DiscardedPaths) > maxResetListedPaths {
		preview.DiscardedPaths = preview.DiscardedPaths[:maxResetListedPaths]
	}
	if st.draft != nil {
		preview.Draft = &UndoDraftPreview{
			State:          st.draft.state,
			Message:        st.draft.message,
			CurrentSubject: st.draft.stored.Subject,
			CurrentBody:    st.draft.stored.Body,
		}
	}
	return preview
}

// recoveryHint states what execution preserves, and what it does not.
func (st *resetState) recoveryHint() string {
	if st.headOID == "" {
		return ""
	}
	days := int(RecoveryRefTTL.Hours() / 24)
	hint := fmt.Sprintf("执行前会把当前 HEAD %s 记录到 refs/webmux/recovery/<操作 ID>，至少保留 %d 天，完成后给出恢复命令。", shortOID(st.headOID), days)
	switch {
	case st.mode == ResetMixed && st.needsSnapshot():
		hint += "当前暂存区内容会一并保存为快照。"
	case st.mode == ResetHard && st.needsSnapshot():
		hint += "已跟踪文件的未提交修改会先保存为快照，无法保存时不会执行。"
	}
	if st.mode == ResetHard && st.untrackedCount > 0 {
		hint += "未跟踪和被忽略的文件不受影响，也不在快照内。"
	}
	return hint
}

// buildResetState reads everything a reset preview shows and its execution
// verifies. It runs under the repository and worktree gates.
func (s *Service) buildResetState(ctx context.Context, r *repositoryState, loc WorktreeLocation, kind, mode, targetOID string) (resetState, error) {
	state := resetState{
		kind: kind, mode: mode, commonDir: loc.CommonDir, worktreePath: loc.Path,
		leaving:        ResetCommitList{Items: []ResetCommit{}},
		joining:        CommitList{Items: []Commit{}},
		push:           PushCheck{State: PushUnknown, Branches: []string{}},
		otherBranches:  []string{},
		discardedPaths: []string{},
		sessions:       s.runningSessions(loc.Path),
		blockers:       []Issue{},
		warnings:       []Issue{},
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

	branch, detached, err := s.symbolicRefHead(ctx, loc.Path)
	if err != nil {
		return state, err
	}
	state.branch = branch
	if state.headOID, err = s.resolveCommitReadOnly(ctx, loc.Path, "HEAD"); err != nil {
		return state, err
	}
	if detached || branch == "" {
		state.block("detached_head", "当前工作树处于游离 HEAD 状态，没有可移动的分支，请先切换到本地分支")
	}
	if state.headOID == "" {
		state.block("unborn_head", "当前分支还没有任何提交")
		return state, nil
	}

	if err := s.resolveResetTarget(ctx, loc, targetOID, &state); err != nil {
		return state, err
	}
	overview, err := s.readResetContent(ctx, loc, &state)
	if err != nil {
		return state, err
	}
	if len(overview.Conflicted) > 0 {
		state.block("conflicted", fmt.Sprintf("工作树存在 %d 个未解决的冲突文件，请先解决冲突", len(overview.Conflicted)))
	}
	if len(state.blockers) > 0 || state.targetOID == "" {
		return state, nil
	}

	elsewhere, err := s.branchCheckoutsElsewhere(ctx, r, loc, state.branch)
	if err != nil {
		return state, err
	}
	state.blockers = append(state.blockers, elsewhere...)
	if err := s.describeResetGraph(ctx, r, &state); err != nil {
		return state, err
	}
	if err := s.describeResetUpstream(ctx, r.entry.AnchorPath, &state); err != nil {
		return state, err
	}
	if state.hasNoEffect() {
		state.block("no_effect", "当前分支、暂存区与工作区已处于所选状态，无需重置")
	}
	if err := s.checkResetOverwrites(ctx, loc.Path, overview, &state); err != nil {
		return state, err
	}
	state.warn()
	return state, ctx.Err()
}

func (st *resetState) block(code, message string) {
	st.blockers = append(st.blockers, Issue{Code: code, Message: message})
}

func (st *resetState) hasNoEffect() bool {
	if st.targetOID != st.headOID {
		return false
	}
	switch st.mode {
	case ResetMixed:
		return st.stagedCount == 0
	case ResetHard:
		return st.stagedCount == 0 && st.unstagedCount == 0
	default:
		return true
	}
}

// resolveResetTarget resolves the target commit. An undo targets the only
// parent of HEAD and also reads the commit message it hands back.
func (s *Service) resolveResetTarget(ctx context.Context, loc WorktreeLocation, targetOID string, state *resetState) error {
	head, err := s.readCommitFullMeta(ctx, loc.Path, state.headOID)
	if err != nil {
		return err
	}
	state.headSubject = head.Subject
	if state.kind == GitOpUndoCommit {
		state.draft = s.readUndoDraft(loc, head.Message)
		switch len(head.Parents) {
		case 1:
			targetOID = head.Parents[0]
		case 0:
			state.block("root_commit", "这是分支的第一个提交，没有可以回到的父提交；要修改它请使用“修正上一次提交”")
			return nil
		default:
			state.block("merge_commit", fmt.Sprintf("上一次提交是包含 %d 个父提交的合并提交，撤销会丢失合并关系；要回到合并前，请在提交历史中选择目标提交并重置", len(head.Parents)))
			return nil
		}
	}
	resolved, err := s.resolveCommitReadOnly(ctx, loc.Path, targetOID)
	if err != nil {
		return err
	}
	if resolved == "" || resolved != targetOID {
		return problemf(ErrNotFound, "目标提交不存在: %s", shortOID(targetOID))
	}
	state.targetOID = resolved
	state.targetSubject = s.readCommitSubjectBestEffort(ctx, loc.Path, resolved)
	return nil
}

func (s *Service) readUndoDraft(loc WorktreeLocation, message string) *undoDraftState {
	draft := &undoDraftState{message: message, stored: s.storedCommitDraft(loc.RepositoryID, loc.WorktreeID)}
	subject, body := splitCommitMessage(message)
	switch {
	case s.requireWorkbenchCollab() != nil || len(message) > MaxCommitDraftBytes || !utf8.ValidString(message):
		draft.state = UndoDraftUnavailable
	case strings.TrimSpace(draft.stored.Subject+draft.stored.Body) == "":
		draft.state = UndoDraftEmpty
	case draft.stored.Subject == subject && strings.TrimRight(draft.stored.Body, "\n") == body:
		draft.state = UndoDraftSame
	default:
		draft.state = UndoDraftConflict
	}
	return draft
}

// splitCommitMessage maps a commit message onto the draft's two fields.
func splitCommitMessage(message string) (subject, body string) {
	subject, body, _ = strings.Cut(strings.TrimRight(message, "\r\n"), "\n")
	return strings.TrimRight(subject, "\r"), strings.TrimLeft(body, "\r\n")
}

// readResetContent counts and fingerprints the uncommitted changes.
func (s *Service) readResetContent(ctx context.Context, loc WorktreeLocation, state *resetState) (StagingOverview, error) {
	content, overview, err := s.fingerprintContent(ctx, loc)
	if err != nil {
		return StagingOverview{}, err
	}
	state.content = content
	state.stagedCount = len(overview.Staged)
	discarded := make(map[string]bool)
	for _, entry := range overview.Staged {
		discarded[entry.Path] = true
	}
	for _, entry := range overview.Unstaged {
		if entry.Status == "?" {
			state.untrackedCount++
			continue
		}
		state.unstagedCount++
		if !isGitlinkEntry(entry) {
			discarded[entry.Path] = true
		}
	}
	if state.mode == ResetHard {
		for path := range discarded {
			state.discardedPaths = append(state.discardedPaths, path)
		}
		slices.Sort(state.discardedPaths)
	}
	return overview, nil
}

func isGitlinkEntry(entry StagingEntry) bool {
	return entry.Identity.BaseMode == gitlinkMode || entry.Identity.TargetMode == gitlinkMode
}

func (s *Service) fingerprintContent(ctx context.Context, loc WorktreeLocation) (resetContent, StagingOverview, error) {
	indexDigest, indexTree, _, err := s.readFullIndexTree(ctx, loc.Path)
	if err != nil {
		return resetContent{}, StagingOverview{}, err
	}
	overview, err := s.inspectStagingLocked(ctx, loc)
	if err != nil {
		return resetContent{}, StagingOverview{}, err
	}
	content := resetContent{indexDigest: indexDigest, indexTree: indexTree, snapshotStaged: len(overview.Staged)}
	hash := sha256.New()
	for _, entry := range overview.Unstaged {
		if entry.Status == "?" {
			continue
		}
		writeStagingFingerprint(hash, entry)
		if !isGitlinkEntry(entry) {
			content.snapshotUnstaged++
		}
	}
	content.worktreeDigest = hex.EncodeToString(hash.Sum(nil))
	return content, overview, nil
}

// branchCheckoutsElsewhere refuses moving a branch that another worktree also
// has checked out: its files would silently stop matching its HEAD.
func (s *Service) branchCheckoutsElsewhere(ctx context.Context, r *repositoryState, loc WorktreeLocation, branch string) ([]Issue, error) {
	_, listed, err := s.currentTreesListed(ctx, r, nil)
	if err != nil {
		return nil, err
	}
	var issues []Issue
	for _, tree := range listed {
		if tree.ID != loc.WorktreeID && tree.Branch != nil && *tree.Branch == branch {
			issues = append(issues, Issue{Code: "branch_checked_out", Message: fmt.Sprintf("分支 %s 同时被工作树 %s 检出，移动它会影响另一处文件", branch, tree.Path)})
		}
	}
	return issues, nil
}

// pushedCommits tells which commits of a range a remote-tracking ref holds.
type pushedCommits struct {
	head     PushCheck
	unpushed map[string]bool // read only when head is unpushed
}

func (p pushedCommits) contains(oid string) bool {
	return p.head.State == PushPushed || p.head.State == PushUnpushed && !p.unpushed[oid]
}

func (p pushedCommits) count(total int) int {
	switch p.head.State {
	case PushPushed:
		return total
	case PushUnpushed:
		return total - len(p.unpushed)
	}
	return 0
}

// readPushedCommits classifies the commits headOID reaches and baseOID does
// not.
func (s *Service) readPushedCommits(ctx context.Context, r *repositoryState, headOID, baseOID string) (pushedCommits, error) {
	pushed := pushedCommits{head: s.checkPushed(ctx, r, headOID), unpushed: map[string]bool{}}
	if pushed.head.State != PushUnpushed {
		return pushed, nil
	}
	data, err := s.git(ctx, r.entry.AnchorPath, "rev-list", headOID, "^"+baseOID, "--not", "--remotes")
	if err != nil {
		return pushed, err
	}
	for _, oid := range strings.Fields(string(data)) {
		pushed.unpushed[oid] = true
	}
	return pushed, nil
}

// describeResetGraph lists the commits leaving and joining the branch, which
// of the leaving ones are pushed and which other local branches keep HEAD.
func (s *Service) describeResetGraph(ctx context.Context, r *repositoryState, state *resetState) error {
	anchor := r.entry.AnchorPath
	leaving, err := s.listCommits(ctx, anchor, state.headOID, "^"+state.targetOID)
	if err != nil {
		return err
	}
	if state.joining, err = s.listCommits(ctx, anchor, state.targetOID, "^"+state.headOID); err != nil {
		return err
	}
	if state.otherBranches, state.otherBranchesMore, err = s.branchesContaining(ctx, anchor, state.headOID, "refs/heads/", state.branch); err != nil {
		return err
	}

	classification, err := s.readPushedCommits(ctx, r, state.headOID, state.targetOID)
	if err != nil {
		return err
	}
	state.push = classification.head
	state.leaving = ResetCommitList{Total: leaving.Total, Pushed: classification.count(leaving.Total), Items: make([]ResetCommit, 0, len(leaving.Items))}
	classified := false
	for _, commit := range leaving.Items {
		pushed := classification.contains(commit.Hash)
		if pushed && state.push.State == PushUnpushed && !classified {
			classified = true
			state.push = s.checkPushed(ctx, r, commit.Hash)
		}
		state.leaving.Items = append(state.leaving.Items, ResetCommit{
			Hash: commit.Hash, Subject: commit.Subject, Author: commit.Author, CommittedAt: commit.CommittedAt, Pushed: pushed,
		})
	}
	return nil
}

// describeResetUpstream compares the target with the branch's upstream. Commits
// that leave the branch but stay there come back with the next pull.
func (s *Service) describeResetUpstream(ctx context.Context, anchor string, state *resetState) error {
	if state.leaving.Pushed == 0 {
		return nil
	}
	b, err := s.readBranch(ctx, anchor, state.branch)
	if err != nil || b.upstreamCommit == "" {
		return err
	}
	ahead, behind, err := s.aheadBehind(ctx, anchor, state.targetOID, b.upstreamCommit)
	if err != nil {
		return err
	}
	// What the old HEAD lacked as well does not leave with this reset.
	data, err := s.git(ctx, anchor, "rev-list", "--count", b.upstreamCommit, "^"+state.targetOID, "^"+state.headOID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(data)) == strconv.Itoa(behind) {
		return nil
	}
	state.upstream = resetUpstream{name: b.upstreamShort, diverges: ahead > 0}
	return nil
}

func (st *resetState) warn() {
	add := func(code, message string) {
		st.warnings = append(st.warnings, Issue{Code: code, Message: message})
	}
	switch {
	case st.leaving.Pushed > 0:
		where := ""
		if len(st.push.Branches) > 0 {
			where = "（" + strings.Join(st.push.Branches, "、") + "）"
		}
		message := fmt.Sprintf("移出的提交中有 %d 个已推送到远端%s。重置只移动本地分支，远端不会撤回", st.leaving.Pushed, where)
		if st.kind == GitOpUndoCommit {
			message = fmt.Sprintf("该提交已推送到远端%s。撤销只移动本地分支，远端上的提交不会撤回", where)
		}
		switch {
		case st.upstream.name == "":
		case st.upstream.diverges:
			message += fmt.Sprintf("；之后本地与 %s 分叉，普通推送会被拒绝", st.upstream.name)
		default:
			message += fmt.Sprintf("；之后本地分支只会落后于 %s，普通拉取或快进会把这些提交带回来。要重写它们，请先提交新内容，不要拉取", st.upstream.name)
		}
		add("pushed", message+"。要在远端抵消改动，请改用还原提交 (Revert)")
	case st.leaving.Total > 0 && st.push.State == PushUnknown:
		add("push_unknown", "无法确认移出的提交是否已推送，请按已推送处理：远端不会随本地重置撤回")
	}
	if st.leaving.Total > 0 && len(st.otherBranches) > 0 {
		names := strings.Join(st.otherBranches, "、")
		if st.otherBranchesMore > 0 {
			names += fmt.Sprintf(" 等另外 %d 个", st.otherBranchesMore)
		}
		add("other_branches", fmt.Sprintf("当前 HEAD 仍被其他本地分支引用：%s；这些分支不会移动", names))
	}
	if st.joining.Total > 0 {
		add("joining", fmt.Sprintf("目标提交不是当前分支的祖先，重置后分支会同时带入 %d 个原本不在其中的提交", st.joining.Total))
	}
	if st.draft != nil && st.draft.state == UndoDraftUnavailable {
		add("draft_unavailable", "原提交说明无法写入提交草稿，撤销后请从结果中复制")
	}
	if len(st.sessions) > 0 {
		effect := "文件内容不变，但它们会看到新的 HEAD 与暂存状态"
		if st.mode == ResetHard {
			effect = "它们正在读写的文件可能被改写"
		}
		add(issueSessions, fmt.Sprintf("有 %d 个运行中的会话；它们不会被关闭，%s", len(st.sessions), effect))
	}
}
