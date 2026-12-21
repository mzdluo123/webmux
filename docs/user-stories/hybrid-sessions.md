# 混合会话

## Q. 混合会话（聊天 ↔ 终端）

按使用目的分组，故事 ID 保持稳定，验收要点原文迁入子页。
Q 组以选择 `chat` 及其 `launch`、`files` 依赖为前提。工作树操作另需 `workspace`，代码浏览另需 `code`，快捷指令另需 `quick-commands`；缺少组合功能不影响核心终端。

- [模式与时间线](hybrid-sessions/mode-and-timeline.md)：US-Q01–US-Q07。
- [命令、生命周期与附件](hybrid-sessions/lifecycle-and-commands.md)：US-Q08–US-Q14、US-Q21。
- [编写、历史与交接](hybrid-sessions/composition-and-handoff.md)：US-Q15–US-Q17、US-Q19–US-Q20。

- [快速开始聊天](hybrid-sessions/quick-start.md)：US-Q18，工作树与首条消息编排。

依据：

- [输入卡片变形动画](../../web/src/hooks/shared/composer-morph.svelte.ts)、[抽屉入口动画](../../web/src/lib/components/ui/drawer/drawer-content.svelte)。

- [混合会话服务](../../internal/hybrid/)、[连接器检查](../../internal/hybrid/connector.go)、[agent 适配器核心](../../internal/agentprofile/)、[ACP 客户端](../../internal/acp/)
- [agent 注册表](../../internal/agentprofile/agents/agents.go)、[Codex 适配器](../../internal/agent/codex/codex.go)、[适配器契约测试](../../internal/agent/agenttest/agenttest.go)
- [Claude Code 适配器](../../internal/agent/claudecode/claudecode.go)、[Claude 注册记录](../../internal/agent/claudecode/registry.go)、[Antigravity CLI 适配器](../../internal/agent/agy/agy.go)
- [会话外壳与伴随进程](../../internal/session/lifecycle.go)、[进程事实](../../internal/session/process_facts.go)、[聊天接口](../../internal/featureapi/chat.go)、[聊天通道](../../internal/featurehub/chat.go)
- [上传接口](../../internal/featureapi/upload.go)、[上传测试](../../internal/api/upload_test.go)
- [启动配置](../../internal/launch/types.go)、[聊天视图](../../web/src/components/chat/)、[代码链接解析](../../web/src/domains/code/markdown-link.ts)、[代码工作区](../../web/src/components/code/CodeWorkspace.svelte)、[会话页](../../web/src/pages/Terminal.svelte)
- [会话引用](../../web/src/domains/sessions/session-reference.ts)、[侧栏会话菜单](../../web/src/components/shell/SidebarSessionMenu.svelte)、[引用解析用例](../../web/test/session-reference.test.ts)。
- [已归档记录](../../web/src/components/sessions/ArchivedSessions.svelte)、[归位规则](../../web/src/domains/sessions/archived.ts)、[安装提示](../../web/src/components/sessions/ConnectorInstallHint.svelte)、[原生附着](../../internal/attach/attach.go)
- [使用说明](../hybrid-sessions.md)、[协议](../protocol/http-hybrid.md)、[创建会话协议](../protocol/http-session-create.md)、[端到端测试](../../web/test/e2e/hybrid.spec.ts)。
- [会话卡片](../../web/src/components/sessions/SessionRow.svelte)、[会话页头部](../../web/src/components/terminal/TerminalHeader.svelte)、[品牌图标](../../web/src/components/settings/LaunchConfigIcon.svelte)、[图标一致性测试](../../internal/launch/presets_test.go)
- 快速开始：[集成任务输入框](../../web/src/components/sessions/QuickStartComposer.svelte)、[工作台首页](../../web/src/pages/WorkspaceSessionList.svelte)、[状态](../../web/src/hooks/sessions/quick-start.ts)、[核心创建编排](../../internal/sessioncreate/service.go)；
  [会话接口](../../internal/api/sessions.go)、[按视图输入](../../internal/hybrid/input.go)、[配置项清单](../../internal/hybrid/options.go)。
- [会话队列侧栏](../../web/src/components/shell/WorkbenchSidebarSessions.svelte)、[快速开始浏览器用例](../../web/test/browser/QuickStart.test.ts)、[外壳浏览器用例](../../web/test/browser/AppShell.test.ts)、[快速开始端到端用例](../../web/test/e2e/quick-start.spec.ts)。

- [手机会话选项面板](../../web/src/components/chat/ChatSessionOptions.svelte)、[模型可搜索列表](../../web/src/components/chat/ChatChoiceCommandList.svelte)、[共用输入卡片](../../web/src/components/chat/ComposerCard.svelte)；
- [增强聊天选择器和预览测试](../../web/test/browser/TernPicker.test.ts)、[聊天运行模式](../../internal/contract/session_runtime.go)、[界面事件校验](../../internal/session/surface_protocol_event.go)；
- [聊天浏览器用例](../../web/test/browser/ChatView.test.ts)、[布局验收](../../web/test/storybook/acp-chat.spec.ts)。

- [对话事务存储](../../internal/historyimport/)、[私有数据库生命周期](../../internal/historyimport/scope.go)。

- [持久历史接口](../protocol/http-conversation.md)、[历史路由](../../internal/featureapi/native.go)、[portable projection](../../internal/historyprojection/service.go)。

- [交接预览](../protocol/http-handoff.md)、[预算与选择](../../internal/handoff/)、[预览接口](../../internal/featureapi/handoff.go)。
- [图片选择与覆盖](../../internal/handoff/preview.go)、[冻结图片发送](../../internal/handoff/delivery.go)、[图片交接用例](../../internal/handoff/image_test.go)。
- [Prompt Cache 计时与投影](../../internal/hybrid/prompt_cache.go)、[远端缓存预警调度](../../internal/hostproxy/cache_alert.go)、[缓存倒计时控件](../../web/src/components/chat/PromptCacheControl.svelte)、[缓存徽标](../../web/src/components/sessions/PromptCacheBadge.svelte)。
