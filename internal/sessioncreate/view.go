package sessioncreate

import "github.com/rainchan/webmux/internal/contract"

func (s *Service) prepareView(in *Input, p *plan) error {
	var view contract.SessionView
	switch in.Side {
	case "":
	case "tui":
		view = contract.ViewTerminal
	case "acp":
		view = contract.ViewChat
		if !p.command.Chat {
			return invalid("聊天视图只适用于开启了聊天视图的启动配置")
		}
	default:
		return invalid("view 只能是 terminal 或 chat")
	}
	// A saved preference is not a request to activate a disabled contribution.
	// Explicit chat fields were rejected above; launch-only still runs its argv.
	if s.options.Chat == nil {
		p.command.Chat, p.command.TernChat = false, false
	}
	overrides := len(in.AgentConfig) > 0 || in.PermissionMode != ""
	p.mode = contract.InitialMode(view, p.command.TernChat)
	if contract.ChatMode(p.command.TernChat).UsesSurface() {
		if in.RequireACP {
			return invalid("增强聊天不能作为 ACP 移交目标")
		}
		if overrides {
			return invalid("增强聊天由 %s 管理模型与权限", p.command.Agent)
		}
	}
	if p.mode.View() == contract.ViewChat {
		in.Side = "acp"
	} else {
		in.Side = "tui"
	}
	if !p.mode.UsesACP() && overrides {
		return invalid("agentConfig 与 permissionMode 只适用于聊天视图")
	}
	if in.PermissionMode != "" && in.PermissionMode != "ask" && in.PermissionMode != "auto" {
		return invalid("permissionMode 只能是 ask 或 auto")
	}
	return nil
}
