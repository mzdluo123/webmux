//go:build windows

package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
	"github.com/rainchan/webmux/internal/webbase"
)

var winSetupNodeSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

func inferNodeAuthType(ep controllerEndpointConfig) string {
	if (ep.TLSCert != "" || ep.TLSKey != "") && ep.CredentialFile != "" {
		return "both"
	}
	if ep.TLSCert != "" || ep.TLSKey != "" {
		return "mtls"
	}
	return "bearer"
}

func readWinSetupNode(configPath string) ([]winINIPair, error) {
	raw, err := readWinNodeFile(configPath, maxClusterNodeConfigBytes)
	if err != nil {
		return nil, fmt.Errorf("read node config: %w", err)
	}
	cfg, err := parseClusterNode(raw)
	if err != nil {
		return nil, err
	}
	primary := cfg.topLevelController()
	var failover controllerEndpointConfig
	failoverAuth := "none"
	if len(cfg.Controllers) > 0 {
		primary = cfg.Controllers[0]
	}
	if len(cfg.Controllers) > 1 {
		failover = cfg.Controllers[1]
		failoverAuth = inferNodeAuthType(failover)
	}
	strategy := cfg.ControllerStrategy
	if strategy == "" {
		strategy = "failover"
	}
	svcName := resolveWinNodeServiceName("", cfg.ServiceName)
	return []winINIPair{
		{"NodeMode", cfg.Mode},
		{"NodeID", cfg.ID},
		{"ControllerOrigin", primary.Origin},
		{"BasePath", primary.Base},
		{"DialAddress", primary.DialAddress},
		{"ServerName", primary.ServerName},
		{"AuthType", inferNodeAuthType(primary)},
		{"TLSCert", primary.TLSCert},
		{"TLSKey", primary.TLSKey},
		{"CAFile", primary.CAFile},
		{"CredentialFile", primary.CredentialFile},
		{"FailoverOrigin", failover.Origin},
		{"FailoverBasePath", failover.Base},
		{"FailoverDialAddress", failover.DialAddress},
		{"FailoverServerName", failover.ServerName},
		{"FailoverAuthType", failoverAuth},
		{"FailoverCredentialFile", failover.CredentialFile},
		{"FailoverTLSCert", failover.TLSCert},
		{"FailoverTLSKey", failover.TLSKey},
		{"FailoverCAFile", failover.CAFile},
		{"ControllerStrategy", strategy},
		{"Grant", cfg.Grant},
		{"WorkerOrigin", cfg.WorkerOrigin},
		{"WorkerDir", cfg.WorkerDir},
		{"StateDir", cfg.StateDir},
		{"Shell", cfg.Shell},
		{"ServiceName", svcName},
	}, nil
}

func applyEndpointAuth(ep *controllerEndpointConfig, authType, cert, key, ca, cred string) error {
	ep.CAFile = cleanOptWinPath(ca)
	switch strings.ToLower(authType) {
	case "mtls":
		ep.TLSCert = cleanOptWinPath(cert)
		ep.TLSKey = cleanOptWinPath(key)
		ep.CredentialFile = ""
	case "bearer":
		ep.TLSCert = ""
		ep.TLSKey = ""
		ep.CredentialFile = cleanOptWinPath(cred)
	case "both", "":
		ep.TLSCert = cleanOptWinPath(cert)
		ep.TLSKey = cleanOptWinPath(key)
		ep.CredentialFile = cleanOptWinPath(cred)
	default:
		return fmt.Errorf("unsupported auth type %q", authType)
	}
	return nil
}

func writeWinSetupNode(vals winINIValues, outPath string) error {
	var cfg clusterNodeConfig
	if raw, err := os.ReadFile(outPath); err == nil {
		if existing, pErr := parseClusterNode(raw); pErr == nil {
			cfg = existing
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	cfg.Version = 1
	if m := vals.get("NodeMode"); m != "" {
		cfg.Mode = m
	} else if cfg.Mode == "" {
		cfg.Mode = "multi-user"
	}
	if id := vals.get("NodeID"); id != "" {
		cfg.ID = id
	}
	if g := vals.get("Grant"); g != "" {
		cfg.Grant = g
	} else if cfg.Grant == "" {
		cfg.Grant = "workspace"
	}
	if s := vals.get("ControllerStrategy"); s != "" {
		cfg.ControllerStrategy = s
	}
	if vals.has("ServiceName") {
		if svc := strings.TrimSpace(vals.get("ServiceName")); svc == "" || svc == winnode.DefaultServiceName {
			cfg.ServiceName = ""
		} else {
			cfg.ServiceName = svc
		}
	}
	vals.assign(&cfg.WorkerOrigin, "WorkerOrigin", false)
	if cfg.Mode == "single-user" {
		cfg.WorkerDir = ""
		vals.assign(&cfg.StateDir, "StateDir", true)
		vals.assign(&cfg.Shell, "Shell", false)
	} else {
		cfg.Shell = ""
		cfg.StateDir = ""
		vals.assign(&cfg.WorkerDir, "WorkerDir", true)
	}

	primary := cfg.topLevelController()
	if len(cfg.Controllers) > 0 {
		primary = cfg.Controllers[0]
	}
	primary.Origin = vals.get("ControllerOrigin")
	primary.Base = vals.get("BasePath")
	primary.DialAddress = vals.get("DialAddress")
	vals.assign(&primary.ServerName, "ServerName", false)
	if err := applyEndpointAuth(&primary, vals.get("AuthType"), vals.get("TLSCert"), vals.get("TLSKey"), vals.get("CAFile"), vals.get("CredentialFile")); err != nil {
		return err
	}
	if fOrigin, fAuth := vals.get("FailoverOrigin"), strings.ToLower(vals.get("FailoverAuthType")); fOrigin != "" && fAuth != "none" {
		var failover controllerEndpointConfig
		if len(cfg.Controllers) > 1 {
			failover = cfg.Controllers[1]
		}
		failover.Origin = fOrigin
		failover.Base = vals.get("FailoverBasePath")
		vals.assign(&failover.DialAddress, "FailoverDialAddress", false)
		vals.assign(&failover.ServerName, "FailoverServerName", false)
		if err := applyEndpointAuth(&failover, fAuth, vals.get("FailoverTLSCert"), vals.get("FailoverTLSKey"), vals.get("FailoverCAFile"), vals.get("FailoverCredentialFile")); err != nil {
			return fmt.Errorf("failover: %w", err)
		}
		var extras []controllerEndpointConfig
		if len(cfg.Controllers) > 2 {
			extras = cfg.Controllers[2:]
		}
		cfg.Controllers = append([]controllerEndpointConfig{primary, failover}, extras...)
		cfg.Origin, cfg.Base, cfg.DialAddress = "", "", ""
		cfg.CredentialFile, cfg.TLSCert, cfg.TLSKey, cfg.CAFile, cfg.ServerName = "", "", "", "", ""
	} else {
		cfg.Controllers = nil
		cfg.Origin, cfg.Base, cfg.DialAddress = primary.Origin, primary.Base, primary.DialAddress
		cfg.CredentialFile, cfg.TLSCert, cfg.TLSKey = primary.CredentialFile, primary.TLSCert, primary.TLSKey
		cfg.CAFile, cfg.ServerName = primary.CAFile, primary.ServerName
	}
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	encoded = append(encoded, '\n')
	if _, err := parseClusterNode(encoded); err != nil {
		return err
	}
	return writeAtomicWinFile(outPath, encoded, ".node-json-*")
}

func readWinSetupController(configPath string) ([]winINIPair, error) {
	cfg, err := loadWinClusterControllerConfig(configPath)
	if err != nil {
		return nil, err
	}
	oidcEnabled := cfg.Issuer != "" || cfg.ClientID != "" || cfg.SecretFile != ""
	var siteOrigin, siteBase, siteProfile, siteProvider, ruleSubject, slug string
	ruleAdmin := true
	if len(cfg.Sites) > 0 {
		siteOrigin = cfg.Sites[0].Origin
		siteBase = cfg.Sites[0].BasePath
		siteProfile = cfg.Sites[0].Profile
		siteProvider = cfg.Sites[0].Provider
	}
	authPolicy := "resource_claim"
	if !oidcEnabled {
		authPolicy = "none"
	} else if cfg.ResourceClaim == "" && len(cfg.Rules) > 0 {
		authPolicy = "static_rule"
	}
	if len(cfg.Rules) > 0 {
		ruleSubject = cfg.Rules[0].Subject
		ruleAdmin = cfg.Rules[0].Admin
	}
	var node multigate.ClusterNodeConfig
	if len(cfg.Nodes) > 0 {
		slugs := make([]string, 0, len(cfg.Nodes))
		for k := range cfg.Nodes {
			slugs = append(slugs, k)
		}
		sort.Strings(slugs)
		slug = slugs[0]
		node = cfg.Nodes[slug]
		if node.Platform == "" {
			node.Platform = "linux"
		}
		if node.Mode == "" {
			node.Mode = "multi-user"
		}
	}
	if node.Grant == "" {
		node.Grant = "workspace"
	}
	if node.AuthMode == "" {
		node.AuthMode = "any"
	}
	nodeAuth := "bearer"
	hasCert := node.ClientCertSHA256 != "" || node.ClientCA != ""
	if hasCert && node.CredentialSHA256 != "" {
		nodeAuth = "both"
	} else if hasCert {
		nodeAuth = "mtls"
	}
	return []winINIPair{
		{"Listen", cfg.Listen},
		{"ListenTLS", formatBoolINI(cfg.ListenTLS)},
		{"TunnelListen", cfg.TunnelListen},
		{"TunnelOrigin", cfg.TunnelOrigin},
		{"TrustedProxies", strings.Join(cfg.TrustedProxies, ",")},
		{"CertFile", cfg.Certificate},
		{"KeyFile", cfg.Key},
		{"OIDCEnabled", formatBoolINI(oidcEnabled)},
		{"Issuer", cfg.Issuer},
		{"IssuerDialAddress", cfg.IssuerDialAddress},
		{"ClientID", cfg.ClientID},
		{"SecretFile", cfg.SecretFile},
		{"SiteOrigin", siteOrigin},
		{"SiteBasePath", siteBase},
		{"SiteProfile", siteProfile},
		{"SiteProvider", siteProvider},
		{"AuthPolicy", authPolicy},
		{"ResourceClaim", cfg.ResourceClaim},
		{"AdminClaim", cfg.AdminClaim},
		{"RuleSubject", ruleSubject},
		{"RuleAdmin", formatBoolINI(ruleAdmin)},
		{"InitNodeSlug", slug},
		{"InitNodePlatform", node.Platform},
		{"InitNodeMode", node.Mode},
		{"InitNodeGrant", node.Grant},
		{"InitNodeAuthType", nodeAuth},
		{"InitNodeAuthMode", node.AuthMode},
		{"InitNodeCertSHA256", node.ClientCertSHA256},
		{"InitNodeCA", node.ClientCA},
		{"InitNodeDNSName", node.ClientDNSName},
		{"InitNodeCredSHA256", node.CredentialSHA256},
		{"InitNodeResource", node.Resource},
		{"AssetsDir", cfg.Assets},
		{"LabelsFile", cfg.Labels},
		{"VaultKeyFile", cfg.VaultKeyFile},
		{"ServiceName", resolveWinControllerServiceName("", cfg.ServiceName)},
	}, nil
}

func writeWinSetupController(vals winINIValues, outPath string) error {
	var cfg multigate.ClusterConfig
	if raw, err := os.ReadFile(outPath); err == nil {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		_ = dec.Decode(&cfg)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if v := vals.get("Listen"); v != "" {
		cfg.Listen = v
	}
	if b, ok, err := vals.boolVal("ListenTLS"); err != nil {
		return err
	} else if ok {
		cfg.ListenTLS = b
	}
	vals.assign(&cfg.TunnelListen, "TunnelListen", false)
	vals.assign(&cfg.TunnelOrigin, "TunnelOrigin", false)
	if vals.has("TrustedProxies") {
		proxies := splitCommaINI(vals.get("TrustedProxies"))
		if len(proxies) == 0 {
			cfg.TrustedProxies = nil
		} else {
			cfg.TrustedProxies = proxies
		}
	}
	vals.assign(&cfg.Certificate, "CertFile", true)
	vals.assign(&cfg.Key, "KeyFile", true)
	vals.assign(&cfg.Issuer, "Issuer", false)
	vals.assign(&cfg.IssuerDialAddress, "IssuerDialAddress", false)
	vals.assign(&cfg.ClientID, "ClientID", false)
	vals.assign(&cfg.SecretFile, "SecretFile", true)
	if oidcOn, ok, err := vals.boolVal("OIDCEnabled"); err != nil {
		return err
	} else if ok && !oidcOn {
		cfg.Issuer, cfg.IssuerDialAddress, cfg.ClientID, cfg.SecretFile = "", "", "", ""
		cfg.ResourceClaim, cfg.AdminClaim = "", ""
	}
	vals.assign(&cfg.Assets, "AssetsDir", true)
	vals.assign(&cfg.Labels, "LabelsFile", true)
	vals.assign(&cfg.VaultKeyFile, "VaultKeyFile", true)
	if vals.has("ServiceName") {
		if svc := strings.TrimSpace(vals.get("ServiceName")); svc == "" || svc == defaultWinControllerServiceName {
			cfg.ServiceName = ""
		} else {
			cfg.ServiceName = svc
		}
	}
	if siteOrigin := vals.get("SiteOrigin"); siteOrigin != "" {
		if len(cfg.Sites) == 0 {
			cfg.Sites = []multigate.ClusterSiteConfig{{Origin: siteOrigin, BasePath: vals.get("SiteBasePath")}}
		} else {
			cfg.Sites[0].Origin = siteOrigin
			cfg.Sites[0].BasePath = vals.get("SiteBasePath")
		}
		vals.assign(&cfg.Sites[0].Profile, "SiteProfile", false)
		vals.assign(&cfg.Sites[0].Provider, "SiteProvider", false)
	}
	slug := vals.get("InitNodeSlug")
	if slug != "" {
		if cfg.Nodes == nil {
			cfg.Nodes = make(map[string]multigate.ClusterNodeConfig)
		}
		node := cfg.Nodes[slug]
		if p := vals.get("InitNodePlatform"); p != "" {
			node.Platform = p
		}
		if m := vals.get("InitNodeMode"); m != "" {
			node.Mode = m
		} else if node.Mode == "" {
			node.Mode = "multi-user"
		}
		vals.assign(&node.Resource, "InitNodeResource", false)
		vals.assign(&node.Grant, "InitNodeGrant", false)
		vals.assign(&node.AuthMode, "InitNodeAuthMode", false)
		vals.assign(&node.ClientDNSName, "InitNodeDNSName", false)
		switch strings.ToLower(vals.get("InitNodeAuthType")) {
		case "mtls":
			node.ClientCertSHA256 = strings.ToLower(vals.get("InitNodeCertSHA256"))
			node.ClientCA = cleanOptWinPath(vals.get("InitNodeCA"))
			node.CredentialSHA256 = ""
		case "bearer":
			node.CredentialSHA256 = strings.ToLower(vals.get("InitNodeCredSHA256"))
			node.ClientCertSHA256 = ""
			node.ClientCA = ""
		default:
			node.ClientCertSHA256 = strings.ToLower(vals.get("InitNodeCertSHA256"))
			node.ClientCA = cleanOptWinPath(vals.get("InitNodeCA"))
			node.CredentialSHA256 = strings.ToLower(vals.get("InitNodeCredSHA256"))
		}
		cfg.Nodes[slug] = node
	}
	ruleAdmin := true
	if b, ok, err := vals.boolVal("RuleAdmin"); err != nil {
		return err
	} else if ok {
		ruleAdmin = b
	}
	hasOIDC := cfg.Issuer != "" || cfg.ClientID != "" || cfg.SecretFile != ""
	if !hasOIDC {
		cfg.ResourceClaim = ""
		cfg.AdminClaim = ""
	} else {
		switch strings.ToLower(vals.get("AuthPolicy")) {
		case "static_rule":
			cfg.ResourceClaim = ""
			cfg.AdminClaim = ""
			if sub := vals.get("RuleSubject"); sub != "" && slug != "" {
				upsertWinClusterRule(&cfg.Rules, sub, slug, ruleAdmin)
			}
		case "resource_claim":
			cfg.ResourceClaim = vals.get("ResourceClaim")
			cfg.AdminClaim = vals.get("AdminClaim")
		default:
			vals.assign(&cfg.ResourceClaim, "ResourceClaim", false)
			vals.assign(&cfg.AdminClaim, "AdminClaim", false)
			if sub := vals.get("RuleSubject"); sub != "" && slug != "" {
				upsertWinClusterRule(&cfg.Rules, sub, slug, ruleAdmin)
			}
		}
	}
	if err := validateWinSetupClusterConfig(&cfg); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomicWinFile(outPath, append(encoded, '\n'), ".cluster-json-*")
}

func upsertWinClusterRule(rules *[]multigate.ClusterRule, subject, node string, admin bool) {
	for i := range *rules {
		if (*rules)[i].Subject == subject && (*rules)[i].Node == node {
			(*rules)[i].Admin = admin
			return
		}
	}
	*rules = append(*rules, multigate.ClusterRule{Subject: subject, Node: node, Admin: admin})
}

func validateWinSetupClusterConfig(cfg *multigate.ClusterConfig) error {
	if err := multigate.ValidateClusterListenConfig(cfg); err != nil {
		return err
	}
	if cfg.TunnelOrigin != "" && !validHTTPSOrigin(cfg.TunnelOrigin) {
		return errors.New("invalid TunnelOrigin")
	}
	if cfg.Certificate == "" || cfg.Key == "" {
		return errors.New("CertFile and KeyFile are required")
	}
	if len(cfg.Sites) == 0 || len(cfg.Nodes) == 0 {
		return errors.New("at least one site and one node are required")
	}
	hasOIDC := cfg.Issuer != "" || cfg.ClientID != "" || cfg.SecretFile != ""
	if hasOIDC {
		if u, err := url.Parse(cfg.Issuer); err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return errors.New("Issuer must be an https:// URL when OIDC is configured")
		}
		if cfg.ClientID == "" || cfg.SecretFile == "" {
			return errors.New("ClientID and SecretFile are required when OIDC is configured")
		}
		if cfg.ResourceClaim == "" && len(cfg.Rules) == 0 {
			return errors.New("ResourceClaim or static Rule is required when OIDC is configured")
		}
	} else if cfg.ResourceClaim != "" || cfg.AdminClaim != "" || cfg.IssuerDialAddress != "" {
		return errors.New("OIDC claims or IssuerDialAddress require OIDC to be enabled")
	}
	for i, site := range cfg.Sites {
		if !validHTTPSOrigin(site.Origin) {
			return fmt.Errorf("Sites[%d].Origin: invalid HTTPS origin", i)
		}
		if _, err := webbase.Parse(site.BasePath); err != nil {
			return fmt.Errorf("Sites[%d].BasePath: %w", i, err)
		}
	}
	for slug, n := range cfg.Nodes {
		if !winSetupNodeSlugRe.MatchString(slug) || slug == "api" || slug == "callback" || slug == "__webmux" {
			return fmt.Errorf("invalid node slug %q", slug)
		}
		if (n.Platform != "" && n.Platform != "linux" && n.Platform != "windows") ||
			(n.Mode != "" && n.Mode != "single-user" && n.Mode != "multi-user") {
			return fmt.Errorf("node %q: invalid platform or mode", slug)
		}
		if (n.CredentialSHA256 != "" && !validHexSHA256(n.CredentialSHA256)) ||
			(n.ClientCertSHA256 != "" && !validHexSHA256(n.ClientCertSHA256)) {
			return fmt.Errorf("node %q: SHA-256 digest must be 64 lowercase hex characters", slug)
		}
		if n.CredentialSHA256 == "" && n.ClientCertSHA256 == "" && n.ClientCA == "" {
			return fmt.Errorf("node %q: at least one authentication method is required", slug)
		}
	}
	return nil
}

func validHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == s
}
