# Proposal

## Why

WebMux 已提供宿主机负载/内存观测（`internal/hoststat`）和单会话上下文圆环（`UsageRing`），但在并行运行多个 Claude Code、Codex CLI、Antigravity CLI 会话时，用户仍缺少两项高频运营视角：

1. **Prompt Cache 即将失效预警**：以 Claude 为代表的模型默认 5 分钟上下文缓存过期后，再次发送消息会触发全量缓存重建，带来成倍 Token 费用与响应延迟。用户短时离开屏幕时，缺少倒计时可见性与到期前推送提醒。
2. **各家 Agent 套餐配额与消耗观测**：并行开启多个 Agent 时，需要在一屏内同时看到宿主机资源余量与各家 Agent 的账号配额、重置倒计时或滚动时间窗消耗，减少在多个 CLI 间来回查询的成本。

## What Changes

- **Prompt Cache 倒计时与会话级到期提醒**：
  - 在 `internal/agentprofile` 扩展可选的缓存 TTL 声明接口，按 Agent 与当前模型提供默认 Prompt Cache TTL（例如 Claude Code 默认 5 分钟，含空/默认模型；无固定缓存窗口的 Agent 声明为空）。
  - 在 `internal/hybrid` 的会话 actor 中基于最近一次正常结束回合的 `Turn.EndedAt` 计算缓存过期时间戳，维护会话级持久提醒订阅开关（内存生命周期随活跃会话存在，跨 TUI/聊天端保留），并通过 `hybrid.Metadata`（`/ws/sessions`）与 `ChatState`（`/ws/s/{id}/chat` 的 `snapshot` 与 `state` 帧）实时投影。
  - 订阅开启时，每轮聊天端正常回合结束自动重计到期时间，并在剩余预警窗口（默认 60 秒）触发一次 Web Push 推送；同时在多主机聚合场景下由主实例 `internal/hostproxy` 监听远端 `agent.promptCache` 并在主实例调度推送，确保跨主机推送可达；提醒通道与 `session.Attention`、`status` 及未读状态解耦。
  - 新增会话级缓存提醒订阅接口 `PUT /api/sessions/{id}/chat/cache-alert`（返回 `204 No Content`），并在默认工作台队列行（`WorkbenchQueueRow`）、分支卡片（`SessionRow`）、侧栏菜单（`SidebarSessionMenu`）及聊天输入区（`UsageRing` 旁单一紧凑 Popover 触发器）提供倒计时与一键订阅控制。
- **离线只读优先的 Agent 配额与消耗探测**：
  - 新增 `internal/agentquota` 服务（归属 `service` 层，零出站网络请求，内存缓存 + singleflight 合并 + `?refresh=1` 强制刷新）与 `internal/agentprofile` 的可选离线探测接口 `QuotaProbe`，在 `internal/agent/<name>` 下按适配器实现有界只读探测。
  - **Codex CLI**：复用 `codexrollout.OpenFile` 离线只读解析最新 rollout JSONL 中非空 `token_count.rate_limits`（将 Unix 秒级浮点 `resets_at` 转为 RFC3339，按通用有序窗口列表支持可变 `window_minutes` 与可空 `secondary`）。
  - **Claude Code**：离线只读扫描 `CLAUDE_CONFIG_DIR/projects` JSONL，按 `message.id`（回退 `requestRef`/`uuid`）去重多内容块重复的 `message.usage` 后聚合 5h / 7d 滚动窗口 Token 与回合/会话统计。
  - **Antigravity CLI (`agy`)**：通过 `internal/agent/agy/history` 复用只读 SQLite `open()` 与 `max(mtime(.db), mtime(.db-wal))` 新鲜度判定，解码 `steps.metadata` protobuf（`CortexStepMetadata` 时间戳与 `ModelUsageStats` Token）聚合 5h / 7d 本地消耗。
  - 新增受鉴权只读接口 `GET /api/agent-quotas`（按 `launch` 功能门控，响应自带 `id`/`title`/`icon` 保持前端 Agent 中立）。
- **侧栏底部主机状态二级弹窗按需观测**：
  - 将 `/api/health` 与 `/api/agent-quotas` 按当前主机生命周期挂入 `AppShell`（随主机切换重置、断线或 Relay 阻塞时跳过拉取）；
  - 将各 Agent 配额与本地消耗收纳在 `SidebarFooter` 主机状态二级弹窗按需查看与刷新，不常驻占用主视图与移动端空间；并在 `TerminalHeader` 终端二级菜单补齐 Prompt Cache 提醒切换。

## Capabilities

### New Capabilities

- `prompt-cache-alerts`: 混合会话的 Prompt Cache TTL 估算、实时倒计时投影、会话级持久提醒订阅接口与到期前预警调度。
- `agent-quota-overview`: 离线只读 Agent 配额与滚动窗口消耗探测服务、REST 查询接口以及侧栏底部主机状态二级弹窗内的按需配额/消耗明细。

### Modified Capabilities

- `attention-push`: 扩展推送发送能力以支持本机与多主机聚合的会话级 Prompt Cache 即将过期提醒（含 `sw.js` 点击跳转所需的 `webmux` 元数据与独立 `tag`）。
- `workspace-overview`: 保持首页与移动端主视图简洁，将宿主机资源与 Agent 配额收纳至侧栏底部二级弹窗按需查看，并在工作台队列行、混合会话卡片与终端二级菜单提供 Prompt Cache 倒计时与订阅控制。

## Impact

- **后端包与分层**：
  - 新增 `internal/agentquota`（登记到 `internal/archtest/layers_test.go` 的 `service` 层，不加入 `outbound` 白名单；从 `cmd/webmux` 注入 `*agentprofile.Registry`）。
  - 修改 `internal/agentprofile`、`internal/agent/claudecode`、`internal/agent/codex`、`internal/agent/agy`、`internal/agent/agy/history`、`internal/codexrollout`、`internal/hybrid`、`internal/push`、`internal/hostproxy`。
  - 修改 `internal/contract`、`internal/featurewire`、`internal/featureapi`、`cmd/webmux/feature_{assembly,start,bind}.go`；重新录制 `internal/api/testdata/wire` 快照并扩展禁用功能 404 测试。
- **前端契约与界面**：
  - 新增 `web/src/contracts/prompt-cache-schemas.ts` 与 `web/src/contracts/agent-quota-schemas.ts`，更新 `chat-schemas.ts` 与 `schemas.ts` 汇总导出。
  - 新增 `web/src/hooks/shared/host-health.svelte.ts`、`web/src/hooks/sessions/prompt-cache-clock.svelte.ts`、`web/src/domains/sessions/prompt-cache.svelte.ts`。
  - 新增 `HostStatusDetails.svelte`、`AgentQuotaDetails.svelte`、`SessionCacheAlertMenuItem.svelte` 与 `PromptCacheControl.svelte`。
  - 修改 `SidebarFooter.svelte`、`WorkspaceSessionList.svelte`、`SessionList.svelte`、`WorkbenchQueueRow.svelte`、`SessionRow.svelte`、`SidebarSessionMenu.svelte`、`ChatComposer.svelte`、`web/messages/{en,zh-CN}.json` 与 `web/src/styles.css`。
- **安全、隐私与用户故事**：
  - 全链路严格离线只读，跳过符号链接并限制扫描规模与超时，响应不含对话内容、文件路径、凭证或终端输出。
  - 同步更新 `docs/user-stories/`（`US-C02`、`US-C12`、`US-Q05`、`US-Q09`、`US-A12` 及新增 `US-C21`、`US-Q21`）与索引计数。
