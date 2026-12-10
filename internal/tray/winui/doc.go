// Package winui is the Windows UI layer of the WebMux tray: the native Win32
// notification area icon, modern Fluent popup menu, notifications, dialogs,
// clipboard, and settings/relay loops. The platform-independent menu model,
// Fluent palette, layout engine and icon resource selector build on all
// platforms so they are tested everywhere; Windows APIs live in *_windows.go
// (and windows-tagged) files, while host system administration operations live
// in internal/tray/traysys.
package winui
