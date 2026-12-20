# Linux 多用户模式（草案）

多用户模式仅面向 Linux，必须显式启用。默认仍是原有单用户模式，不改变命令行、配置、登录、状态目录、本地传输、界面或现有会话行为。Windows 多用户模式不在此 PR 范围内。

## 进程与权限边界

- 对外监听的网关以专用非 root 服务账号运行。
- 特权启动器由本地 socket 按需启动，只接受经过身份核验的本机网关连接。
- 启动器按解析出的 Linux UID、主 GID 和补充组降权后，启动固定的 worker。网关不能指定数字身份或任意命令。
- 每个 worker 及其终端状态限于一个 Linux 身份，使用独立、受保护的本地监听端点。

## 认证与身份解析

- 支持 PAM 用户名密码登录与 OIDC。配置为仅 SSO 时，关闭密码登录入口和后端接口；SSO 故障不恢复密码登录。
- 使用主机 NSS 配置解析系统账号，例如经由已配置的 SSSD；WebMux 不直连 LDAP。
- 默认拒绝 UID 为 0 的账号。按可信来源地址限制登录速率，并限制并发 PAM 认证数，不按用户名锁定账号。

## 服务与会话生命周期

- 提供可选的系统级 systemd 单元。重启网关不应终止普通 worker 或 PTY 会话。
- 浏览器退出不会终止后台终端任务，可以在重新登录后接回。
- 管理员显式撤权会断开连接，并只终止该用户由 WebMux 管理的会话。外部身份源撤权的生效时机与本地即时撤权分开处理。

## 启用前的验收

- 用两个 Linux 账号验证文件、Git、终端与 WebSocket 的隔离，并检查身份失效后不能接管旧会话。
- 验证仅 SSO 模式、管理员撤权，以及网关重启后 worker 和终端存活。
- 用已有配置和已有会话验证单用户模式兼容性。

实现与端到端测试仍在进行。本文记录设计边界，不表示上述验收已经通过。

## Ordinary managed browser state

The ordinary managed gateway partitions private browser state by an opaque
authenticated actor scope. OIDC uses the verified identity and worker
incarnation for the scope; PAM uses a new scope per gateway login. A gateway
restart can discard the browser cache without affecting a running worker
or its terminals. Legacy shared private cache entries are not adopted.
Harmless device preferences are intentionally shared.

The browser also carries a separate expected-session marker on managed API
and WebSocket requests. It does not authenticate the request. The current
cookie and the worker authorization are still required. An outdated tab
cannot silently act as the account that most recently signed in. Successful
sign-out retires matching tabs without stopping the account's worker. A
failed sign-out does not clear the active view. Administrator revocation is
separate and applies to the exact managed worker incarnation and its sessions.

To avoid competing with terminal/API requests during startup, the ordinary
gateway serves only exact, packaged app assets through a separate bounded
lane after cookie authentication. It does not serve worker files, user
content or the SPA document through that lane.

These changes are not a boundary against malicious code running on the
same browser origin. Use separate origins for mutually untrusted web
content. Likewise, worker Unix sockets and operating-system credentials
do not isolate the shared host network or localhost ports. When retiring
an account, revoke its managed worker and review its files before
reassigning the UID.
