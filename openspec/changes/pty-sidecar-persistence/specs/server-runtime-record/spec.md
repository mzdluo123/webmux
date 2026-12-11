# Spec Delta

## MODIFIED Requirements

### Requirement: 记录生命周期与单实例

服务端在其整个生命周期内 SHALL 持有运行时子目录中的独占文件锁。若锁已被另一个存活实例持有（且紧邻重启短退避重试后仍未释放），后启动的实例 SHALL 照常提供服务，但 SHALL NOT 覆盖已有记录，并 SHALL 在日志中警告“状态目录已被另一实例使用，运行时记录未写入”。

服务端正常退出（含 SIGTERM/SIGINT）时 SHALL 在会话分离或清理完成后删除自己写入的记录。异常终止遗留的记录 SHALL 能被读取方通过 PID 与进程启动标识判定为失效；下一个获得锁的实例 SHALL 覆盖失效记录。

#### Scenario: 正常退出

- **WHEN** 运行中的 WebMux 收到 SIGTERM 并完成会话分离或清理退出
- **THEN** 运行时记录文件不再存在

#### Scenario: 遗留记录

- **WHEN** WebMux 被 SIGKILL 结束后，系统中另一个进程恰好复用了同一 PID
- **THEN** 读取方判定该记录失效，不把那个进程当作 WebMux；再次启动 WebMux 会覆盖该记录

#### Scenario: 同一状态目录两个实例

- **WHEN** 第一个实例运行中，用户以相同状态目录、不同端口再启动一个实例
- **THEN** 第二个实例正常提供终端服务，记录仍指向第一个实例，第二个实例日志中有警告
