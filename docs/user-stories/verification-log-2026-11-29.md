# 核对记录：2026-11-29 起

承接 [verification-log-2026-11-19](verification-log-2026-11-19.md)，收录 2026-11-29 起的局部核对记录；索引见 [WebMux User Stories](../user-stories.md#核对记录)。

## 2026-11-29：会话已读与未读状态（US-C19）

### 范围

- 新增 `US-C19`，故事总数由 267 增至 268，并同步更新 `docs/user-stories.md`、`docs/user-stories/access-and-sessions/workspace.md` 与 `docs/user-stories/coverage.md`：
  - 后端在 `session.Info` 与 `contract.SessionInfo` 增加 `unread` 字段，并新增 `PUT /api/sessions/{id}/unread` 接口；
  - 后台触发或更新关注信号、聊天回合结束或进程自然退出时自动标为未读；用户输入或显式关闭不标为未读；状态随 `/ws/sessions` 与终端状态帧跨设备实时同步，并在移除会话时自动清理；
  - 前端新增 `sessionUnread` 领域状态与 `useActiveSessionRead` 自动已读钩子：打开或切入未读会话的可见窗格、切回标签页时自动标为已读，对当前正查看会话手动点击「标记为未读」则保持未读；
  - 侧栏会话行、窄栏与按分支树展示未读蓝点与加粗标题，首页队列行与会话卡片展示蓝色「未读」徽章，侧栏「按会话」筛选、首页状态筛选与核心会话首页提供「未读」筛选入口及实时计数；
  - 侧栏会话行、首页队列行、首页会话卡片的「⋯」菜单以及会话页顶栏菜单统一复用 `SessionUnreadMenuItem`，提供「标记为未读 / 标记为已读」。

### 已执行验证与局限

- Go 竞态测试：`go test -race ./internal/session -run "TestSessionUnread|TestRaiseAttention"`、`go test -race ./internal/api -run "TestSessionUnreadEndpoint|TestWireSnapshots"` 与 `go test -race ./internal/hybrid -run "TestChat|TestAttention|TestTurn"` 全部通过。
- Go 契约与分层测试：`go test ./internal/featurewire ./internal/archtest` 通过。
- 静态、格式与文档守卫：`go vet ./...`、`make go-lint`（0 issues）、`make persistence-check`、`make docs-check`、`make format-check`、`pnpm --dir web check`、`check:test`、`check:storybook`、`lint` 与 `check:arch`（49 项）全部通过。
- 前端单元测试：`session-status`、`session-unread`、`session-list`、`archived` 与 `terminal-layout`（5 个文件共 31 项）全部通过；全量 `pnpm --dir web test:unit` 通过 95/96 文件（1331/1332 项，仅 `test/base64url.test.ts` 因本机 Node v24.20.0 缺少 Node 26 的 `Uint8Array.prototype.toBase64` 失败）。
- 浏览器组件测试：`SessionRow.test.ts`（17 项）、`AppShell.test.ts`（22 项）、`WorkbenchTree.test.ts`（17 项）、`SessionList.test.ts`（1 项）通过。
- 端到端测试：`playwright test test/e2e/app-shell.spec.ts` 通过 24 项、按设备条件跳过 10 项，覆盖跨设备同步、侧栏未读筛选、打开自动已读、会话顶栏与侧栏菜单手动切换。
- 隔离实例多视口视觉核对：在 `1280×720`、`390×844`、`375×667`、`320×568`、`667×375` 五种视口的浅色与深色主题下（共 10 组）验证页面无横向溢出且展开菜单完整落在视口内。
- 局限：无头 Linux Chromium 的 `hover` 与 `any-pointer: coarse` 默认未激活，真实鼠标悬停显现、实体触屏常驻及真机浏览器未验证。

## 2026-11-30 手机切换会话后阅读聊天历史（US-H06、US-Q05）

- `pnpm --dir web exec vp test run --config vitest.browser.config.ts test/browser/Viewport.test.ts test/browser/ChatView.test.ts` 通过 51 项，覆盖前后台交接、缓存卸载与输入框聚焦。
- `pnpm --dir web exec playwright test test/e2e/hybrid.spec.ts --project=chromium-mobile -g "cached session leaves" --repeat-each=3` 通过 3 次。用快速切换进入另一会话后，滚轮上滑并增大视口高度，阅读位置保持稳定。
- 隔离实例中，在 390×844 和 768×800 视口触发视口尺寸事件，修复前阅读位置从 600px 回到 0，修复后保持在 600px。桌面 1280×900 的消息容器在两版均保持 600px。以上使用 Chromium 模拟，未做 iOS Safari 真机验证。

## 2026-12-03 交接原文分页补查（US-Q20）

- `go test -count=1 ./internal/threadread -run TestReaderPreservesFrozenScope` 在修复前复现分页请求携带空 `itemId`。
- 修复后，`go test -race -count=1 ./internal/threadread ./internal/transport ./internal/handoff` 通过。分页请求省略 `itemId`，按条目补查时保留指定 ID。

## 2026-12-05 写时复制工作树（US-J04、US-J06、US-J07、US-J08、US-J09）

- 在隔离的 WebMux 实例通过 HTTP 从源工作区较早的提交创建工作树，核对 HEAD、分支、文件内容和忽略文件。目标移至 tmpfs 后自动使用原生工作树。
- 重启该实例后通过会话入口创建并启动工作树，核对 shell 写出的 `pwd` 和 `git rev-parse HEAD`。
- `go test -race ./internal/workspace -run TestCow` 在 Btrfs 上通过，覆盖未推送提交的删除保护、推送后释放、重启恢复、目录替换、取消和文件克隆错误。
- 在同一份已安装依赖的 WebMux 样本上测到写时复制创建用时 4.25 秒，首次 TypeScript 命令完成用时 4.65 秒。原生创建用时 2.20 秒，使用缓存安装后首次命令完成用时 6.39 秒。
- macOS arm64 runner 的 APFS 卷上，写时复制创建与首次命令完成用时为 20.84 与 21.73 秒，原生工作树为 5.43 与 14.55 秒。两组可用空间分别减少 334 与 534 MiB。按整卷可用块数估计空间，包含目录元数据及同卷其他写入。
- 并发运行两次 `config init` 验证仅有一个配置发布；Btrfs、tmpfs、不可访问的默认目录分别得到开启、不支持、未知三种状态，探测目录均已清理。
