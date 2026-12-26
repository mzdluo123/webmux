# Tasks

## 1. Prompt Cache 后端估算、计时与解耦推送

- [x] 1.1 在 `internal/agentprofile` 定义 `PromptCacheTTLProvider`，在 `internal/agent/claudecode` 对空/默认与标准模型声明 5 分钟 TTL，运行 `go test -race ./internal/agentprofile/... ./internal/agent/claudecode/...` 验证。
- [x] 1.2 在 `internal/push` 新增 `NotifyCacheExpiring` 并复用 `payload`（含 `webmux.sessionId`/`hostId`/`kind: "cache_expiring"` 与 `webmux-cache-*` `tag`、`Urgency: normal`），运行 `go test -race ./internal/push ./internal/archtest` 验证。
- [x] 1.3 在 `internal/hybrid` actor 实现回合锚点（含后台任务与 `drain()` 后判断）、全路径清理、`SetCacheAlert`（支持 TUI/聊天端、`<=60s` 跳过本轮）、后置 `SetCacheExpiryNotifier` 与双通道投影，运行 `go test -race ./internal/hybrid` 验证。
- [x] 1.4 扩展 `internal/hostproxy/watcher.go` 观察远端 `agent.promptCache` 并在主实例调度远端缓存预警推送（附带 `HostID`/`HostName`），运行 `go test -race ./internal/hostproxy` 验证。
- [x] 1.5 扩展 `contract`、`featurewire`、`featureapi`（`PUT /api/sessions/{id}/chat/cache-alert` 返回 204/400/409）与 `cmd/webmux` 后置绑定，重录 wire 快照并运行 `go test -race ./internal/api ./internal/featureapi ./internal/featurewire ./cmd/webmux` 验证。

## 2. 离线只读 Agent 配额与消耗探测服务

- [x] 2.1 在 `internal/agentprofile` 定义 `QuotaProbe` 与结果类型，在 `internal/archtest/layers_test.go` 将 `internal/agentquota` 登记为无出站 `service` 层，运行 `go test ./internal/archtest` 验证分层边界。
- [x] 2.2 在 `internal/agent/codex` 实现离线配额探针（复用 `codexrollout.OpenFile` 尾读、丢弃首段残缺行、跳过空 `rate_limits`、解析浮点百分比与 Unix `resets_at`），运行 `go test -race ./internal/agent/codex/... ./internal/codexrollout/...` 验证。
- [x] 2.3 在 `agent/claudecode`（`Lstat`/`SameFile` 与 `message.id` 去重）及 `agent/agy/history` + `agent/agy`（复用只读 SQLite、`max(mtime)` 与 protobuf 解码）实现本地探针，运行 `go test -race ./internal/agent/claudecode/... ./internal/agent/agy/... ./internal/archtest` 验证。
- [x] 2.4 新增 `internal/agentquota`（注入 `Registry`、30s 缓存、`WithoutCancel` 单飞与 `parseRefreshQuery`），按 `launch` 门控挂载 `GET /api/agent-quotas`，更新禁用功能 404 测试与 wire 快照，运行 `go test -race ./internal/agentquota ./internal/featureapi ./internal/api ./cmd/webmux` 验证。

- [x] 2.5 在 `internal/agent/omp` 实现只读探针：优先读取 `agent.db` 缓存的供应商限额，无可用限额时聚合会话 JSONL；契约增加 `group`/`label`，运行 `go test -race ./internal/agent/omp ./internal/archtest` 与配额浏览器单测验证。

## 3. 前端契约、共享健康态与交互组件

- [x] 3.1 新增 `prompt-cache-schemas.ts` 与 `agent-quota-schemas.ts` 并更新 `chat-schemas.ts`/`schemas.ts`，补充 API 封装与双语 Paraglide 文案（`web/messages/{en,zh-CN}.json` + `compile:i18n`），运行 Vitest 契约单测验证。
- [x] 3.2 在 `AppShell` 作用域抽取共享 `/api/health` 与按需 `/api/agent-quotas` 及 `HostStatusDetails`/`AgentQuotaDetails`，接入 `SidebarFooter` 二级弹窗与 `TerminalHeader` 终端二级菜单，运行 `check:arch` 与 Vitest 验证。
- [x] 3.3 实现 `prompt-cache-clock.svelte.ts`、`prompt-cache.svelte.ts`、`SessionCacheAlertMenuItem` 与 `PromptCacheControl`（320px 安全），接入 `WorkbenchQueueRow`、`SessionRow`、`SidebarSessionMenu` 与 `ChatComposer`，运行 `check:arch`、`check`、`lint` 与 Vitest 验证。
- [x] 3.4 更新 `docs/user-stories/`（`US-C02`/`C12`/`Q05`/`Q09`/`A12`，新建 `overview-observability.md` 登记 `US-C21`，并在 `lifecycle-and-commands.md` 新增 `US-Q21`）及索引/覆盖率文档，运行 `make docs-check` 验证。

## 4. 跨层集成验证与 UI 证据

- [x] 4.1 新增 Playwright E2E 覆盖侧栏底部二级弹窗（宿主机、Codex 配额、本地统计、按需加载、刷新与降级）及队列行/卡片/聊天页/终端二级菜单缓存倒计时与订阅切换，运行 `pnpm --dir web exec playwright test` 验证桌面、平板与 320px 手机无横向溢出。
- [x] 4.2 采集桌面、平板与手机视口前后对比截图与交互动图，并行运行 `make check` 与 `make test-fast`（及按需完整 `make test`），确认全部门禁通过。

## Workflow follow-up

- 待 PR 评审通过并合并后，按 OpenSpec 流程归档 `prompt-cache-alerts-and-agent-quota` 变更并同步主规格。
