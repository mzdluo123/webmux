package winui

import (
	"fmt"
	"slices"

	"github.com/rainchan/webmux/internal/tray"
)

func buildCopyLinkChildren(access bool, local string, snap tray.Snapshot, acts tray.Actions, remote []remoteLink, reported int, accessEntries []tray.AccessItem) []MenuItem {
	var children []MenuItem
	if access {
		children = append(children, MenuItem{
			ID:      "copy-local",
			Kind:    ItemAction,
			Title:   "本机链接",
			Detail:  shortLocalHost(local),
			Glyph:   GlyphLink,
			Enabled: true,
			Action:  ActionCopyLink,
			Arg:     local,
		})
	}
	if len(remote) > 0 && snap.HasStatus && exposed(snap.Status) {
		children = append(children, MenuItem{
			ID:         "remote-warn",
			Kind:       ItemInfo,
			Title:      exposedWarning,
			Glyph:      GlyphWarn,
			NoticeKind: NoticeWarn,
		})
	}
	if len(remote) > 0 {
		if len(children) > 0 {
			children = append(children, MenuItem{Kind: ItemSeparator})
		}
		for i, r := range remote {
			kind := "remote"
			if i >= reported {
				kind = "forward"
			}
			children = append(children, MenuItem{
				ID:      fmt.Sprintf("copy-%s-%d", kind, i),
				Kind:    ItemAction,
				Title:   r.Label,
				Glyph:   GlyphLink,
				Enabled: acts.Access,
				Action:  ActionCopyLink,
				Arg:     r.URL,
			})
		}
	}
	if len(accessEntries) > 0 {
		if len(children) > 0 {
			children = append(children, MenuItem{Kind: ItemSeparator})
		}
		for i, entry := range accessEntries {
			children = append(children, MenuItem{
				ID:      fmt.Sprintf("copy-access-%d", i),
				Kind:    ItemAction,
				Title:   entry.Label,
				Glyph:   GlyphGlobe,
				Enabled: true,
				Action:  ActionCopyLink,
				Arg:     entry.URL,
			})
		}
	}
	return children
}

func buildPublicAccessChildren(tunnel tray.TunnelItem, ts tray.TailscaleItem, push tray.PushItem, busy bool) []MenuItem {
	var children []MenuItem
	if tunnel.Show {
		children = append(children, MenuItem{
			ID:      "tunnel-toggle",
			Kind:    ItemToggle,
			Title:   "Cloudflare Tunnel",
			Glyph:   GlyphGlobe,
			Enabled: !busy,
			Checked: tunnel.Checked,
			Action:  ActionToggleTunnel,
		})
		if tunnel.Info != "" {
			children = append(children, MenuItem{
				ID:         "tunnel-info",
				Kind:       ItemInfo,
				Title:      tunnel.Info,
				Glyph:      GlyphInfo,
				NoticeKind: NoticeInfo,
			})
		}
		if tunnel.SettingsURL != "" {
			children = append(children, MenuItem{
				ID:      "tunnel-settings",
				Kind:    ItemAction,
				Title:   "Cloudflare 设置…",
				Glyph:   GlyphOpen,
				Enabled: true,
				Action:  ActionOpenTunnelSettings,
			})
		}
	}
	if ts.Show {
		if len(children) > 0 {
			children = append(children, MenuItem{Kind: ItemSeparator})
		}
		children = append(children, MenuItem{
			ID:      "tailscale-toggle",
			Kind:    ItemToggle,
			Title:   ts.Title,
			Glyph:   GlyphGlobe,
			Enabled: !busy,
			Checked: ts.Checked,
			Action:  ActionToggleTailscale,
		})
		if ts.Info != "" {
			children = append(children, MenuItem{
				ID:         "tailscale-info",
				Kind:       ItemInfo,
				Title:      ts.Info,
				Glyph:      GlyphInfo,
				NoticeKind: NoticeInfo,
			})
		}
		if ts.SettingsURL != "" {
			children = append(children, MenuItem{
				ID:      "tailscale-settings",
				Kind:    ItemAction,
				Title:   "Tailscale 设置…",
				Glyph:   GlyphOpen,
				Enabled: true,
				Action:  ActionOpenTailscaleSettings,
				Arg:     ts.SettingsURL,
			})
		}
	}
	if push.Show {
		if len(children) > 0 {
			children = append(children, MenuItem{Kind: ItemSeparator})
		}
		if push.Info != "" {
			children = append(children, MenuItem{
				ID:         "push-info",
				Kind:       ItemInfo,
				Title:      push.Info,
				Glyph:      GlyphInfo,
				NoticeKind: NoticeInfo,
			})
		}
		children = append(children, MenuItem{
			ID:      "push-guide",
			Kind:    ItemAction,
			Title:   "手机推送设置说明…",
			Glyph:   GlyphInfo,
			Enabled: true,
			Action:  ActionShowPushGuide,
			Arg:     push.Guide,
		})
	}
	return children
}

func buildEnvironmentChildren(snap tray.Snapshot, v view, busy bool) []MenuItem {
	children := []MenuItem{
		{Kind: ItemSection, Title: "运行后端"},
		{ID: "backend-auto", Kind: ItemRadio, Title: "自动（优先 Windows 原生）", Enabled: !busy, Checked: v.settings.Backend == "" || v.settings.Backend == tray.BackendAuto, Action: ActionSetBackend, Arg: string(tray.BackendAuto)},
		{ID: "backend-windows", Kind: ItemRadio, Title: "Windows 原生", Enabled: !busy && v.nativeAvail, Checked: v.settings.Backend == tray.BackendWindows, Action: ActionSetBackend, Arg: string(tray.BackendWindows)},
		{ID: "backend-wsl", Kind: ItemRadio, Title: "仅 WSL", Enabled: !busy, Checked: v.settings.Backend == tray.BackendWSL, Action: ActionSetBackend, Arg: string(tray.BackendWSL)},
	}

	if v.native {
		eff := v.settings.EffectiveWSLHost()
		children = append(children,
			MenuItem{Kind: ItemSeparator},
			MenuItem{Kind: ItemSection, Title: "WSL 协同主机"},
			MenuItem{ID: "wsl-host-info", Kind: ItemInfo, Title: tray.WSLCompanionLine(v.companion), Glyph: GlyphInfo, NoticeKind: NoticeInfo},
			MenuItem{ID: "wsl-host-auto", Kind: ItemRadio, Title: "自动发现并聚合", Enabled: !busy, Checked: eff == tray.WSLHostAuto, Action: ActionSetWSLHost, Arg: string(tray.WSLHostAuto)},
			MenuItem{ID: "wsl-host-on", Kind: ItemRadio, Title: "始终启动并聚合", Enabled: !busy, Checked: eff == tray.WSLHostOn, Action: ActionSetWSLHost, Arg: string(tray.WSLHostOn)},
			MenuItem{ID: "wsl-host-off", Kind: ItemRadio, Title: "关闭", Enabled: !busy, Checked: eff == tray.WSLHostOff, Action: ActionSetWSLHost, Arg: string(tray.WSLHostOff)},
		)
		if eff != tray.WSLHostOff && v.companion.State != tray.CompanionNoWSL {
			children = append(children, MenuItem{
				ID:      "wsl-host-sync",
				Kind:    ItemAction,
				Title:   "立即同步 / 启动 WSL",
				Glyph:   GlyphRefresh,
				Enabled: v.companion.State != tray.CompanionStarting,
				Action:  ActionSyncWSLCompanion,
			})
		}
		if v.companion.State == tray.CompanionNotInstalled && v.installSupported {
			children = append(children, MenuItem{
				ID:       "wsl-host-install",
				Kind:     ItemAction,
				Title:    "安装 WSL 中的 webmux",
				Glyph:    GlyphDownload,
				Enabled:  true,
				Emphasis: EmphasisAccent,
				Action:   ActionInstallWSLCompanion,
			})
		}
	}

	selectable := !v.noWSL && (!v.native || v.companion.State != tray.CompanionNoWSL) && !busy
	children = append(children,
		MenuItem{Kind: ItemSeparator},
		MenuItem{
			ID:       "distro",
			Kind:     ItemSubmenu,
			Title:    "WSL 发行版",
			Detail:   shortDistroLabel(v),
			Glyph:    GlyphServer,
			Enabled:  selectable,
			Children: buildDistroChildren(v),
		},
	)

	if !v.native {
		autoTitle := "自动"
		if current := autoCurrent(snap, v); current != "" {
			autoTitle = "自动（当前：" + current + "）"
		}
		systemdTitle, systemdOK := "systemd 用户服务", true
		if v.detected {
			if reason := v.detection.Reason(); reason != "" {
				systemdTitle += "（" + reason + "）"
				systemdOK = false
			}
		}
		children = append(children,
			MenuItem{Kind: ItemSeparator},
			MenuItem{Kind: ItemSection, Title: "启动方式"},
			MenuItem{ID: "mode-auto", Kind: ItemRadio, Title: autoTitle, Enabled: selectable, Checked: v.settings.Mode == tray.ModeAuto, Action: ActionSetMode, Arg: string(tray.ModeAuto)},
			MenuItem{ID: "mode-tray", Kind: ItemRadio, Title: "托盘托管", Enabled: selectable, Checked: v.settings.Mode == tray.ModeTray, Action: ActionSetMode, Arg: string(tray.ModeTray)},
			MenuItem{ID: "mode-systemd", Kind: ItemRadio, Title: systemdTitle, Enabled: selectable && systemdOK, Checked: v.settings.Mode == tray.ModeSystemd, Action: ActionSetMode, Arg: string(tray.ModeSystemd)},
		)
	}

	return children
}

func buildDistroChildren(v view) []MenuItem {
	defaultTitle := "系统默认"
	if name := defaultDistro(v.distros); name != "" {
		defaultTitle += "（" + name + "）"
	}
	children := []MenuItem{
		{ID: "distro-default", Kind: ItemRadio, Title: defaultTitle, Enabled: true, Checked: v.settings.Distro == "", Action: ActionSetDistro, Arg: ""},
	}
	names := make([]string, 0, len(v.distros)+1)
	for _, d := range v.distros {
		names = append(names, d.Name)
	}
	if v.settings.Distro != "" && !slices.Contains(names, v.settings.Distro) {
		names = append(names, v.settings.Distro)
	}
	for _, name := range names {
		children = append(children, MenuItem{
			ID:      "distro-" + name,
			Kind:    ItemRadio,
			Title:   name,
			Enabled: true,
			Checked: name == v.settings.Distro,
			Action:  ActionSetDistro,
			Arg:     name,
		})
	}
	return children
}

func buildPreferencesChildren(v view, channel tray.ChannelItem) []MenuItem {
	check := tray.CheckEntry(v.selfUpdate)
	return []MenuItem{
		{ID: "edit-settings", Kind: ItemAction, Title: "编辑托盘设置", Glyph: GlyphConfig, Enabled: !v.noWSL, Action: ActionEditSettings},
		{Kind: ItemSeparator},
		{Kind: ItemSection, Title: "托盘更新"},
		{ID: "auto-update", Kind: ItemToggle, Title: "自动更新", Glyph: GlyphUpdate, Enabled: true, Checked: v.settings.AutoUpdate, Action: ActionToggleAutoUpdate},
		{ID: "check-update", Kind: ItemAction, Title: check.Title, Glyph: GlyphRefresh, Enabled: check.Enabled, Action: ActionCheckUpdate},
		{Kind: ItemSeparator},
		{Kind: ItemSection, Title: channel.Title},
		{ID: "channel-stable", Kind: ItemRadio, Title: "正式版", Enabled: channel.Enabled, Checked: channel.Stable, Action: ActionSetChannel, Arg: "stable"},
		{ID: "channel-dev", Kind: ItemRadio, Title: "开发版", Enabled: channel.Enabled, Checked: channel.Dev, Action: ActionSetChannel, Arg: "dev"},
	}
}
