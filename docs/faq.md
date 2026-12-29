# 常见问题与获取帮助

遇到问题时先在本页找答案，再按“排障入口”定位到对应主题的诊断步骤；仍无法解决时按 [获取帮助](#获取帮助) 反馈。功能说明见 [使用指南](usage.md)，文档全集见 [文档中心](README.md)。

## 常见问题

<details>
<summary><b>为什么某些聊天、仓库或远程入口显示不可用？</b></summary>

全部 13 项内置模块随服务默认启用（旧配置遗留的 `[features]` 或 `[plugins]` 段会被忽略，见 [内置功能选择](deployment/configuration.md#内置功能选择)）。
实例健康仅代表进程存活；具体能力仍取决于外部命令（如 `git`、`tailscale`、ACP 连接器）、存储锁与各自业务开关。查 [能力发现](protocol.md#能力发现)，再检查外部命令、连接器和业务设置。

</details>

<details>
<summary><b>重启服务后会话去哪了？</b></summary>

Linux、macOS 与 WSL 2 上，普通终端默认继续运行，服务重新启动后自动接回，进程和终端缓冲都保留。以下情况会结束普通终端：

- 原生 Windows，或配置了 `pty_backend = "inproc"`；
- 执行 `webmux stop --kill-sessions`，或在 Windows 托盘中确认结束会话；
- 重启整台机器，或执行 `wsl --shutdown`。

仓库清单、启动配置与偏好等登记状态始终保存，见 [持久化清单](persistence.md)。WebMux 不与 tmux 互通。

启用 `chat` 的 [混合会话](hybrid-sessions.md) 另存恢复身份及规范化历史（SQLite）：重启后先列出此前活动的会话，打开时创建新进程并恢复对话，原进程不会跨重启存活；归档记录可手动恢复。禁用 `chat` 时不读取、恢复或清扫这些记录。

</details>

<details>
<summary><b>聊天模式（快速开始）和工作台模式有什么区别？怎么选？</b></summary>

以下导航需开启对应的 `workspace` / `chat` 功能；两者底层会话互通，可在侧栏左上角切换（当前浏览器记住上次选择），禁用的模式不显示：

- **工作台模式（首次打开默认）**：侧栏按“仓库 → 工作树 → 会话”树状分组，在侧栏选择「全部仓库」即可在主区域查看所有工作树卡片与终端实时预览；适合同时管理多个仓库、长期终端会话与多窗格分屏。
- **聊天模式**：切到聊天模式后点击侧栏顶部「新聊天」进入 **快速开始（`/new`）**，选好仓库、工作树方式（默认从基准分支新建独立 worktree，也可选主工作区或已有工作树）和 agent 后直接输入任务，WebMux 会启动聊天并进入会话；适合围绕单次任务高频发起 AI 对话。

</details>

<details>
<summary><b>创建会话时找不到 claude / codex？</b></summary>

systemd 和 launchd 不会自动加载你的交互 shell 配置（如 `~/.bashrc` 或 `~/.zshrc` 里由 nvm、bun、mise、cargo 配置的 `PATH`）。

最简单的解决方式（按优先级选择）：

1. 开启 `launch` 时，在“设置 → 启动配置”编辑对应项，勾选 **“加载 shell 启动文件”**（Bash 或 Zsh，预设按服务端 `$SHELL` 选择；其他 shell 不包装）。
2. 若使用一次性自定义命令，可显式写成 `/usr/bin/env bash -ic 'exec opencode "$@"' opencode`，或把程序目录加入服务的 `PATH`，参见 [agent 的 PATH](deployment/services.md#agent-的-path)。

</details>

<details>
<summary><b>WebMux 切到深色后，为什么 Codex 的输入框还是白底？</b></summary>

Codex CLI 0.172.0 只在启动时读取终端底色，因此输入框和历史消息可能保留浅色背景。
等当前任务结束后退出 Codex，保持 WebMux 为深色，在原工作目录运行 `codex resume`，选回原对话即可。

</details>

<details>
<summary><b>两台设备同时打开同一会话，布局互相影响？</b></summary>

两端共享同一个 PTY，但只有控制端决定终端尺寸：先打开的设备控制，后打开的设备观察（按原网格显示、可平移）。在观察端输入或点击“接管控制”即可切换。

</details>

<details>
<summary><b>粘贴 / 复制没有权限？</b></summary>

HTTP 不是浏览器安全上下文，Clipboard API 不可用。WebMux 会回退到文本框手动粘贴 / 复制；也可以通过 `tailscale serve` 或 Caddy 提供 HTTPS，见 [HTTPS](deployment/remote-access.md#https)。

</details>

<details>
<summary><b>重连后首行有少量乱码？</b></summary>

缓冲按字节环形存储，最旧的数据可能从多字节字符或转义序列中间开始，属于设计允许范围。

</details>

<details>
<summary><b>浏览器要我输入访问密钥，在哪里找？</b></summary>

在运行 WebMux 的机器上执行 `webmux status --json --reveal-token`，`token` 的值就是访问密钥。Windows 用户点击托盘中的 WebMux 图标会自动登录。

- 密钥在首次启动时生成，保存在 `<state_dir>/auth.json`，重启后不变，只在本机直连时有效。
- 在「设置 → 安全与登录」设置密码或 Passkey 后，密钥立即失效，之后用新凭据登录。
- 配置文件中显式设置过 `token` 时，填写该值；用 `webmux config path` 查看配置文件位置。

详见 [配置](deployment/configuration.md)。

</details>

<details>
<summary><b>升级后会话都没了？</b></summary>

自 v0.21 起，Linux、macOS 与 WSL 2 上的普通终端默认跨重启保留。从更早版本升级、使用原生 Windows 或配置了 `pty_backend = "inproc"` 时，重启会结束普通终端，请先让 agent 告一段落。见 [升级](deployment/install-and-upgrade.md#升级)。

</details>

## 排障入口

- 安装、升级与服务状态：[持久化升级与诊断](deployment/install-and-upgrade.md#持久化升级与诊断)、[服务管理命令](deployment/services.md#服务管理命令)。
- 平台行为差异（Linux / macOS / WSL）：[平台差异](deployment/services.md#平台差异)。
- Windows 托盘与 WSL：[localhost 转发诊断](deployment/windows-wsl.md#localhost-转发诊断)、[Token 与剪贴板](deployment/windows-wsl.md#token-与剪贴板)。
- 公网入口：[Cloudflare Tunnel 故障排查](cloudflare-tunnel.md#9-故障排查)、[Tailscale 手工移除与排错](tailscale.md#手工移除与排错)。
- 手机推送收不到：[手机推送（Web Push）](deployment/pwa-and-push.md#手机推送web-push)。
- 混合会话无法切换到聊天：[切换按钮不可用的原因](hybrid-sessions.md#切换按钮不可用的原因)、[启动命令兼容要求](hybrid-sessions/agents.md#启动命令兼容要求)、[注意事项](hybrid-sessions.md#注意事项)。
- agent 没有触发“需要你介入”提醒：[需要你介入的提醒](usage/attention.md)。

## 获取帮助

- **提问或报告缺陷**：在 [GitHub Issues](https://github.com/mzdluo123/webmux/issues) 新建 issue，附上 `webmux version`、操作系统、浏览器与复现步骤。
- **私下报告安全漏洞**：按 [安全策略](../SECURITY.md#报告漏洞) 私下报告。
- **日志**：用户服务可用 `webmux service logs -f` 查看；日志不包含终端输入输出，但请在粘贴前检查是否含有路径等隐私信息。
- **想参与修复**：从 [参与贡献](../CONTRIBUTING.md) 开始。
