# 首页总览资源与 Agent 配额观测

本页补充 C 组总览观测能力，记录首页运行态状态条对宿主机负载/内存与各家 Agent 配额及消耗的离线只读展示，故事编号延续 [会话总览、搜索与提醒](workspace.md)。

- **US-C21 首页总览宿主机资源与 Agent 配额状态条**：作为并行运行多个 CLI Agent 的使用者，我希望在首页总览顶栏一屏看到宿主机负载/内存余量与各家 Agent 的配额或本地消耗，以便快速决定把新任务发往哪一个 Agent 或主机。
  验收要点：
  - 总览顶栏标题下方展示紧凑运行态状态条，覆盖工作区队列/分支视图、快速开始视图与纯会话列表页，不挤占移动端两行页头预算，窄屏下自然折行且无横向溢出；
  - 宿主机摘要胶囊复用与 `SidebarFooter` 共享的单一 `/api/health` 轮询源，展示 1 分钟负载与可用内存，偏高时以警告色突出；点击展开详情弹窗，同时保留侧边栏底部原主机状态圆点与弹窗，两者具备互不冲突的唯一可访问名称；
  - `launch` 功能启用时加载 `GET /api/agent-quotas`（禁用 `launch` 时服务端返回 404 且前端不加载配额逻辑）；接口严格离线只读，不发起出站网络请求、不读取账号凭据或外传对话正文与路径；
  - Codex CLI 解析本地 rollout 最新非空 `token_count.rate_limits`（支持可变窗口时长与可空次窗口），标注 `exact_quota` 并展示剩余百分比与重置倒计时，过期重置窗口提示待新会话刷新；
  - Claude Code（按 `message.id` 去重多块 `message.usage`）与 Antigravity CLI（复用只读 SQLite 与 `max(mtime(.db), mtime(.db-wal))` 解码 `steps.metadata` protobuf）标注 `local_usage` 并聚合 5 小时与 7 天本地消耗，明确区别于官方套餐百分比；
  - 服务端对配额探测提供 30 秒内存缓存、singleflight 并发合并与 `?refresh=1` 强制重扫；点击任一 Agent 胶囊可查看各窗口明细、采样时间并手动刷新；
  - 共享健康态与配额状态随活动主机切换立即清空并中止在途请求，断线或 Relay 阻塞期间暂停轮询；配额接口超时或失败时会话列表与宿主机摘要正常展示。

依据：

- [配额探测服务](../../../internal/agentquota/service.go)、[配额契约](../../../internal/contract/agent_quotas.go)、[配额路由](../../../internal/featureapi/agent_quotas.go)
- [Codex 离线探针](../../../internal/agent/codex/quota.go)、[Claude Code 离线探针](../../../internal/agent/claudecode/quota.go)、[Antigravity 离线探针](../../../internal/agent/agy/quota.go)
- [共享主机健康态](../../../web/src/hooks/shared/host-health.svelte.ts)、[配额状态](../../../web/src/hooks/settings/agent-quotas.svelte.ts)
- [总览状态条](../../../web/src/components/shared/OverviewStatusStrip.svelte)、[宿主机详情](../../../web/src/components/shared/HostStatusDetails.svelte)、[配额契约单测](../../../web/test/agent-quota.test.ts)
