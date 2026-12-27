## Context

动机与范围见 [proposal.md](proposal.md)，行为契约见 [quick-terminal 规格](specs/quick-terminal/spec.md)。与实现相关的现状：

- `POST /api/sessions` 省略 `configId` 与 `cmd` 时启动默认登录 Shell；只传 `workspace` 时服务端使用工作树根目录，全部省略时使用服务默认目录。
- `terminal-layout.ts` 的 `createSplitShellSession` 已按源会话的 `cwd` 与 `workspace` 创建 Shell；`Terminal.svelte` 的 `split()` 负责忙碌状态、插入窗格、聚焦与错误提示。
- `App.svelte` 持有活动会话页实例 `terminal`，并通过 `provideSessionSwitcher` 向子树提供全局动作。`session-switcher.ts` 在 window 捕获阶段处理 `⌘K` / `Ctrl+Alt+K`。
- 外壳状态分散在两处：仓库选择、主机与会话列表在 `AppShell` 内；路由与会话页实例在 `App.svelte`。
- 默认的「队列」侧栏只有项目标题行；工作树行只在「按分支」侧栏出现。

约束：前端分层由 `check:arch` 检查，领域层不依赖渲染层，hooks 不导入 `.svelte` 组件。

## Goals / Non-Goals

**Goals:**

- 按钮、窄栏与快捷键共用一个动作，位置规则集中在一个可单测的纯函数中。
- 会话页沿用现有分屏路径，不新增第二套窗格逻辑。

**Non-Goals:**

- 不改 Go 服务、协议、会话标签与会话退出规则。
- 不新增终端渲染容器；悬浮终端另行设计。

## Decisions

### 1. 界面布局

展开侧栏与窄栏（`>_` 为 `tabler:terminal-2`）：

```text
┌──────────────────────────────┐   ┌────┐
│ WebMux                    ⇤  │   │ ⇥  │
│ [ + 新建会话     ] [>_] [⟳]  │   │ +  │
│                              │   │ >_ │ ← 快速终端
│ ▾ demo             3  [>_][+]│   │ ⇄  │
│    ● Claude · fix-login      │   │ …  │
│    ○ bash                    │   └────┘
└──────────────────────────────┘
```

会话页触发前后（桌面）：

```text
┌───────────────────────┐      ┌───────────┬───────────┐
│ Claude 聊天           │  ⌘J  │ Claude    │ ~/demo $ ▌│
│                       │  →   │ 聊天      │           │
│ [输入框]              │      │ [输入框]  │           │
└───────────────────────┘      └───────────┴───────────┘
```

聊天会话已展开文件阅读器时，新终端位于阅读器下方，聊天宽度不变；这是现有 `add()` 对聊天窗格的放置规则。手机上新终端占满屏幕。

- 主入口使用 `Button variant="outline" size="icon-touch"`，与刷新按钮一致；窄栏使用 `ghost` 与 `icon-touch`。
- 放大字号使该行放不下时，快速终端与刷新按钮成组移到第二行并靠右；常规字号保持单行。
- 项目标题行使用 `quiet` 与 `icon-touch-sm`，与相邻「+」一致，位于其左侧；直接会话分组不加，因为其位置与主入口在首页的默认目录相同。
- 主入口可访问名称固定为「快速终端」，提示随上下文变化；行内入口使用「在{项目}打开终端」与「打开终端」。
- 会话页顶栏不加按钮：手机为 32px 紧凑顶栏，桌面已有常驻侧栏与快捷键。

提示文案：

| 上下文         | 提示                                       |
| -------------- | ------------------------------------------ |
| 会话页         | 快速终端：在当前会话旁打开（⌘ J）           |
| 会话页窗格已满 | 快速终端：窗格已满，将在新页面打开（⌘ J）   |
| 仓库或工作树   | 快速终端：在 demo · main 打开（⌘ J）        |
| 默认目录       | 快速终端：在 ~ 打开（⌘ J）                  |
| 仓库不可用     | 快速终端不可用：demo 没有可用工作树        |

### 2. 位置规则为纯函数

新增 `domains/sessions/quick-terminal.ts`：

```ts
type ShellLocation =
  | { kind: "session"; session: Pick<SessionInfo, "cwd" | "workspace"> }
  | { kind: "worktree"; repositoryId: string; worktreeId: string }
  | { kind: "default" };

type QuickTerminalPlan =
  | { kind: "split" }
  | { kind: "open"; location: ShellLocation; label?: string; full?: boolean }
  | { kind: "blocked"; reason: "loading" }
  | { kind: "blocked"; reason: "worktree"; label: string };
```

`resolveQuickTerminal()` 接收路由、仓库列表与选择、活动会话和可否分屏，返回计划。按钮提示、禁用状态与执行都读取同一结果。

- 从 `resolveInitialTarget` 提取 `defaultWorktree(repository)` 共用，保证默认工作树与新建会话对话框一致。
- 首页保存的仓库尚未读完且列表中不存在时返回 `loading`；读取完成后仍不存在则视为未选范围。
- 首页快速开始卡片中的仓库选择不参与计算：它是草稿内的选择，且常指向尚未创建的工作树。项目标题行入口覆盖这一需求。

备选方案是在各页面分别判断；会使提示与实际位置产生分歧，未采用。

### 3. 应用外壳控制器负责分派

`hooks/shared/quick-terminal.svelte.ts` 的 `createQuickTerminal()` 由 `features/shell-controller.svelte.ts` 构造，并作为 `Shell.quickTerminal` 提供：

- `plan`：当前计划，供按钮渲染。
- `busy`：创建进行中，包含会话页自身的分屏忙碌状态。
- `run()`：执行当前计划。
- `openAt(repository, worktreeId?, hostId?)`：行内入口，始终整页打开。

外壳控制器已持有路由、仓库、主机与会话列表，生命周期等于快捷键的生效范围。原方案由 `App.svelte` 分派，需要跨组件导出仓库与会话页状态并新增 context，实现时放弃。
会话页通过现有的 `Shell.setActivePane(id, pane)` 登记 `SplitPane`（活动会话、窗格是否已满、忙碌状态、分屏函数）。只有登记者能撤销登记，缓存页切换时后到的清理不影响新页面。
`Terminal.svelte` 接近 499 行上限，分屏逻辑移到 `hooks/terminal/terminal-split.svelte.ts`。

执行顺序：

1. `busy` 时返回；`blocked` 时显示原因。
2. 关闭手机侧栏抽屉。
3. `split`：调用会话页的分屏函数，错误沿用会话页提示条。
4. `open`：记录发起时的主机与路径，创建会话；成功且主机与路径未变时调用 `openHostSession`。失败时写入 `AppOverlays` 现有的浮动提示。

新终端挂载时只在焦点空闲时获取焦点。从聊天输入框触发时焦点仍在输入框，因此分屏创建成功后，若焦点仍在触发时的元素上则先释放；用户已移动焦点时保持不变，触屏设备不处理。

失败时使用浮动提示，没有改为打开预填的新建会话对话框：对话框会默认选中上次的 agent，要覆盖启动方式与错误状态才能保持原意图，改动更大且重试更慢。

会话页尚未取得活动会话信息时返回 `loading`，按钮禁用；信息随终端状态帧到达后恢复。服务端确认会话不存在（页面显示“会话不存在或已被移除”）时，改为在服务默认目录整页打开。

### 4. 统一创建请求

将 `createSplitShellSession(source)` 改为 `createShellSession(location, baseUrl?)`，请求体为：

| 位置       | 请求体                                                 |
| ---------- | ------------------------------------------------------ |
| `session`  | `{ cwd, workspace? }`                                  |
| `worktree` | `{ workspace: { repositoryId, worktreeId } }`          |
| `default`  | `{}`                                                   |

- 函数放在 `domains/sessions/quick-terminal.ts`，`terminal` 域已允许依赖 `sessions`。其他主机使用 `hostApi(baseUrl, …)`，与新建会话对话框一致。
- 三种请求体都带 `clientRequestId`，每次触发生成新值。连按由 `busy` 拦截；系统不自动重试，因此响应丢失后再次触发可能产生第二个会话，可从列表关闭。
- 不写 `lastLaunch`、`customCommand` 与 `recentDirs`。
- `409` 时额外调用 `refreshAllRepositories(true)`，使失效工作树从列表更新。

### 5. 快捷键选择 `⌘J` / `Ctrl+Alt+J`

与 `⌘K` / `Ctrl+Alt+K` 相邻且规则相同。从 `session-switcher.ts` 提取 `hooks/shared/global-shortcut.ts`，参数为字母键，保留现有的输入法、AltGr、重复与浮层判断，两个动作共用。

| 备选                  | 未采用原因                                           |
| --------------------- | ---------------------------------------------------- |
| `` Ctrl+` ``          | Rime 默认用它切换输入方案；终端中还对应 NUL 字节     |
| `Ctrl+Alt+T`          | Ubuntu 桌面默认用它打开系统终端，浏览器收不到        |
| `⌘T` / `Ctrl+T`       | 浏览器保留键，页面无法拦截                           |
| 仅扩展 `Ctrl+B` 前缀  | 只在终端聚焦时生效，覆盖不到聊天、首页与 Git         |

快捷键只在应用外壳路由启用。设置页与弹出阅读器不启用，避免离开未保存的设置。

### 6. 保留现有分屏入口

`Ctrl+B %` / `"` 与「窗口控制」中的新建 Shell 可指定方向与目标窗格，用途不同，保持原样。快速终端固定使用左右方向。

## Risks / Trade-offs

- [终端会话会积累，退出后记录仍需手动移除] → 沿用 US-D09 / US-D10；后续变更处理唤回与自动清理。
- [`Ctrl+Alt+J` 不再传给终端程序] → 该组合在终端中为 `ESC` 加换行，使用较少；快捷键表写明，程序仍可通过先按 `Esc` 再按 `Ctrl+J` 获得相同字节。
- [默认首页未选范围时进入服务默认目录，可能与手头项目不同] → 提示写明目录；项目标题行一次点击即可指定项目。
- [窄桌面窗口分屏后聊天变窄] → 沿用现有窗格放大、拖动与收起；少于 640px 时为单窗格。
- [项目标题行增加按钮后，256px 侧栏中名称空间变少] → 名称已支持截断并带完整提示；在最小宽度与触屏尺寸下截图核对。
- [跨主机请求完成后用户已切换主机] → 比较发起时的主机与路径，变化时只保留新会话。

## Migration Plan

纯前端增量变更，随内嵌资源发布，无数据迁移。回滚前端即可；已创建的会话是普通会话，不受影响。
