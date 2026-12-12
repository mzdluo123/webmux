# 宿主机资源与 Agent 配额二级观测

本页补充 C 组观测能力，记录侧栏底部主机状态二级弹窗对宿主机负载/内存与各家 Agent 配额及本地消耗的按需离线只读展示，故事编号延续 [会话总览、搜索与提醒](workspace.md)。

- **US-C21 主机状态二级弹窗按需查看 Agent 配额与用量**：作为并行运行多个 CLI Agent 的使用者，我希望在需要时点击侧栏底部主机状态打开二级弹窗查看宿主机负载/内存与各家 Agent 的配额或本地消耗，既能掌握余量又不会在主界面或手机端常驻占用空间或制造用量焦虑。
  验收要点：
  - 主界面总览与移动端页头保持简洁，不常驻展示配额与用量数字；桌面侧栏底部、平板窄栏底部及手机抽屉侧栏底部的主机状态按钮均可一键打开二级弹窗查看宿主机状态与 Agent 配额明细，320px 手机下约束在视口宽度内纵向滚动且无横向溢出；
  - 弹窗未打开时不执行 `/api/agent-quotas` 后台轮询；打开弹窗时按需拉取（复用服务端 30 秒内存缓存与 singleflight 合并），区块内提供「立即刷新」（`?refresh=1`）按钮；
  - `launch` 功能启用时加载 `GET /api/agent-quotas`（禁用 `launch` 时服务端返回 404 且前端不加载配额逻辑）；接口严格离线只读，不发起出站网络请求、不读取账号凭据或外传对话正文与路径；
  - Codex CLI 解析本地 rollout 最新非空 `token_count.rate_limits`（支持可变窗口时长与可空次窗口），标注 `exact_quota` 并展示剩余百分比进度条与重置倒计时，过期重置窗口提示待新会话刷新；
  - Claude Code（按 `message.id` 去重多块 `message.usage`）与 Antigravity CLI（复用只读 SQLite 与 `max(mtime(.db), mtime(.db-wal))` 解码 `steps.metadata` protobuf）标注 `local_usage` 并聚合 5 小时与 7 天本地消耗，明确区别于官方套餐百分比；
  - 共享健康态与配额状态随活动主机切换立即清空并中止在途请求，断线或 Relay 阻塞期间跳过拉取；配额接口超时或失败时宿主机状态详情与会话列表正常展示，仅配额区块提供可重试提示。

依据：

- [配额探测服务](../../../internal/agentquota/service.go)、[配额契约](../../../internal/contract/agent_quotas.go)、[配额路由](../../../internal/featureapi/agent_quotas.go)
- [Codex 离线探针](../../../internal/agent/codex/quota.go)、[Claude Code 离线探针](../../../internal/agent/claudecode/quota.go)、[Antigravity 离线探针](../../../internal/agent/agy/quota.go)
- [共享主机健康态](../../../web/src/hooks/shared/host-health.svelte.ts)、[配额状态](../../../web/src/hooks/settings/agent-quotas.svelte.ts)
- [侧栏底部弹窗](../../../web/src/components/shell/SidebarFooter.svelte)、[Agent 配额详情](../../../web/src/components/shared/AgentQuotaDetails.svelte)、[宿主机详情](../../../web/src/components/shared/HostStatusDetails.svelte)
- [配额契约单测](../../../web/test/agent-quota.test.ts)、[二级配额浏览器单测](../../../web/test/browser/AgentQuotaDetails.test.ts)、[端到端测试](../../../web/test/e2e/agent-quota-and-cache.spec.ts)
