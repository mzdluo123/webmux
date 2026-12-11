package workspace

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type configFileStamp struct {
	exists bool
	modNS  int64
	size   int64
}

type gitOverridesKey struct {
	commonDir string
	gitDir    string
	local     configFileStamp
	worktree  configFileStamp
	globalEnv string
	global    configFileStamp
	xdgGlobal configFileStamp
	systemEnv string
	noSystem  string
	system    configFileStamp
	home      string
	xdgHome   string
}

type cachedGitOverrides struct {
	key       gitOverridesKey
	overrides []string
	rawLen    int
	storedAt  time.Time
}

const (
	gitOverridesCacheTTL     = 5 * time.Second
	gitOverridesCacheMaxSize = 128
)

var (
	gitOverridesMu    sync.RWMutex
	gitOverridesCache = make(map[string]cachedGitOverrides)
)

func statConfigFile(path string) configFileStamp {
	if path == "" {
		return configFileStamp{}
	}
	info, err := os.Stat(path)
	if err != nil {
		return configFileStamp{}
	}
	return configFileStamp{exists: true, modNS: info.ModTime().UnixNano(), size: info.Size()}
}

func resolveGitOverridesKey(cwd string) (string, gitOverridesKey, bool) {
	if os.Getenv("GIT_CONFIG_PARAMETERS") != "" || os.Getenv("GIT_CONFIG_COUNT") != "" || os.Getenv("GIT_CONFIG") != "" {
		return "", gitOverridesKey{}, false
	}
	gitDir, commonDir, ok := worktreeCommonDir(cwd)
	if !ok || commonDir == "" {
		return "", gitOverridesKey{}, false
	}
	home := os.Getenv("HOME")
	xdgHome := os.Getenv("XDG_CONFIG_HOME")
	globalEnv := os.Getenv("GIT_CONFIG_GLOBAL")
	systemEnv := os.Getenv("GIT_CONFIG_SYSTEM")
	noSystem := os.Getenv("GIT_CONFIG_NOSYSTEM")

	var globalStamp, xdgStamp configFileStamp
	if globalEnv != "" {
		globalStamp = statConfigFile(globalEnv)
	} else {
		if home != "" {
			globalStamp = statConfigFile(filepath.Join(home, ".gitconfig"))
		}
		xdgBase := xdgHome
		if xdgBase == "" && home != "" {
			xdgBase = filepath.Join(home, ".config")
		}
		if xdgBase != "" {
			xdgStamp = statConfigFile(filepath.Join(xdgBase, "git", "config"))
		}
	}
	var systemStamp configFileStamp
	if noSystem == "" {
		sysPath := systemEnv
		if sysPath == "" {
			sysPath = "/etc/gitconfig"
		}
		systemStamp = statConfigFile(sysPath)
	}

	cacheID := commonDir + "\x00" + gitDir
	key := gitOverridesKey{
		commonDir: commonDir,
		gitDir:    gitDir,
		local:     statConfigFile(filepath.Join(commonDir, "config")),
		worktree:  statConfigFile(filepath.Join(gitDir, "config.worktree")),
		globalEnv: globalEnv,
		global:    globalStamp,
		xdgGlobal: xdgStamp,
		systemEnv: systemEnv,
		noSystem:  noSystem,
		system:    systemStamp,
		home:      home,
		xdgHome:   xdgHome,
	}
	return cacheID, key, true
}

// ReadGit is a bounded, noninteractive, read-only runner shared by code views.
// It never refreshes the index or invokes user diff/textconv helpers.
func ReadGit(ctx context.Context, cwd string, limit int, args ...string) ([]byte, error) {
	return ReadGitInput(ctx, cwd, limit, nil, args...)
}

func ReadGitInput(ctx context.Context, cwd string, limit int, input io.Reader, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	overrides, err := readGitOverrides(ctx, cwd, limit, args...)
	if err != nil {
		return nil, err
	}
	return readGitCommand(ctx, cwd, limit, input, overrides, args...)
}

// StreamGit runs a read-only Git command like ReadGitInput but copies stdout
// to w without buffering or an internal timeout; the caller's ctx bounds it.
// A write error from w terminates the process group and is returned wrapped.
func StreamGit(ctx context.Context, cwd string, w io.Writer, args ...string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	overrides, err := readGitOverrides(ctx, cwd, 64<<10, args...)
	if err != nil {
		return err
	}
	out := &streamOutput{w: w, cancel: cancel}
	err = runReadGit(ctx, cwd, nil, overrides, out, args...)
	if out.err != nil {
		return fmt.Errorf("处理 Git 输出写入失败: %w", out.err)
	}
	return err
}

type streamOutput struct {
	w      io.Writer
	err    error
	cancel context.CancelFunc
}

func (s *streamOutput) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	n, err := s.w.Write(p)
	if err == nil && n < len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		s.err = err
		s.cancel()
	}
	return n, err
}
func readGitOverrides(ctx context.Context, cwd string, limit int, args ...string) ([]string, error) {
	if len(args) == 0 || (args[0] != "diff" && args[0] != "diff-tree" && args[0] != "diff-index" && args[0] != "log" && args[0] != "status" && args[0] != "blame") {
		return nil, nil
	}
	cacheID, key, cacheable := resolveGitOverridesKey(cwd)
	if cacheable {
		now := time.Now()
		gitOverridesMu.RLock()
		entry, found := gitOverridesCache[cacheID]
		gitOverridesMu.RUnlock()
		if found && entry.key == key && now.Sub(entry.storedAt) <= gitOverridesCacheTTL && entry.rawLen <= limit {
			return entry.overrides, nil
		}
	}
	// Even raw/status/log/diff-tree/blame comparisons can run clean/process or
	// textconv helpers. Disable configured drivers for this command without
	// changing repository config.
	names, e := readGitCommand(ctx, cwd, limit, nil, nil, "config", "--null", "--name-only", "--get-regexp", `^(filter\..*\.(clean|smudge|process|required)|diff\..*\.textconv)$`)
	if e != nil {
		return nil, e
	}
	overrides := []string{}
	for keyName := range strings.SplitSeq(string(names), "\x00") {
		if keyName == "" {
			continue
		}
		value := ""
		if strings.HasSuffix(keyName, ".required") {
			value = "false"
		}
		overrides = append(overrides, "-c", keyName+"="+value)
	}
	if cacheable {
		stored := slices.Clip(overrides)
		gitOverridesMu.Lock()
		if len(gitOverridesCache) >= gitOverridesCacheMaxSize {
			clear(gitOverridesCache)
		}
		gitOverridesCache[cacheID] = cachedGitOverrides{
			key:       key,
			overrides: stored,
			rawLen:    len(names),
			storedAt:  time.Now(),
		}
		gitOverridesMu.Unlock()
		return stored, nil
	}
	return overrides, nil
}
func readGitCommand(ctx context.Context, cwd string, limit int, input io.Reader, overrides []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &boundedOutput{limit: limit, cancel: cancel}
	err := runReadGit(ctx, cwd, input, overrides, out, args...)
	if out.exceeded {
		return nil, problemf(ErrTooLarge, "Git 输出超过读取限制")
	}
	return out.Bytes(), err
}

func runReadGit(ctx context.Context, cwd string, input io.Reader, overrides []string, out io.Writer, args ...string) error {
	prefix := []string{"--no-pager", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-C", cwd}
	if len(args) > 0 && (args[0] == "check-ignore" || args[0] == "check-attr") {
		prefix = []string{"--no-pager", "-c", "core.fsmonitor=false", "-C", cwd}
	}
	prefix = append(prefix, overrides...)
	run := runGitProcess(ctx, gitProcess{
		path:        "git",
		args:        append(prefix, args...),
		env:         []string{"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never", "LC_ALL=C"},
		stdin:       input,
		stdout:      out,
		stderrLimit: 8192,
	})
	if run.stderrExceeded {
		return problemf(ErrTooLarge, "Git 输出超过读取限制")
	}
	if run.ctxErr != nil {
		return problemf(ErrTimeout, "Git 读取取消或超时")
	}
	if err := run.err; err != nil {
		var exit *exec.ExitError
		if len(args) > 0 && (args[0] == "diff" || args[0] == "check-ignore" || args[0] == "config") && errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil
		}
		return fmt.Errorf("执行 Git 读取失败: %s (%w)", strings.TrimSpace(run.stderr), err)
	}
	return nil
}
