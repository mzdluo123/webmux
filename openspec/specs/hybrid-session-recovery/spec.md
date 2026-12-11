# hybrid-session-recovery Specification

## Purpose

混合会话的价值在于延续同一段 agent 对话。webmux 只持久化 webmux 会话与 agent 会话之间的对应关系；服务重启、进程中断或用户主动关闭之后，用户可以把它恢复为混合会话，恢复到任一端。完整历史由 agent 自己保存。

## Requirements

### Requirement: 混合会话记录的内容

系统 SHALL 为每个混合会话保存一条记录，内容包括：

- webmux 会话 ID、创建名称、当前会话标题、启动配置 ID、档案名、cwd、argv 快照；
- 所在端、当前 agent 会话 ID、最近至多 8 个被替换下来的 agent 会话 ID；
- 最近一次的配置项取值；
- 状态（`active`、`closed`、`interrupted`）、中断前的状态，以及当时队列中的条数（只记条数，不记内容）；
- 创建、更新、中断时间；
- 根进程的 PID 与进程启动标识；
- 最近一次的工作区关联快照（仓库 ID 与工作树 ID），会话没有仓库关联时为空。

工作区关联快照 SHALL 在会话的仓库关联变化时更新，关联被解除时 SHALL 清空；服务重启把记录改为 `interrupted` 时 SHALL 保留最后的快照。旧文件中没有该字段的记录 SHALL 照常读取。

记录 SHALL NOT 包含环境变量值、消息内容、队列、token 或终端输出。

#### Scenario: 记录不含密钥

- **WHEN** 混合配置的环境变量含 `API_KEY=secret-value`，用户创建并使用混合会话
- **THEN** `hybrid-sessions.json` 中任何位置都不出现 `secret-value`

#### Scenario: 保存工作区关联

- **WHEN** 用户从已注册仓库的 `feature-x` 工作树启动混合会话，随后服务重启
- **THEN** 该记录变为 `interrupted`，其工作区关联快照仍指向 `feature-x` 的仓库 ID 与工作树 ID

#### Scenario: 读取旧记录

- **WHEN** 服务读取升级前写入、没有工作区关联字段的 `hybrid-sessions.json`
- **THEN** 文件被正常加载，这些记录的工作区关联快照为空，混合会话创建与恢复照常可用

### Requirement: 混合会话记录的存储

记录 SHALL 保存在 `<state_dir>/hybrid-sessions.json`，使用独立的文件锁，权限为 0600，并按现有状态文件规则原子写入，登记到持久化清单。

文件不可用（锁冲突、损坏或不可读写）时：

- 系统 SHALL 只禁用混合会话的创建与恢复，相关接口返回 503 并附状态文件路径。
- 普通会话与其他功能 SHALL 照常可用。
- 原文件 SHALL 保留不变。

记录最多 200 条。达到上限时，创建混合会话 SHALL 返回 409，并提示先移除旧记录。

#### Scenario: 记录文件损坏

- **WHEN** `hybrid-sessions.json` 内容损坏后服务启动
- **THEN** 混合会话的创建与恢复返回 503，普通会话照常创建，损坏的文件保持原样

### Requirement: 重启与中断后的状态

服务启动时，持锁主实例 SHALL 把所有 `active` 混合会话记录改为 `interrupted`。
改之前 SHALL 按记录中的 PID 与启动标识检查进程是否残留，两者都匹配时 SHALL 结束其进程组；清理过程 SHALL 跳过已被 `Manager` 从 `ptyd` 接管的存活会话 ID，防止误杀已接管的托管进程。
因锁冲突降级的第二个实例 SHALL 跳过混合孤儿进程清理。

随后，系统 SHALL 自动恢复这些刚被改为 `interrupted` 的会话，沿用原 ID 与所在端，等同用户恢复：

- 用户已关闭（`closed`）的记录与此前已中断的记录 SHALL NOT 自动恢复；
- 若某条记录的 ID 与已接管的存活 `ptyd` 冲突，或会话无法自动恢复（工作树已释放空间、启动配置已删除、原 agent 会话不存在等）时，SHALL 保持“已中断”并记录日志，不终止存活 `ptyd`。

在会话运行期间，以下情况 SHALL 把记录改为 `interrupted`：TUI 自行退出、ACP 重连失败、切换回滚失败。用户关闭（UI 中称为“归档”）SHALL 把记录改为 `closed`。

普通 PTY 会话的跨重启存活由 `pty-sidecar-persistence` 决定；本阶段混合会话的 `SideTUI` 仍固定使用进程内后端并沿用上述中断恢复流程。

#### Scenario: 服务重启

- **WHEN** 一个混合会话在聊天端时服务重启
- **THEN** 重启后它自动恢复到聊天端并出现在运行中列表，用户无需手动恢复

#### Scenario: 重启时存在存活的普通 Sidecar 会话

- **WHEN** 服务同时运行一个普通 `ptyd` 会话与一个混合会话，随后服务重启
- **THEN** 混合会话按既有记录转为 `interrupted` 并自动恢复，普通 `ptyd` 会话由 `Manager` 直接接管且其进程组不被混合孤儿清理误杀

#### Scenario: 重启后无法自动恢复

- **WHEN** 服务重启时某个活动会话的启动配置已被删除
- **THEN** 它不在运行中列表，而出现在所属工作树的“已归档”区，标注“已中断”，并记录中断前在聊天端

#### Scenario: 用户已归档的会话不自动恢复

- **WHEN** 用户归档了一个混合会话后服务重启
- **THEN** 该会话仍保持“已归档”，不自动恢复

### Requirement: 恢复到任一端

`POST /api/sessions/{id}/resume {clientRequestId, view, agentSessionId, confirmWithoutEnv}` SHALL 只对 `state` 为 `closed` 或 `interrupted` 的会话可用，对 `active` 会话 SHALL 返回 409 `not_archived`。`view` 取 `terminal` 或 `chat`，缺省为记录中的所在视图；
请求体中的 `side` SHALL 作为未知字段返回 400。恢复时，系统 SHALL 按以下步骤执行：

1. 用记录的 cwd 调用 `session/list`，确认 agent 会话 ID 仍然存在。不存在时，SHALL 返回 409，并附上历史 ID 与 `session/list` 中同一 cwd 下的候选，由用户选择后以 `agentSessionId` 重试或放弃。
2. 以记录中的 webmux 会话 ID 重新创建会话外壳。
3. 恢复到聊天视图时，启动 ACP 并 `session/load`；恢复到终端视图时，在 PTY 中执行档案生成的恢复命令。
4. 重新应用记录中的配置项取值。

对依赖 `session/list` 候选识别 ID 的档案，从终端开始且记录尚无 agent 会话 ID 时，系统 SHALL 以记录创建时间为下界重新执行候选判定：

- 唯一候选 SHALL 作为原会话恢复；
- 多个候选 SHALL 返回 409 `session_ambiguous` 并附候选列表，由用户选择后重试；
- 没有候选时 SHALL 按尚未创建原生会话处理，在所选端开始新对话。

恢复后的会话 SHALL 仍是同一个混合会话，`state` 为 `active`，可以继续切换。

#### Scenario: 终端直接使用后的归档恢复

- **WHEN** Kimi 混合会话只在 TUI 中使用、尚未切到聊天便关闭，记录没有 agent 会话 ID，但原 TUI 运行期间只产生一个原生会话
- **THEN** 恢复采用该原生会话 ID，终端显示此前的对话，不把恢复当成新会话

#### Scenario: 无 ID 记录有多个候选

- **WHEN** 从终端开始的归档记录没有 agent 会话 ID，其创建时间后有多个同目录原生会话被更新
- **THEN** 恢复返回 409 `session_ambiguous` 与候选列表，用户选择后以 `agentSessionId` 重试

#### Scenario: 恢复到终端

- **WHEN** 用户在工作树的“已归档”区对一条已中断的记录选择“恢复到终端”
- **THEN** 会话以原 ID 出现在运行中列表，`view` 为 `terminal`，TUI 显示此前的对话

#### Scenario: agent 会话已被删除

- **WHEN** 记录中的 agent 会话 ID 已在 agent 中被删除，用户选择恢复
- **THEN** 服务端返回 409，界面列出可选的候选会话，用户也可以放弃恢复

#### Scenario: 恢复运行中的会话

- **WHEN** 客户端对一个 `state` 为 `active` 的会话请求恢复
- **THEN** 服务端返回 409，`reason` 为 `not_archived`，会话不变

### Requirement: 启动配置被修改或删除

argv SHALL 取自记录中的快照；环境变量 SHALL 在恢复时按记录的启动配置 ID 重新读取。

配置已被删除时，恢复请求 SHALL 返回 409 `config_missing`。客户端以 `{confirmWithoutEnv: true}` 再次提交后，系统 SHALL 不带配置中的环境变量完成恢复。界面 SHALL 提示“将不带配置中的环境变量”。

#### Scenario: 配置已删除

- **WHEN** 原启动配置已被删除，用户选择恢复到聊天
- **THEN** 界面先提示将不带环境变量并请求确认，确认后完成恢复

### Requirement: 移除记录

`DELETE /api/sessions/{id}?forget=1` SHALL 删除会话的混合会话记录，SHALL NOT 删除 agent 的会话库。对 `closed` 或 `interrupted` 的会话，系统 SHALL 直接删除记录；对 `active` 的混合会话，系统 SHALL 先按“关闭混合会话”的流程关闭，再删除记录。删除后，
该会话 SHALL NOT 再出现在任何状态的列表中，`GET /api/sessions/{id}` SHALL 返回 404。系统 SHALL NOT 提供 `DELETE /api/hybrid-sessions/{id}`。UI 中该操作 SHALL 称为“删除记录”，且 SHALL 只对已归档会话提供。

#### Scenario: 移除

- **WHEN** 用户对一条已关闭的记录选择“删除记录”并确认
- **THEN** 记录从所在工作树的“已归档”区消失；在 agent 的 TUI 中仍可以用其自身的恢复参数打开该会话

### Requirement: 可恢复记录的列表

`GET /api/sessions?state=archived` SHALL 返回所有 `closed` 与 `interrupted` 的混合会话，按 `archive.updatedAt` 倒序排列。每一项 SHALL 是会话信息（见 `session-surface`），记录摘要的内容由以下字段表达：

- ID、创建名称（`name`）、当前会话标题（`title`）、档案（`agent.name`）、cwd、所在视图（`view`）、状态（`state`）、更新时间（`archive.updatedAt`）与中断时间（`archive.interruptedAt`）；
- 中断前的状态（`archive.activity`），用于提示“上一轮可能未完成”；
- 启动配置是否仍存在（`archive.configMissing`）；
- 工作区关联快照，以会话信息的 `workspace` 字段表达（含仓库 ID 与工作树 ID），没有快照时为 `null`。

该列表 SHALL NOT 包含环境变量名或值。系统 SHALL NOT 提供 `GET /api/hybrid-sessions`。

首页 SHALL 按 `workspace-overview` 的“已归档”规则在所属工作树中展示这些会话。每条记录 SHALL 优先显示记录中的当前会话标题，旧记录没有标题时回退到创建名称，并提供“恢复到聊天 / 恢复到终端 / 删除记录”三个操作。会话列表事件涉及混合会话（包括 `removed`）时，首页 SHALL 重新获取该列表。

#### Scenario: 首页分组

- **WHEN** 同一工作树有一条已关闭和一条已中断的记录
- **THEN** 该工作树的“已归档”区折叠显示数量 2 并标出 1 条已中断，展开后两条记录分别标注“已关闭”和“已中断”，并各有三个操作

#### Scenario: 保留会话标题

- **WHEN** agent 或终端更新了会话标题，随后会话关闭或中断
- **THEN** 记录保存更新后的标题，“已归档”区显示该标题

#### Scenario: 摘要包含工作区关联

- **WHEN** 一条已关闭记录的会话曾关联 `feature-x` 工作树
- **THEN** `GET /api/sessions?state=archived` 中该会话的 `workspace` 为该工作树的仓库 ID 与工作树 ID，且不出现环境变量
