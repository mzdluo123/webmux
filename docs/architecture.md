# 架构设计

## 设计目标

WebMux 是运行在单台 Linux / macOS 机器上的单用户 Web 终端。核心问题是：ttyd 一类工具在浏览器断开后会话即终止，手机锁屏、切网都会丢掉正在运行的 agent。WebMux 把 PTY 生命周期与浏览器连接解耦，会话由服务端持有，浏览器随时断开、随时重连。

**非目标**

- 多机网关、多用户或权限体系：以启动服务的系统用户身份运行。
- 跨机器重启的会话持久化：Linux/macOS/WSL 2 上普通 PTY 默认由同二进制隐藏子命令 `webmux ptyd` 托管，可跨 `webmux serve` 重启、升级与崩溃存活（Windows 或 `pty_backend = "inproc"` 保持进程内托管），宿主机重启后仍需重新启动。
- 混合会话通过 `hybrid-sessions.json` 记录原生身份、目录和恢复参数；交接范围与操作结果保存在当前进程。

- 进程沙箱：命令以服务用户身份执行，不做隔离。
- 依赖或兼容 tmux。

## 总体结构

```mermaid
flowchart LR
  subgraph Browser["浏览器"]
    L["会话列表页"]
    T["终端页 xterm.js"]
    C["代码工作区"]
  end
  subgraph Server["WebMux 进程"]
    M["session.Manager"]
    H["hub"]
    S["Session"]
    W["workspace 仓库清单 / Git"]
    CV["codeview 代码服务"]
  end
  L -- "JSON /ws/sessions" --> M
  T -- "二进制帧 /ws/s/{id}" --> H
  C -- "REST /api" --> CV
  H --> S
  M --> S
  L -- "REST /api/repositories" --> W
  S -- PTY --> P["子进程: shell / claude / codex"]
```

浏览器断线后 Session 继续从 PTY 读取并写入环形缓冲；重连时先发送缓冲快照再续接实时流，因此断线期间的输出不会丢失。

网络控制 MCP 需选择 `mcp` 内置功能、配置非空 owner Token 与 `[mcp] enabled = true`，只在 TCP 精确 `/mcp` 挂载。
`cmd/webmux` 组合 remote 注册表与 HTTP 生命周期；共享传输先执行 Host / Bearer / Origin 检查，`featureapi` 再注入已认证 owner 身份。
工具通过固定的本实例真实 TCP REST/WS 客户端执行，使用配置的 owner 凭据，不借 Unix 对端身份；客户端不使用环境代理或跟随重定向。
远程上下文固定 `mcp-http` / `remote` / self=null，新会话不推断 parent；stdio 和冻结历史仍保持各自原有身份与 scope。
MCP 会话、并发额度和 typed RPC ID 在内存管理，额度保留到响应交付结束；断线不取消任务，无响应 replay。
具体状态、取消与资源限制见 [MCP 控制](usage/mcp.md#网络握手状态与资源上限)；该 owner Token 仍授予完整 REST 与任意 argv 权限，不是工具级 ACL。

## 模块划分

| 包                                            | 职责                                                                                                             |
| --------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `cmd/webmux`                                  | 子命令分发、配置加载、显式依赖注入、信号处理与优雅退出                                                           |
| `internal/settings`                           | 服务端偏好、修订号、原子订阅与有界事件队列                                                                       |
| `internal/jsonutil`                           | 无业务依赖的严格 JSON 与必需字段检查                                                                             |
| `internal/runtime`                            | 运行时记录、实例锁、进程身份、本机套接字与对端凭据                                                               |
| `internal/hoststat`                           | 主机负载/CPU 利用率、内存与交换空间读取（Linux、macOS、Windows），供 `/api/health` 使用                          |
| `internal/contract`                           | 线上 REST/WS/本机类型；仅显式审查的 Relay DTO 别名依赖公开协议子模块，其余依赖保持共享层边界                     |
| `internal/wire`、`internal/featurewire`       | 核心 DTO 转换；可选业务转换与统一 `Projection` 分别归属两包                                                      |
| `internal/pathutil`, `internal/attentionkind` | 共享的路径展开与注意力种类，供 Service、配置与客户端共用                                                         |
| `internal/localclient`                        | 经任意拨号器访问 HTTP/WS API 的客户端，可交叉编译到 Windows                                                      |
| `internal/sessionobserve`                     | CLI 与 MCP 共用的聊天/会话订阅、精确回合选择、队列消失、请求与退出事实；不负责输出格式或取消任务                 |
| `internal/mcpprotocol`                        | 传输无关的 MCP 注册表、每连接初始化状态与分派；工具在握手锁外执行，控制和冻结历史工具集保持独立                  |
| `internal/mcpstdio`                           | 64 KiB 有界逐行 MCP framing；不持有工具定义或业务等待逻辑                                                        |
| `internal/mcphttp`                            | Controller 层：JSON-only TCP MCP framing、内存会话、显式取消与有界并发；复用共享协议注册表                       |
| `internal/client`                             | CLI 侧的实例定位、链接推导、`status`/`stop` 退回逻辑                                                             |
| `internal/relay`                              | 服务器外的宿主出站连接器：受信 TLS、Ed25519、双角色 WSS/smux、固定 mTLS 回环及有界 RPC，不构造服务               |
| `internal/relaysetting`                       | 宿主 Relay 设置与身份持久化、浏览器会话/PKCE/CSRF、所有者 ICE 与加入式撤权；服务不信任代理身份头                 |
| `internal/config`                             | TOML 解析、默认值与校验                                                                                          |
| `internal/ptycore`                            | 共享层：按需倍增环形缓冲、PTY 启动与写超时、进程组/孤儿清理、轻量探针扫描与提交去重日志                          |
| `internal/ptyproto`                           | 共享层：Sidecar v1 二进制帧与容错 JSON 编解码、启动规格/回执及 Unix 套接字轻客户端（供 `session`/`client` 共用） |
| `internal/ptyd`                               | 轻量每会话 PTY Sidecar 托管进程：同 UID `PeerCred` 与跨会话隔离、独立写者有界背压、侧信道摘要与 24h 退出驻留     |
| `internal/session`                            | PTY 生命周期、`localBackend`/`ptydBackend` 双后端、两阶段接管与 15 秒控制权宽限、环形缓冲、OSC 标题与状态协调    |
| `internal/vtpreview`                          | 纯无状态 ANSI/VT 终端预览模拟与安全回放快照提取                                                                  |
| `internal/procpeek`                           | 跨平台进程树追溯、进程事实检查与监听端口扫描                                                                     |
| `internal/hub`、`internal/featurehub`         | 原始终端传输；聊天、语音流分别归属可选控制器                                                                     |
| `internal/api`、`internal/transport`          | 核心路由、认证、Origin、静态资源；共享路由贡献与传输辅助                                                         |
| `internal/hostproxy`                          | 同源多主机聚合目录、远端会话汇总观察器、`/hosts/<id>/*` 反向代理与远端端口转发网关                               |
| `internal/featureapi`                         | 内置功能 REST 控制器、上传解析、可选业务错误映射，不构造服务                                                     |
| `internal/files`、`internal/forward`          | 目录补全/上传；转发登记、探测与凭据（网关在 `featureapi`）                                                       |
| `internal/workspace`                          | 仓库清单持久化、Git worktree 查询 / 创建 / 删除、发散协调恢复与三方冲突解决、启动目录协调                        |
| `internal/worktreefs`                         | 工作树边界安全原子文件覆盖与删除辅助（`os.OpenRoot` 防符号链接逃逸 + 同目录临时文件原子替换）                    |
| `internal/launch`                             | 启动配置持久化（`launch-configs.json`）、独立文件锁、校验与不可用状态                                            |
| `internal/agenttrust`                         | 启动前的 cwd 信任范围政策、单锁协调与安全原子文件编辑；cmd 显式注入各 agent 的信任能力（`agent_pretrust`）       |
| `internal/tunnelsettings`                     | 隧道设置持久化、独立文件锁、校验与故障关闭                                                                       |
| `internal/tailscale`                          | Tailscale CLI 定位、状态/入口解析、Serve/Funnel 精确应用与移除、WSL/Windows provider 检测                        |
| `internal/tailscalesettings`                  | Tailscale 网页设置持久化、独立文件锁、校验与故障关闭                                                             |
| `internal/voicesettings`                      | 语音识别网页设置持久化、独立文件锁、校验与故障关闭                                                               |
| `internal/p2p`                                | WebRTC DataChannel 直连引擎（单端口 UDP 复用、UPnP/NAT-PMP/PCP 端口映射、流分片与 RPC 承载、`nop2p` 裁剪）       |
| `internal/p2psettings`                        | P2P 直连网页设置持久化（`p2p-settings.json`）、独立文件锁、校验与故障关闭                                        |
| `internal/wsl`                                | 共享的 WSL 判定与 `wslinfo --networking-mode` 探测                                                               |
| `internal/codeview`                           | 只读文件浏览、Git 修改列表、内容快照与变化检测；根内文件操作与目录 ZIP                                           |
| `internal/push`                               | Web Push 订阅存储、注意力提醒与出站推送                                                                          |
| `internal/archtest`                           | 只含测试：分层清单与架构规则 R0–R11                                                                              |
| `internal/docguard`                           | 只含测试：文档与 spec 的行数、体积、目录扇出与树状组织规则                                                       |
| `internal/wslclient`                          | Windows 客户端共用：`wsl.exe --exec webmux bridge` 拨号器、目标发行版解析、Windows→WSL 路径换算                  |
| `internal/attach`                             | 原生终端附着核心（帧、控制权、尺寸、分离键、退出码）与 Unix / Windows 控制台适配                                 |
| `internal/clicmd`, `cmd/webmux-windows`       | 跨平台客户端共享 CLI 命令实现集合（会话、工作区、聊天、启动等）；Windows 控制台客户端入口                        |
| `internal/tray`                               | 托盘平台无关核心：设置、`wsl.exe` argv、启动方式、状态机、转发判定与菜单视图                                     |
| `internal/tray/traysys`                       | 托盘系统管理操作：防火墙规则、登录自启动项、单实例与进程管理、安装程序启动                                       |
| `internal/tray/forward`                       | 托盘转发：同源校验后把请求中转到 WebMux 的 TCP 监听                                                              |
| `internal/tray/winui`, `cmd/webmux-tray`      | Windows 托盘通知区界面、菜单渲染、通知与剪贴板（`//go:build windows`）                                           |
| `internal/handoff`                            | 短期历史预览、预算、原子消费与普通 prompt 单次发送                                                               |
| `internal/historysource`                      | 原生来源、规范记录、冻结边界与诊断值；有界只读文件证据                                                           |
| `internal/historyimport`                      | 显式 reader 选择、精确原生身份解析与进程内冻结范围校验                                                           |
| `internal/historyprojection`                  | 仅从冻结导出映射到独立 snapcompact-go 核心；文本/图片预算独立于格式解析                                          |
| `internal/hybrid`                             | 混合会话：每会话一个 actor、记录持久化、聊天事件规范化、切换与恢复                                               |
| `internal/artifacts`                          | 会话交互产物目录（系统临时目录下的私有文件夹，含 `uploads/`）的创建与清理                                        |
| `internal/settingsstore`                      | 隧道与 Tailscale 设置共用的打开、读取、提交与 fail-closed 骨架                                                   |
| `internal/acp`                                | 只依赖标准库的 ACP v1 客户端与协议边界                                                                           |
| `internal/agentprofile`                       | agent 中立的命令、档案、注册表接口与 steering 核心；`agents` 显式汇总注册表                                      |
| `internal/agent/<name>`                       | 具体 agent 的适配器、历史读取、根目录、信任政策与元数据；`agent/agenttest` 提供契约测试                          |
| `internal/tunnel`                             | Cloudflare 隧道：cloudflared 定位、下载与子进程管理                                                              |
| `internal/service`                            | 当前用户的 systemd --user / launchd 服务渲染与管理                                                               |
| `web/`                                        | Svelte 5 前端，构建后通过 `go:embed` 嵌入二进制                                                                  |

Kimi 的 `agent_pretrust` 由 `internal/agenttrust` 向会话环境注入进程级目录信任；Devin 则写入 `$XDG_DATA_HOME/devin/cli/trusted_workspaces.json`。
Agent 信任预写与专属提交延迟仅在选择 `launch` 时装配；核心普通 argv 不要求该功能。PTY 的 `agent_protocol`、`bell_attention`、`program_status` 则是核心识别配置，与聊天、推送功能是否选择无关。
具体 agent 的 `trust.go` 拥有配置目录、命令别名与纯格式变换；`agentprofile/trustconfig` 只承载中立计划和纯 JSON 操作，不执行 I/O。
`cmd/internal/assemble` 独立列出八种信任政策，因此 Copilot 等仅信任能力不必实现 ACP；信任扫描仍宽松匹配 argv 中的词，不复用混合命令校验。
`agenttrust` 是信任副作用的唯一执行器：保留会话环境优先级、显式空值约定、home/ancestor/root 拒绝、符号链接及权限保护；只读历史能力不取得该执行器。

`cmd/webmux` 是唯一装配根：先验证固定选择，用 `cmd/internal/assemble` 转换选项，再由 `feature_{assembly,start,bind,capabilities}.go` 显式构造所选服务。
`api.New` 只接收核心依赖及 `transport.Contribution` 路由/流/钩子；`featureapi`、`featurehub`、`featurewire` 拥有可选控制器，不反向导入 `api`。
`sessioncreate` 统一协调 argv/cwd/env，经类型化 `Commands`、`Locations`、`Files`、`Chat`、`Brief` 端口接入贡献，不查找服务或复制创建流程。
`session.Info` 只含核心事实；`workspace.Association`、`hybrid.Metadata`、`forward.ListeningPorts` 拥有可选数据，`featurewire.Projection` 为所有 JSON 出口统一投影。
`session.Manager.Observe` 原子捕获快照并订阅，投影不破坏顺序；`hub` 不依赖可选服务，`streamproto` 提供独立于 P2P 的纯传输类型。

Tailscale 控制器的生命周期：

- 在绑定监听前对账并清理旧入口，监听开始后异步应用。
- 网页更新时，先移除不再符合新设置的本实例入口，再应用。
- 它与 Cloudflare 隧道控制器分别持有 `tailscale` 与 `cloudflare` 来源，互不清除。

持久化文件清单与写入入口由同包的 `TestPersistence*` 单独检查，规则、现状与边界见 [配置与持久化清单](persistence.md)。

## 分层与架构测试

装配根、Controller、Service、共享层及服务器外客户端保持单向依赖。完整 R0–R11、线上契约、Relay 公开子模块与快照维护要求见[架构分层与线上契约](architecture/layers.md)。

## 客户端与通讯方案

服务端（`webmux serve`）是会话、认证与配置解析的唯一权威。所有客户端只使用同一套 HTTP/WebSocket API，按监听器区分认证策略：

```mermaid
flowchart LR
  B["浏览器 / 手机 / 托盘转发"] -- "TCP：Token + Host + Origin" --> S["webmux serve"]
  C["Linux/macOS CLI"] -- "Unix 套接字：对端 UID" --> S
  W["Windows 托盘 / 控制台客户端"] -- "wsl.exe --exec webmux bridge" --> C2["bridge（stdio ⇄ 套接字）"] --> S
```

- **TCP 监听**是网络边界，认证、Host 与 Origin 校验不变；本机专属的 `/local/*` 在 TCP 上返回 404。
- **Unix 套接字** `<state_dir>/run/webmux.sock`（0600，目录 0700）是本机边界：接受连接时校验对端有效 UID 与服务端相同，不同即关闭；浏览器无法连接 Unix 套接字，因此不做 Token、Host、Origin 校验。套接字额外提供 `/local/v1/status|shutdown|token|configuration`。
- **WSL 桥接**：WSL 2 的 Unix 套接字与 Windows 不互通，Windows 客户端启动 `webmux bridge`，把其标准输入输出当作一条连接，上层协议不变。
- **引导与兜底**保留为子命令：`serve` 启动服务，`config` 不需要服务在运行，`status` 在本机 API 不可用时读取运行时记录并做 TCP 健康检查，`stop` 在服务卡死时按记录发送信号。
- **共享观察内核**：CLI 与 MCP 控制工具直接使用 `sessionobserve`，CLI 不经 MCP。提交前可 Prime 聊天回放后再发送；提交后按真实 turnId、promptId 或 queueItemId 附加，不以其他回合替代缺失历史。
  队列项须先被观察到，再消失且没有对应 turn.start，才报告移除；同帧先应用回合事件。请求解决、结束事实、unfinished 与完整性标记由内核统一处理。
  CLI 保留 changed/stable/any、事件收集与超时退出码；MCP 保留回复字节上限、零超时读取与工具结果外壳。退出只认真实 exit，idle 不算完成。
- **信任边界**：能连接套接字的进程本来就能读取 0600 配置得到 Token 或向服务发信号，免 Token 不扩大权限。来自 WebMux 会话内部的连接（Linux 带 `WEBMUX_SESSION_ID` 环境变量或位于会话进程树中；macOS 只看进程树）可以创建、列出、附着会话，但 `shutdown` 与 `token` 返回 403。托盘转发只能指向 TCP 监听。
- **运行时记录** `<state_dir>/run/server.json` 在监听就绪后写入、正常退出时删除，由 `server.json.lock` 保证每个状态目录只有一个实例拥有记录与套接字；第二个实例照常提供 TCP 服务并在日志中警告。记录包含 PID 与进程启动标识，读取方据此识别 PID 复用；不包含 Token 明文。

## 关键设计原则

- **会话与连接解耦**：Session 的生命周期只由子进程决定；WebSocket 连接只是观察者，可以有零个或多个。
- **服务端只传字节**：PTY 原始字节直接进入缓冲并转发给 xterm.js，服务端不做终端仿真；OSC 标题与屏幕预览只是旁路解析。
- **重连优先增量续接**：输出有绝对字节 offset 与会话运行代际；客户端带着已渲染的位置重连，服务端仍保留后续字节时只补发缺失部分，否则清屏全量回放。服务端仍不做终端仿真。
- **运行时会话只在内存中**：原生身份记录在 hybrid 元数据中，交接使用进程内 scope；仓库清单、启动配置、偏好设置、推送、隧道与 Tailscale 设置、混合会话记录写入状态目录（清单见 [配置与持久化清单](persistence.md)），Git 自己持有 worktree 与分支状态。
- **控制端决定尺寸**：多端同时附着时，只有控制端的 resize 生效；用户输入取得控制，控制端离开后不自动转交。终端自动回复只写入一个连接的回答。

## 会话生命周期

1. **创建**：在新会话（`setsid`）中启动 PTY，不隐式经过 shell 或展开参数。
   - 命令：解析已保存的自定义启动配置，或使用请求中的完整 argv；校验并规范化 cwd。
   - 环境：移除宿主终端与多路复用器的身份变量，设置 `TERM=xterm-256color`、`COLORTERM=truecolor`、`TERM_PROGRAM=webmux`、当前 `TERM_PROGRAM_VERSION` 和 `WEBMUX_SESSION_ID`。
   - 启动配置显式提供的终端变量仍可覆盖这些默认值，以便用户选择 Kitty 等专用兼容模式。

2. **运行**：reader 循环读取 PTY → 写入环形缓冲 → 更新 OSC 标题与屏幕预览 → 广播给订阅者。
3. **退出**：子进程结束后先清理残留子进程、排空 PTY，再发布退出事件，保证退出帧之前的输出完整。
4. **关闭**：向进程组发送 SIGHUP，5 秒后 SIGKILL。按会话 ID 与进程树查找其他 job-control 进程组；Linux 另按继承的 `WEBMUX_SESSION_ID` 查找，并通过 subreaper 回收孤儿进程。
5. **移除**：只允许移除已退出的会话。

服务收到 SIGTERM 后先取消并等待创建、启动恢复与 handoff 等生产者，再停止 PTY 与连接（关闭期限 10 秒），最后释放功能存储及核心设置锁。

## 核心与内置功能

核心保留 PTY、创建/列表/输入/控制/回放、认证、设置与运行时控制。13 个内置功能随二进制发布，覆盖后端、前端、存储和生命周期，无插件市场、远程脚本、热加载或安全沙箱。
生产运行固定启用全部 13 项内置功能，配置文件中的遗留 `[features]` / `[plugins]` 表直接忽略；程序化 `Config.Features` 启用集校验（`chat` 依赖 `launch`、`files`，Git 工作台依赖 `workspace` 与 `code`）及禁用隔离基建保留供功能测试使用。
功能 ID 清单见 [内置功能选择](deployment/configuration.md#内置功能选择)；运行环境实时可用性见 [能力发现](protocol.md#能力发现)。

## 混合会话

混合会话（`internal/hybrid`）在终端与聊天之间切换，WebMux 会话 ID 不变。视图表示用户的选择，运行模式决定进程与输入通道：

| 视图 | 运行模式 | 进程和输入                         |
| ---- | -------- | ---------------------------------- |
| 终端 | 原生终端 | PTY，按键或终端提交                |
| 聊天 | 普通聊天 | ACP 伴随进程，提示、队列与权限答复 |
| 聊天 | 增强聊天 | PTY，键盘输入与 Tern 界面事件      |

启用增强聊天的配置仍可运行原生终端。切换以目标视图选取运行模式，恢复时结合已保存的视图与配置。普通聊天和增强聊天各自维护协议状态。

- **外壳与运行**：`session.Session` 是外壳（ID、信息、列表发布、终端订阅者与控制端），每次 PTY 进程是一次运行。
  - 普通会话恰好一次运行，行为不变。
  - 混合会话由 `hybrid` 以驱动身份经 `Manager.CreateShell` 创建，可以没有运行（聊天端），也可以在同一 ID 下以新代际重新启动运行。
  - 切换导致运行结束时不发布退出帧，而以 4409 关闭终端连接。

- **伴随进程**：ACP 进程由外壳以 `StartSidecar` 启动，环境与 PTY 运行相同（同一 `WEBMUX_SESSION_ID`），经 `startChild` 登记以免 subreaper 抢走退出状态；启动文件包装下 agent 的 stdout 改走 fd 3，`~/.bashrc` 或 `~/.zshrc` 的输出不进入协议通道。
- **单写者**：每个混合会话一个 actor 拥有全部可变状态；进入目标端之前必须观察到原端进程组退出，任何时刻至多一个进程打开该 agent 会话（omp 在 TUI 持有租约时另一进程写入会分叉会话）。资格探测的临时进程只调用 `session/list`。
- **协议边界**：`internal/acp` 是只依赖标准库的 ACP v1 客户端（共享层）。ACP 更新在 `hybrid` 中翻译为 webmux 自己的规范化事件（按 `messageId`/`toolCallId` upsert），前端与 `contract` 不接触 ACP 原文。
- **agent 适配器**：`internal/agentprofile` 是 agent 中立的核心，`hybrid` 只依赖其中的接口。
  - `Agent` 接口提供档案数据（命令写法、参数分类、恢复与 ACP 命令）、身份识别与中断键。
  - 只有部分 agent 具备的行为是可选小接口，`hybrid` 以类型断言使用：`Resumer`、`ConfigReapplier`、`ConfigErrorHandler`、`SubmitDelayer`、`Steerer`、`LockTracker`、`ForceSwitchNoter`。
  - 每个 agent 位于 `internal/agent/<name>`（`opencode`、`omp`、`codex`、`claudecode`、`agy`、`qoder`、`qodercn`、`kimi`、`devin`）；`copilot` 仅提供信任政策。
  - `agentprofile/agents` 用显式列表组成不可变注册表；`agent/agenttest` 是每个适配器都运行的契约测试。
  - `cmd` 启动时选择一次运行注册表，同一实例注入 session 提交延迟、launch 保存校验与能力投影、hybrid 运行；API 通过已注入的 launch 服务查询。
  - 服务与控制器不导入内置聚合包；Config/DTO 只携带服务计算的能力值，不查全局。nil 与空注册表都表示没有 agent，不回退内置集合；Identify 与 supportedAgents 保持注册顺序。
  - 新增 agent 只需新增子包并在注册表登记（启动预设、图标与文档另行添加）；`internal/archtest` 守住 `acp`、`hybrid`、核心包与 `web/src` 不出现 agent 名称。
  - 静态 runtime ID、可执行别名、图标与验证版本由具体适配器的 `Profile` 拥有；connector executable 与 connector 验证版本单列，不等同于 agent ID 或 provider/model ID。
  - `agents.LaunchTemplates` 描述 CLI 启动建议，保留仅 TUI 工具；`cmd/internal/assemble.LaunchPresets` 加入登录 shell、包装 startup argv 并转换为 launch 输入。`launch` 只存储、校验和恢复注入的预设，不内置厂商列表。
  - 预设保持既有顺序、名称、权限参数、env、hybrid 默认值和图标 ID；恢复不覆盖同名用户配置。前端静态图标目录与旧 icon 推断仅是展示兼容表，不代表运行能力，不另建生成链。
  - 具体 agent 的外部格式、路径与工具知识物理隔离在 `internal/agent/<name>`；中立接口、命令解析和 steering 留在 `agentprofile`，通用信任计划留在 `agentprofile/trustconfig`。旧适配器路径不保留兼容别名。
- **生命周期**：从终端或聊天开始，协议见 [混合会话接口](protocol/http-hybrid.md)。
  - 切换失败自动回到原端；TUI 自行退出或回滚失败标记 `interrupted`。
  - ACP 意外退出自动重连一次；聊天端会话保持 ACP 进程运行，仅在切换、显式归档（关闭）或服务停止时结束。
  - 关闭记为 `closed`。
  - 服务启动时把 `active` 记录改为 `interrupted`，并结束 PID 与启动标识都匹配的残留进程组。

## 环形缓冲与回放

缓冲按**字节**而非行存储（默认 2 MiB），写满后覆盖最旧数据。agent 输出大量使用光标移动和重绘（spinner、进度条、TUI），按行截断会破坏转义序列；按字节回放由 xterm.js 重新解释最为稳妥。代价是最旧数据可能从转义序列中间开始，首行偶有乱码。

快照捕获与订阅注册在同一把锁内完成，保证回放与实时流之间没有缺口。

缓冲记录累计写入字节数，因此每个字节都有绝对 offset。每次回放前先发送位置帧（代际、起止 offset、是否截断）。客户端只统计已交给 xterm 的字节；页面隐藏时停止写入并保留 offset，回到前台重连后由服务端补发其后的字节。代际不符或 offset 已被覆盖时退回全量快照。

终端查找完全在浏览器中由官方 SearchAddon 搜索 xterm 活动缓冲，无新增服务端接口或文本索引。查找栏覆盖在网格上方，不触发 PTY resize 或输入；全量回放清除结果，增量续接保留视口。清除时同时清理装饰、选区与响应式结果；1000 个高亮上限不代表匹配总数。

## 提交与控制端

- **提交**：草稿与带回车的快捷指令以“提交”帧发送（JSON 头 + 原始字节），绑定唯一 ID 与运行代际。
  - 服务端在会话锁内查重、登记后，在一次输入锁持有期间写入正文与提交键，并回报 received / written / partial / failed。
  - 会话保留最近 256 条、30 分钟的记录，重复 ID 不再写入，客户端可在重连后查询。
  - 已登记的提交不随连接取消，仍受 10 秒写期限约束。

- **控制端**：每个标签页有稳定的客户端 ID。首个附着的客户端成为控制端，同一客户端重连保持控制；非自动回复的输入、提交或显式接管把控制权交给发送方。只有控制端的 resize 生效，尺寸或控制变化时向所有连接广播控制帧，观察端按该网格渲染。

## 屏幕预览与标题

- **OSC 标题与侧信道**：增量状态机识别以下序列，并支持跨读取块拼接。
  - 标题：`ESC ] 0/2 ; text BEL|ST`（最多 512 字节）。
  - 通知：裸 BEL、`OSC 9`（跳过 `9;4` 等数字子命令）、`OSC 777;notify`。
  - 结构化信号：`warp://cli-agent` 结构化事件、`OSC 7501` 程序状态（含 `7501;?` 探测）。
  - 提示符与重置：`OSC 133;A` 提示符与 RIS。
  - 单个 OSC 最多累积 4096 字节，DCS/APC 等字符串内的 BEL 不计入。
  - 结构化事件只取 `event` 名，`OSC 7501` 只取根记录的 `state` 与 `kind`，正文从不保存。

- **屏幕预览**：使用 `github.com/0magnet/xterm-go/vt` 只读跟踪当前屏幕（零 scrollback），提取底部最多 100 条非空行，每行最多 120 个字符。预览解析器从不向 PTY 写入，也不改写原始字节流。

## 状态探测

每 500 ms 评估一次，进程表每秒刷新：

```text
if exited                                   → exited
else if 存在 OSC 7501 根记录                 → blocked: waiting；idle: idle；
                                               done/error: 有关注 waiting，否则 idle；
                                               working: 超过 idle_after_seconds 无输出 idle，否则 running
else if 存在关注（attention）                → waiting
else if 最近 2 秒有输出                      → running
else if 未收到过结构化信号 &&
        (末行匹配提示符 || 在等待终端输入)    → waiting
else if 超过 idle_after_seconds 无输出       → idle
else                                        → running
```

“结构化信号”指进程生命周期内收到过的任何 `OSC 7501` 根记录或 Warp 事件。

关注是锁存值，来源分层为 `OSC 7501` 根记录 > Warp 事件 > `OSC 9`/`777` 通知 > BEL。

- **置位与合并**：
  - 根记录存在时，只由其变化置位、替换或清除关注，其余来源被忽略。
  - 否则按优先级 question = permission > error > done > notify > bell 合并：弱信号不覆盖强信号，较低层不覆盖较高层，后续输出不清除。
- **清除**：以下情形清除关注。
  - 成功写入的用户输入（只含 OSC/DCS、设备属性、光标位置、状态报告和焦点事件的终端应答除外）。
  - 根记录变为 working/idle/clear，或被 `OSC 133;A`/RIS 作废。
  - 无根记录时的 `prompt_submit` / `permission_replied` / `session_start` 事件。
  - 进程退出。

会话在读取路径识别到 `OSC 7501;?` 时，在把这段输出发布给订阅者之前把应答放入有界队列（上限 4 条）。任何写入者取得输入闸门后都先写出队列中的应答，后台 goroutine 也会在没有客户端时写出，因此应答必然早于浏览器对随后 DA1 的回复。

回放不触发应答，`webmux attach` 也不把探测转发给本地终端。用户输入后 1 秒内的 BEL 被忽略。

会话环境按以下规则构造：

- 移除宿主终端与多路复用器的身份变量（如 `TMUX`、`KITTY_*`、`WARP_*`）。
- 设置 `TERM_PROGRAM=webmux` 及运行服务版本的 `TERM_PROGRAM_VERSION`，并保留 `TERM=xterm-256color` 与 `COLORTERM=truecolor` 的兼容默认值。
- 启动配置显式提供的同名变量优先。
- `agent_protocol` 开启时另设置 `WARP_CLI_AGENT_PROTOCOL_VERSION=1`。

进程树检查按平台读取等待信息：

- Linux 读取 `/proc/*/stat`，分类时再读会话叶子的 `wchan`。
- macOS 使用 `sysctl kern.proc.all` 的等待信息，以及 `proc_pidinfo` 的运行线程数和可执行文件路径。
- 其他平台返回 false。

等待判定：

- 叶子全部是计时休眠（命令名或可执行文件名为 `sleep`，或等待频道为 nanosleep；Darwin 上该频道截断为 `nanosle`）时不算在等终端输入。
- 看不出来的睡眠仍视为可能在等输入，以免漏掉无提示符的 `read`。
- 没有这些等待特征时，2 秒到 `idle_after_seconds` 之间保持 running。
- 状态只用于展示，误判无害。

## 并发与背压

- Manager 与 Session 状态由各自的锁保护，锁不跨越阻塞的网络或 PTY 操作。
- 共享的 PTY 输出块不可变；每个连接只有一个写 goroutine，合并输出（最多 64 KiB）。空闲时首块立即发送，回显不等待后续字节；
  连续输出中继续合并，直到静默 4 ms、距上一帧满 16 ms（约 60 FPS）、满 64 KiB 或遇到控制消息，整屏重绘因此只占少数大帧。
  它把状态、位置、提交与控制消息编码为 JSON 帧并写入 WebSocket。订阅者队列里是 `session.Message`：输出与快照仍是共享字节块，其余是类型化消息，入队位置与锁范围不变。
- `Message` 由集中构造函数创建，必须恰有一个载荷；原始帧必须带 0/1 前缀，空快照仍保留前缀。
  - Hub 在编码与合并前校验；非法消息或 JSON 编码失败以 1011 关闭当前连接，不记录载荷，也不结束持久会话。
  - 待发消息用值加布尔标记保存，避免 channel 接收变量因取地址而逃逸。
  - 控制消息、快照、超出合并上限的输出和退出消息保持顺序。

- 订阅者队列有界，慢客户端被断开（关闭码 4408）后重连回放，而不会阻塞 PTY reader。终端输出队列按积压字节计（8 MiB，最多 1024 条）：持续输出时大量小块读取不会因条数先满而误判为慢客户端；空队列总会接收下一条，超大回放快照也能送达。接收方取出消息后调用 `Subscriber.Release`。
- PTY 使用 Go netpoll 支持的非阻塞描述符；连接断开可取消阻塞中的输入写入，不影响持久会话。输入在等待写锁前后都会检查取消状态，单次写入最长 10 秒。

## 仓库与 worktree

- 仓库清单为版本化 JSON，通过临时文件 + fsync + 原子替换保存，进程文件锁防止多实例覆盖。
- Git 以 argv 方式调用，使用 NUL 分隔的机器输出并禁用交互；读操作期限 10 秒，写操作 30 秒。
- 所有会话创建经过统一协调层登记启动目录；删除预留会阻止目标目录的新启动。
- 删除预览生成 5 分钟内单次有效的确认 ID，绑定目录、分支、锁和会话集合，执行前重新验证。强制删除等待相关会话完全退出后执行单次 `git worktree remove --force`，不使用递归删除兜底。

## 代码工作区

- 根目录在首次读取时绑定到会话启动目录所在的 worktree 顶层，之后不随终端中的 `cd` 变化。
- OSC 7 报告的目录只用于列表展示和显式的相对路径定位。会话归属、代码根、读取边界和命令执行环境仍取启动目录及其 worktree；远端主机的报告不参与本机路径解析。定位由服务端完成：报告目录和启动目录可能是经过符号链接的逻辑路径，而代码根已规范化，因此先解析符号链接再与根比较。
- 路径从根目录描述符逐段 `openat(O_NOFOLLOW)` 打开，拒绝符号链接遍历、特殊文件、`.git` 内部和嵌套仓库。
- Git 查询设置 `GIT_OPTIONAL_LOCKS=0`，禁用 clean / process filters 与 fsmonitor，从不修改索引或对象。
- 文件内容只读。资源管理器的文件操作（上传、新建文件夹、重命名、复制、移动、删除）只作用于当前根内的常规文件与目录，删除还可移除符号链接本身：
  - 全部基于父目录描述符的 `openat` / `mkdirat` / `renameat` / `unlinkat`。
  - 重名时取最小可用的 ` (n)` 后缀：先建同类型占位，再用 `renameat` 覆盖占位，从不替换已有条目。
  - 上传先写隐藏临时文件，整个请求读完后才改名。
- 复制与目录 ZIP 先扫描，超过 100 MiB 或 10000 项返回 413；递归删除先扫描，遇到 `.git` 或嵌套仓库返回 409。ZIP 边遍历边写，与原始下载共用 4 个传输槽；移动是同根 `renameat`，跨文件系统返回 409。
- 内容快照归属会话，总预算 64 MiB、最长 10 分钟；过期返回 410，不会用新内容冒充旧快照。
- Diff 在浏览器 Web Worker 中使用 jsdiff 计算，服务端只返回冻结的双侧原文。

## 前端

- Svelte 5 + TypeScript + Vite，基础控件使用 shadcn-svelte，样式基于 Tailwind CSS。
- 所有 HTTP 响应、WebSocket JSON 和本地设置都先经 Zod 校验（`web/src/contracts/schemas.ts`），再进入页面状态。
- 终端使用 xterm.js 6 与 WebGL 渲染；WebGL 不可用、上下文丢失或像素尺寸不一致时回退到 DOM 渲染器，不重置终端。
- DEC 2026 同步输出期间 xterm 保持旧画面，Kitty 图片层随之暂存新增、删除与定位，在 xterm 绘制完成更新的同一帧应用（`terminal-graphics.ts`）。
  - xterm 6.0 的 DOM 渲染器会自行重绘行（滚动触发的选区刷新、resize、焦点、光标）并在缓冲重置时清空各行，绕过同步检查。
    `terminal-sync.ts` 在同步期间把这些重绘改为受控刷新；WebGL 渲染器本就受控，且有自己的字形模型，保持不变。
  - 全量回放：`CAN` 后开启同步再 `reset()`，回放期间保留旧画面与旧图片；回放解析完成后在代码中结束同步，
    不在快照后写入结束序列（原始快照可能停在未结束的 APC/OSC/DCS 中，写入的序列会被当作数据吞掉）。
- PTY 数据始终以二进制传输，不转为 JSON 或解码文本。

## 已知实现要点

- `pty.Read` 在子进程退出后返回 `EIO`，是正常的结束信号。
- `coder/websocket` 的写入不是并发安全的，所有写操作都经由连接的单个 writer。
- xterm.js 的 `write` 是异步的，回放完成后需在回调中滚动到底部。
- SPA 回退对 `/_app/*` 和 `/assets/*` 返回 404，避免缺失资源被 `index.html` 替代。
- 未构建前端时 `go test` 仍可运行，但 HTTP 页面返回 503。
