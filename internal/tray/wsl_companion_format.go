package tray

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

const maxHostDisplayNameRunes = 64

// CompanionListenAddr picks a non-colliding loopback listen address for the
// WSL companion when both Windows native and WSL default to the same port.
func CompanionListenAddr(primaryListen, configured string) string {
	if trimmed := strings.TrimSpace(configured); trimmed != "" {
		return trimmed
	}
	port := 7681
	if primaryListen != "" {
		if _, p, err := net.SplitHostPort(primaryListen); err == nil {
			if n, err := strconv.Atoi(p); err == nil && n > 0 && n < 65535 {
				port = n
			}
		} else if u, err := url.Parse(primaryListen); err == nil && u.Port() != "" {
			if n, err := strconv.Atoi(u.Port()); err == nil && n > 0 && n < 65535 {
				port = n
			}
		}
	}
	nextPort := port + 1
	if nextPort > 65535 {
		nextPort = 7682
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(nextPort))
}

// WSLHostDisplayName returns the user-facing host switcher label for WSL,
// bounded to the 64-rune host name limit enforced by config validation.
func WSLHostDisplayName(distro string) string {
	trimmed := strings.TrimSpace(distro)
	if trimmed == "" {
		return "WSL"
	}
	name := "WSL (" + trimmed + ")"
	runes := []rune(name)
	if len(runes) <= maxHostDisplayNameRunes {
		return name
	}
	return string(runes[:maxHostDisplayNameRunes-1]) + ")"
}

func chooseListenOverride(configured, primaryListen, wslListen string) string {
	if strings.TrimSpace(configured) != "" {
		return strings.TrimSpace(configured)
	}
	primaryPort := extractPort(primaryListen)
	if primaryPort == "" {
		primaryPort = "7681"
	}
	wslPort := extractPort(wslListen)
	if wslPort == "" || wslPort == primaryPort {
		return CompanionListenAddr(primaryListen, "")
	}
	return ""
}

func extractPort(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	if _, port, err := net.SplitHostPort(addr); err == nil {
		return port
	}
	if u, err := url.Parse(addr); err == nil {
		return u.Port()
	}
	return ""
}

// WSLCompanionLine formats a concise status line for the tray menu.
func WSLCompanionLine(s WSLCompanionSnapshot) string {
	label := WSLHostDisplayName(s.Distro)
	switch s.State {
	case CompanionRunning:
		if s.RestartPending {
			return label + "：运行中（已同步，重启主服务后生效）"
		}
		if s.Synced {
			return label + "：运行中（已自动聚合）"
		}
		return label + "：运行中"
	case CompanionStarting:
		return label + "：正在启动…"
	case CompanionStopped:
		return label + "：已停止"
	case CompanionNotInstalled:
		return label + "：未安装 webmux"
	case CompanionNoWSL:
		return "WSL：未检测到发行版（仅使用 Windows 原生）"
	case CompanionDisabled:
		return "WSL 协同：已关闭"
	case CompanionError:
		if s.Reason != "" {
			return label + "：异常（" + s.Reason + "）"
		}
		return label + "：异常"
	default:
		return "WSL：正在探测…"
	}
}
