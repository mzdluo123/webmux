# 撤销提交、重置分支、整理提交与改写远端分支（US-J30、US-J32、US-J33）

本页收录 Git 工作台改写本地与远端分支历史的故事。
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

## J. 改写远端分支

- **US-J33 改写分叉的远端分支与删除远端分支**：作为整理过本地历史、需要更新远端分支的使用者，我希望先看清远端会失去什么再执行，并确信不会覆盖别人刚推送的提交。远端分支不再需要时，也能单独删除。
  验收要点：
  - 入口：
    - 普通推送始终不强制。只有本地分支与上游分叉时，分支菜单才出现“改写远端分支…”，推送确认框才出现“高级”区域。
    - “删除远端分支…”只在远端分支自己的菜单中。删除本地分支不影响远端，反之亦然。
    - 只落后于上游的分支不提供改写，包括撤销或重置已推送的提交之后。
    - 没有可写工作树时不显示这两个入口。
  - 改写前的预览：
    - 列出远程名、脱敏后的推送地址、远端分支、提交变化与上次获取时间，并列出将从远端移除和将推送的提交、仍指向被移除提交的标签、使用该分支的会话。
    - 预览只读取本地引用，不联网。本地没有远端提交时显示“未知”，不显示为 0 个，并须另行确认。
    - 分支没有分叉、没有上游或上游记录已消失时，说明原因并停用确认。
    - 默认分支，以及名为 `main`、`master`、`trunk`、`develop`、`production` 的分支，须输入完整的远端分支名才能确认。
  - 删除前的预览：
    - 列出远程、分支、本地记录的提交、不在其他分支或标签中的提交、跟踪它的本地分支与工作树、会话。有独有提交时须另行确认。
    - 默认分支与上述名称的分支不能删除。
    - 远端分支按远程的获取配置确定。无法唯一确定时不能删除。
  - 执行：
    - 每次只更新一个分支，并以完整引用名和完整提交 ID 作为租约。不使用无条件强制、空租约或 `+` 引用规则。
    - 用户的 `push.default`、`push.followTags`、`push.pushOption`、`push.recurseSubmodules` 与 `remote.*.push` 不会让推送超出已确认的范围。
    - 远程有多个推送地址、配置为镜像或使用自定义传输程序时，说明原因并停用确认。
    - `pre-push` 与服务器钩子照常运行。凭据不可用时直接失败，不等待输入。
    - 预览后本地分支、远端记录、推送地址、会话或保护状态有变化时，拒绝执行并要求重新核对。
  - 远端已变化：
    - Git 拒绝更新，远端不变。页面说明远端现在的提交，并提供“获取远程并重新核对”。
    - 获取后重新预览并清除全部确认，不自动重试。获取失败时留在原页并说明原因。
  - 结果与恢复：
    - 本地有原提交时，执行前写入 `refs/webmux/recovery/<operationId>`，写入失败则不执行；完成页与操作记录提供恢复命令。本地没有原提交时，说明没有恢复引用。
    - 推送结果丢失时读取远端分支：已是目标状态则确认完成；仍是原提交、已是其他提交或无法读取时标为无法确认。
    - 执行后分支列表、领先与落后计数和操作入口随之更新，结果页从顶部显示。
    - 相同 `clientRequestId` 重试返回原结果；服务重启后只用本地引用对账，不重复执行。

依据：

- 服务端：
  - 预览：[改写](../../../../../internal/workspace/force_push.go)、[删除](../../../../../internal/workspace/remote_branch_delete.go)、[推送目标与保护](../../../../../internal/workspace/push_destination.go)；
  - 执行：[租约推送与对账](../../../../../internal/workspace/remote_update.go)、[结果判定](../../../../../internal/workspace/remote_update_outcome.go)；
  - 契约：[契约](../../../../../internal/contract/git_remote_update.go)、[路由](../../../../../internal/featureapi/git_remote_update.go)；
  - 测试：[真实远端测试](../../../../../internal/workspace/remote_update_test.go)、[接口测试](../../../../../internal/api/git_remote_update_test.go)。
- 前端：
  - 契约与控制器：[契约](../../../../../web/src/contracts/git-remote-update-schemas.ts)、[控制器](../../../../../web/src/hooks/workspace/git-remote-update-controller.svelte.ts)、[菜单条件](../../../../../web/src/domains/workspace/git-branches-model.ts)；
  - 对话框：[主体](../../../../../web/src/components/workspace/GitRemoteUpdateDialog.svelte)、[改写](../../../../../web/src/components/workspace/GitForcePushReview.svelte)；
  - 对话框的删除与结果部分：[删除](../../../../../web/src/components/workspace/GitRemoteBranchDeleteReview.svelte)、[结果](../../../../../web/src/components/workspace/GitRemoteUpdateOutcome.svelte)；
  - 测试：[对话框测试](../../../../../web/test/browser/GitRemoteUpdate.test.ts)、[全流程 E2E](../../../../../web/test/e2e/git-workbench-force-with-lease.spec.ts)。
