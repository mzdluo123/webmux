# Windows 集群节点部署

将 Windows 工作站或共享服务器以原生 Windows 服务接入 WebMux 集群主控端，浏览器从统一 HTTPS 入口通过 `<base_path>/<slug>/` 访问 ConPTY 终端与文件工作区。主控端配置与 Linux 节点部署见[集中管理多台设备](fleet.md)。

Windows 节点主动向主控端发起出站 WSS 连接，无需开放入站监听端口，可直接部署在 NAT 或内网之后，并支持 mTLS、Bearer 共享凭据与多主控故障转移。

## 模式选型与前置条件

| 维度       | `single-user` 模式                      | `multi-user` 模式                                         |
| ---------- | --------------------------------------- | --------------------------------------------------------- |
| 适用场景   | 个人或管理员专属 Windows 工作站/主机    | 团队、实验室共享 Windows 计算服务器                       |
| 运行身份   | Windows 服务账号（默认 `LOCAL SYSTEM`） | 每用户隔离进程（`LogonUserW` + `CreateProcessAsUserW`）   |
| 浏览器登录 | 经主控端 OIDC 授权后直达终端工作区      | OIDC 后由用户输入本地/域 Windows 凭据，支持浏览器加密缓存 |
| 节点进程   | 进程内 ConPTY Worker                    | 服务按登录用户拉起并复用独立 ConPTY Worker                |
| 连接方向   | 出站 WSS 至主控端，零入站端口           | 出站 WSS 至主控端，零入站端口                             |

前置条件：

- Windows 10 22H2 / Windows 11 或 Windows Server 2019+（支持 ConPTY，amd64 / arm64）。
- 已部署并可从节点出站访问的 WebMux 集群主控端（`cmd/webmux/cluster`）。
- 管理员权限 PowerShell，用于注册 Windows 服务和设置 `C:\ProgramData\webmux\` 目录 ACL（仅 `SYSTEM` 与 `Administrators` 可访问）。

## 第一步：在主控端登记 Windows 节点

在主控端 `/etc/webmux/cluster.json` 中声明 `"Platform": "windows"` 与目标 `"Mode"`（`"multi-user"` 或 `"single-user"`）。使用 `multi-user` 模式时，推荐在顶层配置可选字段 `"VaultKeyFile"` 指向由服务账号只读保护的密钥文件，使主控端重启后仍能派生一致的浏览器凭据加密密钥。

```json
{
  "VaultKeyFile": "/etc/webmux/vault.key",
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
      "ClientCA": "/etc/webmux/nodes-ca.pem",
      "ClientDNSName": "win-gpu-01"
    }
  }
}
```

主控端节点认证字段（`ClientCertSHA256`、`ClientCA` + `ClientDNSName`、`CredentialSHA256`、`AuthMode`）以及 OIDC 动态资源声明与静态 `Rules` 的用法与 Linux 节点一致，见[集中管理多台设备](fleet.md#第一步配置主控端)。

## 第二步：配置并安装为 Windows 服务

1. 创建 `C:\ProgramData\webmux\` 目录，使用 `icacls` 限制为仅 `SYSTEM` 和 `Administrators` 拥有读写权限，将节点认证材料（`node.credential` 和/或 mTLS 证书、私钥）放入该目录。
2. 在 `C:\ProgramData\webmux\node.json` 写入节点配置（下节给出两种模式的完整示例）。
3. 以管理员身份运行内建服务管理命令注册并启动 Windows 服务（默认服务名为 `WebMuxNode`，可用 `--name` 指定）：

```powershell
# 注册并启动服务
webmux.exe fleet-node service install --config C:\ProgramData\webmux\node.json --name WebMuxNode
webmux.exe fleet-node service start --name WebMuxNode

# 常用运维控制（对应 Windows SCM 控制信号）
webmux.exe fleet-node service pause --name WebMuxNode
webmux.exe fleet-node service continue --name WebMuxNode
webmux.exe fleet-node service stop --name WebMuxNode
webmux.exe fleet-node service uninstall --name WebMuxNode
```

Windows 服务响应 SCM 的 `start`、`stop`、`pause`、`continue` 控制信号：

- `pause`：暂停对外出站隧道连接，同时保持本机已启动的终端会话继续运行。
- `continue`：恢复出站隧道连接，浏览器重新进入后即可接管既有会话。
- `stop`：优雅断开隧道并终止节点进程。

Linux 节点提供对称的 `webmux fleet-node service install|uninstall|start|stop|restart|status` 命令，自动识别 systemd 或 OpenWrt procd。

## 第三步：选择运行模式

### 单用户模式（`mode: "single-user"`）

> [!WARNING]
>
> `single-user` 模式默认以 Windows 服务账号（`LOCAL SYSTEM`）运行进程内 ConPTY Worker。所有获授权的 OIDC 用户均直接拥有该服务账号的系统执行权限，并共享同一工作区与文件访问范围。仅向该设备的系统管理员授予访问权限。

适合管理员专属工作站或无需按账号隔离的受控主机。经主控端 OIDC 授权的用户打开 `<base_path>/<slug>/` 后直达系统终端，无需输入本地 Windows 密码。

示例 `C:\ProgramData\webmux\node.json`：

```json
{
  "version": 1,
  "mode": "single-user",
  "node_id": "win-dev-01",
  "controller_origin": "https://tunnel.example.org:18463",
  "base_path": "/webmux",
  "grant": "operators",
  "credential_file": "C:\\ProgramData\\webmux\\node.credential",
  "state_dir": "C:\\ProgramData\\webmux\\state"
}
```

### 多用户模式（`mode: "multi-user"`）

适合团队或实验室共享 Windows 服务器。节点以出站 WSS 连接主控端，支持位于 NAT 之后、mTLS/Bearer 节点认证以及多连接点 `controllers` 主备回切。

身份验证与隔离执行流程：

1. **OIDC 授权**：用户在浏览器通过主控端 OIDC 登录并获得该节点访问权限。
2. **首次提交 Windows 凭据**：首次打开节点时，浏览器提示用户输入本机或 Active Directory 域账号与密码（支持 `DOMAIN\user` 或 `user@domain` 格式）。
3. **进程级账号隔离**：节点服务通过 Windows API `LogonUserW` 验证凭据并取得用户令牌，再以 `CreateProcessAsUserW` 为该用户启动独立的 ConPTY Worker 进程，终端、环境变量与文件访问严格限定在该用户上下文中。节点侧只在内存中完成登录校验，不将用户密码落盘。
4. **浏览器端加密缓存与静默解锁**：
   - 主控端按 `(issuer, slug, sub)` 与 `VaultKeyFile` 派生临时 AES-256-GCM 密钥并通过已认证会话下发给浏览器。
   - 浏览器使用该密钥在本地加密 Windows 凭据，仅将密文与当前 `sub` 保存到 `localStorage`，不存储加密密钥或明文密码。
   - 同一 OIDC 用户在同一浏览器再次访问该节点时，前端自动使用主控端重新派生的密钥静默解密并解锁进入隔离工作区。
   - 当浏览器登录的 OIDC 用户（`sub`）发生变更，或 Windows 账号密码已修改导致 `LogonUserW` 校验失败时，前端自动清除旧密文并提示重新输入凭据。

示例 `C:\ProgramData\webmux\node.json`（含多主控故障转移与回切）：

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
      "credential_file": "C:\\ProgramData\\webmux\\node.credential"
    },
    {
      "controller_origin": "https://backup-tunnel.example.org:18463",
      "base_path": "/webmux",
      "dial_address": "198.51.100.20:18463",
      "tls_cert": "C:\\ProgramData\\webmux\\win-gpu-01.crt",
      "tls_key": "C:\\ProgramData\\webmux\\win-gpu-01.key",
      "ca_file": "C:\\ProgramData\\webmux\\tunnel-ca.pem",
      "server_name": "backup-tunnel.example.org"
    }
  ],
  "state_dir": "C:\\ProgramData\\webmux\\state"
}
```

`controller_strategy` 为 `"failover"`（默认）时优先连接主入口，备用入口在线期间周期性探测高优先级入口并在恢复后自动回切；设为 `"all"` 时同时保持多主控连接。

## 平台编译边界与运维排查

- **严格条件编译**：Windows 二进制仅编入 Windows 原生集群节点与 SCM 服务管理命令，不包含 Linux 专属命令（`multi-gateway`、`multi-launcher`、`systemd`、`procd` 等）；Linux 二进制同样不包含 Windows 专属节点与 SCM 服务命令。
- **服务启动失败**：检查 `C:\ProgramData\webmux\node.json` 语法、证书/凭据路径与目录 ACL，在 Windows 事件查看器（应用程序日志）或前台调试运行 `webmux.exe fleet-node --config C:\ProgramData\webmux\node.json` 查看详细错误。
- **多用户登录被拒**：确认输入账号具备本机交互或批处理登录权限、密码未过期，且目标服务以具备 `SeAssignPrimaryTokenPrivilege` 与 `SeIncreaseQuotaPrivilege` 的 `LOCAL SYSTEM` 账号运行。
- **静默解锁失效**：确认主控端已固定 `VaultKeyFile`；未配置该文件时，主控端每次重启都会生成新的内存主密钥，浏览器旧密文会自动失效并重新提示输入 Windows 凭据。
