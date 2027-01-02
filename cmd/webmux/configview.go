package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"github.com/rainchan/webmux/internal/api"
	"github.com/rainchan/webmux/internal/auth"
	"github.com/rainchan/webmux/internal/client"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/launch"
	"github.com/rainchan/webmux/internal/p2psettings"
	"github.com/rainchan/webmux/internal/push"
	"github.com/rainchan/webmux/internal/relaysetting"
	"github.com/rainchan/webmux/internal/runtime"
	"github.com/rainchan/webmux/internal/settings"
	"github.com/rainchan/webmux/internal/statefile"
	"github.com/rainchan/webmux/internal/tailscalesettings"
	"github.com/rainchan/webmux/internal/tunnelsettings"
	"github.com/rainchan/webmux/internal/workspace"
)

func configuration(path string, c config.Config, view string, exists bool) contract.Configuration {
	fields := map[string]contract.ConfigField{}
	for key, value := range config.Fields(c) {
		fields[key] = contract.ConfigField{Value: value.Value, Source: value.Source}
	}
	return contract.Configuration{ConfigV1: contract.ConfigV1{V: contract.V, Path: path, Exists: exists, Listen: c.Listen, TokenConfigured: c.Token != "", DefaultCwd: c.DefaultCwd, StateDir: c.StateDir, AllowedOrigins: append([]string{}, c.AllowedOrigins...)}, View: view, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano), Fields: fields, Stores: []contract.StoreHealth{}}
}

func storeHealth(dir string, id statefile.ID, err error, live bool) contract.StoreHealth {
	description := statefile.Describe(id)
	health := contract.StoreHealth{ID: string(id), Path: filepath.Join(dir, description.Path), Status: "available", ObservedAt: time.Now().UTC().Format(time.RFC3339Nano), Lock: "not_checked"}
	if live {
		health.Lock = "held"
	}
	if err != nil {
		health.Status = "unavailable"
		var storageError *statefile.Error
		if errors.As(err, &storageError) {
			health.Status = string(storageError.Kind)
			health.Phase = string(storageError.Phase)
			if storageError.Kind == statefile.Locked {
				health.Lock = "locked"
			}
		}
		if live && health.Status != "commit_uncertain" {
			health.Lock = "unavailable"
		}
	}
	return health
}

// Store ownership is separate from business settings. Disabled owners are never
// inspected, including by offline diagnostics, and never look initialized.
func storeFeature(id statefile.ID) string {
	switch id {
	case statefile.Launch:
		return "launch"
	case statefile.ProjectClones, statefile.Projects, statefile.Repositories, statefile.GitOperations, statefile.GitTaskBaselines, statefile.GitWorkbenchState,
		statefile.GitShelf, statefile.GitChangelists:
		return "workspace"
	case statefile.Tunnel:
		return "cloudflare"
	case statefile.TailscaleSettings, statefile.TailscaleOwnership:
		return "tailscale"
	case statefile.VoiceSettings:
		return "voice"
	case statefile.P2PSettings:
		return "p2p"
	case statefile.Push:
		return "notifications"
	case statefile.Hybrid, statefile.AgentOptions:
		return "chat"
	default:
		return ""
	}
}

func disabledStore(c config.Config, id statefile.ID) (contract.StoreHealth, bool) {
	owner := storeFeature(id)
	if owner == "" || c.Features.Has(owner) {
		return contract.StoreHealth{}, false
	}
	health := storeHealth(c.StateDir, id, nil, false)
	health.Status, health.Lock = "disabled", "not_opened"
	return health, true
}

func webSources(view *contract.Configuration, tunnel, tailscale, p2pWeb bool) {
	for _, group := range []struct {
		web  bool
		keys []string
	}{{tunnel, []string{"tunnel.enabled", "tunnel.token", "tunnel.hostname"}}, {tailscale, []string{"tailscale.mode", "tailscale.port", "tailscale.provider"}}, {p2pWeb, []string{"p2p.enabled", "p2p.port_mapping", "p2p.stun_servers"}}} {
		if group.web {
			for _, key := range group.keys {
				field := view.Fields[key]
				field.Source = "web"
				view.Fields[key] = field
			}
		}
	}
}

func configuredView(path string, c config.Config) contract.Configuration {
	var tunnelWeb, tailscaleWeb, p2pWeb bool
	var tunnelError, tailscaleError, p2pError error
	relaySettings, relayWeb, relayError := relaysetting.Inspect(c.StateDir, c.Relay)
	c.Relay = relaySettings.Config
	if c.Features.Has("cloudflare") {
		c.Tunnel, tunnelWeb, tunnelError = tunnelsettings.Inspect(c.StateDir, c.Tunnel)
		if tunnelError != nil && !statefile.IsKind(tunnelError, statefile.Missing) {
			c.Tunnel.Enabled = false
		}
	}
	if c.Features.Has("tailscale") {
		c.Tailscale, tailscaleWeb, tailscaleError = tailscalesettings.Inspect(c.StateDir, c.Tailscale)
		if tailscaleError != nil && !statefile.IsKind(tailscaleError, statefile.Missing) {
			c.Tailscale.Mode = config.TailscaleOff
		}
	}
	if c.Features.Has("p2p") {
		c.P2P, p2pWeb, p2pError = p2psettings.Inspect(c.StateDir, c.P2P)
		if p2pError != nil && !statefile.IsKind(p2pError, statefile.Missing) {
			c.P2P.Enabled, c.P2P.PortMapping = false, false
		}
	}
	view := configuration(path, c, "configured", exists(path))
	webSources(&view, tunnelWeb, tailscaleWeb, p2pWeb)
	if relayWeb {
		for _, key := range []string{"relay.enabled", "relay.control_endpoint", "relay.control_audience", "relay.transport"} {
			field := view.Fields[key]
			field.Source = "web"
			view.Fields[key] = field
		}
	}
	if relayError != nil && !statefile.IsKind(relayError, statefile.Missing) {
		view.Fields["relay.enabled"] = contract.ConfigField{Value: false, Source: "safety"}
	}
	for _, description := range statefile.Catalog() {
		if health, disabled := disabledStore(c, description.ID); disabled {
			view.Stores = append(view.Stores, health)
			continue
		}
		var err error
		inspected := true
		switch description.ID {
		case statefile.Auth:
			_, err = auth.Inspect(c.StateDir)
		case statefile.Launch:
			err = launch.Inspect(c.StateDir)
		case statefile.ProjectClones:
			err = workspace.InspectProjectClones(c.StateDir)
		case statefile.Projects:
			err = workspace.InspectProjects(c.StateDir)
		case statefile.Repositories:
			err = workspace.Inspect(c.StateDir)
		case statefile.GitOperations:
			err = workspace.InspectGitOperations(c.StateDir)
		case statefile.GitTaskBaselines:
			err = workspace.InspectGitTaskBaselines(c.StateDir)
		case statefile.GitWorkbenchState:
			err = workspace.InspectGitWorkbenchState(c.StateDir)
		case statefile.GitShelf:
			err = workspace.InspectGitShelf(c.StateDir)
		case statefile.GitChangelists:
			err = workspace.InspectGitChangelists(c.StateDir)
		case statefile.Push:
			err = push.Inspect(c.StateDir)
		case statefile.Tunnel:
			err = tunnelError
		case statefile.TailscaleSettings:
			err = tailscaleError
		case statefile.P2PSettings:
			err = p2pError
		case statefile.Relay:
			err = relayError
		case statefile.TailscaleOwnership:
			_, err = statefile.ReadSnapshot[tailscaleState](c.StateDir, description.ID, validateOwnership)
		case statefile.Settings:
			_, err = settings.Inspect(c.StateDir)
		case statefile.Runtime:
			_, err = statefile.ReadRuntime[runtime.Record](runtime.Dir(c.StateDir), func(record runtime.Record) error {
				if record.PID <= 0 || record.Identity.Start == "" || record.Listen == "" {
					return errors.New("invalid runtime record")
				}
				return nil
			})
		default:
			inspected = false
		}
		health := storeHealth(c.StateDir, description.ID, err, false)
		if !inspected {
			health.Status = "not_checked"
		}
		view.Stores = append(view.Stores, health)
	}
	return view
}

func liveConfiguration(path string, explicit bool) (contract.Configuration, error) {
	target := client.Locate(path, explicit)
	if target.ConfigErr != nil {
		return contract.Configuration{}, fmt.Errorf("configuration unavailable: %s", path)
	}
	if target.Record == nil {
		return contract.Configuration{}, errors.New("live configuration unavailable: no verified running instance")
	}
	connection := target.LocalClient()
	defer connection.Close()
	ctx, cancel := context.WithTimeout(context.Background(), client.RequestTimeout)
	defer cancel()
	var view contract.Configuration
	if err := connection.Do(ctx, http.MethodGet, contract.PathConfiguration, nil, &view); err != nil {
		return view, err
	}
	if view.View != "effective" || view.Instance == nil || view.Instance.PID != target.Record.PID || view.Instance.Identity != target.Record.Identity.Start {
		return contract.Configuration{}, errors.New("live configuration instance changed; retry")
	}
	return view, nil
}

func effectiveView(c serverRun, record runtime.Record, deps api.Deps, features *featureServices) contract.Configuration {
	// Only adopted memory is observed: never reopen stores or read TOML here.
	var tunnelWeb, tailscaleWeb, p2pWeb bool
	tunnelEnabledSource := ""
	if features.tunnel != nil {
		features.tunnel.mu.Lock()
		c.Tunnel, tunnelWeb = features.tunnel.cfg, features.tunnel.web
		tunnelEnabledSource = features.tunnel.enabledSource
		features.tunnel.mu.Unlock()
	}
	if features.tailscale != nil {
		features.tailscale.mu.Lock()
		c.Tailscale, tailscaleWeb = features.tailscale.cfg, features.tailscale.web
		features.tailscale.mu.Unlock()
	}
	if features.p2pControl != nil {
		features.p2pControl.mu.Lock()
		c.P2P, p2pWeb = features.p2pControl.cfg, features.p2pControl.web
		features.p2pControl.mu.Unlock()
	}
	if deps.Relay != nil {
		if controller, ok := deps.Relay.Control.(*relayController); ok {
			controller.mu.Lock()
			c.Relay = controller.settings.Config
			controller.mu.Unlock()
		}
	}
	view := configuration(c.ConfigPath, c.Config, "effective", c.ConfigFound)
	webSources(&view, tunnelWeb, tailscaleWeb, p2pWeb)
	if deps.Relay != nil {
		state := deps.Relay.Control.Status()
		view.Fields["relay.enabled"] = contract.ConfigField{Value: state.Enabled, Source: state.ControlSource}
		view.Fields["relay.runtime"] = contract.ConfigField{Value: state, Source: "runtime"}
		for _, key := range []string{"relay.control_endpoint", "relay.control_audience", "relay.transport"} {
			field := view.Fields[key]
			field.Source = state.ControlSource
			view.Fields[key] = field
		}
	}
	if tunnelEnabledSource != "" {
		field := view.Fields["tunnel.enabled"]
		field.Source = tunnelEnabledSource
		view.Fields["tunnel.enabled"] = field
	}
	view.Listen = record.Listen
	field := view.Fields["listen"]
	field.Value = record.Listen
	view.Fields["listen"] = field
	view.Instance = &contract.ConfigInstance{PID: record.PID, Identity: record.Identity.Start, StartedAt: record.StartedAt.UTC().Format(time.RFC3339Nano)}
	for _, description := range statefile.Catalog() {
		if health, disabled := disabledStore(c.Config, description.ID); disabled {
			view.Stores = append(view.Stores, health)
			continue
		}
		var err error
		var tailscaleOwnership *statefile.Handle[tailscaleState]
		switch description.ID {
		case statefile.Auth:
			if deps.Auth != nil {
				err = deps.Auth.StorageError()
			}
		case statefile.Launch:
			err = features.launch.Unavailable()
		case statefile.ProjectClones:
			err = features.workspace.ProjectCloneStorageError()
		case statefile.Projects:
			err = features.workspace.ProjectStorageError()
		case statefile.Repositories:
			err = features.workspace.StorageError()
		case statefile.GitOperations:
			err = features.workspace.OperationsStorageError()
		case statefile.GitTaskBaselines:
			err = features.workspace.TaskBaselinesStorageError()
		case statefile.GitWorkbenchState:
			err = features.workspace.WorkbenchStateStorageError()
		case statefile.GitShelf:
			err = features.workspace.ShelvesStorageError()
		case statefile.GitChangelists:
			err = features.workspace.ChangelistsStorageError()
		case statefile.Push:
			if features.push != nil {
				err = features.push.Unavailable()
			}
		case statefile.Tunnel:
			err = features.tunnelStore.Unavailable()
		case statefile.TailscaleSettings:
			err = features.tailscaleStore.Unavailable()
		case statefile.P2PSettings:
			err = features.p2pStore.Unavailable()
		case statefile.Relay:
			if deps.Relay != nil && !deps.Relay.Control.Status().StorageAvailable {
				err = relaysetting.ErrUnavailable
			}
		case statefile.VoiceSettings:
			err = features.voiceStore.Unavailable()
		case statefile.Hybrid, statefile.AgentOptions:
			err = features.chat.Unavailable()
		case statefile.Settings:
			_, err = deps.Settings.Snapshot()
		case statefile.TailscaleOwnership:
			features.tailscale.mu.Lock()
			err, tailscaleOwnership = features.tailscale.storageErr, features.tailscale.ownership
			features.tailscale.mu.Unlock()
			if err == nil && tailscaleOwnership != nil {
				err = tailscaleOwnership.Err()
			}
		}
		health := storeHealth(c.StateDir, description.ID, err, true)
		if description.ID == statefile.Push && features.push == nil {
			health.Status, health.Lock = "disabled", "not_opened"
		}
		if description.ID == statefile.TailscaleOwnership && tailscaleOwnership == nil {
			if err == nil {
				health.Status = "not_opened"
			}
			health.Lock = "not_opened"
		}
		view.Stores = append(view.Stores, health)
	}
	return view
}
