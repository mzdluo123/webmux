package workspace

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/rainchan/webmux/internal/statefile"
)

const (
	changelistsVersion = 1

	// MaxChangelists and MaxChangelistPaths bound one worktree's grouping.
	MaxChangelists     = 50
	MaxChangelistPaths = 2000

	maxChangelistSets      = 500
	maxChangelistNameRunes = 80
)

// Changelist is a named group of changed paths. It is only a view of the
// worktree: no Git command ever reads it and a commit ignores it.
type Changelist struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// ChangelistSet is the grouping of one worktree. Paths without a list are
// ungrouped. A path stays assigned while it has no changes, so it rejoins its
// list when it changes again.
type ChangelistSet struct {
	RepositoryID string       `json:"repositoryId"`
	WorktreeID   string       `json:"worktreeId"`
	Revision     int          `json:"revision"`
	Lists        []Changelist `json:"lists"`
}

type changelistLedger struct {
	V    int             `json:"v"`
	Sets []ChangelistSet `json:"sets"`
}

// changelistStore serializes writers with saveMu; mu only guards the fields.
// Stored sets are replaced, never modified in place.
type changelistStore struct {
	saveMu    sync.Mutex
	mu        sync.Mutex
	handle    *statefile.Handle[changelistLedger]
	available bool
	problem   string
	sets      []ChangelistSet
}

func validateChangelists(stored changelistLedger) error {
	if stored.V != changelistsVersion || stored.Sets == nil || len(stored.Sets) > maxChangelistSets {
		return errors.New("不支持或损坏的变更集状态")
	}
	seen := make(map[string]bool, len(stored.Sets))
	for _, set := range stored.Sets {
		key := set.RepositoryID + "\x00" + set.WorktreeID
		if set.RepositoryID == "" || !validBaselineRefID(set.WorktreeID) || set.Revision < 1 || set.Lists == nil || seen[key] {
			return errors.New("变更集记录身份无效")
		}
		seen[key] = true
		if err := validateChangelistSet(set.Lists); err != nil {
			return err
		}
	}
	return nil
}

func validateChangelistSet(lists []Changelist) error {
	if len(lists) > MaxChangelists {
		return problemf(ErrInvalid, "每个工作树最多 %d 个变更集", MaxChangelists)
	}
	ids, names, paths := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, list := range lists {
		if !validBaselineRefID(list.ID) || ids[list.ID] {
			return problemf(ErrInvalid, "变更集标识无效或重复")
		}
		ids[list.ID] = true
		if list.Name == "" || list.Name != strings.TrimSpace(list.Name) || !utf8.ValidString(list.Name) ||
			utf8.RuneCountInString(list.Name) > maxChangelistNameRunes || strings.ContainsFunc(list.Name, isControlRune) {
			return problemf(ErrInvalid, "变更集名称须为 1 到 %d 个字符，且不含控制字符", maxChangelistNameRunes)
		}
		if names[list.Name] {
			return problemf(ErrInvalid, "变更集名称「%s」重复", list.Name)
		}
		names[list.Name] = true
		if list.Paths == nil {
			return problemf(ErrInvalid, "变更集缺少路径列表")
		}
		for _, path := range list.Paths {
			if patchPathIssue(path) != nil {
				return problemf(ErrInvalid, "变更集包含无效路径")
			}
			if paths[path] {
				return problemf(ErrInvalid, "路径 %s 只能属于一个变更集", path)
			}
			paths[path] = true
		}
	}
	if len(paths) > MaxChangelistPaths {
		return problemf(ErrInvalid, "每个工作树最多为 %d 个路径分组", MaxChangelistPaths)
	}
	return nil
}

func (s *Service) loadChangelists() {
	handle, stored, err := statefile.Open[changelistLedger](s.stateDir, statefile.GitChangelists, validateChangelists)
	s.changelists.handle = handle
	s.changelists.available = err == nil || statefile.IsKind(err, statefile.Missing)
	if !s.changelists.available {
		s.changelists.problem = "变更集存储不可用: " + err.Error()
		return
	}
	s.changelists.sets = stored.Sets
}

func (s *Service) closeChangelists() {
	s.changelists.mu.Lock()
	defer s.changelists.mu.Unlock()
	if s.changelists.handle != nil {
		s.changelists.handle.Close()
	}
	s.changelists.available = false
	s.changelists.problem = "变更集存储已关闭"
}

// ChangelistsStorageError reports why changelists cannot be stored.
func (s *Service) ChangelistsStorageError() error {
	if s == nil {
		return statefile.ErrUnavailableStore()
	}
	return s.changelists.handle.Err()
}

func (s *Service) changelistSets() ([]ChangelistSet, error) {
	s.changelists.mu.Lock()
	defer s.changelists.mu.Unlock()
	if !s.changelists.available {
		return nil, problemf(ErrUnavailable, "%s", firstNonEmpty(s.changelists.problem, "变更集存储不可用"))
	}
	return s.changelists.sets, nil
}

// saveChangelists publishes next; the caller holds saveMu.
func (s *Service) saveChangelists(next []ChangelistSet) error {
	err := s.changelists.handle.Commit(changelistLedger{V: changelistsVersion, Sets: next})
	if statefile.IsKind(err, statefile.TooLarge) {
		return problemf(ErrBlocked, "变更集占用已达上限，请先删除不需要的变更集")
	}
	if err != nil {
		return problemf(ErrUnavailable, "无法保存变更集: %v", err)
	}
	s.changelists.mu.Lock()
	s.changelists.sets = next
	s.changelists.mu.Unlock()
	return nil
}

func findChangelistSet(sets []ChangelistSet, repositoryID, worktreeID string) int {
	return slices.IndexFunc(sets, func(set ChangelistSet) bool {
		return set.RepositoryID == repositoryID && set.WorktreeID == worktreeID
	})
}

// GetChangelists returns the grouping of a worktree; revision 0 means none
// was saved yet.
func (s *Service) GetChangelists(ctx context.Context, repositoryID, worktreeID string) (ChangelistSet, error) {
	if _, err := s.LocateWorktree(ctx, repositoryID, worktreeID); err != nil {
		return ChangelistSet{}, err
	}
	sets, err := s.changelistSets()
	if err != nil {
		return ChangelistSet{}, err
	}
	if i := findChangelistSet(sets, repositoryID, worktreeID); i >= 0 {
		return sets[i], nil
	}
	return ChangelistSet{RepositoryID: repositoryID, WorktreeID: worktreeID, Lists: []Changelist{}}, nil
}

// UpdateChangelists replaces the grouping of a worktree. A list without an ID
// is new. A baseRevision other than the current one means another client
// changed the grouping first.
func (s *Service) UpdateChangelists(ctx context.Context, repositoryID, worktreeID string, baseRevision int, lists []Changelist) (ChangelistSet, error) {
	if _, err := s.LocateWorktree(ctx, repositoryID, worktreeID); err != nil {
		return ChangelistSet{}, err
	}
	set := ChangelistSet{RepositoryID: repositoryID, WorktreeID: worktreeID, Revision: baseRevision + 1, Lists: make([]Changelist, 0, len(lists))}
	for _, list := range lists {
		if list.ID == "" {
			id, err := randomID()
			if err != nil {
				return ChangelistSet{}, err
			}
			list.ID = id
		}
		list.Name = strings.TrimSpace(list.Name)
		list.Paths = required(slices.Clone(list.Paths))
		slices.Sort(list.Paths)
		set.Lists = append(set.Lists, list)
	}
	if err := validateChangelistSet(set.Lists); err != nil {
		return ChangelistSet{}, err
	}
	s.changelists.saveMu.Lock()
	defer s.changelists.saveMu.Unlock()
	sets, err := s.changelistSets()
	if err != nil {
		return ChangelistSet{}, err
	}
	next := slices.Clone(sets)
	i := findChangelistSet(next, repositoryID, worktreeID)
	current := 0
	if i >= 0 {
		current = next[i].Revision
	}
	if baseRevision != current {
		return ChangelistSet{}, problemf(ErrStale, "变更集已在其他位置修改，请刷新后重试")
	}
	if i >= 0 {
		next[i] = set
	} else {
		if len(next) >= maxChangelistSets {
			return ChangelistSet{}, problemf(ErrBlocked, "使用变更集的工作树已达 %d 个上限", maxChangelistSets)
		}
		next = append(next, set)
	}
	if err := s.saveChangelists(next); err != nil {
		return ChangelistSet{}, err
	}
	return set, nil
}

// purgeChangelists forgets the grouping of a removed worktree, or of every
// worktree of an unregistered repository when worktreeID is empty.
func (s *Service) purgeChangelists(repositoryID, worktreeID string) {
	s.changelists.saveMu.Lock()
	defer s.changelists.saveMu.Unlock()
	sets, err := s.changelistSets()
	if err != nil {
		return
	}
	next := slices.DeleteFunc(slices.Clone(sets), func(set ChangelistSet) bool {
		return set.RepositoryID == repositoryID && (worktreeID == "" || set.WorktreeID == worktreeID)
	})
	if len(next) == len(sets) {
		return
	}
	if err := s.saveChangelists(required(next)); err != nil {
		slog.Warn("purge changelists failed", "repository", repositoryID, "worktree", worktreeID, "error", err)
	}
}
