## Why

Agent 有时把结果写到启动目录之外，例如系统临时目录下的随机子目录。现有终端引用可以打开已知的外部文件，但文件名未知时，用户需要通过终端逐层查找。

## What Changes

- 在会话文件浏览器中提供主目录、临时目录快捷按钮，支持输入主机绝对目录、进入子目录、返回上级和切回工作区。
- 展示实际浏览路径，使用现有阅读器打开普通文件。目录切换仅作用于文件面板。
- 主机浏览采用只读访问，沿用服务账户的系统权限和现有会话鉴权。

## Capabilities

### New Capabilities

- `host-directory-navigation`：会话内的主机目录定位、分页浏览与外部文件预览。

### Modified Capabilities

无。

## Impact

涉及 Go codeview 服务、会话 code REST 契约与前端 schema、Svelte 文件导航器及其中英文界面文案。无需迁移存储或更改启动配置。
