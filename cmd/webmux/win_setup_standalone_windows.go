//go:build windows

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/rainchan/webmux/deploy"
	"github.com/rainchan/webmux/internal/config"
)

func defaultStandaloneBaseConfig() config.Config {
	// Load against a guaranteed non-existent path with required=false to obtain
	// the canonical defaults from internal/config.Load.
	cfg, _ := config.Load(os.DevNull+".webmux-nonexistent-defaults.toml", false)
	return cfg
}

func readWinSetupStandalone(configPath string) ([]winINIPair, error) {
	cfg, err := config.Load(configPath, true)
	if err != nil {
		return nil, fmt.Errorf("load standalone config: %w", err)
	}
	ptyBackend := cfg.PTYBackend
	if ptyBackend == "" {
		ptyBackend = config.DefaultPTYBackend()
	}
	tsMode := cfg.Tailscale.Mode
	if tsMode == "" {
		tsMode = config.TailscaleOff
	}
	tsProvider := cfg.Tailscale.Provider
	if tsProvider == "" {
		tsProvider = "auto"
	}
	relayTransport := cfg.Relay.Transport
	if relayTransport == "" {
		relayTransport = "wss"
	}
	return []winINIPair{
		{"Listen", cfg.Listen},
		{"Token", cfg.Token},
		{"ServiceName", defaultWinStandaloneServiceName},
		{"DefaultCwd", cfg.DefaultCwd},
		{"StateDir", cfg.StateDir},
		{"PTYBackend", ptyBackend},
		{"ScrollbackBytes", strconv.Itoa(cfg.ScrollbackBytes)},
		{"HandoffTokenCap", strconv.Itoa(cfg.HandoffTokenCap)},
		{"IdleAfterSeconds", strconv.Itoa(cfg.IdleAfterSeconds)},
		{"PromptPatterns", encodeStringSliceINI(cfg.PromptPatterns)},
		{"AllowedOrigins", strings.Join(cfg.AllowedOrigins, ",")},
		{"AgentProtocol", formatBoolINI(cfg.AgentProtocol)},
		{"BellAttention", formatBoolINI(cfg.BellAttention)},
		{"ProgramStatus", formatBoolINI(cfg.ProgramStatus)},
		{"AgentPretrust", formatBoolINI(cfg.AgentPretrust)},
		{"RequireSetupCode", formatBoolINI(cfg.Auth.RequireSetupCode)},
		{"MCPEnabled", formatBoolINI(cfg.MCP.Enabled)},
		{"TailscaleMode", tsMode},
		{"TailscalePort", strconv.Itoa(cfg.Tailscale.Port)},
		{"TailscaleProvider", tsProvider},
		{"TailscaleCommand", cfg.Tailscale.Command},
		{"TunnelEnabled", formatBoolINI(cfg.Tunnel.Enabled)},
		{"TunnelToken", cfg.Tunnel.Token},
		{"TunnelHostname", cfg.Tunnel.Hostname},
		{"TunnelCloudflared", cfg.Tunnel.Cloudflared},
		{"TunnelDownloadMirrors", strings.Join(cfg.Tunnel.DownloadMirrors, ",")},
		{"PushEnabled", formatBoolINI(cfg.Push.Enabled)},
		{"PushSubject", cfg.Push.Subject},
		{"PushTTLSeconds", strconv.Itoa(cfg.Push.TTLSeconds)},
		{"PushKinds", strings.Join(cfg.Push.Kinds, ",")},
		{"PushIncludeTitle", formatBoolINI(cfg.Push.IncludeTitle)},
		{"VoiceCmd", encodeStringSliceINI(cfg.Voice.Cmd)},
		{"VoiceEnv", encodeStringSliceINI(cfg.Voice.Env)},
		{"P2PEnabled", formatBoolINI(cfg.P2P.Enabled)},
		{"P2PPortMapping", formatBoolINI(cfg.P2P.PortMapping)},
		{"P2PSTUNServers", strings.Join(cfg.P2P.STUNServers, ",")},
		{"RelayEnabled", formatBoolINI(cfg.Relay.Enabled)},
		{"RelayControlEndpoint", cfg.Relay.ControlEndpoint},
		{"RelayControlAudience", cfg.Relay.ControlAudience},
		{"RelayTransport", relayTransport},
		{"PerfEnabled", formatBoolINI(cfg.Perf.Enabled)},
		{"PerfSlowMS", strconv.Itoa(cfg.Perf.SlowMS)},
		{"PerfSampleSeconds", strconv.Itoa(cfg.Perf.SampleSeconds)},
		{"PerfMaxBytesMB", strconv.Itoa(cfg.Perf.MaxBytesMB)},
		{"PerfRetentionDays", strconv.Itoa(cfg.Perf.RetentionDays)},
		{"PerfFlightRecorder", formatBoolINI(cfg.Perf.FlightRecorder)},
		{"PerfSpikeMS", strconv.Itoa(cfg.Perf.SpikeMS)},
	}, nil
}

func writeWinSetupStandalone(vals winINIValues, outPath string, userOwned bool) error {
	defaults := defaultStandaloneBaseConfig()
	rawMap := make(map[string]any)
	rawBytes, err := os.ReadFile(outPath)
	fileExisted := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	baseTOML := deploy.ConfigExample
	if fileExisted {
		baseTOML = string(rawBytes)
	}
	if _, err := toml.Decode(baseTOML, &rawMap); err != nil {
		return fmt.Errorf("parse existing TOML: %w", err)
	}

	if err := applyStandaloneINIOverrides(vals, rawMap, defaults); err != nil {
		return err
	}

	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(rawMap); err != nil {
		return fmt.Errorf("encode TOML: %w", err)
	}
	encoded := buf.Bytes()

	checkCfg := defaultStandaloneBaseConfig()
	if _, err := toml.Decode(string(encoded), &checkCfg); err != nil {
		return fmt.Errorf("generated TOML is invalid: %w", err)
	}
	if err := checkCfg.Validate(); err != nil {
		return fmt.Errorf("validate standalone config: %w", err)
	}
	if checkCfg.MCP.Enabled && strings.TrimSpace(checkCfg.Token) == "" {
		return errors.New("validate standalone config: token is required when mcp.enabled is true")
	}

	if userOwned {
		return writeAtomicUserWinFile(outPath, encoded, ".config-*")
	}
	return writeAtomicWinFile(outPath, encoded, ".config-*")
}

func setRootTOMLField(m map[string]any, key string, val, defVal any, alwaysSet bool) {
	_, exists := m[key]
	if alwaysSet || exists || !reflect.DeepEqual(val, defVal) {
		m[key] = val
	}
}

func setSubTOMLField(m map[string]any, table, key string, val, defVal any) {
	sub, hasTable := m[table].(map[string]any)
	if hasTable {
		if _, hasKey := sub[key]; hasKey || !reflect.DeepEqual(val, defVal) {
			sub[key] = val
		}
		return
	}
	if !reflect.DeepEqual(val, defVal) {
		m[table] = map[string]any{key: val}
	}
}

func applyStandaloneINIOverrides(vals winINIValues, m map[string]any, def config.Config) error {
	if v := strings.TrimSpace(vals.get("Listen")); v != "" {
		m["listen"] = v
	}
	if vals.has("Token") {
		m["token"] = vals.get("Token")
	}
	if vals.has("DefaultCwd") {
		if v := strings.TrimSpace(vals.get("DefaultCwd")); v != "" {
			setRootTOMLField(m, "default_cwd", v, def.DefaultCwd, false)
		}
	}
	if vals.has("StateDir") {
		v := strings.TrimSpace(vals.get("StateDir"))
		if v == "" {
			delete(m, "state_dir")
		} else {
			setRootTOMLField(m, "state_dir", v, "", true)
		}
	}
	if vals.has("PTYBackend") {
		if v := strings.ToLower(strings.TrimSpace(vals.get("PTYBackend"))); v != "" {
			setRootTOMLField(m, "pty_backend", v, def.PTYBackend, false)
		}
	}
	for _, intField := range []struct {
		iniKey, tomlKey string
		defVal          int
	}{
		{"ScrollbackBytes", "scrollback_bytes", def.ScrollbackBytes},
		{"HandoffTokenCap", "handoff_token_cap", def.HandoffTokenCap},
		{"IdleAfterSeconds", "idle_after_seconds", def.IdleAfterSeconds},
	} {
		if n, ok, err := vals.intVal(intField.iniKey); err != nil {
			return err
		} else if ok {
			setRootTOMLField(m, intField.tomlKey, n, intField.defVal, false)
		}
	}
	if vals.has("PromptPatterns") {
		pats, err := decodeStringSliceINI(vals.get("PromptPatterns"))
		if err != nil {
			return fmt.Errorf("PromptPatterns: %w", err)
		}
		if len(pats) > 0 {
			setRootTOMLField(m, "prompt_patterns", pats, def.PromptPatterns, false)
		}
	}
	if vals.has("AllowedOrigins") {
		setRootTOMLField(m, "allowed_origins", splitCommaINI(vals.get("AllowedOrigins")), []string{}, false)
	}
	for _, boolField := range []struct {
		iniKey, tomlKey string
		defVal          bool
	}{
		{"AgentProtocol", "agent_protocol", def.AgentProtocol},
		{"BellAttention", "bell_attention", def.BellAttention},
		{"ProgramStatus", "program_status", def.ProgramStatus},
		{"AgentPretrust", "agent_pretrust", def.AgentPretrust},
	} {
		if b, ok, err := vals.boolVal(boolField.iniKey); err != nil {
			return err
		} else if ok {
			setRootTOMLField(m, boolField.tomlKey, b, boolField.defVal, false)
		}
	}
	return applyStandaloneSubtables(vals, m, def)
}

func applyStandaloneSubtables(vals winINIValues, m map[string]any, def config.Config) error {
	if b, ok, err := vals.boolVal("RequireSetupCode"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "auth", "require_setup_code", b, false)
	}
	if b, ok, err := vals.boolVal("MCPEnabled"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "mcp", "enabled", b, false)
	}

	// [tailscale]
	if vals.has("TailscaleMode") {
		if v := strings.ToLower(strings.TrimSpace(vals.get("TailscaleMode"))); v != "" {
			setSubTOMLField(m, "tailscale", "mode", v, def.Tailscale.Mode)
		}
	}
	if n, ok, err := vals.intVal("TailscalePort"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "tailscale", "port", n, 0)
	}
	if vals.has("TailscaleProvider") {
		if v := strings.ToLower(strings.TrimSpace(vals.get("TailscaleProvider"))); v != "" {
			setSubTOMLField(m, "tailscale", "provider", v, def.Tailscale.Provider)
		}
	}
	if vals.has("TailscaleCommand") {
		setSubTOMLField(m, "tailscale", "command", strings.TrimSpace(vals.get("TailscaleCommand")), "")
	}

	// [tunnel]
	if b, ok, err := vals.boolVal("TunnelEnabled"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "tunnel", "enabled", b, false)
	}
	if vals.has("TunnelToken") {
		setSubTOMLField(m, "tunnel", "token", strings.TrimSpace(vals.get("TunnelToken")), "")
	}
	if vals.has("TunnelHostname") {
		setSubTOMLField(m, "tunnel", "hostname", strings.TrimSpace(vals.get("TunnelHostname")), "")
	}
	if vals.has("TunnelCloudflared") {
		setSubTOMLField(m, "tunnel", "cloudflared", strings.TrimSpace(vals.get("TunnelCloudflared")), "")
	}
	if vals.has("TunnelDownloadMirrors") {
		mirrors := splitCommaINI(vals.get("TunnelDownloadMirrors"))
		setSubTOMLField(m, "tunnel", "download_mirrors", mirrors, []string{})
	}

	// [push]
	if b, ok, err := vals.boolVal("PushEnabled"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "push", "enabled", b, def.Push.Enabled)
	}
	if vals.has("PushSubject") {
		if v := strings.TrimSpace(vals.get("PushSubject")); v != "" {
			setSubTOMLField(m, "push", "subject", v, def.Push.Subject)
		}
	}
	if n, ok, err := vals.intVal("PushTTLSeconds"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "push", "ttl_seconds", n, def.Push.TTLSeconds)
	}
	if vals.has("PushKinds") {
		if kinds := splitCommaINI(vals.get("PushKinds")); len(kinds) > 0 {
			setSubTOMLField(m, "push", "kinds", kinds, def.Push.Kinds)
		}
	}
	if b, ok, err := vals.boolVal("PushIncludeTitle"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "push", "include_title", b, def.Push.IncludeTitle)
	}

	// [voice]
	if vals.has("VoiceCmd") {
		cmd, err := decodeStringSliceINI(vals.get("VoiceCmd"))
		if err != nil {
			return fmt.Errorf("VoiceCmd: %w", err)
		}
		setSubTOMLField(m, "voice", "cmd", cmd, []string{})
	}
	if vals.has("VoiceEnv") {
		env, err := decodeStringSliceINI(vals.get("VoiceEnv"))
		if err != nil {
			return fmt.Errorf("VoiceEnv: %w", err)
		}
		setSubTOMLField(m, "voice", "env", env, []string{})
	}

	// [p2p]
	if b, ok, err := vals.boolVal("P2PEnabled"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "p2p", "enabled", b, def.P2P.Enabled)
	}
	if b, ok, err := vals.boolVal("P2PPortMapping"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "p2p", "port_mapping", b, def.P2P.PortMapping)
	}
	if vals.has("P2PSTUNServers") {
		stuns := splitCommaINI(vals.get("P2PSTUNServers"))
		if len(stuns) > 0 {
			setSubTOMLField(m, "p2p", "stun_servers", stuns, def.P2P.STUNServers)
		}
	}

	// [relay]
	if b, ok, err := vals.boolVal("RelayEnabled"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "relay", "enabled", b, def.Relay.Enabled)
	}
	if vals.has("RelayControlEndpoint") {
		if v := strings.TrimSpace(vals.get("RelayControlEndpoint")); v != "" {
			setSubTOMLField(m, "relay", "control_endpoint", v, def.Relay.ControlEndpoint)
		}
	}
	if vals.has("RelayControlAudience") {
		if v := strings.TrimSpace(vals.get("RelayControlAudience")); v != "" {
			setSubTOMLField(m, "relay", "control_audience", v, def.Relay.ControlAudience)
		}
	}
	if vals.has("RelayTransport") {
		if v := strings.TrimSpace(vals.get("RelayTransport")); v != "" {
			setSubTOMLField(m, "relay", "transport", v, def.Relay.Transport)
		}
	}

	// [perf]
	if b, ok, err := vals.boolVal("PerfEnabled"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "perf", "enabled", b, def.Perf.Enabled)
	}
	if b, ok, err := vals.boolVal("PerfFlightRecorder"); err != nil {
		return err
	} else if ok {
		setSubTOMLField(m, "perf", "flight_recorder", b, def.Perf.FlightRecorder)
	}
	for _, perfInt := range []struct {
		iniKey, tomlKey string
		defVal          int
	}{
		{"PerfSlowMS", "slow_ms", def.Perf.SlowMS},
		{"PerfSampleSeconds", "sample_seconds", def.Perf.SampleSeconds},
		{"PerfMaxBytesMB", "max_bytes_mb", def.Perf.MaxBytesMB},
		{"PerfRetentionDays", "retention_days", def.Perf.RetentionDays},
		{"PerfSpikeMS", "spike_ms", def.Perf.SpikeMS},
	} {
		if n, ok, err := vals.intVal(perfInt.iniKey); err != nil {
			return err
		} else if ok {
			setSubTOMLField(m, "perf", perfInt.tomlKey, n, perfInt.defVal)
		}
	}
	return nil
}
