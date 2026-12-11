# Spec Delta

## Purpose

定义每会话轻量 PTY Sidecar（`webmux ptyd`）的行为契约：在 Linux 与 macOS 上将普通终端 PTY、环形字节缓冲、输入闸门与子进程树托管在独立脱离主服务 cgroup 的轻量进程中，使 `webmux serve` 正常重启、升级或崩溃恢复后能够扫描并无缝接管存活终端。

## ADDED Requirements

### Requirement: 每会话独立 PTY Sidecar 托管

在 Linux 与 macOS 上以 `sidecar` 后端（默认）创建普通终端会话时，系统 SHALL 为该会话启动一个独立的 `webmux ptyd` 进程。
该进程由同一 `webmux` 可执行文件提供，不依赖 tmux 或外部守护进程。
每个 `ptyd` SHALL 托管单个普通会话的 PTY master 描述符、子进程树、环形字节缓冲（默认 2 MiB）、绝对偏移与 `Generation`。
`ptyd` 启动时 SHALL 以 `setsid` 脱离父进程组，并在 Linux 上调用 `PR_SET_CHILD_SUBREAPER` 回收该会话的孤儿后代。
Windows 原生构建及显式配置 `inproc` 后端的实例 SHALL 继续使用进程内 PTY 托管。

#### Scenario: 创建普通会话启动独立 Sidecar

- **WHEN** 用户在 Linux 或 macOS 默认配置下通过 API 或 `webmux run` 创建两个普通终端会话
- **THEN** 系统中分别运行两个独立的 `webmux ptyd` 进程，各自托管对应子进程与环形缓冲
- **AND** 单个 `ptyd` 异常退出仅导致对应会话结束，另一会话的输出与交互不受影响

#### Scenario: 显式选择进程内回退后端

- **WHEN** 实例以 `inproc` 后端配置启动并创建普通终端会话
- **THEN** 会话在 `webmux serve` 进程内托管 PTY，不启动 `webmux ptyd` 子进程

### Requirement: Sidecar 元数据与协议版本兼容

每个 `ptyd` SHALL 持有不可变启动事实（ID、cwd、argv、configId、createdAt、childPid、childIdentity）、轻量可变运行态元数据（cols、rows、userTitle、labels、parentId、controller、exitCode）以及预留的 `kind` 归属字段（本阶段为 `ordinary`）。
`serve` 与 `ptyd` 之间 SHALL 使用显式版本号（`v1`）与定长二进制帧头通信：数据面直接传输原始 PTY 字节与绝对偏移，控制面采用忽略未知可选字段的 JSON 载荷，以支持新版 `serve` 接管旧版 `ptyd`。

#### Scenario: 元数据随重启完整保留

- **WHEN** 用户为普通终端设置了自定义标题与标签并建立控制端，随后重启 `webmux serve`
- **THEN** 新 `serve` 接管后恢复原有标题、标签、尺寸、父会话 ID 与最近控制端信息

#### Scenario: 新版主服务接管旧版 Sidecar

- **WHEN** 旧版 `webmux ptyd` 托管着运行中的普通终端，新版 `webmux serve` 启动并握手 `v1` 协议
- **THEN** 双方完成版本协商并无缝接管输出流、输入与控制操作

### Requirement: Sidecar 套接字权限与单主控安全边界

每个 `ptyd` SHALL 在运行时 PTY 目录创建专属 Unix 域套接字（目录 `0700`、套接字 `0600`）。
路径优先位于 `<state_dir>/run/pty/<id>-<gen>.sock`；超过平台 `sun_path` 上限时 SHALL 回退至 `$XDG_RUNTIME_DIR/webmux/<stateHash>/p/<id>.sock`。
接受连接前 SHALL 校验对端有效 UID 与自身一致，并拒绝来自当前会话进程树或带该会话 `WEBMUX_SESSION_ID` 标记的连接。
同一时刻每个 `ptyd` SHALL 仅允许一个活跃 `serve` 主控连接（握手携带 PID 与进程启动标识）；原主控存活时 SHALL 拒绝新连接。

#### Scenario: 跨用户或会话内进程连接被拒绝

- **WHEN** 另一系统用户进程或当前终端会话内运行的脚本直接连接该会话的 `ptyd` 套接字
- **THEN** `ptyd` 在读写任何协议帧前立即关闭连接，不返回任何输出或元数据

#### Scenario: 防止双主控同时接管

- **WHEN** 已有活跃 `webmux serve` 持有某个 `ptyd` 的主控连接，第二个进程尝试以主控身份握手
- **THEN** `ptyd` 拒绝第二个连接，原主控的流与输入不受干扰

### Requirement: 离线保活、探针应答与提交幂等

当 `webmux serve` 发送 `Detach`、正常重启或崩溃导致连接断开时，`ptyd` SHALL 保持 PTY 与子进程继续运行，持续写入环形缓冲并推进绝对字节偏移。
无主控期间，`ptyd` SHALL 保持对 `OSC 7501;?` 能力查询的即时应答，并持有输入串行闸门（单次写入上限 10 秒，支持取消）与近期提交去重记录（最近 256 条、30 分钟）。
子进程在无主控期间退出时，`ptyd` SHALL 按既有顺序完成进程组清理与 PTY 排空并保留退出码与最终缓冲；退出后超过无主控驻留上限（默认 24 小时）仍无主控连接时 SHALL 自动清理套接字并退出。

#### Scenario: 主服务崩溃期间长任务持续输出

- **WHEN** 普通终端会话持续打印输出，`webmux serve` 被 `SIGKILL` 结束并在 3 秒后重新启动
- **THEN** 子进程 PID 保持不变，离线期间产生的输出完整保留在 `ptyd` 环形缓冲中，无字节丢失

#### Scenario: 主服务离线期间子进程自然退出

- **WHEN** `webmux serve` 离线期间会话子进程以退出码 0 结束，随后 `webmux serve` 重新启动
- **THEN** 新 `serve` 接管后该会话显示为已退出且退出码为 0，打开终端可查看退出前输出

#### Scenario: 跨重启重复提交不二次写入

- **WHEN** 客户端提交草稿 ID `sub-1` 写入完成后服务重启，客户端重连并再次发送或查询 `sub-1`
- **THEN** 系统返回既有 `written` 状态，不向 PTY 重复写入内容

### Requirement: 启动持锁扫描与陈旧套接字清理

只有成功取得 `<state_dir>/run/server.json.lock` 运行时锁的 `webmux serve` 实例 SHALL 扫描运行时 PTY 目录并接管存活 `ptyd`。
扫描与接管 SHALL 在开放 TCP 监听与本机 API 监听之前完成，且单连接超时 SHALL 有界（默认 2 秒），避免单个异常套接字阻塞启动。
对无法连接（如 `ECONNREFUSED`）且可确认对应 `ptyd` 进程已不存在的陈旧套接字，扫描过程 SHALL 自动清理。

#### Scenario: 锁冲突降级实例不抢占 Sidecar

- **WHEN** 状态目录已有持锁主实例运行，第二个 `webmux serve` 启动并降级为仅 TCP 模式
- **THEN** 第二个实例不扫描也不接管既有 `ptyd` 套接字，主实例托管的终端不受影响

#### Scenario: 自动清理已失效套接字

- **WHEN** 运行时 PTY 目录残留一个已退出 `ptyd` 留下的陈旧套接字，新 `webmux serve` 启动扫描
- **THEN** 该陈旧套接字被清理，其余存活 `ptyd` 正常接管

### Requirement: 原子接管、无副作用重建与增量续接

接管存活 `ptyd` 时，系统 SHALL 在 `ptyd` 单把锁内原子捕获环形缓冲区间并注册实时输出流，保持原 `ID`、`Generation` 与绝对字节 `Offset` 连续无缺口。
`serve` SHALL 使用拉取的快照以无副作用回放模式重建 `OSCScanner` 与 `vtpreview.Preview`（恢复标题、屏幕预览与 DEC 2031 状态，不触发探针回复或历史推送通知）。
客户端携带重启前的 `Generation` 与 `Offset` 重连且偏移仍在缓冲范围内时，系统 SHALL 发送 `mode: "append"` 位置帧仅补发缺失字节；偏移已被覆盖时 SHALL 沿用 `reset` + `RecoveryFrame` + `repaint`。

#### Scenario: 重启后浏览器增量续接零清屏

- **WHEN** 浏览器已附着普通终端至偏移 `N`，服务重启期间终端新增输出 4 KiB，新 `serve` 启动后浏览器携带原 `Generation` 与偏移 `N` 重连
- **THEN** 首帧会话列表已包含该会话，终端连接收到 `mode: "append"` 位置帧及 4 KiB 增量输出，终端不清屏且控制权与标题保持一致

#### Scenario: 重启期间输出超出环形缓冲

- **WHEN** 服务重启期间终端输出超过 2 MiB 导致客户端原偏移被覆盖，随后客户端重连
- **THEN** 服务端发送 `mode: "reset"` 且 `truncated: true` 的位置帧，并触发恢复帧与重绘

### Requirement: 服务管理器进程隔离

Linux 上 `webmux service install` 与软件包提供的 `webmux.service` 单元 SHALL 使用 `KillMode=process`，并配置 `RestartForceExitStatus=75`。
当运行环境中 systemd 用户总线与 `systemd-run --user --scope` 可用时，启动 `ptyd` SHALL 优先将其放入独立 transient scope，使存量旧 `KillMode=mixed` 单元重启时也不会按 cgroup 终止已逃逸的 `ptyd`；不可用环境 SHALL 自动回退直接 `setsid` 启动。
macOS 上 `webmux service install` 生成的 LaunchAgent plist SHALL 包含 `<key>AbandonProcessGroup</key><true/>`。

#### Scenario: systemd 用户服务重启不中断终端

- **WHEN** WebMux 通过 `webmux.service` 运行并托管活跃普通终端会话，用户执行 `systemctl --user restart webmux`
- **THEN** 新 `webmux serve` 启动后自动接管该终端，子进程 PID 不变，终端保持可交互

#### Scenario: 无 systemd 环境自动回退 setsid

- **WHEN** WebMux 在无 systemd 用户总线的容器或 WSL 环境中启动并创建普通终端会话
- **THEN** `ptyd` 通过 `setsid` 脱离进程组独立运行，`webmux serve` 重启后正常接管

### Requirement: 停服分离与显式关闭移除

`webmux serve` 收到 `SIGTERM` 或 `SIGINT` 时 SHALL 默认向全部 `ptyd` 发送 `Detach` 并退出，保持普通终端持续运行。
用户显式关闭单个会话（`Close`）SHALL 通知对应 `ptyd` 按既有 `SIGHUP` → 5 秒 → `SIGKILL` 流程清理子进程树。
用户移除已退出会话（`Remove`）SHALL 通知对应 `ptyd` 清理套接字并退出。

#### Scenario: 用户显式关闭与移除会话

- **WHEN** 用户在界面或 CLI 中关闭并移除一个由 `ptyd` 托管的普通终端会话
- **THEN** 对应子进程树被清理，移除后其 `ptyd` 进程退出且专属套接字文件被删除
