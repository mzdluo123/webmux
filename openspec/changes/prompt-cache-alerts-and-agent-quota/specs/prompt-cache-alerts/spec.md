# Spec Delta

## Purpose

定义混合会话的 Prompt Cache 到期时间估算、状态投影、会话列表与聊天输入区倒计时展示，以及会话级持久过期提醒订阅与到期前预警调度行为。

## ADDED Requirements

### Requirement: 按 Agent 与模型估算 Prompt Cache 过期窗口

系统 SHALL 支持各混合 Agent 适配器声明模型对应的默认 Prompt Cache TTL（秒数）；未声明或 TTL 为 0 视为不支持。Claude Code 适配器对默认/空模型及标准模型 SHALL 返回 300 秒。

聊天端完成正常回合（`end_turn`、`max_tokens` 或 `max_turn_requests`）且队列排空后无运行中回合时，系统 SHALL 基于 `endedAt` 与 TTL 计算 `expiresAt = endedAt + ttl`（后台子进程未结束时仍以本次 `endedAt` 起算）。

发起新回合、连接重连（`opening`）、切换模型配置、切至终端端、中断或关闭时，当前 `expiresAt` SHALL 立即清除。

#### Scenario: Claude Code 回合结束生成 5 分钟缓存窗口

- **WHEN** 一个 Claude Code 混合会话在聊天端正常结束一轮回复，结束时间为 `T0`，且无待发队列回合
- **THEN** 系统计算该会话的 Prompt Cache TTL 为 300 秒、`expiresAt` 为 `T0 + 300s`，并立即可见于会话列表与聊天状态帧

#### Scenario: 切换模型或发起新回合清除上一轮倒计时

- **WHEN** 处于倒计时中的混合会话发出新提示词或在空闲时切换聊天模型配置
- **THEN** 该会话清空上一轮 `expiresAt` 并取消待触发的预警计时器，待新回合结束后按新模型 TTL 重新计算

#### Scenario: 未声明固定缓存 TTL 的 Agent 不显示倒计时

- **WHEN** 某混合 Agent 适配器未声明 Prompt Cache TTL（或当前模型 TTL 为 0）
- **THEN** 该会话的 `promptCache` 投影为空，界面不显示缓存倒计时或订阅入口

### Requirement: 缓存状态与订阅的实时投影

对于支持 Prompt Cache 的活跃混合会话，系统 SHALL 在 `SessionInfo.agent.promptCache` 与聊天流 `ChatState.promptCache`（`snapshot` 及 `state` 帧）同步投影：

- `ttlSeconds`：当前估算有效期（秒，大于 0）；
- `expiresAt`：预计过期时间（RFC3339；首轮前或清除后省略）；
- `warnBeforeSeconds`：预警阈值秒数（固定 60 秒）；
- `alertSubscribed`：是否开启会话级到期提醒。

`promptCache` 仅存于活跃会话内存，归档会话 SHALL 省略；回合起止、模型变化或订阅变化时 SHALL 同时广播 `/ws/sessions` `updated` 与 `/ws/s/{id}/chat` `state` 帧。

#### Scenario: 首次回合前仍可订阅且状态双通道同步

- **WHEN** 一个新建但尚未完成首轮对话的 Claude Code 混合会话开启缓存提醒订阅
- **THEN** `SessionInfo.agent.promptCache` 与聊天 `state` 帧均包含 `ttlSeconds: 300`、`alertSubscribed: true` 且省略 `expiresAt`

### Requirement: 会话级持久提醒订阅接口

系统 SHALL 提供 `PUT /api/sessions/{id}/chat/cache-alert`（受认证与 Origin 校验，随 `chat` 门控），接受严格 JSON `{"clientRequestId": "...", "subscribed": true|false}`（`subscribed` 必填），成功返回 `204 No Content` 并广播状态更新。

- 缺失 `subscribed` 或含未知字段时 SHALL 返回 400；会话不存在返回 404；
- 非混合、非活跃/切换中或不支持缓存 TTL 的会话返回 409（不支持时原因为 `prompt_cache_unsupported`）；
- 活跃会话在聊天端或终端端均 SHALL 允许切换订阅，跨切端持久保留直至显式关闭或会话结束。

#### Scenario: 开启并跨回合保持提醒订阅

- **WHEN** 用户对活跃 Claude Code 会话请求 `PUT /api/sessions/{id}/chat/cache-alert` 设 `subscribed: true`，随后会话完成连续两轮聊天回复
- **THEN** 请求返回 204，`alertSubscribed` 在两轮结束后均保持为 `true`，每一轮均独立安排到期前预警

#### Scenario: 缺失必填字段与不支持 Agent 的拒绝语义

- **WHEN** 客户端发送 `{}` 或对纯终端/不支持缓存 TTL 的会话发送有效订阅请求
- **THEN** 空对象返回 400；纯终端或不支持的会话返回 409 且不创建任何计时器

### Requirement: 到期前预警计时与确定性触发规则

聊天端活跃会话的 `alertSubscribed` 为 `true` 且存在有效 `expiresAt` 时，系统 SHALL 按确定性规则调度单次计时器：

- 距 `expiresAt` 剩余时间大于 60 秒且本轮未触发过时，在 `expiresAt - 60s` 触发；
- 订阅开启或回合结算时剩余时间已小于等于 60 秒时，系统 SHALL 跳过本轮推送，仅对后续新回合生效；
- 触发前出现新回合、取消订阅、切模型、重连、切端、中断或关闭时，SHALL 取消计时器且 MUST NOT 触发推送；
- 触发时 SHALL 仅经解耦回调发送预警，SHALL NOT 变更 `attention`、`status` 或 `unread`。

#### Scenario: 剩余 60 秒触发一次推送并保留原会话状态

- **WHEN** 已订阅提醒且状态为 `done` 的 Claude Code 会话在回合结束 240 秒后仍未收到新输入
- **THEN** 服务端触发一次 Prompt Cache 即将过期推送，同一轮不再重复推送，且该会话的 `attention` 仍保持 `done`

#### Scenario: 预警窗口内开启订阅跳过当前轮

- **WHEN** 某会话距离 `expiresAt` 仅剩 35 秒，此时用户开启该会话的缓存提醒订阅
- **THEN** 系统记录 `alertSubscribed: true` 而不为当前轮次立即发推送，待下一轮正常结束后在剩余 60 秒时正常触发

#### Scenario: 到期前继续对话取消本次预警

- **WHEN** 已订阅提醒的会话在回合结束 180 秒时收到用户新消息
- **THEN** 原预警计时器被取消，第 240 秒时不发出推送，待新回合结束后按新 `endedAt` 重新计时

### Requirement: 会话列表中的 Prompt Cache 倒计时与菜单订阅

前端 SHALL 在默认队列行（`WorkbenchQueueRow`）与分支/列表卡片（`SessionRow`，含紧凑模式）展示支持 Prompt Cache 的聊天端状态：

- 进入预警窗口（`0 < 剩余时间 <= 60s`）时展示紧凑秒级倒计时徽标（`tabular-nums`，琥珀色配文字/可访问名称）；
- 已订阅但未进入预警窗口时显示带可访问说明的订阅标识；
- 通过 `SessionRow` 下拉菜单与 `SidebarSessionMenu` 一键切换订阅，不向卡片链接内嵌套交互按钮；
- 仅在存在临近或处于预警窗口的活跃会话时启动 1 秒刷新，其余时间停表。

#### Scenario: 进入最后 60 秒在队列行与卡片同步倒计时

- **WHEN** 某聊天端 Claude Code 会话距离 `expiresAt` 剩余 45 秒
- **THEN** 默认工作台队列行与分支卡片均显示 `45s` 并逐秒递减，到期归零后移除倒计时徽标

### Requirement: 聊天输入区 Prompt Cache 紧凑控制与推送引导

前端 SHALL 在 `ChatComposer` 的 `UsageRing` 旁以单个紧凑 Popover 触发按钮呈现缓存状态（窄屏保持紧凑尺寸，不挤占 320px 单行收起输入栏）：

- Popover 内提供默认 5 分钟估算说明与固定变体 `aria-pressed` 一键订阅开关；
- 当启用 `notifications` 功能且推送未就绪或无已登记设备时，按需在弹窗内展示前往 `/settings#push` 的应用内引导链接。

#### Scenario: 未登记推送设备时的应用内引导

- **WHEN** 实例启用 `notifications` 功能但尚未登记任何推送设备，用户在聊天输入区弹窗中开启缓存提醒订阅
- **THEN** 订阅开关切换为开启，同时弹窗内展示前往 `/settings#push` 开启推送通知的应用内引导，不触发跨标签跳转
