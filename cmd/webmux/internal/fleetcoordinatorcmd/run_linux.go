//go:build linux

// Package fleetcoordinatorcmd implements the explicit Linux TLS coordinator
// entry point. This package does not create or operate terminals.
package fleetcoordinatorcmd

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"syscall"
	"time"

	wireprotocol "github.com/mzdluo123/webmux/protocol/relay"
	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
)

const protectedLimit = 1 << 20

var errConfig = errors.New("invalid protected coordinator configuration")

type settings struct {
	Enabled          bool     `json:"enabled"`
	BrowserAttach    bool     `json:"browser_attach,omitempty"`
	Listen           string   `json:"listen"`
	Origin           string   `json:"origin"`
	BasePath         string   `json:"base_path"`
	CertFile         string   `json:"cert_file"`
	KeyFile          string   `json:"key_file"`
	Issuer           string   `json:"issuer"`
	ClientID         string   `json:"client_id"`
	ClientSecretFile string   `json:"client_secret_file"`
	TrustedProxies   []string `json:"trusted_proxy_cidrs"`
	Nodes            []struct {
		ID               string `json:"id"`
		Label            string `json:"label"`
		AuthMode         string `json:"auth_mode,omitempty"`
		Digest           string `json:"credential_sha256,omitempty"`
		ClientCertSHA256 string `json:"client_cert_sha256,omitempty"`
		ClientCA         string `json:"client_ca,omitempty"`
		ClientDNSName    string `json:"client_dns_name,omitempty"`
	} `json:"nodes"`
	Rules []struct {
		Issuer    string `json:"issuer"`
		Subject   string `json:"subject"`
		Node      string `json:"node"`
		Terminal  string `json:"terminal"`
		Run       string `json:"run"`
		Grant     string `json:"grant"`
		Attach    bool   `json:"attach"`
		Workspace bool   `json:"workspace,omitempty"`
		Select    bool   `json:"select"`
	} `json:"rules"`
}

type browserFactory func(*multigate.FleetCoordinator) multigate.FleetCoordinatorBrowser

// Run resolves only an explicitly named, root-owned configuration and will
// not run as root. A nil browser factory exposes solely coordinator core APIs.
func Run(ctx context.Context, args []string, stderr io.Writer, browser func(*multigate.FleetCoordinator) multigate.FleetCoordinatorBrowser) int {
	flags := flag.NewFlagSet("fleet-coordinator", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("config", "", "absolute coordinator configuration file")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 || *path == "" {
		_, _ = fmt.Fprintln(stderr, "Usage: webmux fleet-coordinator --config /absolute/path")
		return 2
	}
	if os.Getuid() == 0 || os.Getuid() != os.Geteuid() || os.Getgid() != os.Getegid() {
		_, _ = fmt.Fprintln(stderr, "fleet coordinator must run as a dedicated non-root service account")
		return 1
	}
	if err := run(ctx, *path, browser); err != nil {
		_, _ = fmt.Fprintln(stderr, "fleet coordinator:", err)
		return 1
	}
	return 0
}

func run(ctx context.Context, path string, browser browserFactory) error {
	if ctx == nil || ctx.Err() != nil {
		return errConfig
	}
	cfg, err := readProtected(path, true)
	if err != nil {
		return errConfig
	}
	defer clear(cfg)
	s, addr, err := parseSettings(cfg)
	if err != nil {
		return errConfig
	}
	var config multigate.FleetCoordinatorConfig
	config.Enabled = true
	config.BrowserAttach = s.BrowserAttach
	config.OIDC = multigate.CoordinatorOptions{Issuer: s.Issuer, ClientID: s.ClientID, Origin: s.Origin, BasePath: s.BasePath}
	for _, ip := range s.TrustedProxies {
		p, e := netip.ParsePrefix(ip)
		if e != nil || p.Masked() != p || p.Bits() == 0 {
			return errConfig
		}
		config.OIDC.TrustedProxies = append(config.OIDC.TrustedProxies, p)
	}
	var rules []multigate.FleetEnrollment
	for _, row := range s.Rules {
		rules = append(rules, multigate.FleetEnrollment{Issuer: row.Issuer, Subject: row.Subject, Node: row.Node,
			Terminal: row.Terminal, Run: row.Run, Grant: row.Grant, Attach: row.Attach, Select: row.Select, Workspace: row.Workspace})
	}
	for _, row := range s.Nodes {
		var requireAllAuth bool
		switch row.AuthMode {
		case "", "any":
			requireAllAuth = false
		case "all":
			requireAllAuth = true
		default:
			return errConfig
		}
		var sum, certSum [32]byte
		var ok bool
		if row.Digest != "" {
			sum, ok = decodeHex32(row.Digest)
			if !ok {
				return errConfig
			}
		}
		if row.ClientCertSHA256 != "" {
			certSum, ok = decodeHex32(row.ClientCertSHA256)
			if !ok {
				return errConfig
			}
		}
		var clientCA *x509.CertPool
		dnsName := row.ClientDNSName
		if row.ClientCA != "" {
			caPEM, caErr := readProtected(row.ClientCA, false)
			if caErr != nil {
				return errConfig
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(caPEM) {
				return errConfig
			}
			clientCA = pool
			if dnsName == "" {
				dnsName = row.ID
			}
		} else if dnsName != "" {
			return errConfig
		}
		if sum == ([32]byte{}) && certSum == ([32]byte{}) && clientCA == nil {
			return errConfig
		}
		config.Enrollments = append(config.Enrollments, multiregistry.Enrollment{
			Worker:           multiregistry.Worker{ID: row.ID, Label: row.Label},
			ControlDigest:    sum,
			ClientCertSHA256: certSum,
			ClientCA:         clientCA,
			ClientDNSName:    dnsName,
			RequireAllAuth:   requireAllAuth,
		})
	}
	key, e := readProtected(s.KeyFile, true)
	if e != nil {
		return errConfig
	}
	defer clear(key)
	cert, e := readProtected(s.CertFile, false)
	if e != nil {
		return errConfig
	}
	pair, e := tls.X509KeyPair(cert, key)
	if e != nil {
		return errConfig
	}
	secret, e := readProtected(s.ClientSecretFile, true)
	if e != nil {
		return errConfig
	}
	defer clear(secret)
	if len(secret) == 0 || len(secret) > 4097 {
		return errConfig
	}
	if secret[len(secret)-1] == '\n' {
		secret = secret[:len(secret)-1]
	}
	config.OIDC.ClientSecret = string(secret)
	f, e := multigate.NewConfiguredFleetCoordinator(ctx, config, rules)
	if e != nil {
		return errors.New("coordinator configuration or identity provider unavailable")
	}
	var routes multigate.FleetCoordinatorBrowser
	if browser != nil {
		routes = browser(f)
	}
	if s.BrowserAttach && (routes.Attach == nil || routes.Assignments == nil || routes.TerminalAssets == nil) {
		return errors.New("coordinator browser attachments require the reviewed terminal UI bundle")
	}
	l, e := (&net.ListenConfig{}).Listen(ctx, "tcp", addr.String())
	if e != nil {
		return errors.New("configured TLS listener unavailable")
	}
	defer func() { _ = l.Close() }()
	return serveTLS(ctx, l, pair, f.DeploymentHandler(routes))
}

func parseSettings(raw []byte) (settings, netip.AddrPort, error) {
	var s settings
	if wireprotocol.Decode(raw, &s, protectedLimit) != nil || !s.Enabled || len(s.Nodes) == 0 || len(s.Nodes) > 128 ||
		len(s.Rules) == 0 || len(s.Rules) > 4096 || len(s.TrustedProxies) > 16 {
		return settings{}, netip.AddrPort{}, errConfig
	}
	addr, err := netip.ParseAddrPort(s.Listen)
	if err != nil || addr.Port() == 0 || addr.Addr().Zone() != "" || addr.Addr().Is4In6() || addr.String() != s.Listen {
		return settings{}, netip.AddrPort{}, errConfig
	}
	for _, p := range []string{s.KeyFile, s.CertFile, s.ClientSecretFile} {
		if !validPath(p) {
			return settings{}, netip.AddrPort{}, errConfig
		}
	}
	for _, row := range s.Nodes {
		if row.ClientCA != "" && !validPath(row.ClientCA) {
			return settings{}, netip.AddrPort{}, errConfig
		}
	}
	return s, addr, nil
}

func decodeHex32(raw string) ([32]byte, bool) {
	if len(raw) != 64 {
		return [32]byte{}, false
	}
	var sum [32]byte
	n, err := hex.Decode(sum[:], []byte(raw))
	if err != nil || n != len(sum) || sum == ([32]byte{}) || hex.EncodeToString(sum[:]) != raw {
		return [32]byte{}, false
	}
	return sum, true
}

func validPath(path string) bool {
	return path != "/" && filepath.IsAbs(path) && filepath.Clean(path) == path
}

func readProtected(path string, private bool) ([]byte, error) {
	if !validPath(path) {
		return nil, errConfig
	}
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errConfig
	}
	file := os.NewFile(uintptr(fd), "coordinator-config")
	defer func() { _ = file.Close() }()
	var info syscall.Stat_t
	mask := uint32(0022)
	if private {
		mask = 0027
	}
	if err := syscall.Fstat(fd, &info); err != nil || info.Mode&syscall.S_IFMT != syscall.S_IFREG ||
		info.Uid != 0 || info.Mode&mask != 0 || info.Size <= 0 || info.Size > protectedLimit {
		return nil, errConfig
	}
	contents, err := io.ReadAll(io.LimitReader(file, protectedLimit+1))
	if err != nil || len(contents) == 0 || len(contents) > protectedLimit {
		return nil, errConfig
	}
	return contents, nil
}

func serveTLS(ctx context.Context, l net.Listener, pair tls.Certificate, h http.Handler) error {
	s := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 20 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0),
		BaseContext: func(net.Listener) context.Context { return ctx }}
	stop := context.AfterFunc(ctx, func() { _ = s.Close() })
	defer stop()
	cfg := &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{pair},
		ClientAuth:   tls.RequestClientCert,
		NextProtos:   []string{"http/1.1"},
	}
	if err := s.Serve(tls.NewListener(l, cfg)); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errors.New("coordinator TLS service stopped unexpectedly")
	}
	return nil
}
