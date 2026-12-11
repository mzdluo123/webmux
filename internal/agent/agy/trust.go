package agy

import (
	"path/filepath"

	"github.com/rainchan/webmux/internal/agentprofile/trustconfig"
)

// Trust describes folder trust without requiring runtime/ACP support.
var Trust = trustconfig.Policy{
	Name:  "agy",
	Match: func(base string) bool { return base == "agy" },
	Plan:  planTrust,
}

func planTrust(c trustconfig.Context, dir string) (trustconfig.Plan, error) {
	home, err := c.Home()
	return trustconfig.Plan{
		Path: filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"),
		Edit: func(data []byte) ([]byte, bool, error) {
			return trustconfig.EditPathList(data, "trustedWorkspaces", "", dir)
		},
	}, err
}
