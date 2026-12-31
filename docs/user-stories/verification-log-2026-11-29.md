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

## 2026-12-09：同源多主机聚合与前端多主机切换（US-A12）

### 范围

- 新增 `US-A12`，故事总数由 268 增至 269，并更新 `docs/user-stories.md` 与 `docs/user-stories/access-and-sessions/connection-and-launch.md`。
- 将 `docs/user-stories/coverage.md` 的 K–R 组拆分至 `docs/user-stories/coverage/operations-and-clients.md`，同步更新 `docs/architecture.md`、`docs/architecture/layers.md` 与 `docs/deployment/configuration.md`。
- 阶段 1（后端同源聚合层）：
  - 新增 `[[hosts]]` 回环配置校验、`GET /api/hosts`、`GET /ws/hosts` 与 `internal/hostproxy` 远端会话观察器；
  - 实现 `/hosts/<id>/*` HTTP/WS 反向代理、下游凭据自动注入、`/local/*` 及控制面阻断、`/hosts/<id>/forward/{port}/` Cookie/前缀隔离，以及接入主入口单 Origin Web Push 的远端注意力转发。
- 阶段 2（前端多主机切换）：
  - 支持相对 `baseUrl`、`primaryApi` 与同源聚合认证继承、`/h/<hostId>/*` 路由前缀（本机保留 `/` 并兼容 `/h/local/...`）；
  - 新增 `HostSwitcher` 侧栏切换器与跨主机待关注徽章、离线主机恢复视图，以及 `web/public/sw.js` 的 `hostId` 通知跳转。

### 已执行验证与局限

- Go 竞态与契约测试：`go test -race ./internal/config ./internal/push ./internal/hostproxy ./internal/archtest`、`go test -race ./internal/api -run "TestMultiHost|TestWireSnapshots"` 与 `go test -race ./cmd/webmux -run "TestConfig|TestServe"` 全部通过。
- 全量静态、格式、架构与文档门禁：`make check`（含 `web build`、`format-check`、`docguard`、`persistence-check`、`check:test`、`vp lint`、`check:arch` 49/49、`go vet` 与 `golangci-lint` 0 issues）全部通过。
- 前端单元与浏览器组件测试：`pnpm --dir web test:unit` 98/98 文件共 1345 项通过；Chromium 浏览器测试 `HostSwitcher.test.ts`（2 项）与 `AppShell.test.ts`（23 项）通过。
- 局限：阶段 0（Windows 原生后端 `#874`）与阶段 3（`cmd/webmux-tray` 双后端联动）不在本次范围内；未执行原生 Windows + WSL 真机与实体移动设备点击验证。

## 2026-12-09：Markdown 裸 URL 自动链接边界修正（US-Q05、US-I16）

### 范围

- 对应更新 `US-Q05`（`docs/user-stories/hybrid-sessions/mode-and-timeline.md`）与 `US-I16`（`docs/user-stories/code-and-worktrees.md`），不新增或重编号故事，索引与总数不变：
  - 在 `web/src/domains/code/markdown-link.ts` 新增 `trimAutolinkUrl`，在 `web/src/domains/code/code-markdown.ts` 改用独立 `Marked` 实例自定义 GFM `url` 分词器，使聊天消息与 Markdown 文档预览共享同一套裸 URL 边界判定；
  - 裸 URL（`http(s)://`、`ftp://`、`www.`）在相邻的非 ASCII 字符（含中文标点、全角括号、中文正文与零宽空格）、非 RFC 3986 ASCII 分隔符（`` ` ``、`"`、`<`、`>`、`\`、`^`、`|`）前截断；
  - 同时截断未配对括号（`)`、`]`、`}` 及未闭合的 `(`、`[`、`{`）与 GFM 末尾标点/HTML 实体；保留 URL 内成对括号、显式 Markdown 链接与 `<...>` 自动链接，并恢复紧跟中文时的同源会话链接识别。

### 已执行验证与局限

- 前端单元测试：`pnpm --dir web test:unit` 98/98 文件共 1352 项通过（含 `test/markdown-link.test.ts` 新增 3 组 `trimAutolinkUrl` 用例）。
- 浏览器组件测试：`pnpm --dir web exec vp test run --config vitest.browser.config.ts test/browser/CodeMarkdownPreview.test.ts test/browser/CodeMarkdownDocument.test.ts test/browser/CodePanelMarkdown.test.ts test/browser/ChatView.test.ts` 4/4 文件共 67 项通过。
- 端到端测试：`pnpm --dir web exec playwright test test/e2e/markdown-preview.spec.ts` 2/2 通过（桌面与 iPhone SE）。
- 静态、构建、格式与文档守卫：`pnpm --dir web check`、`check:test`、`check:storybook`、`lint`、`check:arch`（49/49）、`make build`、`make docs-check` 与 `make format-check` 全部通过。
- 隔离实机视觉核对：分别以 `origin/main` 与本分支构建的独立 `webmux` 渲染同一 `PR-summary.md` 示例，在 `1280×900`、`768×800`、`390×844` 的深色与浅色主题采集前后对比截图（`.github/pr-assets/markdown-autolink-boundary/`），并在 `1280×720`、`390×844`、`375×667`、`320×568` 核对无横向溢出。
- 局限：仅在无头 Linux Chromium 中核对渲染与 DOM `href`/`target`/`rel`，未在真机浏览器中实际触发新标签页跳转或鼠标悬停/触屏交互。

## 2026-12-11：页面提示音与设备本地自定义音频（US-C06、US-C12、US-C20）

### 范围

- 新增 `US-C20`，更新 `US-C06` 与 `US-C12`，故事总数由 269 增至 270（C 组 20 条）；
- 同步更新 `docs/user-stories.md`、`docs/user-stories/access-and-sessions/workspace.md`、`docs/user-stories/coverage.md`、`docs/usage/attention.md`、`docs/deployment/pwa-and-push.md` 与 `docs/usage/sessions.md`：
  - 新增 `web/src/platform/audio-playback.ts`（Web Audio 懒创建、一次性交互解锁、统一 `GainNode` 音量控制、4 种 ≤ 2 秒零网络请求内置合成音色与连点试听停止上一段）；
  - 新增 `web/src/platform/attention-sound-store.ts`（IndexedDB 本地自定义音频 Blob 存储）；
  - 新增 `web/src/domains/notifications/attention-sound.ts`（关注分组、Zod 校验与逐项回退、1 秒批次紧急优先、32 条去重表裁剪、上传校验）；
  - 新增 `web/src/domains/notifications/attention-sound.svelte.ts`（跨标签页 `localStorage` + `BroadcastChannel` 按主机去重、未解锁标签页不抢占去重键、缺失回退默认音色）；
  - 接入 `attention-toast.svelte.ts`（新关注判定后、弹窗开关前触发，支持暂缓到期唤醒）、`features/entries/notifications.ts`（随 `notifications` 功能启停）及 `platform/storage.ts`（`attentionSound` 归入 `deviceScopedKeys`，去重键按主机隔离）；
  - 新增 `web/src/components/settings/AttentionSoundSettings.svelte` 并嵌入 `PushSettings.svelte`，补齐中英文 Paraglide 文案与 `web/stories/PushSettings.stories.ts`。

### 已执行验证与局限

- 全量静态、格式、架构与文档门禁：`make format`、`make check`（含 `web build`、`format-check`、`docguard`、`persistence-check`、`check:test`、`vp lint`、`check:arch` 49/49、`go vet`、`golangci-lint` 0 issues）通过。
- 前端单元与浏览器组件全量套件：`make test-frontend` 通过（Node 单元测试 99/99 文件共 1359 项、Chromium 浏览器测试 129/129 文件共 1077 项，含新增 `attention-sound.test.ts`、`AttentionSound.test.ts`、`AttentionSoundSettings.test.ts` 与扩展的 `AttentionToasts.test.ts`、`PushSettings.test.ts`）。
- Storybook 与端到端测试：`pnpm --dir web test:storybook` 143/143 通过；`playwright test test/e2e/push.spec.ts` 2 通过、2 按 iPhone SE iOS 规则跳过。
- 隔离实机多视口视觉核对：分别以 `origin/main` 与本分支构建的独立 `webmux` 在 `1280×900`、`768×800`、`390×844` 的浅色与深色主题采集前后对比截图（`.github/pr-assets/attention-sound/`），在 `320×568` 核对无横向溢出，并录制上传/选择/试听/删除完整交互 GIF。
- 局限：无头 Linux Chromium 无物理扬声器输出且 `hover` / `any-pointer: coarse` 默认未激活，实际人耳听感、真机 iOS Safari 锁屏/后台音频挂起及悬停/实体触屏交互未验证。

## 2026-12-11：轻量每会话 PTY Sidecar 跨重启保活（US-D03、US-K05–US-K07、US-K21、US-M07、US-M08）

### 范围

- 更新 `US-D03`、`US-K05`–`US-K07`、`US-K21`、`US-M07`、`US-M08` 以及 `docs/user-stories.md`、`docs/overview.md`、`docs/architecture.md`、`docs/persistence.md`、`docs/deployment/services.md` 与 `docs/deployment/configuration.md`，故事编号与总数（270）保持不变：
  - 抽取共享内核 `internal/ptycore` 与协议层 `internal/ptyproto`，实现轻量每会话托管进程 `internal/ptyd` 与隐藏子命令 `webmux ptyd`；
  - 新增 `pty_backend`（`"sidecar"` / `"inproc"`，Linux/macOS 默认 `"sidecar"`，Windows 固定 `"inproc"`），并将前端嵌入资源改为 `sync.OnceValue(s)` 懒加载；
  - 在 `internal/session` 实现 `runBackend` / `ptydBackend` 与 `Manager.ReattachAll`（含 15 秒控制权宽限、只读预览重建、运行期自动重连、停服前同步刷写侧信道摘要及 `ptydPID`+`ChildPID` 进程树识别）；
  - 重构 `cmd/webmux` 两阶段 `localRuntime` 与跨功能启动协同（持锁主实例在开放监听前完成接管与 `workspace.Reassociate`，降级实例回退 `inproc` 并跳过 `artifacts` 初始清扫与 `hybrid` 孤儿清理）；
  - 扩展停服契约（`killSessions`、`preservedSessions`）、`webmux stop --kill-sessions`（含在线/离线清理）与托盘停止/重启分离，更新 Linux `KillMode=process`、macOS `AbandonProcessGroup` 与 `launchctl bootout` 卸载轮询。

### 已执行验证与局限

- Go 竞态测试：`internal/ptycore`、`internal/ptyproto`、`internal/runtime`、`internal/config`、`cmd/internal/assemble`、`internal/ptyd`、`internal/session`（含 `TestPtyd` 5x 压力回归）全部通过。
- 服务与集成竞态测试：`internal/api`、`internal/client`、`internal/localclient`、`internal/tray`、`internal/service`、`internal/artifacts`、`internal/workspace`、`internal/hybrid`、`cmd/webmux` 通过。
- 跨进程重启与基线测试：`go test -race ./cmd/webmux -run TestPTYSidecar` 7/7 通过，10 会话 `ptyd` 平均 RSS 24.60 MiB、4 MiB 输出吞吐 21.66 MiB/s。
- 跨平台编译：`GOOS=windows GOARCH=amd64 go build`（`cmd/webmux`、`cmd/webmux-tray`、`cmd/webmux-windows`）与 `GOOS=darwin GOARCH=arm64 go build ./cmd/webmux` 通过。
- 端到端测试：`playwright test test/e2e/pty-sidecar-restart.spec.ts --project=chromium-desktop` 1/1 通过（首帧列表含工作树归属、`append` 增量续接、原控制端保留、无历史提醒误报、代码与上传目录完好）。
- 回归端到端测试：`playwright test test/e2e/worktrees.spec.ts --project=chromium-desktop -g "external"` 2/2 通过。
- 静态、格式、架构、持久化、文档与 OpenSpec 门禁：`make format`、`make check`、`openspec validate pty-sidecar-persistence --strict` 通过（`golangci-lint` 0 issues、`check:arch` 49/49、`docguard` 与 `persistence-check` 全绿）。
- 局限：真实 macOS launchd 与真实 systemd `--user` 会话内 cgroup 逃逸仅在单元测试与模拟夹具中验证，未在物理 macOS 宿主机或带用户级 systemd 守护进程的机器上实测。

## 2026-12-12：网页单屏初始化、本机免码直连与混合凭据认证（US-A02、US-A03、US-A11）

### 范围

- 重构 `internal/auth`、`internal/api`、`internal/contract`、`internal/wire`、`cmd/webmux` 与前端认证流程，更新 `US-A02`、`US-A03`、`US-A11` 与 `README.md`（故事编号与总数不变）：
  - `internal/auth`：引入 `uninitialized` / `local_only` / `ready` 三态、Argon2id 访问密码认证（锁外有界并发哈希与校验）、密码 Step-Up 与遗留 v1 `auth.json`（含 `onboardingCompleted`）兼容加载；
  - `internal/api`：新增 `loopback.go` 实现 `isDirectLoopback`（拦截代理转发头、`Via`、`X-Forwarded-*`、Relay 与公网 Host）和 `sameOriginLoopbackAllowed`（强制回环同源 `Origin` 与 `Sec-Fetch-Site`）；
  - `internal/api`：`127.0.0.1`/`[::1]`→`localhost` 无感 307 重定向（`no-store`），Step-Up 凭据错误返回 403 `invalid_step_up` 并保留会话；
  - `cmd/webmux`：新增 `--require-setup-code`（`[auth] require_setup_code`），统一启动输出 `http://localhost:<port>`，本机回环默认不要求终端抄码；
  - 前端：以单屏 `SetupPage.svelte` 替换 4 步 `OnboardingPage.svelte`（支持访问密码、Passkey、仅本机使用一步进入工作台）；
  - 前端：更新 `ConnectionGate.svelte` 支持混合凭据登录与 `local_only` 门禁提示，拆分 `SecuritySettings` 子组件支持 `local_only` 一键升级、密码管理与密码 Step-Up 回退。

### 已执行验证与局限

- 静态、格式、文档、持久化与架构门禁：`make format && make check` 通过（`svelte-check` 0 errors、`vp lint` 0 warnings、`check:arch` 49/49、`docguard` 通过、`golangci-lint run ./...` 0 issues）。
- 后端竞态测试：`go test -race ./internal/auth ./internal/config ./internal/archtest ./internal/docguard`、`go test -race ./internal/api -run "TestPasskey|TestLocalOnly|TestRemoteSetup|TestWireSnapshots"` 与 `go test -race ./cmd/webmux -run "TestAuthCLI|TestStart"` 全部通过。
- 前端单元测试：`pnpm --dir web exec vp test run --config vitest.config.ts` 99/99 文件（1360/1360 用例）通过。
- 端到端测试：`pnpm --dir web exec playwright test test/e2e/passkey-onboarding.spec.ts` 6/6 用例通过（覆盖 `127.0.0.1`→`localhost` 自动跳转、免码 Passkey 一键初始化、仅本机一键进入与设置页升级、密码初始化与输错 Step-Up 密码保留会话重试）。
- 多视口视觉核对：采集 `origin/main` 与本分支在 `1280×900`、`768×800`、`390×844` 浅/深色主题的前后对比截图（`.github/pr-assets/web-first-setup/`），并在 `320×568` 核对零横向溢出。
- 局限：无头 Linux Chromium 下 `hover` 与 `any-pointer: coarse` 为 false，悬停态、真机生物识别（Touch ID / Face ID / Windows Hello）及物理触屏未验证。

## 2026-12-12 · Git 工作台双行导航

覆盖 US-D14、US-J20–US-J23、US-J26。以下前端命令在 `web/` 下运行。

- `pnpm check`、`pnpm check:test`、`pnpm lint`、`pnpm check:arch`、`pnpm exec vp build` 通过；仓库根目录 `make format-check`、`make docs-check` 通过。
- `pnpm exec vp test run --config vitest.browser.config.ts test/browser/GitWorkbench test/browser/GitLogListPane.test.ts test/browser/GitLogController.test.ts`：50 项通过。
- `pnpm exec playwright test test/e2e/git-workbench-{log,route,task-baseline,operations,commit-push,conflicts}.spec.ts`：桌面和手机共 38 项通过。
- `pnpm exec playwright test --config playwright.storybook.config.ts test/storybook/git-workbench.spec.ts test/storybook/overflow.spec.ts -g 'git workbench|native git controls|git-workbench-shell'`：27 项通过，覆盖长文本和 200% 字号。
- 隔离仓库中检查了 320、375、390、667、768、1280px 宽度的浅色和深色页面。用 Chromium 录制筛选、面板显隐和切换分支入口；未验证物理触屏和真机悬停。

## 2026-12-12：Windows 宿主机指标采集与多主机状态弹窗升级（US-A12、US-C21）

### 范围

- 后端新增 `internal/hoststat/windows.go`（`GlobalMemoryStatusEx` 物理内存与页面文件、`GetSystemTimes` 采样 CPU）及跨平台解析单测 `windows_parse.go` / `windows_parse_test.go`；
- `GET /api/health` 扩展可选 `cpu: {percent, cpus}` 字段，同步更新 `docs/protocol/http-sessions.md`、`docs/architecture.md` 与 `US-A12` / `US-C21`；
- 前端扩展 `HealthSchema`、`hostStrain`（CPU > 80% 标记负载偏高）与 `aggregateHostStrain`，补全 `peer-host-client.svelte.ts` 初始/重连健康探测与中止/代际防护；
- 重构 `SidebarFooter.svelte` 与 `MultiHostStatusPopover.svelte`，抽离 `HostConnectionRows`、`HostMetricsList`、`AgentQuotaSection` 与 `AgentQuotaCard`；
- 消除多主机弹窗重复标题与重复传输路径，在宽屏底栏展示多主机平台图标与跨主机压力摘要，并将跨主机 Agent 配额收敛为单一刷新入口与主机筛选分段控件。

### 已执行验证与局限

- Go 竞态与文档门禁：`docguard`、`internal/hoststat`、`internal/wire`、`internal/api`、`internal/perf` 与 `internal/archtest` 全部通过；
- 跨平台与静态检查：`GOOS=windows GOARCH=amd64 go build ./cmd/webmux`、`GOOS=windows`/`darwin` `go vet` 与 `golangci-lint run`（0 issues）全部通过；
- 前端静态与测试套件：`vp fmt --check`、`vp lint --deny-warnings`、`svelte-check`（app/test/storybook 均 0 错误）、`check:arch`（49/49，`jscpd` 0 克隆）、`test:unit`、`test:browser`（133/133 文件共 1093 项）与 `build-storybook` 全部通过；
- 多视口视觉核对：通过双实例真实聚合采集 `origin/main` 与本分支在 `1280×900`、`768×800`、`390×844` 浅/深色对比截图与交互 GIF（`.github/pr-assets/multihost-status-windows-metrics/`），并在 320–1280px 宽度核对零横向溢出；
- 局限：Windows Win32 系统调用已通过纯算法与状态机单测及 `GOOS=windows` 交叉编译/vet 校验，未在物理 Windows 宿主机上直接运行采集；无头 Chromium 下 `hover` 与 `any-pointer: coarse` 为 false，未验证真机触屏与物理悬停。

## 2026-12-13：多主机启动配置设置聚合与 WSL Windows 挂载路径过滤（US-A12、US-B08、US-B13）

### 范围

- 后端新增 `internal/wsl/mounts.go`（解析 `/proc/mounts` 识别 WSL1 `drvfs` 与 WSL2 `9p aname=drvfs` 的 Windows 盘符挂载点并过滤 `PATH`）；
- `internal/agentcheck` 在 WSL 下自动排除 Windows 盘符挂载路径（如 `/mnt/c/.../copilot-shim/copilot`），若同时存在 Linux 原生二进制则继续解析 Linux 路径，并拆分报告构建至 `report.go`；
- 前端抽离 `host-launch-configs.svelte.ts` 与 `LaunchHostPanel.svelte`，`LaunchConfigsSettings.svelte` 在多主机模式下默认同时展示所有已聚合主机（如 Windows 与 WSL）的启动配置与工具状态，提供原位主机筛选分段控件（全部 / 各主机）与离线主机提示；
- `LaunchConfigDialog.svelte` 与 `LaunchChatFields.svelte` 支持显式 `hostBaseUrl` 与目标主机标识，编辑/新建/删除/补回预设/重扫/检查更新直接路由至对应主机；Windows 主机隐藏 Unix 专属的 Bash/Zsh 启动文件勾选；`Settings.svelte` 顶栏切换主机保留 URL hash；
- 同步更新 `LaunchConfigsSettings.stories.ts`、`AgentToolsSettings.test.ts` 与 `US-A12` / `US-B08` / `US-B13`。

### 已执行验证与局限

- Go 竞态与文档门禁：`go test -race ./internal/wsl ./internal/agentcheck ./internal/docguard ./internal/archtest`、`internal/api` 相关测试、`GOOS=windows`/`darwin` `go vet`、`GOOS=windows` 构建与 `golangci-lint run`（0 issues）全部通过；
- 本机 WSL 实测：运行本分支二进制并查询 `GET /api/agent-tools`，确认即使 `which copilot` 指向 `/mnt/c/.../copilot-shim/copilot`，扫描结果仅保留 Linux 原生工具（`omp`、`agy`）且 `copilot` 状态为 `not_installed`；
- 前端静态与测试套件：`vp fmt --check`、`vp lint --deny-warnings`、`svelte-check`（app/test/storybook 均 0 错误）、`check:arch`（49/49，`jscpd` 0 克隆）、`test:unit`（102/102 文件 1370 项）、Settings/Launch 浏览器组件测试（4/4 文件 46 项）与 `build-storybook` 通过；
- 多视口视觉核对：通过双实例真实聚合采集 `origin/main` 与本分支在 `1280×900`、`768×800`、`390×844` 浅/深色对比截图与桌面交互 GIF（`.github/pr-assets/multihost-launch-settings-wsl-scan/`），并在 `320×568` 核对零横向溢出（`scrollWidth=320`）；
- 局限：无头 Linux Chromium 下 `hover` 与 `any-pointer: coarse` 为 false，未验证真机触屏与物理悬停；未在真实 Windows 宿主机实测 Windows 端启动配置读写，多主机交互由双实例本地聚合与路由拦截/单测覆盖。

## 2026-12-13：聚合模式设置体系重构（US-A12、US-F07、US-G07、US-H12）

### 范围

- 后端控制面边界：`internal/hostproxy/proxy.go` 改为显式执行面放行清单，拒绝控制面与未列明路径并返回 404，补充 `proxy_test.go` 与 `hosts_test.go`；
- 能力分层与主入口绑定：`feature-host.svelte.ts` 维护常驻 `primaryCapabilities` 与当前主机能力两层快照，切换聚合主机保留主入口 P2P 与推送运行时；Tunnel、Tailscale、P2P 与 Voice 固定绑定主入口；终端主题并发广播至主入口及在线从主机并在重连后自动补同步；
- 双语义域设置与连接池：抽离 `host-settings-client.svelte.ts`，拆分常驻主入口的 `userPreferences` 与按主机引用计数共享连接池的 `hostWorkspaceState`；
- 跨主机草稿治理：`draftPersistence` 升级为设备级开关并兼容读取旧键，设置页跨全部主机汇总与清空草稿；
- 全局 `/settings` 与 5 大类重构：归并 `/settings` 为全局路由，`/h/<id>/settings*` 自动规范化为 `/settings*` 并经查询参数保留返回目标；移除顶部主机选择器，重构为 5 个大类与线条指示导航，合并三合一远程访问卡片，新增 `SettingsOverview` Storybook 故事。

### 已执行验证与局限

- Go 测试与门禁：`go test -race -count=1 ./internal/hostproxy ./internal/api ./internal/archtest ./internal/docguard`、`go vet ./...`、`GOOS=darwin go vet ./...` 通过；
- 跨平台与静态检查：`GOOS=windows go vet ./internal/hostproxy ./cmd/webmux`、`GOOS=windows GOARCH=amd64 go build ./cmd/webmux` 与 `golangci-lint run`（0 issues）通过；
- 前端静态与架构：`vp fmt --check`、`vp lint --deny-warnings`、`svelte-check`（app/test/storybook 均 0 错误 0 警告）、`check:arch`（`eslint`、`depcruise`、`jscpd`、`knip`、`arch:test` 49/49）与 `build-storybook` 全部通过；
- 前端测试套件：Node 26 `vitest.config.ts` 102/102 文件 1376 项通过；Vitest browser 相关套件（设置存储、导航、P2P 生命周期、跨主机 P2P 保留、语言切换、启动配置与工具）通过；Playwright Storybook 63/63 通过；Playwright E2E（桌面 28 通过 1 跳过、手机 20 通过 1 跳过）通过；
- 多视口视觉核对：通过双实例本地聚合采集 `origin/main` 与本分支在 `1280×900`、`768×800`、`390×844` 浅/深色对比截图及 7 帧桌面交互 GIF（`.github/pr-assets/multihost-settings-refactor/`），并在 `320×568` 至 `1280×900` 全 5 个分类核对零横向溢出；
- 局限：无头 Linux Chromium 下 `hover` 与 `any-pointer: coarse` 为 false，未验证真机触屏、物理悬停与真实跨宿主 Windows 环境。

## 2026-12-13：添加仓库支持直接 Git 链接克隆（US-J01、US-C16）

### 范围

- `web/src/domains/workspace/project-clone-path.ts` 新增 `parentDirectoryOf` 与 `rebaseClonePath`，支持按远程地址实时建议目标新目录、保留手动自定义路径，并在浏览选中父目录时保留目录名或按远程地址重算路径；
- `web/src/hooks/workspace/repository-clone.svelte.ts` 实现多主机幂等克隆状态控制器，复用 `POST /api/projects/clone`、`GET /api/projects/operations/{id}` 与 `POST /api/projects/operations/{id}/register`；
  - 支持经 `hostApi` 代理至从主机、关闭重开弹窗续接轮询、登记失败仅重试登记、停止跟踪不取消服务端克隆；
- `web/src/components/workspace/AddRepositoryDialog.svelte` 与 `RepositoryCloneForm.svelte` 通过 `SegmentedControl` 提供「本地目录」（默认）与「Git 链接克隆」两种添加方式，在 `workspace.clone` 不可用时以 `InlineNotice` 说明并禁用克隆提交；
- 补充 `web/test/project-clone-path.test.ts`、`web/test/browser/AddRepositoryDialog.test.ts` 与 `web/stories/AddRepositoryDialog.stories.ts`，并同步更新 `US-J01` 与 `US-C16`。

### 已执行验证与局限

- 前端静态与架构守卫：`vp fmt --check`、`vp lint --deny-warnings`、`svelte-check`（app / test / storybook 均 0 错误 0 警告）、`pnpm run check:arch`（`eslint`、`depcruise` 0 违规、`jscpd` 0 克隆、`knip` 0 项、`arch:test` 49/49）、`vp build` 与 `build-storybook` 均通过；
- Go 守卫：`go test -count=1 ./internal/docguard ./internal/archtest` 通过；
- 单元测试：`test/project-clone-path.test.ts`（3/3）及全量单测 103/104 文件 1385 项通过（`test/base64url.test.ts` 因本机 Node v24.20.0 缺少 Node 26 原生 `Uint8Array.prototype.toBase64` 失败，CI 在 Node 26.15.0 下验证）；
- 浏览器与 Storybook：`AddRepositoryDialog.test.ts`（8/8）、`RepositoryInstruction.test.ts`（5/5）、`ProjectPicker.test.ts`（13/13）、`ProjectSources.test.ts`（6/6）与 Storybook 契约/溢出测试（53/53）通过；
- Playwright E2E：`worktrees.spec.ts` 与 `page-stability.spec.ts` 桌面（19/19）和移动（19/19）均通过；
- 多视口视觉核对：在隔离真实服务中采集 `origin/main` 与本分支在 `1280×900`、`768×800`、`390×844` 浅/深色前后对比截图及 6 帧桌面交互 GIF（`.github/pr-assets/add-repo-git-clone/`），并在 `320×568`、`375×667`、`667×375` 核对零横向溢出且弹窗完整落在视口内；
- 局限：无头 Linux Chromium 下 `hover` 与 `any-pointer: coarse` 为 false，未验证物理悬停与真机触屏；未在真实多机网络下执行跨主机克隆，多主机路由由浏览器组件测试与既有 `hostproxy` 测试覆盖。

## 2026-12-13：修复多主机 Windows 主主机添加仓库路由、路径与克隆发布（US-J01）

### 范围

- `AddRepositoryDialog.svelte`、`RepositoryCloneForm.svelte`、`DirectoryPicker.svelte` 与 `repository-clone.svelte.ts` 区分 `undefined`（当前活动主机走 `api`）、`null`（主主机走 `hostApi(null, ...)`）与从主机 `baseUrl`；
  - 当前停留在 WSL 等从主机时，对 Windows 主主机浏览目录、本地登记与 Git 克隆直接路由至主主机；
- `web/src/domains/workspace/directory-path.ts`、`project-clone-path.ts` 与 `DirectoryPicker.svelte` 补齐 Windows 盘符与 UNC 路径分隔符、根目录判定、父目录导航与叶目录名提取；
- `internal/pathutil/pathutil.go` 与 `directories.go` 改用 `os.IsPathSeparator` 处理 `~\` 与 Windows 末尾反斜杠目录补全；
- 新增 `internal/pathutil/publish_windows.go` 使用 `windows.MoveFileEx(..., 0)` 支持 Windows 独占发布克隆目录，并登记至 `internal/archtest/persistence_inventory.json`。

### 已执行验证与局限

- Go 测试与跨平台构建：`go test -race ./internal/pathutil ./internal/archtest ./internal/docguard ./internal/workspace`、`go vet ./...` 通过；
- Windows 交叉验证：`GOOS=windows GOARCH=amd64 go vet ./internal/pathutil/... ./internal/workspace/... ./cmd/webmux`、`GOOS=windows GOARCH=amd64 go test -c ./internal/pathutil ./internal/workspace` 与 `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/webmux` 通过；
- 前端静态与架构守卫：`vp fmt --check`、`vp lint`、`svelte-check`（app / test 均 0 错误 0 警告）、`eslint src`、`depcruise src --ignore-known`（0 违规）、`jscpd`（0 克隆）、`knip`（0 项）与 `vp build` 通过；
- 前端单测与浏览器测试：`test/project-clone-path.test.ts`（4/4）、`test/architecture.test.ts`、`test/dependency-policy.test.ts`（53/53）与 `test/browser/AddRepositoryDialog.test.ts`（10/10）通过；
- 局限：本地在 Linux/WSL 环境执行，Windows `MoveFileEx` 与真实 Windows 进程运行在 GitHub Actions Windows runner 验证。

## 2026-12-20 Windows 原生程序检测与 WSL 协同（US-O01、US-O03、US-P01、US-S20）

- `go test -race -p 4 ./internal/tray/... ./internal/pathutil ./internal/tailscale` 通过。模拟切换发行版覆盖有会话、空闲、未知会话数、外部服务和状态读取失败，也验证了安装完成但同步失败的返回值。
- `go test -race -p 4 ./cmd/webmux -run 'MCP|Tailscale|WSL'` 通过。
- Linux 上分别设置 `GOOS=windows`、`GOARCH=amd64` 或 `GOARCH=arm64`，执行 `go build -p 4 ./cmd/webmux ./cmd/webmux-tray ./cmd/webmux-windows` 均通过。
- Windows CI 增加本机 Tailscale 路径检测和 MCP 注入测试。上述本地验证使用模拟的 WSL 服务，真实发行版切换与托盘通知仍需在 Windows 上核对。

## 2026-12-21 omp 增强聊天（US-Q01、US-Q02、US-Q03、US-Q04）

- `go test -race ./internal/session -run TestTern` 使用临时 overlay 回放四组真实 omp PTY 字节流，另有脱敏的输入、工具审批及增量 Markdown 样本。握手、分片、回放、事件与控制权检查通过。
- `pnpm --dir web exec playwright test test/e2e/launch-configs.spec.ts test/e2e/tern-chat.spec.ts` 通过 10 项，覆盖保存配置、浏览器重载、双向切换和服务重启恢复。
- 隔离 HOME 和工作目录下运行 omp 19.8.6，本地流式模型服务返回固定工具调用。通过浏览器操作单次 Bash 审批、问答、模型和设置面板；刷新及切换终端再回聊天后，原生会话 ID 一致。未连接外部模型服务。

## 2026-12-21 聊天运行模式与模型比较（US-L05、US-L06、US-Q07）

- `go test -race` 按运行模式、切换、恢复、Tern 与输入控制用例筛选，覆盖 `internal/contract`、`hybrid`、`session`、`sessioncreate`、`featurewire`、`clicmd`、`mcpcontrol`、`handoff`、`launch` 与 `archtest`，均通过。
- 前端打包完成后 `go test -race ./internal/api -run 'TestWireSnapshots|TestTern|TestHybridView'` 通过。
- `pnpm --dir web exec vp test run --config vitest.config.ts` 指定运行模式、终端协议、聊天与图表等 7 个测试文件，55 项通过。浏览器配置 `vitest.browser.config.ts` 下，终端、Tern、时间线、会话恢复等 15 个文件通过 186 项；QuickStart、AppShell、TerminalDraft 与 TerminalViewport 通过 78 项。
- `pnpm --dir web exec playwright test` 在 `tern-chat.spec.ts`、`hybrid.spec.ts` 中选取重连、切换、首选输入视图与重启恢复场景，10 项通过、2 项按项目条件跳过。
- 隔离 HOME 中以 `omp 19.8.6 --offline` 运行内置目录，通过 Chromium 打开模型栏、切换供应商、点选图表、修改思考档位、重载、搜索 `sonnet` 与 `@`，在 320 × 568 窗口确认切换后输入区显示 `medium` 和 `Haiku 5.5`。另核对 `Alt+P` 和 `/model` 两个入口。未向外部模型发起推理请求，价格与评分为目录数据。

## 2026-12-23 omp 配额与用量（US-C21）

- `go test -race ./internal/agent/... ./internal/agentquota ./internal/featureapi ./internal/featurewire ./internal/jsonutil ./internal/archtest ./internal/docguard` 通过，覆盖多账号编号、旧格式缓存、过期与损坏记录、用量回退、分叉去重、子 Agent 归属和符号链接。
- 配额契约单测、`AgentQuotaDetails` 与 `MultiHostStatusPopover` 浏览器单测通过，覆盖按账号分组和未知时长的限额。
- 在本机 omp 19.8.9 的数据目录上只读运行探针：限额读取约 2 毫秒，约 35 MB 近期会话的用量聚合约 0.27 秒。
- 用隔离 HOME 和合成数据启动真实服务，在 1280×900、768×800、390×844 的明暗主题及 320×568 浅色主题下打开弹窗，页面无横向溢出；删除 `agent.db` 后刷新，卡片改为本地统计。手机视口为 Chromium 模拟，未在真机验证。

## 2026-12-23 Tern 增强聊天组件和终端能力（US-Q05）

- `go test -race` 在 `internal/session`、`codeview`、`featureapi`、`api` 中筛选 Tern、文件版本、原始内容和协议快照用例，均通过。覆盖资源分片和查询、保留与接管、容量回收、控件事件和 Git 文件读取。
- `pnpm --dir web exec vp test run` 使用 `vitest.config.ts` 运行 `tern-*.test.ts`，15 项通过；使用 `vitest.browser.config.ts` 运行 Tern 组件、传输与终端切换测试，79 项通过。覆盖表单、样式隔离、文档编辑、批注、滚动与窗口请求。
- `pnpm --dir web exec playwright test test/e2e/tern-chat.spec.ts` 通过 2 项。使用隔离服务验证浏览器刷新和终端、聊天之间切换。
- Chromium 用同一组构建报告数据对比修改前后的真实组件。在 1280×900、768×800、390×844、375×667、320×568、667×375、1280×720 下检查明暗主题，页面均无横向溢出。用键盘折叠目录并点击展开。手机和平板为浏览器模拟，未在真机验证。

## 2026-12-24 增强聊天会话间切换（US-D03、US-Q05）

- `pnpm --dir web exec playwright test test/e2e/tern-chat.spec.ts -g 'switching between enhanced'` 在桌面和手机模拟视口通过 2 项。用隔离服务打开两个增强聊天会话，验证往返后复用原有回复，两个会话分别接收操作。未在真机验证。

## 2026-12-24 贮藏误报与登录挑战（US-J27、US-J28、US-A11）

- 新增 `internal/workspace/git_fault_sweep_test.go`：让贮藏创建与 Smart Checkout 的第 N 次 Git 调用失败，或从第 N 次起持续失败，检查未提交修改始终有真实去向说明。
- 修复前，扫描复现两类误报：
  - 贮藏已创建但读取 `refs/stash` 失败时提示“没有可贮藏的本地更改”；
  - 读取 `HEAD` 失败时提示“尚无初始提交”。
- `TestSmartCheckoutReconcileIgnoresForeignStash` 覆盖重启对账把用户自有贮藏当作受控贮藏的误报。恢复旧回退逻辑后该用例失败，修复后通过。
- 新增 `internal/auth/challenge_test.go`，覆盖登录、二次验证、添加 Passkey、配对与初始设置的挑战过期、重放、跨流程和跨会话使用。
- 逐项去掉五个流程的挑战检查，共 22 个变体，21 个被测试发现。余下一个是初始设置的流程类型检查：设置与升级所处的服务状态互斥，正常流程中没有可观察差异。
- `go test -race -count=1` 运行 `internal/workspace`、`auth`、`featureapi` 与 `codeview`，全部通过。
- 同一命令运行 `internal/api`，仅 `TestWireSnapshots` 失败：本机 Git 2.43 把 UTC 提交时间写为 `+00:00`，快照记录为 `Z`，其余内容一致。
- 局限：故障注入替换服务持有的 Git 路径，经 `ReadGit` 发起的只读调用未注入故障。

## 2026-12-26 发布文件超过下载上限（US-O13）

- v0.24.0 的 Windows amd64 安装程序为 113434587 字节，超过 100 MiB 下载上限，托盘与 `webmux update` 均报告 `response exceeds 104857600 bytes`。
- 下载上限提高到 512 MiB；`TestDownloadDefaultLimitAcceptsReleaseAssets` 用默认配置下载 128 MiB 文件并通过校验。
- 安装程序的 LZMA 字典设为 128 MB，两个服务端内嵌的相同字体与页面只存一份。
- NSIS 3.11 用 v0.24.0 的发布文件重新打包，体积降为 61103808 字节；7z 解包后服务端与托盘的 SHA-256 与输入一致。未在 Windows 上运行该安装程序。

## 2026-12-26 增强聊天输入框、快捷指令与双开接管

对应 `US-Q03` 所在的[模式与时间线](hybrid-sessions/mode-and-timeline.md)与 `US-G02`。

- `go test -count=1 -run Tern ./internal/session` 通过，覆盖 `edit` 事件的 UTF-16 偏移、文本长度不符、只读与 Vim 模式拒绝，以及长度一致时接受较旧版本。
- `pnpm --dir web exec vp test run --config vitest.browser.config.ts` 运行五个 Tern 文件，47 项通过，覆盖停止图标、点按接管、拖选、复制、剪切与替换。
- `playwright test test/e2e/tern-chat.spec.ts --project=chromium-desktop --repeat-each=3` 通过 9 项，含观察端用快捷指令接管且不自动发送。
- 用隔离实例和真实 omp 19.8.14 在 Chromium 中操作输入框：拖选、双击选中英文词、三击选行、替换与全选删除均生效，未发送消息。未做真机触屏验证。

## 2026-12-27 一键快速终端（US-B14、US-D13、US-D15）

- 新增 US-B14，故事总数由 272 增至 273。
- `pnpm --dir web test:unit` 通过 114 个文件，`test:browser` 通过 1235 项，`test:performance` 通过 18 项。
- `test:e2e` 全量 702 项：625 项通过，70 项按设备条件跳过，7 项失败，处理如下。
  - 200% 字号、触屏最窄侧栏下，新按钮把刷新按钮挤出侧栏 49px。改为图标按钮成组换行，修复后 `app-shell.spec.ts` 对应用例通过。
  - 连按用例依赖机器速度，改为扣住创建请求后连按，桌面与手机重复 3 次通过。
  - `worktrees.spec.ts:99` 与 `git-workbench-commit-push.spec.ts:195` 在并行负载下超时，单独重复 3 次通过。
  - `app-shell.spec.ts:79` 与 `workspace-discovery.spec.ts:89`（桌面与手机）在改动前的版本上重复运行同样失败。本机 Chromium 版本低于 Playwright 固定版本。
- `test:storybook` 通过 142 项；`overflow.spec.ts` 的一个用例与 E2E 并行时超时，单独运行该文件 46 项全部通过。
- `make check` 首次在 lint 停止；修正后逐项运行其全部步骤，均通过。
- `quick-terminal.spec.ts` 在桌面与 iPhone SE 模拟下通过 8 项：首页、项目行、Git 工作台与后退、聊天旁分屏、终端内快捷键、连按、目录已删除和手机抽屉。
- `make test` 的 Go 竞态测试中，`TestWireSnapshots` 与两个 `TestCatFilePool*` 失败；改动前的版本结果相同，本机 Git 为 2.43。本次未修改 Go 代码。
- 对比改动前后的真实服务：1280×900、768×800、390×844 明暗主题，另查 1280×720、768×1024、320×568 与 256px 侧栏，页面无横向溢出，同排按钮尺寸一致。
- 会话不存在时，按钮原先一直禁用并提示正在读取。改为在服务默认目录整页打开；`quick-terminal.spec.ts` 新增用例，桌面与手机共 10 项通过。
- 局限：手机与平板为 Chromium 模拟，悬停提示、触屏软键盘与 macOS `⌘J` 未在真机验证。

## 2026-12-27 增强聊天与终端端的交接入口（US-Q20）

- 接入增强聊天后，交接来源判定要求会话的聊天端为 ACP，omp 增强聊天及其终端端的菜单因此缺少交接项。改为识别到原生会话 ID 即可交接。
- 修复前，`session-runtime.test.ts` 的来源断言与新增 E2E 在桌面和手机均失败，失败点为菜单中没有「交接到新聊天…」。
- 修复后单元用例 7 项通过；`handoff.spec.ts` 与 `tern-chat.spec.ts` 通过 19 项，按设备跳过 1 项。新增用例从增强聊天打开交接页，切到终端后完成预览、原文补查与发送。
- 真实 omp 19.8.14 配合本地模拟模型接口：分别从增强聊天和终端启动，菜单均有两个交接项，预览返回 201；增强聊天的审阅文本含本轮问答。未向真实模型发送交接。
- `TerminalHybrid`、`TerminalTern`、`ChatView` 浏览器测试 78 项通过；`internal/handoff`、`archtest`、`docguard` 的 race 测试通过。
- `test:unit` 通过 1444 项，`base64url.test.ts` 的 1 项失败：本机为 Node 22，缺少该用例需要的原生 base64 方法。
- 截图覆盖 1280×900、768×800、390×844，页面无横向溢出，菜单位于视口内。手机与平板为 Chromium 模拟，未做真机验证。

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
