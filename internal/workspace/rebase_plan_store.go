package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/pathutil"
)

const (
	storedRebasePlanVersion = 1
	rebasePlanFile          = "plan"
	// planCarrierPrefix starts every carrier message. "fixup -C" strips the
	// first paragraph of a message that begins with "amend!", so a message
	// which itself begins that way stays complete.
	planCarrierPrefix = "amend! webmux\n\n"
)

// storedRebasePlan is what a restarted service needs to continue and verify a
// plan. The commit behind rebasePlanPrefix holds it as a file; its ancestors
// are the carriers, commits without content whose messages are the planned
// ones.
type storedRebasePlan struct {
	V           int                `json:"v"`
	OperationID string             `json:"operationId"`
	StartedAt   time.Time          `json:"startedAt"`
	Branch      string             `json:"branch"`
	HeadOID     string             `json:"headOid"`
	BaseOID     string             `json:"baseOid"`
	Steps       []storedPlanStep   `json:"steps"`
	Results     []storedPlanResult `json:"results"`
}

type storedPlanStep struct {
	OID    string `json:"oid"`
	Action string `json:"action"`
}

// storedPlanResult is one commit the plan produces: it keeps the leader's
// author, and its message unless a carrier replaces it.
type storedPlanResult struct {
	Leader  string `json:"leader"`
	Carrier string `json:"carrier,omitempty"`
}

func (p *storedRebasePlan) recoveryRef() string { return recoveryRefPrefix + p.OperationID }

// recoveryCommand returns the finished branch to its old commit. --keep
// refuses instead of overwriting uncommitted changes.
func (p *storedRebasePlan) recoveryCommand() string { return "git reset --keep " + p.HeadOID }

// leaderOf names the kept commit whose message a carrier holds, or oid itself.
func (p *storedRebasePlan) leaderOf(oid string) string {
	for _, result := range p.Results {
		if result.Carrier == oid {
			return result.Leader
		}
	}
	return oid
}

// saveRebasePlan writes the carriers and the plan and pins them with a ref.
// Nothing the user typed leaves Git's object store.
func (s *Service) saveRebasePlan(ctx context.Context, cwd, opID string, state *rebasePlanState, plan rebasePlan) (*storedRebasePlan, error) {
	emptyTree, err := s.gitObject(ctx, cwd, nil, nil, "mktree")
	if err != nil {
		return nil, err
	}
	stored := &storedRebasePlan{
		V: storedRebasePlanVersion, OperationID: opID, StartedAt: time.Now().UTC(),
		Branch: state.branch, HeadOID: state.headOID, BaseOID: state.baseOID,
	}
	for _, step := range plan.steps {
		stored.Steps = append(stored.Steps, storedPlanStep{OID: step.commit.oid, Action: step.action})
	}
	parent := []string{}
	for _, group := range plan.groups {
		result := storedPlanResult{Leader: group.leader.oid}
		if group.rewritten() {
			message, encoding := []byte(group.message), "UTF-8"
			if !group.authored {
				message, encoding = group.leader.rawMessage, firstNonEmpty(group.leader.encoding, encoding)
			}
			args := append([]string{"-c", "i18n.commitEncoding=" + encoding, "commit-tree", "--no-gpg-sign", emptyTree}, parent...)
			content := append([]byte(planCarrierPrefix), message...)
			if result.Carrier, err = s.gitObject(ctx, cwd, content, recoveryCommitEnv, args...); err != nil {
				return nil, err
			}
			parent = []string{"-p", result.Carrier}
		}
		stored.Results = append(stored.Results, result)
	}

	data, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	blob, err := s.gitObject(ctx, cwd, data, nil, "hash-object", "-w", "--stdin")
	if err != nil {
		return nil, err
	}
	tree, err := s.gitObject(ctx, cwd, []byte("100644 blob "+blob+"\t"+rebasePlanFile+"\n"), nil, "mktree")
	if err != nil {
		return nil, err
	}
	args := append([]string{"commit-tree", "--no-gpg-sign", "-m", "webmux rebase plan", tree}, parent...)
	commit, err := s.gitObject(ctx, cwd, nil, recoveryCommitEnv, args...)
	if err != nil {
		return nil, err
	}
	return stored, s.createRecoveryRef(ctx, cwd, rebasePlanPrefix+opID, commit)
}

// gitObject runs a command that writes one object and prints its name.
func (s *Service) gitObject(ctx context.Context, cwd string, input []byte, env []string, args ...string) (string, error) {
	out, _, err := s.gitInputOutput(ctx, cwd, bytes.NewReader(input), env, args...)
	if err != nil {
		return "", err
	}
	oid := strings.TrimSpace(string(out))
	if !isObjectID(oid) {
		return "", problemf(ErrInternal, "Git 未返回对象哈希")
	}
	return oid, nil
}

func (s *Service) loadRebasePlan(ctx context.Context, cwd, opID string) (*storedRebasePlan, error) {
	unreadable := problemf(ErrNotFound, "变基计划 %s 的记录缺失或无法读取", opID)
	if len(opID) != 32 || strings.Trim(opID, "0123456789abcdef") != "" {
		return nil, unreadable
	}
	data, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput, "cat-file", "blob", rebasePlanPrefix+opID+":"+rebasePlanFile)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, unreadable
	}
	stored := &storedRebasePlan{}
	if err := json.Unmarshal(data, stored); err != nil || stored.V != storedRebasePlanVersion || stored.OperationID != opID ||
		len(stored.Steps) == 0 || len(stored.Results) == 0 || !isObjectID(stored.BaseOID) || !isObjectID(stored.HeadOID) {
		return nil, unreadable
	}
	return stored, nil
}

// todo is the instruction list for git rebase. It holds only commands and full
// object names.
func (p *storedRebasePlan) todo() string {
	var lines strings.Builder
	group := -1
	carry := func() {
		if group >= 0 && p.Results[group].Carrier != "" {
			fmt.Fprintf(&lines, "fixup -C %s\n", p.Results[group].Carrier)
		}
	}
	for _, step := range p.Steps {
		switch step.Action {
		case RebasePick, RebaseReword:
			carry()
			group++
			fmt.Fprintf(&lines, "pick %s\n", step.OID)
		case RebaseSquash, RebaseFixup:
			fmt.Fprintf(&lines, "fixup %s\n", step.OID)
		case RebaseDrop:
			fmt.Fprintf(&lines, "drop %s\n", step.OID)
		}
	}
	carry()
	return lines.String()
}

const (
	// rebasePlanMarker names, inside Git's own rebase directory, the operation
	// a running rebase belongs to. Git removes it together with the directory.
	rebasePlanMarker = "webmux-operation"
	// planSequenceEditor replaces the instruction list Git generated. Git runs
	// it through a shell, so everything variable arrives by environment.
	planSequenceEditor = `f() { cp "$WEBMUX_REBASE_TODO" "$1" && printf %s "$WEBMUX_REBASE_OPERATION" >"${1%/*}/` + rebasePlanMarker + `"; }; f`
)

// withPlanTodo runs fn with the environment that makes Git take todo as its
// instruction list.
func withPlanTodo(opID, todo string, fn func(env []string) gitExit) gitExit {
	tmp, err := pathutil.MakeTemporaryDirectory("", "webmux-rebase-")
	if err != nil {
		return gitExit{err: err, stderr: err.Error()}
	}
	defer func() { _ = tmp.Remove() }()
	path, err := tmp.WriteFile("todo", []byte(todo))
	if err != nil {
		return gitExit{err: err, stderr: err.Error()}
	}
	return fn([]string{
		"GIT_SEQUENCE_EDITOR=" + planSequenceEditor,
		"WEBMUX_REBASE_TODO=" + filepath.ToSlash(path),
		"WEBMUX_REBASE_OPERATION=" + opID,
	})
}

// planGitConfig keeps the user's rebase, commit and comment settings from
// changing the confirmed plan or its messages.
var planGitConfig = []string{
	"-c", "rebase.autoSquash=false",
	"-c", "rebase.autoStash=false",
	"-c", "rebase.updateRefs=false",
	"-c", "rebase.rebaseMerges=false",
	"-c", "rebase.missingCommitsCheck=ignore",
	"-c", "rebase.abbreviateCommands=false",
	"-c", "rebase.rescheduleFailedExec=false",
	"-c", "core.commentChar=#",
	"-c", "commit.cleanup=verbatim",
	"-c", "commit.status=false",
	"-c", "commit.verbose=false",
}

func (s *Service) runPlanGit(ctx context.Context, cwd, reflogTag string, env []string, args ...string) gitExit {
	return s.runMutatingGit(ctx, cwd, reflogTag, rebasePlanTimeout, env, append(append([]string{}, planGitConfig...), args...)...)
}
