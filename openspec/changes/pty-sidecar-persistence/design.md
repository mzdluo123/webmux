# Design

## Context

参见 [proposal.md](proposal.md) 的背景说明。实现受以下既有代码与守卫约束：

- `internal/session/pty_run.go` 将 `*exec.Cmd`、PTY 描述符与 `*RingBuffer` 绑定在 `serve` 内；`AttachClient`/`ReadOutput`/`Buffer` 在 `s.mu` 内读取 `RingBuffer`。
- `cmd/webmux/main.go` 停服先 `cancel()`（触发 `Session.Detach` 清空 `s.control`）、再停 HTTP 释放 TCP、最后才在 `rt.close` 释放 `run/server.json.lock`；`features.open` 中的 `artifacts.Start`、`push.New`、`hybrid.New`、`workspace.New` 依赖启动顺序。
- `web/embed.go` 与 `internal/api/static.go` 在包级 `init()` 解析前端 ZIP；`cmd/webmux/dispatch.go` 入口即构造命令注册表。
- `internal/service/render.go`、`deploy/linux/webmux.service`、`deploy/webmux.service` 为 `KillMode=mixed`；`deploy/com.webmux.plist` 与 `render.go` 无 `AbandonProcessGroup`；`internal/service/service.go` 的 macOS 重启在 `launchctl bootout` 后不等待直接 `bootstrap`。
- `internal/archtest` 强制 R0–R11（含 R1 禁止 `client` 导入 `service`、R9 禁止 `service` 调用 `json.Marshal`）、文件行数 ≤ 499 行与 `checkDomainWriters`（禁止 `internal/runtime` 新增未白名单的裸文件写删）。

## Goals / Non-Goals

**Goals:**

- 在单 Go 二进制、零外部依赖前提下，使 Linux 与 macOS 普通 PTY 会话在 `webmux serve` 正常重启、升级或崩溃后持续运行，浏览器重连无清屏增量续接。
- 保持既有外部 HTTP/WS 协议、控制端归属、提交幂等、同 UID 与会话内 403 安全边界及跨版本滚升兼容。
- 保持 `inproc` 后端完整服务于 Windows 原生 ConPTY、单元测试与应急回退。

**Non-Goals:**

- Phase 1 不覆盖混合会话 `SideTUI` 跨重启接管（混合会话 `shell` 固定走 `localBackend`，停服仍结束其进程组；协议预留 `kind` 字段供 Phase 3 扩展）。
- Phase 1 不实现 Web UI 一键平滑重启按钮、自动更新自重启策略与托盘/更新横幅新文案（Phase 2 交付）。
- Phase 1 不实现原生 `webmux attach` 的断线自动重连与偏移续接（重启时断开退出码 1，会话存活可手动重附着），也不持久化手动创建的端口转发规则。
- 不支持跨机器重启/用户注销恢复，不覆盖 Windows 原生 ConPTY 的 Sidecar 持久化。

## Decisions

### D1：每会话独立 `webmux ptyd`、共享内核拆分与内存控制

- **拓扑选型**：每普通 PTY 会话一个独立 `webmux ptyd`，避免单状态目录聚合 daemon 的“自身升级仍断全部终端”死锁与单点故障，且每个 `ptyd` 独立调用 Linux `PR_SET_CHILD_SUBREAPER` 精准收割本会话孤儿。
- **包分层拆分（规避 R1/R9 与循环依赖）**：
  - `internal/ptycore`（`shared` 层）：承载按需倍增 `RingBuffer`（初始 64 KiB，上限 `ScrollbackBytes`）、`pollablePTY`/`startPTY`/`writeTerminal`、`cleanupProcesses`/`reapAdopted`、轻量探针扫描器（`OSC 7501;?` 与 `CSI c` DA1）与 `submissionLog`。
    仅依赖 stdlib、`creack/pty`、`x/sys/unix`、`internal/procpeek`，不依赖 `vtpreview`/`session`。
  - `internal/ptyproto`（`shared` 层）：承载全部 `v1` 帧编解码（所有 `encoding/json` 集中在此，规避 `service` 层 R9 违规）及轻客户端（供 `internal/session` 与 `client` 层的 `internal/client/stop.go` 共用，满足 R1）。
  - `internal/ptyd`（`service` 层）：托管单会话生命周期与 Unix 套接字服务端，仅由 `cmd/webmux` 装配。
- **启动开销与内存控制**：
  - 将 `web/embed.go` 的 `Assets` 与 `internal/api/static.go` 的 `staticBuild` 改为 `sync.OnceValues` 懒加载，避免 `ptyd` 在包级 `init()` 解析前端 ZIP；
  - 在 `cmd/webmux/dispatch.go` 构造 `commandRegistry()` 之前直接拦截 `args[0] == "ptyd"`；
  - `serve` 派生 `ptyd` 时在 `cmd.Env` 注入 `GOMAXPROCS=1`、`GOGC=50`、`GOMEMLIMIT=<ScrollbackBytes+16MiB>`。

### D2：私有管道启动握手与 `ptyd` 信号/生命周期

- **启动传参（防凭据泄露与误杀）**：`serve` 通过私有匿名 `stdin` 管道一次性写入启动 JSON（含子进程完整 `env`、`argv`、`cwd`、`id`、`generation`、`cols`/`rows`、`scrollbackBytes`、`programStatus`、`attentionPolicy`、`submitDelay`），命令行仅传非敏感固定参数（如 `webmux ptyd --spec-stdin`）。
  严禁把会话 `env` 写入 `argv`、临时文件或 `ptyd` 自身 `cmd.Env`（避免泄露密钥与 `CleanupOrphan` 误杀 `ptyd`）。
- **同步就绪回执**：`ptyd` 读完 `stdin`、完成套接字监听与 PTY 子进程启动后，经 `stdout` 管道输出单行 JSON 回执（`ok`/`error`/`ptydPid`/`childPid`/`childIdentity`/`socketPath`），随后关闭管道并将 fd `0/1/2` 重定向至 `/dev/null`。
  `ptyd` 自身工作目录固定为 `/` 或 `stateDir`（不绑定会话 `cwd`，避免 24h 驻留锁住用户 worktree）。
- **信号与回收**：`ptyd` 忽略 `SIGPIPE`/`SIGHUP`，捕获 `SIGTERM` 清理子进程组并删除套接字；启动 15 秒内未完成首次创建方 `Hello` 则自清退出；子进程退出且无主控连接超过 24 小时自动清理退出（有主控连接时暂停计时）。
  `serve` 派生 `ptyd` 统一经 `startChild` 登记并在后台 `cmd.Wait()` + `releaseLeader`，避免 macOS 僵尸进程及与 Linux `reapAdopted` 竞态。

### D3：`v1` 协议、有界背压、`s.mu` 无锁外拉与侧信道摘要

- **帧协议**：8 字节大端序帧头 `[version:1][type:1][flags:2][length:4]` + `payload`。数据面传偏移与原始字节，控制面传容错 JSON（忽略未知可选字段）。
- **有界背压与运行期自愈**：`ptyd` 的 PTY 读取循环只写 `RingBuffer`、做轻量探针扫描并发 1 缓冲唤醒信号；独立单写者 goroutine 按 `sentOffset` 游标从 `RingBuffer` 拉取区间写向套接字（带写超时）。
  若 `sentOffset < ring.Start` 或写超时，`ptyd` 主动断开慢 `serve` 而不阻塞 PTY；`ptydBackend` 在运行期遇断连自动重连并重新 `AttachStream` 续接/降级同步。
- **避免 `s.mu` 锁内阻塞 I/O**：`serve` 不镜像第二份 2 MiB `RingBuffer`，仅在 `s.mu` 内缓存 `ringStart`/`ringEnd`（供 `waitQuiet` 等轻查询）。
  `AttachClient`、`ReadOutput`、`Buffer` 先在**锁外**经 `ptyd` 拉取 `[from, end]` 切片，再回锁内登记订阅者并按块偏移去重拼接期间到达的实时帧。
- **自动应答与侧信道状态保真**：
  - `ptyd` 内置轻量扫描器（跨块状态机，跳过 DCS/APC 内部），仅在 `programStatus=true` 时应答 `OSC 7501;?`，仅在 `!everAttached` 时应答初始 `DA1`（`\x1b[?1;2c`），先于 `Output` 入队并在 `inputGate` 内优先写出。
    同时由 `ptyd` 持有 `lastActiveAt`、`everAttached`、`repaintTimer`（100ms 宽缩恢复）与带 `delayMs` 的原子 `Submit`。
  - `serve` 在侧信道状态变化时通过 `UpdateMeta` 向 `ptyd` 内存同步轻量摘要与 `syncedOffset`。
    摘要覆盖 `userTitle`、`labels`、`parentId`、`controller`、`oscTitle`、`reportedCwd`、`attention`、`unread`、`programRecord`、`structured`、`identity`、`colorSchemeReports`、`bracketedPaste`、持久模式位与 `attentionPolicy`。
  - 接管时 `serve` 先恢复摘要，再用禁用 `Probe`/`primaryAttrs`/`Bell`/`Notify`/`DoneDelay` 的专用只读重建处理器重建 `vtpreview.Preview`，最后仅对 `> syncedOffset` 的离线增量做无副作用追平，防止重燃历史 `Attention` 或误发 Web Push。

### D4：套接字路径、单主控防脑裂与会话内 403 边界

- **路径与 macOS 回退**：按目录级最大文件名长度一次性为 `state_dir` 选定 PTY 套接字目录，普通会话主文件名为 `<id>.sock`（省 17 字节）。
  优先 `<state_dir>/run/pty/`（`0700`，套接字 `0600`）；超 `sun_path` 上限（macOS 103 字节）依次回退 `$XDG_RUNTIME_DIR/webmux/<stateHash>/p/`、macOS `$TMPDIR/webmux-<uid>/<stateHash>/p/` 或 `/tmp/webmux-<uid>/<stateHash>/p/`（均校验 `0700`、非符号链接与属主 UID）。
- **防跨会话劫持与内核身份校验**：`ptyd` 接受连接前用 `runtime.PeerCred` 取得内核 `peerPID` 与有效 UID，拒绝跨 UID、拒绝 `peerPID <= 0 || peerPID == os.Getpid()`，并在 Linux 拒绝携带**任意非空 `WEBMUX_SESSION_ID`** 的对端。
  同时调用 `procpeek.TreeOwner(table, peerPID, os.Getpid(), map[int]string{childPID: id})` 拒绝本会话进程树及被 `ptyd` 收养的孤儿；主控身份以 `ptyd` 现算 `runtime.ProcessIdentity(peerPID)` 为准。
- **维持 `serve` 会话内 403 隔离**：`ptyd` 在 `Welcome` 同时上报 `ptydPID` 与 `ChildPID`。
  `Manager.ProcessSession` 将 `ptydPID -> sessionID` 与 `ChildPID -> sessionID` 一并加入 `leaders`，拦截被 `ptyd` subreaper 收养的孤儿；`RunProcesses()`、`ProcessRoots()` 与 `AwaitingInput()` 仍只使用 `ChildPID`。

### D5：两阶段启动装配、控制权宽限期与停服语义

- **两阶段 `localRuntime` 与紧邻重启重试**：
  - **Phase A**（绑定 TCP 后、`features.open` 前）：尝试取 `run/server.json.lock`；若已绑非零配置端口且遇 `ErrLocked`，短退避重试 1–2 秒跨过旧实例收尾窗口。
    仅持锁主实例确定本机套接字路径、调 `m.SetSocket(path)` 并并行执行 `m.ReattachAll(ctx)`（单连接 2 秒超时，对 `Busy` 重试 2–3 次，自动清理确认已死的 `.pid` 与 `.sock`）。
  - **功能协同**：`ReattachAll` 完成后再执行 `features.open`——`push.New` 自动将接管会话纳入首帧基线；导出 `(*workspace.Service).Reassociate(ctx)` 在开放监听前同步恢复工作树关联。
    `hybrid.New` 的 `recoverAfterRestart` 新增 `skip func(id string) bool` 跳过已接管会话 ID（罕见同 ID 冲突则保留存活 `ptyd` 并跳过该记录自动恢复）；**未持锁降级实例跳过 `ReattachAll`、`artifacts.Start` 初始清扫与 `hybrid` 孤儿清理**，避免误删主实例产物目录。
  - **Phase B**：`api.NewBridge` 完成后绑定本机套接字、写入 `server.json` 并开放 TCP/Unix 监听。若 Phase A 后 `features.open` 失败，`defer` 对已接管 `ptyd` 执行 `Detach`。
- **控制权保留宽限期**：默认停服（`KillSessions=false`）在 `cancel()` 之前先标记全部 `ptyd` 会话进入 `detaching`（禁止 `Session.Detach` 清空 `ptyd` 的 `Controller`），发送 `Detach` 并等待 `DetachAck`（1 秒总上限）。
  接管后若 `s.control != nil && s.controlSub == nil`，启动 12–15 秒宽限期（覆盖前端 8 秒最大退避）：宽限期内阻断观察端抢占与无 `Take` 的 `ResizeScript`，原 `ClientID` 回归立即恢复绑定，超时未归则清空并广播。
- **并行清理与 `stop --kill-sessions`**：`Shutdown(KillSessions=true)` 并行关闭全部 `ptyd` 共享 10 秒预算；`POST /local/v1/shutdown` 202 响应增加可选 `preservedSessions`。
  `webmux stop --kill-sessions` 遇服务管理器时仍要求 `--force` 并给出区分保活与清理的 409 提示，且在信号/强杀回退及服务未运行时均经 `internal/ptyproto` 执行离线 `run/pty/` 清理。
  Windows 托盘在 Phase 1 停止/退出/切发行版时显式传 `killSessions: true`，仅重启走默认分离保活。

### D6：服务管理器隔离与持久化守卫合规

- **Linux `systemd --user`**：`internal/service/render.go`、`deploy/linux/webmux.service`、`deploy/webmux.service` 改为 `KillMode=process`（`Restart=on-failure` 已自动拉起非零退出，暂不孤立追加 `RestartForceExitStatus=75`）。
  仅当检测到 `serve` 运行在 `.service` cgroup 内（`INVOCATION_ID != ""` 或 `/proc/self/cgroup` 命中 `.service`）时，以无超时 `exec.Command` + 父侧 `SysProcAttr{Setsid: true}` 调用 `systemd-run --user --scope --quiet --collect --unit=webmux-pty-<id>.scope`。
  该门控避免污染手动启动与 `go test`，超时仅作用于就绪管道，失败快速回退 `setsid`。
- **macOS `launchd`**：同步在 `internal/service/render.go` 与 `deploy/com.webmux.plist` 加入 `<key>AbandonProcessGroup</key><true/>`。
  `internal/service/service.go` 的 macOS 重启在已加载时改用 `launchctl kickstart -k`（或 `bootout` 后轮询 `launchctl print` 至退出码 `113` 再 `bootstrap`），消除抢锁竞态。
- **持久化守卫合规**：`internal/runtime` 仅新增纯路径计算函数，避免撞上 `checkDomainWriters`。
  套接字创建/删除及纯文本 `.pid`（`<pid> <identityStart>\n`，无 `.json`/`.lock` 后缀）读写封装在 `internal/ptyd` 与 `internal/ptyproto`。
  按精确 `文件|函数|符号` 计数登记到 `persistence_inventory.json` 的 `pty-sidecar-runtime` 例外，并在 `docs/persistence.md` 正文说明（不改动 `statefile.Catalog()` 表格）。

## Risks / Trade-offs

- **存量 macOS plist 或无 `systemd-run` 的旧 systemd 单元**：首次升级重启仍可能由旧配置终止子进程 → 在迁移说明中提示执行 `webmux service install --force` 或 `systemctl --user daemon-reload`；具备 `systemd-run` 的 Linux 自动通过独立 scope 免疫。
- **每会话独立 Go 进程的 RSS 成本**：通过懒加载前端 embed、`GOMAXPROCS=1`、`GOGC=50`、`GOMEMLIMIT` 与 64 KiB 起步按需增长 `RingBuffer` 压缩常驻内存，并在验收中实测 10 会话内存基线。
- **macOS 脱离进程树的后台孤儿无法按环境变量识别**：与 `server-local-api` 现有平台限制一致，在规格中显式记录。
- **自动化测试防泄露**：单测默认 `inproc`，Sidecar 集成测试均在独立 `t.TempDir()` 中运行、剥离测试进程可能继承的 `WEBMUX_SESSION_ID`，并在 `t.Cleanup` 以 `KillSessions=true` 回收全部 `ptyd`。

## Migration Plan

1. 通过配置项 `pty_backend`（`"sidecar"` / `"inproc"`，Linux/macOS 默认 `"sidecar"`，Windows 固定 `"inproc"`）提供即时回退，并在 `internal/config/view.go` 投影其诊断来源。
2. Linux deb/rpm 升级后用户按需执行 `systemctl --user daemon-reload`；使用 `webmux service install` 的 Linux/macOS 用户执行 `webmux service install --force` 刷新单元/plist。
3. 回滚时配置 `pty_backend = "inproc"` 或执行 `webmux stop --kill-sessions`（systemd/launchd 场景加 `--force`）清理全部 Sidecar 后降级旧版，不触及任何业务 JSON 存储格式。
