//go:build linux || windows

package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	wireprotocol "github.com/mzdluo123/webmux/protocol/relay"
	"github.com/rainchan/webmux/cmd/webmux/internal/multiregistry"
	"github.com/rainchan/webmux/internal/webbase"
)

const (
	maxClusterNodeConfigBytes = 16384
	maxNodeCredentialBytes    = 128
	maxNodeTLSPEMBytes        = 64 << 10
	maxNodeCAPEMBytes         = 256 << 10
	maxClusterControllers     = 8
)

var workspaceGrant = regexp.MustCompile(`^[a-zA-Z0-9_.:][a-zA-Z0-9_.:-]{0,127}$`)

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
	ServiceName        string                     `json:"service_name,omitempty"`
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
	if cfg.Mode == "" {
		cfg.Mode = "multi-user"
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
	} else if err := validateControllerEndpoint(cfg.topLevelController(), false); err != nil {
		return clusterNodeConfig{}, err
	}

	if cfg.WorkerOrigin != "" && !validHTTPSOrigin(cfg.WorkerOrigin) {
		return clusterNodeConfig{}, errors.New("invalid worker_origin")
	}
	if err := validatePlatformNodeConfig(cfg); err != nil {
		return clusterNodeConfig{}, err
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
	for _, p := range []struct{ name, val string }{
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
	if p == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return false
	}
	rest := strings.TrimPrefix(p, filepath.VolumeName(p))
	return rest != `\` && rest != "/"
}

func parseClusterOriginURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" ||
		u.User != nil || u.Opaque != "" || u.Path != "" || u.RawPath != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" ||
		strings.ContainsAny(raw, "\\#") || u.String() != raw {
		return nil, errors.New("an exact HTTPS origin is required")
	}
	return u, nil
}

func validHTTPSOrigin(raw string) bool {
	_, err := parseClusterOriginURL(raw)
	return err == nil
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
		if credential = strings.TrimRight(string(secret), "\r\n"); credential == "" {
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
