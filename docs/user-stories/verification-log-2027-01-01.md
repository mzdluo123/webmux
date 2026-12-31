# 核对记录：2027-01-01 起

承接 [verification-log-2026-11-29](verification-log-2026-11-29.md)，收录 2027-01-01 起的局部核对记录；索引见 [WebMux User Stories](../user-stories.md#核对记录)。

## 2027-01-01 Git 工作台撤销提交与重置分支（US-J30）

- 新增 US-J30，故事总数由 273 增至 274，同步更新 J 组索引、覆盖索引、协议、持久化与使用说明。
- 协议、持久化与 US-J23、US-J26 原写恢复引用按工作树命名、完成后清理，与实现不符。现改为按操作 ID 命名并至少保留 7 天。
- `internal/workspace`、`featureapi`、`featurewire`、`contract`、`wire`、`api`、`archtest`、`docguard` 的 race 测试与 `go vet` 通过；`internal/workspace` 另以 `GOOS=windows` 通过 `go vet`。
  - 覆盖三种重置方式、恢复命令还原、并发提交、保存快照失败、Git 拒绝更新、部分更新、重试、重启对账，以及逐条 Git 命令失败。
  - 隐藏修改：在临时仓库中组合 `skip-worktree` 与 `assume-unchanged`、稀疏检出开关、`hard` 与 `mixed` 及目标是否改动该文件，共 60 组。
    - 稀疏检出关闭时，Git 保留或拒绝覆盖 `skip-worktree` 文件。
    - 稀疏检出开启并设置 `sparse.expectFilesOutsideOfPatterns` 时，`hard` 会覆盖修改；默认设置下，占用已跳过目录位置的未跟踪文件会被替换。现在预览都会阻止。
    - 新增用例在补上检查前失败 8 项，补上后全部通过。
  - 临时目录与仓库位于不同文件系统时，索引副本丢失原修改时间，同一秒内的等长修改会漏检。副本现在保留修改时间。
- `golangci-lint` 对改动的 Go 包报告 0 项，本机版本为 2.15.0，仓库指定 2.16.0。
- 前端 `check`、`check:test`、`lint`、`check:arch` 与格式检查通过；相关单元测试 485 项、浏览器测试 91 项通过。
- `git-workbench-undo-reset.spec.ts` 在桌面与 iPhone SE 模拟下通过 4 项：撤销后草稿与暂存区、外部提交后拒绝重置、重置后运行界面给出的恢复命令。
- PR 截图在选项间距调整后全部重拍，覆盖 1280×900、768×800、390×844 的明暗主题，每张截图前检查页面无横向溢出。
- 局限：未在 Windows 上运行，未做真机验证，未运行全量测试与完整 E2E。

## 2027-01-01 Git 工作台整理提交（US-J32）

- 新增 US-J32，故事总数由 274 增至 275（US-J31 由独立的搁置架 PR 使用），同步更新 J 组索引、覆盖索引、协议、持久化与使用说明。
- 实测 Git 2.47.3 的 `git rebase --interactive`，以下情况不能直接交给 `git rebase --continue`，现由 WebMux 先处理或停用继续：
  - 冲突解决后没有改动的提交会被丢弃，随后并入它的提交会改写前一个无关提交；
  - 冲突后写入的说明会带上 `# Conflicts` 列表；
  - Git 在写入提交前被终止时，直接继续会丢失该提交；
  - 范围内曾有同名路径的被忽略文件会被覆盖，现在预览会阻止。
- `internal/workspace`、`pathutil`、`featureapi`、`featurewire`、`contract`、`wire`、`api`、`archtest`、`docguard`、`transport` 的 race 测试与 `go vet` 通过；`internal/workspace` 另以 `GOOS=windows` 通过 `go vet`。
  - 真实仓库用例覆盖重排、改写、并入、移除、空提交、非 UTF-8 说明、含 shell 语法的说明与相冲突的 `rebase.*` 设置。
  - 停下与恢复用例覆盖连续冲突、服务重启、钩子拒绝或改写、签名失败、终止 Git、分支被其他进程移动、中止，以及逐条 Git 命令失败。
- `golangci-lint` 报告 0 项，本机版本为 2.15.0，仓库指定 2.16.0。
- 前端 `check`、`check:test`、`lint`、`check:arch` 与格式检查通过；相关单元测试 494 项、浏览器测试 84 项通过。
- `git-workbench-rebase-plan.spec.ts` 与撤销重置、冲突、历史、贮藏共 5 个 spec 在桌面与手机模拟下通过 30 项。
- 查看 1280×900、768×800、390×844、320×568 明暗主题的计划对话框与完成页，页面无横向溢出。手机上的进行中状态条原先把说明挤成窄列，现改为按钮另起一行。
- 局限：未在 Windows 上运行，未做真机验证，未使用真实 GPG 或 SSH 密钥签名，未运行全量测试与完整 E2E。
- 计划对话框原先一律写“将分叉”。只移除上游已有的最后几个提交时，分支实际只会落后，现按当前计划说明后果，结论变化后须重新确认。
  - `TestRebasePlanTellsWhatTheUpstreamHolds` 在真实仓库中执行计划，并核对领先与落后的提交数。
  - 单元与浏览器用例核对两种说明；新增 E2E 移除最后一个已推送提交，再用 `git pull --ff-only` 取回，桌面与手机均通过。

## 2027-01-01 Git 工作台改写与删除远端分支（US-J33）

- 新增 US-J33，故事总数由 275 增至 276，同步更新 J 组索引、覆盖索引、协议、持久化与使用说明。
- 实测 `git push` 与远程配置的关系：
  - `remote.<名称>.push` 不影响带完整目标的推送；`push.followTags` 与 `push.pushOption` 须显式关闭。
  - 远程有两个推送地址时，第一个更新成功后第二个仍可能被拒绝，因此改为阻止执行。
  - 远端已有新提交时，Git 报告 `stale info` 且不发送更新。推送过程中的抢先提交由服务器拒绝。
- 真实本地远端用例覆盖预览后与推送中的并发提交、远端分支被删除或重建、过期记录、钩子拒绝、`denyNonFastForwards` 与 `denyDeletes`。
  - 另覆盖结果丢失、远端不可达、重复请求、服务重启、多推送地址、特殊字符分支名、远端提交未知，以及逐条 Git 命令失败。
  - HTTP 远端用例覆盖没有凭据、密码错误、网关超时丢失结果与远端已变化。
- 以上 Go 用例在 Git 2.47.3 与 2.56.1 上通过。

## 2027-01-01 搁置架、变更集与补丁（US-J31，#552）

- 新增 US-J31，故事总数由 273 增至 274。
- `go test -race` 通过 `workspace`、`worktreefs`、`statefile`、`featureapi`、`featurewire`、`contract`、`api`、`archtest` 与 `cmd/webmux`。
  - 搁置用真实临时仓库验证文本、二进制、权限、符号链接、新增与删除的逐字节往返，以及在每个落盘步骤模拟进程停止后的重启核对。
  - 导入覆盖冲突、预览后变化、`..`、`.git` 路径与符号链接目录；导出结果由 `git apply` 应用到另一份仓库。
- `golangci-lint` 对上述包报告 0 项；`make persistence-check` 与 `docguard` 通过。
- 前端 `check`、`check:test`、`lint`、`format:check`、`check:arch`、`check:storybook` 通过；相关单测 471 项、Git 浏览器测试 74 项、`git-workbench.spec.ts` Storybook 用例 26 项通过。
- `playwright test test/e2e/git-workbench` 在桌面与 iPhone SE 模拟下通过 66 项，其中 `git-workbench-shelf.spec.ts` 覆盖搁置与取回、单代码块搁置与冲突、补丁往返、变更集与完整提交。
- 截图检查 1280×720、768×1024、390×844、320×568，桌面含明暗主题，页面无横向溢出。
  - 首版在 320px 下打开「移到变更集」子菜单会产生横向溢出，已改为对话框。
- 发布前在隔离服务中采集 1280×900、768×800、390×844 明暗主题的前后对比与三段交互 GIF，保存于 `.github/pr-assets/git-workbench-552-shelf/`。采集时发现并修复两处问题，E2E 已补断言：
  - 批量搁置后再取回，文件仍处于勾选状态；改为点「搁置已选」后清空选择。
  - 导入时同时暂存的文件被标为「CLI 预暂存」；改为按 WebMux 暂存记录。
- 修复后 Git 浏览器测试 73 项通过；`test/e2e/git-workbench` 66 项中 65 项通过，1 项失败。
  - 失败用例为 `git-workbench-stash-blame.spec.ts:256`（手机），日志显示提交草稿的保存请求被中止后返回 409；单独重复 8 次通过。相关草稿代码未在本次修改。
- 局限：手机与平板为 Chromium 模拟。Windows 仅由 CI 运行 `worktreefs` 测试，未运行完整搁置流程；macOS 仅通过交叉 `vet`。本地未运行全仓测试。

## 2027-01-01 重启后仍在运行的 Git 命令（US-J23）

- 复现：提交、合并、变基停在钩子时，用 SIGTERM 或 SIGKILL 停止服务主进程并重启。改动前记录为 `failed`（“未产生新提交”），钩子结束后 `HEAD` 仍移动，记录不再更新。
- 修复后三种操作的记录在钩子期间均为 `running`。提交在钩子结束后变为 `succeeded`，`actualOid` 等于新 `HEAD`，只有一个新提交。
- 合并与变基在钩子结束后变为 `needs_review`：服务退出使输出管道断开，Git 在合并提交写入后未清除 `MERGE_HEAD`，或在变基开始后停止。实测变基可继续或中止；合并只应中止，继续会多出一个空提交，记录已按此提示。
- `TestOperationsWaitForGitThatOutlivesRestart` 在 `-race` 下覆盖提交、合并、变基、推送、切换与智能切换，含钩子拒绝时记为 `failed`；让进程检查恒为“已退出”后，8 个子用例全部失败。
- `git-workbench-operations.spec.ts` 新增用例：真实服务重启、第二个浏览器上下文查询同一 `operationId`，桌面与手机各重复 2 次通过。
- 局限：钩子在服务停止后继续输出时，也可能因管道断开而失败，提交随之失败并如实记录。未在 macOS、Windows 与真实 systemd 单元上运行；系统重启会结束 Git 命令，记录按仓库状态对账。

## 2027-01-01 Git 工作台六个分支的集成核对（US-J23、US-J30–US-J33、US-S11、US-C12）

- 按 #991、#993、#995、#992、#994、#990 的顺序合并后，在同一分支上核对相互影响。
- 重启对账：重置、整理提交、改写与删除远端分支纳入 Git 子进程跟踪；`TestOperationsWaitForGitThatOutlivesRestart` 用真实钩子覆盖成功与拒绝。
- 搁置在写入前中断时仍记为 `failed`，由 `TestShelfInterruptedBeforeAnyWriteIsReportedAsFailed` 覆盖。
- 整理提交的继续与中止在重启后才结束时，所属计划的记录一并更新，由 `TestRebasePlanSettlesWithTheGitThatOutlivesRestart` 覆盖。
- 逐项撤掉上述处理后，对应测试均失败；恢复后全部通过。
- 操作类型在服务端、账本与前端结构中一致，由 `TestOperationKindsAreKnownToLedgerAndWeb` 覆盖。
- 局限：未在真实托管平台、SSH / TLS 远端、Windows 运行时与真机上验证。
