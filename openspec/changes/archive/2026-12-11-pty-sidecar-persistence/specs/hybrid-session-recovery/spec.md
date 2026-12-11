# Spec Delta

## MODIFIED Requirements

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
