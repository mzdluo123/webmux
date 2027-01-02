//go:build linux

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/fleetbootstrap"
)

func clusterNodeDispatch(args []string, stdout, stderr io.Writer) (int, bool) {
	if len(args) >= 2 && args[1] == "service" {
		return clusterServiceDispatch(args[2:], stdout, stderr), true
	}
	// Socket activation belongs exclusively to the supervised multi-user node.
	if os.Getenv("LISTEN_FDS") != "" || os.Getenv("LISTEN_PID") != "" {
		return 0, false
	}
	flags := flag.NewFlagSet("webmux fleet-node", flag.ContinueOnError)
	flags.SetOutput(stderr)
	path := flags.String("config", "", "absolute path to node JSON")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return 0, true
	} else if err != nil || flags.NArg() != 0 || *path == "" {
		return 2, true
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := runClusterNode(ctx, *path); err != nil && ctx.Err() == nil {
		_, _ = fmt.Fprintln(stderr, "webmux fleet-node:", err)
		return 1, true
	}
	return 0, true
}

func validatePlatformNodeConfig(cfg clusterNodeConfig) error {
	if cfg.ServiceName != "" {
		return errors.New("service_name is only supported on Windows")
	}
	switch cfg.Mode {
	case "single-user":
		if cfg.LauncherSocket != "" || cfg.WorkerDir != "" || cfg.AdminSocket != "" || cfg.MinimumUID != 0 || cfg.OIDC != nil {
			return errors.New("multi-user fields are not allowed in single-user mode")
		}
		if cfg.Shell != "" && !cleanAbsPath(cfg.Shell) {
			return errors.New("shell must be an absolute clean path")
		}
		if cfg.StateDir != "" && !cleanAbsPath(cfg.StateDir) {
			return errors.New("state_dir must be an absolute clean path")
		}
		return nil
	case "multi-user":
		if cfg.Shell != "" || cfg.StateDir != "" {
			return errors.New("single-user fields are not allowed in multi-user mode")
		}
		return validateMultiNodeConfig(cfg)
	default:
		return errors.New("unsupported node mode")
	}
}

func readNodeFile(path string, limit int64, secret bool) ([]byte, error) {
	if !cleanAbsPath(path) {
		return nil, errors.New("path must be an absolute clean path")
	}
	if b, err := fleetbootstrap.ReadServiceFile(path, limit); err == nil {
		return b, nil
	}
	if gid := uint32(os.Getegid()); gid != 0 {
		if b, err := fleetbootstrap.ReadNodePolicyFile(path, gid, limit); err == nil {
			return b, nil
		}
	}
	return readSecureRegularFile(path, limit, secret)
}

func readSecureRegularFile(path string, limit int64, secret bool) ([]byte, error) {
	if limit <= 0 || limit > 1<<20 || !cleanAbsPath(path) {
		return nil, fleetbootstrap.ErrUnavailable
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	defer func() { _ = f.Close() }()
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, err
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, errors.New("expected a regular file")
	}
	if st.Mode&07000 != 0 {
		return nil, errors.New("special file mode bits are not allowed")
	}
	if secret {
		if st.Mode&0027 != 0 {
			return nil, errors.New("secret file permissions must not allow group write or world access")
		}
	} else {
		if st.Mode&0022 != 0 {
			return nil, errors.New("file permissions must not allow group or world write")
		}
	}
	if st.Size > limit {
		return nil, errors.New("file exceeds maximum size")
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("file exceeds maximum size")
	}
	return b, nil
}

func runClusterNode(ctx context.Context, configPath string) error {
	if os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() {
		return fleetbootstrap.ErrUnavailable
	}
	b, err := readNodeFile(configPath, maxClusterNodeConfigBytes, false)
	if err != nil {
		return fmt.Errorf("read private node config: %w", err)
	}
	cfg, err := parseClusterNode(b)
	if err != nil {
		return err
	}
	switch cfg.Mode {
	case "single-user":
		return runSingleNode(ctx, configPath, cfg)
	case "multi-user":
		return runMultiNode(ctx, configPath, cfg)
	default:
		return errors.New("unsupported node mode")
	}
}

func runSingleNode(ctx context.Context, configPath string, cfg clusterNodeConfig) error {
	dir := filepath.Dir(configPath)
	targets, err := loadControllerTargets(dir, cfg)
	if err != nil {
		return err
	}
	origin, err := url.Parse(cfg.effectiveWorkerOrigin())
	if err != nil {
		return err
	}
	state := cfg.StateDir
	if state == "" {
		state = filepath.Join(dir, "state")
	}
	if err := os.Mkdir(state, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if err := checkWorkerStateDir(state, uint32(os.Geteuid())); err != nil {
		return err
	}
	if cfg.Shell != "" {
		if err := os.Setenv("SHELL", cfg.Shell); err != nil {
			return err
		}
	} else if os.Getenv("SHELL") == "" {
		if err := os.Setenv("SHELL", "/bin/sh"); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	provider := &singleWorkerProvider{cfg: cfg, conns: make(chan net.Conn), done: make(chan struct{})}
	defer func() { _ = provider.Close() }()
	slog.Info("fleet workspace worker", "node", cfg.ID, "mode", cfg.Mode, "controllers", len(targets), "uid", os.Geteuid(), "gid", os.Getegid())
	finished := make(chan error, 1)
	go func() {
		finished <- multiregistry.RunDataEndpoints(ctx, targets, cfg.ControllerStrategy, provider.prepare)
		cancel()
	}()
	err = serveWorker(ctx, provider, origin, state, nil, 0, nil)
	cancel()
	if e := <-finished; err == nil {
		return e
	}
	return err
}
