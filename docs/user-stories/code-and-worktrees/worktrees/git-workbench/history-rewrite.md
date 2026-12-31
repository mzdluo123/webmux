# 撤销提交、重置分支与整理提交（US-J30、US-J32）

本页收录 Git 工作台改写本地分支历史的故事。
基础故事见[Git 工作台基础闭环与账本](core.md)，分索引见[Git 工作台与仓库级接口](../git-workbench.md)。

## J. 改写本地分支历史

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

- **US-J32 整理提交（交互式变基）**：作为推送前想把零散提交理清楚的使用者，我希望在界面里调整顺序、改写说明、合并或移除提交，中途有冲突也能接着处理，并能随时回到原来的提交。
  验收要点：
  - 入口与计划：
    - 提交行菜单与提交详情提供“整理此后的提交…”，所选提交作为基底。当前 HEAD 提交、只读仓库、已锁定或不可用的工作树不显示此入口。
    - 计划从最早的提交开始列出，每个提交可上移、下移，并选择保留、修改说明、并入、并入弃说明（保留前一个提交的说明）或移除。按钮支持键盘操作，移动后焦点跟随该提交。
    - 并入时预先填好合并后的说明。手动改过的说明在调整顺序或重新预览后保留；分支上的提交变化后，计划重新开始并给出提示。
    - 开头的提交没有可并入的对象、说明为空、移除全部提交或没有任何改动时，说明原因并停用确认。
  - 预览说明影响并停用无法执行的情况：
    - 标出已推送的提交和空提交，列出仍指向原提交的其他本地分支、会话、签名变化与无法解读的说明。计划会改写已推送或无法确认推送状态的提交时，须另行确认。
    - 说明随计划变化：只移除上游已有的最后几个提交时写明只会落后于上游，其他改写写明将分叉。结论变化后须重新确认。
    - 工作树有已暂存或未暂存修改时要求先处理，不自动贮藏。
    - 范围内有合并提交、提交超过 100 个、基底不在当前分支历史中、游离 HEAD、进行中的 Git 操作、缺少提交身份、分支被其他工作树检出或 Git 低于 2.36 时，说明原因。
    - 范围内曾有同名路径时，未跟踪或被忽略的文件会阻止执行；带有隐藏本地修改的文件同样阻止执行。
  - 执行：
    - 服务端核对计划恰好包含预览中的每个提交一次，再写入 `refs/webmux/recovery/<operationId>` 与 `refs/webmux/rebase-plan/<operationId>`，任一写入失败时不执行。
    - 不打开交互编辑器，提交说明不经过 shell。用户的 `rebase.*`、注释符与说明清理设置不改变已确认的计划。
    - 新说明先经过 `commit-msg` 钩子，拒绝时仓库保持不变，钩子补充的内容写入结果。`pre-rebase` 拒绝时同样不改动。
    - 作者与作者日期沿用每组第一个提交，空提交保留。提交签名沿用当前配置。
  - 停下后继续或中止：
    - 冲突交给现有的进行中状态条与冲突解决器，步骤数按计划计算。刷新页面或重启服务后仍可继续，说明不丢失。
    - 签名失败或 Git 被终止后，能确认状态时重做当前步骤；无法确认时停用“继续操作”，保留中止入口。
    - 中止后分支、HEAD 与已跟踪文件回到原提交。分支在期间被其他进程移动时停用中止，并给出终端处理方法。
  - 完成与重试：
    - 完成后核对提交数量、作者、日期与说明，写明最终文件内容是否与整理前一致。不符时标为待核对。
    - 完成页与操作记录提供恢复命令。相同 `clientRequestId` 重试返回原结果；服务重启后只读对账，不重复执行。

依据：

- 服务端：
  - 计划：[类型](../../../../../internal/workspace/rebase_plan_types.go)、[预览](../../../../../internal/workspace/rebase_plan_preview.go)、[读取提交](../../../../../internal/workspace/rebase_plan_commits.go)、[校验](../../../../../internal/workspace/rebase_plan_resolve.go)；
  - 执行：[保存计划](../../../../../internal/workspace/rebase_plan_store.go)、[执行](../../../../../internal/workspace/rebase_plan_execute.go)、[停下与继续](../../../../../internal/workspace/rebase_plan_progress.go)、[核对与对账](../../../../../internal/workspace/operations_rebase_plan.go)；
  - 契约：[契约](../../../../../internal/contract/git_rebase_plan.go)；
  - 测试：[计划测试](../../../../../internal/workspace/rebase_plan_test.go)、[冲突、中断与故障测试](../../../../../internal/workspace/rebase_plan_stop_test.go)、[接口测试](../../../../../internal/api/git_rebase_plan_test.go)。
- 前端：
  - 契约与控制器：[契约](../../../../../web/src/contracts/git-rebase-plan-schemas.ts)、[计划模型](../../../../../web/src/domains/workspace/git-rebase-plan-model.ts)、[控制器](../../../../../web/src/hooks/workspace/git-rebase-plan-controller.svelte.ts)；
  - 对话框：[主体](../../../../../web/src/components/workspace/GitRebasePlanDialog.svelte)、[提交行](../../../../../web/src/components/workspace/GitRebasePlanRow.svelte)；
  - 测试：[模型测试](../../../../../web/test/git-rebase-plan-model.test.ts)、[对话框测试](../../../../../web/test/browser/GitRebasePlan.test.ts)、[全流程 E2E](../../../../../web/test/e2e/git-workbench-rebase-plan.spec.ts)。
