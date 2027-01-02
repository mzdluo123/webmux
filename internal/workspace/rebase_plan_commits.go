package workspace

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"unicode/utf8"
)

// planCommit is one commit of a range as Git stores and as it displays it.
type planCommit struct {
	oid      string
	tree     string
	subject  string
	message  string // decoded to UTF-8, without trailing line breaks
	author   string // "name <email>", decoded
	name     string
	email    string
	date     string // author date as "seconds zone"
	authored string // author date in ISO 8601
	lossy    bool

	rawMessage []byte
	encoding   string // of rawMessage, empty for UTF-8
	signed     bool

	empty  bool
	pushed bool
}

// readPlanCommits reads the commits tip reaches and base does not, oldest
// first. The range must not hold merges.
func (s *Service) readPlanCommits(ctx context.Context, cwd, baseOID, tipOID string) ([]planCommit, error) {
	const fields = 8
	data, err := ReadGit(ctx, cwd, maxWorkspaceGitOutput,
		"log", "-z", "--reverse", "--topo-order", "--no-show-signature", "--no-notes", "--encoding=UTF-8", "--date=raw",
		"--format=%H%x00%T%x00%s%x00%an%x00%ae%x00%ad%x00%aI%x00%B", tipOID, "^"+baseOID, "--")
	if err != nil || len(data) == 0 {
		return nil, err
	}
	parts := strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	if len(parts)%fields != 0 {
		return nil, problemf(ErrInternal, "无法解析提交列表")
	}
	parentTree, err := s.readTreeOIDForCommit(ctx, cwd, baseOID)
	if err != nil {
		return nil, err
	}
	commits := make([]planCommit, 0, len(parts)/fields)
	for ; len(parts) > 0; parts = parts[fields:] {
		commit := planCommit{
			oid: parts[0], tree: parts[1], subject: parts[2],
			name: parts[3], email: parts[4], author: parts[3] + " <" + parts[4] + ">",
			date: parts[5], authored: parts[6], message: strings.TrimRight(parts[7], "\r\n"),
		}
		commit.lossy = !utf8.ValidString(commit.message) || strings.ContainsRune(commit.message, utf8.RuneError)
		commit.empty = commit.tree == parentTree
		parentTree = commit.tree
		commits = append(commits, commit)
	}
	return commits, s.readRawCommits(ctx, cwd, commits)
}

// readRawCommits adds what only the stored object tells: the message bytes,
// their encoding and whether there is a signature.
func (s *Service) readRawCommits(ctx context.Context, cwd string, commits []planCommit) error {
	var names strings.Builder
	for _, commit := range commits {
		names.WriteString(commit.oid + "\n")
	}
	data, err := ReadGitInput(ctx, cwd, maxWorkspaceGitOutput, strings.NewReader(names.String()), "cat-file", "--batch")
	if err != nil {
		return err
	}
	invalid := problemf(ErrInternal, "无法解析提交对象")
	for i := range commits {
		head, rest, ok := bytes.Cut(data, []byte("\n"))
		info := strings.Fields(string(head))
		if !ok || len(info) != 3 || info[0] != commits[i].oid || info[1] != "commit" {
			return invalid
		}
		size, err := strconv.Atoi(info[2])
		if err != nil || size < 0 || size >= len(rest) {
			return invalid
		}
		header, message, ok := bytes.Cut(rest[:size], []byte("\n\n"))
		if !ok {
			return invalid
		}
		data = rest[size+1:]
		commits[i].rawMessage = message
		for line := range bytes.SplitSeq(header, []byte("\n")) {
			key, value, _ := strings.Cut(string(line), " ")
			switch key {
			case "encoding":
				commits[i].encoding = value
			case "gpgsig", "gpgsig-sha256":
				commits[i].signed = true
			}
		}
	}
	return nil
}

// readRangeDiff describes what taking a clean checkout of tipOID back to
// baseOID and through every commit in between writes: each touched path tip no
// longer has is incoming with the mode it had last.
func readRangeDiff(ctx context.Context, cwd string, commits []planCommit) (targetDiff, error) {
	diff := targetDiff{incoming: map[string]string{}, outgoing: map[string]bool{}, changed: map[string]bool{}}
	var names strings.Builder
	for _, commit := range commits {
		names.WriteString(commit.oid + "\n")
	}
	data, err := ReadGitInput(ctx, cwd, maxWorkspaceGitOutput, strings.NewReader(names.String()),
		"diff-tree", "--stdin", "-r", "--raw", "--no-abbrev", "-z", "--no-renames", "--no-commit-id")
	if err != nil {
		return diff, err
	}
	fields := strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		// ":<old mode> <new mode> <old oid> <new oid> <status>"
		meta := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		if len(meta) != 5 {
			return diff, problemf(ErrInternal, "无法解析提交差异")
		}
		path := fields[i+1]
		if meta[4] == "D" {
			diff.incoming[path] = meta[0]
			delete(diff.outgoing, path)
		} else {
			diff.outgoing[path] = true
			delete(diff.incoming, path)
		}
	}
	return diff, nil
}
