//go:build linux

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/coder/websocket"
	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

type multiNodeOIDCBinding struct {
	Subject  string `json:"sub"`
	Claim    string `json:"username_claim"`
	Username string `json:"linux_username"`
	UID      uint32 `json:"uid"`
	GID      uint32 `json:"gid"`
}

type multiNodeOIDCSSSD struct {
	SameNameNSS      bool   `json:"same_name_nss,omitempty"`
	StateFile        string `json:"state_file"`
	AllowUnqualified bool   `json:"unqualified_names"`
	Domain           string `json:"qualified_domain"`
}

type multiNodeOIDC struct {
	Issuer   string                 `json:"issuer"`
	Bindings []multiNodeOIDCBinding `json:"subject_bindings,omitempty"`
	SSSD     *multiNodeOIDCSSSD     `json:"auto_sssd,omitempty"`
}

func validHTTPSIssuer(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

func loadEndpointAuth(ep controllerEndpointConfig, defaultCredPath string) (string, *tls.Config, error) {
	if (ep.TLSCert != "") != (ep.TLSKey != "") {
		return "", nil, errors.New("tls_cert and tls_key must both be set")
	}
	var tlsCfg *tls.Config
	if ep.TLSCert != "" {
		certPEM, err := readNodeFile(ep.TLSCert, maxNodeTLSPEMBytes, false)
		if err != nil {
			return "", nil, fmt.Errorf("read tls_cert: %w", err)
		}
		keyPEM, err := readNodeFile(ep.TLSKey, maxNodeTLSPEMBytes, true)
		if err != nil {
			return "", nil, fmt.Errorf("read tls_key: %w", err)
		}
		pair, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return "", nil, fmt.Errorf("load client certificate: %w", err)
		}
		tlsCfg = &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{pair},
		}
	}
	if ep.CAFile != "" {
		caPEM, err := readNodeFile(ep.CAFile, maxNodeCAPEMBytes, false)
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
		secret, err := readNodeFile(credPath, maxNodeCredentialBytes, true)
		if err != nil {
			return "", nil, fmt.Errorf("read node credential: %w", err)
		}
		credential = strings.TrimRight(string(secret), "\r\n")
		if credential == "" {
			return "", nil, errors.New("empty node credential")
		}
	}
	if credential == "" && (tlsCfg == nil || len(tlsCfg.Certificates) == 0) {
		return "", nil, errors.New("node authentication requires a credential or client certificate")
	}
	return credential, tlsCfg, nil
}

func loadControllerTargets(configDir string, cfg clusterNodeConfig) ([]multiregistry.DataEndpointTarget, error) {
	if len(cfg.Controllers) > 0 {
		targets := make([]multiregistry.DataEndpointTarget, 0, len(cfg.Controllers))
		for i, ep := range cfg.Controllers {
			cred, tlsCfg, err := loadEndpointAuth(ep, "")
			if err != nil {
				return nil, fmt.Errorf("controllers[%d]: %w", i, err)
			}
			control, data, err := multiregistry.PrivateNodeEndpointsWithOptions(ep.Origin, ep.Base, cfg.ID, cred, tlsCfg, ep.DialAddress)
			if err != nil {
				return nil, fmt.Errorf("controllers[%d]: %w", i, err)
			}
			targets = append(targets, multiregistry.DataEndpointTarget{Control: control, DataURL: data})
		}
		return targets, nil
	}
	ep := cfg.topLevelController()
	cred, tlsCfg, err := loadEndpointAuth(ep, filepath.Join(configDir, "node.credential"))
	if err != nil {
		return nil, err
	}
	control, data, err := multiregistry.PrivateNodeEndpointsWithOptions(ep.Origin, ep.Base, cfg.ID, cred, tlsCfg, ep.DialAddress)
	if err != nil {
		return nil, err
	}
	return []multiregistry.DataEndpointTarget{{Control: control, DataURL: data}}, nil
}

type multiNodeSubjectBindings struct {
	issuer  string
	records map[string]multiNodeOIDCBinding
}

func (s multiNodeSubjectBindings) ResolveVerified(_ context.Context, issuer, subject, claim string) (multigate.User, error) {
	b, ok := s.records[subject]
	if !ok || issuer != s.issuer || claim != b.Claim {
		return multigate.User{}, errors.New("no explicit matching Linux identity")
	}
	return multigate.User{UID: b.UID, GID: b.GID, Name: b.Username}, nil
}

func validateMultiNodeConfig(cfg clusterNodeConfig) error {
	if !cleanAbsPath(cfg.LauncherSocket) {
		return errors.New("launcher_socket must be an absolute clean path")
	}
	if !cleanAbsPath(cfg.WorkerDir) {
		return errors.New("worker_dir must be an absolute clean path")
	}
	if cfg.AdminSocket != "" {
		if !cleanAbsPath(cfg.AdminSocket) || cfg.AdminSocket == cfg.LauncherSocket {
			return errors.New("admin_socket must be a distinct absolute clean path")
		}
	}
	if cfg.OIDC == nil || !validHTTPSIssuer(cfg.OIDC.Issuer) {
		return errors.New("multi-user mode requires oidc with an HTTPS issuer")
	}
	hasBindings := len(cfg.OIDC.Bindings) > 0
	hasSSSD := cfg.OIDC.SSSD != nil
	if len(cfg.OIDC.Bindings) > 4096 || hasBindings == hasSSSD {
		return errors.New("choose exactly one of oidc.subject_bindings or oidc.auto_sssd")
	}
	if hasBindings {
		if _, err := buildSubjectBindings(cfg.OIDC.Issuer, cfg.OIDC.Bindings); err != nil {
			return err
		}
	}
	if hasSSSD {
		o := cfg.OIDC.SSSD
		if !cleanAbsPath(o.StateFile) || o.AllowUnqualified == (o.Domain != "") {
			return errors.New("invalid oidc.auto_sssd configuration")
		}
	}
	return nil
}

func buildSubjectBindings(issuer string, bindings []multiNodeOIDCBinding) (multiNodeSubjectBindings, error) {
	r := multiNodeSubjectBindings{
		issuer:  issuer,
		records: make(map[string]multiNodeOIDCBinding, len(bindings)),
	}
	seenNames := make(map[string]struct{}, len(bindings))
	seenUIDs := make(map[uint32]struct{}, len(bindings))
	for _, b := range bindings {
		if b.Subject == "" || len(b.Subject) > 255 ||
			b.Claim == "" || len(b.Claim) > 128 ||
			b.Username == "" || len(b.Username) > 128 ||
			b.UID == 0 || b.GID == 0 {
			return multiNodeSubjectBindings{}, errors.New("invalid OIDC subject binding")
		}
		_, dupSub := r.records[b.Subject]
		_, dupName := seenNames[b.Username]
		_, dupUID := seenUIDs[b.UID]
		if dupSub || dupName || dupUID {
			return multiNodeSubjectBindings{}, errors.New("conflicting OIDC subject bindings")
		}
		r.records[b.Subject] = b
		seenNames[b.Username] = struct{}{}
		seenUIDs[b.UID] = struct{}{}
	}
	return r, nil
}

func buildMultiNodeResolver(cfg clusterNodeConfig) (multigate.SubjectResolver, func() error, error) {
	if err := validateMultiNodeConfig(cfg); err != nil {
		return nil, nil, err
	}
	if len(cfg.OIDC.Bindings) > 0 {
		r, err := buildSubjectBindings(cfg.OIDC.Issuer, cfg.OIDC.Bindings)
		if err != nil {
			return nil, nil, err
		}
		return r, func() error { return nil }, nil
	}
	o := cfg.OIDC.SSSD
	automatic, err := multigate.OpenSSSDResolver(multigate.SSSDOptions{
		SameNameNSS:      o.SameNameNSS,
		Issuer:           cfg.OIDC.Issuer,
		StateFile:        o.StateFile,
		AllowUnqualified: o.AllowUnqualified,
		Domain:           o.Domain,
		MinimumUID:       cfg.MinimumUID,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot initialize automatic SSSD mapping: %w", err)
	}
	return automatic, automatic.Close, nil
}

func runMultiNode(ctx context.Context, configPath string, cfg clusterNodeConfig) error {
	if os.Getuid() == 0 || os.Geteuid() == 0 {
		return errors.New("multi-user node must not run as root")
	}
	resolver, closeResolver, err := buildMultiNodeResolver(cfg)
	if err != nil {
		return err
	}
	defer func() { _ = closeResolver() }()

	targets, err := loadControllerTargets(filepath.Dir(configPath), cfg)
	if err != nil {
		return err
	}

	gw, err := multigate.New(multigate.Options{
		Origin:          cfg.effectiveWorkerOrigin(),
		BasePath:        "",
		WorkerDir:       cfg.WorkerDir,
		Launcher:        multigate.LocalLauncher{Socket: cfg.LauncherSocket},
		ClusterResolver: resolver,
		ClusterIssuer:   cfg.OIDC.Issuer,
		MinUID:          cfg.MinimumUID,
		Permitted:       multigate.TerminalRoutes,
	})
	if err != nil {
		return err
	}
	defer gw.Close()

	if cfg.AdminSocket != "" {
		adminListener, err := openMultiNodeAdminSocket(cfg.AdminSocket)
		if err != nil {
			return fmt.Errorf("cannot open private node administrator socket: %w", err)
		}
		defer func() { _ = adminListener.Close() }()
		go serveMultiNodeAdmin(adminListener, gw)
	}

	provider := &multiNodeProvider{cfg: cfg, gateway: gw}
	slog.Info("fleet multi-user node", "node", cfg.ID, "controllers", len(targets), "uid", os.Geteuid(), "gid", os.Getegid())
	return multiregistry.RunDataEndpoints(ctx, targets, cfg.ControllerStrategy, provider.prepare)
}

// multiNodeProvider bridges authorized outbound coordinator WSS data streams
// into the in-process multigate.Gateway without opening any listening TCP port.
type multiNodeProvider struct {
	cfg     clusterNodeConfig
	gateway *multigate.Gateway
}

func (p *multiNodeProvider) prepare(ctx context.Context, spec multiregistry.DataSpec) (func(context.Context, *websocket.Conn) error, error) {
	if p == nil || p.gateway == nil || ctx.Err() != nil ||
		spec.Operation != multiregistry.WorkspaceOperation ||
		spec.Worker != p.cfg.ID ||
		spec.Principal != p.cfg.Grant ||
		spec.Terminal != "" ||
		spec.RunGeneration != "" ||
		spec.Offset != 0 ||
		spec.Identity == nil ||
		len(spec.Identity.Handle) != 43 ||
		spec.Identity.Subject == "" ||
		spec.Identity.Username == "" ||
		!multiregistry.ValidSourceIP(spec.SourceIP) {
		return nil, multiregistry.ErrAttachment
	}
	id := multigate.ClusterIdentity{
		Handle:   spec.Identity.Handle,
		Subject:  spec.Identity.Subject,
		Username: spec.Identity.Username,
	}
	slog.Info("fleet multi-user stream", "node", p.cfg.ID, "subject", id.Subject, "username", id.Username, "source_ip", spec.SourceIP.String())
	return func(ctx context.Context, ws *websocket.Conn) error {
		life, cancel := context.WithCancel(ctx)
		defer cancel()
		workerEnd, streamEnd := net.Pipe()
		defer func() {
			_ = workerEnd.Close()
			_ = streamEnd.Close()
		}()
		tunnel := websocket.NetConn(life, ws, websocket.MessageBinary)
		txDone := make(chan struct{})
		rxDone := make(chan struct{})
		go func() {
			defer close(rxDone)
			_, _ = io.Copy(streamEnd, tunnel)
			_ = streamEnd.Close()
		}()
		go func() {
			defer close(txDone)
			_, _ = io.Copy(tunnel, streamEnd)
			_ = ws.Close(websocket.StatusNormalClosure, "")
		}()
		serveErr := p.gateway.ServeClusterTunnel(life, workerEnd, id, spec.SourceIP)
		_ = workerEnd.Close()
		select {
		case <-txDone:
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
	}, nil
}

func openMultiNodeAdminSocket(p string) (*net.UnixListener, error) {
	parent, err := os.Lstat(filepath.Dir(p))
	if err != nil || !parent.IsDir() || parent.Mode().Perm() != 0700 {
		return nil, errors.New("administrator socket requires private runtime directory")
	}
	st, ok := parent.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) {
		return nil, errors.New("invalid runtime directory owner")
	}
	a := &net.UnixAddr{Name: p, Net: "unix"}
	l, err := net.ListenUnix("unix", a)
	if err != nil && errors.Is(err, syscall.EADDRINUSE) {
		x, se := os.Lstat(p)
		if se != nil || x.Mode()&os.ModeSocket == 0 {
			return nil, err
		}
		sx, ok := x.Sys().(*syscall.Stat_t)
		if !ok || sx.Uid != uint32(os.Geteuid()) {
			return nil, err
		}
		c, de := net.DialTimeout("unix", p, 150*time.Millisecond)
		if c != nil {
			_ = c.Close()
			return nil, err
		}
		if !errors.Is(de, syscall.ECONNREFUSED) || os.Remove(p) != nil {
			return nil, err
		}
		l, err = net.ListenUnix("unix", a)
	}
	if err != nil {
		return nil, err
	}
	if os.Chmod(p, 0600) != nil {
		_ = l.Close()
		return nil, errors.New("cannot protect admin socket")
	}
	return l, nil
}

func isAdminRootPeer(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	var u *syscall.Ucred
	var se error
	err = raw.Control(func(fd uintptr) {
		u, se = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	return err == nil && se == nil && u != nil && u.Uid == 0
}

func serveMultiNodeAdmin(l *net.UnixListener, g *multigate.Gateway) {
	for {
		c, err := l.AcceptUnix()
		if err != nil {
			return
		}
		// Local root only; accept one bounded, authenticated revoke transaction at a time.
		if !isAdminRootPeer(c) {
			_ = c.Close()
			continue
		}
		func() {
			defer func() { _ = c.Close() }()
			_ = c.SetDeadline(time.Now().Add(10 * time.Second))
			var r struct {
				V        int    `json:"v"`
				Op       string `json:"op"`
				UID      uint32 `json:"uid"`
				Username string `json:"username"`
			}
			line, err := bufio.NewReader(io.LimitReader(c, 4097)).ReadBytes('\n')
			if err != nil || len(line) > 4096 || json.Unmarshal(line, &r) != nil || r.V != 1 || r.Op != "revoke" {
				_, _ = fmt.Fprintln(c, `{"ok":false}`)
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			err = g.Revoke(ctx, multigate.User{UID: r.UID, Name: r.Username})
			_, _ = fmt.Fprintf(c, "{\"ok\":%t}\n", err == nil)
		}()
	}
}
