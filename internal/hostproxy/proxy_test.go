package hostproxy

import "testing"

func TestIsAllowedRemoteControlPath(t *testing.T) {
	allowed := []string{
		"/api/health",
		"/api/capabilities",
		"/api/config",
		"/api/settings",
		"/api/terminal/theme",
		"/api/native-history",
		"/api/uploads",
		"/api/agent-quotas",
		"/api/sessions",
		"/api/sessions/abcd1234",
		"/api/sessions/abcd1234/input",
		"/api/sessions/abcd1234/code/tree",
		"/api/sessions/abcd1234/chat/send",
		"/api/hybrid-sessions/abcd1234/rebuild",
		"/api/chat/search",
		"/api/handoff-previews/p1",
		"/api/handoff-operations/op1/cancel",
		"/api/repositories",
		"/api/repositories/r1/worktrees/w1/git/status",
		"/api/projects",
		"/api/projects/clone",
		"/api/fs/dirs",
		"/api/fs/mkdir",
		"/api/launch-configs",
		"/api/launch-configs/presets",
		"/api/agent-tools",
		"/api/agent-tools/check",
		"/api/forwards",
		"/api/forwards/3000",
		"/api/forwards/3000/preview",
		"/ws/sessions",
		"/ws/repositories",
		"/ws/settings",
		"/ws/s/abcd1234",
		"/ws/s/abcd1234/chat",
	}
	for _, subpath := range allowed {
		if !isAllowedRemoteControlPath(subpath) {
			t.Errorf("isAllowedRemoteControlPath(%q) = false, want true", subpath)
		}
	}

	denied := []string{
		"/",
		"/local/v1/status",
		"/mcp",
		"/hosts/wsl/api/health",
		"/api/auth",
		"/api/auth/status",
		"/api/auth/tokens",
		"/api/relay",
		"/api/relay/auth/session",
		"/api/relay/ice",
		"/api/push",
		"/api/push/subscriptions",
		"/api/hosts",
		"/api/hosts/extra",
		"/ws/hosts",
		"/api/tunnel",
		"/api/tunnel/settings",
		"/api/tunnel/enabled",
		"/api/tailscale",
		"/api/tailscale/settings",
		"/api/p2p",
		"/api/p2p/settings",
		"/api/p2p/signal",
		"/api/p2p/ping",
		"/api/voice",
		"/api/voice/settings",
		"/ws/voice",
		"/api/forwards/tickets",
		"/api/forwards/tickets/",
		"/api/forwards/tickets/extra",
		"/api/forwards//tickets",
		"/api/forwards/./tickets",
		"/api/forwards/3000/../tickets",
		"/api/perf/events",
		"/api/unknown",
		"/api/health/extra",
		"/api/settings/extra",
		"/api/terminal/theme/extra",
		"/ws/s/",
		"/ws/s/.",
		"/ws/s/..",
		"/ws/s//",
		"/ws/s/abcd1234/",
		"/ws/s/abcd1234/extra",
		"/ws/s/abcd1234/chat/extra",
		"/ws/unknown",
		"/api/sessions/../tunnel",
		"/api/sessions/../../api/auth/status",
	}
	for _, subpath := range denied {
		if isAllowedRemoteControlPath(subpath) {
			t.Errorf("isAllowedRemoteControlPath(%q) = true, want false", subpath)
		}
	}
}
