package winui

import (
	"github.com/rainchan/webmux/internal/tray"
)

// MenuStatusKind maps the tray state to a Fluent status accent color.
type MenuStatusKind int

const (
	StatusStopped MenuStatusKind = iota
	StatusStarting
	StatusRunning
	StatusError
)

// MenuNoticeKind styles an inline status or warning banner.
type MenuNoticeKind int

const (
	NoticeInfo MenuNoticeKind = iota
	NoticeWarn
	NoticeError
)

// MenuNotice is a callout line rendered inside the root header or submenu.
type MenuNotice struct {
	Kind MenuNoticeKind
	Text string
}

// MenuHeader is the top status summary card of the root popup menu.
type MenuHeader struct {
	Kind     MenuStatusKind
	Title    string
	Subtitle string
	Notices  []MenuNotice
}

// MenuItemKind identifies how a row in the modern popup menu is laid out and painted.
type MenuItemKind int

const (
	ItemAction MenuItemKind = iota
	ItemToggle
	ItemRadio
	ItemSubmenu
	ItemServiceBar
	ItemSection
	ItemInfo
	ItemSeparator
)

// MenuEmphasis gives an action row subtle visual hierarchy.
type MenuEmphasis int

const (
	EmphasisNormal MenuEmphasis = iota
	EmphasisPrimary
	EmphasisAccent
	EmphasisDanger
)

// MenuGlyph identifies a crisp geometric vector icon drawn with GDI+.
type MenuGlyph int

const (
	GlyphNone MenuGlyph = iota
	GlyphOpen
	GlyphLink
	GlyphKey
	GlyphGlobe
	GlyphLAN
	GlyphShield
	GlyphPlay
	GlyphStop
	GlyphRefresh
	GlyphDownload
	GlyphLog
	GlyphConfig
	GlyphServer
	GlyphSettings
	GlyphAutostart
	GlyphUpdate
	GlyphExit
	GlyphInfo
	GlyphWarn
)

// MenuActionID identifies a user action triggered from the menu.
type MenuActionID int

const (
	ActionNone MenuActionID = iota
	ActionOpenLocal
	ActionCopyLink
	ActionCopyToken
	ActionToggleTunnel
	ActionOpenTunnelSettings
	ActionToggleTailscale
	ActionOpenTailscaleSettings
	ActionShowPushGuide
	ActionToggleLAN
	ActionLANFirewall
	ActionStart
	ActionStop
	ActionRestart
	ActionInstallWSL
	ActionUpdateTray
	ActionOpenServiceLog
	ActionOpenTrayLog
	ActionOpenConfig
	ActionInitConfig
	ActionSetBackend
	ActionSetWSLHost
	ActionSyncWSLCompanion
	ActionInstallWSLCompanion
	ActionSetDistro
	ActionSetMode
	ActionEditSettings
	ActionToggleAutostart
	ActionToggleAutoUpdate
	ActionSetChannel
	ActionCheckUpdate
	ActionQuit
)

// MenuButton is one clickable button in a segmented ItemServiceBar row.
type MenuButton struct {
	Label   string
	Glyph   MenuGlyph
	Enabled bool
	Action  MenuActionID
}

// MenuItem is a single declarative entry in a popup menu or submenu.
type MenuItem struct {
	ID         string // stable identity for preserving open submenus across live refreshes
	Kind       MenuItemKind
	Title      string
	Detail     string
	Glyph      MenuGlyph
	Enabled    bool
	Checked    bool
	Emphasis   MenuEmphasis
	NoticeKind MenuNoticeKind
	Action     MenuActionID
	Arg        string
	Buttons    []MenuButton
	Children   []MenuItem
}

// MenuModel is the complete declarative tree for the modern Windows tray menu.
type MenuModel struct {
	Header      MenuHeader
	Items       []MenuItem
	UpdateEntry tray.UpdateItem
}

// Focusable reports whether keyboard/hover navigation can focus this item.
func (it MenuItem) Focusable() bool {
	switch it.Kind {
	case ItemSeparator, ItemSection, ItemInfo:
		return false
	case ItemServiceBar:
		for _, btn := range it.Buttons {
			if btn.Enabled {
				return true
			}
		}
		return false
	default:
		return it.Enabled
	}
}

// statusKindFor maps tray.State to MenuStatusKind.
func statusKindFor(s tray.State) MenuStatusKind {
	switch s {
	case tray.StateStarting, tray.StateStopping, tray.StateRestarting:
		return StatusStarting
	case tray.StateRunning, tray.StateExternal:
		return StatusRunning
	case tray.StateFailed, tray.StateUnreachable:
		return StatusError
	default:
		return StatusStopped
	}
}
