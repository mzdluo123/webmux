package workspace

import (
	"strings"
	"unicode/utf8"
)

// rebasePlan is a validated plan over the commits of one range.
type rebasePlan struct {
	steps  []plannedStep
	groups []planGroup
	// firstChanged is the first step whose commit is rewritten; the commits
	// before it keep their hash.
	firstChanged int
}

type plannedStep struct {
	commit *planCommit
	action string
	group  int // -1 for a dropped commit
}

// planGroup is one resulting commit: the commit that leads it and those melted
// into it.
type planGroup struct {
	leader  *planCommit
	members int
	// authored reports that message replaces the leader's own.
	authored bool
	message  string
}

// rewritten reports that the group's message has to be set explicitly.
func (g planGroup) rewritten() bool { return g.authored || g.members > 0 }

// resolveRebasePlan checks that steps cover the previewed commits exactly and
// that Git can execute them.
func resolveRebasePlan(commits []planCommit, steps []RebasePlanStep) (rebasePlan, error) {
	byOID := make(map[string]*planCommit, len(commits))
	for i := range commits {
		byOID[commits[i].oid] = &commits[i]
	}
	if len(steps) != len(commits) {
		return rebasePlan{}, problemf(ErrInvalid, "计划有 %d 步，必须恰好包含预览中的 %d 个提交各一次", len(steps), len(commits))
	}
	plan := rebasePlan{steps: make([]plannedStep, 0, len(steps)), firstChanged: len(steps)}
	needsMessage := []bool{}
	for i, step := range steps {
		commit := byOID[step.OID]
		if commit == nil {
			return rebasePlan{}, problemf(ErrInvalid, "计划中的提交 %s 不在预览范围内或重复出现", shortOID(step.OID))
		}
		delete(byOID, step.OID)
		planned := plannedStep{commit: commit, action: step.Action, group: len(plan.groups) - 1}
		changed := i
		switch step.Action {
		case RebasePick, RebaseReword:
			message, err := normalizePlanMessage(commit, step.Message)
			if err != nil {
				return rebasePlan{}, err
			}
			plan.groups = append(plan.groups, planGroup{leader: commit, authored: message != "", message: message})
			needsMessage = append(needsMessage, step.Action == RebaseReword)
			planned.group++
			if step.Action == RebasePick && commit.oid == commits[i].oid {
				changed = len(steps)
			}
		case RebaseSquash, RebaseFixup:
			if planned.group < 0 {
				return rebasePlan{}, problemf(ErrInvalid, "提交 %s 前面没有保留的提交，不能使用 %s", shortOID(step.OID), step.Action)
			}
			plan.groups[planned.group].members++
			needsMessage[planned.group] = needsMessage[planned.group] || step.Action == RebaseSquash
			// Melting changes the leader, and everything after it.
			for j := range plan.steps {
				if plan.steps[j].commit == plan.groups[planned.group].leader {
					changed = j
				}
			}
		case RebaseDrop:
			planned.group = -1
		default:
			return rebasePlan{}, problemf(ErrInvalid, "不支持的计划操作: %s", step.Action)
		}
		if step.Message != "" && step.Action != RebasePick && step.Action != RebaseReword {
			return rebasePlan{}, problemf(ErrInvalid, "只有保留的提交可以设置说明，%s 不可以", shortOID(step.OID))
		}
		plan.firstChanged = min(plan.firstChanged, changed)
		plan.steps = append(plan.steps, planned)
	}
	if len(plan.groups) == 0 {
		return rebasePlan{}, problemf(ErrInvalid, "计划会移除全部提交；要放弃这些提交，请使用“重置到此提交”")
	}
	for i, group := range plan.groups {
		if group.authored != needsMessage[i] {
			if needsMessage[i] {
				return rebasePlan{}, problemf(ErrInvalid, "提交 %s 需要填写新的提交说明", shortOID(group.leader.oid))
			}
			return rebasePlan{}, problemf(ErrInvalid, "提交 %s 不改说明，不应附带新的提交说明", shortOID(group.leader.oid))
		}
	}
	if plan.firstChanged == len(steps) {
		return rebasePlan{}, problemf(ErrInvalid, "计划没有改变任何提交")
	}
	return plan, nil
}

// normalizePlanMessage keeps the text as typed apart from line endings and
// blank lines around it. "" means no message was given.
func normalizePlanMessage(commit *planCommit, message string) (string, error) {
	if message == "" {
		return "", nil
	}
	name := shortOID(commit.oid)
	switch {
	case len(message) > maxRebasePlanMessageBytes:
		return "", problemf(ErrInvalid, "提交 %s 的说明超过 %d KiB", name, maxRebasePlanMessageBytes>>10)
	case !utf8.ValidString(message) || strings.ContainsRune(message, 0):
		return "", problemf(ErrInvalid, "提交 %s 的说明必须是不含 NUL 的 UTF-8 文本", name)
	case strings.TrimSpace(message) == "":
		return "", problemf(ErrInvalid, "提交 %s 的说明不能为空", name)
	}
	message = strings.ReplaceAll(message, "\r\n", "\n")
	lines := strings.Split(message, "\n")
	for strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	return strings.TrimRight(strings.Join(lines, "\n"), " \t\r\n") + "\n", nil
}

// rewritesPushed reports whether a commit whose hash changes is, or may be, on
// a remote.
func (p rebasePlan) rewritesPushed(state *rebasePlanState) bool {
	if state.push.State == PushUnknown {
		return true
	}
	for _, step := range p.steps[p.firstChanged:] {
		if step.commit.pushed {
			return true
		}
	}
	return false
}
