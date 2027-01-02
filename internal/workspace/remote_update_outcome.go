package workspace

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// remoteReadTimeout bounds reading one remote ref back after a push whose
// answer did not settle the outcome.
const remoteReadTimeout = 30 * time.Second

// remoteUpdateOutcome is what became of one update.
type remoteUpdateOutcome struct {
	status string
	// reason explains an update that did not complete, credentials redacted.
	reason       string
	remoteStatus string
	failureKind  string
	remote       remoteTip
}

// remoteTip is where a remote branch was seen; without read it is unknown, and
// an empty oid means it does not exist.
type remoteTip struct {
	read bool
	oid  string
}

// connectionLost matches Git's messages for a connection that ended after the
// update may have been sent.
var connectionLost = regexp.MustCompile(`(?i)hung up|unexpected disconnect|early EOF|broken pipe|connection reset|RPC failed|connection (?:closed|timed out)|failed to report status|HTTP 5\d\d`)

func (s *Service) remoteUpdateOutcome(anchor string, u remoteUpdate, stdout, stderr string, failure *RemoteFailure) remoteUpdateOutcome {
	flag, summary, found := pushStatusLine(stdout, u.ref())
	reported := strings.TrimSpace(summary)
	switch {
	case found && flag != '!':
		return remoteUpdateOutcome{status: RemoteUpdateCompleted, remoteStatus: remoteOK, remote: remoteTip{read: true, oid: u.commit}}
	case found && strings.HasPrefix(reported, "[rejected]"):
		// Git compared the lease with what the server announced and sent
		// nothing.
		return remoteUpdateOutcome{status: RemoteUpdateMoved, remoteStatus: remoteRejected, failureKind: "stale", remote: s.readRemoteTip(anchor, u)}
	case found && strings.HasPrefix(reported, "[remote rejected]"):
		// The server's own comparison fails with a lock error when somebody
		// pushed between its announcement and the update.
		reason := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(reported, "[remote rejected]")), "("), ")")
		tip := s.readRemoteTip(anchor, u)
		if tip.read && tip.oid != u.expected {
			return remoteUpdateOutcome{status: RemoteUpdateMoved, remoteStatus: remoteRejected, failureKind: "stale", remote: tip}
		}
		return remoteUpdateOutcome{status: RemoteUpdateRejected, remoteStatus: remoteRejected, reason: remoteMessage(pushRejectedText, reason), remote: tip}
	case !found && failure != nil && (failure.Status == remoteAuth || failure.Status == remoteNetwork):
		return remoteUpdateOutcome{status: RemoteUpdateFailed, remoteStatus: failure.Status, reason: failure.Message}
	}

	// No verdict about the branch: ask the remote what it holds now.
	outcome := remoteUpdateOutcome{status: RemoteUpdateUncertain, remoteStatus: remoteError, reason: "Git 没有报告结果", remote: s.readRemoteTip(anchor, u)}
	if failure != nil {
		outcome.remoteStatus, outcome.reason = failure.Status, failure.Message
	}
	tip := outcome.remote
	sent := found || failure == nil || failure.Status == remoteTimeout || connectionLost.MatchString(stderr)
	switch {
	case !tip.read:
		outcome.reason += "；也无法读取远端分支"
	case tip.oid == u.commit:
		s.adoptRemoteTip(anchor, u)
		return remoteUpdateOutcome{status: RemoteUpdateCompleted, remoteStatus: remoteOK, reason: "推送结果丢失，已读取远端确认", remote: tip}
	case !sent:
		// Git stopped before sending anything.
		outcome.status = RemoteUpdateFailed
		if s.prePushHook(anchor) {
			outcome.status, outcome.remoteStatus, outcome.failureKind = RemoteUpdateRejected, remoteRejected, "hook_failed"
			outcome.reason = remoteMessage(pushHookText, firstLine(stderr))
		}
	case tip.oid == u.expected:
		outcome.reason += "；读取时远端分支仍是原提交，但服务器可能还在处理"
	default:
		outcome.reason += "；读取时远端分支已是另一个提交"
	}
	return outcome
}

// readRemoteTip reads u's branch from the push URL itself: the remote's name
// would read from its fetch URL. The URL travels in the environment, since
// argv is visible to other users.
func (s *Service) readRemoteTip(anchor string, u remoteUpdate) remoteTip {
	const alias = "webmux-push-destination:"
	ctx, cancel := context.WithTimeout(context.Background(), remoteReadTimeout)
	defer cancel()
	count, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	count = max(count, 0)
	env := append(s.remoteEnv(ctx, anchor),
		fmt.Sprintf("GIT_CONFIG_COUNT=%d", count+1),
		fmt.Sprintf("GIT_CONFIG_KEY_%d=url.%s.insteadOf", count, u.destination.url),
		fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", count, alias))
	stdout, run := s.runGit(ctx, anchor, env, "ls-remote", "--refs", "--end-of-options", alias, u.ref())
	if run.err != nil {
		return remoteTip{}
	}
	tip := remoteTip{read: true}
	for line := range strings.SplitSeq(stdout.String(), "\n") {
		// The pattern also matches refs that merely end in the same name.
		if oid, ref, ok := strings.Cut(line, "\t"); ok && ref == u.ref() {
			tip.oid = oid
		}
	}
	return tip
}

// adoptRemoteTip does what Git does after a push it saw succeed.
func (s *Service) adoptRemoteTip(anchor string, u remoteUpdate) {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	if u.commit == "" {
		_, _ = s.git(ctx, anchor, "update-ref", "-d", u.trackingRef, u.expected)
		return
	}
	_, _ = s.git(ctx, anchor, "update-ref", "-m", "update by push", u.trackingRef, u.commit, u.expected)
}
