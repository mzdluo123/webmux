package api

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/rainchan/webmux/internal/config"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/hostproxy"
	"github.com/rainchan/webmux/internal/hub"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/wsl"
)

func (s *Server) hostsSnapshot() contract.HostListResponse {
	if s.Hosts != nil {
		return s.Hosts.List()
	}
	name, _ := os.Hostname()
	name = strings.TrimSpace(name)
	platform := runtime.GOOS
	if platform == "linux" && wsl.Detected() {
		platform = "wsl"
	}
	distro := ""
	if platform == "linux" || platform == "wsl" {
		distro = wsl.Distro()
	}
	if name == "" {
		name = platform
	}
	sessions := s.Manager.List()
	attention := 0
	for _, item := range sessions {
		if item.Status != session.StatusExited && (item.Attention != nil || item.Status == session.StatusWaiting) {
			attention++
		}
	}
	caps := s.capabilitySnapshot()
	featureIDs := make([]string, 0, len(caps.Features))
	for _, f := range caps.Features {
		if f.Enabled && (f.Status == "" || f.Status == "ready") && f.ID != "" {
			featureIDs = append(featureIDs, f.ID)
		}
	}
	slices.Sort(featureIDs)
	featureIDs = slices.Compact(featureIDs)
	return contract.HostListResponse{
		LocalID: config.LocalHostID,
		Hosts: []contract.HostSummary{{
			ID:             config.LocalHostID,
			Name:           name,
			Platform:       platform,
			Distro:         distro,
			BaseURL:        "",
			Local:          true,
			Online:         true,
			SessionCount:   len(sessions),
			AttentionCount: attention,
			Capabilities:   featureIDs,
		}},
	}
}

func (s *Server) serveHostsStream(ctx context.Context, conn hub.MessageConn) {
	if s.Hosts != nil {
		s.Hosts.ServeStream(ctx, conn)
		return
	}
	defer func() { _ = conn.CloseNow() }()
	reader := conn.CloseRead(ctx)
	snapshot := s.hostsSnapshot()
	data, err := json.Marshal(contract.HostStreamEvent{Type: "snapshot", Hosts: snapshot.Hosts})
	if err != nil || hub.Write(ctx, conn, hub.MessageText, data) != nil {
		return
	}
	<-reader.Done()
}

func isWebSocketPath(path string) bool {
	if strings.HasPrefix(path, "/ws/") {
		return true
	}
	_, subpath, ok := hostproxy.ParseHostPrefix(path)
	return ok && strings.HasPrefix(subpath, "/ws/")
}
