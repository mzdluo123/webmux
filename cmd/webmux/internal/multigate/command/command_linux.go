//go:build linux

// Package command implements the explicitly selected WebMux gateway command.
package command

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/internal/api"
)

type binding struct {
	Subject  string `json:"sub"`
	Claim    string `json:"username_claim"`
	Username string `json:"linux_username"`
	UID      uint32 `json:"uid"`
	GID      uint32 `json:"gid"`
}
type oidcConfig struct {
	IssuerDialAddress string    `json:"issuer_dial_address,omitempty"`
	Issuer            string    `json:"issuer"`
	ClientID          string    `json:"client_id"`
	SecretFile        string    `json:"client_secret_file"`
	UsernameClaim     string    `json:"username_claim"`
	Bindings          []binding `json:"subject_bindings,omitempty"`
	SSSD              *struct {
		SameNameNSS      bool   `json:"same_name_nss,omitempty"`
		StateFile        string `json:"state_file"`
		AllowUnqualified bool   `json:"unqualified_names"`
		Domain           string `json:"qualified_domain"`
	} `json:"auto_sssd,omitempty"`
}
type endpoint struct {
	Origin   string `json:"origin"`
	BasePath string `json:"base_path,omitempty"`
}

type config struct {
	CoordinatorCA     string      `json:"coordinator_ca,omitempty"`
	Endpoints         []endpoint  `json:"endpoints,omitempty"`
	Origin            string      `json:"origin"`
	BasePath          string      `json:"base_path,omitempty"`
	TLSCert           string      `json:"tls_cert"`
	TLSKey            string      `json:"tls_key"`
	TrustedProxyCIDRs []string    `json:"trusted_proxy_cidrs,omitempty"`
	ProxySocket       string      `json:"nginx_proxy_socket,omitempty"`
	ProxyUID          uint32      `json:"nginx_proxy_uid,omitempty"`
	Listen            string      `json:"listen"`
	LauncherSocket    string      `json:"launcher_socket"`
	WorkerDir         string      `json:"worker_dir"`
	AdminSocket       string      `json:"admin_socket"`
	Password          bool        `json:"password_enabled"`
	MinimumUID        uint32      `json:"min_uid"`
	OIDC              *oidcConfig `json:"oidc,omitempty"`
}
type subjectBindings struct {
	issuer  string
	records map[string]binding
}

func (s subjectBindings) ResolveVerified(_ context.Context, issuer, subject, claim string) (multigate.User, error) {
	b, ok := s.records[subject]
	if !ok || issuer != s.issuer || claim != b.Claim {
		return multigate.User{}, errors.New("no explicit matching Linux identity")
	}
	return multigate.User{UID: b.UID, GID: b.GID, Name: b.Username}, nil
}
func readConfiguration(p string) (config, error) {
	var c config
	f, e := os.Open(p)
	if e != nil {
		return c, errors.New("cannot open gateway configuration")
	}
	defer func() { _ = f.Close() }()
	d := json.NewDecoder(io.LimitReader(f, 1<<20))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil {
		return c, errors.New("invalid gateway configuration")
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return c, errors.New("invalid content after gateway configuration")
	}
	if c.AdminSocket == "" || !filepath.IsAbs(c.AdminSocket) || filepath.Clean(c.AdminSocket) != c.AdminSocket ||
		!filepath.IsAbs(c.LauncherSocket) || filepath.Clean(c.LauncherSocket) != c.LauncherSocket || c.AdminSocket == c.LauncherSocket {
		return c, errors.New("dedicated launcher and admin sockets required")
	}
	if c.ProxySocket == "" {
		if c.Listen == "" || c.TLSCert == "" || c.TLSKey == "" || c.ProxyUID != 0 {
			return c, errors.New("explicit TLS settings required without an nginx Unix socket")
		}
	} else if c.Listen != "" || c.TLSCert != "" || c.TLSKey != "" || c.ProxyUID == 0 || c.ProxyUID == uint32(os.Geteuid()) || c.ProxySocket == c.AdminSocket || c.ProxySocket == c.LauncherSocket || !filepath.IsAbs(c.ProxySocket) || filepath.Clean(c.ProxySocket) != c.ProxySocket {
		return c, errors.New("invalid separate nginx Unix socket configuration")
	}
	return c, nil
}
func trustedNetworks(inputs []string) ([]netip.Prefix, error) {
	if len(inputs) > 32 {
		return nil, errors.New("too many trusted proxy networks")
	}
	local := make([]netip.Addr, 0)
	ifaddrs, e := net.InterfaceAddrs()
	if e != nil {
		return nil, errors.New("cannot identify local network addresses")
	}
	for _, a := range ifaddrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil {
			local = append(local, p.Addr().Unmap())
		}
	}
	out := make([]netip.Prefix, 0, len(inputs))
	for _, x := range inputs {
		p, e := netip.ParsePrefix(x)
		if e != nil {
			a, er := netip.ParseAddr(x)
			if er != nil || a.Zone() != "" {
				return nil, errors.New("invalid trusted proxy address")
			}
			a = a.Unmap()
			p = netip.PrefixFrom(a, a.BitLen())
		}
		if !p.IsValid() || p.Bits() == 0 || p.Addr().Is4In6() {
			return nil, errors.New("invalid trusted proxy network")
		}
		// Local TCP has no peer UID. A shell user can also connect from this host.
		for _, a := range local {
			if p.Contains(a) {
				return nil, errors.New("local proxy must use credential-checked Unix socket")
			}
		}
		if p.Contains(netip.MustParseAddr("127.0.0.1")) || p.Contains(netip.IPv6Loopback()) {
			return nil, errors.New("loopback proxy must use credential-checked Unix socket")
		}
		out = append(out, p.Masked())
	}
	return out, nil
}
func loadOIDC(c config) (*multigate.OIDCOptions, error) {
	if c.OIDC == nil {
		return nil, nil
	}
	var cred []byte
	var e error
	if c.CoordinatorCA == "" {
		f, e := os.Open(c.OIDC.SecretFile)
		if e != nil {
			return nil, errors.New("cannot open configured OIDC credential")
		}
		defer func() { _ = f.Close() }()
		cred, e = io.ReadAll(io.LimitReader(f, 4097))
		if e != nil || len(cred) > 4096 || len(strings.TrimSpace(string(cred))) == 0 {
			return nil, errors.New("invalid OIDC credential file")
		}
	} else if c.ProxySocket != "" || c.Password || c.OIDC.SecretFile != "" || c.OIDC.ClientID != "" || c.OIDC.Issuer == "" {
		return nil, errors.New("invalid coordinator mapping")
	}
	if len(c.OIDC.Bindings) > 4096 || len(c.OIDC.Bindings) == 0 && c.OIDC.SSSD == nil || len(c.OIDC.Bindings) > 0 && c.OIDC.SSSD != nil {
		return nil, errors.New("choose exactly one pinned or automatic SSSD OIDC mapping mode")
	}
	r := subjectBindings{c.OIDC.Issuer, make(map[string]binding)}
	seenNames, seenUIDs := make(map[string]struct{}), make(map[uint32]struct{})
	for _, b := range c.OIDC.Bindings {
		if b.Subject == "" || len(b.Subject) > 255 || b.Claim == "" || len(b.Claim) > 128 || b.Username == "" || len(b.Username) > 128 || b.UID == 0 || b.GID == 0 {
			return nil, errors.New("invalid OIDC subject binding")
		}
		_, dupSub := r.records[b.Subject]
		_, dupName := seenNames[b.Username]
		_, dupUID := seenUIDs[b.UID]
		if dupSub || dupName || dupUID {
			return nil, errors.New("conflicting OIDC subject bindings")
		}
		r.records[b.Subject] = b
		seenNames[b.Username] = struct{}{}
		seenUIDs[b.UID] = struct{}{}
	}
	var resolver multigate.SubjectResolver = r
	var automatic *multigate.SSSDResolver
	if o := c.OIDC.SSSD; o != nil {
		automatic, e = multigate.OpenSSSDResolver(multigate.SSSDOptions{SameNameNSS: o.SameNameNSS, Issuer: c.OIDC.Issuer, StateFile: o.StateFile, AllowUnqualified: o.AllowUnqualified, Domain: o.Domain, MinimumUID: c.MinimumUID})
		if e != nil {
			return nil, errors.New("cannot initialize reviewed automatic SSSD mapping")
		}
		resolver = automatic
	}
	return &multigate.OIDCOptions{SameNameNSS: c.OIDC.SSSD != nil && c.OIDC.SSSD.SameNameNSS, IssuerDialAddress: c.OIDC.IssuerDialAddress, Issuer: c.OIDC.Issuer, ClientID: c.OIDC.ClientID, ClientSecret: strings.TrimSpace(string(cred)), PublicOrigin: c.Origin, BasePath: c.BasePath, UsernameClaim: c.OIDC.UsernameClaim, Resolver: resolver}, nil
}

// Run launches the separate unprivileged gateway process in this executable.
// It is not called by the default single-user command path.
func Run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("webmux multi-gateway", flag.ContinueOnError)
	flags.SetOutput(stderr)
	p := flags.String("config", "/etc/webmux-multi/gateway.json", "explicit multi-user gateway configuration")
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stdout, "Usage: webmux multi-gateway [-config FILE]")
		_, _ = fmt.Fprintln(stdout, "Run the unprivileged multi-user gateway (Linux only).")
		_, _ = fmt.Fprintln(stdout, "Default config: /etc/webmux-multi/gateway.json")
	}
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, "multi-gateway: unexpected arguments")
		return 2
	}
	if os.Geteuid() == 0 {
		_, _ = fmt.Fprintln(stderr, "WebMux gateway must not run as root")
		return 1
	}
	if err := run(*p); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func run(configPath string) error {
	c, e := readConfiguration(configPath)
	if e != nil {
		return e
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer cancel()
	o, e := loadOIDC(c)
	if e != nil {
		return e
	}
	if o != nil {
		if resolver, ok := o.Resolver.(*multigate.SSSDResolver); ok {
			defer func() { _ = resolver.Close() }()
		}
	}
	trusted, e := trustedNetworks(c.TrustedProxyCIDRs)
	if e != nil {
		return e
	}
	sites := c.Endpoints
	if c.Origin != "" || c.BasePath != "" {
		sites = append([]endpoint{{Origin: c.Origin, BasePath: c.BasePath}}, sites...)
	}
	options := make([]multigate.Options, 0, len(sites))
	for _, site := range sites {
		opt := multigate.Options{WorkerDir: c.WorkerDir, TrustedProxies: trusted, Launcher: multigate.LocalLauncher{Socket: c.LauncherSocket}, Password: c.Password, MinUID: c.MinimumUID, Permitted: multigate.TerminalRoutes, Frontend: http.HandlerFunc(api.ServeFrontend), FrontendVersion: api.SetFrontendVersion}
		opt.Origin, opt.BasePath = site.Origin, site.BasePath
		if c.CoordinatorCA != "" {
			if o == nil {
				return errors.New("missing coordinator mapping")
			}
			opt.ClusterResolver = o.Resolver
			opt.ClusterIssuer = o.Issuer
		} else if o != nil {
			cfg := *o
			cfg.PublicOrigin, cfg.BasePath = site.Origin, site.BasePath
			opt.OIDC, e = multigate.NewLazyOIDC(ctx, cfg)
			if e != nil {
				return e
			}
		}
		options = append(options, opt)
	}
	g, handler, e := multigate.NewEndpoints(options)
	if e != nil {
		return e
	}
	a, e := openAdmin(c.AdminSocket)
	if e != nil {
		return errors.New("cannot open private gateway administrator socket")
	}
	defer func() { _ = a.Close() }()
	go serveAdmin(a, g)
	s := &http.Server{Addr: c.Listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 64 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	if c.CoordinatorCA != "" {
		pem, err := os.ReadFile(c.CoordinatorCA)
		pool := x509.NewCertPool()
		if err != nil || !pool.AppendCertsFromPEM(pem) {
			return errors.New("invalid coordinator CA")
		}
		s.TLSConfig.ClientCAs = pool
		s.TLSConfig.ClientAuth = tls.RequireAndVerifyClientCert
	}
	exit := make(chan error, 1)
	if c.ProxySocket != "" {
		listener, e := openSocket(c.ProxySocket, 0750, 0660)
		if e != nil {
			return errors.New("cannot open private nginx proxy socket")
		}
		defer func() { _ = listener.Close() }()
		s.ConnContext = func(ctx context.Context, _ net.Conn) context.Context { return multigate.WithVerifiedUnixProxy(ctx) }
		go func() { exit <- s.Serve(&proxyListener{UnixListener: listener, uid: c.ProxyUID}) }()
	} else {
		go func() { exit <- s.ListenAndServeTLS(c.TLSCert, c.TLSKey) }()
	}
	select {
	case <-ctx.Done():
		// Hijacked WebSockets are not closed by Server.Shutdown.
		g.Close()
		_ = a.Close()
		grace, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		_ = s.Shutdown(grace)
	case err := <-exit:
		g.Close()
		if !errors.Is(err, http.ErrServerClosed) {
			return errors.New("multi-user HTTPS listener failed")
		}
	}
	return nil
}

func openAdmin(p string) (*net.UnixListener, error) { return openSocket(p, 0700, 0600) }
func openSocket(p string, dirMode, socketMode os.FileMode) (*net.UnixListener, error) {
	parent, e := os.Lstat(filepath.Dir(p))
	if e != nil || !parent.IsDir() || parent.Mode().Perm() != dirMode {
		return nil, errors.New("administrator socket requires private runtime directory")
	}
	st, ok := parent.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Geteuid()) {
		return nil, errors.New("invalid runtime directory owner")
	}
	a := &net.UnixAddr{Name: p, Net: "unix"}
	l, e := net.ListenUnix("unix", a)
	if e != nil && errors.Is(e, syscall.EADDRINUSE) {
		x, se := os.Lstat(p)
		if se != nil || x.Mode()&os.ModeSocket == 0 {
			return nil, e
		}
		sx, ok := x.Sys().(*syscall.Stat_t)
		if !ok || sx.Uid != uint32(os.Geteuid()) {
			return nil, e
		}
		c, de := net.DialTimeout("unix", p, 150*time.Millisecond)
		if c != nil {
			_ = c.Close()
			return nil, e
		}
		if !errors.Is(de, syscall.ECONNREFUSED) || os.Remove(p) != nil {
			return nil, e
		}
		l, e = net.ListenUnix("unix", a)
	}
	if e != nil {
		return nil, e
	}
	if os.Chmod(p, socketMode) != nil {
		_ = l.Close()
		return nil, errors.New("cannot protect admin socket")
	}
	return l, nil
}

type proxyListener struct {
	*net.UnixListener
	uid uint32
}

func (p *proxyListener) Accept() (net.Conn, error) {
	for {
		c, e := p.AcceptUnix()
		if e != nil {
			return nil, e
		}
		if isPeer(c, p.uid) {
			return c, nil
		}
		_ = c.Close()
	}
}
func isPeer(c *net.UnixConn, uid uint32) bool {
	raw, e := c.SyscallConn()
	if e != nil {
		return false
	}
	var u *syscall.Ucred
	var se error
	e = raw.Control(func(fd uintptr) { u, se = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED) })
	return e == nil && se == nil && u != nil && u.Uid == uid
}
func serveAdmin(l *net.UnixListener, g *multigate.Gateway) {
	for {
		c, e := l.AcceptUnix()
		if e != nil {
			return
		}
		// Local root only; accept one bounded, authenticated revoke transaction at a time.
		if !isPeer(c, 0) {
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
			line, e := bufio.NewReader(io.LimitReader(c, 4097)).ReadBytes('\n')
			if e != nil || len(line) > 4096 || json.Unmarshal(line, &r) != nil || r.V != 1 || r.Op != "revoke" {
				_, _ = fmt.Fprintln(c, `{"ok":false}`)
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			e = g.Revoke(ctx, multigate.User{UID: r.UID, Name: r.Username})
			_, _ = fmt.Fprintf(c, "{\"ok\":%t}\n", e == nil)
		}()
	}
}
