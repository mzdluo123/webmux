<div align="center">

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/brand/webmux-logo-dark.svg">
    <img src="docs/images/brand/webmux-logo-light.svg" alt="WebMux" width="420" height="140">
  </picture>
</h1>

**在浏览器里持续运行的终端 —— 为远程遥控 Claude Code、Codex 等 CLI agent 而生**

[![Test](https://github.com/mzdluo123/webmux/actions/workflows/test.yml/badge.svg)](https://github.com/mzdluo123/webmux/actions/workflows/test.yml)
[![Release](https://img.shields.io/github/v/release/mzdluo123/webmux)](https://github.com/mzdluo123/webmux/releases/latest)
[![Go](https://img.shields.io/github/go-mod/go-version/mzdluo123/webmux)](go.mod)
![Platform](https://img.shields.io/badge/platform-Linux%20%7C%20macOS%20%7C%20Windows-lightgrey)
[![License](https://img.shields.io/github/license/mzdluo123/webmux)](LICENSE)

[三步看懂](#三步看懂) · [界面一览](#界面一览) · [功能](#功能) · [快速开始](#快速开始) · [文档](#文档) · [获取帮助](#获取帮助) · [参与贡献](CONTRIBUTING.md)

</div>

---

<div align="center">

<img src="docs/images/hero.jpg" alt="同一个 omp 会话：电脑浏览器里是原生 TUI，手机上切到聊天视图继续对话" width="900">

### 让 agent 在服务器上一直跑，你在任何设备上随时接管。

</div>

在电脑上让 Claude Code 重构一个模块，关掉标签页，服务器上的任务仍在运行。路上用手机回答问题，回到电脑后审阅 Diff，按代码块暂存并提交。

WebMux 把终端放在你自己的机器上，用一个二进制文件提供浏览器工作台。支持 Linux、macOS 和原生 Windows，WSL 2 可选。前往[官网](https://webmux.rainbit.net/)或直接[下载安装](https://webmux.rainbit.net/download/)。

### 三步看懂

<table>
  <tr>
    <th width="34%">① 电脑上开工</th>
    <th width="32%">② 手机上接管</th>
    <th width="34%">③ 回到电脑审阅</th>
  </tr>
  <tr>
    <td><img src="docs/images/desktop-overview.png" alt="会话总览：按状态筛选，查看未读进展和待处理的问题"></td>
    <td><img src="docs/images/mobile-overview.png" alt="手机上的会话总览" width="48%">
      <img src="docs/images/mobile-omp.png" alt="手机上遥控 omp，底部是软键栏" width="48%"></td>
    <td><img src="docs/images/desktop-diff.png" alt="代码工作区：在终端旁查看 agent 改动的 Git Diff"></td>
  </tr>
  <tr>
    <td><sub>同时跑多个 agent，总览里一眼看出谁在干活、谁在<b>等你</b>。</sub></td>
    <td><sub>锁屏推送叫你回来；软键栏、触摸滚动，TUI 照样好用。</sub></td>
    <td><sub>终端旁直接看 Diff，一键把 <code>路径:行号</code> 发给 agent。</sub></td>
  </tr>
</table>

### 为什么会爱上它

<table>
  <tr>
    <td width="33%">🔌 <b>断线不断会话</b><br><sub>锁屏、换网、关标签页都不影响；重连只补发缺失的输出。</sub></td>
    <td width="33%">🤖 <b>原样运行你的 agent</b><br><sub>在真实 PTY 里运行已安装的 Claude Code、Codex、omp 等命令行工具。</sub></td>
    <td width="33%">💬 <b>TUI ↔ 聊天一键切换</b><br><sub>同一段对话，电脑上用 TUI，手机上用聊天视图，历史完整保留。</sub></td>
  </tr>
  <tr>
    <td>🔔 <b>它在等你时会告诉你</b><br><sub>识别 agent 的提问与授权请求：总览标记、标签页提示、锁屏推送。</sub></td>
    <td>🧑‍💻 <b>写代码的工作台</b><br><sub>分屏、草稿模式、资源管理器与 Diff、多格式预览、Git worktree、终端里显示图片。</sub></td>
    <td>🪶 <b>重启服务也能接回终端</b><br><sub>Linux、macOS、WSL 2 默认保留普通终端。原生 Windows、进程内模式和整机重启除外。</sub></td>
  </tr>
</table>

完整的设计理念与特性清单见 [项目介绍](docs/overview.md)。

## 界面一览

[多项目工作台](docs/images/showcase/workbench-light.png) · [未读筛选](docs/images/showcase/unread-dark.png) · [手机工作台](docs/images/showcase/mobile-light.png) · [交接预览](docs/images/showcase/handoff-light.png)

<table>
  <tr>
    <td width="50%" colspan="3"><img src="docs/images/desktop-chat.png" alt="混合会话：同一段对话切换到聊天视图"><br><sub><b>混合会话</b>：同一段对话在 TUI 与聊天视图间切换</sub></td>
    <td width="50%" colspan="3"><img src="docs/images/desktop-terminal.png" alt="桌面端 Shell 终端"><br><sub><b>终端</b>：原生 PTY，字节流直通 xterm.js</sub></td>
  </tr>
  <tr>
    <td width="33%" colspan="2"><img src="docs/images/mobile-terminal.png" alt="移动端终端与软键栏"><br><sub><b>终端 + 软键栏</b></sub></td>
    <td width="33%" colspan="2"><img src="docs/images/mobile-chat.png" alt="移动端混合会话聊天视图"><br><sub><b>聊天视图</b></sub></td>
    <td width="33%" colspan="2"><img src="docs/images/mobile-diff.png" alt="移动端 Diff 查看"><br><sub><b>Diff 审阅</b></sub></td>
  </tr>
</table>

<details>
<summary><b>更多功能截图</b>：分屏、终端图形、资源管理器、启动配置</summary>

<table>
  <tr>
    <td width="50%"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/terminal-splits/after-desktop-dark.jpg">
      <img src="docs/images/terminal-splits/after-desktop-light.jpg" alt="终端分屏与草稿模式"></picture>
      <br><sub><b>终端分屏 + 草稿</b>：最多 8 个窗格，<code>Ctrl+B</code> 前缀操作</sub></td>
    <td width="50%"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/kitty-graphics/after-desktop-dark.png">
      <img src="docs/images/kitty-graphics/after-desktop-light.png" alt="浏览器终端中显示 Kitty 协议图片"></picture>
      <br><sub><b>终端图形</b>：Kitty 图形协议，agent 可直接显示图片</sub></td>
  </tr>
  <tr>
    <td width="50%"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/file-explorer/after-desktop-dark.png">
      <img src="docs/images/file-explorer/after-desktop-light.png" alt="代码工作区资源管理器"></picture>
      <br><sub><b>资源管理器</b>：上传、下载、重命名、移动文件</sub></td>
    <td width="50%"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/cli-agents/after-desktop-dark.png">
      <img src="docs/images/cli-agents/after-desktop-light.png" alt="预置的 CLI agent 启动配置"></picture>
      <br><sub><b>启动配置</b>：检查本机 CLI 与聊天适配器的安装状态，编辑启动参数</sub></td>
  </tr>
</table>

</details>

## 功能

- **会话与终端**：持久会话、断线续接、tmux 风格分屏（`Ctrl+B`）、缓冲查找、草稿模式、文件上传、锁定终端尺寸、快捷键参考、Kitty 终端图形。详见 [使用指南](docs/usage.md)、[终端使用](docs/usage/terminal.md)。
- **Agent 协作**：预置十二款 CLI agent，另有 Shell 与 omp。支持跨设备同步未读状态、在聊天与终端间切换、携带上下文[更换 Agent](docs/hybrid-sessions/handoff.md)。支持的工具和适配器见 [CLI agent](docs/cli-agents.md)、[混合会话](docs/hybrid-sessions.md)。
- **代码与仓库**：资源管理器（上传、下载、ZIP、重命名、移动、删除）、Git Diff、多格式预览（Markdown、HTML、表格、JSON、PDF、图片）、[会话临时文件夹](docs/usage/terminal.md#会话临时文件夹)、Git worktree。详见 [代码工作区](docs/usage/code.md)、[仓库与 worktree](docs/usage/worktrees.md)。
- **审阅与交付**：在 [Git 工作台](docs/usage/git-workbench.md) 比较提交、[按代码块暂存](docs/images/showcase/git-light.png)、核对待推送的内容。通过[端口转发预览](docs/images/showcase/forward-dark.png)查看开发中的页面。
- **多设备**：手机软键栏（可锁定 Shift）与聊天视图、PWA 与 Web Push、偏好跨设备同步、`webmux run` / `attach` 在本机终端接续。详见 [移动端](docs/usage/mobile.md)、[从终端启动与附着](docs/usage/command-line.md)。
- **部署与访问**：一键安装、deb / rpm 包、systemd / launchd 用户服务、Windows 托盘、Tailscale / Cloudflare Tunnel、[端口转发](docs/usage/port-forwarding.md)，以及 NAT 友好的[多机集群](docs/deployment/fleet.md)（统一接入单用户与 Linux 多用户节点）。详见 [部署指南](docs/deployment.md)。

## 快速开始

**1. 安装**（Linux / macOS，自动识别架构并校验 SHA-256，安装到 `~/.local/bin/webmux`）：

```sh
curl -fsSL https://github.com/mzdluo123/webmux/releases/latest/download/install.sh | sh
# 国内网络可改用镜像：
curl -fsSL https://ghfast.top/https://github.com/mzdluo123/webmux/releases/latest/download/install.sh | sh
```

**2. 运行**，在本机打开 <http://localhost:7681>，设置访问密码、创建 Passkey 或选择仅本机免密进入。点「新建会话」，选择项目和已安装的 CLI。

```sh
webmux
```

**3. 下一步**

- 让服务常驻后台：`webmux start`，或安装为用户服务 `webmux service install`，见 [服务管理](docs/deployment/services.md)。
- 从手机访问：先在[安全与登录](docs/images/showcase/security-light.png)设置密码或 Passkey，再配置 Tailscale Serve，见 [远程访问](docs/deployment/remote-access.md)。
- 在常用终端里启动 agent：`webmux run -- claude`，`Ctrl+]` 分离后去手机上继续，见 [从终端启动与附着](docs/usage/command-line.md)。

其他方式：[deb / rpm](docs/deployment/install-and-upgrade.md#linux-安装包deb--rpm)、[手动下载](docs/deployment/install-and-upgrade.md#手动下载)、[Windows](https://webmux.rainbit.net/windows/)（[切换 WSL](docs/images/showcase/hosts-dark.png)）、[从源码构建](CONTRIBUTING.md#从源码构建)。

> [!WARNING]
>
> - WebMux 等同于以当前系统用户身份执行命令；默认仅监听本机回环 `127.0.0.1:7681`。
> - 首次在本机浏览器打开 `http://localhost:7681` 可直接选择设置访问密码、绑定 Passkey 或仅本机使用；远程或共享主机初始化可通过 `webmux auth setup` 获取一次性认领码。
> - 局域网或远程访问可改为 `0.0.0.0:7681`（或 Windows 托盘勾选“允许局域网访问”），请配合可信 VPN / 防火墙使用。
> - 公网访问需显式启用。官方 Relay 需要至少 43 个字符的静态 Token 和 GitHub 配对；中转服务终止 TLS，可接触转发内容与凭据。
> - 详见 [安全策略](SECURITY.md) 与 [Cloudflare Named Tunnel 配置指南](docs/cloudflare-tunnel.md)。

## 文档

- **了解项目**：[项目介绍](docs/overview.md)、[User Stories](docs/user-stories.md)；**安装与访问**：[部署指南](docs/deployment.md)、[配置](docs/deployment/configuration.md)、[集中管理多台设备](docs/deployment/fleet.md)。
- **日常使用**：[使用指南](docs/usage.md)、[混合会话](docs/hybrid-sessions.md)；**开发**：[架构设计](docs/architecture.md)、[API 与协议](docs/protocol.md)。
- **全部文档**：[文档中心](docs/README.md)。

## 获取帮助

- **先查** [常见问题与排障入口](docs/faq.md)：会话恢复、找不到 `claude` 命令、复制粘贴受限等。
- **提问或报告问题**：[GitHub Issues](https://github.com/mzdluo123/webmux/issues)，请附上 `webmux version` 与复现步骤。
- **安全漏洞**：通过 [安全策略](SECURITY.md#报告漏洞) 中的私密渠道报告。
- **参与贡献**：欢迎 issue 与 PR，开发环境、测试与规范见 [参与贡献](CONTRIBUTING.md)；agent 协作的规则入口是 [AGENTS.md](AGENTS.md)。

## 许可证

[MIT](LICENSE)
