package workspace

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rainchan/webmux/internal/statefile"
)

const (
	gitShelfVersion = 1
	// MaxShelfEntries bounds the entries of all repositories together. A full
	// shelf refuses new entries; nothing is evicted.
	MaxShelfEntries   = 100
	maxShelfNameRunes = 100

	// ShelfPending marks an entry whose changes may still be in the worktree
	// because the operation that stored it did not finish.
	ShelfPending = "pending"
	// ShelfComplete marks an entry whose changes left the worktree.
	ShelfComplete = "complete"
)

// shelfRecord is one durable entry. Its ID is the ID of the operation that
// created it, so a restart can match the two.
type shelfRecord struct {
	ID           string            `json:"id"`
	CommonDir    string            `json:"commonDir"`
	WorktreeID   string            `json:"worktreeId"`
	WorktreePath string            `json:"worktreePath"`
	Branch       string            `json:"branch,omitempty"`
	HeadOID      string            `json:"headOid,omitempty"`
	Name         string            `json:"name"`
	State        string            `json:"state"`
	CreatedAt    time.Time         `json:"createdAt"`
	PatchSHA256  string            `json:"patchSha256"`
	Patch        string            `json:"patch"`
	Files        []shelfFileRecord `json:"files"`
}

// shelfFileRecord describes one path. The digests cover the exact bytes on
// disk with the change (shelved) and without it (remaining); a missing side
// has none. Perm restores the mode of a file the entry recreates.
type shelfFileRecord struct {
	Path            string `json:"path"`
	Status          string `json:"status"`
	OldMode         string `json:"oldMode,omitempty"`
	NewMode         string `json:"newMode,omitempty"`
	Binary          bool   `json:"binary,omitempty"`
	Additions       int    `json:"additions"`
	Deletions       int    `json:"deletions"`
	Perm            uint32 `json:"perm,omitempty"`
	ShelvedSHA256   string `json:"shelvedSha256,omitempty"`
	RemainingSHA256 string `json:"remainingSha256,omitempty"`
}

type gitShelfLedger struct {
	V       int           `json:"v"`
	Entries []shelfRecord `json:"entries"`
}

// shelfStore serializes writers with saveMu; mu only guards the fields. Stored
// records are never modified in place.
type shelfStore struct {
	saveMu    sync.Mutex
	mu        sync.Mutex
	handle    *statefile.Handle[gitShelfLedger]
	available bool
	problem   string
	records   []shelfRecord
}

func (r shelfRecord) patchBytes() ([]byte, error) {
	patch, err := base64.StdEncoding.DecodeString(r.Patch)
	if err != nil || digestHex(patch) != r.PatchSHA256 {
		return nil, problemf(ErrUnavailable, "搁置条目「%s」的补丁校验失败", r.Name)
	}
	return patch, nil
}

func validateGitShelf(stored gitShelfLedger) error {
	if stored.V != gitShelfVersion || stored.Entries == nil {
		return errors.New("不支持或损坏的搁置架状态")
	}
	if len(stored.Entries) > MaxShelfEntries {
		return fmt.Errorf("搁置条目超过 %d 条上限", MaxShelfEntries)
	}
	ids := make(map[string]bool, len(stored.Entries))
	for _, r := range stored.Entries {
		if !validBaselineRefID(r.ID) || ids[r.ID] || r.CommonDir == "" || r.CreatedAt.IsZero() ||
			(r.State != ShelfPending && r.State != ShelfComplete) || !validShelfName(r.Name) {
			return errors.New("搁置条目身份无效")
		}
		ids[r.ID] = true
		if len(r.Patch) == 0 || len(r.Files) == 0 || len(r.Files) > MaxPatchFiles {
			return errors.New("搁置条目内容无效")
		}
		if patch, err := r.patchBytes(); err != nil || len(patch) > MaxPatchBytes {
			return errors.New("搁置条目补丁校验失败")
		}
		for _, file := range r.Files {
			if patchPathIssue(file.Path) != nil {
				return errors.New("搁置条目路径无效")
			}
		}
	}
	return nil
}

func validShelfName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && utf8.ValidString(name) &&
		utf8.RuneCountInString(name) <= maxShelfNameRunes && !strings.ContainsFunc(name, isControlRune)
}

func isControlRune(r rune) bool { return r < 0x20 || r == 0x7f }

func (s *Service) loadShelves() {
	handle, stored, err := statefile.Open[gitShelfLedger](s.stateDir, statefile.GitShelf, validateGitShelf)
	s.shelves.handle = handle
	s.shelves.available = err == nil || statefile.IsKind(err, statefile.Missing)
	if !s.shelves.available {
		s.shelves.problem = "搁置架存储不可用: " + err.Error()
		return
	}
	s.shelves.records = stored.Entries
}

func (s *Service) closeShelves() {
	s.shelves.mu.Lock()
	defer s.shelves.mu.Unlock()
	if s.shelves.handle != nil {
		s.shelves.handle.Close()
	}
	s.shelves.available = false
	s.shelves.problem = "搁置架存储已关闭"
}

// ShelvesStorageError reports why shelf entries cannot be stored.
func (s *Service) ShelvesStorageError() error {
	if s == nil {
		return statefile.ErrUnavailableStore()
	}
	return s.shelves.handle.Err()
}

func (s *Service) shelfRecords() ([]shelfRecord, error) {
	s.shelves.mu.Lock()
	defer s.shelves.mu.Unlock()
	if !s.shelves.available {
		return nil, problemf(ErrUnavailable, "%s", firstNonEmpty(s.shelves.problem, "搁置架存储不可用"))
	}
	return s.shelves.records, nil
}

func (s *Service) shelfRecord(commonDir, id string) (shelfRecord, error) {
	records, err := s.shelfRecords()
	if err != nil {
		return shelfRecord{}, err
	}
	for _, record := range records {
		if record.ID == id && record.CommonDir == commonDir {
			return record, nil
		}
	}
	return shelfRecord{}, problemf(ErrNotFound, "搁置条目不存在，可能已被取回或删除，请刷新")
}

func (s *Service) updateShelves(update func([]shelfRecord) []shelfRecord) error {
	s.shelves.saveMu.Lock()
	defer s.shelves.saveMu.Unlock()
	records, err := s.shelfRecords()
	if err != nil {
		return err
	}
	next := required(update(slices.Clone(records)))
	if len(next) > MaxShelfEntries {
		return shelfFullError()
	}
	err = s.shelves.handle.Commit(gitShelfLedger{V: gitShelfVersion, Entries: next})
	if statefile.IsKind(err, statefile.TooLarge) {
		return shelfFullError()
	}
	if err != nil {
		if statefile.IsKind(err, statefile.CommitUncertain) {
			// Memory and disk may disagree now. Refuse further changes until a
			// restart reads the file again.
			s.shelves.mu.Lock()
			s.shelves.available = false
			s.shelves.problem = "搁置架保存结果不确定，请重启服务后核对"
			s.shelves.mu.Unlock()
		}
		return problemf(ErrUnavailable, "无法保存搁置架: %v", err)
	}
	s.shelves.mu.Lock()
	s.shelves.records = next
	s.shelves.mu.Unlock()
	return nil
}

// shelfHasRoom reports whether record would still fit next to all others.
func (s *Service) shelfHasRoom(record shelfRecord) bool {
	records, err := s.shelfRecords()
	next := append(slices.Clone(records), record)
	return err == nil && len(next) <= MaxShelfEntries && s.shelves.handle.Fits(gitShelfLedger{V: gitShelfVersion, Entries: next})
}

func shelfFullError() error {
	return problemf(ErrBlocked, "搁置架已满，请先导出并删除不再需要的条目；不会自动清除旧条目")
}

func (s *Service) removeShelf(id string) error {
	return s.updateShelves(func(records []shelfRecord) []shelfRecord {
		return slices.DeleteFunc(records, func(r shelfRecord) bool { return r.ID == id })
	})
}

func (s *Service) completeShelf(id string) error {
	return s.updateShelves(func(records []shelfRecord) []shelfRecord {
		for i := range records {
			if records[i].ID == id {
				records[i].State = ShelfComplete
			}
		}
		return records
	})
}

// persistShelf stores the entry and reads it back from disk. Only after it
// returns may the shelved changes leave the worktree.
func (s *Service) persistShelf(record shelfRecord) error {
	if err := s.updateShelves(func(records []shelfRecord) []shelfRecord {
		return append(records, record)
	}); err != nil {
		return err
	}
	stored, err := statefile.ReadSnapshot[gitShelfLedger](s.stateDir, statefile.GitShelf, validateGitShelf)
	if err == nil && slices.ContainsFunc(stored.Entries, func(r shelfRecord) bool {
		return r.ID == record.ID && r.PatchSHA256 == record.PatchSHA256
	}) {
		return nil
	}
	_ = s.removeShelf(record.ID)
	return problemf(ErrUnavailable, "搁置条目写入后校验失败，工作树未改动")
}
