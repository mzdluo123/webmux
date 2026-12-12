# 功能覆盖索引：运维、工具与外部客户端（K–R 组）

本页承接[功能覆盖核对与后续维护](../coverage.md)，列出配置与服务管理（K 组）、贡献者工具（L 组）、原生客户端与 CLI（M 组）、Cloudflare 隧道（N 组）、Windows/WSL 托盘（O 组）、Tailscale（P 组）与端口转发（R 组）的能力映射。

| 功能入口 / 能力                                                                                             | 对应故事                                            |
| ----------------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| 前台启动、内嵌资源与平台支持                                                                                | US-K01                                              |
| 无服务管理器后台启动、无 Token 启动链接与日志、客户端停止                                                   | US-K12                                              |
| 一键安装脚本、平台识别、签名校验与镜像回退                                                                  | US-K11                                              |
| Linux deb / rpm 安装包、包内用户单元与服务命令识别                                                          | US-K13                                              |
| deb / rpm 自动更新定时器、root 安装、保留停用与不触碰用户服务                                               | US-K14                                              |
| `update check`、签名清单与手动验证发布签名                                                                  | US-K15                                              |
| 运行中服务的待生效版本：状态、本机 API、配置响应与 Web UI 提示                                              | US-K16                                              |
| 更新通道：`update channel`、`/etc/webmux/update-channel`、开发版通道与切回不降级                            | US-K17                                              |
| `install.sh` 开发版安装：`WEBMUX_CHANNEL`、当前开发版 `WEBMUX_VERSION`                                      | US-K11                                              |
| config init/path/show/validate/check、遗留功能配置忽略（US-K18 已退役）、核心终端基建、能力发现与有序退出   | US-K02–US-K04；US-K19–US-K21                        |
| 所有 TOML 配置项：访问、会话、提醒、存储                                                                    | US-A03；US-K03–US-K04；US-K08–US-K09；US-N01–US-N04 |
| service install/--dry-run/--force/start/stop/restart/status/logs/uninstall                                  | US-K05–US-K07                                       |
| version/version --json/help、VPN/HTTPS 代理与升级                                                           | US-K09                                              |
| 持久化文件、锁、写入入口与清单防漂移                                                                        | US-L10                                              |
| pnpm 与项目本地 Vite+、开发/构建、分层测试、共享 fake-agent 清单、跨栈 CI 分类、覆盖率与 Go 规范门禁        | US-L01–US-L02                                       |
| 文档与 spec 行数、单行长度、体积、目录树治理，以及用户故事 ID、范围、引用与退役一致性守卫                   | US-L08                                              |
| `AGENTS.md` 体积预算与规则下沉到 `docs/agent-rules/`                                                        | US-L11                                              |
| 文档可达性、相对链接与锚点、README 首页预算                                                                 | US-L12                                              |
| Storybook、多视口 PR 截图与交互 GIF、baseline、CI 与 release                                                | US-L03–US-L04                                       |
| 发布签名、签名密钥检查、发布前验证与密钥轮换                                                                | US-L13                                              |
| 开发版发布：`dev` Release、版本推导、跳过规则、只保留当前构建与独立签名密钥                                 | US-L14                                              |
| 源码文件命名与 500 行大小约定、Go 文件命名与大小守卫、前端文件命名与大小守卫                                | US-L15                                              |
| 按需本地性能剖析（`[perf]`、前后端慢操作与会话采样、FlightRecorder、本机 pprof 与 `perf report`）           | US-L16；US-K03；US-L10                              |
| 分层架构测试、线上 JSON 快照、本地状态空数组、集中错误映射、必填数组 Zod 契约与重新录制                     | US-L05                                              |
| agent 适配器接口、注册表、Claude 进程注册记录与隐私边界、契约测试与 agent 名称守卫                          | US-L05；US-Q01；US-Q03                              |
| 前端架构守卫：保留 ESLint 设计系统/模板规则、分层、重复代码、未使用代码与基线                               | US-L06                                              |
| Pullfrog 指定订阅模型与 GitHub Actions 密钥                                                                 | US-L07                                              |
| 前端质量基线、Vite+ 类型感知 lint、svelte-check --tsgo、Svelte 模板 lint、测试类型、wire 契约和失败路径回归 | US-L09                                              |
| URL token 片段消费与 WebSocket 子协议认证                                                                   | US-A06                                              |
| 桌面代码独立窗口、状态保留与收回                                                                            | US-I13                                              |
| run（含 Web 端保存启动配置）、显式环境、attach/observe、输入取消/等待与信号中断重试、分离和控制交接         | US-M01–US-M04                                       |
| ls/open/status、版本化诊断、停止实例和 stdio bridge                                                         | US-M05–US-M08                                       |
| Windows CLI、发行版优先级和路径/控制台适配                                                                  | US-M01–US-M06；US-O05                               |
| Quick/Named Tunnel、无 Token 启动链接与二维码、Token 本机查看与依赖下载                                     | US-N01–US-N04                                       |
| 隧道故障隔离、Web/本机持久开关、运行时应用与紧急关闭                                                        | US-N05–US-N06；US-M08                               |
| Web Quick/Named 配置、写入式凭据、恢复默认与配置指南                                                        | US-N01–US-N03；US-N07                               |
| 隧道期望/运行状态、动态模式/主机名、存储错误与设置能力                                                      | US-N06；US-N08；US-O09；US-O11                      |
| 托盘安装升级（含自动升级较旧服务）、启动方式、管理归属、按会话类型与工作状态的启停重启确认及按需恢复        | US-O01–US-O03                                       |
| 托盘登录启动、单实例、发行版、设置、状态与日志                                                              | US-O04–US-O07                                       |
| Windows 远程转发、敏感链接复制、退出托盘                                                                    | US-O08–US-O10                                       |
| 托盘与 WSL 服务的兼容、版本对应、降级运行与更新入口                                                         | US-O11                                              |
| Windows 安装程序的安装、升级、卸载、静默模式与托盘退出请求                                                  | US-O04；US-O12                                      |
| 托盘自动更新：检查调度、安装版识别、静默安装、便携版提示与“检查更新”                                        | US-O13                                              |
| 托盘更新通道：菜单与 `updateChannel`、开发版服务端下载、切换到开发版通道并更新托盘                          | US-O01；US-O11；US-O14                              |
| Tailscale 检测、节点 DNS、HTTPS 与现有入口只读状态                                                          | US-P01                                              |
| Tailscale Serve/Funnel 配置、回读确认、精确移除与公网风险                                                   | US-P02–US-P03                                       |
| WSL NAT 阻塞、Windows provider 选择与 operator 提示                                                         | US-P04–US-P05                                       |
| Tailscale 所有权、启动对账、失败关闭与来源并存                                                              | US-P06                                              |
| Tailscale 网页设置、立即生效、Funnel 确认与恢复配置文件设置                                                 | US-P07                                              |
| 托盘“公网访问”子菜单、一键 Tailscale Serve、未就绪引导与 Windows 节点确认                                   | US-P08；US-N06                                      |
| 端口转发网关 `/forward/{port}/`、转发凭据 Cookie 与兑换、上游状态                                           | US-R01；US-A02                                      |
| 转发兼容改写（Host、Origin、`X-Forwarded-*`、重定向与 Cookie）和路径前缀模式                                | US-R02                                              |
| 首页端口转发按钮与对话框、转发管理 API、`/ws/sessions` 转发事件                                             | US-R03；US-A05                                      |
| 会话监听端口检测（Linux/macOS）、会话页（终端/聊天视图）端口提示与 30000 及以上高端口默认过滤设置           | US-R04；US-R03；US-C02                              |
