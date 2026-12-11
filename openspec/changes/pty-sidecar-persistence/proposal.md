# Proposal

## Why

WebMux 当前将 HTTP/WS 主服务与 PTY 生命周期耦合在同一 `webmux serve` 进程中。
服务重启或升级会主动终止所有普通终端会话，导致自动更新只能替换磁盘文件，用户必须等待全部长任务结束后才能重启。
通过同一二进制内置轻量每会话 PTY Sidecar（`webmux ptyd`）将 PTY 托管与主服务解耦，使 `webmux serve` 重启、升级或崩溃恢复后可重新接管存活终端并延续环形缓冲，为自动更新闭环奠定基础。

## What Changes

- **轻量每会话 PTY Sidecar（`webmux ptyd`）**：在同一 Go 可执行文件内新增隐藏内部子命令 `webmux ptyd`。
  Linux 与 macOS 上每个普通 PTY 会话由独立 `ptyd` 托管 PTY master fd、子进程树、环形字节缓冲（默认 2 MiB）、绝对偏移、输入串行闸门、`repaint` 定时器、探针应答（尊重 `programStatus` 与 `everAttached` 的 `OSC 7501;?` 与初始 `DA1`）及提交去重日志。
  启动参数与含敏感凭据的 `env` 经私有 `stdin` 管道一次性传入并由 `stdout` 返回单行就绪回执；运行期通过同 UID、防跨会话的本机 Unix 域套接字提供版本化二进制流与控制协议（`v1`）。
- **服务重启持锁接管与无缝续接**：`webmux serve` 取得状态目录运行时锁后、开放监听前，扫描并接管存活 `ptyd` 实例，保持原 `Generation` 与绝对 `Offset` 不变。
  接管在 `push.New` 之前完成，以无副作用只读模式重建 `OSCScanner`/`vtpreview.Preview` 并应用 `ptyd` 同步的侧信道摘要，随后同步恢复工作区关联与临时产物目录所有权。
  浏览器自动重连直接走 `append` 增量续接，控制权享有 12–15 秒保留宽限期；Phase 1 下原生 `webmux attach` 在重启瞬间断连退出，会话继续存活并可手动重附着。
- **默认保活停服语义与显式清理**：`SIGTERM`、`POST /local/v1/shutdown` 与 `webmux stop` 默认先等待 `DetachAck` 保活 `ptyd` 再退出。
  新增 `webmux stop --kill-sessions` 与 `/local/v1/shutdown` 可选字段 `killSessions`（及 202 响应可选 `preservedSessions`），并覆盖信号/强杀回退与服务未运行时的离线清理；Windows 托盘在 Phase 1 的“停止”路径显式传 `killSessions: true`，避免 WSL 停保活后 8 秒自动关机粗暴强杀终端。
- **服务管理器进程隔离**：Linux `systemd --user` 单元（含安装包与 `webmux service install`）改为 `KillMode=process`，并仅在进程确实运行于 `.service` cgroup 时经 `systemd-run --user --scope --quiet --collect` 逃逸，避免污染手动启动与测试。
  macOS `launchd` 模板（含 `deploy/com.webmux.plist`）启用 `AbandonProcessGroup=true`，且 `webmux service restart` 消除 `bootout`/`bootstrap` 异步竞态。
- **共享内核抽象与配置回退**：抽出 `internal/ptycore` 与 `internal/ptyproto`（`shared` 层）避免 `service` 层 R9 JSON 违规与 `client` 层离线清理跨层违规；`internal/session` 抽取 `runBackend` 接口，新增 `pty_backend`（`"sidecar"` / `"inproc"`）并接入配置诊断投影。
- **分阶段边界**：本变更覆盖 Phase 0（抽象与协议基建）与 Phase 1（纯终端 PTY 重启保活与服务隔离），协议预留 `kind` 归属字段。
  混合会话 `SideTUI` 接管、原生 `webmux attach` 自动重连、托盘/更新横幅新文案与自动更新一键平滑重启策略在后续独立变更中交付。

## Capabilities

### New Capabilities

- `pty-sidecar-persistence`：每会话轻量 `webmux ptyd`、私有管道启动握手、`v1` 有界背压二进制协议、防跨会话单主控安全边界、侧信道摘要与控制权宽限期、重启持锁接管、退出驻留窗口与 systemd/launchd 进程隔离。

### Modified Capabilities

- `terminal-core-host`：更新普通 PTY 在服务重启时的存活边界，Unix Sidecar 模式下重启保留 PTY 与环形缓冲，`inproc`/Windows 保持进程内生命周期。
- `cli-server-control`：在子命令分发中增加内部隐藏子命令 `ptyd`；`webmux stop` 默认分离保活 `ptyd` 并报告保留会话数，新增 `--kill-sessions`（含 systemd `--force`、回退路径与离线清理）。
- `server-local-api`：`POST /local/v1/shutdown` 增加可选 `killSessions` 与响应 `preservedSessions`；接管会话同时纳入 `ptydPID` 与 `ChildPID` 维持会话内进程识别与 403 边界。
- `server-runtime-record`：正常退出删除运行时记录的时机兼容“会话分离或清理完成后”。
- `session-artifacts`：仅持锁主实例在 `ReattachAll` 后执行启动清扫并保留已接管普通会话文件夹；锁冲突降级实例跳过启动清扫，防止误删主实例产物目录。
- `hybrid-session-recovery`：移除“普通 PTY 仍不跨服务重启”的旧限定，孤儿清理跳过已接管存活会话且锁冲突降级实例不执行孤儿清理。
- `repository-registry`：仓库清单仍不持久化 PTY，但服务启动后同步为已接管存活会话按 `Cwd` 恢复仓库与工作树关联。
- `workspace-sessions`：移除退出与移除场景中“服务重启仍会清除所有会话记录”的旧表述，明确 Sidecar 模式下存活普通会话在重启后保留。
- `effective-configuration`：新增 `pty_backend` 配置字段的来源与脱敏诊断白名单投影要求。
- `linux-packages`：更新包内 `webmux.service` 为 `KillMode=process`，并修正包升级不重启用户服务的依据表述。
- `wsl-service-lifecycle`：明确 Phase 1 托盘“停止”对 WSL 实例显式传 `killSessions: true` 防止 WSL 自动关机强杀，`重启` 走分离保活，确认文案留待 Phase 2 统一更新。

## Impact

- 核心与共享层：`internal/ptycore`（新增 `shared` 共享内核）、`internal/ptyproto`（新增 `shared` 帧协议与轻客户端）、`internal/ptyd`（新增 `service` 托管包）。
- 会话与入口：`internal/session`（`runBackend` 与 `ptydBackend`）、`cmd/webmux`（极简入口、两阶段 `localRuntime`、停服与 CLI）。
- 服务、接口与配置：`internal/service` 与 `deploy/`（systemd 单元与 `com.webmux.plist`）、`internal/config`（`pty_backend` 与 `view.go`）、`internal/api` / `internal/client` / `internal/contract` / `internal/tray`（`killSessions` 与 `preservedSessions`）。
- 启动协同：`internal/artifacts`、`internal/workspace` 与 `internal/hybrid` 的持锁接管与防误杀协同。
- 架构与持久化守卫：`internal/archtest/layers_test.go`、`boundaries_test.go`、`persistence_inventory.json` 与 `docs/persistence.md` 登记新增包层级及 `pty-sidecar-runtime` 例外；`web/embed.go` 与 `internal/api/static.go` 静态资源改为懒加载。
- 实施时需同步更新 `docs/overview.md`、`docs/architecture.md`、`docs/deployment/services.md` 与用户故事（US-D03、US-K05–US-K07、US-K21、US-M07、US-M08）。此提案仅规划规格与任务，不改动运行行为或生产代码。
