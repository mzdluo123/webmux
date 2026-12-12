package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rainchan/webmux/internal/perf"
)

type catFileMode uint8

const (
	catFileModeCheck catFileMode = iota + 1
	catFileModeBatch
)

const (
	defaultCatFileMaxWorkers    = 8
	defaultCatFileMaxIdlePerKey = 2
	defaultCatFileIdleTTL       = 15 * time.Second
	catFileShutdownWait         = 2 * time.Second
	catFileStdoutBufSize        = 64 << 10
)

var (
	errCatFileMissing  = errors.New("git object missing")
	errCatFileFallback = errors.New("cat-file fallback required")
)

type catFileKey struct {
	gitPath   string
	commonDir string
	mode      catFileMode
}

type catFilePool struct {
	mu            sync.Mutex
	maxWorkers    int
	maxIdlePerKey int
	idleTTL       time.Duration
	idle          map[catFileKey][]*catFileWorker
	totalWorkers  int
	generation    uint64
	closed        bool
	reapTimer     *time.Timer
	reapSeq       uint64
	spawnHook     func(catFileKey)
}

var defaultCatFilePool = newCatFilePool(defaultCatFileMaxWorkers, defaultCatFileMaxIdlePerKey, defaultCatFileIdleTTL)

func newCatFilePool(maxWorkers, maxIdlePerKey int, idleTTL time.Duration) *catFilePool {
	return &catFilePool{
		maxWorkers:    maxWorkers,
		maxIdlePerKey: maxIdlePerKey,
		idleTTL:       idleTTL,
		idle:          make(map[catFileKey][]*catFileWorker),
	}
}

// CloseCatFilePool gracefully shuts down all idle pooled `git cat-file`
// workers and marks in-flight workers so they close upon completion.
// Subsequent reads transparently spawn fresh workers if needed.
func CloseCatFilePool() {
	defaultCatFilePool.drain()
}

// tryReadGitCatFile intercepts pure-OID `cat-file -s <oid>` and
// `cat-file blob <oid>` calls and serves them from the persistent batch pool.
// When handled is false, the caller should fall back to one-shot `readGitCommand`.
func tryReadGitCatFile(ctx context.Context, cwd string, limit int, input io.Reader, args []string) (data []byte, err error, handled bool) {
	if input != nil || len(args) != 3 || args[0] != "cat-file" {
		return nil, nil, false
	}
	var mode catFileMode
	switch args[1] {
	case "-s":
		mode = catFileModeCheck
	case "blob":
		mode = catFileModeBatch
	default:
		return nil, nil, false
	}
	oid := args[2]
	if !isObjectID(oid) {
		return nil, nil, false
	}
	if ctx.Err() != nil {
		return nil, problemf(ErrTimeout, "Git 读取取消或超时"), true
	}
	gitPath, commonDir, ok := resolveCatFileKey(cwd)
	if !ok {
		return nil, nil, false
	}
	key := catFileKey{gitPath: gitPath, commonDir: commonDir, mode: mode}
	started := time.Now()
	data, err = defaultCatFilePool.query(ctx, key, oid, limit)
	if errors.Is(err, errCatFileFallback) {
		return nil, nil, false
	}
	perf.RecordGit(ctx, "git cat-file", time.Since(started), err != nil)
	return data, err, true
}

func resolveCatFileKey(cwd string) (gitPath, commonDir string, ok bool) {
	if cwd == "" || hasCatFileEnvOverride() {
		return "", "", false
	}
	common, found := resolveGitCommonDir(cwd)
	if !found || common == "" {
		return "", "", false
	}
	gitBin, err := exec.LookPath("git")
	if err != nil || gitBin == "" {
		return "", "", false
	}
	return gitBin, common, true
}

func hasCatFileEnvOverride() bool {
	for _, name := range []string{
		"GIT_DIR",
		"GIT_COMMON_DIR",
		"GIT_OBJECT_DIRECTORY",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES",
		"GIT_REPLACE_REFS",
		"GIT_NO_REPLACE_OBJECTS",
		"GIT_CONFIG",
		"GIT_CONFIG_PARAMETERS",
		"GIT_CONFIG_COUNT",
	} {
		if os.Getenv(name) != "" {
			return true
		}
	}
	return false
}

// resolveGitCommonDir resolves a worktree root, bare repository, or gitdir to
// its canonical common directory without spawning Git.
func resolveGitCommonDir(cwd string) (string, bool) {
	if _, commonDir, ok := worktreeCommonDir(cwd); ok && commonDir != "" {
		return commonDir, true
	}
	headInfo, err := os.Stat(filepath.Join(cwd, "HEAD"))
	if err != nil || headInfo.IsDir() {
		return "", false
	}
	common := cwd
	if data, err := readBoundedSmallFile(filepath.Join(cwd, "commondir"), maxGitFile); err == nil {
		rel := strings.TrimRight(string(data), "\r\n")
		if rel == "" {
			return "", false
		}
		if filepath.IsAbs(rel) {
			common = rel
		} else {
			common = filepath.Join(cwd, rel)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	objInfo, err := os.Stat(filepath.Join(common, "objects"))
	if err != nil || !objInfo.IsDir() {
		return "", false
	}
	resolved, err := canonical(common)
	if err != nil {
		return "", false
	}
	return resolved, true
}

func (p *catFilePool) query(ctx context.Context, key catFileKey, oid string, limit int) ([]byte, error) {
	w, reused, ok := p.acquire(key)
	if !ok {
		return nil, errCatFileFallback
	}
	data, keep, retry, err := w.execute(ctx, oid, limit)
	if reused && errors.Is(err, errCatFileMissing) {
		keep = false
	}
	p.release(w, keep)
	if !retry || !reused || ctx.Err() != nil {
		if errors.Is(err, errCatFileMissing) {
			return nil, fmt.Errorf("执行 Git 读取失败: fatal: Not a valid object name %s (%w)", oid, err)
		}
		return data, err
	}
	// Reused worker either died while idle or saw `missing` (e.g. during
	// concurrent `git gc`/repack); respawn once before failing.
	fresh, ok := p.acquireFresh(key)
	if !ok {
		return nil, errCatFileFallback
	}
	data, keep, _, err = fresh.execute(ctx, oid, limit)
	p.release(fresh, keep)
	if errors.Is(err, errCatFileMissing) {
		return nil, fmt.Errorf("执行 Git 读取失败: fatal: Not a valid object name %s (%w)", oid, err)
	}
	return data, err
}

func (p *catFilePool) acquire(key catFileKey) (*catFileWorker, bool, bool) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, false, false
	}
	if list := p.idle[key]; len(list) > 0 {
		last := len(list) - 1
		w := list[last]
		if last == 0 {
			delete(p.idle, key)
		} else {
			p.idle[key] = list[:last]
		}
		p.mu.Unlock()
		return w, true, true
	}
	evicted, gen, reserved := p.reserveSlotLocked()
	p.mu.Unlock()
	if evicted != nil {
		evicted.close(true)
	}
	if !reserved {
		return nil, false, false
	}
	w, err := p.spawn(key, gen)
	if err != nil {
		p.releaseSlot()
		return nil, false, false
	}
	return w, false, true
}

func (p *catFilePool) acquireFresh(key catFileKey) (*catFileWorker, bool) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, false
	}
	evicted, gen, reserved := p.reserveSlotLocked()
	p.mu.Unlock()
	if evicted != nil {
		evicted.close(true)
	}
	if !reserved {
		return nil, false
	}
	w, err := p.spawn(key, gen)
	if err != nil {
		p.releaseSlot()
		return nil, false
	}
	return w, true
}

func (p *catFilePool) reserveSlotLocked() (evicted *catFileWorker, gen uint64, ok bool) {
	if p.totalWorkers < p.maxWorkers {
		p.totalWorkers++
		return nil, p.generation, true
	}
	evicted = p.evictOldestIdleLocked()
	if evicted == nil {
		return nil, 0, false
	}
	// Slot transfers directly from evicted worker to the new worker.
	return evicted, p.generation, true
}

func (p *catFilePool) evictOldestIdleLocked() *catFileWorker {
	var (
		oldestKey catFileKey
		oldestIdx int
		oldest    *catFileWorker
	)
	for key, list := range p.idle {
		for idx, w := range list {
			if oldest == nil || w.lastUsed.Before(oldest.lastUsed) {
				oldest = w
				oldestKey = key
				oldestIdx = idx
			}
		}
	}
	if oldest == nil {
		return nil
	}
	list := p.idle[oldestKey]
	list = append(list[:oldestIdx], list[oldestIdx+1:]...)
	if len(list) == 0 {
		delete(p.idle, oldestKey)
	} else {
		p.idle[oldestKey] = list
	}
	return oldest
}

func (p *catFilePool) releaseSlot() {
	p.mu.Lock()
	if p.totalWorkers > 0 {
		p.totalWorkers--
	}
	p.mu.Unlock()
}

func (p *catFilePool) release(w *catFileWorker, healthy bool) {
	if !healthy {
		w.close(false)
		p.releaseSlot()
		return
	}
	p.mu.Lock()
	if p.closed || w.generation != p.generation || len(p.idle[w.key]) >= p.maxIdlePerKey {
		if p.totalWorkers > 0 {
			p.totalWorkers--
		}
		p.mu.Unlock()
		w.close(true)
		return
	}
	w.lastUsed = time.Now()
	p.idle[w.key] = append(p.idle[w.key], w)
	p.scheduleReapLocked()
	p.mu.Unlock()
}

func (p *catFilePool) scheduleReapLocked() {
	if p.closed || p.idleTTL <= 0 || p.reapTimer != nil || len(p.idle) == 0 {
		return
	}
	p.reapSeq++
	seq := p.reapSeq
	p.reapTimer = time.AfterFunc(p.idleTTL, func() {
		p.reapIdle(seq)
	})
}

func (p *catFilePool) reapIdle(seq uint64) {
	var expired []*catFileWorker
	p.mu.Lock()
	if seq != p.reapSeq {
		p.mu.Unlock()
		return
	}
	p.reapTimer = nil
	now := time.Now()
	var nextWait time.Duration
	for key, list := range p.idle {
		kept := list[:0]
		for _, w := range list {
			age := now.Sub(w.lastUsed)
			if age >= p.idleTTL {
				expired = append(expired, w)
				if p.totalWorkers > 0 {
					p.totalWorkers--
				}
				continue
			}
			kept = append(kept, w)
			rem := p.idleTTL - age
			if nextWait == 0 || rem < nextWait {
				nextWait = rem
			}
		}
		if len(kept) == 0 {
			delete(p.idle, key)
		} else {
			p.idle[key] = kept
		}
	}
	if !p.closed && nextWait > 0 {
		p.reapSeq++
		nextSeq := p.reapSeq
		p.reapTimer = time.AfterFunc(nextWait, func() {
			p.reapIdle(nextSeq)
		})
	}
	p.mu.Unlock()
	for _, w := range expired {
		w.close(true)
	}
}

func (p *catFilePool) evictCommonDir(commonDir string) {
	if commonDir == "" {
		return
	}
	if resolved, err := canonical(commonDir); err == nil && resolved != "" {
		commonDir = resolved
	}
	var closing []*catFileWorker
	p.mu.Lock()
	p.generation++
	for key, list := range p.idle {
		if key.commonDir != commonDir {
			continue
		}
		closing = append(closing, list...)
		delete(p.idle, key)
		p.totalWorkers -= len(list)
		if p.totalWorkers < 0 {
			p.totalWorkers = 0
		}
	}
	p.mu.Unlock()
	for _, w := range closing {
		w.close(true)
	}
}

func (p *catFilePool) drain() {
	p.drainIdle(false)
}

func (p *catFilePool) close() {
	p.drainIdle(true)
}

func (p *catFilePool) drainIdle(markClosed bool) {
	var closing []*catFileWorker
	p.mu.Lock()
	if markClosed {
		p.closed = true
	}
	p.generation++
	if p.reapTimer != nil {
		p.reapTimer.Stop()
		p.reapTimer = nil
	}
	p.reapSeq++
	for key, list := range p.idle {
		closing = append(closing, list...)
		delete(p.idle, key)
		p.totalWorkers -= len(list)
		if p.totalWorkers < 0 {
			p.totalWorkers = 0
		}
	}
	p.mu.Unlock()
	for _, w := range closing {
		w.close(true)
	}
}
