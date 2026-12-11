//go:build windows

package winui

import (
	"fmt"

	"github.com/rainchan/webmux/internal/tray"
)

// tooltip is the tray hover text; it never contains the token.
func tooltip(snap tray.Snapshot) string {
	text := "WebMux · " + tray.StateLabel(snap)
	if tray.RunningState(snap.State) && snap.HasStatus && snap.Status.URLs.Local != "" {
		if !snap.Degraded {
			text += fmt.Sprintf(" · %d 个会话", snap.Sessions)
		}
		text += " · " + snap.Status.URLs.Local
	}
	return text
}

func iconFor(s tray.State) []byte {
	switch s {
	case tray.StateStarting, tray.StateStopping, tray.StateRestarting:
		return iconStarting
	case tray.StateRunning, tray.StateExternal:
		return iconRunning
	case tray.StateFailed, tray.StateUnreachable:
		return iconError
	}
	return iconStopped
}
