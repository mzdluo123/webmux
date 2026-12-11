# Tasks

## 1. 协议与会话后端抽象（Phase 0）

- [ ] 1.1 新增 `internal/ptyproto`（v1 定长二进制帧头、控制/数据帧编解码、未知字段兼容与长度校验）并登记到 `internal/archtest/layers_test.go` 的 `shared` 层。
  验证：运行 `go test -race ./internal/ptyproto ./internal/archtest`，编解码、fuzz 样本与分层守卫通过。
- [ ] 1.2 在 `internal/session` 抽取内部 `runBackend` 接口并将现有进程内 PTY 逻辑重构为 `localBackend`，保持既有行为不变。
  验证：运行 `go test -race ./internal/session`，全部重连、输入取消、退出排空及跨平台构建测试通过。
- [ ] 1.3 在 `internal/config` 与 `cmd/internal/assemble` 新增 `pty_backend`（`"sidecar"` / `"inproc"`，Linux/macOS 默认 `"sidecar"`，Windows 固定 `"inproc"`）。
  验证：运行 `go test -race ./internal/config ./cmd/internal/assemble`，默认值与非法值拒绝测试通过。

## 2. 轻量每会话 Sidecar（`internal/ptyd` 与 `webmux ptyd`）

- [ ] 2.1 在 `internal/runtime` 新增运行时 PTY 套接字目录解析与 `sun_path` 超长回退（`$XDG_RUNTIME_DIR/webmux/<stateHash>/p/`），并在 `persistence_inventory.json` 与 `docs/persistence.md` 登记 `<state_dir>/run/pty/` 例外。
  验证：运行 `go test -race ./internal/runtime && make persistence-check` 通过。
- [ ] 2.2 实现 `internal/ptyd` 核心托管服务（单 PTY、`setsid`、Linux `PR_SET_CHILD_SUBREAPER`、2 MiB `RingBuffer`、绝对 `Offset`、`inputGate` 10 秒超时、`submissionLog` 256 条/30 分钟、离线 `OSC 7501;?` 应答、退出排空与 24 小时驻留超时），并登记至 `layers_test.go` 的 `service` 层。
  验证：运行 `go test -race ./internal/ptyd ./internal/archtest`，离线输出、离线退出、重复提交去重与超时清理测试通过。
- [ ] 2.3 实现 `internal/ptyd` Unix 套接字服务端（`0700` 目录、`0600` 套接字、`PeerCred` 同 UID 校验、拒绝当前会话进程树与 `WEBMUX_SESSION_ID` 连接、单主控 PID/Identity 互斥、原子 `AttachStream` 捕获）。
  验证：运行 `go test -race ./internal/ptyd`，跨 UID/会话内连接被拒及双主控互斥测试通过。
- [ ] 2.4 在 `cmd/webmux/dispatch.go` 最早分支接入隐藏子命令 `webmux ptyd`（跳过业务服务与前端初始化，设置 `GOGC=50` 与 `GOMEMLIMIT`），保持顶层 `webmux help` 不暴露该子命令。
  验证：运行 `go test -race ./cmd/webmux -run TestDispatch`，分发与帮助输出测试通过。

## 3. 主服务 `ptydBackend`、启动接管与功能协同

- [ ] 3.1 在 `internal/session` 实现 `ptydBackend` 与 `Manager.ReattachAll(ctx)`。
  覆盖 `systemd-run --user --scope` 逃逸与 `setsid` 回退、握手元数据同步、流式输出、输入取消、resize/repaint、显式关闭/移除、2 秒单连接超时、死套接字清理、无副作用重演 `OSCScanner`/`vtpreview.Preview` 与 `ChildPID` 上报。
  验证：运行 `go test -race ./internal/session`，创建、接管、无缺口 `append` 续接与 `ContainsProcess` 测试通过。
- [ ] 3.2 调整 `cmd/webmux/main.go` 与 `local.go` 启动和停服时序，并扩展停服契约与 CLI。
  启动先持 `run/server.json.lock` 再在开放监听前执行 `ReattachAll`（锁冲突降级实例跳过接管）；默认 `SIGTERM`/停服执行 `Detach` 保活 `ptyd`；在 `contract`/`api`/`client`/`cmd/webmux` 增加 `killSessions` 与 `webmux stop --kill-sessions`（含 `preservedSessions` 及离线残留清理）并更新 wire 快照。
  验证：运行 `go test -race ./internal/api ./internal/client ./cmd/webmux` 通过。
- [ ] 3.3 适配启动协同：`artifacts.Sweep` 在 `ReattachAll` 后保留已接管普通会话目录；`workspace` 为已接管会话按 `Cwd` 重建工作树关联；`hybrid` 启动孤儿清理跳过已被 `Manager` 接管的存活会话 ID。
  验证：运行 `go test -race ./internal/artifacts ./internal/workspace ./internal/hybrid` 通过。

## 4. 服务管理器模板与隔离配置

- [ ] 4.1 更新 `internal/service/render.go`、`deploy/linux/webmux.service` 与 `deploy/webmux.service`：Linux systemd 用户单元改为 `KillMode=process` 并增加 `RestartForceExitStatus=75`，macOS LaunchAgent 增加 `<key>AbandonProcessGroup</key><true/>`。
  验证：运行 `go test -race ./internal/service ./cmd/webmux`，渲染结果与服务命令测试通过。

## 5. 端到端集成验证与文档同步

- [ ] 5.1 新增跨进程重启集成测试（`SIGTERM` 重启、`SIGKILL` 崩溃重启、离线子进程退出、跨重启重复提交、重启后会话内进程请求 `/local/v1/token` 返回 403、`webmux stop --kill-sessions`、`inproc` 回退）与 10 会话 `ptyd` 内存和吞吐基线测试。
  验证：运行 `go test -race ./cmd/webmux -run TestPTYSidecar` 全部通过。
- [ ] 5.2 新增 Playwright 端到端测试：浏览器附着运行长任务的普通终端，重启隔离的 `webmux serve` 后验证首帧列表完整、终端走 `append` 增量续接无清屏、控制权/自定义标题/工作区代码浏览保持正常。
  验证：运行对应 `playwright test` 用例通过。
- [ ] 5.3 同步受影响的用户故事（US-D03、US-K05–US-K07、US-K21、US-M07、US-M08）与架构/服务说明，运行 `make format && make check && make test-fast` 与 `openspec validate pty-sidecar-persistence --strict`。
  验证：全部格式、架构、持久化、文档与测试门禁绿灯通过。
