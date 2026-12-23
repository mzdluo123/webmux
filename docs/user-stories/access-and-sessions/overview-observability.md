# 宿主机资源与 Agent 配额二级观测

本页补充 C 组观测能力，记录侧栏底部主机状态二级弹窗对宿主机负载/内存与各家 Agent 配额及本地消耗的按需离线只读展示，故事编号延续 [会话总览、搜索与提醒](workspace.md)。

- **US-C21 主机状态二级弹窗按需查看宿主机指标与 Agent 配额**：作为并行运行多个 CLI Agent（含 Windows 原生与 WSL 多主机聚合）的使用者，我希望在需要时点击侧栏底部主机状态打开二级弹窗查看宿主机负载/CPU/内存与各家 Agent 的配额或本地消耗，既能掌握余量又保持主界面简洁。
  验收要点：
  - 主界面总览与移动端页头保持简洁，不常驻展示配额与用量数字；桌面侧栏底部、平板窄栏底部及手机抽屉侧栏底部的主机状态按钮均可一键打开二级弹窗查看宿主机状态与 Agent 配额明细，320px 手机下约束在视口宽度内纵向滚动且无横向溢出；
  - `GET /api/health` 在 Linux/macOS 报告 1/5/15 分钟系统负载、内存与交换空间，在 Windows 通过 `GlobalMemoryStatusEx` 与 `GetSystemTimes` 报告采样 CPU 使用率（超过 80% 标记负载偏高）、物理内存与页面文件使用量；
  - 多主机聚合模式下，侧栏底部按钮展示各主机平台/发行版图标与在线汇总，状态点与提示聚合全部在线主机的负载/延迟与离线状态；二级弹窗顶部仅保留一份「主机状态」标题与全局「入口连接」区块，按主机展示平台图标、主入口标记、独立响应延迟、CPU/负载、内存、交换空间与活跃会话数，离线主机展示错误原因与重试入口；
  - 弹窗未打开时不执行 `/api/agent-quotas` 后台轮询；打开弹窗时按需拉取（复用服务端 30 秒内存缓存与 singleflight 合并），提供单一「立即刷新」（`?refresh=1`）按钮；
  - 多主机模式下配额收敛为统一区块，带平台图标标注归属主机，2 台及以上主机存在配额或错误时提供按主机筛选分段控件，跳过无可用配额主机的空占位提示；
  - `launch` 功能启用时加载 `GET /api/agent-quotas`（禁用 `launch` 时服务端返回 404 且前端不加载配额逻辑）；接口严格离线只读，不发起出站网络请求、不读取账号凭据或外传对话正文与路径；
  - Codex CLI 解析本地 rollout 最新非空 `token_count.rate_limits`（支持可变窗口时长与可空次窗口），标注 `exact_quota` 并展示剩余百分比进度条与重置倒计时，过期重置窗口提示待新会话刷新；
  - Claude Code（按 `message.id` 去重多块 `message.usage`）与 Antigravity CLI（复用只读 SQLite 与 `max(mtime(.db), mtime(.db-wal))` 解码 `steps.metadata` protobuf）标注 `local_usage` 并聚合 5 小时与 7 天本地消耗，明确区别于官方套餐百分比；
  - omp 优先展示它缓存在 `agent.db` 的供应商限额，标注 `exact_quota`，按供应商分组并保留各限额名称；同一供应商登录多个账号时以 `#1`、`#2` 区分，不返回邮箱和账号 ID；
  - omp 的缓存在最近一次获取后保留 24 小时，过期、缺失或只使用 API Key 时改为按会话文件聚合 5 小时与 7 天本地消耗，标注 `local_usage`；子 Agent 计入所属会话，分叉会话中重复的记录只计一次；
  - omp 数据目录默认为 `~/.omp/agent`，服务环境设置了 `PI_CODING_AGENT_DIR` 时读取该目录；命名 profile 和 XDG 目录暂不读取；
  - 共享健康态、从主机健康态与配额状态均在卸载、重刷或断线/Relay 阻塞期间中止或跳过在途请求；单主机配额接口超时或失败时宿主机状态详情与其他主机配额正常展示，仅失败主机提供可重试提示。

依据：

- [宿主机指标](../../../internal/hoststat/hoststat.go)、[Windows 指标采集](../../../internal/hoststat/windows.go)、[Windows 指标解析](../../../internal/hoststat/windows_parse.go)
- [配额探测服务](../../../internal/agentquota/service.go)、[配额契约](../../../internal/contract/agent_quotas.go)、[配额路由](../../../internal/featureapi/agent_quotas.go)
- [Codex 离线探针](../../../internal/agent/codex/quota.go)、[Claude Code 离线探针](../../../internal/agent/claudecode/quota.go)、[Antigravity 离线探针](../../../internal/agent/agy/quota.go)
- [omp 限额探针](../../../internal/agent/omp/quota.go)、[omp 本地用量](../../../internal/agent/omp/usage.go)、[omp 探针测试](../../../internal/agent/omp/quota_test.go)
- [共享主机健康态](../../../web/src/hooks/shared/host-health.svelte.ts)、[从主机客户端](../../../web/src/hooks/shared/peer-host-client.svelte.ts)、[配额状态](../../../web/src/hooks/settings/agent-quotas.svelte.ts)
- [侧栏底部弹窗](../../../web/src/components/shell/SidebarFooter.svelte)、[多主机状态弹窗](../../../web/src/components/shared/MultiHostStatusPopover.svelte)、[宿主机指标列表](../../../web/src/components/shared/HostMetricsList.svelte)
- [Agent 配额详情](../../../web/src/components/shared/AgentQuotaDetails.svelte)、[宿主机详情](../../../web/src/components/shared/HostStatusDetails.svelte)
- [主机健康单测](../../../web/test/host-health.test.ts)、[多主机状态弹窗浏览器单测](../../../web/test/browser/MultiHostStatusPopover.test.ts)、[配额契约单测](../../../web/test/agent-quota.test.ts)
- [二级配额浏览器单测](../../../web/test/browser/AgentQuotaDetails.test.ts)、[端到端测试](../../../web/test/e2e/agent-quota-and-cache.spec.ts)
