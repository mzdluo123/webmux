# 连接、认证与访问边界

启动配置、创建会话与本机 Agent 工具检测见 [创建会话与选择启动位置（B）](launch.md)。

## A. 连接、认证与访问边界

- **US-A01 连接服务**：作为使用者，我希望在浏览器中连接自己的 WebMux，以便在不安装终端客户端的情况下操作服务器。
  验收要点：
  - 登录页、工作区、设置页与浏览器标签页使用统一的 WebMux 标志，明暗主题下均可辨认；
  - 打开页面后检查服务可用性：首次探测期间不闪现登录卡片（短暂窗口内保持主题底色，超时后显示轻量连接提示），已认证过的浏览器在工作区/会话路由首帧直接展示应用外壳骨架并并发探测健康与能力，仅在需要认证（401）时切回登录页；
  - 非认证类连接失败（网络不可达、服务离线或 5xx）显示独立的连接失败与重试界面，并提供手动切换共享 Token 登录入口；
  - 未设置 token 的服务可直接进入；
  - 按需加载的页面在极短延迟内不闪现加载文字，超时后显示加载状态，下载失败时提示刷新重试。
- **US-A02 共享 token 登录（遗留兼容）**：作为已有静态配置或自动化测试的使用者，我希望继续通过配置中的共享 token 登录，以便平滑迁移而不破坏旧部署。
  验收要点：
  - 新安装的默认 `config.toml` 不写入硬编码随机 token（保持 `token = ""`），改由 US-A11 的单页浏览器初始化完成认证配置；
  - 仅当配置或 `--token` 显式设置了非空静态 token 时，登录页才呈现共享 token 表单及说明（问号提示默认收起，鼠标悬停/键盘激活/手机点击展开，Escape 或外部点击关闭，配置路径窄屏可换行且无横向溢出）；
  - 启用认证后，正确凭据（主密码/Passkey 签发的会话令牌、可选命名 API 令牌或显式遗留共享 token）才能访问 HTTP API 与 WebSocket；HTTP 只接受 `Authorization: Bearer`，WebSocket 只接受 Bearer 或 token 子协议，`webmux_token` Cookie 与 URL 参数都不能认证；
  - 端口转发凭据 Cookie `webmux_forward` 独立于 token，只能访问 `/forward/` 网关，不能认证 `/api/` 与 `/ws/`，见 US-R01；
  - 当前浏览器保存当前会话或遗留 token；
  - 错误、过期或已撤销的凭据触发重新认证提示；
  - 本机套接字采用同用户身份校验，见 US-M08；
  - 启用网络 MCP 时 `/mcp` 只接受同一 owner Bearer；会话 ID、Cookie 和 URL 不能认证，凭据仍可调用完整 REST 并启动任意 argv，不是工具级权限。
- **US-A03 可信网络访问**：作为部署者，我希望控制监听地址和允许的浏览器来源，以便只从预期的本机或可信 VPN 入口操作终端。
  验收要点：
  - 默认仅监听本机回环（127.0.0.1:7681），终端启动与 `webmux start` 输出使用 `http://localhost:<port>`（满足 WebAuthn RP ID 要求），局域网或可信 VPN 访问可改为 0.0.0.0:7681；
  - 默认启动与 `config init` / `config listen` 不写入硬编码随机 token；未完成初始化时服务处于 `uninitialized` 状态，保护全部业务接口；
  - 仅本机模式（`local_only`）只放行直连回环同源浏览器请求（校验回环源 IP、无代理转发头、精确 `Origin` 与 `Sec-Fetch-Site`），并阻止启用 Tunnel/Tailscale，直到升级为主密码或 Passkey 保护；
  - 只有显式传入 `--insecure-no-auth` 且监听 loopback 且未启用 Tunnel/Tailscale 时才允许完全关闭认证；
  - 隧道与 Tailscale Serve/Funnel 启动链接与二维码不含 token，且支持已配置主密码或 Passkey 的实例；
  - 监听 loopback 时校验请求 Host（防止 DNS 重绑定），非 loopback 监听接受任意合法 Host（如局域网主机名或 Tailscale MagicDNS），并始终校验 Origin（同源、allowed_origins 或受控公网来源）；
  - 认证和来源检查同时覆盖终端与文件、仓库、代码接口；
  - 网络 MCP 默认关闭；`[mcp] enabled=true` 必须已有非空根 token，空值失败，loopback 也不豁免；
  - 所有 MCP 方法保留 Host / Origin 校验，仅在 TCP 精确 `/mcp` 开放，不暴露 Unix / P2P 端点；详见 US-S25。
- **US-A04 查看服务与能力**：作为部署者，我希望知道服务是否在线、会话数量及 Git/仓库能力是否可用，以便定位连接或环境问题。
  验收要点：
  - 健康检查返回可用状态和会话数；
  - 配置接口提供默认目录、主机名和工作区能力，不返回 token；
  - 首页展示连接与能力异常。
  - 侧栏底部的主机状态入口可点击查看主机名、连接状态、当前传输路径（`WebSocket` 或含候选类型与 IP 族的 `P2P 直连`，见 US-H12）、往返延时（直连生效时优先采用 P2P 控制通道 RTT，否则采用健康检查 RTT）、系统负载（1/5/15 分钟与核心数）、可用/总内存和已用/总交换空间；
  - 切换主机或更换传输路径时，测量中与数值共用延时位置，Relay 会话固定混合传输描述高度，常规连接按单行显示传输路径。窄栏保留可操作的状态入口，详情空间不足时可滚动，连接状态即时更新并由独立的状态区域播报。
  - 往返延时高于 200 毫秒，或 1 分钟负载高于核心数的 50% 时，状态灯变黄并在提示中说明原因；平台无法提供负载、内存或交换空间（含主机未配置交换空间）时对应行不显示。
- **US-A05 脚本访问**：作为进阶使用者，我希望通过 REST 和 WebSocket 操作会话，以便接入自己的脚本或客户端。
  验收要点：
  - 提供会话、配置、目录、上传、仓库与代码（含文件操作）接口；
  - 列表和终端分别提供实时流；
  - 遵循相同认证、错误和生命周期边界，详见 [协议](../../protocol.md)。
- **US-A06 带凭据链接登录**：作为使用者，我希望打开带 token 片段的访问链接就能登录，以便从终端或托盘把入口带到手机。
  验收要点：
  - 前端读取并保存 `#token=` 后立即移除地址栏和当前历史记录中的片段；
  - 片段不发送到服务器；
  - WebSocket 认证通过子协议携带 token，不放入请求 URL 或 Cookie；
  - 链接仍是敏感入口。
- **US-A07 切换界面语言**：作为在中文或英文环境下工作的开发者，我希望网页界面默认跟随系统语言，也能随时在登录页或设置页手动切换简体中文与 English，以便用熟悉的语言浏览工作区、终端和设置而不中断当前会话。
  验收要点：
  - 网页前端内置简体中文（`zh-CN`）与英语（`en`）消息目录，编译与运行期间不请求外部翻译服务或 CDN；
  - 语言偏好支持“跟随系统 / Follow system”（默认）、`简体中文`、`English` 三项：显式选择保存在当前浏览器的 `webmux.locale`，选择“跟随系统”移除该键，认证失效清理凭据时保留本机语言偏好，且不写入服务端 `/api/settings`；
  - “跟随系统”按浏览器 `navigator.languages` 顺序匹配首个 `zh*` 或 `en*` 标签，无中文的非空其他语言标签回退为 `en`，空列表回退为 `zh-CN`；系统触发 `languagechange` 或同源标签页修改 `webmux.locale` 时自动同步；
  - 未登录门禁页（`ConnectionGate`）与“设置 → 外观与阅读”均提供语言切换，服务端设置尚未就绪时也不阻塞语言切换；
  - 切换语言后，`<html lang>`、浏览器标签页标题、全部已挂载界面文案（含终端 OSC 8 外部链接确认对话框）、前端契约校验提示及本地化日期数字格式立即无刷新更新，不依赖浏览器自身弹窗语言，不重新加载页面、不断开现有终端或聊天连接，已输入的表单草稿保留。
- **US-A10 配对并启用官方中转**：作为宿主使用者，我希望确认公网风险后通过 GitHub 配对自己的主机，以便获得固定 HTTPS 入口而不复制长期 Token 到手机。
  验收要点：
  - Relay 配对、设置与 WSS 基线属于核心，默认关闭；配对由用户显式发起，启用前须确认公网 Shell 风险，保留足够长的本机恢复 Token；
  - 在官方中转设置试用节点支持的 QUIC/UDP，候选链路独立通过授权与回源验证才替换 WSS/TCP。试连失败保留原连接，设置页和 CLI 可核对实际生效协议、最近试连与回源结果；
  - 官方 HTTPS 控制地址、控制受众与 WSS 传输内置于开源代码，省略 `[relay]` 即可开始配对；显式 TOML 字段覆盖对应默认值，未覆盖字段保留默认值，不内置私钥、OAuth Secret 或用户凭据；
  - 设备配对由宿主持有单个活动尝试，可取消、到期和重新发起；v2 协议必须提供有效机器 ID，同一账号可绑定多台不同机器（默认每账号最多 10 台），同账号同机器 ID 已有绑定或达到上限时返回冲突；
  - 创建防重复，浏览器刷新、切标签与导航返回恢复原用户码和有效期；离开页面保持宿主查询，进程重启丢失授权上下文时明确报告中断；
  - 机器 ID 独立保存于 `relay-machine.json`，不由硬件或密钥派生，解绑和丢失 Relay 设置不删除；损坏、锁冲突或初始化落盘失败阻止新配对，不静默换 ID；
  - 未配对主区展示用途、信任说明和「使用 GitHub 配对」；授权中原位展示用户码、复制、GitHub 入口、失效倒计时、等待说明与取消，倒计时仅表示验证码有效期；准备、等待和重试共用授权布局，轮询保留当前验证码的选择与复制焦点；
  - 完成后显示账号与公网开关，配对成功保持关闭；启用前说明公网 Shell 风险及 Relay 可读取转发内容。当前管理授权及宿主回源可用时，可复制或打开固定地址；
  - 网络、上游及限流失败保留同一尝试和取消，宿主按间隔、Retry-After 与退避继续查询；明确拒绝或过期清理待配对密钥，由用户重新开始；
  - 创建、启停、重连及删除的响应未知时先核对宿主操作结果，不盲目重发；异常处可检查状态，核对成功后清除过期错误；
  - 删除绑定位于次级危险操作区；记录删除即清除身份并允许新配对，旧直连关闭未确认时单独警告，旧地址失效与新配对取得新地址均明确说明；
  - 公开控制面可经 CDN；宿主使用 Go 系统 CA（可追加 RootCA）、域名、有效期和 TLS 1.3，不额外固定控制 SPKI；分配 WSS 的 pin 与 TURN 服务身份校验不变；
  - 本机只接受 v3 绑定状态，不迁移 v1/v2；旧格式阻止 Relay 连接，破坏性升级先备份清理旧绑定状态，保留独立机器 ID；
  - 切换界面语言时，配对状态、有效期与已打开的风险确认保持不变；文案与已保留的授权错误立即更新，不重新发起配对或自动确认公网访问。
  - Relay 设置分别显示「管理连接」和「应用回源探测」；最近探测时间以浏览器所选语言显示，从未探测时显示「暂无探测记录」。
  - 「连接诊断」显示 WSS 基线、控制面可达性及端点来源、TURN、TCP、节点和版本；逐浏览器显示实际交互路径及脱敏回落原因；
  - 手动开合连接诊断、路由分配与候选连接时，各区独立过渡高度。轮询即时更新，系统开启减少动态效果时直接切换。
  - 关闭立即停止连接，保存失败仍保持关闭；状态文件损坏或锁冲突不能恢复旧授权或自动重新暴露公网；
  - 管理断开或租约失效撤销公网与派生访问。宿主按有效管理授权及当前回源登记固定 HTTPS 地址，节点须在实际工作连接通过首次 mTLS 探测后才能转发请求；
  - 有效期上限由签发端限制，接收端只检查是否到期，几秒时钟偏差不会因超出未来上界误拒绝新质询或分配；控制消息签发有效期为 60 秒，心跳每 10 秒发送、失联撤权仍为 30 秒，签名、单次 nonce、请求关联、受众及代际校验保持生效；
  - 管理连接继续使用 `webmux-relay.v2` 和独立 WSS；签名宿主发行物内置受管 `frpc`，业务经 WSS 到分配节点，宿主只需允许 DNS 和出站 TCP/443，通过 WebSocket Upgrade 及端点证书校验；
  - 周期探测失败或通知过期时，当前授权及本机回源仍有效就保留地址和链接。通知过期显示未知，仍显示当代最近一次实际探测时间；授权代际改变时清除旧观测。
  - `frpc` 或本机回源中断清除可用访问链接，管理连接仍可处理撤权。同一节点恢复后重新验证实际回源，缺件、版本或信任检查失败不影响本机 PTY，也不改走旧传输；
  - 本机状态与 CLI JSON 在一个 `relay` 对象内报告 `controlReady`、`dataReady`、三态 `dataReachability` 及可选 `dataCheckedAt`；`dataReady` 仅表示当前观测有效且探测成功，`transport` 保持 `wss`；
  - Relay 单点执行普通流准入，每账号最多 128 个等待者、最长 15 秒；过载返回 429，宿主清理旧流期间不因重复计数误拒绝新流，已发送请求不重放；
  - 未选择或裁剪 P2P 时仍能使用 WSS，明确显示交互优化不可用，不偷偷加载 Pion 或启动 P2P I/O。
- **US-A08 GitHub 登录自己的主机**：作为跨设备使用者，我希望在手机登录同一个 GitHub 账号并打开自己的在线主机，以便免输长期 Token，同时保留账号与主机隔离。
  验收要点：
  - 后台仅列出当前数字账号拥有的主机，GitHub 名称只作显示；无邀请、跨账号、撤销或离线访问不能取得授权；
  - 后台「Open WebMux」在新标签页进入主机，原标签页保留主机列表；首屏与状态刷新后的入口行为一致，新页面不能通过 `window.opener` 控制原页面；
  - 固定回调、浏览器绑定 state 与 PKCE、一次性短期 code 共同保护跳转；兑换并发只能成功一次，不重放未知结果；
  - GitHub 回调兼容可选 `iss`，提供时须精确匹配 GitHub issuer；重复、未知及错误 issuer 参数仍拒绝，不绕过浏览器事务 Cookie、state 或 PKCE；
  - 宿主签发 Secure、HttpOnly、SameSite=Lax、限定公共 Origin 的绝对期限 Cookie；不在 URL、日志或网页设置中暴露长期 Token 或秘密；
  - 浏览器登录绝对有效期最多 12 小时；暂时 control 断线立即暂停访问并关闭派生连接，恢复后由控制面重新验证原后台会话、邀请、所有者及绑定，原 Cookie 才能继续使用，到期时间保持不变；
  - 整版切换保留固定 HTTPS 地址、GitHub 登录与授权 Cookie 的校验和撤权规则；登录、文件和全部 `/forward/*` 经 frp 基线，已授权交互仍可按实际测量使用 WebRTC 直连或 TURN；
  - 已通过首次回源验证的现有路由继续接受有权的新请求和已建立的终端连接，即使周期探测通知延迟或缺失。真实转发失败按受影响请求报告，已发送的输入或写请求不会重放；
  - 暂时重连、登录过期、授权撤销与直连 Token 无效分别呈现；重连期间保留已挂载页面，左下角状态指示提供再次检查和官方登录入口，过期、撤销与未登录以门禁页提供官方登录入口，校验同源应用返回路径后回到原终端页面，不自动重放输入或业务写请求；
  - 断线期间注销、撤销、解绑、换钥、移出邀请名单及明确关闭 Relay 都阻止旧会话恢复；宿主重启清空内存登录记录。
  - 控制面 Cookie 写请求验证精确 Origin 和 CSRF，`/forward/` 转发网关写请求验证精确 Origin（无 Origin 时要求 `Sec-Fetch-Site: same-origin`）并拦截跨站/兄弟子域子资源，WebSocket 校验 Origin；
  - 设备密钥、本机会话内进程或长期 Token 不能单独签发浏览器 TURN 凭据；PeerConnection 关闭或协商失败时立即回收每会话 ICE 配额，TURN 续期顺延活动连接寿命；
  - 退出和撤销关闭相关 HTTP、WebSocket、P2P 和转发访问，但保留 PTY 进程；不能将节点断连、超时或新代际 ACK 冒充旧代际全部访问已关闭；
  - 所有者可在账号控制台确认「Delete machine」，请求校验登录、邀请、Origin、CSRF、归属和绑定代际；确认记录删除即从列表移除，旧访问关闭未确认时明确警告，不等待离线旧宿主 ACK；
  - 删除后旧地址失效，全新账号授权生成不同标识和地址；迟到删除不能撤销新绑定，机器 ID 不能用于跨账号覆盖或删除；
  - 整个绑定或连接代际撤销时，先拒绝新访问并关闭派生访问，再发送精确关联的 ACK；管理流半关闭后等待对端读完并关闭，最迟到原撤销消息期限结束，不恢复授权或重放请求；
  - 端口转发仅作为 WebMux 内部入口，不提供任意网站的独立 GitHub 访问网关。
- **US-A09 管理中转节点与授权**：作为中转运营者，我希望经受限 CLI 集中管理节点、邀请与秘密，以便分开部署 WSS 和 TURN，而不让普通登录账号获得运营权限。
  验收要点：
  - 独立控制面持久化 PostgreSQL；管理 CLI 经同用户 Unix socket 调用管理 API，不开放运营网页或公网管理端口；
  - 配对和删除保留事务互斥、单次消费、邀请与代际检查；整版切换保持固定地址、绑定、宿主密钥和授权/撤销记录，只关闭旧路由和旧代际后启用新分配；
  - 首次连接前预置节点 CA 签发的客户端证书及匹配私钥，控制面同时校验证书链与管理员登记的节点 SPKI，不从首次连接学习身份；
  - 支持 WSS-only、TURN-only 和双能力节点；按用途发现地址，禁止向 TURN-only 分配 WSS 流量，也不自动改变既有宿主 Origin；
  - 节点可单独开放实验 QUIC 数据入口。未协商能力的宿主保持 WSS；并行试连受原宿主配额和租约约束，节点撤权同时关闭正在使用和测试中的连接；
  - 配置按版本和摘要校验并区分 desired、实际 applied、pending-restart；运行中的中断变更须批准精确版本及组件，失败保留最后有效状态；
  - 秘密以部署主密钥加密保存，经认证通道按节点和用途交付；冷启动控制面不可达时不恢复旧秘密或授权，运行中失联有界撤权；
  - 自营 WSS 节点在私有网络运行原版 frps；按管理代际限制代理分配和工作连接，回源用分配专属 mTLS，探针必须经过实际工作连接；组件或注册成功不等于回源就绪；
  - 同一注册的周期探测只更新观测。首次探测未通过、注册或分配失效时节点停止路由；失效后重新开放业务须重新验证当前注册。单个工作连接故障不驱逐健康交互；
  - Relay 网关统一执行宿主和账号普通流准入，管理流独立；64 个普通流中 bulk 至多 56，账号等待上限 128，最长 15 秒；
  - 原版 coturn 使用账号 allocation 数、每会话带宽及节点容量限制，不宣称共享账号带宽桶、累计流量额度或凭据到期立即清除 allocation；
  - Docker 使用 `--init`，代理分别监督并回收 frps 与 coturn；一方故障不重启健康的另一方，容器升级仍会中断存量连接；
  - 宿主、控制面与节点固定配套制品，同一维护窗口停旧入口、确认撤权、验证新管理与真实业务后再开放。不混合版本；回滚先全停并撤销新代际，再从当前数据库以新代际恢复已验证制品，不恢复旧权限；
  - 联合验收分别记录管理、组件、回源与真实 PTY 收发证据；构建、镜像发布或任一组件就绪不能代替业务验收。
  - Dokku 分离控制面、数据节点和不暴露公网的 PostgreSQL；节点私网直连控制面，保留 CA、SPKI 与 mTLS，不跟随公开控制 CDN 放宽；
  - 公网 HTTPS 上游模板来自镜像 `/app/nginx.conf.sigil`，保留 Host、WebSocket 与 Origin/CSRF，不改全局 Nginx 或占用 UDP 443；
  - 服务证书持久 P-256 同 key 续签；节点 CA 签发私钥离线，运行容器仅最小私密挂载；宿主既有 BBR/cake 策略不由容器更改；
  - 公共文档记录客户端接入前提、切换顺序和验收要求；管理员配置和秘密交付留在受限服务端指南，见[部署与切换](../../deployment/official-relay.md)。
- **US-A11 网页单屏初始化、混合凭据登录与安全管理**：作为使用者，我希望在本机浏览器内直接完成首次初始化而无需切回终端抄码，可以按需选择访问密码、Passkey 或仅本机模式，并在之后随时升级保护、管理多设备会话与凭据。
  验收要点：
  - 首次启动且未配置遗留静态 token 时，服务进入 `uninitialized` 状态；本机直连回环浏览器（校验回环源 IP、无代理转发头、同源 `Origin` 与 `Sec-Fetch-Site`）可直接单屏完成初始化，无需终端安装码；访问 `127.0.0.1` 或 `::1` 时自动无感重定向至同端口 `localhost`；
  - 远程/代理首次访问或显式启用 `--require-setup-code`（`[auth] require_setup_code = true`）时，启动输出 `http://localhost:<port>/setup#code=<code>` 与 30 分钟一次性认领码，浏览器消费 `#code=` 后立即从地址栏和历史记录移除，提交认领码与凭据一步完成初始化；
  - 单屏初始化提供三种路径并一步直达工作台：设置访问密码（Argon2id 哈希，至少 8 位，兼容 localhost/局域网 IP/手机）；
  - 或一键创建 Passkey（纯 Go 校验 WebAuthn `attestationObject`/COSE 公钥与签名，支持 ES256/EdDSA/RS256，校验 `rpIdHash` 与 `signCount`）；
  - 或选择仅本机使用（`local_only`，仅允许本机直连回环同源访问，远程暴露保持锁定）；
  - 初始化完成后进入工作台时，初始化卡片柔和退场，桌面展开侧栏下品牌图标平滑衔接至侧栏顶栏，侧栏与主工作区依次入场（开启「减少动态效果」时直接切换）；
  - 凭据与可撤销会话持久化于 `<state_dir>/auth.json`（文件锁保护、损坏或不可读时 fail-closed 返回 503），采用每设备独立的 `Authorization: Bearer` 与 WebSocket 子协议令牌；
  - 登录页在 `ready` 状态下按已配置凭据展示 Passkey 一键登录、访问密码登录、新域名配对指引与（有余量时）折叠的一次性恢复码入口；
  - “设置 → 安全与登录”在 `local_only` 状态下提供一键升级为访问密码或 Passkey；
  - 在 `ready` 状态下支持管理访问密码（设置/修改/在有 Passkey 时移除）、管理 Passkey（添加/删除，仅剩最后一枚且无密码时禁止删除）与 5 分钟一次性配对（`/pair#code=`）；
  - 同一设置区支持查看/撤销已登录设备会话（记录并展示每台设备的 IP 地址、登录 IP 与最近 IP 变更、登录时间、最近活跃时间、有效期、登录方式与客户端信息，当前设备置顶并按最近活跃排序）、重生成恢复码与创建/吊销可选命名 API 令牌；敏感变更要求 5 分钟内 Step-Up 二次验证（支持 Passkey 断言或当前密码确认）；
  - 本机 CLI 提供 `webmux auth status|setup|pair|reset`（经同用户 Unix 套接字操作运行中实例，`reset --force` 支持在线与离线恢复；禁止 WebMux 会话内进程调用任何 `/local/v1/auth/*` 写操作）。

- **US-A12 同源多主机聚合与统一多主机侧栏**：作为在同一台机器同时运行多套 WebMux 实例（例如 Windows 原生与 WSL）的使用者，我希望通过主实例的单一入口地址与统一认证在同一侧栏中直接看到各个本地主机的项目与会话，并在同一条公网入口下使用远端主机的终端、聊天、工作区、端口转发和后台推送。
  验收要点：
  - 主实例配置 `[[hosts]]`（`id`、`name`、`url`、`token`、`platform`、可选 `distro`）时，仅允许指向本机回环地址（`127.0.0.1`、`::1`、`localhost`）以防 SSRF，`id` 校验同前端命名空间规则并保留 `local` 给主实例；
  - `webmux config host set|remove` 支持以 `--token-stdin` 经标准输入安全写入或移除 `[[hosts]]` 条目（避免下游凭据出现在命令行参数中，可选 `--distro` 透传发行版标识），保留其余配置与用户自定义主机并在发布前完成完整配置校验；
  - 诊断配置与 `GET /api/hosts` 仅暴露安全元数据（含系统 `platform` 与 Linux/WSL 发行版 `distro`），不泄露下游 `token` 或内部监听地址；
  - 入口层暴露 `GET /api/hosts` 只读目录与 `GET /ws/hosts` 轻量汇总流，实时同步本机与各远端主机的在线状态、发行版标识、活跃会话数、待关注计数与已启用功能能力摘要；单主机模式下不展示多余主机图标与目标主机选择器并维持根路径 `/`；
  - 远端主机的 `/hosts/<hostId>/api/*` 与 `/hosts/<hostId>/ws/*` 由主实例经 TCP 反向代理至下游回环监听，复用主入口认证（主 Token / Passkey / Official Relay）与 Origin 校验；
  - 代理出站清除外部 `X-Forwarded-*`、主入口凭据与 Cookie，改写 `Host`/`Origin` 并按需注入下游凭据（HTTP `Authorization: Bearer`、WS `webmux.token.*` 子协议）；
  - 代理层对 `/hosts/<hostId>/*` 采用显式执行面放行清单：
    - 放行健康/能力/配置/设置、终端主题、原生历史、上传、Agent 配额、会话/混合会话/聊天/交接、仓库/项目/文件、启动配置/Agent 工具、端口转发（不含 `/api/forwards/tickets*`）与对应 WebSocket 流；
    - 拦截 `/api/auth*`、`/api/relay*`、`/api/push*`、`/api/hosts*`、`/ws/hosts`、`/api/tunnel*`、`/api/tailscale*`、`/api/p2p*`、`/api/voice*`、`/ws/voice`、`/api/perf/events`、`/local/*`、`/mcp*`、嵌套 `/hosts/*` 及未列明路径，统一返回 404；
  - 远端端口转发隔离在 `/hosts/<hostId>/forward/{port}/`，由主入口签发 `Path=/hosts/<hostId>/forward/` 的 `webmux_forward` Cookie，并在服务端自动换取缓存下游转发 Cookie；
  - 下游识别回环聚合前缀以完整支持 `prefix: "keep"` 与 `X-Forwarded-Prefix`，响应改写保持 `Location`、`Set-Cookie Path` 与 `Access-Control-Allow-Origin` 携带完整主机前缀；
  - 远端主机注意力信号与已订阅的 Prompt Cache 即将过期提醒均由主入口观察器接入单 Origin Web Push，载荷携带可选 `hostId`，`web/public/sw.js` 点击携带合法 `hostId` 的通知时打开 `/h/<hostId>/s/<sessionId>`，缺省时保持 `/s/<sessionId>` 兼容；
  - 前端在多主机模式下将所有在线主机的项目、工作树与直连会话整合到同一侧边栏（队列与工作区树同步聚合，包含置顶、收起轨道与 `Cmd+K` 切换），并在项目与直连行标注 Windows、macOS 或对应 Linux/WSL 发行版图标（Debian、Ubuntu、Red Hat、Arch、Fedora、Alpine、openSUSE、Kali、NixOS 及通用 Linux）；
  - 本机主实例保留根路径 `/`（兼容 `/h/local/...`），远端主机使用 `/h/<hostId>/...`；跨主机点击项目或会话时侧栏保持常驻不卸载，仅切换 `activeHostId`、`ClientTransport` 前缀与主内容区并按主机缓存能力发现结果；
  - 主入口能力快照（`primaryCapabilities`）与当前主机能力分层维护，切换聚合远端主机时不卸载主入口 P2P 与推送运行时；终端 `clientId` 与主机级本地存储按 `hostId` 独立保存；终端主题变更并发广播至主入口与全部在线从主机，并在从主机上线或重连时自动补同步；
  - 设置路由统一归并至全局 `/settings`（含 `/settings/tunnel|tailscale|relay`）；访问 `/h/<hostId>/settings*` 自动规范化为 `/settings*` 并经查询参数保留返回目标主机与会话；
  - 设置页移除顶部全局主机选择器，改为 5 个大类（通用、环境与效率、网络与远程访问、通知与应用、安全）与兼容旧锚点跳转；控制面（安全、Cloudflare Tunnel、Tailscale、Official Relay、P2P、Push）与语音识别始终绑定主入口并在多主机模式下标明作用域；
  - 用户偏好（`quickCommands`、`codeReader`、`preview`、`ignoreHighPorts`）统一归主入口同步，工作区运行态（`sessionPins`、`worktreePins`、`homeWorktrees`）经按主机引用计数的共享连接池隔离同步；启动配置卡片在多主机模式下直接聚合展示各主机配置与工具并支持原位筛选、编辑、重扫与更新检查；
  - 新建会话、快速开始 Composer、添加仓库与端口转发提供按需目标主机选择器；
  - 侧栏底部状态栏展示平台/发行版图标与聚合在线/负载摘要，二级弹层展示全局入口连接、各主机指标（含 Windows CPU/内存/页面文件与 WSL 负载/内存/交换空间）及跨主机 Agent 配额；若有远端主机离线，侧栏与弹层提供紧凑离线提示与重试入口。

依据：

- [主机配置校验](../../../internal/config/hosts.go)、[主机配置 CLI](../../../cmd/webmux/config_host.go)、[发行版探测](../../../internal/wsl/distro.go)、[多主机聚合](../../../internal/hostproxy/aggregator.go)
- [远端反向代理](../../../internal/hostproxy/proxy.go)、[远端端口转发网关](../../../internal/hostproxy/forward.go)、[主机路由前缀](../../../web/src/platform/host-path.ts)、[推送 Service Worker](../../../web/public/sw.js)
- [多主机前端状态](../../../web/src/hooks/shared/hosts.svelte.ts)、[从主机实时池](../../../web/src/hooks/shared/peer-hosts.svelte.ts)、[主机平台图标](../../../web/src/components/shared/HostPlatformIcon.svelte)、[主机目标选择器](../../../web/src/components/shared/HostTargetSelect.svelte)
- [分主机设置连接池](../../../web/src/domains/settings/host-settings-client.svelte.ts)、[远程访问汇总卡片](../../../web/src/components/settings/RemoteAccessSettings.svelte)、[主入口作用域提示](../../../web/src/components/settings/PrimaryHostScopeHint.svelte)
- [多主机状态弹窗](../../../web/src/components/shared/MultiHostStatusPopover.svelte)、[宿主机指标列表](../../../web/src/components/shared/HostMetricsList.svelte)

- [认证服务](../../../internal/auth/service.go)、[密码认证](../../../internal/auth/password.go)、[WebAuthn 校验](../../../internal/auth/webauthn.go)、[认证接口](../../../internal/api/auth.go)、[本机直连边界](../../../internal/api/loopback.go)、[认证 CLI](../../../cmd/webmux/authcmd.go)
- [单屏初始化页](../../../web/src/pages/SetupPage.svelte)、[引导进入动效](../../../web/src/hooks/shared/onboarding-enter-transition.ts)、[设备配对页](../../../web/src/pages/PairDevicePage.svelte)、[安全与登录设置](../../../web/src/components/settings/SecuritySettings.svelte)

- [统一品牌标识](../../../web/src/components/shell/Brand.svelte)、[品牌图标](../../../web/public/icon.svg)、[浏览器图标入口](../../../web/index.html)
- [应用入口](../../../web/src/App.svelte)、[Token 说明](../../../web/src/components/shared/TokenHelp.svelte)、[配置命令](../../../cmd/webmux/configcmd.go)
- [语言控制器](../../../web/src/lib/locale.ts)、[语言切换组件](../../../web/src/components/shared/LocaleChoice.svelte)、[消息目录](../../../web/messages/en.json)
- [启动与 token 生成](../../../cmd/webmux/main.go)、[API 路由与安全检查](../../../internal/api/router.go)、[Host 校验](../../../internal/api/host.go)
- [Relay 公共授权协议](../../../protocol/relay/access.go)、[节点配置及身份协议](../../../protocol/relay/node.go)、[撤销与流边界](../../../protocol/relay/stream.go)
- [Relay 配对设置](../../../web/src/components/settings/RelaySettings.svelte)、[宿主授权流程](../../../cmd/webmux/relay_enrollment.go)、[配对规格](../../../openspec/specs/official-relay-pairing/spec.md)
- [Relay 就绪状态](../../../web/src/components/settings/RelayReadiness.svelte)、[授权与回源观测](../../../cmd/webmux/relay_health.go)
- [安全说明](../../../SECURITY.md)。
