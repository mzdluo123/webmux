# Proposal

## Why

WebMux 当前将 HTTP/WS 主服务与 PTY 生命周期耦合在同一 `webmux serve` 进程中。
服务重启或升级会主动终止所有普通终端会话，导致自动更新只能替换磁盘文件，用户必须等待全部长任务结束后才能重启。
通过同一二进制内置轻量每会话 PTY Sidecar（`webmux ptyd`）将 PTY 托管与主服务解耦，使 `webmux serve` 重启、升级或崩溃恢复后可重新接管存活终端并延续环形缓冲，为自动更新闭环奠定基础。

## What Changes

- **轻量每会话 PTY Sidecar（`webmux ptyd`）**：在同一 Go 可执行文件内新增隐藏内部子命令 `webmux ptyd`。
  Linux 与 macOS 上每个普通 PTY 会话由独立 `ptyd` 托管 PTY master fd、子进程树、环形字节缓冲（默认 2 MiB）、绝对偏移、输入串行闸门、`OSC 7501;?` 探针回复及提交去重日志。
  每个 `ptyd` 通过同 UID 本机 Unix 域套接字向主服务提供版本化二进制流与控制协议（`v1`）。
- **服务重启扫描接管与无缝续接**：`webmux serve` 取得状态目录运行时锁后、开放监听前，扫描并接管存活 `ptyd` 实例，保持原 `Generation` 与绝对 `Offset` 不变。
  接管时回放重建 `OSCScanner`、`vtpreview.Preview`、工作区关联与临时产物目录所有权，浏览器与 CLI 客户端直接走 `append` 增量续接。
- **默认保活停服语义与显式清理**：`SIGTERM`、`POST /local/v1/shutdown` 与 `webmux stop` 默认执行 `Detach`（断开主控连接、保持终端运行）。
  新增 `webmux stop --kill-sessions` 与 `/local/v1/shutdown` 可选字段 `killSessions`，用于显式结束全部托管会话。
- **服务管理器进程隔离**：Linux `systemd --user` 单元改为 `KillMode=process` 并增加 `RestartForceExitStatus=75`。
  当用户 systemd 总线可用时，启动 `ptyd` 优先经 `systemd-run --user --scope` 放入独立 transient scope，使旧 `KillMode=mixed` 单元重启时也能保活已逃逸的 `ptyd`。
  macOS `launchd` 模板启用 `AbandonProcessGroup=true`。
- **后端抽象与配置回退**：`internal/session` 抽取内部 `runBackend` 接口，Unix 默认采用 `sidecar` 后端，Windows 原生 ConPTY 与显式配置回退继续使用 `inproc` 后端。
- **分阶段边界**：本变更覆盖 Phase 0（抽象与协议基建）与 Phase 1（纯终端 PTY 重启保活与服务隔离），协议预留 `kind` 归属字段。
  混合会话 `SideTUI` 接管与 Web UI/自动更新一键平滑重启策略在后续独立变更中交付。

## Capabilities

### New Capabilities

- `pty-sidecar-persistence`：每会话轻量 `webmux ptyd` 守护进程、v1 本机二进制协议、单主控同 UID 安全握手、重启扫描接管、状态重建、退出后驻留窗口与 systemd/launchd 进程隔离。

### Modified Capabilities

- `terminal-core-host`：更新普通 PTY 在服务重启时的存活边界，Unix Sidecar 模式下重启保留 PTY 与环形缓冲，`inproc`/Windows 保持进程内生命周期。
- `cli-server-control`：在子命令分发中增加内部隐藏子命令 `ptyd`；`webmux stop` 默认分离保活 `ptyd` 并报告保留会话数，新增 `--kill-sessions` 显式清理全部托管会话。
- `server-local-api`：`POST /local/v1/shutdown` 增加可选 `killSessions` 字段（默认 `false`）；接管后的会话通过 `ptyd` 上报的 `ChildPID` 维持会话内进程识别与权限隔离。
- `session-artifacts`：服务启动清扫保留已被 `Manager` 从 `ptyd` 接管的存活普通会话文件夹，只清理不再归属存活会话或可恢复混合记录的残留目录。
- `hybrid-session-recovery`：移除“普通 PTY 仍不跨服务重启”的旧限定，Phase 1 混合会话仍走原恢复路径且孤儿清理跳过已被 `Manager` 接管的存活 `ptyd` 会话。
- `repository-registry`：明确仓库清单仍不持久化 PTY，但服务启动后会为已接管的存活 `ptyd` 会话按 `Cwd` 恢复仓库与工作树关联。

## Impact

- 核心与协议：`cmd/webmux`（分发、持锁接管顺序、默认分离停服）、`internal/ptyproto`（新增 shared 协议包）、`internal/ptyd`（新增 service 托管包）、`internal/session`（`runBackend` 与 `ptydBackend`）。
- 服务、接口与协同：`internal/service` 与 `deploy/`（systemd/launchd 模板）、`internal/api` / `internal/client` / `internal/contract`（`killSessions` 参数）、`internal/artifacts` / `internal/workspace` / `internal/hybrid`（启动协同）。
- 架构与持久化守卫：`internal/archtest/layers_test.go` 登记新增包层级；`internal/archtest/persistence_inventory.json` 与 `docs/persistence.md` 登记 `<state_dir>/run/pty/` 运行时套接字例外。
- 实施时需同步更新 `docs/overview.md`、`docs/architecture.md`、`docs/deployment/services.md` 与用户故事（US-D03、US-K05–US-K07、US-K21、US-M07、US-M08）。此提案仅规划规格与任务，不改动运行行为或生产代码。
