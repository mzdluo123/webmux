package contract

import "testing"

func TestSessionRuntimeCapabilities(t *testing.T) {
	for _, tc := range []struct {
		name              string
		view              SessionView
		tern              bool
		pty, acp, surface bool
	}{
		{"terminal", ViewTerminal, false, true, false, false},
		{"ordinary chat", ViewChat, false, false, true, false},
		{"enhanced terminal", ViewTerminal, true, true, false, false},
		{"enhanced chat", ViewChat, true, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := SessionInfo{View: tc.view, TernChat: tc.tern}
			mode := s.Mode()
			if mode.View() != tc.view || mode.UsesPTY() != tc.pty || mode.UsesSurface() != tc.surface || s.AcceptsACP() != tc.acp {
				t.Fatalf("%s: view=%s pty=%t surface=%t acceptsACP=%t", mode, mode.View(), mode.UsesPTY(), mode.UsesSurface(), s.AcceptsACP())
			}
			destination := ViewTerminal
			if tc.view == ViewTerminal {
				destination = ViewChat
			}
			s.Transition = &SessionTransition{To: destination, Phase: PhaseStarting}
			if s.AcceptsACP() || s.Mode() != mode || s.ChatMode().UsesACP() == tc.tern {
				t.Fatal("transition admitted a command or changed the source or configured chat mode")
			}
		})
	}
}
