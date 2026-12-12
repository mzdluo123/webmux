# Design

## Context

背景与动机见 `proposal.md`。本设计基于仓库既有分层与运行机制展开：

- 混合会话由 `internal/hybrid` 的单会话 actor 驱动，回合结束在 `actor.turnEnded` 记录 `Turn.EndedAt`，并通过 `hybrid.Metadata` -> `/ws/sessions` 与 `/ws/s/{id}/chat`（`ChatState` `snapshot`/`state` 帧）同步至前端。
- Web Push 由 `internal/push` 经有界队列异步发送；`web/public/sw.js` 依赖 `webmux.sessionId` 与 `webmux.hostId` 构造点击跳转；多主机聚合时所有推送订阅位于主实例，由 `internal/hostproxy/watcher.go` 监听远端 `/ws/sessions`。
- `internal/agentcheck` 已确立“内存缓存 + singleflight + `launch` 门控 + `featureapi` 路由”模式。
- `internal/archtest` 强制校验分层、`outbound` 白名单、`R9 encoders`、前端 Agent 中立、装配边界与持久化守卫（`persistence_scan_test.go`）。
- 宿主机 `hoststat` 数据由 `GET /api/health` 提供，目前在多处挂载的 `SidebarFooter.svelte` 中重复轮询。

## Goals / Non-Goals

**Goals:**

- 不改变 `session.Attention`、`status`、`unread` 语义，提供混合会话 Prompt Cache 倒计时投影与覆盖本机及远端聚合主机的持久到期前推送。
- 以零出站、有界只读、满足持久化守卫的方式实现 `internal/agentquota`，精确解析 Codex 限额并为 Claude Code（去重）与 Antigravity（只读 SQLite + protobuf）提供 5h/7d 本地统计。
- 抽取按当前主机作用域管理的 `/api/health` 与按需加载的 `/api/agent-quotas`，将 Agent 配额与本地消耗统一收纳至侧栏底部 `SidebarFooter` 主机状态二级弹窗中按需查看，主界面与移动端不常驻显示配额数字。

**Non-Goals:**

- 不读取 OAuth 凭证或向第三方云端私有配额接口发起出站 HTTP 请求。
- 不为普通纯终端会话推断 Prompt Cache TTL，也不将缓存提醒订阅状态持久化到磁盘。
- 不修改现有 `attention-push` 的 TOML `[push] kinds` 配置语法。

## Decisions

### 1. Prompt Cache TTL 声明与 Actor 确定性生命周期

- **接口抽象**：`internal/agentprofile` 新增 `PromptCacheTTLProvider`（`PromptCacheTTL(model string) time.Duration`）；`internal/agent/claudecode` 对空/默认及标准 Claude 模型返回 `5 * time.Minute`。
- **状态归属**：`cacheExpiresAt`、`cacheTTL`、`cacheAlertSubscribed`、`cacheAlertTimer`、`cacheAlertGen`、`cacheAlertFiredTurnID` 全归 `hybrid.actor` 单协程管理，无额外锁。
- **回合锚点**：正常回合结束（`end_turn`/`max_tokens`/`max_turn_requests`）时，无论 `unfinishedWork` 是否为真均按 `endedAt + ttl` 起算；在 `a.drain()` 后仅当 `a.turn == nil` 保留并安排计时器。
- **统一清理**：在 `sendBlocks`、`linkLost`、`EventConfig` 模型变更、`stopTimers`，以及 `flush` 检测到非聊天端/非活跃/`opening` 时清空 `cacheExpiresAt`、停计时器并递增 `cacheAlertGen`。
- **订阅与确定性规则**：`PUT /api/sessions/{id}/chat/cache-alert` 接收 `ChatCacheAlertRequest{ClientRequestID, Subscribed *bool}`，返回 204（缺字段 400、不支持返回 409 `prompt_cache_unsupported`），在活跃 `SideACP`/`SideTUI` 下均可切换并跨切端保留。
- **预警时机**：距 `expiresAt` 剩余大于 60 秒且本轮未触发过时立即排单次计时器；剩余小于等于 60 秒时跳过本轮推送，待下轮正常结束自动生效。
- **双通道投影**：同时写入 `hybrid.Metadata`（`/ws/sessions`）与 `ChatState`（`/ws/s/{id}/chat` `snapshot`/`state` 帧），首轮前也投影 `ttlSeconds`/`warnBeforeSeconds`/`alertSubscribed`（省略 `expiresAt`）。

### 2. 解耦推送装配、SW 契约与多主机聚合

- **后置绑定**：`cmd/webmux/feature_start.go` 中 `p.push` 晚于 `p.chat` 构造，提供 `(*hybrid.Service).SetCacheExpiryNotifier(func(CacheExpiryAlert))`（参照 `SetWorkspaceSource`）在 `p.push` 就绪后绑定。
- **复用 `push.payload`（满足 R9）**：在 `internal/push` 新增 `NotifyCacheExpiring` 并复用既有 `payload` 编码函数，输出 `webmux: {v:1, hostId, sessionId, kind:"cache_expiring", since}` 与独立 `tag`（`webmux-cache-*`），满足 `sw.js` 路由且不覆盖授权通知。
- **多主机聚合**：扩展 `internal/hostproxy/watcher.go` 观察远端 `agent.promptCache`，在主实例调度单次计时器并携 `HostID`/`HostName` 调主实例 `NotifyCacheExpiring`，远端更新或移除时同步清理。

### 3. 离线只读 Agent 配额探测服务（`internal/agentquota`）

- **分层与装配**：`internal/agentprofile` 定义 `QuotaProbe` 契约；`internal/agentquota` 登记为 `service` 层（不入 `outbound`），由 `cmd/webmux` 注入 `*agentprofile.Registry`，按 `launch` 门控挂载 `GET /api/agent-quotas`。
- **Codex (`exact_quota`)**：复用 `codexrollout.OpenFile` 选近 5 个最新 `.jsonl`，尾读 256 KiB 并丢弃首段残缺行，倒序查最新非空 `token_count.rate_limits`；浮点 `used_percent` 钳位 `[0,100]`、Unix 秒 `resets_at` 转 RFC3339，输出有序 `windows[]`。
- **Claude Code (`local_usage`)**：以 `Lstat`/`Open`/`Stat`/`SameFile`/`IsRegular` 扫 `CLAUDE_CONFIG_DIR/projects` 近 7 天 `.jsonl`（有界），按 `message.id`（回退 `requestRef`/`uuid`）去重多块重复 `usage` 后聚合 5h/7d（含 `isSidechain`）。
- **Antigravity (`local_usage`)**：在 `internal/agent/agy/history` 暴露只读统计函数复用 `open()`（`query_only(1)`），以 `max(mtime(.db), mtime(.db-wal))` 筛近 7 天库，解码 `steps.metadata` protobuf 聚合 5h/7d Token 与回合数。
- **契约与缓存**：响应含 `checkedAt` 与带 `id`/`title`/`icon` 的 `agents[]`（保证前端零 Agent 硬编码）；服务端 30s 内存缓存 + `context.WithoutCancel` 单飞，复用 `parseRefreshQuery`。

### 4. 前端分层、多视图覆盖与移动端约束

- **契约拆分（499 行上限）**：新增 `prompt-cache-schemas.ts` 与 `agent-quota-schemas.ts`，由 `chat-schemas.ts` 与 `schemas.ts` 引用/导出。
- **主机作用域资源**：将 `/api/health` 与 `/api/agent-quotas` 状态挂入 `AppShell`（`shell-resources.ts`），随 `{#key activeHostKey}` 重置并中止在途请求，断线或 `relayBlocked()` 时跳过拉取；提取 `HostStatusDetails.svelte` 与 `AgentQuotaDetails.svelte` 组合在 `SidebarFooter` 主机状态二级弹窗内。
- **核心/可选边界**：`AgentQuotaDetails.svelte` 放 `components/shared/`，按 `launch` 注入按需消费配额；时钟放 `hooks/sessions/prompt-cache-clock.svelte.ts`，订阅放 `domains/sessions/prompt-cache.svelte.ts`。
- **全端与终端模式适配**：桌面侧栏底部、平板窄栏底部与手机抽屉侧栏底部均可点击主机状态打开二级弹窗查看配额，不占用主视口空间；`TerminalHeader` 终端/会话二级菜单同步接入 `SessionCacheAlertMenuItem`。
- **会话与聊天交互**：`WorkbenchQueueRow` 与 `SessionRow`（含紧凑模式）展示倒计时与订阅标识，`SessionCacheAlertMenuItem.svelte` 挂入行菜单；`ChatComposer` 在 `UsageRing` 旁放单 Popover 触发器 `PromptCacheControl.svelte`（320px 安全，按需检测 `pushStatus()` 与 `/settings#push` 引导）。

## Risks / Trade-offs

- **[Risk] Claude 扩展 1 小时缓存或代理下 5 分钟估算有偏差** → 弹窗明确标注按默认 5 分钟窗口估算，后续协议上报真实字段时优先覆盖。
- **[Risk] 宿主机与浏览器存在时钟偏移** → 服务端定时以宿主机时钟为准，前端按 `expiresAt` 倒计时并在过期后平滑隐藏。
- **[Risk] SQLite `.db` 并发写入遇到忙锁** → 复用 `agy/history` 只读 `open()` 与短超时，单库失败仅跳过并标 `truncated: true`。
- **[Risk] `workspace.md` 接近 48 KiB 上限** → 新增 `US-C21` 独立落于 `docs/user-stories/access-and-sessions/overview-observability.md`。

## Migration Plan

- 纯增量向后兼容变更，无持久化迁移，不新增磁盘状态文件。
- 实施时同步更新 `layers_test.go`、`wire_snapshot_test.go`、`testdata/wire` 快照及禁用功能 404 测试；回滚直接回退分支即可。
