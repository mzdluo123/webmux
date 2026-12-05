package workspace

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func (s *Service) branches(ctx context.Context, r *repositoryState, repository Repository) (Branches, error) {
	result := Branches{
		Branches:      []Branch{},
		Bases:         []Base{},
		Tags:          []Tag{},
		DefaultParent: filepath.Join(filepath.Dir(r.entry.AnchorPath), filepath.Base(r.entry.AnchorPath)+".worktrees"),
	}
	data, err := s.git(ctx, r.entry.AnchorPath, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)%00%(objectname)%00%(subject)%00%(upstream:short)%00%(upstream:track,nobracket)%00%(committerdate:iso-strict)%00",
		"refs/heads/", "refs/remotes/")
	if err != nil {
		return result, err
	}
	merged, err := s.mergedIntoDefault(ctx, r.entry.AnchorPath, repository)
	if err != nil {
		return result, err
	}
	const refFields = 6
	fields := bytes.Split(data, []byte{0})
	for i := 0; i+refFields-1 < len(fields); i += refFields {
		ref := strings.TrimPrefix(string(fields[i]), "\n")
		head := string(fields[i+1])
		subject := string(fields[i+2])
		committedAt := string(fields[i+5])
		if ref == "" || strings.HasSuffix(ref, "/HEAD") {
			continue
		}
		kind := "remote"
		if name, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			kind = "local"
			branch := Branch{Name: name, Head: head, WorktreePaths: []string{}, Subject: subject, CommittedAt: committedAt}
			if upstream := string(fields[i+3]); upstream != "" {
				branch.Upstream = &upstream
				branch.Ahead, branch.Behind, branch.UpstreamGone = parseTrack(string(fields[i+4]))
			}
			for _, tree := range repository.Worktrees {
				if tree.Branch != nil && *tree.Branch == name {
					branch.WorktreePaths = append(branch.WorktreePaths, tree.Path)
				}
			}
			branch.MergedIntoDefault = merged[ref]
			result.Branches = append(result.Branches, branch)
		}
		result.Bases = append(result.Bases, Base{Name: ref, Head: head, Subject: subject, Kind: kind, CommittedAt: committedAt})
	}
	tagData, err := s.git(ctx, r.entry.AnchorPath, "for-each-ref", "--sort=-creatordate",
		"--format=%(refname:short)%00%(objecttype)%00%(objectname)%00%(*objecttype)%00%(*objectname)%00%(subject)%00%(*subject)%00%(creatordate:iso-strict)%00%(*committerdate:iso-strict)%00%(contents:subject)%00%(contents:body)%00%(taggername)%00%(taggeremail:trim)%00%(taggerdate:iso-strict)%00%(contents:signature)%00",
		"refs/tags/")
	if err != nil {
		return result, err
	}
	const tagFields = 15
	tFields := bytes.Split(tagData, []byte{0})
	for i := 0; i+tagFields-1 < len(tFields); i += tagFields {
		name := strings.TrimPrefix(string(tFields[i]), "\n")
		objType := string(tFields[i+1])
		objOID := string(tFields[i+2])
		peeledType := string(tFields[i+3])
		peeledOID := string(tFields[i+4])
		subject := string(tFields[i+5])
		peeledSubject := string(tFields[i+6])
		createdAt := string(tFields[i+7])
		peeledAt := string(tFields[i+8])
		tagSubj := strings.TrimSpace(string(tFields[i+9]))
		tagBody := strings.TrimRight(string(tFields[i+10]), "\r\n")
		taggerName := strings.TrimSpace(string(tFields[i+11]))
		taggerEmail := strings.TrimSpace(string(tFields[i+12]))
		taggedAt := strings.TrimSpace(string(tFields[i+13]))
		tagSig := strings.TrimSpace(string(tFields[i+14]))
		if name == "" {
			continue
		}
		commitOID := ""
		switch {
		case objType == "commit" && isObjectID(objOID):
			commitOID = objOID
		case peeledType == "commit" && isObjectID(peeledOID):
			commitOID = peeledOID
		default:
			continue
		}
		if peeledSubject != "" {
			subject = peeledSubject
		}
		if peeledAt != "" {
			createdAt = peeledAt
		}
		item := Tag{
			Name:        name,
			Head:        commitOID,
			Subject:     subject,
			CommittedAt: createdAt,
			Kind:        "lightweight",
		}
		if objType == "tag" {
			item.Kind = "annotated"
			item.TagOID = objOID
			msg := tagSubj
			if tagBody != "" {
				if msg != "" {
					msg += "\n\n" + tagBody
				} else {
					msg = tagBody
				}
			}
			item.Message = strings.TrimSpace(msg)
			item.TaggerName = taggerName
			item.TaggerEmail = taggerEmail
			item.TaggedAt = taggedAt
			item.Signed = tagSig != ""
		}
		result.Tags = append(result.Tags, item)
	}
	for _, tree := range repository.Worktrees {
		if tree.Kind == "main" && tree.Head != nil {
			result.DefaultBase = tree.Head
			result.DefaultBranch = tree.Branch
			subject, err := s.git(ctx, r.entry.AnchorPath, "log", "-1", "--no-show-signature", "--format=%s", *tree.Head, "--")
			if err != nil {
				return result, err
			}
			result.DefaultBaseSubject = strings.TrimSuffix(string(subject), "\n")
		}
	}
	return result, nil
}

func (s *Service) Branches(ctx context.Context, id string) (Branches, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	r, err := s.repository(id)
	if err != nil {
		return Branches{}, err
	}
	if err := acquire(ctx, r); err != nil {
		return Branches{}, err
	}
	defer release(r)
	repository, err := s.currentWorktrees(ctx, r)
	if err != nil {
		return Branches{}, err
	}
	return s.branches(ctx, r, repository)
}

// currentWorktrees reads only the repository's worktree list (Kind, Path,
// Branch, Head) without running per-worktree git status or commit lookups.
// Branches only needs worktree paths and the main worktree's head, so skipping
// status avoids holding the repository lock across O(worktrees) git status calls.
func (s *Service) currentWorktrees(ctx context.Context, r *repositoryState) (Repository, error) {
	if err := s.verifyIdentity(ctx, r); err != nil {
		return Repository{}, err
	}
	data, err := s.git(ctx, r.entry.AnchorPath, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		if ctx.Err() != nil {
			return Repository{}, ctx.Err()
		}
		return Repository{}, problemf(ErrUnavailable, "%s", err.Error())
	}
	trees, err := parseWorktrees(data, r.entry.ID)
	if err != nil {
		return Repository{}, problemf(ErrUnavailable, "%s", err.Error())
	}
	trees = s.appendCowTrees(ctx, r, trees)
	sort.SliceStable(trees, func(i, j int) bool {
		if trees[i].Kind != "linked" {
			return true
		}
		if trees[j].Kind != "linked" {
			return false
		}
		return trees[i].Path < trees[j].Path
	})
	result := repositoryResult(r.entry)
	result.Availability, result.Worktrees = "available", trees
	return result, nil
}

// recentCommitLimit bounds the start-commit history offered to the browser.
const recentCommitLimit = 50

// maxCommitStarts bounds the tips merged into one history: the local branch
// tip and its freshly fetched upstream tip.
const maxCommitStarts = 2

// RecentCommits lists up to recentCommitLimit commits reachable from any of
// the commit object ids in `from` (a branch tip and optionally its upstream
// tip), newest first, so a fetched upstream commit appears beside local
// history. A requested tip outside the capped window is appended so it stays
// visible. Only full hexadecimal object ids are accepted so a value can never
// act as an option or ref expression.
func (s *Service) RecentCommits(ctx context.Context, id string, from []string) ([]Commit, error) {
	if len(from) == 0 || len(from) > maxCommitStarts {
		return nil, problemf(ErrInvalid, "from 需要 1 到 %d 个完整的提交 ID", maxCommitStarts)
	}
	for _, oid := range from {
		if !isObjectID(oid) {
			return nil, problemf(ErrInvalid, "from 必须是完整的提交 ID")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	r, err := s.repository(id)
	if err != nil {
		return nil, err
	}
	if err := acquire(ctx, r); err != nil {
		return nil, err
	}
	defer release(r)
	if err := s.verifyIdentity(ctx, r); err != nil {
		return nil, err
	}
	for _, oid := range from {
		if _, err := s.git(ctx, r.entry.AnchorPath, "rev-parse", "--verify", "--end-of-options", oid+"^{commit}"); err != nil {
			if errorKind(err) != ErrInternal {
				return nil, err
			}
			return nil, problemf(ErrNotFound, "提交不存在")
		}
	}
	args := append([]string{"log", "-n", strconv.Itoa(recentCommitLimit), "--no-show-signature",
		"--format=%H%x00%s%x00%an%x00%cI%x00"}, from...)
	data, err := s.git(ctx, r.entry.AnchorPath, append(args, "--")...)
	if err != nil {
		return nil, err
	}
	commits := parseCommitLog(data)
	// The cap spans the merged walk, so an older requested tip can fall
	// outside it. Resolve any missing tip on its own instead of leaving the
	// browser without a row for the fetched upstream commit.
	seen := make(map[string]bool, len(commits))
	for _, commit := range commits {
		seen[commit.Hash] = true
	}
	var missing []string
	for _, oid := range from {
		if !seen[oid] {
			seen[oid] = true
			missing = append(missing, oid)
		}
	}
	if len(missing) > 0 {
		extra, err := s.describeCommits(ctx, r.entry.AnchorPath, missing)
		if err != nil {
			return nil, err
		}
		commits = append(commits, extra...)
		sort.SliceStable(commits, func(i, j int) bool {
			return commitTime(commits[i].CommittedAt).After(commitTime(commits[j].CommittedAt))
		})
	}
	return commits, nil
}

func parseCommitLog(data []byte) []Commit {
	commits := []Commit{}
	fields := bytes.Split(data, []byte{0})
	for i := 0; i+3 < len(fields); i += 4 {
		commits = append(commits, Commit{
			Hash:        strings.TrimPrefix(string(fields[i]), "\n"),
			Subject:     string(fields[i+1]),
			Author:      string(fields[i+2]),
			CommittedAt: string(fields[i+3]),
		})
	}
	return commits
}

func commitTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func isObjectID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// unsupportedContents is deliberately conservative: removal never traverses or
// cleans another repository, including ignored nested repositories/submodules.
func (s *Service) unsupportedContents(ctx context.Context, tree Worktree) error {
	data, err := s.git(ctx, tree.Path, "ls-files", "--stage", "-z")
	if err != nil {
		return err
	}
	for _, entry := range bytes.Split(data, []byte{0}) {
		if bytes.HasPrefix(entry, []byte("160000 ")) {
			return errors.New("工作树含子模块，请在终端处理")
		}
	}
	return filepath.WalkDir(tree.Path, func(path string, entry fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			return walkErr
		}
		if path == tree.Path {
			return nil
		}
		if entry.Name() == ".git" {
			if filepath.Dir(path) != tree.Path {
				return errors.New("工作树含嵌套 Git 仓库，请在终端处理")
			}
			if entry.IsDir() {
				return filepath.SkipDir
			}
		}
		if entry.IsDir() {
			// Bare repositories have no .git entry.
			if stat, err := os.Stat(filepath.Join(path, "HEAD")); err == nil && !stat.IsDir() {
				if objects, err := os.Stat(filepath.Join(path, "objects")); err == nil && objects.IsDir() {
					return errors.New("工作树含嵌套 bare 仓库，请在终端处理")
				}
			}
		}
		return nil
	})
}
