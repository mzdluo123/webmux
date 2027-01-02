package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// activeRebasePlan is the plan behind the rebase in progress. stored is nil
// when its record cannot be read.
type activeRebasePlan struct {
	stored *storedRebasePlan
	resume planResume
}

// planResume is what has to happen before "git rebase --continue" gives the
// planned result. Git alone drops or melts a commit in some of these states.
type planResume int

const (
	planContinue planResume = iota
	// planCommitPick commits a resolved pick with its original author and
	// message.
	planCommitPick
	// planRetryStep takes back the staged result of a step Git will run again.
	planRetryStep
	// planRequeuePick puts a pick back that was interrupted before its commit.
	planRequeuePick
)

// planInstruction is one line of Git's instruction list.
type planInstruction struct {
	command string // "pick", "fixup", "drop"; "carrier" for "fixup -C"
	oid     string
}

func readPlanInstructions(gitDir, name string) []planInstruction {
	var out []planInstruction
	for line := range strings.Lines(readTrimmedGitFile(gitDir, "rebase-merge", name)) {
		fields := strings.Fields(line)
		switch {
		case len(fields) < 2 || strings.HasPrefix(fields[0], "#"):
		case fields[0] == "fixup" && len(fields) > 2 && fields[1] == "-C":
			out = append(out, planInstruction{command: "carrier", oid: fields[2]})
		default:
			out = append(out, planInstruction{command: fields[0], oid: fields[1]})
		}
	}
	return out
}

func (a planInstruction) same(b planInstruction) bool {
	return a.command == b.command && (strings.HasPrefix(a.oid, b.oid) || strings.HasPrefix(b.oid, a.oid))
}

// populateRebasePlan completes the description of a rebase that runs one of
// our plans: progress in planned steps, the commit it stopped at and whether
// continuing is safe. Rebases started elsewhere have no marker.
func (s *Service) populateRebasePlan(ctx context.Context, cwd, gitDir string, out *InProgressOperation) error {
	marker := filepath.Join(gitDir, "rebase-merge", rebasePlanMarker)
	if _, err := os.Lstat(marker); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	out.Interactive = true
	out.plan = &activeRebasePlan{}
	block := func(code, message string) {
		out.ContinueBlockers = append(out.ContinueBlockers, Issue{Code: code, Message: message})
	}
	stored, err := s.loadRebasePlan(ctx, cwd, readTrimmedGitFile(gitDir, "rebase-merge", rebasePlanMarker))
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		block("plan_unreadable", err.Error()+"，无法安全继续；可以中止并回到原提交")
		return nil
	}
	out.plan.stored = stored

	done := readPlanInstructions(gitDir, "done")
	started := map[string]bool{} // Git lists a step again each time it retries it.
	for _, step := range done {
		if step.command != "carrier" {
			started[step.oid] = true
		}
	}
	out.StepCurrent, out.StepTotal = len(started), len(stored.Steps)
	if len(done) > 0 {
		last := done[len(done)-1]
		if resolved, _ := s.resolveCommitReadOnly(ctx, cwd, last.oid); resolved != "" {
			out.StoppedCommitOID = stored.leaderOf(resolved)
			out.StoppedSubject = s.readCommitSubjectBestEffort(ctx, cwd, out.StoppedCommitOID)
		}
	}
	if out.ConflictedCount > 0 {
		return nil
	}
	resume, problem, err := s.classifyPlanStop(ctx, cwd, gitDir, out, stored, done)
	if err != nil {
		return err
	}
	out.plan.resume = resume
	if problem != nil {
		out.ContinueBlockers = append(out.ContinueBlockers, *problem)
	}
	return nil
}

// classifyPlanStop decides from Git's own files how a plan without unmerged
// files can go on. A state that fits no known stop is a problem: the user can
// then only abort, which loses nothing.
func (s *Service) classifyPlanStop(ctx context.Context, cwd, gitDir string, out *InProgressOperation, stored *storedRebasePlan, done []planInstruction) (planResume, *Issue, error) {
	stop := func(code, message string) (planResume, *Issue, error) {
		return planContinue, &Issue{Code: code, Message: message}, nil
	}
	interrupted := func() (planResume, *Issue, error) {
		return stop("interrupted", "变基曾被意外中断，无法确认最后一步是否完成；请中止并回到原提交，再重新执行计划")
	}
	staged, unstaged, err := trackedChanges(ctx, cwd)
	if err != nil {
		return planContinue, nil, err
	}
	switch {
	case unstaged:
		return stop("unstaged_changes", "工作区有尚未暂存的修改，请先暂存或撤回它们")
	case !out.Detached:
		return interrupted()
	case len(done) == 0:
		if staged || out.HeadOID != stored.BaseOID {
			return interrupted()
		}
		return planContinue, nil, nil
	}

	last := done[len(done)-1]
	todo := readPlanInstructions(gitDir, "git-rebase-todo")
	rescheduled := len(todo) > 0 && todo[0].same(last)
	stopped := readTrimmedGitFile(gitDir, "rebase-merge", "stopped-sha") != ""
	if rescheduled || last.command != "pick" {
		switch {
		case rescheduled && !staged:
			return planContinue, nil, nil
		case rescheduled:
			return s.classifyStagedStep(ctx, cwd, last, out.HeadOID, planRetryStep)
		case last.command == "drop" && !staged, stopped:
			return planContinue, nil, nil
		}
		return interrupted()
	}

	commits, err := s.countCommits(ctx, cwd, "HEAD", "^"+stored.BaseOID)
	if err != nil {
		return planContinue, nil, err
	}
	picked := map[string]bool{}
	for _, step := range done {
		if step.command == "pick" {
			picked[step.oid] = true
		}
	}
	switch {
	case commits >= len(picked) && !staged:
		return planContinue, nil, nil
	case commits >= len(picked):
		return stop("staged_changes", "当前步骤已经提交，但暂存区还有其他修改；请先提交、贮藏或撤回它们")
	case commits < len(picked)-1:
		return interrupted()
	case stopped:
		return planCommitPick, nil, nil
	case staged:
		return s.classifyStagedStep(ctx, cwd, last, out.HeadOID, planRequeuePick)
	}
	return planRequeuePick, nil, nil
}

// classifyStagedStep allows redoing a step only when the index holds exactly
// what applying it produces, so that discarding the index loses nothing.
func (s *Service) classifyStagedStep(ctx context.Context, cwd string, step planInstruction, headOID string, resume planResume) (planResume, *Issue, error) {
	_, indexTree, _, err := s.readFullIndexTree(ctx, cwd)
	if err != nil {
		return planContinue, nil, err
	}
	out, run := s.runGit(ctx, cwd, nil, "merge-tree", "--write-tree", "--merge-base="+step.oid+"^", headOID, step.oid)
	if run.err == nil && strings.TrimSpace(out.String()) == indexTree {
		return resume, nil, nil
	}
	return planContinue, &Issue{Code: "staged_changes", Message: "变基会重新执行当前步骤，但暂存区含有无法确认来源的修改；请先在终端保存或撤回它们，或中止变基"}, ctx.Err()
}

// trackedChanges reports staged and unstaged changes, leaving out what is
// modified inside submodules, as git rebase does.
func trackedChanges(ctx context.Context, cwd string) (staged, unstaged bool, err error) {
	data, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput, "status", "--porcelain=v2", "-z", "--untracked-files=no", "--no-renames", "--ignore-submodules=dirty")
	if err != nil {
		return false, false, err
	}
	for record := range strings.SplitSeq(string(data), "\x00") {
		if len(record) > 4 && record[0] == '1' {
			staged = staged || record[2] != '.'
			unstaged = unstaged || record[3] != '.' && record[5] == 'N'
		}
	}
	return staged, unstaged, nil
}

// continueRebasePlan brings the stopped step into the state Git expects and
// runs the rest of the plan.
func (s *Service) continueRebasePlan(ctx context.Context, cwd, opID string, inProg *InProgressOperation) gitExit {
	tag := "webmux-continue:" + opID
	step := func(args ...string) gitExit { return s.runPlanGit(ctx, cwd, tag, nil, args...) }
	gitDir, err := worktreeGitDir(cwd)
	if err != nil {
		return gitExit{err: err, stderr: err.Error()}
	}
	done := readPlanInstructions(gitDir, "done")
	resume := inProg.plan.resume
	if resume == planCommitPick {
		// Git would commit the message with its list of conflicted files, and
		// drop a commit whose resolution is empty.
		if run := step("commit", "--quiet", "--no-verify", "--allow-empty", "--cleanup=verbatim", "-C", done[len(done)-1].oid); run.err != nil {
			return run
		}
	}
	if resume == planRetryStep || resume == planRequeuePick {
		if run := step("read-tree", "--reset", "-u", "HEAD"); run.err != nil {
			return run
		}
	}
	if resume == planRequeuePick {
		todo := "pick " + done[len(done)-1].oid + "\n" + readTrimmedGitFile(gitDir, "rebase-merge", "git-rebase-todo") + "\n"
		run := withPlanTodo(inProg.plan.stored.OperationID, todo, func(env []string) gitExit {
			return s.runPlanGit(ctx, cwd, tag, env, "rebase", "--edit-todo")
		})
		if run.err != nil {
			return run
		}
	}
	return step("rebase", "--continue")
}
