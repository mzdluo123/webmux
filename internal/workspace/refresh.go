package workspace

import (
	"context"
	"strings"
	"time"
)

const (
	branchFetchTimeout        = 30 * time.Second
	recentBranchRefreshWindow = 15 * time.Second
)

type branchUpstream struct {
	remote string
	merge  string
	ref    string
}

type branchRefreshKey struct {
	repositoryID string
	branch       string
}

type branchRefreshFlight struct {
	done      chan struct{}
	result    BranchBaseRefresh
	remoteURL string
	err       error
}

type recentBranchRefresh struct {
	result    BranchBaseRefresh
	remoteURL string
	fetchedAt time.Time
}

// RefreshBranchBase fetches the selected local branch's configured upstream, or
// when branch names a remote-tracking branch (or a remote exists for the ref),
// fetches that remote and resolves the selected branch. Concurrent refreshes
// for the same repository and branch share one in-flight fetch. Network
// failures degrade to the local tip so worktree creation remains usable.
func (s *Service) RefreshBranchBase(ctx context.Context, repositoryID, branch string) (BranchBaseRefresh, error) {
	return s.refreshBranchBase(ctx, repositoryID, branch, true)
}

func (s *Service) refreshBranchBase(ctx context.Context, repositoryID, branch string, recordRecent bool) (BranchBaseRefresh, error) {
	if branch == "" || strings.ContainsRune(branch, '\x00') {
		return BranchBaseRefresh{}, problemf(ErrInvalid, "请选择明确的分支")
	}
	key := branchRefreshKey{repositoryID: repositoryID, branch: branch}
	s.mu.Lock()
	if s.branchRefreshes == nil {
		s.branchRefreshes = make(map[branchRefreshKey]*branchRefreshFlight)
	}
	flight := s.branchRefreshes[key]
	if flight == nil {
		flight = &branchRefreshFlight{done: make(chan struct{})}
		s.branchRefreshes[key] = flight
		runCtx := context.WithoutCancel(ctx)
		go func() {
			defer close(flight.done)
			flight.result, flight.remoteURL, flight.err = s.refreshBranchBaseOnce(runCtx, repositoryID, branch)
			s.mu.Lock()
			if s.branchRefreshes[key] == flight {
				delete(s.branchRefreshes, key)
			}
			s.mu.Unlock()
		}()
	}
	s.mu.Unlock()
	select {
	case <-flight.done:
		if recordRecent && flight.err == nil && flight.result.FetchWarning == "" && flight.result.UpstreamHead != "" {
			s.recordRecentBranchRefresh(key, flight.result, flight.remoteURL)
		}
		return flight.result, flight.err
	case <-ctx.Done():
		return BranchBaseRefresh{}, ctx.Err()
	}
}

func (s *Service) recordRecentBranchRefresh(key branchRefreshKey, result BranchBaseRefresh, remoteURL string) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recentBranchRefreshes == nil {
		s.recentBranchRefreshes = make(map[branchRefreshKey]recentBranchRefresh)
	}
	for existingKey, entry := range s.recentBranchRefreshes {
		if now.Sub(entry.fetchedAt) > recentBranchRefreshWindow {
			delete(s.recentBranchRefreshes, existingKey)
		}
	}
	s.recentBranchRefreshes[key] = recentBranchRefresh{
		result:    result,
		remoteURL: remoteURL,
		fetchedAt: now,
	}
}

func (s *Service) reusableBranchRefresh(ctx context.Context, r *repositoryState, source upstreamSource) (BranchBaseRefresh, bool) {
	if source.branch == "" || source.remote == "" || source.upstreamHead == "" {
		return BranchBaseRefresh{}, false
	}
	key := branchRefreshKey{repositoryID: r.entry.ID, branch: source.branch}
	s.mu.Lock()
	entry, ok := s.recentBranchRefreshes[key]
	s.mu.Unlock()
	if !ok || time.Since(entry.fetchedAt) > recentBranchRefreshWindow {
		return BranchBaseRefresh{}, false
	}
	if entry.result.UpstreamHead != source.upstreamHead {
		return BranchBaseRefresh{}, false
	}
	remoteURL := s.remoteURL(ctx, r.entry.AnchorPath, source.remote)
	if remoteURL == "" || remoteURL != entry.remoteURL {
		return BranchBaseRefresh{}, false
	}
	return entry.result, true
}

func (s *Service) remoteURL(ctx context.Context, anchor, remote string) string {
	if remote == "" {
		return ""
	}
	data, err := s.git(ctx, anchor, "config", "--get", "remote."+remote+".url")
	if err != nil {
		return ""
	}
	return outputLine(data)
}

func (s *Service) refreshBranchBaseOnce(ctx context.Context, repositoryID, branch string) (BranchBaseRefresh, string, error) {
	readCtx, cancel := context.WithTimeout(ctx, readTimeout)
	result, upstream, anchor, remoteOnly, err := s.branchBaseTarget(readCtx, repositoryID, branch)
	cancel()
	if err != nil {
		return result, "", err
	}
	if remoteOnly {
		res, err := s.refreshRemoteTrackingBranch(ctx, repositoryID, anchor, branch, result, upstream)
		return res, s.remoteURL(ctx, anchor, upstream.remote), err
	}
	if upstream.ref == "" {
		return result, "", nil
	}

	timeout := s.fetchTimeout
	if timeout <= 0 {
		timeout = branchFetchTimeout
	}
	fetchCtx, fetchCancel := context.WithTimeout(ctx, timeout)
	fetchErr := s.fetchSingleBranch(fetchCtx, anchor, upstream.remote, upstream.merge, upstream.ref)
	fetchCancel()
	if fetchErr != nil {
		if ctx.Err() != nil {
			return result, "", fetchErr
		}
		result.FetchWarning = "上游刷新失败或已超时，保留本地基线；请重试"
		return result, "", nil
	}

	readCtx, cancel = context.WithTimeout(ctx, readTimeout)
	remote, useRemote, err := s.remoteBranchBase(readCtx, repositoryID, result.Base, upstream.ref)
	remoteURL := s.remoteURL(readCtx, anchor, upstream.remote)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return result, "", err
		}
		result.FetchWarning = "上游刷新后无法读取提交，保留本地基线；请重试"
		return result, "", nil
	}
	result.UpstreamHead = remote.Head
	if !useRemote {
		result.FetchWarning = "本地分支包含上游未有的提交，保留本地基线"
		return result, remoteURL, nil
	}
	result.Base = remote.Head
	result.BaseSubject = remote.Subject
	result.BaseSource = "remote"
	result.FetchWarning = ""
	return result, remoteURL, nil
}

func (s *Service) refreshRemoteTrackingBranch(ctx context.Context, repositoryID, anchor, branch string, result BranchBaseRefresh, upstream branchUpstream) (BranchBaseRefresh, error) {
	if upstream.remote == "" {
		if result.Base == "" {
			return result, problemf(ErrNotFound, "分支不存在")
		}
		result.FetchWarning = "该分支未配置远程仓库，保留本地基线"
		return result, nil
	}
	timeout := s.fetchTimeout
	if timeout <= 0 {
		timeout = branchFetchTimeout
	}
	remoteBranch := strings.TrimPrefix(branch, upstream.remote+"/")
	fetchCtx, fetchCancel := context.WithTimeout(ctx, timeout)
	fetchErr := s.fetchSingleBranch(fetchCtx, anchor, upstream.remote, "refs/heads/"+remoteBranch, upstream.ref)
	fetchCancel()
	if fetchErr != nil {
		if ctx.Err() != nil {
			return result, fetchErr
		}
		if result.Base == "" {
			return result, problemf(ErrNotFound, "分支不存在")
		}
		if isMissingRemoteRef(fetchErr) {
			result.FetchWarning = "远程分支已不存在，保留本地基线"
			return result, nil
		}
		result.FetchWarning = "上游刷新失败或已超时，保留本地基线；请重试"
		return result, nil
	}
	readCtx, cancel := context.WithTimeout(ctx, readTimeout)
	remote, found, err := s.readRefBase(readCtx, repositoryID, upstream.ref)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return result, err
		}
		if result.Base == "" {
			return result, err
		}
		result.FetchWarning = "上游刷新后无法读取提交，保留本地基线；请重试"
		return result, nil
	}
	if !found {
		if result.Base == "" {
			return result, problemf(ErrNotFound, "分支不存在")
		}
		result.FetchWarning = "远程分支已不存在，保留本地基线"
		return result, nil
	}
	result.Branch = branch
	result.Base = remote.Head
	result.BaseSubject = remote.Subject
	result.BaseSource = "remote"
	result.Upstream = branch
	result.UpstreamHead = remote.Head
	result.FetchWarning = ""
	return result, nil
}

// fetchSingleBranch refreshes only one remote branch into its remote-tracking
// ref instead of fetching and pruning every ref on the remote.
func (s *Service) fetchSingleBranch(ctx context.Context, anchor, remote, remoteRef, trackingRef string) error {
	if !strings.HasPrefix(remoteRef, "refs/") {
		remoteRef = "refs/heads/" + remoteRef
	}
	refspec := "+" + remoteRef + ":" + trackingRef
	_, err := s.git(ctx, anchor, "fetch", "--no-tags", "--recurse-submodules=no", "--end-of-options", remote, refspec)
	return err
}

func isMissingRemoteRef(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "couldn't find remote ref") || strings.Contains(msg, "could not find remote ref")
}

func (s *Service) branchBaseTarget(ctx context.Context, repositoryID, branch string) (BranchBaseRefresh, branchUpstream, string, bool, error) {
	result := BranchBaseRefresh{Branch: branch, BaseSource: "local"}
	r, err := s.repository(repositoryID)
	if err != nil {
		return result, branchUpstream{}, "", false, err
	}
	if err := acquire(ctx, r); err != nil {
		return result, branchUpstream{}, "", false, err
	}
	defer release(r)
	localRef := "refs/heads/" + branch
	if base, ok, err := s.readSingleRefBase(ctx, r.entry.AnchorPath, localRef); err != nil {
		return result, branchUpstream{}, "", false, err
	} else if ok {
		result.Base = base.Head
		result.BaseSubject = base.Subject
	}
	if result.Base == "" {
		remoteRef := "refs/remotes/" + branch
		if !strings.HasSuffix(remoteRef, "/HEAD") {
			if base, ok, err := s.readSingleRefBase(ctx, r.entry.AnchorPath, remoteRef); err != nil {
				return result, branchUpstream{}, "", false, err
			} else if ok {
				result.Base = base.Head
				result.BaseSubject = base.Subject
				result.BaseSource = "remote"
				result.Upstream = branch
				result.UpstreamHead = base.Head
			}
		}
		remote := s.configuredRemote(ctx, r.entry.AnchorPath, branch)
		if result.Base == "" && remote == "" {
			return result, branchUpstream{}, "", false, problemf(ErrNotFound, "本地分支不存在")
		}
		return result, branchUpstream{remote: remote, ref: remoteRef}, r.entry.AnchorPath, true, nil
	}

	data, err := s.git(ctx, r.entry.AnchorPath, "for-each-ref", "--format=%(upstream:short)%00%(upstream)", localRef)
	if err != nil {
		return result, branchUpstream{}, "", false, err
	}
	short, full, ok := strings.Cut(strings.TrimSuffix(string(data), "\n"), "\x00")
	if !ok || short == "" || full == "" {
		result.FetchWarning = "该分支未配置上游，保留本地基线"
		return result, branchUpstream{}, "", false, nil
	}
	result.Upstream = short
	remoteData, err := s.git(ctx, r.entry.AnchorPath, "config", "--get", "branch."+branch+".remote")
	if err != nil {
		return result, branchUpstream{}, "", false, err
	}
	mergeData, err := s.git(ctx, r.entry.AnchorPath, "config", "--get", "branch."+branch+".merge")
	if err != nil {
		return result, branchUpstream{}, "", false, err
	}
	upstream := branchUpstream{remote: outputLine(remoteData), merge: outputLine(mergeData), ref: full}
	if upstream.remote == "" || upstream.merge == "" {
		result.FetchWarning = "该分支的上游配置不完整，保留本地基线"
		return result, branchUpstream{}, "", false, nil
	}
	if upstream.remote == "." || !strings.HasPrefix(full, "refs/remotes/") {
		result.FetchWarning = "该分支的上游不是远程仓库，保留本地基线"
		return result, branchUpstream{}, "", false, nil
	}
	return result, upstream, r.entry.AnchorPath, false, nil
}

// configuredRemote matches the longest configured git remote prefix of branch
// ("origin/feature/x" -> "origin"). It returns "" when no remote matches.
func (s *Service) configuredRemote(ctx context.Context, anchor, branch string) string {
	data, err := s.git(ctx, anchor, "remote")
	if err != nil {
		return ""
	}
	best := ""
	for _, line := range strings.Split(string(data), "\n") {
		remote := strings.TrimSpace(line)
		if remote == "" {
			continue
		}
		if strings.HasPrefix(branch, remote+"/") && len(remote) < len(branch)-1 && len(remote) > len(best) {
			best = remote
		}
	}
	return best
}

// readSingleRefBase resolves one exact ref's commit OID and subject without
// scanning every worktree or branch in the repository.
func (s *Service) readSingleRefBase(ctx context.Context, anchor, ref string) (Base, bool, error) {
	data, err := s.git(ctx, anchor, "for-each-ref", "--count=1", "--format=%(objectname)%00%(contents:subject)", ref)
	if err != nil {
		return Base{}, false, err
	}
	line := strings.TrimSuffix(string(data), "\n")
	if line == "" {
		return Base{}, false, nil
	}
	oid, subject, _ := strings.Cut(line, "\x00")
	if oid == "" {
		return Base{}, false, nil
	}
	return Base{Name: ref, Head: oid, Subject: subject}, true, nil
}

func (s *Service) readRefBase(ctx context.Context, repositoryID, ref string) (Base, bool, error) {
	if strings.HasSuffix(ref, "/HEAD") {
		return Base{}, false, nil
	}
	r, err := s.repository(repositoryID)
	if err != nil {
		return Base{}, false, err
	}
	if err := acquire(ctx, r); err != nil {
		return Base{}, false, err
	}
	defer release(r)
	return s.readSingleRefBase(ctx, r.entry.AnchorPath, ref)
}

func (s *Service) remoteBranchBase(ctx context.Context, repositoryID, localOID, upstreamRef string) (Base, bool, error) {
	r, err := s.repository(repositoryID)
	if err != nil {
		return Base{}, false, err
	}
	if err := acquire(ctx, r); err != nil {
		return Base{}, false, err
	}
	defer release(r)
	candidate, found, err := s.readSingleRefBase(ctx, r.entry.AnchorPath, upstreamRef)
	if err != nil {
		return Base{}, false, err
	}
	if !found {
		return Base{}, false, problemf(ErrInternal, "上游跟踪引用不存在")
	}
	_, err = s.git(ctx, r.entry.AnchorPath, "merge-base", "--is-ancestor", localOID, candidate.Head)
	if err != nil && ctx.Err() != nil {
		return Base{}, false, err
	}
	return candidate, err == nil, nil
}
