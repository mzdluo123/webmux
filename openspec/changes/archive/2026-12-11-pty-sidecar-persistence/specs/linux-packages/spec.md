# Spec Delta

## MODIFIED Requirements

### Requirement: 包内用户单元

包内单元 SHALL 以 `/usr/bin/webmux serve` 运行默认配置（不存在时由首次启动生成带随机 Token 的配置），工作目录为用户主目录，异常退出时重启，`WantedBy=default.target`。
其 `PATH` SHALL 包含 `~/.local/bin`、`~/.local/share/pnpm`、`~/.npm-global/bin`、`/usr/local/bin`、`/usr/bin`、`/bin`，且使用 `KillMode=process` 以便重启不终止独立 PTY Sidecar。

#### Scenario: 用户启用开机自启

- **WHEN** 用户安装包后执行 `systemctl --user enable --now webmux`
- **THEN** WebMux 启动并在该用户下次登录时自动启动，`~/.config/webmux/config.toml` 被生成

### Requirement: 安装与升级不改动用户服务

安装、升级与卸载 SHALL NOT 为任何用户启用、启动、停止或重启 `webmux.service`（root 包管理器不越权操作各用户的运行中会话与连接）。
升级后正在运行的服务 SHALL 继续使用旧进程，直到用户执行 `systemctl --user restart webmux`（或 `webmux service restart`）；在 `sidecar` 后端下重启将保留普通 PTY 会话。

#### Scenario: 运行中升级

- **WHEN** 用户的 `webmux.service` 正在运行，管理员用新版本安装包升级
- **THEN** 服务进程不变，终端会话继续可用；`/usr/bin/webmux version` 报告新版本
