package workspace

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

// ForcePushPreview shows what replacing a diverged branch's upstream does.
// ExpectedOID is the upstream commit as last fetched, the only one the push
// will replace. Replaced is nil when that commit is missing locally, so its
// history is unknown. Tags name local tags on replaced commits; they stay. A
// Protection needs the branch name typed. With blockers ConfirmationID is
// empty and ExpiresAt nil.
type ForcePushPreview struct {
	ConfirmationID string
	ExpiresAt      *time.Time
	Branch         string
	Commit         string
	Remote         string
	PushURL        string
	Target         string
	ExpectedOID    string
	Replaced       *CommitList
	Pushing        CommitList
	Tags           []string
	TagsMore       int
	Protection     string
	LastFetchedAt  *time.Time
	Sessions       []session.Info
	Blockers       []Issue
	Warnings       []Issue
}

// ForcePushRequest executes a force push preview. AcknowledgeReplaced is
// always required, AcknowledgeUnknown when the replaced commits are unknown,
// AcknowledgeSessions with running sessions and BranchName, the target's exact
// name, for a protected branch.
type ForcePushRequest struct {
	RepositoryID        string
	WorktreeID          string
	ConfirmationID      string
	ClientRequestID     string
	AcknowledgeReplaced bool
	AcknowledgeUnknown  bool
	AcknowledgeSessions bool
	BranchName          string
}

// forcePushState is what a preview shows and its execution rechecks.
type forcePushState struct {
	branch     string
	update     remoteUpdate
	replaced   *CommitList
	pushing    CommitList
	tags       []string
	tagsMore   int
	protection string
	sessions   []session.Info
	blockers   []Issue
	warnings   []Issue
}

func (state *forcePushState) block(code, message string) {
	state.blockers = append(state.blockers, Issue{Code: code, Message: message})
}

// PreviewForcePush reads local refs only: the user decides on what the last
// fetch showed, and the lease makes Git refuse anything newer.
func (s *Service) PreviewForcePush(ctx context.Context, repositoryID, branch string) (ForcePushPreview, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	r, err := s.repository(repositoryID)
	if err != nil {
		return ForcePushPreview{}, err
	}
	if err := acquire(ctx, r); err != nil {
		return ForcePushPreview{}, err
	}
	defer release(r)
	state, err := s.forcePushState(ctx, r, branch)
	if err != nil {
		return ForcePushPreview{}, err
	}
	u := state.update
	preview := ForcePushPreview{
		Branch: branch, Commit: u.commit, Remote: u.remote, PushURL: redactURL(u.destination.url), Target: u.target,
		ExpectedOID: u.expected, Replaced: state.replaced, Pushing: state.pushing, Tags: state.tags, TagsMore: state.tagsMore,
		Protection: state.protection, LastFetchedAt: lastFetched(r.entry.CommonDir), Sessions: state.sessions,
		Blockers: state.blockers, Warnings: state.warnings,
	}
	if len(state.blockers) != 0 {
		return preview, nil
	}
	id, expires, err := s.confirm(confirmation{purpose: purposeForcePush, repositoryID: repositoryID, forcePush: &state})
	if err != nil {
		return ForcePushPreview{}, err
	}
	preview.ConfirmationID, preview.ExpiresAt = id, &expires
	return preview, nil
}

func (s *Service) forcePushState(ctx context.Context, r *repositoryState, branch string) (forcePushState, error) {
	state := forcePushState{branch: branch, pushing: CommitList{Items: []Commit{}}, tags: []string{}, sessions: []session.Info{}, blockers: []Issue{}, warnings: []Issue{}}
	if err := s.verifyIdentity(ctx, r); err != nil {
		return state, err
	}
	anchor := r.entry.AnchorPath
	b, err := s.readBranch(ctx, anchor, branch)
	if err != nil {
		return state, err
	}
	target, onBranch := strings.CutPrefix(b.merge, "refs/heads/")
	if b.upstream == "" || b.remote == "" || b.remote == "." || !onBranch {
		state.block(issueUpstream, "分支没有上游远端分支，没有可替换的内容；请使用普通推送")
		return state, nil
	}
	state.update = remoteUpdate{remote: b.remote, target: target, trackingRef: b.upstream, commit: b.commit}
	u := &state.update
	if u.expected, err = s.readRef(ctx, anchor, b.upstream); err != nil {
		return state, err
	}
	if u.expected == "" {
		state.block(issueGone, "本地没有上游 "+b.upstreamShort+" 的记录，请先获取远程")
		return state, nil
	}
	if u.destination, err = s.readPushDestination(ctx, anchor, b.remote); err != nil {
		return state, err
	}
	state.blockers = append(state.blockers, u.destination.blockers...)
	state.warnings = append(state.warnings, u.destination.warnings...)

	if u.available, err = s.hasCommit(ctx, anchor, u.expected); err != nil {
		return state, err
	}
	if u.available {
		if err := s.describeReplaced(ctx, anchor, b, &state); err != nil {
			return state, err
		}
	} else {
		state.warnings = append(state.warnings, Issue{Code: "remote_unknown", Message: "本地没有远端提交 " + shortOID(u.expected) + "，无法列出将被替换的提交，也无法为它保存恢复引用；建议先获取远程"})
		// Only what no other remote branch holds; walking from the missing
		// commit would fail.
		if state.pushing, err = s.listCommitsLimit(ctx, anchor, maxPushListedCommits, b.commit, "--not",
			"--exclude="+strings.TrimPrefix(b.upstream, "refs/remotes/"), "--remotes"); err != nil {
			return state, err
		}
	}
	if err := s.describeForcePush(ctx, r, b, &state); err != nil {
		return state, err
	}
	return state, ctx.Err()
}

// describeReplaced lists both sides and refuses a branch that did not diverge.
func (s *Service) describeReplaced(ctx context.Context, anchor string, b localBranch, state *forcePushState) error {
	expected := state.update.expected
	replaced, err := s.listCommitsLimit(ctx, anchor, maxPushListedCommits, expected, "^"+b.commit)
	if err != nil {
		return err
	}
	state.replaced = &replaced
	if state.pushing, err = s.listCommitsLimit(ctx, anchor, maxPushListedCommits, b.commit, "^"+expected); err != nil {
		return err
	}
	switch {
	case replaced.Total == 0 && state.pushing.Total == 0:
		state.block(issueSame, "分支已与上游同步，没有可推送的提交")
	case replaced.Total == 0:
		state.block("not_diverged", "分支没有与上游分叉，请使用普通推送")
	case state.pushing.Total == 0:
		state.block("not_diverged", fmt.Sprintf("分支落后上游 %d 个提交且没有自己的提交，没有可推送的内容", replaced.Total))
	}
	tags, err := s.git(ctx, anchor, "for-each-ref", "--merged="+expected, "--no-merged="+b.commit, "--format=%(refname:lstrip=2)", "refs/tags/")
	if err != nil {
		return err
	}
	for name := range strings.SplitSeq(string(tags), "\n") {
		switch {
		case name == "":
		case len(state.tags) == maxPushBranches:
			state.tagsMore++
		default:
			state.tags = append(state.tags, name)
		}
	}
	return nil
}

func (s *Service) describeForcePush(ctx context.Context, r *repositoryState, b localBranch, state *forcePushState) error {
	anchor, u := r.entry.AnchorPath, state.update
	warn := func(code, message string) {
		state.warnings = append(state.warnings, Issue{Code: code, Message: message})
	}
	var known bool
	var err error
	if state.protection, known, err = s.remoteProtection(ctx, anchor, u.remote, u.target, u.trackingRef); err != nil {
		return err
	}
	switch state.protection {
	case ProtectedDefault:
		warn("protected", u.name()+" 是远端的默认分支，改写它会影响所有协作者；服务器也可能直接拒绝")
	case ProtectedByName:
		warn("protected", u.target+" 通常是受保护的共享分支，改写它会影响所有协作者；服务器也可能直接拒绝")
	default:
		if !known {
			state.warnings = append(state.warnings, defaultUnknownWarning(u.remote))
		}
	}
	if shallow, err := s.git(ctx, anchor, "rev-parse", "--is-shallow-repository"); err != nil {
		return err
	} else if outputLine(shallow) == "true" {
		warn("shallow", "这是浅克隆，提交列表可能不完整")
	}
	if b.pushRemote != "" && b.pushRemote != b.remote {
		warn(issuePushRemote, fmt.Sprintf("WebMux 更新上游 %s；你配置的默认推送远程 %s 不受影响", b.remote, b.pushRemote))
	}
	repository, err := s.currentWorktrees(ctx, r)
	if err != nil {
		return err
	}
	for _, tree := range repository.Worktrees {
		if tree.Branch != nil && *tree.Branch == b.name {
			state.sessions = append(state.sessions, s.runningSessions(tree.Path)...)
		}
	}
	return nil
}

// ForcePush replaces the previewed upstream commit with the previewed local
// one. Like Push it leaves the repository gate before talking to the remote. A
// remote that moved, refused or did not answer is a result, not an error, and
// is never retried.
func (s *Service) ForcePush(ctx context.Context, req ForcePushRequest) (RemoteUpdateResult, error) {
	reqHash := hashOperationRequest(
		GitOpForcePush, req.RepositoryID, req.WorktreeID, req.ConfirmationID, req.BranchName,
		fmtBool(req.AcknowledgeReplaced), fmtBool(req.AcknowledgeUnknown), fmtBool(req.AcknowledgeSessions),
	)
	return runIdempotentOperation(
		ctx, s, req.RepositoryID, req.ClientRequestID, GitOpForcePush, reqHash,
		func(op GitOperation) (RemoteUpdateResult, error) {
			return s.replayRemoteUpdate(req.RepositoryID, op)
		},
		func(opID string) (RemoteUpdateResult, error) {
			return s.forcePushOnce(ctx, req, opID, reqHash)
		},
	)
}

func (s *Service) forcePushOnce(ctx context.Context, req ForcePushRequest, opID, reqHash string) (RemoteUpdateResult, error) {
	c, ok := s.takeConfirmation(req.ConfirmationID, purposeForcePush, req.RepositoryID, "")
	if !ok || c.forcePush == nil {
		return RemoteUpdateResult{}, problemf(ErrStale, "确认已失效，请重新核对")
	}
	r, err := s.repository(req.RepositoryID)
	if err != nil {
		return RemoteUpdateResult{}, err
	}
	state, err := s.recheckForcePush(ctx, r, c.forcePush)
	if err != nil {
		return RemoteUpdateResult{}, err
	}
	switch {
	case !req.AcknowledgeReplaced:
		return RemoteUpdateResult{}, problemf(ErrBlocked, "请先确认将被替换的远端提交")
	case !state.update.available && !req.AcknowledgeUnknown:
		return RemoteUpdateResult{}, problemf(ErrBlocked, "远端提交未知，请先确认其内容无法列出也无法恢复")
	case len(state.sessions) != 0 && !req.AcknowledgeSessions:
		return RemoteUpdateResult{}, problemf(ErrBlocked, "分支的工作树中有运行中的会话，请先确认")
	case state.protection != "" && req.BranchName != state.update.target:
		return RemoteUpdateResult{}, problemf(ErrBlocked, "请输入完整的远端分支名 %s 以确认改写", state.update.target)
	}
	return s.runRemoteUpdate(ctx, r, state.update, GitOperation{
		ID: opID, RepositoryID: req.RepositoryID, WorktreeID: req.WorktreeID, ClientRequestID: req.ClientRequestID,
		RequestHash: reqHash, Kind: GitOpForcePush, ConfirmationID: req.ConfirmationID,
		Summary: "正在更新远端分支 " + state.update.name(), Preview: GitOperationPreview{Branch: state.branch},
	})
}

func (s *Service) recheckForcePush(ctx context.Context, r *repositoryState, confirmed *forcePushState) (forcePushState, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if err := acquire(ctx, r); err != nil {
		return forcePushState{}, err
	}
	defer release(r)
	current, err := s.forcePushState(ctx, r, confirmed.branch)
	if err != nil {
		return forcePushState{}, staleRemoteUpdate(err)
	}
	return current, verifyRemoteUpdate(confirmed.update, current.update, current.blockers, confirmed.protection == current.protection && sameSessions(confirmed.sessions, current.sessions))
}

// staleRemoteUpdate turns a branch that vanished since the preview into a
// request to look again.
func staleRemoteUpdate(err error) error {
	if kind := errorKind(err); kind == ErrInvalid || kind == ErrNotFound {
		return problemf(ErrStale, "%v；请重新核对", err)
	}
	return err
}

// verifyRemoteUpdate refuses an update that is no longer the one confirmed.
func verifyRemoteUpdate(confirmed, current remoteUpdate, blockers []Issue, sameRisks bool) error {
	switch {
	case confirmed.expected != current.expected:
		return problemf(ErrStale, "远端分支 %s 在本地的记录已从 %s 变为 %s，请重新核对", confirmed.name(), shortOID(confirmed.expected), firstNonEmpty(shortOID(current.expected), "不存在"))
	case confirmed.commit != current.commit || confirmed.remote != current.remote || confirmed.target != current.target || confirmed.trackingRef != current.trackingRef:
		return problemf(ErrStale, "本地分支或它的上游已变化，请重新核对")
	case confirmed.destination.url != current.destination.url || confirmed.destination.submodules != current.destination.submodules:
		return problemf(ErrStale, "远程 %s 的推送配置已变化，请重新核对", confirmed.remote)
	case len(blockers) != 0:
		return problemf(ErrBlocked, "操作被最新状态阻止：%s；请重新核对", issueMessages(blockers))
	case confirmed.available != current.available || !sameRisks:
		return problemf(ErrStale, "会话或分支保护状态已变化，请重新核对")
	}
	return nil
}
