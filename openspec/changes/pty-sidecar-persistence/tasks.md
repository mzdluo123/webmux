# Tasks

## 1. 共享内核、协议与会话后端抽象（Phase 0）

- [ ] 1.1 抽取 `internal/ptycore`（`shared` 层，仅依赖 stdlib、`creack/pty`、`x/sys/unix`、`internal/procpeek`），并登记至 `layers_test.go` 与 `persistence_inventory.json`。
  迁入按需倍增 `RingBuffer`（初始 64 KiB、上限 `ScrollbackBytes`）、PTY 启动与 `pollablePTY`/`writeTerminal`、`cleanupProcesses`/`reapAdopted`、轻量 `OSC 7501;?` + 初始 `DA1` 扫描器与 `submissionLog`。
  验证：运行 `go test -race ./internal/ptycore ./internal/session ./internal/archtest` 与 `make persistence-check` 通过。
- [ ] 1.2 新增 `internal/ptyproto`（`shared` 层）并登记至 `layers_test.go`。
  集中承载全部 `v1` 二进制帧头与容错 JSON 编解码（规避 `service` 层 R9 违规）、启动 `stdin` 规格与 `stdout` 回执结构体，以及可供 `session` 和 `client` 层共用的轻客户端。
  验证：运行 `go test -race ./internal/ptyproto ./internal/archtest`，编解码、未知字段兼容、fuzz 样本与分层守卫通过。
- [ ] 1.3 在 `internal/session` 抽取内部 `runBackend` 接口并将现有进程内 PTY 逻辑重构为 `localBackend`，使 `AttachClient`/`ReadOutput`/`Buffer` 支持锁外拉取快照与锁内偏移拼接。
  验证：运行 `go test -race ./internal/session`，全部重连、输入取消、退出排空及跨平台构建测试通过。
- [ ] 1.4 在 `internal/config`（含 `view.go` 白名单诊断投影）与 `cmd/internal/assemble` 新增 `pty_backend`（`"sidecar"` / `"inproc"`，Linux/macOS 默认 `"sidecar"`，Windows 固定 `"inproc"`）。
  验证：运行 `go test -race ./internal/config ./cmd/internal/assemble`，`TestDiagnosticFieldsCoverConfiguration`、默认值与非法值拒绝测试通过。
- [ ] 1.5 将 `web/embed.go` 的 `Assets` 与 `internal/api/static.go` 的 `staticBuild` 改为 `sync.OnceValues` 懒加载，避免 `ptyd` 在包级 `init()` 解析前端 ZIP。
  验证：运行 `go test -race ./internal/api ./cmd/webmux`，静态资源访问与单测全部通过。

## 2. 轻量每会话 Sidecar（`internal/ptyd` 与 `webmux ptyd`）

- [ ] 2.1 在 `internal/runtime` 新增纯路径解析函数（不含文件写删以符合 `checkDomainWriters`），并在 `persistence_inventory.json` 与 `docs/persistence.md` 正文登记 `pty-sidecar-runtime` 例外。
  按目录级统一判定 `<state_dir>/run/pty/`、`$XDG_RUNTIME_DIR/webmux/<stateHash>/p/` 与 macOS 经 `0700`/属主校验的 `$TMPDIR`/`/tmp/webmux-<uid>/<stateHash>/p/`，例外涵盖套接字与纯文本 `.pid` 文件。
  验证：运行 `go test -race ./internal/runtime && make persistence-check` 通过。
- [ ] 2.2 实现 `internal/ptyd` 核心托管服务并登记至 `layers_test.go`（`service` 层）与 `boundaries_test.go`（每文件 ≤ 499 行）。
  覆盖私有 `stdin` JSON 启动、自身目录不绑定会话 `cwd`、`stdout` 单行就绪回执后重定向 `0/1/2` 至 `/dev/null`、Linux `PR_SET_CHILD_SUBREAPER`、信号处理（忽略 `SIGPIPE`/`SIGHUP`、捕获 `SIGTERM` 清理）与 15 秒首次握手超时。
  同时实现独立写者有界背压（`sentOffset` 游标 + 写超时踢断慢主控）、按 `programStatus`/`everAttached` 应答 `OSC 7501;?` 与初始 `DA1`、`repaint` 100ms 定时器、`lastActiveAt`、轻量侧信道摘要与 24 小时无主控退出驻留超时。
  验证：运行 `go test -race ./internal/ptyd ./internal/archtest`，离线输出、慢主控断开、离线退出、重复提交去重与超时清理测试通过。
- [ ] 2.3 实现 `internal/ptyd` Unix 套接字服务端与安全握手。
  覆盖 `<id>.sock` `0600`、目录 `0700`、`.pid` 标记、内核 `PeerCred` 同 UID 校验、拒绝 `peerPID <= 0` 或自身 PID、拒绝本会话进程树及被 `ptyd` 收养孤儿、Linux 拒绝任意非空 `WEBMUX_SESSION_ID`、现算 `ProcessIdentity` 单主控互斥与原子 `AttachStream` 捕获。
  验证：运行 `go test -race ./internal/ptyd`，跨 UID、跨会话、孤儿进程连接被拒与双主控互斥测试通过。
- [ ] 2.4 在 `cmd/webmux/dispatch.go` 构造 `commandRegistry()` 之前拦截隐藏子命令 `webmux ptyd`，并保持顶层 `webmux help` 不暴露该内部子命令。
  验证：运行 `go test -race ./cmd/webmux -run TestDispatch`，分发与帮助输出测试通过。

## 3. 主服务 `ptydBackend`、两阶段启动接管与功能协同

- [ ] 3.1 在 `internal/session` 实现 `ptydBackend` 与 `Manager.ReattachAll(ctx)`。
  派生侧设 `SysProcAttr{Setsid: true}` + `startChild`/`cmd.Wait()` 防僵尸 + 注入 `GOMAXPROCS=1`/`GOGC=50`/`GOMEMLIMIT`；仅处于 `.service` cgroup 时经无超时 `systemd-run --user --scope --quiet --collect` 逃逸并快速回退 `setsid`。
  实现运行期慢主控断连自动重连、2 秒单连接超时与 `Busy` 重试、死 `.sock`/`.pid` 清理、先恢复侧信道摘要再以只读处理器（禁用探针/DA1/通知/`DoneDelay`）重建 `vtpreview.Preview`、12–15 秒控制权宽限期，并将 `ptydPID` 与 `ChildPID` 一并注入 `ProcessSession`。
  验证：运行 `go test -race ./internal/session`，创建、接管、运行期重连、宽限期、无缺口 `append` 续接与孤儿 `ContainsProcess` 测试通过。
- [ ] 3.2 重构 `cmd/webmux/main.go` 与 `local.go` 为两阶段 `localRuntime`，并扩展停服契约、CLI 与托盘。
  Phase A 在 `features.open` 前取 `run/server.json.lock`（绑非零端口遇 `ErrLocked` 重试 1–2 秒）、设 `WEBMUX_SOCKET` 并执行 `ReattachAll`（中途失败时 `defer` 发送 `Detach`）；Phase B 在 `api.NewBridge` 后开放监听并写 `server.json`。
  默认 `SIGTERM`/停服先标 `detaching` 保活 `Controller` 并等 `DetachAck`（1 秒上限）；`KillSessions=true` 并行关闭全部 `ptyd`（10 秒预算）。
  在 `contract`/`api`/`client`/`cmd/webmux`（含 `commands.go`、`servicecmd.go`）新增 `killSessions`、`preservedSessions`、`webmux stop --kill-sessions`（含 409 提示、信号回退及离线清理）并更新 wire 快照；`internal/tray` 停止/退出/切发行版显式传 `killSessions: true`。
  验证：运行 `go test -race ./internal/api ./internal/client ./internal/tray ./cmd/webmux` 通过。
- [ ] 3.3 适配跨功能启动协同：仅持锁主实例执行 `artifacts.Start` 初始清扫并保留已接管普通会话目录（降级实例跳过清扫）；导出 `(*workspace.Service).Reassociate(ctx)` 在开放监听前同步恢复工作树关联；`hybrid.records.recoverAfterRestart` 新增 `skip` 跳过已接管会话 ID（降级实例跳过清理）。
  验证：运行 `go test -race ./internal/artifacts ./internal/workspace ./internal/hybrid` 通过。

## 4. 服务管理器模板与隔离配置

- [ ] 4.1 更新 `internal/service/render.go`、`deploy/linux/webmux.service`、`deploy/webmux.service` 与 `deploy/com.webmux.plist`：Linux 单元改为 `KillMode=process`，macOS 模板加 `<key>AbandonProcessGroup</key><true/>`。
  修改 `internal/service/service.go` 的 macOS 重启在已加载时使用 `launchctl kickstart -k`（或 `bootout` 后轮询 `launchctl print` 至退出码 113 再 `bootstrap`）。
  验证：运行 `go test -race ./internal/service ./cmd/webmux`，渲染结果、macOS 重启等待与服务命令测试通过。

## 5. 端到端集成验证与文档同步

- [ ] 5.1 新增跨进程重启集成测试（独立 `t.TempDir()`，剥离 `WEBMUX_SESSION_ID`，`t.Cleanup` 以 `KillSessions=true` 回收）与 10 会话 `ptyd` RSS/吞吐基线测试。
  覆盖 `SIGTERM` 紧邻重启、`SIGKILL` 崩溃重启、离线子进程退出、超 2 MiB 卷绕侧信道恢复、跨重启重复提交去重、观察端抢先重连控制权宽限期、重启后会话内及孤儿进程访问 `/local/v1/token` 返回 403、跨会话连他人 `ptyd` 被拒、降级实例不误删 `artifacts`、`webmux stop --kill-sessions` 及 `inproc` 回退。
  验证：运行 `go test -race ./cmd/webmux -run TestPTYSidecar` 全部通过。
- [ ] 5.2 新增 Playwright 端到端测试：浏览器附着运行长任务的普通终端，重启隔离的 `webmux serve` 后验证首帧列表完整含工作树归属、终端走 `append` 增量续接无清屏、原控制端回归不丢控制权、无历史推送误报且代码工作区与上传目录正常。
  验证：运行对应 `playwright test` 用例通过。
- [ ] 5.3 同步受影响的用户故事（US-D03、US-K05–US-K07、US-K21、US-M07、US-M08）与架构/服务/持久化说明，运行 `make format && make check && make test-fast` 与 `openspec validate pty-sidecar-persistence --strict`。
  验证：全部格式、架构、持久化、文档与测试门禁绿灯通过。
