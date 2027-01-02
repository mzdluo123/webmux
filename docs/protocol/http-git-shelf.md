# HTTP API：搁置架、变更集与补丁

本页记录 Git 工作台中搁置、变更集与补丁的接口。使用方法见 [搁置架、变更集与补丁](../usage/git-shelf.md)，其余接口与共用错误码见 [Git 工作台与仓库级接口](http-git-workbench.md)。

这些路由需要同时选择 `workspace`、`code`，沿用 Bearer 认证、Origin/Host 检查与 `Cache-Control: no-store`。

## 仓库级路由（`/api/repositories/{id}/git`）

| 路由                                                             | 说明                                                                           |
| ---------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| `GET /shelves`                                                   | 本仓库的搁置条目，新到旧；`totalCount` 与 `maxCount` 按全部仓库合计            |
| `GET /shelves/{shelfId}`                                         | 条目、文件清单与 `patchText`；补丁超过 1 MiB 时文本为空、`patchTooLarge: true` |
| `GET /shelves/{shelfId}/patch`                                   | 条目的完整补丁，响应同 `patch-export`                                          |
| `POST /shelves/{shelfId}/delete {patchSha256, clientRequestId?}` | 永久删除条目；`patchSha256` 与条目不符返回 409（`stale`）                      |

条目按 Git 公共目录归属，同一仓库的全部工作树共用。移除工作树或取消登记仓库不删除条目。

## 工作树级路由（`/api/repositories/{id}/worktrees/{worktreeId}/git`）

| 路由                                                               | 说明                                                 |
| ------------------------------------------------------------------ | ---------------------------------------------------- |
| `POST /patch-export {identities, hunkIds?, lineSelections?}`       | 把所选修改导出为补丁，不写入任何文件                 |
| `POST /shelf-preview {identities, hunkIds?, lineSelections?}`      | 预览搁置；只接受 `unstaged` 与 `untracked` 身份      |
| `POST /shelf {confirmationId, patchSha256, name, ...}`             | 执行搁置，返回新条目                                 |
| `POST /shelf-apply-preview {shelfId}`                              | 预览取回到该工作树                                   |
| `POST /shelf-apply {confirmationId, patchSha256, keepEntry?, ...}` | 执行取回；全部成功且未设置 `keepEntry` 时删除条目    |
| `POST /patch-preview {patchBase64, updateIndex?}`                  | 检查并预览外部补丁                                   |
| `POST /patch-apply {confirmationId, patchSha256, ...}`             | 应用已预览的补丁                                     |
| `GET /changelists`                                                 | 变更集 `{repositoryId, worktreeId, revision, lists}` |
| `PUT /changelists {baseRevision, lists: [{id?, name, paths}]}`     | 整组保存；`baseRevision` 过期返回 409（`stale`）     |

`identities` 使用 `GET /staging` 签发的 `StageFileIdentity`。`hunkIds` 与 `lineSelections` 互斥，且只能针对一个文件。

三个写入请求都接受 `clientRequestId` 与 `acknowledgeSessions`。

### 预览与执行

三种预览返回同一结构：

- `confirmationId`、`expiresAt`、`patchSha256`、`patchBytes`、`worktreePath`；
- `files: [{path, status, oldMode?, newMode?, binary, additions, deletions}]`；
- `stagedPaths`：搁置时仍保留暂存部分的路径；`updateIndex`：是否同时更新暂存区；`shelf`：取回的条目，其余为 `null`；
- `sessions`、`blockers`、`warnings`。有 `blockers` 时没有可用的确认凭证。

执行时重新读取补丁、工作树与暂存区。内容与预览不同则返回 409（`stale`）且不写入任何文件；有活跃会话而未确认时返回 409（`session_ack_required`）。

执行结果为 `{operationId, outcome, summary, shelf, worktree}`。`outcome` 为 `completed` 或 `needs_review`；后者表示写入或回退没有完整结束，应按 `summary` 核对工作树。

相同 `clientRequestId` 与参数的重复请求返回首次结果，参数不同返回 409（`idempotency_conflict`）。

### 阻止原因

| `code`                  | 含义                                                       |
| ----------------------- | ---------------------------------------------------------- |
| `patch_conflict`        | 补丁与当前内容不匹配                                       |
| `empty_patch`           | 补丁不会改变任何文件                                       |
| `unsafe_path`           | 绝对路径、`..`、`.git` 内路径，或上级目录是符号链接        |
| `path_occupied`         | 目标处是目录、子模块或特殊文件                             |
| `unsupported_submodule` | 子模块或嵌套仓库                                           |
| `managed_filter`        | 文件使用 Git LFS、自定义 filter 或 `working-tree-encoding` |
| `eol_not_reproducible`  | 行尾或关键字转换不可逆                                     |
| `index_mismatch`        | `updateIndex` 要求暂存区与工作树一致                       |
| `patch_too_large`       | 单个文件或补丁超过上限                                     |
| `shelf_full`            | 搁置架已满                                                 |

## 一致性约束

- **搁置顺序**：先提交状态为 `pending` 的条目，从磁盘读回并核对 SHA-256，再从工作树移除修改，最后把条目标为 `complete`。写入先于删除，任一步失败都会还原已改动的文件。
- **还原核对**：生成条目前，补丁会先在私有临时对象库中应用一次，结果必须与原文件逐字节一致。用户的对象库、`refs` 与 `refs/stash` 不会写入内容。
- **取回与导入**：先在私有索引中计算全部结果，再逐个原子替换文件。任一文件与预览不同就还原已写入的文件。取回从不改动暂存区。
- **更新暂存区**：`updateIndex` 用 `git apply --cached` 写入真实索引；失败时工作树一并还原。
- **锁**：存在 `.git/index.lock` 或进行中的合并、变基时拒绝写入，不删除锁文件。
- **重启核对**：启动时按摘要核对未结束的操作。搁置后修改仍在工作树或只移除了一部分时，操作标为 `needs_review`，条目保持 `pending`；导入标为 `uncertain`。不自动重试，也不删除条目。
- **上限**：补丁 4 MiB、200 个文件、单文件 16 MiB、合计 64 MiB；条目名称 100 个字符，最多 100 条，存储文件 32 MiB。
- **变更集上限**：每个工作树 50 个变更集、2000 个路径，名称 80 个字符且不可重复，一个路径只属于一个变更集。

存储文件 `git-shelf.json` 与 `git-changelists.json` 见 [配置与持久化清单](../persistence.md)。操作账本与日志不记录补丁内容。
