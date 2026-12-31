package workspace

import (
	"context"
	"strconv"
	"strings"
	"time"
)

const (
	// recoveryRefPrefix holds one ref per history-changing operation, named
	// after its operationId, at the HEAD commit the operation started from.
	recoveryRefPrefix = "refs/webmux/recovery/"
	// recoverySnapshotPrefix holds, under the same operationId, the
	// uncommitted changes a reset replaced.
	recoverySnapshotPrefix = "refs/webmux/recovery-snapshot/"
	// rebasePlanPrefix holds, under the same operationId, the plan and the
	// messages of an interactive rebase.
	rebasePlanPrefix = "refs/webmux/rebase-plan/"
	// RecoveryRefTTL is how long all stay at least. It matches the ledger, so
	// a listed operation never names a recovery ref that expired before it.
	RecoveryRefTTL = OperationTTL
)

// recoveryCommitEnv identifies commits that only preserve uncommitted work.
var recoveryCommitEnv = []string{
	"GIT_AUTHOR_NAME=WebMux Recovery",
	"GIT_AUTHOR_EMAIL=recovery@webmux.local",
	"GIT_COMMITTER_NAME=WebMux Recovery",
	"GIT_COMMITTER_EMAIL=recovery@webmux.local",
}

// createRecoveryRef creates ref at commitOID and reads it back. It never moves
// an existing ref. The ref's own reflog entry records its age for expiry.
func (s *Service) createRecoveryRef(ctx context.Context, cwd, ref, commitOID string) error {
	absent := strings.Repeat("0", len(commitOID))
	if _, _, err := s.gitInputOutput(ctx, cwd, nil, nil, "update-ref", "--create-reflog", "-m", "webmux recovery anchor", ref, commitOID, absent); err != nil {
		return err
	}
	saved, err := s.resolveCommitReadOnly(ctx, cwd, ref)
	if err != nil {
		return err
	}
	if saved != commitOID {
		return problemf(ErrInternal, "恢复引用 %s 未指向预期提交", ref)
	}
	return nil
}

func (s *Service) saveRecoveryRefBestEffort(ctx context.Context, cwd, opID, commitOID string) string {
	if !isObjectID(commitOID) || opID == "" {
		return ""
	}
	ref := recoveryRefPrefix + opID
	if err := s.createRecoveryRef(ctx, cwd, ref, commitOID); err != nil {
		return ""
	}
	s.pruneRecoveryRefsBestEffort(ctx, cwd, time.Now())
	return ref
}

// pruneRecoveryRefsBestEffort deletes recovery refs older than RecoveryRefTTL.
// A ref stays while the ledger still lists its operation, and also when its
// reflog does not prove its age: refs of earlier releases have no reflog.
func (s *Service) pruneRecoveryRefsBestEffort(ctx context.Context, cwd string, now time.Time) {
	data, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput, "for-each-ref", "--format=%(objectname) %(refname)", recoveryRefPrefix, recoverySnapshotPrefix, rebasePlanPrefix)
	if err != nil {
		return
	}
	listed := make(map[string]bool)
	s.opsMu.Lock()
	for i := range s.operations {
		listed[s.operations[i].ID] = true
	}
	s.opsMu.Unlock()

	oids := make(map[string]string)
	args := []string{"log", "-g", "--no-show-signature", "--date=unix", "--format=%gD"}
	for _, line := range strings.Split(string(data), "\n") {
		oid, ref, ok := strings.Cut(line, " ")
		if !ok || listed[ref[strings.LastIndexByte(ref, '/')+1:]] {
			continue
		}
		oids[ref] = oid
		args = append(args, ref)
	}
	if len(oids) == 0 {
		return
	}
	entries, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput, append(args, "--")...)
	if err != nil {
		return
	}
	newest := make(map[string]int64, len(oids))
	for _, line := range strings.Split(string(entries), "\n") {
		ref, stamp, ok := strings.Cut(strings.TrimSuffix(line, "}"), "@{")
		if !ok {
			continue
		}
		if at, err := strconv.ParseInt(stamp, 10, 64); err == nil {
			newest[ref] = max(newest[ref], at)
		}
	}
	cutoff := now.Add(-RecoveryRefTTL).Unix()
	for ref, at := range newest {
		if oid, ok := oids[ref]; ok && at < cutoff {
			_, _ = s.git(ctx, cwd, "update-ref", "-d", ref, oid)
		}
	}
}

// moveBranchRef moves branch from oldOID to newOID, and only from there: a
// commit another process added meanwhile fails the call and stays in place.
// The index and the working tree are not touched.
func (s *Service) moveBranchRef(ctx context.Context, cwd, branch, oldOID, newOID, reflogMessage string) error {
	_, stderr, err := s.gitInputOutput(ctx, cwd, nil, nil, "update-ref", "--create-reflog", "-m", reflogMessage, "refs/heads/"+branch, newOID, oldOID)
	switch {
	case err == nil:
		// git reset leaves the previous position here too; without it a
		// later "git reset ORIG_HEAD" would jump to an unrelated commit.
		_, _ = s.git(ctx, cwd, "update-ref", "ORIG_HEAD", oldOID)
		return nil
	case strings.Contains(stderr, "but expected "):
		return problemf(ErrStale, "分支 %s 已被其他进程移动，未做任何改动，请重新预览", branch)
	case errorKind(err) == ErrInternal:
		return problemf(ErrConflict, "Git 拒绝移动分支 %s: %s", branch, firstGitLine(redactLine(stderr)))
	default:
		return err
	}
}
