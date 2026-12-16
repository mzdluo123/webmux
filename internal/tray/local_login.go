package tray

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/rainchan/webmux/internal/contract"
)

// LocalLoginURL reads a credential only for a known browser destination on
// the selected instance. Remote links and older servers keep manual login.
func LocalLoginURL(ctx context.Context, svc Service, status contract.StatusV1, target string) (string, string, error) {
	if !status.LocalAPI || !status.TokenConfigured || status.PID == nil || status.Auth != nil && status.Auth.State != contract.AuthAccessKey && status.Auth.State != contract.AuthLegacyToken {
		return target, "", nil
	}
	_, port, err := net.SplitHostPort(status.Listen)
	n, parseErr := strconv.ParseUint(port, 10, 16)
	origin := "http://localhost:" + port
	if err != nil || parseErr != nil || n == 0 || BrowserLocalURL(status.URLs.Local) != origin {
		return target, "", nil
	}
	switch target {
	case origin, origin + "/settings/tunnel", origin + "/settings/tailscale":
	default:
		return target, "", nil
	}
	token, err := svc.Token(ctx)
	if err != nil || token == "" {
		return target, "", errors.New("未能读取访问密钥，请手动登录")
	}
	live, err := svc.Status(ctx)
	if err != nil || !live.LocalAPI || live.PID == nil || *live.PID != *status.PID || live.StartedAt != status.StartedAt || live.Listen != status.Listen || live.URLs.Local != status.URLs.Local || !live.TokenConfigured {
		return target, "", errors.New("服务状态已变化，请重新打开 WebMux")
	}
	return target + "#token=" + strings.ReplaceAll(url.QueryEscape(token), "+", "%20"), token, nil
}
