//go:build linux || windows

package multigate

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

const (
	clusterModeSingleUser = "single-user"
	clusterModeMultiUser  = "multi-user"
	clusterControlPath    = "/__webmux/fleet/control"
	clusterDataPath       = "/__webmux/fleet/data"
)

var clusterNodeSlug = regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,62}$")

// ClusterSiteConfig describes one external HTTPS mount served by the cluster.
type ClusterSiteConfig struct {
	Origin   string
	BasePath string
	Profile  string
	Provider string
}

// ClusterNodeConfig enrolls one NAT-tolerant node connecting outbound over WSS.
type ClusterNodeConfig struct {
	Platform         string // "", "linux" (default), or "windows"
	Mode             string // "single-user" or "multi-user" (defaults to "multi-user")
	Resource         string // optional when authorized via Rules
	Grant            string // optional; defaults to "workspace"
	AuthMode         string // "", "any" (default), or "all"
	CredentialSHA256 string // optional 64-char hex SHA-256 of 32-byte Bearer secret
	ClientCertSHA256 string // optional 64-char hex SHA-256 of DER leaf client cert
	ClientCA         string // optional path to PEM CA verifying node client cert
	ClientDNSName    string // optional expected SAN/CN for ClientCA (defaults to slug)
}

// ClusterRule statically authorizes an OIDC subject to access one node.
type ClusterRule struct {
	Subject string
	Node    string
	Admin   bool
}

// ClusterConfig associates external HTTPS mounts with one confidential client
// and one shared outbound WSS tunnel fleet.
type ClusterConfig struct {
	Listen                                          string
	ListenTLS                                       bool
	TunnelListen                                    string
	TunnelOrigin                                    string
	TrustedProxies                                  []string
	Issuer, ClientID, SecretFile, IssuerDialAddress string
	ResourceClaim, AdminClaim                       string
	Certificate, Key, Assets, Labels, VaultKeyFile  string
	ServiceName                                     string `json:",omitempty"`
	Sites                                           []ClusterSiteConfig
	Nodes                                           map[string]ClusterNodeConfig
	Rules                                           []ClusterRule
	Frontend                                        http.Handler      `json:"-"`
	FrontendVersion                                 func(http.Header) `json:"-"`
}

// NewCluster serves catalog and node requests behind a trusted local proxy or
// directly over TLS when ListenTLS is enabled.
func NewCluster(ctx context.Context, c ClusterConfig) (http.Handler, error) {
	srv, err := NewClusterServer(ctx, c)
	if err != nil {
		return nil, err
	}
	if c.ListenTLS {
		return srv.Combined, nil
	}
	return srv.Browser, nil
}

// NewClusterServer builds the unified NAT-tolerant cluster coordinator handlers
// and TLS configuration for outbound node tunnels.
func NewClusterServer(ctx context.Context, c ClusterConfig) (*ClusterServer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(c.Sites) == 0 || len(c.Nodes) == 0 {
		return nil, errors.New("missing cluster settings")
	}
	hasOIDC := hasClusterOIDC(c)
	var secret []byte
	var err error
	if hasOIDC {
		if c.ResourceClaim == "" && len(c.Rules) == 0 {
			return nil, errors.New("missing cluster settings")
		}
		secret, err = os.ReadFile(c.SecretFile)
		if err != nil {
			return nil, err
		}
	} else if c.ResourceClaim != "" || c.AdminClaim != "" || c.IssuerDialAddress != "" {
		return nil, errors.New("OIDC claims or issuer dial settings require Issuer, ClientID, and SecretFile")
	}
	cert, err := tls.LoadX509KeyPair(c.Certificate, c.Key)
	if err != nil {
		return nil, err
	}
	trustedProxies, err := parseClusterTrustedProxies(c.TrustedProxies)
	if err != nil {
		return nil, err
	}
	state := &clusterState{
		cfg:            c,
		trustedProxies: trustedProxies,
		nodes:          make(map[string]*clusterNode, len(c.Nodes)),
		rules:          make(map[string]map[string]ClusterRule),
		labels:         make(map[string]clusterLabel),
	}
	if c.Labels != "" {
		if b, readErr := os.ReadFile(c.Labels); readErr == nil {
			if json.Unmarshal(b, &state.labels) != nil || state.labels == nil {
				return nil, errors.New("invalid server labels")
			}
		} else if !os.IsNotExist(readErr) {
			return nil, readErr
		}
	}
	enrollments, err := buildClusterEnrollments(c.Nodes, state.labels, state.nodes)
	if err != nil {
		return nil, err
	}
	hasWinMulti := false
	for _, node := range state.nodes {
		if node.platform == "windows" && node.mode == clusterModeMultiUser {
			hasWinMulti = true
			break
		}
	}
	if hasWinMulti || c.VaultKeyFile != "" {
		vaultPath := c.VaultKeyFile
		if vaultPath == "" && c.Labels != "" {
			vaultPath = filepath.Join(filepath.Dir(c.Labels), "vault.key")
		}
		vault, vaultErr := openClusterVault(vaultPath)
		if vaultErr != nil {
			return nil, vaultErr
		}
		state.vault = vault
	}
	for _, rule := range c.Rules {
		if !fleetConfigText(rule.Subject, 255) || state.nodes[rule.Node] == nil {
			return nil, errors.New("invalid cluster rule")
		}
		byNode := state.rules[rule.Subject]
		if byNode == nil {
			byNode = make(map[string]ClusterRule)
			state.rules[rule.Subject] = byNode
		}
		if _, dup := byNode[rule.Node]; dup {
			return nil, errors.New("duplicate cluster rule")
		}
		byNode[rule.Node] = rule
	}
	fleet, err := multiregistry.NewPrivateFleet("", enrollments)
	if err != nil {
		return nil, err
	}
	state.fleet = fleet
	for _, node := range state.nodes {
		go state.sample(ctx, node)
	}
	sites := make(map[string]*clusterSite, len(c.Sites))
	prefixes := []webbase.Prefix{""}
	seenPrefix := map[webbase.Prefix]bool{"": true}
	for _, site := range c.Sites {
		if _, originErr := parseClusterOrigin(site.Origin); originErr != nil {
			return nil, errors.New("invalid cluster site origin")
		}
		base, baseErr := webbase.Parse(site.BasePath)
		if baseErr != nil {
			return nil, baseErr
		}
		host := strings.TrimPrefix(site.Origin, "https://")
		key := host + base.URL("/")
		if sites[key] != nil {
			return nil, errors.New("duplicate cluster site")
		}
		var login *OIDCClient
		if hasOIDC {
			o := OIDCOptions{
				Issuer:            c.Issuer,
				ClientID:          c.ClientID,
				ClientSecret:      strings.TrimSpace(string(secret)),
				PublicOrigin:      site.Origin,
				BasePath:          site.BasePath,
				UsernameClaim:     "preferred_username",
				IssuerDialAddress: c.IssuerDialAddress,
				SameNameNSS:       true,
			}
			if err = validateOIDCOptions(o); err != nil {
				return nil, err
			}
			var loginErr error
			login, loginErr = newOIDCClient(ctx, o, base, base.URL("/callback"), "__Host-webmux-cluster-flow")
			if loginErr != nil {
				return nil, loginErr
			}
			if (c.ResourceClaim != "" || c.AdminClaim != "") && !secureURL(login.provider.UserInfoEndpoint()) {
				return nil, errors.New("missing HTTPS UserInfo endpoint")
			}
		}
		sites[key] = &clusterSite{
			clusterState: state,
			login:        login,
			base:         base,
			publicOrigin: site.Origin,
			host:         host,
			profile:      site.Profile,
			provider:     site.Provider,
			sessions:     make(map[string]*clusterLogin),
		}
		if !seenPrefix[base] {
			seenPrefix[base] = true
			prefixes = append(prefixes, base)
		}
	}
	workerOriginRaw := c.TunnelOrigin
	if workerOriginRaw == "" {
		workerOriginRaw = c.Sites[0].Origin
	}
	workerOrigin, err := parseClusterOrigin(workerOriginRaw)
	if err != nil {
		return nil, errors.New("invalid cluster tunnel origin")
	}
	state.workerHost = workerOrigin.Host
	tunnelTLS := buildClusterTunnelTLS(cert, enrollments, c.ListenTLS)
	tunnelRoutes := buildClusterTunnelRoutes(prefixes)
	tunnelHandler := newClusterTunnelHandler(ctx, fleet, tunnelRoutes)
	browserHandler := newClusterBrowserHandler(sites)
	combinedHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawPath == "" && r.URL.RawQuery == "" && !r.URL.ForceQuery {
			if _, ok := tunnelRoutes[r.URL.Path]; ok {
				tunnelHandler.ServeHTTP(w, r)
				return
			}
		}
		browserHandler.ServeHTTP(w, r)
	})
	return &ClusterServer{
		Browser:   browserHandler,
		Tunnel:    tunnelHandler,
		Combined:  combinedHandler,
		TunnelTLS: tunnelTLS,
		fleet:     fleet,
	}, nil
}

func parseClusterOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.Opaque != "" || strings.ContainsAny(raw, "\\#") {
		return nil, errors.New("invalid origin")
	}
	return u, nil
}

func parseClusterTrustedProxies(raw []string) ([]netip.Prefix, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]netip.Prefix, 0, len(raw))
	for _, entry := range raw {
		p, err := netip.ParsePrefix(entry)
		if err != nil || p.Masked() != p || p.Bits() == 0 || p.Addr().Is4In6() {
			return nil, errors.New("invalid trusted proxy CIDR: " + entry)
		}
		out = append(out, p)
	}
	return out, nil
}

func validClusterText(s string, limit int) bool {
	return len(s) > 0 && len(s) <= limit && utf8.ValidString(s) &&
		strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) == -1
}

func decodeClusterHex32(raw string) ([32]byte, bool) {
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

func buildClusterEnrollments(nodesCfg map[string]ClusterNodeConfig, labels map[string]clusterLabel, outNodes map[string]*clusterNode) ([]multiregistry.Enrollment, error) {
	slugs := make([]string, 0, len(nodesCfg))
	for slug := range nodesCfg {
		slugs = append(slugs, slug)
	}
	sort.Strings(slugs)
	enrollments := make([]multiregistry.Enrollment, 0, len(slugs))
	for _, slug := range slugs {
		n := nodesCfg[slug]
		if !clusterNodeSlug.MatchString(slug) || slug == "api" || slug == "callback" || slug == "__webmux" {
			return nil, errors.New("invalid cluster node: " + slug)
		}
		platform := n.Platform
		if platform == "" {
			platform = "linux"
		}
		if platform != "linux" && platform != "windows" {
			return nil, errors.New("invalid cluster node platform: " + slug)
		}
		mode := n.Mode
		if mode == "" {
			mode = clusterModeMultiUser
		}
		if mode != clusterModeSingleUser && mode != clusterModeMultiUser {
			return nil, errors.New("invalid cluster node mode: " + slug)
		}
		grant := n.Grant
		if grant == "" {
			grant = "workspace"
		}
		if !validClusterText(grant, 128) {
			return nil, errors.New("invalid cluster node grant: " + slug)
		}
		var requireAllAuth bool
		switch n.AuthMode {
		case "", "any":
			requireAllAuth = false
		case "all":
			requireAllAuth = true
		default:
			return nil, errors.New("invalid cluster node auth_mode: " + slug)
		}
		var digest, certDigest [32]byte
		var ok bool
		if n.CredentialSHA256 != "" {
			digest, ok = decodeClusterHex32(n.CredentialSHA256)
			if !ok {
				return nil, errors.New("invalid cluster node credential digest: " + slug)
			}
		}
		if n.ClientCertSHA256 != "" {
			certDigest, ok = decodeClusterHex32(n.ClientCertSHA256)
			if !ok {
				return nil, errors.New("invalid cluster node client cert digest: " + slug)
			}
		}
		var clientCA *x509.CertPool
		dnsName := n.ClientDNSName
		if n.ClientCA != "" {
			pemBytes, readErr := os.ReadFile(n.ClientCA)
			if readErr != nil {
				return nil, errors.New("invalid cluster node client CA: " + slug)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pemBytes) {
				return nil, errors.New("invalid cluster node client CA PEM: " + slug)
			}
			clientCA = pool
			if dnsName == "" {
				dnsName = slug
			}
		} else if dnsName != "" {
			return nil, errors.New("cluster node client_dns_name requires client_ca: " + slug)
		}
		if digest == ([32]byte{}) && certDigest == ([32]byte{}) && clientCA == nil {
			return nil, errors.New("cluster node missing authentication: " + slug)
		}
		label := slug
		if l, exists := labels[slug]; exists && validClusterText(l.Label, 128) {
			label = l.Label
		}
		outNodes[slug] = &clusterNode{
			platform: platform,
			mode:     mode,
			resource: n.Resource,
			grant:    grant,
			samples:  []int32{},
		}
		enrollments = append(enrollments, multiregistry.Enrollment{
			Worker:           multiregistry.Worker{ID: slug, Label: label},
			ControlDigest:    digest,
			ClientCertSHA256: certDigest,
			ClientCA:         clientCA,
			ClientDNSName:    dnsName,
			RequireAllAuth:   requireAllAuth,
		})
	}
	return enrollments, nil
}

func buildClusterTunnelTLS(cert tls.Certificate, enrollments []multiregistry.Enrollment, listenTLS bool) *tls.Config {
	allRequireMTLS := len(enrollments) > 0
	for _, row := range enrollments {
		hasMTLS := row.ClientCertSHA256 != ([32]byte{}) || row.ClientCA != nil
		hasBearer := row.ControlDigest != ([32]byte{})
		if !hasMTLS || (hasBearer && !row.RequireAllAuth) {
			allRequireMTLS = false
			break
		}
	}
	clientAuth := tls.RequestClientCert
	if allRequireMTLS && !listenTLS {
		clientAuth = tls.RequireAnyClientCert
	}
	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		ClientAuth:   clientAuth,
	}
}

func buildClusterTunnelRoutes(prefixes []webbase.Prefix) map[string]string {
	routes := make(map[string]string, len(prefixes)*2)
	for _, prefix := range prefixes {
		routes[prefix.URL(clusterControlPath)] = clusterControlPath
		routes[prefix.URL(clusterDataPath)] = clusterDataPath
	}
	return routes
}

func newClusterTunnelHandler(serviceCtx context.Context, fleet *multiregistry.PrivateFleet, routes map[string]string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fleet == nil || serviceCtx.Err() != nil || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery {
			http.NotFound(w, r)
			return
		}
		target, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		stop := context.AfterFunc(serviceCtx, cancel)
		defer stop()
		defer cancel()
		req := r.Clone(ctx)
		req.URL.Path = target
		req.URL.RawPath = ""
		fleet.ServeHTTP(w, req)
	})
}
