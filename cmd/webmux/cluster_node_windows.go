//go:build windows

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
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
	"time"

	"github.com/coder/websocket"
	wireprotocol "github.com/mzdluo123/webmux/protocol/relay"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
	"github.com/rainchan/webmux/internal/webbase"
)

const (
	winMaxClusterNodeConfigBytes = 16384
	winMaxNodeCredentialBytes    = 128
	winMaxNodeTLSPEMBytes        = 64 << 10
	winMaxNodeCAPEMBytes         = 256 << 10
	winMaxClusterControllers     = 8
)

var winWorkspaceGrant = regexp.MustCompile(`^[a-zA-Z0-9_.:][a-zA-Z0-9_.:-]{0,127}$`)

type winControllerEndpointConfig struct {
	Origin         string `json:"controller_origin"`
	Base           string `json:"base_path"`
	DialAddress    string `json:"dial_address,omitempty"`
	CredentialFile string `json:"credential_file,omitempty"`
	TLSCert        string `json:"tls_cert,omitempty"`
	TLSKey         string `json:"tls_key,omitempty"`
	CAFile         string `json:"ca_file,omitempty"`
	ServerName     string `json:"server_name,omitempty"`
}

type winClusterNodeConfig struct {
	Version            int                           `json:"version"`
	Mode               string                        `json:"mode"`
	ID                 string                        `json:"node_id"`
	Origin             string                        `json:"controller_origin,omitempty"`
	Base               string                        `json:"base_path,omitempty"`
	Grant              string                        `json:"grant,omitempty"`
	WorkerOrigin       string                        `json:"worker_origin,omitempty"`
	DialAddress        string                        `json:"dial_address,omitempty"`
	CredentialFile     string                        `json:"credential_file,omitempty"`
	TLSCert            string                        `json:"tls_cert,omitempty"`
	TLSKey             string                        `json:"tls_key,omitempty"`
	CAFile             string                        `json:"ca_file,omitempty"`
	ServerName         string                        `json:"server_name,omitempty"`
	ControllerStrategy string                        `json:"controller_strategy,omitempty"`
	Controllers        []winControllerEndpointConfig `json:"controllers,omitempty"`
	Shell              string                        `json:"shell,omitempty"`
	StateDir           string                        `json:"state_dir,omitempty"`
	WorkerDir          string                        `json:"worker_dir,omitempty"`
}

func parseWinClusterNode(b []byte) (winClusterNodeConfig, error) {
	var cfg winClusterNodeConfig
	if err := wireprotocol.Decode(b, &cfg, winMaxClusterNodeConfigBytes); err != nil {
		return winClusterNodeConfig{}, fmt.Errorf("invalid node configuration: %w", err)
	}
	if cfg.Version != 1 {
		return winClusterNodeConfig{}, errors.New("unsupported node configuration version")
	}
	if cfg.Mode != "single-user" && cfg.Mode != "multi-user" {
		return winClusterNodeConfig{}, errors.New("node mode must be single-user or multi-user")
	}
	if cfg.ID == "" {
		return winClusterNodeConfig{}, errors.New("node_id is required")
	}
	if cfg.Grant == "" {
		cfg.Grant = "workspace"
	}
	if !winWorkspaceGrant.MatchString(cfg.Grant) {
		return winClusterNodeConfig{}, errors.New("invalid workspace grant")
	}
	switch cfg.ControllerStrategy {
	case "", "failover", "all":
	default:
		return winClusterNodeConfig{}, errors.New("controller_strategy must be failover or all")
	}

	hasTopLevel := cfg.Origin != "" || cfg.Base != "" || cfg.DialAddress != "" ||
		cfg.CredentialFile != "" || cfg.TLSCert != "" || cfg.TLSKey != "" ||
		cfg.CAFile != "" || cfg.ServerName != ""
	if len(cfg.Controllers) > 0 {
		if hasTopLevel {
			return winClusterNodeConfig{}, errors.New("cannot combine top-level controller fields with controllers")
		}
		if len(cfg.Controllers) > winMaxClusterControllers {
			return winClusterNodeConfig{}, errors.New("too many controller endpoints")
		}
		for i, ep := range cfg.Controllers {
			if err := validateWinControllerEndpoint(ep, true); err != nil {
				return winClusterNodeConfig{}, fmt.Errorf("controllers[%d]: %w", i, err)
			}
		}
	} else if err := validateWinControllerEndpoint(cfg.topLevelController(), false); err != nil {
		return winClusterNodeConfig{}, err
	}

	if cfg.WorkerOrigin != "" {
		if _, err := parseWinWorkerOrigin(cfg.WorkerOrigin); err != nil {
			return winClusterNodeConfig{}, errors.New("invalid worker_origin")
		}
	}

	switch cfg.Mode {
	case "single-user":
		if cfg.WorkerDir != "" {
			return winClusterNodeConfig{}, errors.New("multi-user fields are not allowed in single-user mode")
		}
		if cfg.Shell != "" && !winCleanAbsPath(cfg.Shell) {
			return winClusterNodeConfig{}, errors.New("shell must be an absolute clean path")
		}
		if cfg.StateDir != "" && !winCleanAbsPath(cfg.StateDir) {
			return winClusterNodeConfig{}, errors.New("state_dir must be an absolute clean path")
		}
	case "multi-user":
		if cfg.Shell != "" || cfg.StateDir != "" {
			return winClusterNodeConfig{}, errors.New("single-user fields are not allowed in multi-user mode")
		}
		if cfg.WorkerDir != "" && !winCleanAbsPath(cfg.WorkerDir) {
			return winClusterNodeConfig{}, errors.New("worker_dir must be an absolute clean path")
		}
	}
	return cfg, nil
}

func (c winClusterNodeConfig) topLevelController() winControllerEndpointConfig {
	return winControllerEndpointConfig{
		Origin: c.Origin, Base: c.Base, DialAddress: c.DialAddress,
		CredentialFile: c.CredentialFile, TLSCert: c.TLSCert, TLSKey: c.TLSKey,
		CAFile: c.CAFile, ServerName: c.ServerName,
	}
}

func (c winClusterNodeConfig) effectiveWorkerOrigin() string {
	if c.WorkerOrigin != "" {
		return c.WorkerOrigin
	}
	if len(c.Controllers) > 0 {
		return c.Controllers[0].Origin
	}
	return c.Origin
}

func validateWinControllerEndpoint(ep winControllerEndpointConfig, requireExplicitAuth bool) error {
	if _, err := parseWinWorkerOrigin(ep.Origin); err != nil {
		return errors.New("invalid controller_origin")
	}
	if _, err := webbase.Parse(ep.Base); err != nil {
		return errors.New("invalid base_path")
	}
	if ep.DialAddress != "" {
		if host, port, err := net.SplitHostPort(ep.DialAddress); err != nil || host == "" || port == "" {
			return errors.New("invalid dial_address")
		}
	}
	if (ep.TLSCert != "") != (ep.TLSKey != "") {
		return errors.New("tls_cert and tls_key must both be set")
	}
	if requireExplicitAuth && ep.CredentialFile == "" && ep.TLSCert == "" {
		return errors.New("controller endpoint requires credential_file and/or tls_cert+tls_key")
	}
	for _, p := range []struct{ name, val string }{
		{"credential_file", ep.CredentialFile}, {"tls_cert", ep.TLSCert},
		{"tls_key", ep.TLSKey}, {"ca_file", ep.CAFile},
	} {
		if p.val != "" && !winCleanAbsPath(p.val) {
			return fmt.Errorf("%s must be an absolute clean path", p.name)
		}
	}
	return nil
}

func loadWinEndpointAuth(ep winControllerEndpointConfig, defaultCredPath string) (string, *tls.Config, error) {
	if (ep.TLSCert != "") != (ep.TLSKey != "") {
		return "", nil, errors.New("tls_cert and tls_key must both be set")
	}
	var tlsCfg *tls.Config
	if ep.TLSCert != "" {
		certPEM, err := readWinNodeFile(ep.TLSCert, winMaxNodeTLSPEMBytes)
		if err != nil {
			return "", nil, fmt.Errorf("read tls_cert: %w", err)
		}
		keyPEM, err := readWinNodeFile(ep.TLSKey, winMaxNodeTLSPEMBytes)
		if err != nil {
			return "", nil, fmt.Errorf("read tls_key: %w", err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return "", nil, fmt.Errorf("load client certificate: %w", err)
		}
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}}
	}
	if ep.CAFile != "" {
		caPEM, err := readWinNodeFile(ep.CAFile, winMaxNodeCAPEMBytes)
		if err != nil {
			return "", nil, fmt.Errorf("read ca_file: %w", err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			return "", nil, errors.New("invalid CA certificate bundle")
		}
		if tlsCfg == nil {
			tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		tlsCfg.RootCAs = pool
	}
	if ep.ServerName != "" {
		if tlsCfg == nil {
			tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
		}
		tlsCfg.ServerName = ep.ServerName
	}

	credPath := ep.CredentialFile
	if credPath == "" && ep.TLSCert == "" {
		credPath = defaultCredPath
	}
	var credential string
	if credPath != "" {
		secret, err := readWinNodeFile(credPath, winMaxNodeCredentialBytes)
		if err != nil {
			return "", nil, fmt.Errorf("read node credential: %w", err)
		}
		if credential = strings.TrimRight(string(secret), "\r\n"); credential == "" {
			return "", nil, errors.New("empty node credential")
		}
	}
	if credential == "" && (tlsCfg == nil || len(tlsCfg.Certificates) == 0) {
		return "", nil, errors.New("node authentication requires a credential or client certificate")
	}
	return credential, tlsCfg, nil
}

func loadWinControllerTargets(configDir string, cfg winClusterNodeConfig) ([]multiregistry.DataEndpointTarget, error) {
	endpoints := cfg.Controllers
	defaultCred := ""
	if len(endpoints) == 0 {
		endpoints = []winControllerEndpointConfig{cfg.topLevelController()}
		defaultCred = filepath.Join(configDir, "node.credential")
	}
	targets := make([]multiregistry.DataEndpointTarget, 0, len(endpoints))
	for i, ep := range endpoints {
		cred, tlsCfg, err := loadWinEndpointAuth(ep, defaultCred)
		if err != nil {
			return nil, fmt.Errorf("controller[%d]: %w", i, err)
		}
		control, data, err := multiregistry.PrivateNodeEndpointsWithOptions(ep.Origin, ep.Base, cfg.ID, cred, tlsCfg, ep.DialAddress)
		if err != nil {
			return nil, fmt.Errorf("controller[%d]: %w", i, err)
		}
		targets = append(targets, multiregistry.DataEndpointTarget{Control: control, DataURL: data})
	}
	return targets, nil
}

func runWinClusterNodeEntry(configPath string) error {
	b, err := readWinNodeFile(configPath, winMaxClusterNodeConfigBytes)
	if err != nil {
		return fmt.Errorf("read node config: %w", err)
	}
	cfg, err := parseWinClusterNode(b)
	if err != nil {
		return err
	}
	targets, err := loadWinControllerTargets(filepath.Dir(configPath), cfg)
	if err != nil {
		return err
	}
	origin, err := parseWinWorkerOrigin(cfg.effectiveWorkerOrigin())
	if err != nil {
		return err
	}

	runTunnel, onShutdown, err := buildWinNodeRuntime(configPath, cfg, targets, origin)
	if err != nil {
		return err
	}
	if isSvc, err := winnode.IsWindowsService(); err == nil && isSvc {
		return winnode.RunService(winnode.DefaultServiceName, runTunnel, onShutdown)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	defer onShutdown()
	if err = runTunnel(ctx); ctx.Err() != nil {
		return nil
	}
	return err
}

func buildWinNodeRuntime(configPath string, cfg winClusterNodeConfig, targets []multiregistry.DataEndpointTarget, origin *url.URL) (func(context.Context) error, func(), error) {
	if cfg.Mode == "single-user" {
		stateDir := cfg.StateDir
		if stateDir == "" {
			stateDir = filepath.Join(filepath.Dir(configPath), "state")
		}
		if err := os.MkdirAll(stateDir, 0700); err != nil {
			return nil, nil, err
		}
		if cfg.Shell != "" {
			if err := os.Setenv("SHELL", cfg.Shell); err != nil {
				return nil, nil, err
			}
		}
		workerCtx, workerCancel := context.WithCancel(context.Background())
		provider := &winSingleWorkerProvider{cfg: cfg, conns: make(chan net.Conn), done: make(chan struct{})}
		workerDone := make(chan error, 1)
		go func() { workerDone <- serveWorkerCommon(workerCtx, provider, origin, stateDir, nil) }()
		slog.Info("fleet windows single-user node", "node", cfg.ID, "controllers", len(targets))
		runTunnel := func(tunnelCtx context.Context) error {
			return multiregistry.RunDataEndpoints(tunnelCtx, targets, cfg.ControllerStrategy, provider.prepare)
		}
		onShutdown := func() {
			workerCancel()
			_ = provider.Close()
			select {
			case <-workerDone:
			case <-time.After(10 * time.Second):
			}
		}
		return runTunnel, onShutdown, nil
	}

	workerDir := cfg.WorkerDir
	if workerDir == "" {
		if pd := os.Getenv("ProgramData"); pd != "" {
			workerDir = filepath.Join(pd, "webmux", "workers")
		} else {
			workerDir = filepath.Join(filepath.Dir(configPath), "workers")
		}
	}
	exePath, err := os.Executable()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve executable path: %w", err)
	}
	launcher, err := winnode.NewOSWinLauncher(workerDir, exePath, origin.String())
	if err != nil {
		return nil, nil, err
	}
	mgr, err := winnode.NewSessionManager(launcher, origin)
	if err != nil {
		_ = launcher.Shutdown(context.Background())
		return nil, nil, err
	}
	provider := &winMultiWorkerProvider{cfg: cfg, manager: mgr}
	slog.Info("fleet windows multi-user node", "node", cfg.ID, "controllers", len(targets))
	runTunnel := func(tunnelCtx context.Context) error {
		return multiregistry.RunDataEndpoints(tunnelCtx, targets, cfg.ControllerStrategy, provider.prepare)
	}
	onShutdown := func() {
		mgr.Close()
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = launcher.Shutdown(shutCtx)
	}
	return runTunnel, onShutdown, nil
}

type winSingleWorkerProvider struct {
	cfg   winClusterNodeConfig
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (p *winSingleWorkerProvider) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)} }
func (p *winSingleWorkerProvider) Close() error   { p.once.Do(func() { close(p.done) }); return nil }
func (p *winSingleWorkerProvider) Accept() (net.Conn, error) {
	select {
	case <-p.done:
		return nil, net.ErrClosed
	case c := <-p.conns:
		return c, nil
	}
}

func (p *winSingleWorkerProvider) prepare(ctx context.Context, s multiregistry.DataSpec) (func(context.Context, *websocket.Conn) error, error) {
	if ctx.Err() != nil || s.Operation != multiregistry.WorkspaceOperation || s.Worker != p.cfg.ID ||
		s.Principal != p.cfg.Grant || s.Terminal != "" || s.RunGeneration != "" || s.Offset != 0 ||
		!multiregistry.ValidSourceIP(s.SourceIP) {
		return nil, multiregistry.ErrAttachment
	}
	return func(ctx context.Context, ws *websocket.Conn) error {
		return bridgeWebSocketToConn(ctx, ws, p.done, func(life context.Context, workerEnd net.Conn) error {
			select {
			case <-p.done:
				return net.ErrClosed
			case <-life.Done():
				return life.Err()
			case p.conns <- workerEnd:
				<-life.Done()
				return life.Err()
			}
		})
	}, nil
}

type winMultiWorkerProvider struct {
	cfg     winClusterNodeConfig
	manager *winnode.SessionManager
}

func (p *winMultiWorkerProvider) prepare(ctx context.Context, spec multiregistry.DataSpec) (func(context.Context, *websocket.Conn) error, error) {
	if p == nil || p.manager == nil || ctx.Err() != nil ||
		spec.Operation != multiregistry.WorkspaceOperation || spec.Worker != p.cfg.ID ||
		spec.Principal != p.cfg.Grant || spec.Terminal != "" || spec.RunGeneration != "" ||
		spec.Offset != 0 || spec.Identity == nil || len(spec.Identity.Handle) != 43 ||
		spec.Identity.Subject == "" || spec.Identity.Username == "" ||
		!multiregistry.ValidSourceIP(spec.SourceIP) {
		return nil, multiregistry.ErrAttachment
	}
	id := winnode.TunnelIdentity{
		Handle: spec.Identity.Handle, Subject: spec.Identity.Subject, Username: spec.Identity.Username,
	}
	return func(ctx context.Context, ws *websocket.Conn) error {
		return bridgeWebSocketToConn(ctx, ws, nil, func(life context.Context, workerEnd net.Conn) error {
			return p.manager.ServeTunnel(life, workerEnd, id, spec.SourceIP)
		})
	}, nil
}

func bridgeWebSocketToConn(ctx context.Context, ws *websocket.Conn, stop <-chan struct{}, serve func(context.Context, net.Conn) error) error {
	life, cancel := context.WithCancel(ctx)
	defer cancel()
	workerEnd, streamEnd := net.Pipe()
	defer func() { _ = workerEnd.Close(); _ = streamEnd.Close() }()
	tunnel := websocket.NetConn(life, ws, websocket.MessageBinary)
	txDone := make(chan struct{})
	rxDone := make(chan struct{})
	go func() {
		defer close(rxDone)
		_, _ = io.Copy(streamEnd, tunnel)
		_ = streamEnd.Close()
		cancel()
	}()
	go func() {
		defer close(txDone)
		_, _ = io.Copy(tunnel, streamEnd)
		_ = ws.Close(websocket.StatusNormalClosure, "")
		cancel()
	}()
	serveErr := serve(life, workerEnd)
	_ = workerEnd.Close()
	select {
	case <-txDone:
	case <-stop:
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
	}
	cancel()
	_ = streamEnd.Close()
	_ = ws.CloseNow()
	<-txDone
	<-rxDone
	if serveErr != nil {
		return serveErr
	}
	return life.Err()
}
