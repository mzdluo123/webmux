# 撤销提交与重置分支（US-J30）

本页收录 Git 工作台改写本地分支历史的故事。
基础故事见[Git 工作台基础闭环与账本](core.md)，分索引见[Git 工作台与仓库级接口](../git-workbench.md)。

## J. 撤销提交与重置分支

- **US-J30 撤销上一次提交与受控重置当前分支**：作为提交后发现内容或说明有误、或需要让分支回到某个提交的使用者，我希望先看清影响再撤销或重置，并始终拿到准确的恢复入口。
  验收要点：
  - 入口：
    - 当前 HEAD 的提交行菜单与提交详情提供“撤销上一次提交…”；任意提交的菜单与详情提供“重置当前分支到此处…”。只读仓库、已锁定或不可用的工作树不显示这两个入口。
    - 重置方式有 `soft`、`mixed`、`hard` 三种，默认 `mixed`。切换方式会重新预览，并清除已勾选的确认。
  - 预览列出当前分支、工作树、原 HEAD 与目标提交，并说明以下影响：
    - 移出和进入分支的提交，其中哪些已推送，还有哪些本地分支引用当前 HEAD；
    - 暂存区与工作区会怎样变化；`hard` 列出会失去未提交修改的文件；
    - 运行中的会话。存在会话时须勾选确认。
  - 撤销提交：
    - 只移动分支，暂存区和文件逐字节不变，原提交的改动显示为已暂存。
    - 根提交、合并提交、游离 HEAD、空分支、进行中的 Git 操作、冲突文件，以及分支同时被其他工作树检出时，说明原因并停用确认。
    - 原提交说明写回提交草稿。已有不同草稿时须选择保留、合并或替换；草稿在预览后更新时重新预览。
    - 已推送的提交须另行确认，界面写明远端不会撤回。撤销与重置都说明本地之后是只落后于上游，还是与上游分叉。
    - 只落后于上游时，说明普通拉取或快进会把提交带回来，并给出处理方法。
  - 重置分支：
    - `hard` 须单独勾选确认，按钮使用危险样式。
    - 已跟踪文件的未提交修改先保存为快照；快照无法保存时不执行。`mixed` 会替换已暂存内容时，同样先保存快照。
    - 目标提交包含同名路径时，未跟踪或被忽略的文件会阻止 `hard`。`git add -N` 的文件也会阻止执行。
    - 标记为 `assume-unchanged` 或 `skip-worktree` 的文件带有本地修改、且重置会覆盖或拒绝处理它们时，列出文件并停用确认。稀疏检出中不在磁盘上的文件不影响重置。
  - 结果页从顶部显示。页面仍在刷新时，也可以关闭结果页或前往提交草稿。
  - 恢复入口：
    - 执行前把原 HEAD 写入 `refs/webmux/recovery/<operationId>`，快照写入 `refs/webmux/recovery-snapshot/<operationId>`，至少保留 7 天。任一引用写入失败时不执行。
    - 完成页与操作记录都显示恢复引用和同一条恢复命令。
  - 并发与中断：
    - 分支、HEAD、暂存区、推送状态或会话在预览后变化时返回 409，要求重新预览。`hard` 还核对工作区文件。
    - 分支引用按原 OID 比较后更新。其他进程在执行前后新增的提交保留在分支上。
    - Git 拒绝更新文件且内容未变时，分支退回原提交。部分更新时停止操作，标为待核对。
    - 相同 `clientRequestId` 重试返回原结果。服务重启后只读核对引用日志与文件状态，不重复执行。

依据：

- 服务端：
  - 预览与保护：[类型](../../../../../internal/workspace/reset_types.go)、[预览](../../../../../internal/workspace/reset_preview.go)、[覆盖检查](../../../../../internal/workspace/reset_guard.go)；
  - 执行与恢复：[执行](../../../../../internal/workspace/reset_execute.go)、[保存恢复信息](../../../../../internal/workspace/reset_recovery.go)；
  - 引用与对账：[恢复引用](../../../../../internal/workspace/recovery_ref.go)、[重放与对账](../../../../../internal/workspace/operations_reset.go)；
  - 路由与契约：[路由](../../../../../internal/featureapi/git_reset.go)、[契约](../../../../../internal/contract/git_reset.go)；
  - 测试：[行为测试](../../../../../internal/workspace/reset_test.go)、[隐藏修改与稀疏检出测试](../../../../../internal/workspace/reset_guard_test.go)；
  - 故障与接口测试：[并发与故障测试](../../../../../internal/workspace/reset_failure_test.go)、[接口测试](../../../../../internal/api/git_reset_test.go)。
- 前端：
  - 契约与控制器：[契约](../../../../../web/src/contracts/git-reset-schemas.ts)、[控制器](../../../../../web/src/hooks/workspace/git-reset-controller.svelte.ts)；
  - 对话框：[主体](../../../../../web/src/components/workspace/GitResetDialog.svelte)、[影响说明](../../../../../web/src/components/workspace/GitResetImpact.svelte)；
  - 草稿与结果：[草稿选择](../../../../../web/src/components/workspace/GitUndoDraftChoice.svelte)、[完成页](../../../../../web/src/components/workspace/GitResetOutcome.svelte)；
  - 测试：[对话框测试](../../../../../web/test/browser/GitReset.test.ts)、[全流程 E2E](../../../../../web/test/e2e/git-workbench-undo-reset.spec.ts)。
