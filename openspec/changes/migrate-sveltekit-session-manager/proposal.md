# Proposal

## Why

会话切换时曾出现侧栏选中目标、右侧所有缓存页却都隐藏的情况。#943 已为这一状态增加恢复逻辑，最初的触发顺序仍未确认，迁移需要从设计上保证有效会话路由始终有可见内容。

## What Changes

- 将浏览器导航迁到 SvelteKit 静态 SPA，沿用 Go 二进制、现有链接、鉴权流程、可选功能边界和 PWA 入口。
- 提取浏览器端 SessionManager，按主机和会话页锚点管理实例。侧栏、前台页面、后台资源等级从同一次路由提交得到一致结果。
- 分两步切换所有权。先在现有路由下验证会话管理，再让 SvelteKit 接管历史记录和页面组合。每个阶段只有一个生产导航入口。
- 为切换、历史恢复、主机变化和异步失败建立验收用例。加载期间提供反馈，失败时允许用户重试，正常命中缓存时继续复用实例。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `session-switch-cache` 增加会话路由与可见页面一致性要求，明确加载、失败、恢复和跨主机时的行为。详见[增量规格](specs/session-switch-cache/spec.md)。

## Impact

- 前端涉及 `App.svelte`、应用外壳、导航入口、会话缓存、终端与聊天页面、测试和架构检查。引入 SvelteKit 与静态适配器，保留 Svelte 5 和 pnpm。
- 构建涉及静态目录、资源压缩、构建标识和 Go 静态资源测试。REST、WebSocket、服务端 PTY 所有权及用户存储格式保持兼容。
- 实施时复核 US-D03、US-C18、US-Q05。本次仅提交[设计](design.md)和[实施清单](tasks.md)等规划材料，现有用户故事和产品行为保持不变。
