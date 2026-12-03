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

## 2026-12-03 交接原文分页补查（US-Q20）

- `go test -count=1 ./internal/threadread -run TestReaderPreservesFrozenScope` 在修复前复现分页请求携带空 `itemId`。
- 修复后，`go test -race -count=1 ./internal/threadread ./internal/transport ./internal/handoff` 通过。分页请求省略 `itemId`，按条目补查时保留指定 ID。
