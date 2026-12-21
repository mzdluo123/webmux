package contract

// RuntimeMode identifies the process and input capabilities behind a logical
// session view. It is derived, never an additional field on the wire.
type RuntimeMode string

const (
	RuntimeTerminal RuntimeMode = "terminal"
	RuntimeACPChat  RuntimeMode = "acp-chat"
	RuntimeTernChat RuntimeMode = "tern-chat"
)

// ChatMode selects the implementation of a session's chat view, even while
// its terminal view is selected. It does not imply the view is available.
func ChatMode(ternChat bool) RuntimeMode {
	if ternChat {
		return RuntimeTernChat
	}
	return RuntimeACPChat
}

// InitialMode applies launch defaults only. An omitted view on recovery must
// instead retain the recorded mode.
func InitialMode(view SessionView, ternChat bool) RuntimeMode {
	if view == ViewChat || view == "" && ternChat {
		return ChatMode(ternChat)
	}
	return RuntimeTerminal
}

func (m RuntimeMode) View() SessionView {
	switch m {
	case RuntimeTerminal:
		return ViewTerminal
	case RuntimeACPChat, RuntimeTernChat:
		return ViewChat
	}
	return ""
}

func (m RuntimeMode) UsesPTY() bool     { return m == RuntimeTerminal || m == RuntimeTernChat }
func (m RuntimeMode) UsesACP() bool     { return m == RuntimeACPChat }
func (m RuntimeMode) UsesSurface() bool { return m == RuntimeTernChat }

// Mode reports the displayed mode, not a pending transition's destination.
func (s *SessionInfo) Mode() RuntimeMode {
	if s.View == ViewChat {
		return s.ChatMode()
	}
	return RuntimeTerminal
}

func (s *SessionInfo) ChatMode() RuntimeMode { return ChatMode(s.TernChat) }

func (s *SessionInfo) AcceptsACP() bool {
	return s.Transition == nil && s.Mode().UsesACP()
}
