package workspace

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/rainchan/webmux/internal/worktreefs"
)

// patchFaultHookKey lets tests fail or crash between the durable steps of a
// shelf or patch operation. The stage names the step just completed.
type patchFaultHookKey struct{}

func patchFault(ctx context.Context, stage string) error {
	if hook, ok := ctx.Value(patchFaultHookKey{}).(func(string) error); ok && hook != nil {
		return hook(stage)
	}
	return nil
}

// transitionError reports a failed write. leftover lists paths that could not
// be put back; it is empty when the worktree is exactly as before.
type transitionError struct {
	cause    error
	leftover []string
}

func (e *transitionError) Error() string {
	if len(e.leftover) == 0 {
		return e.cause.Error()
	}
	return e.cause.Error() + "；未能恢复：" + strings.Join(e.leftover, "、")
}

func (e *transitionError) Unwrap() error { return e.cause }

// runTransitions moves every path to its new state, or none of them. Files
// are written before any is deleted, each by an atomic rename that rechecks
// the content it replaces. A failure undoes the paths already written.
func runTransitions(ctx context.Context, root string, transitions []patchTransition) error {
	for _, t := range transitions {
		if err := verifySide(root, t.path, t.from); err != nil {
			return &transitionError{cause: err}
		}
	}
	ordered := slices.Clone(transitions)
	slices.SortStableFunc(ordered, func(a, b patchTransition) int {
		switch {
		case a.to.exists() == b.to.exists():
			return 0
		case a.to.exists():
			return -1
		}
		return 1
	})
	for i, t := range ordered {
		done := ordered[:i]
		err := ctx.Err()
		if err == nil {
			err = moveSide(root, t.path, t.from, t.to)
		}
		if err == nil {
			done = ordered[:i+1]
			err = patchFault(ctx, "path:"+t.path)
		}
		if errors.Is(err, errSimulatedCrash) {
			return err
		}
		if err != nil {
			return &transitionError{cause: err, leftover: undoTransitions(root, done)}
		}
	}
	return nil
}

// undoTransitions restores the previous content of already written paths and
// returns the ones whose content changed again in the meantime.
func undoTransitions(root string, done []patchTransition) []string {
	var leftover []string
	for _, t := range slices.Backward(done) {
		if moveSide(root, t.path, t.to, t.from) != nil {
			leftover = append(leftover, t.path)
		}
	}
	return leftover
}

func verifySide(root, path string, want patchSide) error {
	snapshot, err := worktreefs.ReadEntry(root, path, maxPatchFileBytes)
	if err != nil {
		return transitionProblem(path, err)
	}
	expect := want.expect()
	if snapshot.Exists != expect.Exists || snapshot.Symlink != expect.Symlink || snapshot.SHA256() != expect.SHA256 {
		return problemf(ErrStale, "%s 已在预览后变化，请重新预览", path)
	}
	return nil
}

func moveSide(root, path string, from, to patchSide) error {
	if !to.exists() {
		return transitionProblem(path, worktreefs.RemoveVerified(root, path, from.sum, maxPatchFileBytes))
	}
	return transitionProblem(path, worktreefs.Publish(root, path, from.expect(), worktreefs.Entry{
		Symlink:    to.mode == "120000",
		Executable: to.mode == "100755",
		Perm:       to.perm,
		Content:    to.raw,
	}, maxPatchFileBytes))
}

func transitionProblem(path string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, worktreefs.ErrStale):
		return problemf(ErrStale, "%s 已在预览后变化，请重新预览", path)
	}
	if issue := patchReadIssue(path, err); issue != nil {
		return problemf(ErrBlocked, "%s", issue.Message)
	}
	return problemf(ErrUnavailable, "无法写入 %s: %v", path, err)
}
