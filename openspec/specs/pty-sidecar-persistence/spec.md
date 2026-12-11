# pty-sidecar-persistence Specification

## Purpose

定义每会话轻量 PTY Sidecar（`webmux ptyd`）的行为契约：在 Linux 与 macOS 上将普通终端 PTY、环形字节缓冲、输入闸门与子进程树托管在独立脱离主服务 cgroup 的轻量进程中，使 `webmux serve` 正常重启、升级或崩溃恢复后能够扫描并无缝接管存活终端。

## Requirements

### Requirement: 每会话独立 PTY Sidecar 托管

在 Linux 与 macOS 上以 `sidecar` 后端（默认）创建普通终端会话时，系统 SHALL 为该会话启动一个独立的 `webmux ptyd` 进程，不依赖 tmux 或外部守护进程。
每个 `ptyd` SHALL 托管单个普通会话的 PTY master 描述符、子进程树、固定上限环形字节缓冲（默认 2 MiB）、绝对偏移与 `Generation`。
父进程派生 `ptyd` 时 SHALL 设置 `setsid`，`ptyd` 在 Linux 上 SHALL 调用 `PR_SET_CHILD_SUBREAPER` 回收孤儿后代，且自身工作目录不绑定会话 `cwd`。
Windows 原生构建及显式配置 `inproc` 后端的实例 SHALL 继续使用进程内 PTY 托管。

#### Scenario: 创建普通会话启动独立 Sidecar

- **WHEN** 用户在 Linux 或 macOS 默认配置下通过 API 或 `webmux run` 创建两个普通终端会话
- **THEN** 系统中分别运行两个独立的 `webmux ptyd` 进程，各自托管对应子进程与环形缓冲
- **AND** 单个 `ptyd` 异常退出仅导致对应会话结束，另一会话的输出与交互不受影响

#### Scenario: 显式选择进程内回退后端

- **WHEN** 实例以 `inproc` 后端配置启动并创建普通终端会话
- **THEN** 会话在 `webmux serve` 进程内托管 PTY，不启动 `webmux ptyd` 子进程

### Requirement: 私有管道启动握手与敏感环境隔离

`webmux serve` 启动 `ptyd` 时 SHALL 通过私有匿名 `stdin` 管道一次性传入启动 JSON 规格（含子进程完整 `env`、`argv`、`cwd`、`programStatus` 与 `attentionPolicy`），命令行 `argv` MUST NOT 包含会话环境变量，且 MUST NOT 将会话 `env` 写入临时文件或 `ptyd` 自身进程环境。
`ptyd` 完成监听与 PTY 启动后 SHALL 经 `stdout` 管道返回单行就绪或错误回执，随即关闭并重定向 `0/1/2` 至 `/dev/null`。
`ptyd` 启动 15 秒内未完成首次创建方主控握手时 SHALL 自动清理子进程与套接字并退出。

#### Scenario: 含密钥环境变量不进入命令行或磁盘

- **WHEN** 用户携带 `API_KEY=secret-value` 创建普通终端会话
- **THEN** `ptyd` 命令行参数、自身进程环境与状态目录磁盘文件中均不出现 `secret-value`，仅目标 PTY 子进程收到该变量

#### Scenario: 启动失败即时返回错误

- **WHEN** 用户指定不存在的可执行文件创建普通终端会话
- **THEN** `ptyd` 通过就绪管道即时回报失败原因并退出，调用方收到创建失败错误而非等待连接超时

### Requirement: Sidecar 元数据、侧信道摘要与协议兼容

每个 `ptyd` SHALL 持有不可变启动事实（ID、cwd、argv、configId、createdAt、ptydPid、childPid、childIdentity、kind）与运行态状态（cols、rows、lastActiveAt、everAttached、programStatus、attentionPolicy、exitCode）。
每个 `ptyd` 另 SHALL 保留 `serve` 增量同步的轻量侧信道摘要与 `syncedOffset`（含标题、标签、父 ID、控制端、OSC 7 目录、Attention、Unread、程序状态根记录、DEC 2031 与 BracketedPaste）。
`serve` 与 `ptyd` 之间 SHALL 使用显式版本号（`v1`）与定长二进制帧头通信：数据面直接传输原始字节与偏移，控制面忽略未知可选字段以支持新版 `serve` 接管旧版 `ptyd`。

#### Scenario: 侧信道与元数据随重启完整保留

- **WHEN** 用户为普通终端设置自定义标题、标签、未读状态并输出超过 2 MiB 历史后重启 `webmux serve`
- **THEN** 新 `serve` 接管后保留原标题、标签、最后活跃时间、DEC 2031、BracketedPaste、未读与控制端信息，空闲会话不被误判为运行中

#### Scenario: 新版主服务接管旧版 Sidecar

- **WHEN** 旧版 `webmux ptyd` 托管着运行中的普通终端，新版 `webmux serve` 启动并握手 `v1` 协议
- **THEN** 双方完成版本协商并无缝接管输出流、输入与控制操作

### Requirement: Sidecar 套接字路径、权限与单主控安全边界

系统 SHALL 按目录级最大文件名长度一次性为状态目录选定 PTY 套接字目录（`0700`），普通会话套接字名为 `<id>.sock`（`0600`）。
路径优先位于 `<state_dir>/run/pty/`；超平台 `sun_path` 上限时 SHALL 依次回退 `$XDG_RUNTIME_DIR/webmux/<stateHash>/p/` 及 macOS 经 `0700`/属主校验的 `$TMPDIR` 或 `/tmp/webmux-<uid>/<stateHash>/p/`。
`ptyd` 接受连接前 SHALL 以内核 `PeerCred` 校验同有效 UID，拒绝 `peerPID <= 0` 或自身 PID、拒绝本会话进程树及被 `ptyd` 收养的孤儿，并在 Linux 上拒绝携带任意非空 `WEBMUX_SESSION_ID` 的进程；macOS 沿用无法识别已脱离进程树后台进程的平台边界。
同一时刻 SHALL 仅允许一个活跃主控连接，主控身份以 `ptyd` 依据内核 `peerPID` 现算的进程启动标识为准；原主控存活时拒绝新连接。

#### Scenario: 跨用户或任意会话内进程连接被拒绝

- **WHEN** 另一系统用户、本会话内进程或另一 WebMux 会话内进程直接连接某会话的 `ptyd` 套接字
- **THEN** `ptyd` 在读写任何协议帧前立即关闭连接，不返回任何输出或元数据

#### Scenario: 防止双主控同时接管

- **WHEN** 已有活跃 `webmux serve` 持有某个 `ptyd` 的主控连接，第二个进程尝试以主控身份握手
- **THEN** `ptyd` 拒绝第二个连接，原主控的流与输入不受干扰

### Requirement: 有界背压、离线探针应答、提交幂等与驻留窗口

`ptyd` 的 PTY 读取循环 SHALL 仅写入环形缓冲、执行轻量探针扫描并唤醒独立写者，MUST NOT 因主控套接字阻塞而卡住 PTY 读取；主控落后超出环形缓冲或写超时时 `ptyd` SHALL 断开该连接，运行中的 `serve` SHALL 自动重连并重新同步流。
当主服务分离、重启或崩溃时，`ptyd` SHALL 保持 PTY 运行，按 `programStatus` 开关应答 `OSC 7501;?`、在 `!everAttached` 时应答初始 `DA1`，并托管 `repaint` 100ms 定时器、输入串行闸门（10 秒超时取消）及近期提交去重（256 条、30 分钟，含 `delayMs` 原子写入）。
子进程在无主控期间退出时，`ptyd` SHALL 先清理进程组并排空 PTY 再保留退出码与最终缓冲；退出且无主控连接超过 24 小时自动清理套接字并退出。

#### Scenario: 主服务消费缓慢不阻塞子进程输出

- **WHEN** 子进程高速连续输出且主控套接字写入阻塞超时
- **THEN** `ptyd` 断开慢主控连接并继续排空 PTY，`serve` 自动重连并按缓冲边界恢复流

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
若实例已绑定非零配置端口但首次取锁遇到 `ErrLocked`，SHALL 进行短退避重试（1–2 秒）以跨过紧邻重启的旧实例收尾窗口；仍未持锁时降级为仅 TCP 模式且不扫描接管。
扫描与接管 SHALL 在 `push` 初始化及开放 TCP/本机监听之前完成，单连接超时有界（默认 2 秒）且对短暂 `Busy` 重试，并自动清理已确认对应进程不存在的陈旧 `.sock` 与 `.pid` 文件。

#### Scenario: 锁冲突降级实例不抢占 Sidecar

- **WHEN** 状态目录已有持锁主实例运行，第二个 `webmux serve` 以另一端口启动并降级为仅 TCP 模式
- **THEN** 第二个实例不扫描也不接管既有 `ptyd` 套接字，主实例托管的终端不受影响

#### Scenario: 自动清理已失效套接字

- **WHEN** 运行时 PTY 目录残留一个已退出 `ptyd` 留下的陈旧套接字，新 `webmux serve` 启动扫描
- **THEN** 该陈旧套接字及伴随 `.pid` 被清理，其余存活 `ptyd` 正常接管

### Requirement: 原子接管、无副作用重建、控制权宽限期与增量续接

接管存活 `ptyd` 时，系统 SHALL 在 `ptyd` 单把锁内原子捕获环形缓冲区间并注册实时输出流，保持原 `ID`、`Generation` 与绝对偏移连续无缺口；`serve` 读取快照时 MUST NOT 在持有会话互斥锁期间执行阻塞套接字 I/O。
`serve` SHALL 先恢复 `ptyd` 同步的侧信道摘要，再以禁用探针回复、初始 DA1、历史通知与 `DoneDelay` 定时器的只读模式重建屏幕预览并追平 `> syncedOffset` 增量，确保重启不误发历史推送。
重启接管后若存在原控制端 `ClientID` 但尚未重连，系统 SHALL 启动 12–15 秒控制权保留宽限期：宽限期内阻断早到观察端抢占及无 `Take` 脚本 resize，原控制端回归即恢复控制，到期未归则清空并广播。
浏览器携带重启前的 `Generation` 与偏移重连且偏移仍在缓冲内时，SHALL 发送 `mode: "append"` 位置帧仅补发缺失字节；本阶段原生 `webmux attach` 在主服务重启瞬间断连退出，会话继续存活可手动重附着。

#### Scenario: 重启后浏览器增量续接且保留原控制端

- **WHEN** 桌面控制端与手机观察端附着至偏移 `N`，服务重启期间新增 4 KiB 输出，重启后手机观察端早于桌面端 100 毫秒重连，桌面端 2 秒后重连
- **THEN** 首帧会话列表已包含该会话，手机端保持观察不改变 PTY 尺寸，桌面端回归后恢复控制并走 `append` 补发 4 KiB 增量输出

#### Scenario: 重启期间输出超出环形缓冲

- **WHEN** 服务重启期间终端输出超过 2 MiB 导致客户端原偏移被覆盖，随后客户端重连
- **THEN** 服务端发送 `mode: "reset"` 且 `truncated: true` 的位置帧，并触发恢复帧与重绘

### Requirement: 服务管理器进程隔离

Linux 上 `webmux service install` 与软件包 `webmux.service` 单元 SHALL 使用 `KillMode=process`。
仅当 `webmux serve` 处于 systemd `.service` cgroup 且 `systemd-run --user --scope` 可用时，SHALL 经 `--quiet --collect --unit=webmux-pty-<id>.scope` 启动 `ptyd` 以脱离主服务 cgroup（兼容旧 `KillMode=mixed` 单元并避免污染手动启动与测试）；不可用时回退 `setsid`。
macOS 的 `webmux service install` 与 `deploy/com.webmux.plist` SHALL 设 `AbandonProcessGroup` 为 `true`，且 `webmux service restart` SHALL 避免 `bootout`/`bootstrap` 竞态。

#### Scenario: systemd 用户服务重启不中断终端

- **WHEN** WebMux 通过 `webmux.service` 运行并托管活跃普通终端会话，用户执行 `systemctl --user restart webmux`
- **THEN** 新 `webmux serve` 启动后自动接管该终端，子进程 PID 不变，终端保持可交互

#### Scenario: 无 systemd 环境自动回退 setsid

- **WHEN** WebMux 在无 systemd 用户总线的容器或 WSL 环境中启动并创建普通终端会话
- **THEN** `ptyd` 通过 `setsid` 脱离进程组独立运行，`webmux serve` 重启后正常接管

### Requirement: 停服分离、信号处理与显式关闭移除

`webmux serve` 收到 `SIGTERM` 或 `SIGINT` 时 SHALL 先标记 `ptyd` 会话进入分离态（防止连接断开清空 `Controller`），向全部 `ptyd` 发送 `Detach` 并有界等待 `DetachAck`（上限 1 秒）后再退出。
显式清理全部会话（`KillSessions=true`）时 SHALL 并行关闭全部 `ptyd` 并共享 10 秒总超时预算。
`ptyd` SHALL 忽略 `SIGPIPE` 与 `SIGHUP`，并在收到 `SIGTERM` 时清理子进程组与套接字后退出。
用户显式关闭单个会话（`Close`）SHALL 通知对应 `ptyd` 按 `SIGHUP` → 5 秒 → `SIGKILL` 清理子进程树；移除已退出会话（`Remove`）SHALL 通知 `ptyd` 清理套接字并退出。

#### Scenario: 用户显式关闭与移除会话

- **WHEN** 用户在界面或 CLI 中关闭并移除一个由 `ptyd` 托管的普通终端会话
- **THEN** 对应子进程树被清理，移除后其 `ptyd` 进程退出且专属套接字文件被删除
