# Spec Delta

## MODIFIED Requirements

### Requirement: 推送范围

系统 SHALL 只推送 `kinds` 配置中的 attention 种类，以及用户为具体混合会话显式订阅的 Prompt Cache 即将过期提醒。启发式 `waiting` 状态、attention 被清除和会话退出 MUST NOT 产生推送。

#### Scenario: 启发式等待

- **WHEN** 会话没有 attention，但因空闲被判定为 `waiting`
- **THEN** 不推送

#### Scenario: 进程退出

- **WHEN** 会话进程退出，状态变为 `exited`
- **THEN** 不推送

#### Scenario: 默认不推送响铃

- **WHEN** 使用默认 `kinds`，会话因 BEL 产生 `bell` attention
- **THEN** 不推送

#### Scenario: 不在配置内的种类

- **WHEN** `kinds = ["question", "permission"]`，会话出现 done
- **THEN** 不推送，且随后升级为 permission 时仍推送

#### Scenario: 显式订阅的 Prompt Cache 到期预警

- **WHEN** `[push] enabled = true` 且某混合会话开启了 Prompt Cache 过期提醒订阅，即使 `kinds` 未包含缓存提醒类型
- **THEN** 到期预警触发时系统仍向已登记设备推送一次缓存即将过期提醒

## ADDED Requirements

### Requirement: 会话级 Prompt Cache 过期提醒推送与多主机聚合

系统 SHALL 允许推送服务接收与 `session.Attention` 解耦的 Prompt Cache 即将过期提醒，并支持本机与多主机聚合：

- `[push] enabled = false` 或推送存储不可用时，MUST NOT 发出任何推送请求；
- 本机会话经解耦回调触发主实例推送；多主机聚合时，主实例 `hostproxy` SHALL 监听远端 `/ws/sessions` 的 `agent.promptCache`，在主实例调度单次计时器并附带 `hostId`/`hostName` 推送，远端更新或移除时同步取消；
- `Urgency` SHALL 为 `normal`，复用有界队列与有限并发协程，SHALL NOT 阻塞 actor、远端监听或 PTY；
- 负载 MUST NOT 包含 cwd、命令、预览、提示词正文、模型输出或 PTY 内容。

#### Scenario: 聚合远端主机的缓存预警由主实例推送

- **WHEN** 主实例聚合了远端主机 `gpu-1`，用户为远端会话 `abcdefgh` 开启缓存提醒订阅，在距过期剩余 60 秒时无新对话
- **THEN** 主实例通过已登记的浏览器订阅发送一次携带 `hostId: "gpu-1"` 与主机名的缓存预警推送

#### Scenario: 推送停用时不发出缓存预警

- **WHEN** `[push] enabled = false` 且某已订阅会话的缓存预警计时器到期
- **THEN** 系统不发起任何推送网络请求，会话保持正常运行

### Requirement: Prompt Cache 预警推送负载格式

缓存预警推送负载 SHALL 沿用 Declarative Web Push JSON 结构并满足 Service Worker 点击路由契约：

- `title` 遵循 `include_title` 规则（远端主机拼入主机名，截断 80 字符）；`body` 使用固定预警文案；
- `navigate` 指向 `/s/<id>`（远端 `/h/<hostId>/s/<id>`），`webmux` 对象 MUST 含 `v: 1`、`sessionId`、远端 `hostId`、`kind: "cache_expiring"` 与 `since`；
- `tag` 本机为 `webmux-cache-<id>`、远端为 `webmux-cache-<hostId>-<id>`，避免覆盖既有授权或提问通知。

#### Scenario: 缓存预警推送不覆盖既有授权通知且支持 SW 跳转

- **WHEN** 某会话收到 Prompt Cache 过期预警推送
- **THEN** 解密后的负载含 `webmux.sessionId`、`webmux.kind: "cache_expiring"` 与独立 `tag`，不含任何终端或对话内容，在浏览器点击通知可直达该会话
