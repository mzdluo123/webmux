//go:build windows

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rainchan/webmux/internal/contract"
)

func multiWorkerDispatch(args []string, stderr io.Writer) (int, bool) {
	if len(args) == 0 || args[0] != "multi-worker" {
		return 0, false
	}
	return winMultiWorkerDispatch(args, stderr), true
}

func winMultiWorkerDispatch(args []string, stderr io.Writer) int {
	if err := runWinMultiWorker(args[1:], stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return contract.ExitOK
		}
		_, _ = fmt.Fprintln(stderr, "webmux multi-worker:", err)
		return 1
	}
	return contract.ExitOK
}

func runWinMultiWorker(args []string, stderr io.Writer) error {
	flags := flag.NewFlagSet("webmux multi-worker", flag.ContinueOnError)
	flags.SetOutput(stderr)
	sockPath := flags.String("socket", "", "absolute AF_UNIX socket path for worker HTTP transport")
	stateDir := flags.String("state-dir", "", "absolute user-owned worker state directory")
	origin := flags.String("origin", "", "exact browser HTTPS origin")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if !winCleanAbsPath(*sockPath) {
		return errors.New("socket must be an absolute clean path")
	}
	if !winCleanAbsPath(*stateDir) {
		return errors.New("state-dir must be an absolute clean path")
	}
	publicURL, err := parseWinWorkerOrigin(*origin)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(*stateDir, 0700); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(*sockPath), 0700); err != nil {
		return fmt.Errorf("create socket directory: %w", err)
	}
	if err := removeStaleWinSocket(*sockPath); err != nil {
		return err
	}

	ln, err := net.Listen("unix", *sockPath)
	if err != nil {
		return fmt.Errorf("listen on worker socket: %w", err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(*sockPath)
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serveWorkerCommon(ctx, ln, publicURL, *stateDir, nil)
}

func removeStaleWinSocket(sockPath string) error {
	if _, err := os.Lstat(sockPath); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	conn, err := net.DialTimeout("unix", sockPath, 150*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return errors.New("worker socket is already active")
	}
	if err := os.Remove(sockPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove stale worker socket: %w", err)
	}
	return nil
}

func parseWinWorkerOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" ||
		u.User != nil || u.Opaque != "" || u.Path != "" || u.RawPath != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" ||
		strings.ContainsAny(raw, "\\#") || u.String() != raw {
		return nil, errors.New("an exact HTTPS origin is required")
	}
	return u, nil
}

func winCleanAbsPath(p string) bool {
	if p == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return false
	}
	rest := strings.TrimPrefix(p, filepath.VolumeName(p))
	return rest != `\` && rest != "/"
}

func readWinNodeFile(path string, limit int64) ([]byte, error) {
	if !winCleanAbsPath(path) {
		return nil, errors.New("path must be an absolute clean path")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > limit {
		return nil, errors.New("file must be a bounded regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("file exceeds maximum size")
	}
	return b, nil
}
