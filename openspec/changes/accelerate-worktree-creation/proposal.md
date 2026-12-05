# Proposal

## Why

并行 agent 从现有入口创建新工作树后，经常需要重新安装依赖才能执行第一条项目命令。
对已准备好依赖的本地仓库，文件系统写时复制（COW）可以复用依赖数据块，并允许各工作区独立修改文件。

## What Changes

- 在「创建工作树」与「创建并启动」中自动选择后端，沿用仓库、分支、基线、位置与上游确认。
- 首版加速有可复用依赖的新分支；已有分支、孤立分支及缺少加速条件的仓库继续使用原生 Git 工作树。
- 将 COW 工作区列在来源仓库下，支持终端提交、分支同步、预览删除以及服务重启恢复。

## Capabilities

### New Capabilities

### Modified Capabilities

- `worktree-lifecycle` 扩展工作树创建、任务分支可见性与受管目录删除的要求。

## Impact

- 涉及 workspace 创建、清单、会话关联、状态存储、Git 操作与传输投影；旧客户端可继续提交现有创建请求。
- 影响 US-J04、US-J06、US-J07、US-J08、US-J09 的验收。性能以首次项目命令完成时间与新增独占空间衡量。
- 背景见 [issue #363](https://github.com/mzdluo123/webmux/issues/363)。
