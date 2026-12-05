package workspace

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/rainchan/webmux/internal/pathutil"
)

type cowRecord struct {
	Path   string `json:"path"`
	Token  string `json:"token"`
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
	Branch string `json:"branch"`
	Staged string `json:"staged,omitempty"`
}

const cowMarker = "webmux-worktree-id"

func newCowRecord(tmp *pathutil.TemporaryDirectory, staged, path, branch string) (cowRecord, error) {
	info, err := os.Stat(staged)
	if err != nil {
		return cowRecord{}, err
	}
	token, err := randomID()
	if err != nil {
		return cowRecord{}, err
	}
	st := info.Sys().(*syscall.Stat_t)
	record := cowRecord{Staged: staged, Path: path, Token: token, Device: uint64(st.Dev), Inode: st.Ino, Branch: branch}
	return record, tmp.WriteMarker(filepath.Join(filepath.Base(staged), ".git", cowMarker), token)
}

func (c cowRecord) matches(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	st := info.Sys().(*syscall.Stat_t)
	if uint64(st.Dev) != c.Device || st.Ino != c.Inode {
		return false
	}
	admin := filepath.Join(path, ".git")
	info, err = os.Lstat(admin)
	if err != nil || !info.IsDir() {
		return false
	}
	marker := filepath.Join(admin, cowMarker)
	info, err = os.Lstat(marker)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(c.Token)) {
		return false
	}
	data, err := os.ReadFile(marker)
	return err == nil && string(data) == c.Token
}

func (s *Service) cowRecords(r *repositoryState) []cowRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(r.copies)
}

func (s *Service) updateCowRecord(r *repositoryState, c cowRecord, add bool) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	if err := s.requireRegistryLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	if !s.containsLocked(r) {
		s.mu.Unlock()
		return ErrNotFound
	}
	next := slices.Clone(r.copies)
	if add {
		for i, old := range next {
			if old.Path == c.Path && old.Token == c.Token {
				next = slices.Delete(next, i, i+1)
				break
			}
			if old.Path == c.Path {
				s.mu.Unlock()
				return ErrConflict
			}
		}
		if len(next) >= maxKnownWorktreesPerRepo {
			s.mu.Unlock()
			return ErrTooLarge
		}
		next = append(next, c)
	} else {
		next = slices.DeleteFunc(next, func(old cowRecord) bool { return old.Path == c.Path && old.Token == c.Token })
	}
	doc := registry{Version: 2, Repositories: make([]registration, 0, len(s.entries))}
	for _, entry := range s.entries {
		item := entry.registrationLocked()
		if entry == r {
			item.Copies = next
		}
		doc.Repositories = append(doc.Repositories, item)
	}
	s.mu.Unlock()
	if err := s.commitRegistry(doc); err != nil {
		return err
	}
	s.mu.Lock()
	r.copies = next
	s.mu.Unlock()
	r.markSnapshotDirty()
	return nil
}

func (s *Service) appendCowTrees(ctx context.Context, r *repositoryState, trees []Worktree) []Worktree {
	for _, copy := range s.cowRecords(r) {
		t := Worktree{ID: worktreeID(r.entry.ID, copy.Path), RepositoryID: r.entry.ID, Path: copy.Path, Kind: "linked", CopyOnWrite: true, Branch: strptr(copy.Branch)}
		if copy.matches(copy.Path) {
			data, err := s.git(ctx, copy.Path, "worktree", "list", "--porcelain", "-z")
			if err == nil {
				if items, err := parseWorktrees(data, r.entry.ID); err == nil && len(items) > 0 && items[0].Path == copy.Path {
					t.Head = items[0].Head
					t.Branch = items[0].Branch
					t.Detached = items[0].Detached
				}
			}
		} else {
			t.Error = "副本目录缺失或身份已变化"
		}
		trees = append(trees, t)
	}
	return trees
}

func (s *Service) removeCowDirectory(r *repositoryState, path string) error {
	for _, c := range s.cowRecords(r) {
		if c.Path == path {
			if !c.matches(path) {
				return ErrConflict
			}
			// Move into an exclusively owned parent and check identity again before
			// recursive cleanup; a replacement at the original name is untouched.
			tmp, err := pathutil.MakeTemporaryDirectory(filepath.Dir(path), ".webmux-remove-")
			if err != nil {
				return err
			}
			dst := filepath.Join(tmp.Path(), "checkout")
			if err = pathutil.PublishDirectory(path, dst); err != nil {
				return errors.Join(err, tmp.Remove())
			}
			if !c.matches(dst) {
				return errors.Join(ErrConflict, pathutil.PublishDirectory(dst, path))
			}
			if err = tmp.Remove(); err != nil {
				return err
			}
			return s.updateCowRecord(r, c, false)
		}
	}
	return ErrNotFound
}

func validCowStage(c cowRecord) bool {
	parent := filepath.Dir(c.Staged)
	return filepath.Clean(c.Staged) == c.Staged && filepath.Base(c.Staged) == "checkout" && strings.HasPrefix(filepath.Base(parent), ".webmux-cow-") && filepath.Dir(parent) == filepath.Dir(c.Path)
}

// Resolve a recorded publication interrupted between registry commit and
// exclusive rename. A foreign target always stays in place.
func (s *Service) recoverCowPublications() {
	for _, r := range s.entries {
		for _, c := range s.cowRecords(r) {
			if c.Staged == "" {
				continue
			}
			var err error
			if !c.matches(c.Path) {
				if !c.matches(c.Staged) {
					err = s.updateCowRecord(r, c, false)
				} else {
					err = pathutil.PublishDirectory(c.Staged, c.Path)
				}
			}
			if err == nil && c.matches(c.Path) {
				c.Staged = ""
				err = s.updateCowRecord(r, c, true)
			}
			if err != nil {
				slog.Warn("workspace clone publication needs attention", "repository", r.entry.ID, "error", err)
			}
		}
	}
}
