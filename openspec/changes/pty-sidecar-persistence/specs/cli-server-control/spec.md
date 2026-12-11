# Spec Delta

## MODIFIED Requirements

### Requirement: 子命令分发与兼容

`webmux` SHALL 按第一个参数分发：

- 无参数，或第一个参数以 `-` 开头：启动服务，行为与本变更前完全相同；
- `serve`：启动服务，接受与无子命令时相同的参数，并额外接受 `--log-file`；
- `start`：后台启动服务，见下文；
- `version`：输出版本，行为不变；
- `status`、`stop`、`bridge`：见下文；
- `config`：见 `cli-config`；
- `run`、`attach`、`ls`、`open`：见 `terminal-session-cli`；
- `ptyd`：内部隐藏子命令，仅由 `webmux serve` 派生以托管单个 PTY Sidecar，不出现在面向用户的常规命令列表中；
- 其他值：向标准错误输出“未知子命令”与可用子命令列表，退出码 2，SHALL NOT 启动服务。

客户端子命令 SHALL 接受 `--config <path>`，配置解析规则（默认路径、缺失文件、显式路径不存在即失败、默认值）SHALL 与服务启动完全一致；客户端据此确定状态目录，进而定位运行时记录与本机套接字。

#### Scenario: 现有 systemd 模板不受影响

- **WHEN** 以 `webmux --config ~/.config/webmux/config.toml` 启动（现有 `deploy/webmux.service` 的写法）
- **THEN** 服务正常启动，与本变更前行为一致

#### Scenario: 未知子命令

- **WHEN** 用户执行 `webmux statsu`
- **THEN** 标准错误提示未知子命令及可用列表，退出码 2，没有进程监听端口

#### Scenario: 隐藏内部子命令不污染顶层帮助

- **WHEN** 用户执行 `webmux help`
- **THEN** 帮助列表不展示内部 `ptyd` 子命令

### Requirement: 停止服务

`webmux stop` SHALL 优先通过本机 API 请求停止（`--force` 对应请求体 `force`，`--kill-sessions` 对应请求体 `killSessions`），随后等待记录中的进程退出（默认 15 秒，可用 `--timeout` 调整）。
本机 API 不可用或无响应时，SHALL 退回到对通过“运行状态判定”校验的进程发送 SIGTERM；任一路径在超时后 SHALL 发送 SIGKILL 并报告“已强制结束”。

默认不传 `--kill-sessions` 时，停止 `webmux serve` SHALL 分离并保留由 `ptyd` 托管的运行中普通终端会话，并在文本输出中提示保留的会话数量及显式清理方式（`webmux stop --kill-sessions`）。
传入 `--kill-sessions` 时，服务端 SHALL 并行终止全部托管会话并清理对应 `ptyd` 与进程组后退出；当服务未运行、或经信号/`SIGKILL` 回退停止后仍存在存活 `ptyd` 时，`webmux stop --kill-sessions` SHALL 通过本机协议扫描并清理这些残留托管会话。

没有有效记录且本机 API 不可用时，不带 `--kill-sessions` 的 `stop` SHALL NOT 向任何进程发送信号；没有运行中实例且无需清理时 SHALL 报告“未运行”并以退出码 0 结束（幂等）。
启动方为 `systemd` 或 `launchd` 时，未传 `--force` 的 `stop`（含 `--kill-sessions`）SHALL 拒绝并提示管理命令及区分保活停服与加 `--force --kill-sessions` 清理的方式，退出码 1；退回到信号路径时也 SHALL 遵守同一规则。

`stop --json` SHALL 输出一个 JSON 对象，包含 `v`、`result`（`stopped` / `killed` / `not-running` / `refused` / `error`）、可选 `message` 以及可选 `preservedSessions`（停止后仍保持运行的 Sidecar 会话数）；服务未运行但 `--kill-sessions` 实际清理了残留 Sidecar 时，`result` SHALL 返回 `stopped`。

#### Scenario: 正常停止

- **WHEN** 由用户手动启动的 WebMux 有 3 个 `sidecar` 普通终端会话，执行 `webmux stop`
- **THEN** `webmux serve` 分离并退出，运行时记录与本机套接字被删除，3 个 `ptyd` 终端继续运行，命令输出提示已保留 3 个会话并退出 0

#### Scenario: 显式清理全部会话

- **WHEN** 由用户手动启动的 WebMux 有 3 个 `sidecar` 普通终端会话，执行 `webmux stop --kill-sessions`
- **THEN** 3 个会话及其 `ptyd` 与子进程树全部结束，随后 `webmux serve` 退出，退出码 0

#### Scenario: 服务未运行时清理残留 Sidecar

- **WHEN** `webmux serve` 已停止但状态目录仍保留 2 个 `ptyd` 会话，执行 `webmux stop --kill-sessions --json`
- **THEN** 2 个残留 `ptyd` 与子进程树被清理，JSON 输出 `result` 为 `stopped` 且退出码 0

#### Scenario: 服务卡死

- **WHEN** WebMux 进程存活但本机 API 无响应，执行 `webmux stop`
- **THEN** 命令退回到发送 SIGTERM，15 秒后仍未退出则强制结束；若携带 `--kill-sessions` 则随后扫描并清理残留 `ptyd`

#### Scenario: systemd 实例

- **WHEN** WebMux 由 systemd 用户服务启动，执行 `webmux stop`
- **THEN** 命令拒绝停止并提示 `systemctl --user stop webmux`，进程继续运行

#### Scenario: 无记录时不误杀

- **WHEN** 配置端口上有一个既无本机 API 也未写记录的 WebMux（旧版本），执行 `webmux stop`
- **THEN** 命令报告找不到可停止的实例，不向任何进程发送信号，退出码 1
