package workspace

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// resetRecovery is what execution preserved before changing anything.
type resetRecovery struct {
	ref         string
	snapshotOID string
	snapshotRef string
	command     string
}

// saveResetRecovery pins the current HEAD and the uncommitted content the
// reset replaces. Any failure aborts before the branch moved.
func (s *Service) saveResetRecovery(ctx context.Context, loc WorktreeLocation, opID string, state *resetState) (resetRecovery, error) {
	saved := resetRecovery{ref: recoveryRefPrefix + opID}
	if err := s.createRecoveryRef(ctx, loc.Path, saved.ref, state.headOID); err != nil {
		return resetRecovery{}, recoverySaveError(err)
	}
	defer s.pruneRecoveryRefsBestEffort(ctx, loc.Path, time.Now())

	head := state.headOID
	switch {
	case !state.needsSnapshot():
		saved.command = fmt.Sprintf("git reset --%s %s", map[string]string{ResetSoft: "soft", ResetMixed: "mixed", ResetHard: "keep"}[state.mode], head)
		return saved, nil
	case state.mode == ResetMixed:
		oid, err := s.commitIndexSnapshot(ctx, loc.Path, opID, head)
		if err != nil {
			return resetRecovery{}, recoverySaveError(err)
		}
		saved.snapshotOID = oid
		saved.command = fmt.Sprintf("git reset --soft %s && git read-tree %s", head, oid)
	default:
		out, _, err := s.gitInputOutput(ctx, loc.Path, nil, recoveryCommitEnv, "stash", "create", "webmux-reset-snapshot:"+opID)
		if err != nil {
			return resetRecovery{}, recoverySaveError(err)
		}
		saved.snapshotOID = strings.TrimSpace(string(out))
		saved.command = fmt.Sprintf("git reset --keep %s && git stash apply --index %s", head, saved.snapshotOID)
		if saved.snapshotOID == "" {
			// Git found nothing to stash. Only staged submodule pointers may
			// be left out; the index alone holds those.
			if state.content.snapshotUnstaged > 0 {
				return resetRecovery{}, problemf(ErrConflict, "Git 未能为未提交修改生成快照，已中止重置，未做任何改动")
			}
			if saved.snapshotOID, err = s.commitIndexSnapshot(ctx, loc.Path, opID, head); err != nil {
				return resetRecovery{}, recoverySaveError(err)
			}
			saved.command = fmt.Sprintf("git reset --keep %s && git read-tree %s", head, saved.snapshotOID)
		}
	}
	saved.snapshotRef = recoverySnapshotPrefix + opID
	if err := s.createRecoveryRef(ctx, loc.Path, saved.snapshotRef, saved.snapshotOID); err != nil {
		return resetRecovery{}, recoverySaveError(err)
	}
	// Only what is still on disk and in the index now is in the snapshot.
	content, _, err := s.fingerprintContent(ctx, loc)
	if err != nil {
		return resetRecovery{}, err
	}
	if content.indexDigest != state.content.indexDigest || (state.mode == ResetHard && content.worktreeDigest != state.content.worktreeDigest) {
		return resetRecovery{}, problemf(ErrStale, "保存快照期间文件又有修改，已中止重置，未做任何改动，请重新预览")
	}
	return saved, nil
}

func recoverySaveError(err error) error {
	if errorKind(err) == ErrInternal {
		return problemf(ErrConflict, "无法保存恢复信息，已中止操作，未做任何改动: %s", firstGitLine(redactLine(err.Error())))
	}
	return err
}

// commitIndexSnapshot stores the index as a commit no branch refers to.
func (s *Service) commitIndexSnapshot(ctx context.Context, cwd, opID, headOID string) (string, error) {
	tree, _, err := s.gitInputOutput(ctx, cwd, nil, nil, "write-tree")
	if err != nil {
		return "", err
	}
	commit, _, err := s.gitInputOutput(ctx, cwd, strings.NewReader("webmux-reset-snapshot:"+opID+"\n"), recoveryCommitEnv,
		"commit-tree", strings.TrimSpace(string(tree)), "-p", headOID)
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(commit))
	if !isObjectID(oid) {
		return "", problemf(ErrInternal, "Git commit-tree 返回了无效的对象 ID")
	}
	return oid, nil
}
