package hybrid

import "github.com/rainchan/webmux/internal/contract"

// Switch and resume requests use the historical side vocabulary for views:
// requesting "acp" selects chat, not necessarily an ACP process.
func targetMode(side Side, chat contract.RuntimeMode) contract.RuntimeMode {
	if side == SideACP {
		return chat
	}
	return contract.RuntimeTerminal
}

func viewSide(mode contract.RuntimeMode) Side {
	if mode.View() == contract.ViewChat {
		return SideACP
	}
	return SideTUI
}

// Chat snapshots and persisted sides describe process ownership, unlike
// switch results and markers. No process accepts commands during a transfer.
func processSide(mode contract.RuntimeMode) Side {
	switch {
	case mode.UsesPTY():
		return SideTUI
	case mode.UsesACP():
		return SideACP
	default:
		return SideSwitching
	}
}

// Mode decodes a previously validated record without applying launch defaults.
func (r *Record) Mode() contract.RuntimeMode {
	if r.TernActive {
		return contract.RuntimeTernChat
	}
	return targetMode(r.Side, contract.RuntimeACPChat)
}

func (r *Record) setMode(mode contract.RuntimeMode) {
	r.Side, r.TernActive = processSide(mode), mode.UsesSurface()
}

// A switch exists during eligibility checks too. Only expose a transition
// once the current runtime has stopped accepting commands.
func (a *actor) modes() (current, destination contract.RuntimeMode) {
	if a.mode == "" && a.switching != nil {
		return a.switching.from, a.switching.to
	}
	return a.mode, ""
}
