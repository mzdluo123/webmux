package main

import (
	"log/slog"
	"net/http"

	"github.com/rainchan/webmux/internal/agentguide"
	"github.com/rainchan/webmux/internal/api"
	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/featureapi"
	"github.com/rainchan/webmux/internal/featurewire"
	"github.com/rainchan/webmux/internal/hub"
	"github.com/rainchan/webmux/internal/push"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/settings"
	"github.com/rainchan/webmux/internal/transport"
)

func (p *featureServices) bind(c config.Config, manager *session.Manager, preferences *settings.Service, public *transport.PublicOrigins, guide *agentguide.Instance, local string) api.Deps {
	projection := featurewire.Projection{Workspace: p.workspace, Chat: p.chat, Forward: p.forward}
	deps := api.Deps{Config: c, Manager: manager, Create: p.creation, Settings: preferences, Public: public,
		Capabilities:      func() contract.Capabilities { return p.capabilities(c) },
		ProjectSession:    projection.Session,
		SessionProjection: hub.Options{Project: projection.Session, Terminal: projection.Terminal, SubscribeForwards: projection.SubscribeForwards, Forwards: projection.Forwards},
	}
	if p.push != nil {
		deps.RevokePush = func(kind, id string) {
			if err := p.push.RevokeOwner(push.Owner{Kind: kind, ID: id}); err != nil {
				slog.Warn("push subscription cleanup failed", "owner_kind", kind)
			}
		}
	}
	if len(c.Features.Enabled) == 0 && c.Features.Enabled != nil {
		return deps
	}
	options := featureapi.Deps{
		Config: c, Manager: manager, Settings: preferences,
		Workspace: p.workspace, Code: p.code, Files: p.files, Artifacts: p.artifacts,
		Handoffs:      p.handoff,
		NativeHistory: p.nativeHistory, HistoryProjection: p.historyProjection,
		Push: p.push, Launch: p.launch, AgentTools: p.agentTools, AgentQuotas: p.agentQuotas, Hybrid: p.chat, Forward: p.forward,
		Voice: p.voice, Public: public, ProjectSession: projection.Session,
		Guide: guide, LocalURL: local, Resume: p.recovery,
	}
	// Do not put a typed nil in an optional interface: the controller treats an
	// absent port differently from an enabled module with an unavailable store.
	if p.voiceControl != nil {
		options.VoiceSettings = p.voiceControl
	}
	if p.p2pControl != nil {
		options.P2P = p.p2pControl
	}
	if p.tailscale != nil {
		options.Tailscale = p.tailscale
	}
	if p.tunnel != nil {
		options.Tunnel, options.TunnelSettings = p.tunnel.Status, p.tunnel
		deps.Tunnel = p.tunnel.Status
	}
	controllers := featureapi.Bind(options)
	deps.Sessions = controllers
	deps.Contributions = controllers.Contributions()
	deps.EnrichDetails = controllers.EnrichDetails
	deps.KeepSessionPin = controllers.KeepSessionPin
	deps.EnrichConfig = controllers.EnrichConfig
	deps.Renamed = controllers.Renamed
	return deps
}

func networkMCPContribution(handler http.Handler) transport.Contribution {
	authenticated := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(contract.WithMCPOwner(r.Context())))
	})
	return transport.Contribution{Owner: "mcp", Routes: []transport.Route{
		{Pattern: "POST /mcp", Exposure: transport.TCP, Handler: authenticated},
		{Pattern: "GET /mcp", Exposure: transport.TCP, Handler: authenticated},
		{Pattern: "DELETE /mcp", Exposure: transport.TCP, Handler: authenticated},
	}}
}
