//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rainchan/webmux/cmd/webmux/internal/multigate"
	"github.com/rainchan/webmux/cmd/webmux/internal/winnode"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/tray"
)

func TestWinSetupStandaloneRoundTripAndUpgradeMerge(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "standalone", "config.toml")
	iniIn := filepath.Join(dir, "in.ini")
	iniOut := filepath.Join(dir, "out.ini")

	initialINI := "[WebMux]\r\nListen=127.0.0.1:8787\r\nToken=secret-token-123\r\nServiceName=WebMux\r\n"
	if err := os.WriteFile(iniIn, []byte(initialINI), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := winSetupDispatch([]string{"win-setup", "write-config", "--mode", "standalone", "--ini", iniIn, "--out", cfgPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("write-config failed (code=%d): %s", code, stderr.String())
	}

	// Add an extra TOML section to verify upgrade preserves unknown/extra tables.
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("\n[tailscale]\nmode = \"serve\"\n")...)
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	// Read back into UTF-16LE INI.
	stdout.Reset()
	stderr.Reset()
	if code := winSetupDispatch([]string{"read-config", "--mode", "standalone", "--config", cfgPath, "--ini", iniOut}, &stdout, &stderr); code != 0 {
		t.Fatalf("read-config failed (code=%d): %s", code, stderr.String())
	}
	iniBytes, err := os.ReadFile(iniOut)
	if err != nil {
		t.Fatal(err)
	}
	if len(iniBytes) < 2 || iniBytes[0] != 0xFF || iniBytes[1] != 0xFE {
		t.Fatalf("expected UTF-16LE BOM in generated INI")
	}
	vals, err := readWinSetupINI(iniOut)
	if err != nil {
		t.Fatal(err)
	}
	if vals.get("Listen") != "127.0.0.1:8787" || vals.get("Token") != "secret-token-123" || vals.get("ServiceName") != "WebMux" {
		t.Fatalf("unexpected INI values: %+v", vals)
	}

	// Upgrade with updated Listen while preserving [tailscale].
	upgradeINI := "[WebMux]\r\nListen=127.0.0.1:9090\r\nToken=\r\n"
	if err := os.WriteFile(iniIn, encodeUTF16LEWithBOM(upgradeINI), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := winSetupDispatch([]string{"write-config", "--mode", "standalone", "--ini", iniIn, "--out", cfgPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("upgrade write-config failed (code=%d): %s", code, stderr.String())
	}
	loaded, err := config.Load(cfgPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Listen != "127.0.0.1:9090" || loaded.Token != "" || loaded.Tailscale.Mode != config.TailscaleServe {
		t.Fatalf("unexpected merged standalone config: listen=%q token=%q tailscale=%q", loaded.Listen, loaded.Token, loaded.Tailscale.Mode)
	}
}

func TestWinSetupNodeRoundTripFailoverAndUpgradePreserve(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "node", "node.json")
	iniIn := filepath.Join(dir, "node_in.ini")
	iniOut := filepath.Join(dir, "node_out.ini")

	// Seed an existing node.json with extra fields (worker_origin, worker_dir).
	seed := winClusterNodeConfig{
		Version:      1,
		Mode:         "multi-user",
		ID:           "win-box-01",
		Origin:       "https://old.example.com",
		Base:         "/old",
		Grant:        "workspace",
		WorkerOrigin: "https://work.example.com",
		WorkerDir:    filepath.Join(dir, "custom-workers"),
		TLSCert:      filepath.Join(dir, "old.crt"),
		TLSKey:       filepath.Join(dir, "old.key"),
	}
	seedJSON, err := json.MarshalIndent(seed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, seedJSON, 0o600); err != nil {
		t.Fatal(err)
	}

	certPath := filepath.Join(dir, "certs", "node.crt")
	keyPath := filepath.Join(dir, "certs", "node.key")
	caPath := filepath.Join(dir, "certs", "ca.crt")
	credPath := filepath.Join(dir, "certs", "node.credential")
	foCred := filepath.Join(dir, "certs", "fo.credential")

	// Write multi-controller failover config using UTF-8 with BOM.
	iniText := strings.Join([]string{
		"[WebMux]",
		"NodeMode=multi-user",
		"NodeID=win-box-01",
		"ControllerOrigin=https://primary.example.com",
		"BasePath=/webmux",
		"DialAddress=10.0.0.10:18278",
		"AuthType=both",
		"TLSCert=" + certPath,
		"TLSKey=" + keyPath,
		"CAFile=" + caPath,
		"CredentialFile=" + credPath,
		"FailoverOrigin=https://backup.example.com",
		"FailoverBasePath=/backup",
		"FailoverAuthType=bearer",
		"FailoverCredentialFile=" + foCred,
		"FailoverCAFile=" + caPath,
		"ControllerStrategy=all",
		"Grant=workspace",
		"ServiceName=WebMuxNodeCustom",
	}, "\r\n") + "\r\n"
	if err := os.WriteFile(iniIn, append([]byte{0xEF, 0xBB, 0xBF}, []byte(iniText)...), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := winSetupDispatch([]string{"write-config", "--mode", "node", "--ini", iniIn, "--out", cfgPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("node write-config failed (code=%d): %s", code, stderr.String())
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseWinClusterNode(raw)
	if err != nil {
		t.Fatalf("written node.json failed validation: %v", err)
	}
	if parsed.WorkerOrigin != "https://work.example.com" || parsed.WorkerDir != filepath.Join(dir, "custom-workers") {
		t.Fatalf("upgrade lost extra fields: worker_origin=%q worker_dir=%q", parsed.WorkerOrigin, parsed.WorkerDir)
	}
	if len(parsed.Controllers) != 2 || parsed.ControllerStrategy != "all" {
		t.Fatalf("expected 2 controllers with strategy=all, got %+v", parsed)
	}
	if parsed.Origin != "" || parsed.TLSCert != "" {
		t.Fatalf("top-level controller fields must be cleared when Controllers is set")
	}

	// Read back and verify every key.
	stdout.Reset()
	stderr.Reset()
	if code := winSetupDispatch([]string{"read-config", "--mode", "node", "--config", cfgPath, "--ini", iniOut}, &stdout, &stderr); code != 0 {
		t.Fatalf("node read-config failed (code=%d): %s", code, stderr.String())
	}
	vals, err := readWinSetupINI(iniOut)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"NodeMode":               "multi-user",
		"NodeID":                 "win-box-01",
		"ControllerOrigin":       "https://primary.example.com",
		"BasePath":               "/webmux",
		"DialAddress":            "10.0.0.10:18278",
		"AuthType":               "both",
		"TLSCert":                certPath,
		"TLSKey":                 keyPath,
		"CAFile":                 caPath,
		"CredentialFile":         credPath,
		"FailoverOrigin":         "https://backup.example.com",
		"FailoverBasePath":       "/backup",
		"FailoverAuthType":       "bearer",
		"FailoverCredentialFile": foCred,
		"FailoverCAFile":         caPath,
		"ControllerStrategy":     "all",
		"Grant":                  "workspace",
		"ServiceName":            "WebMuxNodeCustom",
	}
	for k, want := range checks {
		if got := vals.get(k); got != want {
			t.Errorf("INI[%s] = %q, want %q", k, got, want)
		}
	}
	if ok, err := winnode.HasProtectedDACL(cfgPath); err != nil || !ok {
		t.Fatalf("expected protected NTFS DACL on written node.json: ok=%v err=%v", ok, err)
	}
}

func TestWinSetupControllerRoundTripAndUpgradePreserve(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "controller", "cluster.json")
	iniIn := filepath.Join(dir, "ctrl_in.ini")
	iniOut := filepath.Join(dir, "ctrl_out.ini")

	certDigest := strings.Repeat("a", 64)
	credDigest := strings.Repeat("b", 64)

	// Seed an existing cluster.json with an extra node, extra site, and TrustedProxies.
	seed := multigate.ClusterConfig{
		Listen:         "127.0.0.1:18277",
		TunnelListen:   "0.0.0.0:18278",
		TrustedProxies: []string{"10.0.0.0/8"},
		Issuer:         "https://idp.example.com",
		ClientID:       "old-client",
		SecretFile:     filepath.Join(dir, "oidc.secret"),
		Certificate:    filepath.Join(dir, "server.crt"),
		Key:            filepath.Join(dir, "server.key"),
		ResourceClaim:  "nodes",
		Sites: []multigate.ClusterSiteConfig{
			{Origin: "https://webmux.example.com", BasePath: "/lab", Profile: "corp", Provider: "oidc"},
			{Origin: "https://extra.example.com", BasePath: "/extra"},
		},
		Nodes: map[string]multigate.ClusterNodeConfig{
			"zzz-existing": {
				Platform:         "linux",
				Mode:             "single-user",
				CredentialSHA256: credDigest,
			},
		},
	}
	seedJSON, err := json.MarshalIndent(seed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, seedJSON, 0o600); err != nil {
		t.Fatal(err)
	}

	iniText := strings.Join([]string{
		"[WebMux]",
		"Listen=0.0.0.0:8443",
		"ListenTLS=1",
		"TunnelListen=0.0.0.0:18278",
		"TunnelOrigin=https://tunnel.example.com",
		"CertFile=" + filepath.Join(dir, "tls", "server.crt"),
		"KeyFile=" + filepath.Join(dir, "tls", "server.key"),
		"Issuer=https://idp.example.com",
		"ClientID=webmux-prod",
		"SecretFile=" + filepath.Join(dir, "oidc.secret"),
		"SiteOrigin=https://webmux.example.com",
		"SiteBasePath=/terminal",
		"AuthPolicy=static_rule",
		"RuleSubject=alice-sub",
		"InitNodeSlug=alpha-win",
		"InitNodePlatform=windows",
		"InitNodeMode=multi-user",
		"InitNodeAuthType=mtls",
		"InitNodeCertSHA256=" + certDigest,
		"InitNodeCA=" + filepath.Join(dir, "tls", "ca.crt"),
		"InitNodeResource=res-alpha",
		"AssetsDir=" + filepath.Join(dir, "assets"),
		"LabelsFile=" + filepath.Join(dir, "labels.json"),
		"VaultKeyFile=" + filepath.Join(dir, "vault.key"),
		"ServiceName=WebMuxController",
	}, "\r\n") + "\r\n"
	if err := os.WriteFile(iniIn, []byte(iniText), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := winSetupDispatch([]string{"write-config", "--mode", "controller", "--ini", iniIn, "--out", cfgPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("controller write-config failed (code=%d): %s", code, stderr.String())
	}

	loaded, err := loadWinClusterControllerConfig(cfgPath)
	if err != nil {
		t.Fatalf("written cluster.json failed validation: %v", err)
	}
	if !loaded.ListenTLS || loaded.Listen != "0.0.0.0:8443" || loaded.ClientID != "webmux-prod" {
		t.Fatalf("unexpected controller fields: %+v", loaded)
	}
	if len(loaded.TrustedProxies) != 1 || loaded.TrustedProxies[0] != "10.0.0.0/8" {
		t.Fatalf("upgrade lost TrustedProxies: %+v", loaded.TrustedProxies)
	}
	if len(loaded.Sites) != 2 || loaded.Sites[0].Profile != "corp" || loaded.Sites[0].BasePath != "/terminal" {
		t.Fatalf("upgrade did not merge Sites properly: %+v", loaded.Sites)
	}
	if _, ok := loaded.Nodes["zzz-existing"]; !ok {
		t.Fatalf("upgrade lost existing node zzz-existing")
	}
	if n, ok := loaded.Nodes["alpha-win"]; !ok || n.Platform != "windows" || n.ClientCertSHA256 != certDigest {
		t.Fatalf("unexpected alpha-win node: %+v", n)
	}
	if loaded.ResourceClaim != "" || len(loaded.Rules) != 1 || loaded.Rules[0].Subject != "alice-sub" || loaded.Rules[0].Node != "alpha-win" {
		t.Fatalf("unexpected auth policy result: resource=%q rules=%+v", loaded.ResourceClaim, loaded.Rules)
	}

	// Read back into INI (alpha-win sorts before zzz-existing).
	stdout.Reset()
	stderr.Reset()
	if code := winSetupDispatch([]string{"read-config", "--mode", "controller", "--config", cfgPath, "--ini", iniOut}, &stdout, &stderr); code != 0 {
		t.Fatalf("controller read-config failed (code=%d): %s", code, stderr.String())
	}
	vals, err := readWinSetupINI(iniOut)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"Listen":             "0.0.0.0:8443",
		"ListenTLS":          "1",
		"TunnelListen":       "0.0.0.0:18278",
		"TunnelOrigin":       "https://tunnel.example.com",
		"ClientID":           "webmux-prod",
		"SiteOrigin":         "https://webmux.example.com",
		"SiteBasePath":       "/terminal",
		"AuthPolicy":         "static_rule",
		"RuleSubject":        "alice-sub",
		"InitNodeSlug":       "alpha-win",
		"InitNodePlatform":   "windows",
		"InitNodeMode":       "multi-user",
		"InitNodeAuthType":   "mtls",
		"InitNodeCertSHA256": certDigest,
		"InitNodeResource":   "res-alpha",
		"ServiceName":        "WebMuxController",
	}
	for k, want := range checks {
		if got := vals.get(k); got != want {
			t.Errorf("INI[%s] = %q, want %q", k, got, want)
		}
	}
}

func TestWinSetupRejectsInvalidInputs(t *testing.T) {
	dir := t.TempDir()
	iniIn := filepath.Join(dir, "bad.ini")
	out := filepath.Join(dir, "out.json")
	if err := os.WriteFile(iniIn, []byte("[WebMux]\r\nListen=not-an-addr\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := winSetupDispatch([]string{"write-config", "--mode", "standalone", "--ini", iniIn, "--out", out}, &stdout, &stderr); code == 0 {
		t.Fatalf("expected invalid Listen to fail")
	}
	if code := winSetupDispatch([]string{"write-config", "--mode", "unknown", "--ini", iniIn, "--out", out}, &stdout, &stderr); code != 2 {
		t.Fatalf("expected exit 2 for unknown mode, got %d", code)
	}
	if code := winSetupDispatch([]string{"read-config", "--mode", "node", "--config", filepath.Join(dir, "missing.json"), "--ini", iniIn}, &stdout, &stderr); code != 1 {
		t.Fatalf("expected exit 1 for missing config, got %d", code)
	}
}

func TestWinSetupTrayFullRoundTripAndPreserve(t *testing.T) {
	dir := t.TempDir()
	trayPath := filepath.Join(dir, "roaming", "tray.json")
	iniIn := filepath.Join(dir, "tray_in.ini")
	iniOut := filepath.Join(dir, "tray_out.ini")

	seed := tray.DefaultSettings()
	seed.LastVersion = "0.25.0"
	if err := tray.SaveSettings(trayPath, seed); err != nil {
		t.Fatal(err)
	}

	nativeExe := filepath.Join(dir, "bin", "webmux.exe")
	nativeCfg := filepath.Join(dir, "cfg", "config.toml")
	nativeLog := filepath.Join(dir, "log", "webmux.log")
	iniText := strings.Join([]string{
		"[WebMux]",
		"Backend=windows",
		"StartWebMux=0",
		"AutoRestart=0",
		"AutoUpdate=1",
		"UpdateChannel=dev",
		"Forward=192.168.50.10, 10.20.30.40",
		"NativeWebmux=" + nativeExe,
		"NativeConfig=" + nativeCfg,
		"NativeLogFile=" + nativeLog,
		"Distro=Ubuntu-24.04",
		"WSLMode=systemd",
		"WSLWebmux=/usr/bin/webmux",
		"WSLConfig=~/.config/webmux/config.toml",
		"WSLLogFile=~/.local/state/webmux/wsl.log",
	}, "\r\n") + "\r\n"
	if err := os.WriteFile(iniIn, encodeUTF16LEWithBOM(iniText), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := winSetupDispatch([]string{"write-config", "--mode", "tray", "--ini", iniIn, "--out", trayPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("tray write-config failed (code=%d): %s", code, stderr.String())
	}

	loaded, err := tray.LoadSettings(trayPath)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}
	if loaded.LastVersion != "0.25.0" {
		t.Fatalf("LastVersion not preserved: got %q", loaded.LastVersion)
	}
	if loaded.Backend != tray.BackendWindows || loaded.StartWebMux || loaded.AutoRestart || !loaded.AutoUpdate || string(loaded.UpdateChannel) != "dev" {
		t.Fatalf("unexpected tray booleans/channel: %+v", loaded)
	}

	stdout.Reset()
	stderr.Reset()
	if code := winSetupDispatch([]string{"read-config", "--mode", "tray", "--config", trayPath, "--ini", iniOut}, &stdout, &stderr); code != 0 {
		t.Fatalf("tray read-config failed (code=%d): %s", code, stderr.String())
	}
	vals, err := readWinSetupINI(iniOut)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"Backend":       "windows",
		"StartWebMux":   "0",
		"AutoRestart":   "0",
		"AutoUpdate":    "1",
		"UpdateChannel": "dev",
		"Forward":       "192.168.50.10,10.20.30.40",
		"NativeWebmux":  nativeExe,
		"NativeConfig":  nativeCfg,
		"NativeLogFile": nativeLog,
		"Distro":        "Ubuntu-24.04",
		"WSLMode":       "systemd",
		"WSLWebmux":     "/usr/bin/webmux",
		"WSLConfig":     "~/.config/webmux/config.toml",
		"WSLLogFile":    "~/.local/state/webmux/wsl.log",
	}
	for k, want := range checks {
		if got := vals.get(k); got != want {
			t.Errorf("tray INI[%s] = %q, want %q", k, got, want)
		}
	}
}

func TestWinSetupStandaloneFullSchemaRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "user-cfg", "config.toml")
	iniIn := filepath.Join(dir, "standalone_full.ini")
	iniOut := filepath.Join(dir, "standalone_out.ini")

	longToken := strings.Repeat("T", 48)
	stateDir := filepath.Join(dir, "state")
	iniText := strings.Join([]string{
		"[WebMux]",
		"Listen=0.0.0.0:7688",
		"Token=" + longToken,
		"DefaultCwd=" + dir,
		"StateDir=" + stateDir,
		"PTYBackend=sidecar",
		"ScrollbackBytes=4194304",
		"HandoffTokenCap=24000",
		"IdleAfterSeconds=45",
		`PromptPatterns=["\\$\\s*$","(?i)confirm"]`,
		"AllowedOrigins=https://term.example.com,http://127.0.0.1:5173",
		"AgentProtocol=0",
		"BellAttention=0",
		"ProgramStatus=0",
		"AgentPretrust=0",
		"RequireSetupCode=1",
		"MCPEnabled=1",
		"TailscaleMode=serve",
		"TailscalePort=8443",
		"TailscaleProvider=windows",
		`TailscaleCommand=C:\Program Files\Tailscale\tailscale.exe`,
		"TunnelEnabled=1",
		"TunnelToken=cf-tunnel-cred-123",
		"TunnelHostname=term.example.com",
		`TunnelCloudflared=C:\Tools\cloudflared.exe`,
		"TunnelDownloadMirrors=https://ghfast.top,https://gh-proxy.com",
		"PushEnabled=0",
		"PushSubject=mailto:ops@example.com",
		"PushTTLSeconds=3600",
		"PushKinds=question,error,bell",
		"PushIncludeTitle=0",
		`VoiceCmd=["node","C:\\Tools\\asr.js"]`,
		`VoiceEnv=["ASR_API_KEY=secret123"]`,
		"P2PEnabled=0",
		"P2PPortMapping=0",
		"P2PSTUNServers=stun:stun.cloudflare.com:3478",
		"RelayEnabled=1",
		"RelayControlEndpoint=https://relay.example.com",
		"RelayControlAudience=custom-relay-aud",
		"RelayTransport=wss",
		"PerfEnabled=1",
		"PerfSlowMS=250",
		"PerfSampleSeconds=15",
		"PerfMaxBytesMB=64",
		"PerfRetentionDays=14",
		"PerfFlightRecorder=1",
		"PerfSpikeMS=800",
	}, "\r\n") + "\r\n"
	if err := os.WriteFile(iniIn, encodeUTF16LEWithBOM(iniText), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := winSetupDispatch([]string{"write-config", "--mode", "standalone-user", "--ini", iniIn, "--out", cfgPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("standalone-user write-config failed (code=%d): %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := winSetupDispatch([]string{"read-config", "--mode", "standalone-user", "--config", cfgPath, "--ini", iniOut}, &stdout, &stderr); code != 0 {
		t.Fatalf("standalone-user read-config failed (code=%d): %s", code, stderr.String())
	}
	vals, err := readWinSetupINI(iniOut)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"Listen":                "0.0.0.0:7688",
		"Token":                 longToken,
		"DefaultCwd":            dir,
		"StateDir":              stateDir,
		"PTYBackend":            "sidecar",
		"ScrollbackBytes":       "4194304",
		"HandoffTokenCap":       "24000",
		"IdleAfterSeconds":      "45",
		"AllowedOrigins":        "https://term.example.com,http://127.0.0.1:5173",
		"AgentProtocol":         "0",
		"BellAttention":         "0",
		"ProgramStatus":         "0",
		"AgentPretrust":         "0",
		"RequireSetupCode":      "1",
		"MCPEnabled":            "1",
		"TailscaleMode":         "serve",
		"TailscalePort":         "8443",
		"TailscaleProvider":     "windows",
		"TunnelEnabled":         "1",
		"TunnelHostname":        "term.example.com",
		"TunnelDownloadMirrors": "https://ghfast.top,https://gh-proxy.com",
		"PushEnabled":           "0",
		"PushSubject":           "mailto:ops@example.com",
		"PushTTLSeconds":        "3600",
		"PushKinds":             "question,error,bell",
		"PushIncludeTitle":      "0",
		"P2PEnabled":            "0",
		"P2PPortMapping":        "0",
		"P2PSTUNServers":        "stun:stun.cloudflare.com:3478",
		"RelayEnabled":          "1",
		"RelayControlEndpoint":  "https://relay.example.com",
		"RelayControlAudience":  "custom-relay-aud",
		"PerfEnabled":           "1",
		"PerfSlowMS":            "250",
		"PerfFlightRecorder":    "1",
		"PerfSpikeMS":           "800",
	}
	for k, want := range checks {
		if got := vals.get(k); got != want {
			t.Errorf("standalone INI[%s] = %q, want %q", k, got, want)
		}
	}
}

func TestWinSetupControllerWithoutOIDCAndDefaultMultiUser(t *testing.T) {
	dir := t.TempDir()
	ctrlPath := filepath.Join(dir, "cluster.json")
	nodePath := filepath.Join(dir, "node.json")
	iniIn := filepath.Join(dir, "in.ini")
	iniOut := filepath.Join(dir, "out.ini")
	credDigest := strings.Repeat("c", 64)

	ctrlINI := strings.Join([]string{
		"[WebMux]",
		"Listen=0.0.0.0:8443",
		"ListenTLS=1",
		"CertFile=" + filepath.Join(dir, "server.crt"),
		"KeyFile=" + filepath.Join(dir, "server.key"),
		"OIDCEnabled=0",
		"SiteOrigin=https://cluster.local.example",
		"SiteBasePath=/mux",
		"TrustedProxies=127.0.0.1,10.0.0.0/8",
		"InitNodeSlug=win-node-1",
		"InitNodePlatform=windows",
		"InitNodeAuthType=bearer",
		"InitNodeCredSHA256=" + credDigest,
	}, "\r\n") + "\r\n"
	if err := os.WriteFile(iniIn, encodeUTF16LEWithBOM(ctrlINI), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := winSetupDispatch([]string{"write-config", "--mode", "controller", "--ini", iniIn, "--out", ctrlPath}, &stdout, &stderr); code != 0 {
		t.Fatalf("no-OIDC controller write-config failed (code=%d): %s", code, stderr.String())
	}
	loadedCtrl, err := loadWinClusterControllerConfig(ctrlPath)
	if err != nil {
		t.Fatalf("loadWinClusterControllerConfig: %v", err)
	}
	if loadedCtrl.Issuer != "" || loadedCtrl.ClientID != "" || loadedCtrl.SecretFile != "" {
		t.Fatalf("expected OIDC fields empty, got %+v", loadedCtrl)
	}
	if loadedCtrl.Nodes["win-node-1"].Mode != "multi-user" {
		t.Fatalf("expected default node mode multi-user, got %q", loadedCtrl.Nodes["win-node-1"].Mode)
	}

	stdout.Reset()
	stderr.Reset()
	if code := winSetupDispatch([]string{"read-config", "--mode", "controller", "--config", ctrlPath, "--ini", iniOut}, &stdout, &stderr); code != 0 {
		t.Fatalf("no-OIDC controller read-config failed (code=%d): %s", code, stderr.String())
	}
	vals, err := readWinSetupINI(iniOut)
	if err != nil {
		t.Fatal(err)
	}
	if vals.get("OIDCEnabled") != "0" || vals.get("InitNodeMode") != "multi-user" || vals.get("TrustedProxies") != "127.0.0.1,10.0.0.0/8" {
		t.Fatalf("unexpected controller INI: %+v", vals)
	}

	// Node without explicit NodeMode defaults to multi-user and preserves ServerName/WorkerDir/WorkerOrigin.
	nodeINI := strings.Join([]string{
		"[WebMux]",
		"NodeID=win-node-1",
		"ControllerOrigin=https://cluster.local.example",
		"BasePath=/mux",
		"ServerName=cluster.internal",
		"AuthType=bearer",
		"CredentialFile=" + filepath.Join(dir, "node.cred"),
		"WorkerOrigin=https://cluster.local.example",
		"WorkerDir=" + filepath.Join(dir, "workers"),
	}, "\r\n") + "\r\n"
	if err := os.WriteFile(iniIn, encodeUTF16LEWithBOM(nodeINI), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := winSetupDispatch([]string{"write-config", "--mode", "node", "--ini", iniIn, "--out", nodePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("default-mode node write-config failed (code=%d): %s", code, stderr.String())
	}
	rawNode, err := os.ReadFile(nodePath)
	if err != nil {
		t.Fatal(err)
	}
	parsedNode, err := parseWinClusterNode(rawNode)
	if err != nil {
		t.Fatalf("parseWinClusterNode: %v", err)
	}
	if parsedNode.Mode != "multi-user" || parsedNode.ServerName != "cluster.internal" || parsedNode.WorkerDir != filepath.Join(dir, "workers") {
		t.Fatalf("unexpected parsed node: %+v", parsedNode)
	}
}
