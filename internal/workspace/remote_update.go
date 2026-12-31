package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"
)

// Outcomes of replacing or deleting a remote branch.
const (
	RemoteUpdateCompleted = "completed"
	// RemoteUpdateMoved: the remote branch no longer was at the confirmed
	// commit. Git changed nothing.
	RemoteUpdateMoved = "remote_moved"
	// RemoteUpdateRejected: the server or a hook refused. Nothing changed.
	RemoteUpdateRejected = "rejected"
	// RemoteUpdateFailed: the update never took effect.
	RemoteUpdateFailed = "failed"
	// RemoteUpdateUncertain: whether the remote took it is unknown.
	RemoteUpdateUncertain = "uncertain"
)

// RemoteUpdateResult is the outcome of replacing or deleting a remote branch.
// RemoteOID is where the branch was last seen, "" when absent or not read, and
// RemoteOIDKnown whether that commit exists locally. RecoveryRef is "" when
// the replaced commit was not available locally, RecoveryCommand also when
// nothing was replaced.
type RemoteUpdateResult struct {
	OperationID       string
	Kind              string
	Outcome           string
	Summary           string
	Remote            string
	Target            string
	PreviousOID       string
	RemoteOID         string
	RemoteOIDKnown    bool
	RecoveryRef       string
	RecoveryCommand   string
	RecoveryExpiresAt *time.Time
	Repository        Repository
}

// remoteUpdate changes one branch of one remote, and only from expected:
// to commit, or away when commit is "".
type remoteUpdate struct {
	remote      string
	target      string // branch name at the remote
	trackingRef string // the local ref that mirrors it
	expected    string
	commit      string
	destination pushDestination
	// available: the expected commit exists locally, so it can be listed and
	// kept for recovery.
	available bool
}

func (u remoteUpdate) ref() string { return "refs/heads/" + u.target }

func (u remoteUpdate) name() string { return u.remote + "/" + u.target }

// args is the whole argv. The lease names the full ref and the exact commit
// the user confirmed. Nothing else forces: no --force, no "+" refspec. What
// configuration could add to a push is switched off; what it could redirect
// has been refused by pushDestination before.
func (u remoteUpdate) args() ([]string, error) {
	if !isObjectID(u.expected) || u.commit != "" && !isObjectID(u.commit) || u.target == "" || !plainRevision(u.remote) {
		return nil, problemf(ErrInternal, "远端更新缺少完整的目标或提交 ID")
	}
	return []string{
		"-c", "push.pushOption=",
		"push", "--porcelain", "--no-follow-tags", "--recurse-submodules=" + u.destination.submodules,
		"--force-with-lease=" + u.ref() + ":" + u.expected,
		"--end-of-options", u.remote, u.commit + ":" + u.ref(),
	}, nil
}

// recoveryCommand puts the replaced commit back, and only over what this
// update left behind.
func (u remoteUpdate) recoveryCommand() string {
	lease := ""
	if u.commit != "" {
		lease = shellQuoteArg("--force-with-lease="+u.ref()+":"+u.commit) + " "
	}
	return "git push " + lease + shellQuoteArg(u.remote) + " " + shellQuoteArg(u.expected+":"+u.ref())
}

// readRef reads the object a ref names without requiring the object, so a
// commit that is missing locally is not mistaken for a missing branch.
func (s *Service) readRef(ctx context.Context, anchor, ref string) (string, error) {
	data, err := s.git(ctx, anchor, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(symref)", ref)
	if err != nil {
		return "", err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Split(line, "\x00")
		if len(fields) == 3 && fields[0] == ref && fields[2] == "" {
			return fields[1], nil
		}
	}
	return "", nil
}

// hasCommit reports whether oid exists locally, without fetching it.
func (s *Service) hasCommit(ctx context.Context, anchor, oid string) (bool, error) {
	if !isObjectID(oid) {
		return false, nil
	}
	_, run := s.runGit(ctx, anchor, []string{"GIT_NO_LAZY_FETCH=1"}, "cat-file", "-e", oid)
	return gitAnswer(run, "cat-file")
}

// gitAnswer reads a query that answers no with exit status 1. Any other
// failure leaves the question open and is an error.
func gitAnswer(run gitExit, command string) (bool, error) {
	if run.err == nil {
		return true, nil
	}
	if run.ctxErr != nil {
		return false, run.ctxErr
	}
	var exit *exec.ExitError
	if errors.As(run.err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, problemf(ErrInternal, "Git %s 失败: %s", command, firstGitLine(redactLine(run.stderr)))
}

// runRemoteUpdate executes a confirmed update recorded as op. It keeps the
// replaced commit first, and never repeats or adjusts a refused update.
func (s *Service) runRemoteUpdate(ctx context.Context, r *repositoryState, u remoteUpdate, op GitOperation) (RemoteUpdateResult, error) {
	args, err := u.args()
	if err != nil {
		return RemoteUpdateResult{}, err
	}
	anchor := r.entry.AnchorPath
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), pushTimeout)
	defer cancel()
	op.Status, op.StartedAt = GitOpRunning, time.Now().UTC()
	op.Preview.Remote, op.Preview.Target, op.Preview.TargetOID = u.remote, u.target, u.commit
	op.Preview.ExpectedOID, op.Preview.TrackingRef = u.expected, u.trackingRef
	if u.available {
		ref := recoveryRefPrefix + op.ID
		if err := s.createRecoveryRef(runCtx, anchor, ref, u.expected); err != nil {
			return RemoteUpdateResult{}, recoverySaveError(err)
		}
		s.pruneRecoveryRefsBestEffort(runCtx, anchor, time.Now())
		op.RecoveryRef, op.RecoveryOID, op.RecoveryCommand = ref, u.expected, u.recoveryCommand()
	}
	if err := s.recordOperationStart(op); err != nil {
		return RemoteUpdateResult{}, err
	}
	if shouldAbortBeforeGit(ctx, op.ID) {
		return RemoteUpdateResult{}, errSimulatedCrash
	}
	stdout, stderr, failure := s.remoteGitOutput(s.trackGitChild(runCtx, op.ID), anchor, args...)
	if shouldAbortAfterGit(ctx, op.ID) {
		return RemoteUpdateResult{}, errSimulatedCrash
	}
	outcome := s.remoteUpdateOutcome(anchor, u, string(stdout), stderr, failure)
	outcome.record(&op, u)
	op.SanitizedOutput = string(stdout) + "\n" + stderr
	s.finalizeOperation(op.ID, func(stored *GitOperation) { *stored = op })
	if outcome.status != RemoteUpdateCompleted {
		// URLs and Git output stay out of the log: they can hold credentials.
		slog.Warn("remote branch update did not complete", "repository", r.entry.ID, "kind", op.Kind, "outcome", outcome.status)
	}
	return s.remoteUpdateResult(r, op), nil
}

// record settles op; its recovery command stays only while there may be
// something to recover.
func (o remoteUpdateOutcome) record(op *GitOperation, u remoteUpdate) {
	op.RemoteStatus, op.FailureKind, op.ActualOID = o.remoteStatus, o.failureKind, o.remote.oid
	verb := map[bool]string{true: "删除", false: "更新"}[u.commit == ""]
	switch o.status {
	case RemoteUpdateCompleted:
		op.Status = GitOpSucceeded
		op.Summary = fmt.Sprintf("已将远端分支 %s 从 %s 更新为 %s", u.name(), shortOID(u.expected), shortOID(u.commit))
		if u.commit == "" {
			op.Summary = fmt.Sprintf("已删除远端分支 %s（原提交 %s）", u.name(), shortOID(u.expected))
		}
		if o.reason != "" {
			op.Summary += "；" + o.reason
		}
		return
	case RemoteUpdateUncertain:
		op.Status = GitOpUncertain
		op.Summary = fmt.Sprintf("无法确认远端分支 %s 是否已%s：%s。请先获取远程并核对", u.name(), verb, o.reason)
		op.ReviewReasons = []string{op.Summary}
		return
	case RemoteUpdateMoved:
		op.Status = GitOpFailed
		where := "已不在预览时的提交 " + shortOID(u.expected)
		switch {
		case o.remote.read && o.remote.oid == "":
			where = "已被删除"
		case o.remote.oid != "" && o.remote.oid != u.expected:
			where = fmt.Sprintf("已从 %s 变为 %s", shortOID(u.expected), shortOID(o.remote.oid))
		}
		op.Summary = fmt.Sprintf("远端分支 %s %s，Git 已拒绝%s，远端未改动。请获取远程后重新核对", u.name(), where, verb)
	default:
		op.Status = GitOpFailed
		op.Summary = fmt.Sprintf("未%s远端分支 %s：%s", verb, u.name(), o.reason)
	}
	op.RecoveryOID, op.RecoveryCommand = "", ""
}

// remoteUpdateResult answers for op, now or when its request is repeated.
func (s *Service) remoteUpdateResult(r *repositoryState, op GitOperation) RemoteUpdateResult {
	result := RemoteUpdateResult{
		OperationID: op.ID, Kind: op.Kind, Outcome: RemoteUpdateFailed, Summary: op.Summary,
		Remote: op.Preview.Remote, Target: op.Preview.Target, PreviousOID: op.Preview.ExpectedOID, RemoteOID: op.ActualOID,
		RecoveryRef: op.RecoveryRef, RecoveryCommand: op.RecoveryCommand, Repository: s.fetchedRepository(r),
	}
	switch {
	case op.Status == GitOpSucceeded:
		result.Outcome = RemoteUpdateCompleted
	case op.Status == GitOpUncertain:
		result.Outcome = RemoteUpdateUncertain
	case op.FailureKind == "stale":
		result.Outcome = RemoteUpdateMoved
	case op.RemoteStatus == remoteRejected:
		result.Outcome = RemoteUpdateRejected
	}
	if op.RecoveryRef != "" {
		expires := op.StartedAt.Add(RecoveryRefTTL)
		result.RecoveryExpiresAt = &expires
	}
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	result.RemoteOIDKnown, _ = s.hasCommit(ctx, r.entry.AnchorPath, op.ActualOID)
	return result
}

func (s *Service) replayRemoteUpdate(repositoryID string, op GitOperation) (RemoteUpdateResult, error) {
	r, err := s.repository(repositoryID)
	if err != nil {
		return RemoteUpdateResult{}, err
	}
	if !isTerminalOpStatus(op.Status) {
		return RemoteUpdateResult{}, problemf(ErrUncertain, "上次的远端更新没有记录结果，请先获取远程并核对")
	}
	return s.remoteUpdateResult(r, op), nil
}

// reconcileRemoteUpdate settles an update the previous process did not finish
// recording. It only reads local refs: Git moves the tracking ref once the
// server confirmed. A startup never waits for a remote.
func (s *Service) reconcileRemoteUpdate(ctx context.Context, r *repositoryState, op *GitOperation) {
	tip, err := s.readRef(ctx, r.entry.AnchorPath, op.Preview.TrackingRef)
	if err == nil && op.Preview.TrackingRef != "" && tip == op.Preview.TargetOID {
		op.Status, op.RemoteStatus, op.ActualOID = GitOpSucceeded, remoteOK, tip
		op.Summary = fmt.Sprintf("服务重启对账确认远端分支 %s/%s 的更新已生效", op.Preview.Remote, op.Preview.Target)
		return
	}
	op.Status = GitOpUncertain
	op.Summary = fmt.Sprintf("服务在更新远端分支 %s/%s 时中断，无法仅凭本地引用确认结果，请先获取远程并核对", op.Preview.Remote, op.Preview.Target)
	op.ReviewReasons = []string{op.Summary}
}
