# Spec Delta

## Purpose

定义 WebMux 离线只读采集各家 Agent 账号配额、重置倒计时或本地滚动时间窗消耗的探测服务、受鉴权只读 API，以及在侧栏底部主机状态二级弹窗中按需展开查看宿主机资源与 Agent 配额/用量的交互行为。

## ADDED Requirements

### Requirement: Agent 配额探测功能门控

系统 SHALL 按 `launch` 内置功能控制 Agent 配额探测服务的装配与暴露：

- 启用 `launch` 时，系统 SHALL 提供离线只读探测服务与 `GET /api/agent-quotas` 接口；
- 禁用 `launch` 时，系统 SHALL NOT 构造该服务或挂载路由，受鉴权请求访问 `GET /api/agent-quotas` SHALL 返回 404，前端总览页 SHALL NOT 加载配额逻辑或请求该接口。

#### Scenario: 禁用 launch 时接口返回 404

- **WHEN** 服务以 `features.enabled = []` 启动且已鉴权客户端请求 `GET /api/agent-quotas`
- **THEN** 服务端返回 404，且不访问任何本地 Agent 数据目录

### Requirement: 离线只读与安全有界扫描边界

Agent 配额探测服务 MUST 严格保持离线只读与故障隔离：

- MUST NOT 发起任何出站网络请求，且 SHALL NOT 列入架构守卫出站白名单；
- MUST NOT 读取、解密或外传账号密钥、OAuth Token、Cookie 或凭据；
- 读取本地文件时 MUST 跳过符号链接（普通文件防 FIFO 阻塞并做句柄校验，SQLite 数据库采用 `query_only` 只读），并限制文件数、字节数与单探针耗时；
- 单个 Agent 探针失败或目录缺失 SHALL NOT 影响其余 Agent 结果。

#### Scenario: 单探针目录缺失隔离

- **WHEN** 宿主机存在 Codex 数据目录但不存在 Claude Code 数据目录
- **THEN** `GET /api/agent-quotas` 返回 200，Codex 条目给出有效配额数据，Claude Code 条目报告 `status: "unavailable"` 而不中断响应

### Requirement: Codex CLI 本地精确配额解析

对于 Codex CLI，系统 SHALL 扫描 `CODEX_HOME`（回退 `~/.codex`）下的 `sessions` 与 `archived_sessions`，倒序查找最新含非空 `rate_limits` 的 `token_count` 事件：

- `used_percent` 按浮点解析并钳位至 `[0, 100]`，计算 `remainingPercent`；Unix 浮点秒 `resets_at` 转为 UTC RFC3339；
- 按有序窗口列表输出全部有效窗口（兼容可变 `window_minutes` 与可空 `secondary`），标注 `mode: "exact_quota"` 与 `sampledAt`；
- 尾部有界读取时 SHALL 丢弃首段残缺行并跳过符号链接；`resetsAt` 早于当前时间时前端提示待新会话刷新，SHALL NOT 伪报满额。

#### Scenario: 解析 Codex 可变窗口与可空次窗口配额

- **WHEN** Codex 最新 rollout 文件中 `token_count` 的 `rate_limits.primary` 为 `used_percent: 48.0`、`window_minutes: 10080`、`resets_at` 为未来 Unix 时间戳，且 `secondary` 为 `null`
- **THEN** `codex` 条目的 `mode` 为 `exact_quota`、`status` 为 `available`，输出包含该窗口剩余 `52%` 与对应 RFC3339 `resetsAt` 的有序列表

#### Scenario: 跳过空 rate_limits 事件与符号链接

- **WHEN** 最新 rollout 末尾的 `token_count` 的 `rate_limits` 为 `null`，而前一条或前一文件包含有效 `rate_limits`，且目录下混入符号链接
- **THEN** 探针跳过符号链接与空 `rate_limits` 事件，准确返回最近一条有效配额快照

### Requirement: Claude Code 与 Antigravity 本地滚动窗口消耗聚合

对于本地记录不含官方剩余百分比的 Agent，系统 SHALL 执行离线只读统计并标注 `mode: "local_usage"`（SHALL NOT 伪装为官方配额百分比，响应 MUST NOT 含对话正文、路径或凭据）：

- **Claude Code**：扫描 `CLAUDE_CONFIG_DIR`（回退 `~/.claude`）下的 `projects` JSONL，按 `message.id`（回退 `requestRef`/`uuid`）去重多块重复 `message.usage` 后，聚合近 5h/7d Token 与回合/会话数（含 `isSidechain`）。
- **Antigravity CLI (`agy`)**：复用 `agy` 只读 SQLite 打开路径扫描 `~/.gemini/antigravity-cli/conversations` 下 `.db` 库，以 `max(mtime(.db), mtime(.db-wal))` 判活跃，解码 `steps.metadata` protobuf 聚合近 5h/7d Token 与回合/会话数。

#### Scenario: Claude Code 对多块重复 usage 去重聚合

- **WHEN** `~/.claude/projects` 中同一次 API 响应拆成 thinking 与 tool_use 两行 JSONL 并重复写入相同 `message.id` 与 `message.usage`
- **THEN** `claudecode` 条目的 `mode` 为 `local_usage`，该次响应只计入一次 Token 与回合，不发生重复累加

#### Scenario: Antigravity 在 WAL 模式下按 WAL 修改时间识别活跃会话

- **WHEN** `~/.gemini/antigravity-cli/conversations` 下某 `.db` 主文件修改时间超过 7 天，但配套 `.db-wal` 刚写入带 `model_usage` 的步骤
- **THEN** 探针以主文件与 WAL 的最大修改时间纳入扫描，正确统计近 5 小时与 7 天窗口的 Token 与回合数

### Requirement: omp 供应商限额与本地用量

对于 omp，系统 SHALL 以只读方式读取 `PI_CODING_AGENT_DIR`（回退 `~/.omp/agent`）下的本地数据：

- 优先读取 `agent.db` 中 `cache` 表未过期的用量报告，标注 `mode: "exact_quota"`；SHALL 只查询 `cache` 表，MUST NOT 读取同库的凭据表；
- 每个窗口 SHALL 以 `group` 标明供应商、以 `label` 保留限额名称；同一供应商有多个账号时 SHALL 编号区分，响应 MUST NOT 含邮箱或账号 ID；
- 供应商未给出窗口时长时 `windowMinutes` SHALL 为 0；无法换算百分比的限额 SHALL 跳过；`sampledAt` SHALL 取所示报告中最早的获取时间；
- 没有可用限额时 SHALL 从 `sessions` JSONL 聚合近 5h/7d 用量并标注 `mode: "local_usage"`，按记录 ID 与时间去重，子 Agent 计入所属会话。

#### Scenario: 展示多个供应商的限额

- **WHEN** omp 缓存了一个 Anthropic 账号和两个 OpenAI Codex 账号的用量报告
- **THEN** `omp` 条目以 `anthropic`、`openai-codex #1`、`openai-codex #2` 分组列出各限额的剩余百分比与重置时间

#### Scenario: 缓存过期后回退到本地用量

- **WHEN** `agent.db` 中的用量报告均已过期，而近 7 天内存在带用量的 omp 会话
- **THEN** `omp` 条目的 `mode` 为 `local_usage`，返回 5h 与 7d 窗口的 Token、回合和会话数

### Requirement: 配额接口契约、内存缓存与手动刷新

`GET /api/agent-quotas` SHALL 返回 `Cache-Control: no-store` 的 JSON 快照，含 `checkedAt` 与固定顺序的 `agents` 列表；每项含 `id`、`title`、`icon`、`mode`、`status`、可选 `sampledAt`/`truncated` 及有序 `windows`。

- 服务端 SHALL 提供 30 秒内存缓存（不落盘）与不受单调用取消中断的 singleflight 合并；
- 复用既有 `refresh` 参数校验（接受 `1`/`true`/`0`/`false`，其余或未知参数返回 400），传 `1`/`true` 时绕过缓存重扫。

#### Scenario: 并发请求合并且单调用取消不影响同行

- **WHEN** 缓存失效瞬间有多个并发请求访问 `GET /api/agent-quotas`，其中一个调用方中途取消
- **THEN** 服务端仅执行一次本地扫描，其余未取消请求正常收到完整快照

#### Scenario: 非法查询参数返回 400

- **WHEN** 客户端请求 `GET /api/agent-quotas?refresh=yes` 或附带未知查询参数
- **THEN** 服务端返回 400，不触发本地目录扫描

### Requirement: 侧栏底部主机状态二级弹窗按需展示 Agent 配额与用量

系统 SHALL 在侧栏底部主机状态二级弹窗（`SidebarFooter`）内，在宿主机状态详情下方按需展示 Agent 配额与用量区块，主视图与移动端顶栏 SHALL NOT 常驻展示配额数字：

- 弹窗未打开时 SHALL NOT 触发 `/api/agent-quotas` 后台轮询；点击打开主机状态二级弹窗时按需加载（复用服务端 30 秒缓存），并在区块内提供「立即刷新」（`?refresh=1`）；
- `launch` 启用时展示各可用 Agent 卡片：`exact_quota` 显示品牌图标、有序窗口的剩余百分比进度条与重置倒计时，`local_usage` 显示品牌图标、5h/7d 本地消耗与缓存读取量并标注“本地统计”；无本地记录时显示简洁空态。

#### Scenario: 桌面、平板与手机在二级弹窗按需查看配额与手动刷新

- **WHEN** 用户在桌面侧栏底部、平板窄栏底部或手机抽屉侧栏底部点击主机状态按钮
- **THEN** 二级弹窗同时展示宿主机负载/内存与各家 Agent 配额/本地统计明细及「立即刷新」按钮；主工作区与移动端页面不常驻占用空间

### Requirement: 二级配额弹窗多主机生命周期、响应式与降级隔离

主机状态与 Agent 配额二级弹窗在桌面、平板与 320px 手机下 SHALL 约束在视口宽度内并支持纵向滚动，不造成横向溢出；全部响应经 Zod 校验。

- 共享健康态与配额状态随活动主机切换立即清空并中止在途请求，断线或 Relay 阻塞期间跳过拉取；
- `/api/agent-quotas` 超时、失败或禁用 `launch` 时，会话列表、工作树与宿主机状态详情 SHALL 正常展示。

#### Scenario: 切换主机清空旧状态且接口失败时降级

- **WHEN** 用户从主机 A 切换至主机 B 并打开主机状态二级弹窗，且主机 B 的 `/api/agent-quotas` 暂时超时
- **THEN** 弹窗立即清除主机 A 的配额数据，正常展示主机 B 的宿主机状态详情，仅配额区块显示可重试的轻量降级提示
