# Spec Delta

## MODIFIED Requirements

### Requirement: 保持终端管理边界

新增仓库关联 SHALL NOT 改变现有终端字节传输、断线后会话存活、回放连续性、退出顺序或慢客户端断开规则。agent 管理 SHALL 使用现有预设/参数/自定义命令和运行/等待/空闲/退出状态，不将等待状态解释为任务完成，也不自动追加 agent 专属 worktree 或 resume 参数。

#### Scenario: 断开并重连 worktree 中的 agent

- **WHEN** 用户关闭浏览器后重新进入某 worktree 会话
- **THEN** 连接回到原 PTY 并回放有界缓冲，不重新启动 agent，不创建新的 worktree

#### Scenario: 退出与移除会话

- **WHEN** agent 正常退出或被用户关闭，随后用户移除其会话记录
- **THEN** 原工作树、分支和其他会话不变，已退出记录只在显式移除前保留；`inproc` 模式下服务重启会清除会话记录，`sidecar` 模式下未移除的存活普通会话在服务重启后保留并恢复工作树关联
