## Why

回环地址可以约束网络可达性，但同一台机器中的其他进程也能访问回环端口。
浏览器访问终端需要一项独立的身份凭据。
Windows 使用者希望保留点击托盘图标即可打开工作区的体验。

## What Changes

- **BREAKING** 取消仅本机免密入口与发行版关闭认证参数。
- 默认本机启动生成访问密钥，旧实例在启动时完成迁移。
- Windows 托盘通过本地控制通道取得密钥并打开本机浏览器。
- 支持在安全设置升级到密码或 Passkey。

## Capabilities

### New Capabilities

- `local-authentication` 规定回环凭据、密钥持久化及托盘交接行为。

## Impact

影响 Go 认证服务、HTTP 和 WebSocket 控制器、本地控制接口及 Windows 托盘。
同步调整浏览器认证契约、首次使用说明和隔离测试运行时。
