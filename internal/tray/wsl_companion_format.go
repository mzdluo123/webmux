package tray

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rainchan/webmux/internal/contract"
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

func portsCollide(localURL, listen, primaryPort string) bool {
	if primaryPort == "" {
		return false
	}
	p := extractPort(localURL)
	if p == "" {
		p = extractPort(listen)
	}
	return p != "" && p == primaryPort
}

func portCollisionReason(primaryPort string, sessions *int) string {
	if sessions != nil && *sessions > 0 {
		return fmt.Sprintf("WSL WebMux 正在占用主服务端口 %s（%d 个会话）；请在托盘「运行后端」切换为 WSL，或停止/调整 WSL 端口后再使用 Windows 原生后端", primaryPort, *sessions)
	}
	return fmt.Sprintf("WSL WebMux 正在占用主服务端口 %s；请在托盘「运行后端」切换为 WSL，或停止/调整 WSL 端口后再使用 Windows 原生后端", primaryPort)
}

func retainedWSLReason(sessions *int) string {
	if sessions != nil && *sessions > 0 {
		return fmt.Sprintf("仍在运行（%d 个会话），未聚合；把运行后端切到 WSL 可继续使用", *sessions)
	}
	return "仍在运行，未聚合；把运行后端切到 WSL 可继续使用"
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
		if s.Reason != "" {
			return label + "：" + s.Reason
		}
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

func waitForWSLStopped(ctx context.Context, o WSLCompanionOptions) error {
	timeout := min(o.StartTimeout, 15*time.Second)
	deadline := time.Now().Add(timeout)
	for {
		status, err := o.WSL.Status(ctx)
		if err == nil && (status.State == contract.StateStopped || (!status.Record && !status.LocalAPI)) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("WSL WebMux 停止超时")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(o.PollInterval):
		}
	}
}

func waitForWSLRunning(ctx context.Context, o WSLCompanionOptions, proc Process) (contract.StatusV1, error) {
	deadline := time.Now().Add(o.StartTimeout)
	var exited <-chan struct{}
	if proc != nil {
		exited = proc.Done()
	}
	for {
		status, err := o.WSL.Status(ctx)
		if err == nil && status.State == contract.StateRunning && status.URLs.Local != "" {
			return status, nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return contract.StatusV1{}, fmt.Errorf("WSL WebMux 启动超时：%w", err)
			}
			return contract.StatusV1{}, errors.New("WSL WebMux 未在 30 秒内就绪")
		}
		select {
		case <-ctx.Done():
			return contract.StatusV1{}, ctx.Err()
		case <-exited:
			if status, statusErr := o.WSL.Status(ctx); statusErr == nil && status.State == contract.StateRunning && status.URLs.Local != "" {
				return status, nil
			}
			return contract.StatusV1{}, fmt.Errorf("WSL WebMux 启动进程提前退出（退出码 %d）", proc.ExitCode())
		case <-time.After(o.PollInterval):
		}
	}
}
