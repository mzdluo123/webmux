## 1. 位置规则与创建请求

- [x] 1.1 新增 `domains/sessions/quick-terminal.ts` 的 `resolveQuickTerminal`，并从 `resolveInitialTarget` 提取 `defaultWorktree`；单测覆盖规格中的全部页面、窗格上限、读取中与不可用仓库，现有 `new-session-defaults.test.ts` 保持通过。
- [x] 1.2 将 `createSplitShellSession` 改为 `createShellSession(location, baseUrl?)` 并迁移 `runTerminalSplit`；单测核对三种请求体、其他主机地址，以及不写入启动方式与最近目录。

## 2. 动作分派与快捷键

- [x] 2.1 从 `session-switcher.ts` 提取 `global-shortcut.ts`，快速切换迁移到共用实现；单测覆盖两种平台、输入法、AltGr、长按与浮层打开，`session-switcher.spec.ts` 通过。
- [x] 2.2 提取 `terminal-split.svelte.ts`，由会话页经 `setActivePane` 登记 `SplitPane`，复用现有分屏；浏览器测试核对活动窗格目录、忙碌状态与 8 窗格返回值。
- [x] 2.3 新增 `hooks/shared/quick-terminal.svelte.ts` 并在外壳控制器接入路由、仓库、主机与活动窗格，在 `AppShell` 接入快捷键，在 `App.svelte` 接入浮动错误提示；单测覆盖并发触发、失败后重试及等待期间切换页面或主机。

## 3. 界面入口

- [x] 3.1 按 `webmux-ui` 流程在 `AppSidebar` 与 `AppShell` 窄栏加入「快速终端」，补齐中英文文案；浏览器测试核对名称、提示、禁用与进行中状态。
- [x] 3.2 在 `WorkbenchSidebarSessions` 项目标题行加入终端按钮，直接会话分组不显示；组件测试核对仓库、主机参数及无可用工作树时的禁用原因。
- [x] 3.3 在 `WorktreeMenuItems` 加入「打开终端」，接入所有提供「新建会话」的菜单；`WorkbenchTree` 与 `RepositoryPanel` 测试核对参数及 bare、不可用工作树。
- [x] 3.4 在 `ShortcutsSettings.svelte` 列出 `⌘ + J / Ctrl + Alt + J`；`shortcuts.spec.ts` 核对条目。

## 4. 集成验证与交付

- [ ] 4.1 新增 `test/e2e/quick-terminal.spec.ts`，在隔离服务验证首页、项目行、Git、终端与聊天分屏、连按、目录已删除及手机抽屉；桌面与 iPhone SE 项目通过。
- [ ] 4.2 新增 US-B14，更新 US-D13、US-D15、两处故事索引与最新核对记录；`go test -count=1 ./internal/docguard` 通过。
- [ ] 4.3 在 1280×900、1280×720、768×800、768×1024、390×844、320×568 与 256px 侧栏下检查明暗主题、溢出和同排按钮尺寸，保存前后对比截图与一次触发过程的 GIF。
- [ ] 4.4 运行 `make check` 与 `make test`，记录命令与实际结果。
