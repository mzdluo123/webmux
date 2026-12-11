# Design

## Context

参见 [proposal.md](proposal.md) 的背景说明。当前实现约束如下：

- `internal/session/pty_run.go` 将 `*exec.Cmd`、PTY master 描述符（`*os.File` / `*conptyTerminal`）与 `*RingBuffer` 直接绑定在 `webmux serve` 进程内，`Manager.Shutdown` 停服时逐一关闭进程组。
- `cmd/webmux/main.go` 先创建 `session.Manager` 与各功能服务，最后才调用 `startRuntime` 取得 `run/server.json.lock` 并监听本机套接字；同时 `artifacts.Start` 会在启动时清扫非存活会话目录，`hybrid.New` 会清理残留孤儿进程组。
- `internal/service/render.go` 与 `deploy/linux/webmux.service` 使用 `KillMode=mixed`，macOS LaunchAgent 未设置 `AbandonProcessGroup`，导致服务管理器重启时一并清杀子进程。
- `internal/archtest/layers_test.go` 强制单向分层（`cmd` → `controller` → `service` → `shared`），`make persistence-check` 强制所有文件/锁写入登记在持久化清单中。

## Goals / Non-Goals

**Goals:**

- 在不引入外部依赖（无 tmux、单 Go 二进制）的前提下，使 Linux 与 macOS 的普通 PTY 会话在 `webmux serve` 正常重启、升级或崩溃后持续运行并无缝重接。
- 保持既有浏览器/CLI 外部协议、增量续接（`Generation` + 绝对字节 `Offset`）、控制端归属、提交幂等去重与同 UID / 会话内安全边界完全一致。
- 保证新版 `serve` 能平滑接管旧版 `ptyd`，实现零停机滚升。
- 保持 `internal/session` 对 `inproc` 后端（Windows 原生 ConPTY、单元测试、显式回退）的完整兼容。

**Non-Goals:**

- 本变更不覆盖混合会话 `SideTUI` 跨重启接管（Phase 3 独立交付，仅预留协议 `kind` 字段与防误杀护栏）。
- 本变更不交付 Web UI 一键平滑重启按钮或自动更新自重启策略（Phase 2 独立交付）。
- 本变更不支持跨机器重启或操作系统注销恢复，也不覆盖 Windows 原生 ConPTY 的持久化 Sidecar。

## Decisions

### D1：每会话独立 `webmux ptyd` 进程（Per-Session Sidecar）

- **选择**：每个普通 PTY 会话对应一个独立的 `webmux ptyd` 进程，托管 1 个 PTY、1 个 `RingBuffer` 与至多 1 条 `serve` 主控连接。
- **依据**：
  1. **零升级死锁**：若采用单状态目录聚合 daemon，升级 daemon 自身协议或修 bug 时仍会中断全部终端；每会话 Sidecar 允许旧会话留在旧 `ptyd`、新会话用新 `ptyd`，由版本化协议自然滚升。
  2. **故障隔离**：单个会话异常或 OOM 的影响半径固定为 1。
  3. **精确孤儿回收**：每个 `ptyd` 自身在 Linux 调用 `PR_SET_CHILD_SUBREAPER`，子进程孤儿不会混在共享 `serve` 进程下。
- **替代方案**：单状态目录单例聚合 `ptyd`——虽可省去多进程基础 RSS，但无法优雅解决自身升级不断终端问题且存在单点故障，因此放弃。
- **内存控制**：`cmd/webmux/dispatch.go` 在最早阶段识别 `ptyd` 并直接执行极简入口，跳过配置加载、前端 embed 与业务服务初始化；启动时为 `ptyd` 配置 `GOGC=50` 及 `GOMEMLIMIT`（`ScrollbackBytes + 16 MiB`）。

### D2：最小化 Sidecar 内核，旁路解析留在 `serve`

- **选择**：
  - `ptyd` 持有：PTY master fd、子进程与进程组清理、`RingBuffer` 与绝对 `Offset`、不可变启动元数据、轻量可变运行态元数据（`Cols`/`Rows`、`UserTitle`、`Labels`、`ParentID`、`Controller`、`ExitCode`）、`inputGate`、`submissionLog`（256 条 / 30 分钟）及无主控期间的 `OSC 7501;?` 即时回复。
  - `serve` 持有：HTTP/WS/Relay/P2P/MCP、`Subscriber` 队列与 64 KiB 帧合并、`OSCScanner`、`vtpreview.Preview`、状态机与推送、`workspace`/`codeview`/`artifacts`/`forward`/`hybrid`。
- **依据**：`ptyd` 是跨版本长寿进程，代码面越小、协议越稳；`serve` 接管时拉取 `ptyd` 的 `RingBuffer` 快照并以只读无副作用模式喂给 `OSCScanner` 与 `vtpreview.Preview`，即可在几毫秒内恢复标题、屏幕预览与 DEC 2031 标志。

### D3：`internal/ptyproto` v1 二进制帧协议与单主控互斥

- **帧格式**：8 字节大端序定长帧头 `[version:1][type:1][flags:2][length:4]` + `payload`。
  - 数据面帧（`Output`、`Input`）直接承载偏移与原始字节，避免 JSON/Base64 拷贝开销。
  - 控制面帧（`Hello`/`Welcome`、`AttachStream`、`Resize`、`Repaint`、`UpdateMeta`、`Submit`/`SubmitStatus`、`InputAck`、`Detach`、`Close`、`ForceKill`、`Remove`、`Exited`）使用严格版本化 JSON，解码端忽略未知可选字段以支持跨版本接管。
- **原子回放不变量**：`AttachStream(fromOffset)` 在 `ptyd` 单把锁内完成 `[fromOffset, end]` 切片捕获与实时输出流注册，确保回放片段与后续实时 `Output` 帧之间零缺口、零重复。
- **安全与防脑裂**：
  - 套接字路径复用 `internal/runtime/socket_unix.go` 长度策略：优先 `<state_dir>/run/pty/<id>-<gen>.sock`（目录 `0700`，文件 `0600`），超 `sun_path` 上限时回退 `$XDG_RUNTIME_DIR/webmux/<stateHash>/p/<id>.sock`。
  - 接受连接前用 `runtime.PeerCred` 校验同有效 UID，并检查对端 PID 不在当前会话进程树且无该会话 `WEBMUX_SESSION_ID` 标记。
  - `Hello` 携带主控 `PID` 与 `runtime.Identity`；若当前已有活跃主控且原进程仍存活，`ptyd` 返回忙错误拒绝接管；原主控断开或已死则允许新主控无缝接管。

### D4：`internal/session` 抽象与 `cmd/webmux` 启动时序重构

- **后端抽象**：在 `internal/session` 内抽取 `runBackend` 接口，封装 `Read`/`Write`/`Resize`/`Repaint`/`Snapshot`/`AttachStream`/`Submit`/`UpdateMeta`/`Detach`/`Close`/`ForceKill`/`Remove`/`ChildPID`。现有逻辑保留为 `localBackend`，新增 `ptydBackend`。
- **启动持锁前置**：调整 `cmd/webmux/main.go` 中 `serve()` 的装配顺序：
  1. 先绑定 TCP 监听并尝试获取 `<state_dir>/run/server.json.lock`；
  2. 仅持锁主实例执行 `m.ReattachAll(ctx)`（并行扫描 `run/pty/*.sock`，单连接超时 2 秒，清理 `ECONNREFUSED` 且进程已死的陈旧套接字），并将 `ChildPID` 注入进程归属表；
  3. 再依次打开 `artifacts`（`Sweep` 保留已接管会话目录）、`workspace`（按 `Cwd` 恢复已接管会话的工作树关联）、`hybrid`（跳过已接管会话 ID）、`forward`（恢复端口探测）；
  4. 最后开放 TCP 与本机 Unix 监听，确保重连客户端首帧 `/ws/sessions` 快照完整无闪断。
- **停服语义**：`Manager.Shutdown(ctx, ShutdownOptions{KillSessions: bool})` 区分默认 `Detach`（对全部 `ptydBackend` 发送 `Detach`、对 `localBackend` 保持原清理逻辑）与 `KillSessions=true`（关闭并等待全部 `ptyd` 清理完成）。

### D5：服务管理器双保险进程隔离

- **Linux `systemd --user`**：
  1. `internal/service/render.go`、`deploy/linux/webmux.service`、`deploy/webmux.service` 统一将 `KillMode=mixed` 改为 `KillMode=process`，并添加 `RestartForceExitStatus=75`；
  2. 启动 `ptyd` 时探测用户 systemd 总线与 `systemd-run --user --scope` 可用性（优先尝试 `--unit=webmux-pty-<id>-<gen>.scope --collect`）。
     可用时每个 `ptyd` 逃逸到独立 transient scope cgroup，即使旧 `webmux.service` 仍为 `KillMode=mixed` 也不会按 cgroup 终止已逃逸的 `ptyd`；不可用环境直接回退 `setsid` 派生。
- **macOS `launchd`**：在 `com.webmux.plist` 模板增加 `<key>AbandonProcessGroup</key><true/>`。

### D6：分层与持久化治理合规

- `internal/archtest/layers_test.go`：登记 `internal/ptyproto` 为 `shared` 层、`internal/ptyd` 为 `service` 层；`internal/session` 依赖 `internal/ptyproto` 与 `internal/runtime`，仅 `cmd/webmux` 装配 `internal/ptyd`。
- `internal/archtest/persistence_inventory.json` 与 `docs/persistence.md`：`<state_dir>/run/pty/` 仅含运行时套接字与无锁 PID 辅助标记（非业务持久化 JSON），按 `runtime` 运行时目录例外逐项登记并通过 `make persistence-check`。

## Risks / Trade-offs

- **旧 systemd 单元未更新且系统无 `systemd-run`**：重启仍可能按旧 cgroup 结束子进程 → 在 `webmux service install --force` 文档与后续 Phase 2 状态探测中提示升级服务单元；`systemd-run` 可用环境天然免疫。
- **每会话多一个 Go 进程增加常驻内存**：高会话数场景下每会话约多 4–6 MiB 私有 RSS → 通过精简 `ptyd` 入口、`GOGC=50`、`GOMEMLIMIT` 控制，并在验收中建立 10 会话内存基线。
- **重启窗口高频输出超出 2 MiB 环形缓冲**：无法走 `append` 增量续接 → 沿用既有 `Position{Mode: "reset", Truncated: true}` + `RecoveryFrame` + `repaint` 机制，保持与现有客户端完全兼容。
- **异常强杀残留陈旧套接字文件**：可能累积在 `run/pty/` 目录 → `ReattachAll` 对连接拒绝且确认 PID/Identity 已失效的套接字自动清理；退出后超过 24 小时无主控连接的 `ptyd` 自动自清退出。
- **测试隔离与孤儿清理**：自动化测试若未显式结束 `ptyd` 可能在 CI 留下后台进程 → 所有单元测试默认使用 `inproc` 后端或 `t.Cleanup` 调用 `KillSessions=true` 并在独立 `t.TempDir()` 状态目录中运行。

## Migration Plan

1. 通过配置项 `pty_backend`（支持 `"sidecar"` / `"inproc"`，Linux 与 macOS 默认 `"sidecar"`，Windows 固定 `"inproc"`）提供无损应急回退。
2. 升级部署：deb/rpm 包更新 `/usr/lib/systemd/user/webmux.service`；使用 `webmux service install` 的用户可执行 `webmux service install --force` 刷新用户单元；在具备 `systemd-run --user` 的 Linux 发行版上，新会话无需等待刷新单元即可享受独立 scope 隔离。
3. 回滚策略：配置 `pty_backend = "inproc"` 或执行 `webmux stop --kill-sessions` 清理全部 Sidecar 后降级旧版本，不影响任何持久化 JSON 存储格式。
