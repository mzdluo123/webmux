package hostproxy

import (
	"runtime"
	"strings"

	"github.com/rainchan/webmux/internal/attentionkind"
	"github.com/rainchan/webmux/internal/contract"
	"github.com/rainchan/webmux/internal/push"
	"github.com/rainchan/webmux/internal/session"
	"github.com/rainchan/webmux/internal/wsl"
)

func detectLocalPlatform(explicit string) string {
	if p := strings.ToLower(strings.TrimSpace(explicit)); p != "" {
		return p
	}
	if runtime.GOOS == "linux" && wsl.Detected() {
		return "wsl"
	}
	return runtime.GOOS
}

func defaultPlatformName(platform string) string {
	switch platform {
	case "windows":
		return "Windows"
	case "wsl":
		return "WSL"
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	default:
		return "Local"
	}
}

// ParseHostPrefix splits /hosts/{hostId}{subpath}. It returns ok=false when
// path is not under /hosts/{validHostId}.
func ParseHostPrefix(path string) (hostID, subpath string, ok bool) {
	rest, found := strings.CutPrefix(path, "/hosts/")
	if !found || rest == "" {
		return "", "", false
	}
	hostID, tail, hasSlash := strings.Cut(rest, "/")
	if !contract.ValidHostID(hostID) {
		return "", "", false
	}
	if !hasSlash {
		return hostID, "/", true
	}
	return hostID, "/" + tail, true
}

// IsControlRoute reports whether path targets a proxied remote API or WebSocket
// route (/hosts/{id}/api/* or /hosts/{id}/ws/*) that requires primary auth.
func IsControlRoute(path string) bool {
	_, subpath, ok := ParseHostPrefix(path)
	if !ok {
		return false
	}
	return strings.HasPrefix(subpath, "/api/") || strings.HasPrefix(subpath, "/ws/")
}

// IsForwardRoute reports whether path targets a proxied remote port forward
// route (/hosts/{id}/forward or /hosts/{id}/forward/*).
func IsForwardRoute(path string) bool {
	_, subpath, ok := ParseHostPrefix(path)
	if !ok {
		return false
	}
	return subpath == "/forward" || strings.HasPrefix(subpath, "/forward/")
}

// IsForwardAuthPost reports whether path is /hosts/{id}/forward/_auth.
func IsForwardAuthPost(path string) bool {
	_, subpath, ok := ParseHostPrefix(path)
	return ok && subpath == "/forward/_auth"
}

func remoteAttentionAlert(hostID, hostName string, info contract.SessionInfo) push.Alert {
	return push.Alert{
		HostID:    hostID,
		HostName:  hostName,
		SessionID: info.ID,
		Kind:      attentionkind.Kind(info.Attention.Kind),
		Source:    session.AttentionSource(info.Attention.Source),
		Since:     info.Attention.Since,
		Title:     info.Title,
		Message:   info.Attention.Message,
	}
}
