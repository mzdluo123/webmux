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
	"regexp"
	"strings"
	"sync"
	"syscall"

	"github.com/coder/websocket"
	wireprotocol "github.com/mzdluo123/webmux/protocol/relay"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/fleetbootstrap"
	"github.com/rainchan/webmux/internal/webbase"
)

const (
	maxClusterNodeConfigBytes = 16384
	maxNodeCredentialBytes    = 128
	maxNodeTLSPEMBytes        = 64 << 10
	maxNodeCAPEMBytes         = 256 << 10
	maxClusterControllers     = 8
)

type controllerEndpointConfig struct {
	Origin         string `json:"controller_origin"`
	Base           string `json:"base_path"`
	DialAddress    string `json:"dial_address,omitempty"`
	CredentialFile string `json:"credential_file,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	CAFile         string `json:"ca_file,omitempty"`
	ServerName     string `json:"server_name,omitempty"`
}

type clusterNodeConfig struct {
	Version            int                        `json:"version"`
	Mode               string                     `json:"mode"`
	ID                 string                     `json:"node_id"`
	Origin             string                     `json:"controller_origin,omitempty"`
	Base               string                     `json:"base_path,omitempty"`
	Grant              string                     `json:"grant,omitempty"`
	WorkerOrigin       string                     `json:"worker_origin,omitempty"`
	DialAddress        string                     `json:"dial_address,omitempty"`
	CredentialFile     string                     `json:"credential_file,omitempty"`
	TLSCert            string                     `json:"tls_cert,omitempty"`
	TLSKey             string                     `json:"tls_key,omitempty"`
	CAFile             string                     `json:"ca_file,omitempty"`
	ServerName         string                     `json:"server_name,omitempty"`
	ControllerStrategy string                     `json:"controller_strategy,omitempty"`
	Controllers        []controllerEndpointConfig `json:"controllers,omitempty"`
	// single-user options:
	Shell    string `json:"shell,omitempty"`
	StateDir string `json:"state_dir,omitempty"`
	// multi-user options:
	LauncherSocket string         `json:"launcher_socket,omitempty"`
	WorkerDir      string         `json:"worker_dir,omitempty"`
	AdminSocket    string         `json:"admin_socket,omitempty"`
	MinimumUID     uint32         `json:"min_uid,omitempty"`
	OIDC           *multiNodeOIDC `json:"oidc,omitempty"`
}

type singleNodeConfig = clusterNodeConfig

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

var workspaceGrant = regexp.MustCompile(`^[a-zA-Z0-9_.:][a-zA-Z0-9_.:-]{0,127}$`)

func parseSingleNode(b []byte) (clusterNodeConfig, error) {
	cfg, err := parseClusterNode(b)
	if err != nil {
		return clusterNodeConfig{}, err
	}
	if cfg.Mode != "single-user" {
		return clusterNodeConfig{}, errors.New("expected a single-user node configuration")
	}
	return cfg, nil
}

func parseClusterNode(b []byte) (clusterNodeConfig, error) {
	var cfg clusterNodeConfig
	if err := wireprotocol.Decode(b, &cfg, maxClusterNodeConfigBytes); err != nil {
		return clusterNodeConfig{}, fmt.Errorf("invalid node configuration: %w", err)
	}
	if cfg.Version != 1 {
		return clusterNodeConfig{}, errors.New("unsupported node configuration version")
	}
	if cfg.Mode != "single-user" && cfg.Mode != "multi-user" {
		return clusterNodeConfig{}, errors.New("node mode must be single-user or multi-user")
	}
	if cfg.ID == "" {
		return clusterNodeConfig{}, errors.New("node_id is required")
	}
	if cfg.Grant == "" {
		cfg.Grant = "workspace"
	}
	if !workspaceGrant.MatchString(cfg.Grant) {
		return clusterNodeConfig{}, errors.New("invalid workspace grant")
	}
	switch cfg.ControllerStrategy {
	case "", "failover", "all":
	default:
		return clusterNodeConfig{}, errors.New("controller_strategy must be failover or all")
	}

	hasTopLevel := cfg.Origin != "" || cfg.Base != "" || cfg.DialAddress != "" ||
		cfg.CredentialFile != "" || cfg.TLSCert != "" || cfg.TLSKey != "" ||
		cfg.CAFile != "" || cfg.ServerName != ""
	if len(cfg.Controllers) > 0 {
		if hasTopLevel {
			return clusterNodeConfig{}, errors.New("cannot combine top-level controller fields with controllers")
		}
		if len(cfg.Controllers) > maxClusterControllers {
			return clusterNodeConfig{}, errors.New("too many controller endpoints")
		}
		for i, ep := range cfg.Controllers {
			if err := validateControllerEndpoint(ep, true); err != nil {
				return clusterNodeConfig{}, fmt.Errorf("controllers[%d]: %w", i, err)
			}
		}
	} else {
		ep := cfg.topLevelController()
		if err := validateControllerEndpoint(ep, false); err != nil {
			return clusterNodeConfig{}, err
		}
	}

	if cfg.WorkerOrigin != "" && !validHTTPSOrigin(cfg.WorkerOrigin) {
		return clusterNodeConfig{}, errors.New("invalid worker_origin")
	}

	switch cfg.Mode {
	case "single-user":
		if cfg.LauncherSocket != "" || cfg.WorkerDir != "" || cfg.AdminSocket != "" || cfg.MinimumUID != 0 || cfg.OIDC != nil {
			return clusterNodeConfig{}, errors.New("multi-user fields are not allowed in single-user mode")
		}
		if cfg.Shell != "" && !cleanAbsPath(cfg.Shell) {
			return clusterNodeConfig{}, errors.New("shell must be an absolute clean path")
		}
		if cfg.StateDir != "" && !cleanAbsPath(cfg.StateDir) {
			return clusterNodeConfig{}, errors.New("state_dir must be an absolute clean path")
		}
	case "multi-user":
		if cfg.Shell != "" || cfg.StateDir != "" {
			return clusterNodeConfig{}, errors.New("single-user fields are not allowed in multi-user mode")
		}
		if err := validateMultiNodeConfig(cfg); err != nil {
			return clusterNodeConfig{}, err
		}
	}
	return cfg, nil
}

func (c clusterNodeConfig) topLevelController() controllerEndpointConfig {
	return controllerEndpointConfig{
		Origin:         c.Origin,
		Base:           c.Base,
		DialAddress:    c.DialAddress,
		CredentialFile: c.CredentialFile,
		TLSCert:        c.TLSCert,
		TLSKey:         c.TLSKey,
		CAFile:         c.CAFile,
		ServerName:     c.ServerName,
	}
}

func (c clusterNodeConfig) effectiveWorkerOrigin() string {
	if c.WorkerOrigin != "" {
		return c.WorkerOrigin
	}
	if len(c.Controllers) > 0 {
		return c.Controllers[0].Origin
	}
	return c.Origin
}

func validateControllerEndpoint(ep controllerEndpointConfig, requireExplicitAuth bool) error {
	if !validHTTPSOrigin(ep.Origin) {
		return errors.New("invalid controller_origin")
	}
	if _, err := webbase.Parse(ep.Base); err != nil {
		return errors.New("invalid base_path")
	}
	if ep.DialAddress != "" {
		host, port, err := net.SplitHostPort(ep.DialAddress)
		if err != nil || host == "" || port == "" {
			return errors.New("invalid dial_address")
		}
	}
	if (ep.TLSCert != "") != (ep.TLSKey != "") {
		return errors.New("tls_cert and tls_key must both be set")
	}
	if requireExplicitAuth && ep.CredentialFile == "" && ep.TLSCert == "" {
		return errors.New("controller endpoint requires credential_file and/or tls_cert+tls_key")
	}
	for _, p := range []struct {
		name, val string
	}{
		{"credential_file", ep.CredentialFile},
		{"tls_cert", ep.TLSCert},
		{"tls_key", ep.TLSKey},
		{"ca_file", ep.CAFile},
	} {
		if p.val != "" && !cleanAbsPath(p.val) {
			return fmt.Errorf("%s must be an absolute clean path", p.name)
		}
	}
	return nil
}

func cleanAbsPath(p string) bool {
	return filepath.IsAbs(p) && filepath.Clean(p) == p && p != "/"
}

func validHTTPSOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil &&
		u.Opaque == "" && u.Path == "" && u.RawPath == "" && u.RawQuery == "" &&
		!u.ForceQuery && u.Fragment == "" && u.RawFragment == "" &&
		!strings.ContainsAny(raw, "\\#") && u.String() == raw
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

// singleWorkerProvider delivers authorized Fleet streams to one in-process
// HTTP worker. There is no listening TCP port or local socket.
type singleWorkerProvider struct {
	cfg   clusterNodeConfig
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (p *singleWorkerProvider) Addr() net.Addr {
	return &net.UnixAddr{Name: "webmux-fleet", Net: "unix"}
}
func (p *singleWorkerProvider) Close() error { p.once.Do(func() { close(p.done) }); return nil }
func (p *singleWorkerProvider) Accept() (net.Conn, error) {
	select {
	case <-p.done:
		return nil, net.ErrClosed
	case c := <-p.conns:
		return c, nil
	}
}

func (p *singleWorkerProvider) prepare(ctx context.Context, s multiregistry.DataSpec) (func(context.Context, *websocket.Conn) error, error) {
	if ctx.Err() != nil || s.Operation != multiregistry.WorkspaceOperation || s.Worker != p.cfg.ID || s.Principal != p.cfg.Grant || s.Terminal != "" || s.RunGeneration != "" || s.Offset != 0 || !multiregistry.ValidSourceIP(s.SourceIP) {
		return nil, multiregistry.ErrAttachment
	}
	if s.Identity != nil {
		slog.Info("fleet workspace stream", "node", p.cfg.ID, "subject", s.Identity.Subject, "username", s.Identity.Username, "source_ip", s.SourceIP.String())
	}
	return func(ctx context.Context, ws *websocket.Conn) error {
		life, cancel := context.WithCancel(ctx)
		defer cancel()
		// net/http interrupts pending reads during WebSocket upgrades. A pipe
		// keeps those temporary deadlines local to the HTTP connection.
		worker, stream := net.Pipe()
		defer func() { _ = worker.Close(); _ = stream.Close() }()
		select {
		case <-p.done:
			return net.ErrClosed
		case <-life.Done():
			return life.Err()
		case p.conns <- worker:
		}
		tunnel := websocket.NetConn(life, ws, websocket.MessageBinary)
		var wg sync.WaitGroup
		pump := func(dst, src net.Conn) {
			defer wg.Done()
			_, _ = io.Copy(dst, src)
			cancel()
		}
		wg.Add(2)
		go pump(stream, tunnel)
		go pump(tunnel, stream)
		select {
		case <-p.done:
		case <-life.Done():
		}
		cancel()
		_ = stream.Close()
		_ = ws.CloseNow()
		wg.Wait()
		return life.Err()
	}, nil
}
