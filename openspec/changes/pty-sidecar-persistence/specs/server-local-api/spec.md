# Spec Delta

## MODIFIED Requirements

### Requirement: 接口范围

本机套接字 SHALL 提供与 TCP 监听完全相同的 `/api/*` 与 `/ws/*` 接口（语义、请求与响应格式、WebSocket 帧均相同），并额外提供以下接口；`/local/*` SHALL NOT 在 TCP 监听上提供（返回 404）：

- `GET /local/v1/status`：返回状态对象，字段与 `cli-server-control` 的状态 JSON 契约 v1 相同（`record` 为 `true`），其中 `drift` 由服务端重新读取配置文件计算；
- `POST /local/v1/shutdown`：请求体为可选的 `{"force": bool, "killSessions": bool}`；启动方为 `systemd` 或 `launchd` 且未设 `force` 时 SHALL 返回 409 及管理命令提示（含加 `force` 与 `killSessions` 的说明）；否则 SHALL 返回 202 并包含可选 `preservedSessions`（分离保活的 Sidecar 会话数）。
  `killSessions` 为 `false` 或省略时 SHALL 默认分离保活 `ptyd` 后退出，`killSessions` 为 `true` 时 SHALL 并行终止全部托管会话再退出；
- `GET /local/v1/token`：配置了 Token 时返回 `{"token": "<Token>"}`，否则返回 404。

`/local/v1/*` 的响应 SHALL 为 JSON，错误使用现有 `{"error": "..."}` 格式；该接口版本内 SHALL 只增加可选字段，不兼容变更 SHALL 使用新的路径版本。服务端 SHALL NOT 在日志中记录 `/local/v1/token` 的响应内容。

#### Scenario: TCP 上不可用

- **WHEN** 客户端经 TCP 携带正确 Token 请求 `/local/v1/token`
- **THEN** 返回 404

#### Scenario: 本机停止

- **WHEN** 由用户手动启动的 WebMux 托管着运行中的 `sidecar` 终端，收到本机 `POST /local/v1/shutdown`（未设 `killSessions`）
- **THEN** 返回 202 与 `preservedSessions`，`webmux serve` 分离 `ptyd` 后退出，运行时记录与本机套接字被删除，终端子进程继续存活

#### Scenario: 本机停止并清理会话

- **WHEN** 由用户手动启动的 WebMux 收到本机 `POST /local/v1/shutdown` 与 `{"killSessions": true}`
- **THEN** 返回 202，所有托管会话与 `ptyd` 进程清理完成后 `webmux serve` 退出

#### Scenario: systemd 实例拒绝停止

- **WHEN** 由 systemd 启动的 WebMux 收到不带 `force` 的本机停止请求
- **THEN** 返回 409，提示使用 `systemctl --user stop webmux`，服务继续运行

### Requirement: 会话内进程的限制

服务端 SHALL 识别来自 WebMux 会话内部的本机连接（对端进程属于某个会话的进程树，或在 Linux 上携带会话标识环境变量）。
对于经 `webmux ptyd` 托管或重启后重新接管的会话，服务端 SHALL 将 `ptyd` 握手上报的 `ptydPID` 与 `ChildPID` 一并纳入会话进程树索引，使被 `ptyd` subreaper 收养的孤儿进程同样受会话内隔离与父会话归属约束（进程列表与端口扫描仍仅以 `ChildPID` 为根）。
对这类连接，`POST /local/v1/shutdown` 与 `GET /local/v1/token` SHALL 返回 403；其余接口（包括创建会话、列出会话、附着终端）SHALL 照常可用。

macOS 无法读取其他进程环境，识别 SHALL 以进程树为准，并接受已脱离会话进程树的后台进程无法被识别这一限制。

#### Scenario: 会话中的 agent 取 Token

- **WHEN** WebMux 会话中运行的程序请求本机 `/local/v1/token`
- **THEN** 返回 403

#### Scenario: 重启接管后会话内进程及孤儿仍受限制

- **WHEN** 普通终端会话经服务重启被新 `webmux serve` 接管，该终端内进程或其剥离环境变量后被 `ptyd` 收养的孤儿进程请求 `/local/v1/token` 或 `/local/v1/shutdown`
- **THEN** 服务端识别对端归属该会话并返回 403

#### Scenario: 会话中启动兄弟会话

- **WHEN** WebMux 会话中运行的程序通过本机套接字请求 `POST /api/sessions`
- **THEN** 新会话按正常规则创建并记录正确的父会话 ID
