package winui

import (
	"fmt"
	"strings"

	"github.com/rainchan/webmux/internal/tray"
)

// buildMenuModel constructs the declarative modern Fluent menu tree from the
// current supervisor snapshot and UI view state.
func buildMenuModel(snap tray.Snapshot, v view) MenuModel {
	acts := snap.Actions()
	if v.noWSL {
		acts = tray.Actions{}
	}
	status := snap.Status
	local := ""
	if snap.HasStatus {
		local = status.URLs.Local
	}
	busy := snap.State == tray.StateStarting || snap.State == tray.StateStopping

	header := buildMenuHeader(snap, v)
	items := make([]MenuItem, 0, 18)

	// Compact segmented service control bar directly under the status header.
	items = append(items, MenuItem{
		ID:   "service-bar",
		Kind: ItemServiceBar,
		Buttons: []MenuButton{
			{Label: "启动", Glyph: GlyphPlay, Enabled: acts.Start, Action: ActionStart},
			{Label: "停止", Glyph: GlyphStop, Enabled: acts.Stop, Action: ActionStop},
			{Label: "重启", Glyph: GlyphRefresh, Enabled: acts.Restart, Action: ActionRestart},
		},
	})

	if install := tray.InstallEntry(snap, v.installSupported); install.Show && !v.noWSL && !v.native {
		items = append(items, MenuItem{
			ID:       "install-wsl",
			Kind:     ItemAction,
			Title:    install.Title,
			Glyph:    GlyphDownload,
			Enabled:  install.Enabled,
			Emphasis: EmphasisAccent,
			Action:   ActionInstallWSL,
		})
	}

	updateEntry := tray.UpdateEntry(snap, v.selfUpdate)
	if updateEntry.Show {
		items = append(items, MenuItem{
			ID:       "update-tray",
			Kind:     ItemAction,
			Title:    updateEntry.Title,
			Glyph:    GlyphUpdate,
			Enabled:  updateEntry.Enabled,
			Emphasis: EmphasisAccent,
			Action:   ActionUpdateTray,
		})
	}

	items = append(items, MenuItem{Kind: ItemSeparator})

	// Access group.
	access := acts.Access && local != ""
	items = append(items, MenuItem{
		ID:       "open-local",
		Kind:     ItemAction,
		Title:    "打开 WebMux",
		Detail:   shortLocalHost(tray.BrowserLocalURL(local)),
		Glyph:    GlyphOpen,
		Enabled:  access,
		Emphasis: EmphasisPrimary,
		Action:   ActionOpenLocal,
	})

	remote, reported := remoteLinks(snap, v)
	var accessEntries []tray.AccessItem
	if !v.noWSL {
		accessEntries = tray.AccessEntries(snap)
	}
	if copyChildren := buildCopyLinkChildren(access, local, snap, acts, remote, reported, accessEntries); len(copyChildren) > 0 {
		count := len(remote) + len(accessEntries)
		if access {
			count++
		}
		items = append(items, MenuItem{
			ID:       "copy-links",
			Kind:     ItemSubmenu,
			Title:    "复制链接",
			Detail:   fmt.Sprintf("%d 项", count),
			Glyph:    GlyphLink,
			Enabled:  true,
			Children: copyChildren,
		})
	}

	if snap.HasStatus && status.TokenConfigured {
		items = append(items, MenuItem{
			ID:      "copy-token",
			Kind:    ItemAction,
			Title:   "复制 Token",
			Glyph:   GlyphKey,
			Enabled: acts.Access,
			Action:  ActionCopyToken,
		})
	}

	tunnel := tray.TunnelEntry(snap)
	ts := tray.TailscaleEntry(snap)
	push := tray.PushEntry(snap)
	if (tunnel.Show || ts.Show || push.Show) && !v.noWSL {
		items = append(items, MenuItem{
			ID:       "public-access",
			Kind:     ItemSubmenu,
			Title:    "公网访问",
			Detail:   publicAccessSummary(tunnel, ts),
			Glyph:    GlyphGlobe,
			Enabled:  true,
			Children: buildPublicAccessChildren(tunnel, ts, push, busy),
		})
	}

	lanCanToggle := !v.noWSL && !busy && snap.HasStatus && !snap.Degraded && snap.Blocker == ""
	items = append(items, MenuItem{
		ID:      "lan-access",
		Kind:    ItemToggle,
		Title:   "允许局域网访问",
		Glyph:   GlyphLAN,
		Enabled: lanCanToggle,
		Checked: snap.LANEnabled(),
		Action:  ActionToggleLAN,
	})

	lanFirewall := tray.LANFirewallEntry(snap, v.plan, v.firewall)
	if lanFirewall.Show && !v.noWSL {
		if lanFirewall.Info != "" {
			items = append(items, MenuItem{
				ID:         "lan-firewall-info",
				Kind:       ItemInfo,
				Title:      lanFirewall.Info,
				Glyph:      GlyphWarn,
				NoticeKind: NoticeWarn,
			})
		}
		items = append(items, MenuItem{
			ID:       "lan-firewall-action",
			Kind:     ItemAction,
			Title:    lanFirewall.ActionTitle,
			Glyph:    GlyphShield,
			Enabled:  !busy,
			Emphasis: EmphasisAccent,
			Action:   ActionLANFirewall,
		})
	}

	items = append(items, MenuItem{Kind: ItemSeparator})

	// Maintenance & environment group.
	serviceLog := !v.noWSL && (v.native && snap.HasStatus && status.LogFile != "" || !v.native && (systemdMode(snap, v) || (snap.HasStatus && strings.HasPrefix(status.LogFile, "/"))))
	items = append(items, MenuItem{
		ID:      "logs",
		Kind:    ItemSubmenu,
		Title:   "打开日志",
		Glyph:   GlyphLog,
		Enabled: true,
		Children: []MenuItem{
			{ID: "log-service", Kind: ItemAction, Title: "打开 WebMux 日志", Glyph: GlyphLog, Enabled: serviceLog, Action: ActionOpenServiceLog},
			{ID: "log-tray", Kind: ItemAction, Title: "打开托盘日志", Glyph: GlyphLog, Enabled: true, Action: ActionOpenTrayLog},
		},
	})

	switch {
	case snap.HasStatus && !snap.Degraded && !status.Config.Exists:
		items = append(items, MenuItem{
			ID:       "init-config",
			Kind:     ItemAction,
			Title:    "初始化配置（生成 Token）",
			Glyph:    GlyphConfig,
			Enabled:  !v.noWSL,
			Emphasis: EmphasisAccent,
			Action:   ActionInitConfig,
		})
	default:
		configAvail := !v.noWSL && snap.HasStatus && ((v.native && status.Config.Path != "") || (!v.native && strings.HasPrefix(status.Config.Path, "/")))
		items = append(items, MenuItem{
			ID:      "open-config",
			Kind:    ItemAction,
			Title:   "打开 WebMux 配置文件",
			Glyph:   GlyphConfig,
			Enabled: configAvail,
			Action:  ActionOpenConfig,
		})
	}

	envDetail := shortDistroLabel(v)
	if v.native {
		envDetail = "Windows 原生"
	}
	items = append(items, MenuItem{
		ID:       "environment",
		Kind:     ItemSubmenu,
		Title:    "运行环境",
		Detail:   envDetail,
		Glyph:    GlyphServer,
		Enabled:  !busy,
		Children: buildEnvironmentChildren(snap, v, busy),
	})

	channel := tray.ChannelEntry(v.selfUpdate)
	prefDetail := "正式版"
	if channel.Dev {
		prefDetail = "开发版"
	}
	items = append(items, MenuItem{
		ID:       "preferences",
		Kind:     ItemSubmenu,
		Title:    "托盘与更新",
		Detail:   prefDetail,
		Glyph:    GlyphSettings,
		Enabled:  true,
		Children: buildPreferencesChildren(v, channel),
	})

	items = append(items, MenuItem{
		ID:      "autostart",
		Kind:    ItemToggle,
		Title:   "登录时自动启动",
		Glyph:   GlyphAutostart,
		Enabled: !v.noWSL,
		Checked: v.autostart,
		Action:  ActionToggleAutostart,
	})

	items = append(items, MenuItem{Kind: ItemSeparator})
	items = append(items, MenuItem{
		ID:       "quit",
		Kind:     ItemAction,
		Title:    "退出",
		Glyph:    GlyphExit,
		Enabled:  true,
		Emphasis: EmphasisDanger,
		Action:   ActionQuit,
	})

	return MenuModel{
		Header:      header,
		Items:       items,
		UpdateEntry: updateEntry,
	}
}

func buildMenuHeader(snap tray.Snapshot, v view) MenuHeader {
	// The header card already renders a colored status indicator dot, so drop
	// the legacy "状态：" prefix to keep version and session counts untruncated.
	title := strings.TrimPrefix(tray.StatusLine(snap), "状态：")
	header := MenuHeader{
		Kind:  statusKindFor(snap.State),
		Title: title,
	}
	if v.native {
		header.Subtitle = "Windows 原生 · " + tray.WSLCompanionLine(v.companion)
	} else {
		header.Subtitle = "发行版：" + distroLabel(v) + " · " + modeLabel(snap, v)
	}

	hint := snap.Reason
	for _, version := range []string{tray.VersionHint(snap), tray.ChannelHint(snap, v.selfUpdate)} {
		if version == "" {
			continue
		}
		if hint != "" {
			hint += "；"
		}
		hint += version
	}
	if hint != "" {
		kind := NoticeWarn
		if header.Kind == StatusError {
			kind = NoticeError
		}
		header.Notices = append(header.Notices, MenuNotice{Kind: kind, Text: hint})
	}
	if v.settingsWarn != "" {
		header.Notices = append(header.Notices, MenuNotice{Kind: NoticeWarn, Text: v.settingsWarn})
	}
	if updateStatus := v.selfUpdate.Status; updateStatus != "" {
		kind := NoticeInfo
		if strings.Contains(updateStatus, "失败") {
			kind = NoticeError
		}
		header.Notices = append(header.Notices, MenuNotice{Kind: kind, Text: updateStatus})
	}
	return header
}

func shortLocalHost(localURL string) string {
	s := strings.TrimPrefix(localURL, "http://")
	s = strings.TrimPrefix(s, "https://")
	return strings.TrimSuffix(s, "/")
}

func publicAccessSummary(tunnel tray.TunnelItem, ts tray.TailscaleItem) string {
	switch {
	case tunnel.Checked && ts.Checked:
		return "2 项已开启"
	case tunnel.Checked:
		return "Cloudflare"
	case ts.Checked:
		return "Tailscale"
	default:
		return "未开启"
	}
}
