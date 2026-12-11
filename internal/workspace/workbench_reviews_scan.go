package workspace

import (
	"bytes"
	"cmp"
	"context"
	"os"
	"slices"
	"strings"
	"time"
)

// ReviewFileState reports the live server-observed content identity and reviewed
// status of one changed file in either "uncommitted" or "task" scope.
type ReviewFileState struct {
	Scope          string     `json:"scope"`
	Area           string     `json:"area"`
	Path           string     `json:"path"`
	OldPath        string     `json:"oldPath,omitempty"`
	Status         string     `json:"status"`
	BaseMode       string     `json:"baseMode,omitempty"`
	BaseIdentity   string     `json:"baseIdentity,omitempty"`
	TargetMode     string     `json:"targetMode,omitempty"`
	TargetIdentity string     `json:"targetIdentity,omitempty"`
	Reviewed       bool       `json:"reviewed"`
	ReviewedAt     *time.Time `json:"reviewedAt,omitempty"`
}

func normalizeGitMode(mode string) string {
	if mode == "000000" {
		return ""
	}
	return mode
}

func normalizeGitOID(oid string) string {
	if strings.Trim(oid, "0") == "" {
		return ""
	}
	return oid
}

func reviewIdentityMatches(a, b ReviewMarkIdentity) bool {
	return a.Scope == b.Scope &&
		a.Area == b.Area &&
		a.Path == b.Path &&
		a.OldPath == b.OldPath &&
		normalizeGitMode(a.BaseMode) == normalizeGitMode(b.BaseMode) &&
		normalizeGitOID(a.BaseIdentity) == normalizeGitOID(b.BaseIdentity) &&
		normalizeGitMode(a.TargetMode) == normalizeGitMode(b.TargetMode) &&
		normalizeGitOID(a.TargetIdentity) == normalizeGitOID(b.TargetIdentity)
}

func reviewSlotKey(area, path string) string {
	return area + "\x00" + path
}

func (s *Service) collectUncommittedReviewFiles(ctx context.Context, loc WorktreeLocation) ([]ReviewFileState, error) {
	data, err := ReadGit(ctx, loc.Path, maxWorkspaceGitOutput, "status", "--porcelain=v2", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	files := make([]ReviewFileState, 0)
	if len(data) == 0 {
		return files, nil
	}
	var wtRoot *os.Root
	defer func() {
		if wtRoot != nil {
			_ = wtRoot.Close()
		}
	}()
	scanFile := func(relPath, indexMode string) (worktreeFileScan, error) {
		if wtRoot == nil {
			r, oErr := openWorktreeRoot(loc.Path)
			if oErr != nil {
				return worktreeFileScan{}, oErr
			}
			wtRoot = r
		}
		return s.scanWorktreeFileWithRoot(ctx, wtRoot, loc.Path, relPath, indexMode)
	}
	records := bytes.Split(bytes.TrimSuffix(data, []byte{0}), []byte{0})
	for i := 0; i < len(records); i++ {
		rec := string(records[i])
		if len(rec) < 3 {
			continue
		}
		switch rec[0] {
		case 'u':
			fields := strings.SplitN(rec, " ", 11)
			if len(fields) < 11 {
				continue
			}
			relPath := strings.TrimSuffix(fields[10], "/")
			if relPath == "" {
				continue
			}
			wtScan, _ := scanFile(relPath, "conflict")
			files = append(files, ReviewFileState{
				Scope:          ReviewScopeUncommitted,
				Area:           ReviewAreaUnstaged,
				Path:           relPath,
				Status:         "U",
				BaseIdentity:   "conflicted",
				TargetMode:     normalizeGitMode(wtScan.mode),
				TargetIdentity: wtScan.sum,
			})
		case '1', '2':
			limit := 9
			if rec[0] == '2' {
				limit = 10
			}
			fields := strings.SplitN(rec, " ", limit)
			if len(fields) < limit {
				continue
			}
			xy := fields[1]
			headMode := normalizeGitMode(fields[3])
			indexMode := normalizeGitMode(fields[4])
			headOID := normalizeGitOID(fields[6])
			indexOID := normalizeGitOID(fields[7])
			relPath := strings.TrimSuffix(fields[limit-1], "/")
			oldPath := ""
			if rec[0] == '2' && i+1 < len(records) {
				i++
				oldPath = strings.TrimSuffix(string(records[i]), "/")
			}
			if relPath == "" {
				continue
			}
			if len(xy) == 2 && xy[0] != '.' {
				files = append(files, ReviewFileState{
					Scope:          ReviewScopeUncommitted,
					Area:           ReviewAreaStaged,
					Path:           relPath,
					OldPath:        oldPath,
					Status:         string(xy[0]),
					BaseMode:       headMode,
					BaseIdentity:   headOID,
					TargetMode:     indexMode,
					TargetIdentity: indexOID,
				})
			}
			if len(xy) == 2 && xy[1] != '.' {
				wtScan, wtErr := scanFile(relPath, indexMode)
				if wtErr != nil {
					return nil, wtErr
				}
				files = append(files, ReviewFileState{
					Scope:          ReviewScopeUncommitted,
					Area:           ReviewAreaUnstaged,
					Path:           relPath,
					Status:         string(xy[1]),
					BaseMode:       indexMode,
					BaseIdentity:   indexOID,
					TargetMode:     normalizeGitMode(wtScan.mode),
					TargetIdentity: wtScan.sum,
				})
			}
		case '?':
			relPath := strings.TrimSuffix(rec[2:], "/")
			if relPath == "" {
				continue
			}
			wtScan, wtErr := scanFile(relPath, "")
			if wtErr != nil {
				return nil, wtErr
			}
			files = append(files, ReviewFileState{
				Scope:          ReviewScopeUncommitted,
				Area:           ReviewAreaUnstaged,
				Path:           relPath,
				Status:         "?",
				TargetMode:     normalizeGitMode(wtScan.mode),
				TargetIdentity: wtScan.sum,
			})
		}
	}
	return files, nil
}

func (s *Service) collectTaskReviewFiles(ctx context.Context, repositoryID, worktreeID string, loc WorktreeLocation) ([]ReviewFileState, string, string, error) {
	if err := s.requireTaskBaselines(); err != nil {
		return nil, "", "", err
	}
	baseline := s.findTaskBaseline(repositoryID, worktreeID)
	if baseline == nil {
		return []ReviewFileState{}, TaskScopeNoTaskBaseline, "当前工作树尚未设定任务起点基线，可将当前 HEAD 或历史提交设为任务起点。", nil
	}
	diffRef := baseline.BaseOID
	if baseline.Unborn || diffRef == "" {
		emptyOID, err := s.emptyTreeOID(ctx, loc.Path)
		if err != nil {
			return nil, "", "", err
		}
		diffRef = emptyOID
	}

	type rawTaskItem struct {
		oldPath   string
		newPath   string
		oldMode   string
		newMode   string
		oldOID    string
		status    string
		untracked bool
	}
	var raw []rawTaskItem
	deletedIdxByPath := make(map[string]int)
	args := []string{"diff", "--raw", "-z", "--no-abbrev", "--no-ext-diff", "--no-textconv", "--find-renames", diffRef, "--"}
	phase := 0
	var cur rawTaskItem
	err := ReadGitRecords(ctx, loc.Path, func(record string) error {
		switch phase {
		case 0:
			fields := strings.Fields(record)
			if len(fields) != 5 || !strings.HasPrefix(fields[0], ":") {
				return problemf(ErrInternal, "无效 Git 任务差异输出")
			}
			cur = rawTaskItem{
				oldMode: strings.TrimPrefix(fields[0], ":"),
				newMode: fields[1],
				oldOID:  fields[2],
				status:  fields[4],
			}
			phase = 1
		case 1:
			cleanRec := strings.TrimSuffix(record, "/")
			if cleanRec == "" {
				return problemf(ErrInternal, "无效 Git 任务差异路径")
			}
			cur.oldPath, cur.newPath = cleanRec, cleanRec
			if strings.HasPrefix(cur.status, "R") || strings.HasPrefix(cur.status, "C") {
				phase = 2
			} else {
				phase = 0
				if cur.status == "D" {
					deletedIdxByPath[cur.oldPath] = len(raw)
				}
				raw = append(raw, cur)
			}
		case 2:
			cleanRec := strings.TrimSuffix(record, "/")
			if cleanRec == "" {
				return problemf(ErrInternal, "无效 Git 任务重命名路径")
			}
			cur.newPath = cleanRec
			phase = 0
			raw = append(raw, cur)
		}
		return nil
	}, args...)
	if err != nil {
		return nil, "", "", err
	}

	var wtRoot *os.Root
	defer func() {
		if wtRoot != nil {
			_ = wtRoot.Close()
		}
	}()
	scanFile := func(relPath, indexMode string) (worktreeFileScan, error) {
		if wtRoot == nil {
			r, oErr := openWorktreeRoot(loc.Path)
			if oErr != nil {
				return worktreeFileScan{}, oErr
			}
			wtRoot = r
		}
		return s.scanWorktreeFileWithRoot(ctx, wtRoot, loc.Path, relPath, indexMode)
	}

	dropIndices := make(map[int]bool)
	recreatedScans := make(map[string]worktreeFileScan)
	err = ReadGitRecords(ctx, loc.Path, func(untrackedPath string) error {
		untrackedPath = strings.TrimSuffix(untrackedPath, "/")
		if untrackedPath == "" {
			return nil
		}
		if idx, wasDeleted := deletedIdxByPath[untrackedPath]; wasDeleted {
			prev := raw[idx]
			wtScan, wtErr := scanFile(untrackedPath, prev.oldMode)
			if wtErr != nil {
				return wtErr
			}
			if wtScan.mode == "" {
				return nil
			}
			if isRegularGitMode(wtScan.mode) && prev.oldMode == wtScan.mode {
				blobOID, hErr := s.hashWorktreeRegularReadOnly(ctx, loc.Path, untrackedPath, wtScan)
				if hErr == nil && blobOID == prev.oldOID {
					dropIndices[idx] = true
					return nil
				}
			}
			status := "M"
			if isRegularGitMode(prev.oldMode) != isRegularGitMode(wtScan.mode) || (!isRegularGitMode(prev.oldMode) && prev.oldMode != wtScan.mode) {
				status = "T"
			}
			wtScan.raw = nil
			recreatedScans[untrackedPath] = wtScan
			raw[idx] = rawTaskItem{
				oldPath: prev.oldPath,
				newPath: untrackedPath,
				oldMode: prev.oldMode,
				newMode: wtScan.mode,
				oldOID:  prev.oldOID,
				status:  status,
			}
			return nil
		}
		raw = append(raw, rawTaskItem{
			oldPath:   untrackedPath,
			newPath:   untrackedPath,
			oldMode:   "000000",
			newMode:   "100644",
			status:    "A",
			untracked: true,
		})
		return nil
	}, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, "", "", err
	}

	merged := make([]rawTaskItem, 0, len(raw)-len(dropIndices))
	for i, item := range raw {
		if !dropIndices[i] {
			merged = append(merged, item)
		}
	}
	slices.SortFunc(merged, func(a, b rawTaskItem) int {
		if c := cmp.Compare(a.newPath, b.newPath); c != 0 {
			return c
		}
		return cmp.Compare(a.oldPath, b.oldPath)
	})

	files := make([]ReviewFileState, 0, len(merged))
	for _, item := range merged {
		oldPath := ""
		if item.oldPath != item.newPath {
			oldPath = item.oldPath
		}
		indexMode := item.newMode
		if item.untracked {
			indexMode = ""
		} else if item.newMode == "000000" {
			indexMode = item.oldMode
		}
		wtScan, cached := recreatedScans[item.newPath]
		if !cached {
			var wtErr error
			wtScan, wtErr = scanFile(item.newPath, indexMode)
			if wtErr != nil {
				return nil, "", "", wtErr
			}
		}
		status := item.status
		if item.newMode == "000000" {
			if wtScan.untrackedRepo {
				ignored, igErr := isGitPathIgnored(ctx, loc.Path, item.newPath)
				if igErr != nil {
					return nil, "", "", igErr
				}
				if !ignored {
					status = "T"
				} else {
					wtScan = worktreeFileScan{}
				}
			} else {
				wtScan = worktreeFileScan{}
			}
		}
		files = append(files, ReviewFileState{
			Scope:          ReviewScopeTask,
			Area:           ReviewAreaTask,
			Path:           item.newPath,
			OldPath:        oldPath,
			Status:         status,
			BaseMode:       normalizeGitMode(item.oldMode),
			BaseIdentity:   normalizeGitOID(item.oldOID),
			TargetMode:     normalizeGitMode(wtScan.mode),
			TargetIdentity: wtScan.sum,
		})
	}
	return files, TaskScopeReady, "", nil
}

func isGitPathIgnored(ctx context.Context, rootPath, relPath string) (bool, error) {
	ignored := false
	err := ReadGitRecordsInput(ctx, rootPath, strings.NewReader(relPath+"\x00"), func(string) error {
		ignored = true
		return nil
	}, "check-ignore", "-z", "--stdin")
	return ignored, err
}
