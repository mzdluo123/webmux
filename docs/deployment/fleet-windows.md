# Windows 集群模式部署

Windows 原生 `webmux.exe` 同时支持集群主控端（`fleet-controller`）与集群节点（`fleet-node` 的 `single-user` 与 `multi-user` 两种模式），
可注册为原生 Windows 系统服务运行，也可通过 NSIS 安装向导图形化或静默完成配置。
浏览器从统一 HTTPS 入口按 `<base_path>/<slug>/` 访问各节点 ConPTY 终端与文件工作区。跨平台集群架构与 Linux 节点部署见[集中管理多台设备](fleet.md)。

所有节点均主动向主控端建立出站 WSS 连接（`/__webmux/fleet/control` 与 `/__webmux/fleet/data`），无需开放入站监听端口，可直接部署在 NAT 或内网之后，并支持 mTLS、Bearer 共享凭据与多主控故障转移。

## 模式选型与前置条件

| 维度       | 主控端（`fleet-controller`）                   | `multi-user` 节点（默认）                                   | `single-user` 节点                      |
| ---------- | ---------------------------------------------- | ----------------------------------------------------------- | --------------------------------------- |
| 适用场景   | 统一目录页与出站 WSS 隧道协调中心（OIDC 可选） | 团队、实验室共享 Windows 计算服务器                         | 个人或管理员专属 Windows 工作站/主机    |
| 运行身份   | Windows 服务账号（默认 `LOCAL SYSTEM`）        | 每用户隔离进程（`LogonUserW` + `CreateProcessAsUserW`）     | Windows 服务账号（默认 `LOCAL SYSTEM`） |
| 浏览器登录 | 可选 OIDC Authorization Code + PKCE 或免 OIDC  | 输入本地/域 Windows 凭据（可选前置 OIDC），支持加密缓存解锁 | 经主控端进入后直达系统终端工作区        |
| 节点进程   | 内嵌目录页与 WebMux 前端静态资源               | 服务按登录 SID 拉起并复用独立 ConPTY Worker                 | 进程内 ConPTY Worker                    |
| 连接方向   | 监听浏览器 HTTPS（或回环反代）与隧道 TLS       | 出站 WSS 至主控端，零入站端口                               | 出站 WSS 至主控端，零入站端口           |

前置条件：

- Windows 10 22H2 / Windows 11 或 Windows Server 2019+（支持 ConPTY 与 `AF_UNIX` 套接字，amd64 / arm64）。
- 节点侧：已部署并可从节点出站访问的 WebMux 集群主控端（Linux `webmux-cluster` 或 Windows `webmux.exe fleet-controller`）。
- 管理员权限 PowerShell（或 NSIS 安装程序 UAC 提权），用于注册 Windows 服务并创建 `C:\ProgramData\WebMux\` 目录。
  `win-setup`、主控密钥库与节点运行时会自动收紧受管配置文件、密钥文件与状态目录的 NTFS Protected DACL（仅 `LOCAL SYSTEM`、`Administrators` 与当前服务所有者具备完全控制权限）。

## 第一步：部署或登记主控端

### 在 Windows 上运行集群主控端（可选）

主控端可在 Linux（`cmd/webmux/cluster`）或 Windows（`webmux.exe fleet-controller`）上运行。主控端二进制已内嵌默认服务器目录页静态资源（`index.html`、`master.css`、`servers.js` 与 `icon.svg`）：
省略 `Assets` 字段并设置 `"ListenTLS": true` 时，无需额外部署 Nginx 即可直接提供完整的 HTTPS 目录页与 WSS 节点隧道；若配置了 `Assets` 目录，磁盘上的同名文件优先覆盖内嵌资源。

保存 `C:\ProgramData\WebMux\cluster.json` 后，以管理员身份注册并启动主控服务（默认服务名为 `WebMuxController`，支持 `--name` 自定义）：

```powershell
webmux.exe fleet-controller service install --config C:\ProgramData\WebMux\cluster.json --name WebMuxController --start
webmux.exe fleet-controller service status --name WebMuxController
```

### 在主控端登记 Windows 节点

在主控端 `cluster.json` 中声明 `"Platform": "windows"` 与目标 `"Mode"`（省略时默认为 `"multi-user"`，也可设为 `"single-user"`）。
OIDC 相关字段（`Issuer`、`ClientID`、`SecretFile`、`ResourceClaim`、`AdminClaim`）均为可选项：省略时主控端免 OIDC 运行，直接展示目录页并交由各节点自身鉴权（例如 Windows `multi-user` 本地/域账号登录）。
启用 Windows `multi-user` 节点时，推荐在顶层配置 `"VaultKeyFile"` 指向持久化主密钥路径（省略且配置了 `Labels` 时默认使用同目录的 `vault.key`），使主控端重启后仍派生一致的浏览器凭据加密密钥。

```json
{
  "Listen": "0.0.0.0:8443",
  "ListenTLS": true,
  "Issuer": "https://id.example.org",
  "ClientID": "webmux-cluster",
  "SecretFile": "C:\\ProgramData\\WebMux\\oidc.secret",
  "Certificate": "C:\\ProgramData\\WebMux\\server.crt",
  "Key": "C:\\ProgramData\\WebMux\\server.key",
  "Labels": "C:\\ProgramData\\WebMux\\labels.json",
  "VaultKeyFile": "C:\\ProgramData\\WebMux\\vault.key",
  "ResourceClaim": "resource_ids",
  "AdminClaim": "resource_admin",
  "Sites": [
    {
      "Origin": "https://portal.example.org:8443",
      "BasePath": "/webmux",
      "Provider": "SSO",
      "Profile": "/profile"
    }
  ],
  "Nodes": {
    "win-dev-01": {
      "Platform": "windows",
      "Mode": "single-user",
      "Resource": "node-win-dev-01",
      "Grant": "operators",
      "CredentialSHA256": "<64位小写hex节点凭据摘要>"
    },
    "win-gpu-01": {
      "Platform": "windows",
      "Mode": "multi-user",
      "Resource": "node-win-gpu-01",
      "ClientCA": "C:\\ProgramData\\WebMux\\nodes-ca.pem",
      "ClientDNSName": "win-gpu-01"
    }
  }
}
```

主控端节点认证字段（`ClientCertSHA256`、`ClientCA` + `ClientDNSName`、`CredentialSHA256`、`AuthMode`）以及 OIDC 动态资源声明与静态 `Rules` 的用法与 Linux 主控一致，见[集中管理多台设备](fleet.md#第一步配置主控端)。

## 第二步：配置并安装 Windows 节点服务

可通过 NSIS 安装向导选择“集群从节点（Cluster Node）”或“集群控制器（Cluster Controller）”图形化填写配置并自动注册服务，也可手动准备 `C:\ProgramData\WebMux\node.json` 与认证材料后通过命令行管理服务（默认服务名为 `WebMuxNode`，`--name` 自定义服务名会同步写入 SCM 启动参数）：

```powershell
# 注册并立即启动节点服务
webmux.exe fleet-node service install --config C:\ProgramData\WebMux\node.json --name WebMuxNode --start

# 常用运维控制（对应 Windows SCM 控制信号）
webmux.exe fleet-node service status --name WebMuxNode
webmux.exe fleet-node service pause --name WebMuxNode
webmux.exe fleet-node service continue --name WebMuxNode
webmux.exe fleet-node service stop --name WebMuxNode
webmux.exe fleet-node service uninstall --name WebMuxNode
```

Windows 服务响应 SCM 的 `start`、`stop`、`pause`、`continue` 控制信号：

- `pause`：暂停对外出站隧道连接，同时保持本机已启动的终端会话继续运行。
- `continue`：恢复出站隧道连接，浏览器重新进入后即可接管既有会话。
- `stop`：优雅断开隧道并终止受管节点与子进程。

## 第三步：选择节点运行模式

### 单用户模式（`mode: "single-user"`）

> [!WARNING]
>
> `single-user` 模式默认以 Windows 服务账号（`LOCAL SYSTEM`）运行进程内 ConPTY Worker。所有获授权的 OIDC 用户均直接拥有该服务账号的系统执行权限，并共享同一工作区与文件访问范围。仅向该设备的系统管理员授予访问权限。

适合管理员专属工作站或无需按账号隔离的受控主机。经主控端 OIDC 授权的用户打开 `<base_path>/<slug>/` 后直达系统终端，无需输入本地 Windows 密码。

示例 `C:\ProgramData\WebMux\node.json`：

```json
{
  "version": 1,
  "mode": "single-user",
  "node_id": "win-dev-01",
  "controller_origin": "https://portal.example.org:8443",
  "base_path": "/webmux",
  "grant": "operators",
  "credential_file": "C:\\ProgramData\\WebMux\\node.credential",
  "state_dir": "C:\\ProgramData\\WebMux\\state"
}
```

### 多用户模式（`mode: "multi-user"`）

适合团队或实验室共享 Windows 服务器。节点以出站 WSS 连接主控端，支持位于 NAT 之后、mTLS/Bearer 节点认证以及多连接点 `controllers` 主备回切。

身份验证与隔离执行流程：

1. **OIDC 授权**：用户在浏览器通过主控端 OIDC 登录并获得该节点访问权限。
2. **首次提交 Windows 凭据**：首次打开节点时，浏览器提示用户输入本机或 Active Directory 域账号与密码（支持 `DOMAIN\user`、`.\user` 或 `user@domain` UPN 格式）。
3. **SID 规范化与进程级账号隔离**：节点服务通过 `LogonUserW` 验证凭据并解析用户 SID 对应的规范 SAM 账号名以加载用户配置文件（`LoadUserProfileW`），
   随后在受独立 NTFS Protected DACL 保护的 `<worker_dir>\<SID>\` 目录下通过 `CreateProcessAsUserW` 为该用户启动独立的 `multi-worker` ConPTY 进程。
   节点侧仅在内存中校验凭据并在校验后立即清零缓冲区，密码零落盘。
4. **浏览器端加密缓存与静默解锁**：
   - 主控端按 `(issuer, slug, sub)` 与 `VaultKeyFile` 经 HKDF-SHA256 派生隔离的 32 字节 AES-256-GCM 密钥，仅通过已认证会话下发给浏览器。
   - 浏览器使用该密钥在本地加密 Windows 凭据，仅将密文与当前 `sub` 保存到 `localStorage`，本地仅保留密文与主体标识。
   - 同一 OIDC 用户在同一浏览器再次访问该节点时，前端自动向主控端请求派生密钥并在本地解密静默解锁进入隔离工作区；也可访问 `?reset_win_cred=1` 或点击注销主动清除缓存并重新锁定会话。
   - 当浏览器登录的 OIDC 用户（`sub`）发生变更，或 Windows 账号密码已修改导致 `LogonUserW` 校验失败时，前端自动清除旧密文并提示重新输入凭据。

示例 `C:\ProgramData\WebMux\node.json`（含多主控故障转移与回切）：

```json
{
  "version": 1,
  "mode": "multi-user",
  "node_id": "win-gpu-01",
  "controller_strategy": "failover",
  "controllers": [
    {
      "controller_origin": "https://primary.example.org",
      "base_path": "/webmux",
      "credential_file": "C:\\ProgramData\\WebMux\\node.credential"
    },
    {
      "controller_origin": "https://backup-tunnel.example.org:18463",
      "base_path": "/webmux",
      "dial_address": "198.51.100.20:18463",
      "tls_cert": "C:\\ProgramData\\WebMux\\win-gpu-01.crt",
      "tls_key": "C:\\ProgramData\\WebMux\\win-gpu-01.key",
      "ca_file": "C:\\ProgramData\\WebMux\\tunnel-ca.pem",
      "server_name": "backup-tunnel.example.org"
    }
  ],
  "worker_dir": "C:\\ProgramData\\WebMux\\workers"
}
```

`controller_strategy` 为 `"failover"`（默认）时优先连接主入口，备用入口在线期间周期性探测高优先级入口并在恢复后自动回切；设为 `"all"` 时同时保持多主控连接。

## 平台编译边界与运维排查

- **严格条件编译**：Windows 二进制仅编入 Windows 原生主控、集群节点、安装配置器（`win-setup`）与 SCM 服务管理命令；
  Linux 二进制仅编入 Linux 多用户网关、Launcher 与 `systemd`/`procd` 服务管理命令，两端共享统一的节点配置解析、多主控隧道调度与主控监听生命周期抽象。
- **服务启动失败**：检查 `C:\ProgramData\WebMux\node.json` 或 `cluster.json` 语法、证书/凭据路径与 NTFS ACL，
  在 Windows 事件查看器或前台运行 `webmux.exe fleet-node --config C:\ProgramData\WebMux\node.json` / `webmux.exe fleet-controller --config C:\ProgramData\WebMux\cluster.json` 查看详细错误。
- **多用户登录被拒**：确认输入账号具备本机交互登录权限、密码未过期，且节点服务以具备 `SeAssignPrimaryTokenPrivilege` 与 `SeIncreaseQuotaPrivilege` 的 `LOCAL SYSTEM` 账号运行。
- **静默解锁失效**：确认主控端已配置持久化 `VaultKeyFile`（或 `Labels` 同目录的默认 `vault.key`）；两者均未配置时主控端每次启动生成临时内存主密钥，重启后浏览器旧密文会自动失效并提示重新输入 Windows 凭据。
