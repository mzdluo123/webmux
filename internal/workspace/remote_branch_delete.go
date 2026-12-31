package workspace

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/session"
)

// RemoteBranchTracker is a local branch whose upstream is the remote branch,
// and the worktrees that have it checked out.
type RemoteBranchTracker struct {
	Branch        string
	WorktreePaths []string
}

// RemoteBranchDeletePreview shows what deleting one remote branch does.
// ExpectedOID is its commit as last fetched, the only one the deletion
// accepts. Unmerged lists commits no other branch or tag here holds, nil when
// the commit is missing locally. Local branches are never deleted. With
// blockers ConfirmationID is empty and ExpiresAt nil.
type RemoteBranchDeletePreview struct {
	ConfirmationID string
	ExpiresAt      *time.Time
	Remote         string
	PushURL        string
	Target         string
	TrackingRef    string
	ExpectedOID    string
	Unmerged       *CommitList
	Trackers       []RemoteBranchTracker
	Protection     string
	LastFetchedAt  *time.Time
	Sessions       []session.Info
	Blockers       []Issue
	Warnings       []Issue
}

// RemoteBranchDeleteRequest executes a deletion preview. AcknowledgeDelete is
// always required, AcknowledgeUnmerged when commits only the branch holds, or
// unknown ones, would lose it, and AcknowledgeSessions with running sessions.
type RemoteBranchDeleteRequest struct {
	RepositoryID        string
	WorktreeID          string
	ConfirmationID      string
	ClientRequestID     string
	AcknowledgeDelete   bool
	AcknowledgeUnmerged bool
	AcknowledgeSessions bool
}

type remoteBranchDeleteState struct {
	update     remoteUpdate
	unmerged   *CommitList
	trackers   []RemoteBranchTracker
	protection string
	sessions   []session.Info
	blockers   []Issue
	warnings   []Issue
}

func (state *remoteBranchDeleteState) block(code, message string) {
	state.blockers = append(state.blockers, Issue{Code: code, Message: message})
}

// PreviewRemoteBranchDelete reads local refs only, as PreviewForcePush does.
// trackingRef is a full refs/remotes/ name.
func (s *Service) PreviewRemoteBranchDelete(ctx context.Context, repositoryID, trackingRef string) (RemoteBranchDeletePreview, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	r, err := s.repository(repositoryID)
	if err != nil {
		return RemoteBranchDeletePreview{}, err
	}
	if err := acquire(ctx, r); err != nil {
		return RemoteBranchDeletePreview{}, err
	}
	defer release(r)
	state, err := s.remoteBranchDeleteState(ctx, r, trackingRef)
	if err != nil {
		return RemoteBranchDeletePreview{}, err
	}
	u := state.update
	preview := RemoteBranchDeletePreview{
		Remote: u.remote, PushURL: redactURL(u.destination.url), Target: u.target, TrackingRef: trackingRef, ExpectedOID: u.expected,
		Unmerged: state.unmerged, Trackers: state.trackers, Protection: state.protection, LastFetchedAt: lastFetched(r.entry.CommonDir),
		Sessions: state.sessions, Blockers: state.blockers, Warnings: state.warnings,
	}
	if len(state.blockers) != 0 {
		return preview, nil
	}
	id, expires, err := s.confirm(confirmation{purpose: purposeRemoteBranchDelete, repositoryID: repositoryID, remoteBranchDelete: &state})
	if err != nil {
		return RemoteBranchDeletePreview{}, err
	}
	preview.ConfirmationID, preview.ExpiresAt = id, &expires
	return preview, nil
}

func (s *Service) remoteBranchDeleteState(ctx context.Context, r *repositoryState, trackingRef string) (remoteBranchDeleteState, error) {
	state := remoteBranchDeleteState{trackers: []RemoteBranchTracker{}, sessions: []session.Info{}, blockers: []Issue{}, warnings: []Issue{}}
	state.update.trackingRef = trackingRef
	if !strings.HasPrefix(trackingRef, "refs/remotes/") || !plainRevision(trackingRef) {
		return state, problemf(ErrInvalid, "需要完整的远程跟踪引用")
	}
	repository, err := s.currentWorktrees(ctx, r)
	if err != nil {
		return state, err
	}
	anchor, u := r.entry.AnchorPath, &state.update
	if u.expected, err = s.readRef(ctx, anchor, trackingRef); err != nil {
		return state, err
	}
	if u.expected == "" {
		return state, problemf(ErrNotFound, "远端分支在本地没有记录: %s", strings.TrimPrefix(trackingRef, "refs/remotes/"))
	}
	u.remote, u.target, err = s.trackedBranch(ctx, anchor, trackingRef)
	switch {
	case errors.Is(err, errNoTracking):
		state.block(issueRemote, "无法从远程的获取配置确定它对应哪个远端分支，请在终端操作")
		return state, nil
	case err != nil:
		return state, err
	}
	if u.destination, err = s.readPushDestination(ctx, anchor, u.remote); err != nil {
		return state, err
	}
	state.blockers = append(state.blockers, u.destination.blockers...)
	state.warnings = append(state.warnings, u.destination.warnings...)

	var known bool
	if state.protection, known, err = s.remoteProtection(ctx, anchor, u.remote, u.target, trackingRef); err != nil {
		return state, err
	}
	switch state.protection {
	case ProtectedDefault:
		state.block("protected", u.name()+" 是远端的默认分支，不能在这里删除")
	case ProtectedByName:
		state.block("protected", u.target+" 通常是受保护的共享分支，不能在这里删除；确有需要请在终端或托管平台操作")
	default:
		if !known {
			state.warnings = append(state.warnings, defaultUnknownWarning(u.remote))
		}
	}

	if u.available, err = s.hasCommit(ctx, anchor, u.expected); err != nil {
		return state, err
	}
	if u.available {
		unmerged, err := s.listCommitsLimit(ctx, anchor, maxPushListedCommits, u.expected, "--not",
			"--branches", "--tags", "--exclude="+strings.TrimPrefix(trackingRef, "refs/remotes/"), "--remotes")
		if err != nil {
			return state, err
		}
		state.unmerged = &unmerged
	} else {
		state.warnings = append(state.warnings, Issue{Code: "remote_unknown", Message: "本地没有远端提交 " + shortOID(u.expected) + "，无法判断是否已合并，也无法为它保存恢复引用；建议先获取远程"})
	}
	if err := s.findTrackers(ctx, anchor, repository, &state); err != nil {
		return state, err
	}
	return state, ctx.Err()
}

func (s *Service) findTrackers(ctx context.Context, anchor string, repository Repository, state *remoteBranchDeleteState) error {
	data, err := s.git(ctx, anchor, "for-each-ref", "--format=%(refname:lstrip=2)%00%(upstream)", "refs/heads/")
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		name, upstream, _ := strings.Cut(line, "\x00")
		if name == "" || upstream != state.update.trackingRef {
			continue
		}
		tracker := RemoteBranchTracker{Branch: name, WorktreePaths: []string{}}
		for _, tree := range repository.Worktrees {
			if tree.Branch != nil && *tree.Branch == name {
				tracker.WorktreePaths = append(tracker.WorktreePaths, tree.Path)
				state.sessions = append(state.sessions, s.runningSessions(tree.Path)...)
			}
		}
		state.trackers = append(state.trackers, tracker)
	}
	return nil
}

// errNoTracking: no configured fetch refspec, or more than one, produces a
// remote-tracking ref.
var errNoTracking = errors.New("no unique source for tracking ref")

// trackedBranch finds which branch of which remote the fetch refspecs store in
// trackingRef; the ref's name alone does not say it.
func (s *Service) trackedBranch(ctx context.Context, anchor, trackingRef string) (remote, target string, err error) {
	stdout, run := s.runGit(ctx, anchor, nil, "config", "-z", "--get-regexp", `^remote\..*\.fetch$`)
	if run.ctxErr != nil {
		return "", "", run.ctxErr
	}
	for entry := range strings.SplitSeq(stdout.String(), "\x00") {
		key, spec, ok := strings.Cut(entry, "\n")
		if !ok {
			continue
		}
		source, ok := refspecSource(strings.TrimPrefix(spec, "+"), trackingRef)
		if !ok {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".fetch")
		branch, onBranch := strings.CutPrefix(source, "refs/heads/")
		if !onBranch || remote != "" && (remote != name || target != branch) {
			return "", "", errNoTracking
		}
		remote, target = name, branch
	}
	if remote == "" {
		return "", "", errNoTracking
	}
	return remote, target, nil
}

// refspecSource maps ref back through a "source:destination" refspec.
func refspecSource(spec, ref string) (string, bool) {
	source, destination, ok := strings.Cut(spec, ":")
	if !ok || strings.HasPrefix(spec, "^") {
		return "", false
	}
	before, after, pattern := strings.Cut(destination, "*")
	if !pattern {
		return source, destination == ref
	}
	if len(ref) < len(before)+len(after) || !strings.HasPrefix(ref, before) || !strings.HasSuffix(ref, after) {
		return "", false
	}
	return strings.Replace(source, "*", ref[len(before):len(ref)-len(after)], 1), true
}

// DeleteRemoteBranch deletes the previewed remote branch while it still is at
// the previewed commit. Local branches and their configuration stay.
func (s *Service) DeleteRemoteBranch(ctx context.Context, req RemoteBranchDeleteRequest) (RemoteUpdateResult, error) {
	reqHash := hashOperationRequest(
		GitOpRemoteBranchDelete, req.RepositoryID, req.WorktreeID, req.ConfirmationID,
		fmtBool(req.AcknowledgeDelete), fmtBool(req.AcknowledgeUnmerged), fmtBool(req.AcknowledgeSessions),
	)
	return runIdempotentOperation(
		ctx, s, req.RepositoryID, req.ClientRequestID, GitOpRemoteBranchDelete, reqHash,
		func(op GitOperation) (RemoteUpdateResult, error) {
			return s.replayRemoteUpdate(req.RepositoryID, op)
		},
		func(opID string) (RemoteUpdateResult, error) {
			return s.deleteRemoteBranchOnce(ctx, req, opID, reqHash)
		},
	)
}

func (s *Service) deleteRemoteBranchOnce(ctx context.Context, req RemoteBranchDeleteRequest, opID, reqHash string) (RemoteUpdateResult, error) {
	c, ok := s.takeConfirmation(req.ConfirmationID, purposeRemoteBranchDelete, req.RepositoryID, "")
	if !ok || c.remoteBranchDelete == nil {
		return RemoteUpdateResult{}, problemf(ErrStale, "确认已失效，请重新核对")
	}
	r, err := s.repository(req.RepositoryID)
	if err != nil {
		return RemoteUpdateResult{}, err
	}
	state, err := s.recheckRemoteBranchDelete(ctx, r, c.remoteBranchDelete)
	if err != nil {
		return RemoteUpdateResult{}, err
	}
	switch {
	case !req.AcknowledgeDelete:
		return RemoteUpdateResult{}, problemf(ErrBlocked, "请先确认删除远端分支")
	case (state.unmerged == nil || state.unmerged.Total != 0) && !req.AcknowledgeUnmerged:
		return RemoteUpdateResult{}, problemf(ErrBlocked, "远端分支含有未合并或无法核对的提交，请先确认")
	case len(state.sessions) != 0 && !req.AcknowledgeSessions:
		return RemoteUpdateResult{}, problemf(ErrBlocked, "跟踪该分支的工作树中有运行中的会话，请先确认")
	}
	return s.runRemoteUpdate(ctx, r, state.update, GitOperation{
		ID: opID, RepositoryID: req.RepositoryID, WorktreeID: req.WorktreeID, ClientRequestID: req.ClientRequestID,
		RequestHash: reqHash, Kind: GitOpRemoteBranchDelete, ConfirmationID: req.ConfirmationID,
		Summary: "正在删除远端分支 " + state.update.name(),
	})
}

func (s *Service) recheckRemoteBranchDelete(ctx context.Context, r *repositoryState, confirmed *remoteBranchDeleteState) (remoteBranchDeleteState, error) {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if err := acquire(ctx, r); err != nil {
		return remoteBranchDeleteState{}, err
	}
	defer release(r)
	current, err := s.remoteBranchDeleteState(ctx, r, confirmed.update.trackingRef)
	if err != nil {
		return remoteBranchDeleteState{}, staleRemoteUpdate(err)
	}
	// A commit another branch held at the preview may now be held by this one
	// alone.
	merged := func(l *CommitList) bool { return l != nil && l.Total == 0 }
	return current, verifyRemoteUpdate(confirmed.update, current.update, current.blockers,
		merged(confirmed.unmerged) == merged(current.unmerged) && sameSessions(confirmed.sessions, current.sessions))
}
