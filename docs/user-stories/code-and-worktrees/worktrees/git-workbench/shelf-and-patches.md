# 搁置架、变更集与补丁（US-J31）

本页收录 Git 工作台中暂存之外的本地整理能力。使用步骤见[搁置架、变更集与补丁](../../../../usage/git-shelf.md)，接口见[协议页](../../../../protocol/http-git-shelf.md)。

- **US-J31 搁置、分组与传递部分修改**：作为同时处理几件事的使用者，我希望把部分修改安全地放到一边、按任务分组查看，并用标准补丁收发修改，以便每次提交只包含该提交的内容，也不会丢失未完成的工作。
  - **搁置与取回**
    - 可搁置所选文件、单个代码块或所选行；只接受未暂存与未跟踪的修改，暂存区和 `refs/stash` 不变。
    - 条目先落盘并读回核对，之后才移除工作树中的修改。进程在任一步停止时，修改至少保留在工作树或条目中的一处，条目显示「需核对」。
    - 文本、二进制、新增、删除、权限变化与符号链接逐字节还原；无法还原的内容在预览中列出原因并禁止搁置。
    - 取回遇到冲突时，工作树与条目都不变。只有全部取回成功且未选择保留时才删除条目。
    - 搁置架存满后拒绝新条目，不清除旧条目。移除工作树或取消登记仓库后条目仍保留。
  - **变更集**
    - 分组按工作树保存在服务端，不改变暂存区，也不限制提交范围。已暂存的修改分布在多个分组时，界面说明提交会包含全部修改。
    - 重命名的文件跟随旧路径，暂时没有修改的路径保留分组，删除变更集后文件回到「未分组」，冲突文件始终在最前。
    - 两台设备先后修改分组时，后一次修改会应用到最新分组上，不覆盖前一次。
  - **补丁**
    - 导出的 `.patch` 能通过 `git apply --check`，并包含二进制、权限、新增与删除。
    - 导入前列出受影响的文件；冲突、预览后变化、绝对路径、`..`、`.git` 路径与经过符号链接的路径都不写入任何文件。
    - 默认只写入工作树。勾选「同时暂存这些修改」后才更新暂存区。
  - 重复提交同一请求只执行一次；操作记录与日志不含补丁内容。
  - 桌面、平板与手机都能完成以上流程，页面没有横向溢出。

依据：

- 服务端补丁引擎：[私有临时索引](../../../../../internal/workspace/patch_scratch.go)、[计划与检查](../../../../../internal/workspace/patch_plan.go)、[全有或全无写入](../../../../../internal/workspace/patch_transition.go)、[原子文件替换](../../../../../internal/worktreefs/entry.go)；
- 服务端补丁操作：[选择](../../../../../internal/workspace/patch_select.go)、[导出](../../../../../internal/workspace/patch_export.go)、[取回与导入](../../../../../internal/workspace/patch_apply.go)；
- 服务端搁置与分组：[搁置存储](../../../../../internal/workspace/shelf_store.go)、[执行搁置](../../../../../internal/workspace/shelf_create.go)、[重启核对](../../../../../internal/workspace/shelf_reconcile.go)、[变更集](../../../../../internal/workspace/changelists.go)；
- 服务端接口：[路由](../../../../../internal/featureapi/git_patch.go)、[契约](../../../../../internal/contract/git_patch.go)；
- 服务端测试：[搁置](../../../../../internal/workspace/shelf_test.go)、[补丁](../../../../../internal/workspace/patch_test.go)、[变更集](../../../../../internal/workspace/changelists_test.go)、[接口](../../../../../internal/api/git_patch_test.go)；
- 前端状态：[搁置架](../../../../../web/src/hooks/workspace/git-shelf-controller.svelte.ts)、[补丁对话框](../../../../../web/src/hooks/workspace/git-patch-dialog.svelte.ts)、[变更集](../../../../../web/src/hooks/workspace/git-changelists-controller.svelte.ts)；
- 前端界面：[搁置架视图](../../../../../web/src/components/workspace/GitShelfPane.svelte)、[预览对话框](../../../../../web/src/components/workspace/GitPatchDialog.svelte)、[分组模型](../../../../../web/src/domains/workspace/git-changelists-model.ts)；
- 前端测试：[模型单测](../../../../../web/test/git-shelf-model.test.ts)、[控制器测试](../../../../../web/test/browser/GitShelfControllers.test.ts)、[全流程 E2E](../../../../../web/test/e2e/git-workbench-shelf.spec.ts)。
