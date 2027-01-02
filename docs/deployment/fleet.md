# 集中管理多台设备

通过一台 Linux 或 Windows 主控端统一管理多台主机（路由器、个人开发机或 Linux/Windows 共享计算服务器），浏览器从同一个 HTTPS 入口登录并按 `<base_path>/<slug>/` 访问各节点。
Windows 主控服务、Windows 单用户/多用户节点及 NSIS 集群安装向导详见[Windows 集群模式部署](fleet-windows.md)；单台主机日常使用请按[安装与升级](install-and-upgrade.md)直接部署，单机与官方 Relay（FRP）流程保持默认。

多机集群把节点传输与单用户/多用户隔离解耦：`single-user` 节点与 `multi-user` 节点共用同一主控端、同一出站 WSS 通道、同一套节点认证选项、同一套用户授权选项和同一套浏览器挂载路径。

## 架构与模式选型

所有节点均运行 `webmux fleet-node --config /path/to/node.json`，主动向主控端建立出站 WSS 连接（`/__webmux/fleet/control` 与 `/__webmux/fleet/data`）。节点位于 NAT 之后即可直接接入，无需开放入站监听端口；主控端在控制通道建立前后均不会主动回连节点。

| 维度       | `single-user` 节点                         | `multi-user` 节点                                      |
| ---------- | ------------------------------------------ | ------------------------------------------------------ |
| 适用场景   | OpenWrt 路由器、嵌入式设备、单人或共享主机 | 实验室、团队共享 Linux 计算服务器                      |
| 运行账号   | 服务账号（专用账号或 OpenWrt `root`）      | 专用非特权账号 `webmux-gateway`（拒绝 `root` 运行）    |
| 本地进程   | 进程内 Worker；无 PAM/NSS/Launcher/systemd | 本地 `multi-launcher` 按 Linux 系统账号启动独立 Worker |
| 连接方向   | 出站 WSS 至主控端，无入站端口              | 出站 WSS 至主控端，无入站监听 TCP 端口                 |
| 节点认证   | mTLS、Bearer 共享凭据，或同时启用          | mTLS、Bearer 共享凭据，或同时启用                      |
| 浏览器入口 | `<base_path>/<slug>/`                      | `<base_path>/<slug>/`                                  |

### 节点认证（单用户与多用户通用）

- **mTLS 客户端证书（生产集群推荐）**：节点配置 `tls_cert` 与 `tls_key`（可选 `ca_file`、`server_name`、`dial_address`）。
  主控端支持固定 DER 证书 64 位小写十六进制 SHA-256 指纹（`ClientCertSHA256` / `client_cert_sha256`），或指定签发 CA（`ClientCA` / `client_ca`）与可选 `ClientDNSName` / `client_dns_name`（默认匹配节点 slug）。
- **Bearer 共享凭据**：每台节点准备独立的 32 字节随机凭据，以无填充 Base64URL（43 字符）保存于配置目录的 `node.credential`（或通过 `credential_file` 指定路径）。主控端保存原始 32 字节的 64 位小写十六进制 SHA-256 摘要（`CredentialSHA256` / `credential_sha256`）。
- **组合与 `AuthMode`（`auth_mode`）**：同一节点可同时配置 mTLS 与 Bearer。主控端 `AuthMode`（`fleet-coordinator` 中为 `auth_mode`）默认为 `"any"`，允许节点在不支持 mTLS 的入口使用 Bearer、在支持 mTLS 的入口使用 mTLS；设为 `"all"` 时要求两项认证同时通过。

### 用户身份与授权（主控端通用）

- **可选 OIDC 或免 OIDC 模式**：主控端（`cmd/webmux/cluster` 与 `webmux.exe fleet-controller`）的 `Issuer`、`ClientID`、`SecretFile` 为可选项。
  未配置 OIDC 时，主控端直接开放节点目录并为每个浏览器建立隔离的本地会话 Cookie；Windows `multi-user` 节点与省略 `oidc` 字段的 Linux `multi-user` 节点（PAM 密码登录）各自在节点侧完成账号验证与进程隔离。
- **动态 OIDC UserInfo 资源声明**：启用 OIDC 时，主控端在登录时向 OIDC UserInfo 端点校验 `ResourceClaim`（例如 `resource_ids`）和可选布尔字段 `AdminClaim`，之后每 10 秒刷新一次；权限撤销时自动断开受影响的活跃连接与终端流。
- **静态主体规则**：启用 OIDC 时，主控端支持直接在配置中声明静态 `Rules`（`ClusterConfig` 的 `Subject`、`Node`、可选 `Admin`，以及 `webmux fleet-coordinator` 的 `rules`），也可与 `ResourceClaim` 组合生效。
- **节点默认模式**：主控端 `Nodes.<slug>.Mode` 与从节点 `node.json` 的 `mode` 在省略时均默认采用 `"multi-user"`。

## 第一步：配置主控端

### 方式 A：统一多入口集群主控（`cmd/webmux/cluster`，推荐）

`cmd/webmux/cluster` 提供多入口 HTTPS 挂载（例如同一主控同时服务 `/webmux` 与 `/lab/webmux`）、节点目录、在线采样、统一节点出站隧道和动态/静态用户授权。

构建并准备配置：

```sh
go build -o /usr/local/bin/webmux-cluster ./cmd/webmux/cluster
```

准备一个 OIDC 机密客户端（Authorization Code + PKCE，scope 含 `openid profile`），为每个入口注册精确回调地址 `<Origin><BasePath>/callback`。将以下配置保存为 `/etc/webmux/cluster.json`，使用专用非特权账号运行 `webmux-cluster /etc/webmux/cluster.json`：

```json
{
  "Listen": "127.0.0.1:18277",
  "ListenTLS": false,
  "TunnelListen": "0.0.0.0:18463",
  "TunnelOrigin": "https://tunnel.example.org:18463",
  "TrustedProxies": ["127.0.0.1/32"],
  "Issuer": "https://id.example.org",
  "ClientID": "webmux-cluster",
  "SecretFile": "/etc/webmux/client.secret",
  "ResourceClaim": "resource_ids",
  "AdminClaim": "resource_admin",
  "Certificate": "/etc/webmux/tunnel.crt",
  "Key": "/etc/webmux/tunnel.key",
  "Assets": "/srv/webmux-catalog",
  "Labels": "/var/lib/webmux/labels.json",
  "Sites": [
    {
      "Origin": "https://portal.example.org",
      "BasePath": "/webmux",
      "Provider": "SSO",
      "Profile": "/profile"
    },
    {
      "Origin": "https://campus.example.org",
      "BasePath": "/lab/webmux",
      "Provider": "SSO",
      "Profile": "/lab/profile"
    }
  ],
  "Nodes": {
    "router": {
      "Mode": "single-user",
      "Resource": "node-router",
      "Grant": "operators",
      "CredentialSHA256": "<64位小写hex节点凭据摘要>"
    },
    "gpu-01": {
      "Mode": "multi-user",
      "Resource": "node-gpu-01",
      "ClientCA": "/etc/webmux/nodes-ca.pem",
      "ClientDNSName": "gpu-01"
    }
  },
  "Rules": [
    {
      "Subject": "<可选静态用户的sub>",
      "Node": "router",
      "Admin": true
    }
  ]
}
```

主控端关键字段说明：

- `Listen` 与 `ListenTLS`：默认以回环 HTTP（如 `127.0.0.1:18277`）运行在 Nginx 之后；若需直接终止浏览器 HTTPS，设置 `"ListenTLS": true` 并由 `Certificate` / `Key` 提供服务证书。
  主控端已内嵌默认目录页资源（`index.html`、`master.css`、`servers.js`、`icon.svg`），省略 `Assets` 时可开箱提供完整目录页，配置 `Assets` 时优先读取磁盘覆盖文件。
- `TunnelListen` 与 `TunnelOrigin`：`TunnelListen`（如 `0.0.0.0:18463`）为节点出站 WSS 隧道提供独立 TLS 监听，复用 `Certificate` 与 `Key`
  （启用 `"ListenTLS": true` 时也可省略 `TunnelListen`，由单一 HTTPS 端口同时承载浏览器与 WSS 隧道）；节点通过 `TunnelOrigin`（或入口地址）发起出站连接。
- `TrustedProxies`：仅填写实际反向代理的 CIDR，用于校验客户端来源地址 `X-Forwarded-For`。
- `Nodes.<slug>`：`Platform` 取 `"linux"`（默认）或 `"windows"`，`Mode` 取 `single-user` 或 `multi-user`；节点认证字段支持 `ClientCertSHA256`、`ClientCA`（配可选 `ClientDNSName`）与 `CredentialSHA256`，同时配置两者时可通过 `AuthMode` 选择 `"any"`（默认）或 `"all"`。
- `ResourceClaim` / `AdminClaim` 与 `Rules`：仅用静态规则时可省略 `ResourceClaim`；同时填写时两套授权协同生效。

反向代理、静态目录资源与更多细节见[集群主控与目录部署](../../deploy/multi/master/README.md)。

### 方式 B：轻量单入口协调器（`webmux fleet-coordinator`）

只需要单一 HTTPS 入口与静态规则时，可直接运行主二进制内置的 `webmux fleet-coordinator --config /etc/webmux/coordinator.json`。配置文件、私钥和客户端密钥须由 `root` 持有并授予主控服务组只读权限（`0640`），由专用非特权账号运行。

```json
{
  "enabled": true,
  "browser_attach": true,
  "listen": "0.0.0.0:8443",
  "origin": "https://term.example.org:8443",
  "base_path": "/webmux",
  "cert_file": "/etc/webmux/fullchain.pem",
  "key_file": "/etc/webmux/key.pem",
  "issuer": "https://id.example.org",
  "client_id": "webmux",
  "client_secret_file": "/etc/webmux/client.secret",
  "trusted_proxy_cidrs": [],
  "nodes": [
    {
      "id": "router",
      "label": "边缘路由器",
      "client_cert_sha256": "<可选64位hex客户端证书指纹>",
      "credential_sha256": "<可选64位hex节点凭据摘要>"
    }
  ],
  "rules": [
    {
      "issuer": "https://id.example.org",
      "subject": "<用户的 sub>",
      "node": "router",
      "grant": "operators",
      "workspace": true
    }
  ]
}
```

`nodes` 中的每一项同样支持 `client_cert_sha256` 或 `client_ca` + 可选 `client_dns_name`（mTLS）、`credential_sha256`（Bearer）以及可选 `auth_mode`（`"any"` 默认或 `"all"`）。回调地址为 `<origin><base_path>/__webmux/coordinator/callback`；修改 `rules` 后重启主控并重新登录即可生效。

## 第二步：接入单用户设备（`mode: "single-user"`）

> [!WARNING]
>
> `single-user` 节点下所有获授权者共享服务账号的终端、文件和工作目录。若以 `root` 运行（如 OpenWrt 路由器），每位获授权者均拥有 `root` 执行权限并可读取节点私钥与凭据。仅向设备管理员授予该节点访问权限。

1. 在设备上创建配置目录 `/etc/webmux`，由服务账号持有并设为 `0700`。路径各级父目录须由 `root` 或服务账号持有，且不可被组或其他用户写入。
2. 准备节点认证材料（mTLS 证书/私钥，或 43 字符无填充 Base64URL 的 `node.credential`，或两者），与 `node.json` 一同由服务账号及其主组持有，私钥与凭据文件权限设为 `0600`。
3. 保存 `/etc/webmux/node.json`（按实际认证方式保留 mTLS 与/或凭据字段）：

```json
{
  "version": 1,
  "mode": "single-user",
  "node_id": "router",
  "controller_origin": "https://tunnel.example.org:18463",
  "base_path": "/webmux",
  "grant": "operators",
  "tls_cert": "/etc/webmux/router.crt",
  "tls_key": "/etc/webmux/router.key",
  "ca_file": "/etc/webmux/tunnel-ca.pem",
  "credential_file": "/etc/webmux/node.credential",
  "shell": "/bin/sh",
  "state_dir": "/etc/webmux/state"
}
```

4. 运行 `webmux fleet-node --config /etc/webmux/node.json`。可选字段 `server_name` 与 `dial_address` 用于指定 TLS SNI 或自定义连接地址；`state_dir` 省略时默认使用配置同级的 `state/` 目录（`0700`）。
5. 打开主控端，进入在线节点 `<base_path>/router/`（`fleet-coordinator` 下也可访问 `<base_path>/nodes/router/`）即可新建终端、恢复会话或传输文件。关闭浏览器不影响节点内运行中的终端，网络恢复后节点自动重连。

### OpenWrt（`procd`）

`single-user` 节点内置进程内 Worker，无需 PAM、NSS、Launcher 或 systemd。确认二进制架构与路由器匹配、系统时间准确且已安装验证主控 TLS 所需的 CA 证书（或配置 `ca_file`）。

将以下脚本保存为 `/etc/init.d/webmux` 并赋予执行权限（按实际路径调整二进制位置）：

```sh
#!/bin/sh /etc/rc.common
START=95
USE_PROCD=1

start_service() {
    procd_open_instance
    procd_set_param command /usr/bin/webmux fleet-node --config /etc/webmux/node.json
    procd_set_param env HOME=/root USER=root SHELL=/bin/ash
    procd_set_param respawn
    procd_set_param stdout 1
    procd_set_param stderr 1
    procd_close_instance
}
```

执行 `/etc/init.d/webmux enable && /etc/init.d/webmux start` 启用并启动服务，通过 `logread` 查看日志。闪存空间有限的路由器可将 `state_dir` 指向外接持久存储。

## 第三步：接入多用户服务器（`mode: "multi-user"`）

Linux 共享计算服务器运行 `mode: "multi-user"` 的 `webmux fleet-node`，同样仅向主控端建立出站 WSS 连接，无需开放入站 TCP 端口，可部署在校园网或实验室 NAT 之后。

运行边界与工作方式：

- 进程以专用非特权账号 `webmux-gateway` 运行，显式拒绝 `root` 身份启动。
- 收到主控端验证后的 OIDC 身份后，节点按 `auto_sssd` 或静态 `subject_bindings` 解析对应的本地 Linux 账号，并校验 `min_uid`。
- 节点通过本地 `launcher_socket` 委托 `multi-launcher` 在 `worker_dir` 下按系统账号启动并复用独立 Worker，保持严格的系统账号隔离；可选 `admin_socket` 用于本机管理员即时撤销会话。

示例 `/etc/webmux-multi/node.json`（由 `root:webmux-gateway` 持有，`0640`）：

```json
{
  "version": 1,
  "mode": "multi-user",
  "node_id": "gpu-01",
  "controller_origin": "https://tunnel.example.org:18463",
  "base_path": "/webmux",
  "tls_cert": "/etc/webmux-multi/gpu-01.crt",
  "tls_key": "/etc/webmux-multi/gpu-01.key",
  "ca_file": "/etc/webmux-multi/tunnel-ca.pem",
  "launcher_socket": "/run/webmux-multi/launcher.sock",
  "worker_dir": "/run/webmux-multi/workers",
  "admin_socket": "/run/webmux-multi/admin.sock",
  "min_uid": 1000,
  "oidc": {
    "issuer": "https://id.example.org",
    "auto_sssd": {
      "state_file": "/var/lib/webmux-multi/sssd-bindings.json",
      "unqualified_names": false,
      "qualified_domain": "example.org",
      "same_name_nss": true
    }
  }
}
```

静态身份映射场景可将 `oidc.auto_sssd` 替换为 `oidc.subject_bindings`。本地 `multi-launcher`、systemd 单元、SSSD 配置与单独运行多用户网关的步骤见[Linux 多用户部署说明](../../deploy/multi/README.md)。

## 多主控故障转移与多入口独立认证

`single-user` 与 `multi-user` 节点除单个 `controller_origin` 外，还可配置 `controllers` 数组（1–8 个端点）与 `controller_strategy`：

- `"failover"`（默认）：按数组顺序优先连接主端点，异常时切换至备用端点并支持**自动回切**——连接低优先级备用端点期间，节点每 30 秒周期性探测更高优先级端点（注册失败时启用防抖动退避），高优先级端点恢复后自动切回。
- `"all"`：同时向多个主控端保持活跃连接（双活/多活）。

每个端点独立配置 `controller_origin`、`base_path`、可选 `dial_address` 与认证方式（`credential_file` 和/或 `tls_cert`、`tls_key`、可选 `ca_file`、`server_name`）。例如主入口经反向代理不终止 mTLS 时使用 Bearer，备用直连隧道入口使用 mTLS（主控端对应节点保持默认 `AuthMode: "any"`）：

```json
{
  "version": 1,
  "mode": "single-user",
  "node_id": "router",
  "grant": "operators",
  "controller_strategy": "failover",
  "controllers": [
    {
      "controller_origin": "https://primary.example.org",
      "base_path": "/webmux",
      "credential_file": "/etc/webmux/node.credential"
    },
    {
      "controller_origin": "https://backup-tunnel.example.org:18463",
      "base_path": "/webmux",
      "dial_address": "198.51.100.20:18463",
      "tls_cert": "/etc/webmux/router.crt",
      "tls_key": "/etc/webmux/router.key",
      "ca_file": "/etc/webmux/tunnel-ca.pem",
      "server_name": "backup-tunnel.example.org"
    }
  ]
}
```

## 运维与排障要点

- **路径与权限检查**：配置文件与凭据读取均拒绝符号链接和组/其他用户可写父目录；启动提示配置不可用时优先检查文件属主、权限位（`0600` / `0640`）和目录权限（`0700`）。
- **反向代理要求**：Nginx 等代理须保留原始 `Host`、`Origin`、路径前缀和 WebSocket Upgrade 请求头，将真实客户端地址写入 `X-Forwarded-For`，并在主控 `TrustedProxies` 中登记代理 CIDR。
- **状态与持久化边界**：主控 `Labels` 文件、单用户节点 `state/` 目录和多用户节点 `auto_sssd` 绑定文件的锁与故障策略见[配置与持久化清单](../persistence.md#linux-多用户模式的独立状态)。
