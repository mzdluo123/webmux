# WebMux Design System

WebMux V2 用中性色区分工作区和辅助面板，绿色标出主操作与进度。在 Storybook 的 **Design system** 中切换明暗主题，查看应用实际使用的控件与交互状态。

## Design principles

1. **工作内容优先。** 终端、代码和会话名称占据主要空间。避免渐变、大面积品牌色、装饰动画和重复嵌套卡片；阴影用于菜单和弹窗等浮层。
2. **层级稳定。** 先呈现任务名称和主要操作，再呈现状态，最后呈现路径、设备与时间。12px 用于元数据，14px 用于正文和常规操作，16px 用于分区标题，20px 用于弹窗标题，24–30px 用于页面标题。
3. **状态可解释。** 运行/成功为绿色，普通等待/注意为琥珀色，需立即处理的阻塞或错误提醒（需要回答、等待授权、出错停止）及失败/危险为红色，说明为蓝色，空闲和正常退出为中性色。颜色必须伴随文字，不能仅靠色点传递状态。会话推断状态仍由现有业务逻辑决定。
4. **操作可预期。** 每个任务区域保留一个绿色主要操作，不使用填充的 secondary；取消入口始终可见。
   - 独立的文字次要操作使用 outline，必须有外边框，不用无边框的 ghost 或 link；纯图标工具按钮使用 ghost（需弱化时用 quiet）。
   - 危险操作使用 destructive，文字形式的危险次要操作（如“删除全部”）用 `destructive-outline`，都在确认弹窗中说明后果；对话框里更安全的替代操作使用 success 并放在右下角。
   - 同一行的文字按钮在右侧仍有空间时不换行，放不下时才换行（`flex-wrap`）。
   - 设计语言以线条表达状态：开关按钮保持原 variant，只设置 `aria-pressed`；展开（`aria-expanded`）和当前项（`aria-current="true"`）同理，由 Button 统一显示前景色描边，不切换成绿色或灰色填充。
5. **紧凑但可操作。** 控件使用统一尺寸。
   - 触屏或小于 640px 的窗口中，常规按钮最小 44px（顶栏等主要导航）；设置、工作区、代码等信息密集页面降为 36px 紧凑触控高度（见 Tokens）；终端紧凑顶栏保留 32px，软键保持横向滚动，优先保留终端内容空间。
   - 小于 640px 时工具栏保持单行：只常驻高频操作，低频操作收进同处的 ⋯ 菜单。菜单项沿用原按钮的名称、处理函数和禁用条件；显隐用 `max-sm:` / `sm:` 断点完成，不新增 JS 布局状态。
   - 聊天输入卡片使用 `composer-mobile:` 断点：小于 640px 宽，或触屏且高度小于 480px 时隐藏低频选项行，在卡片内通过“会话选项”打开底部面板，横屏不恢复常驻选项行。
   - 同一工具栏或按钮行里并排的图标按钮使用同一尺寸档位，桌面档与触屏档成对设置：
     - 宽松工具栏用 `icon-touch`（`size-(--control-touch) sm:size-(--control-default)`）。
     - 紧凑工具栏整体用 `icon-sm`；手机上仍需 44px 的个别按钮用 `icon-touch-sm`。
     - 同一行不混用 `icon-sm` 与 `icon-touch`，也不手写 `size-8`、`min-h-*` 补尺寸。
     - 共用组件（如 `QuickCommandMenu`）接收 `size` 属性，由所在工具栏决定，不写死。
   - 状态与警告提示不收进菜单。正常状态不额外占用文字（如“已连接”由状态点的名称表达），异常时才显示。

6. **恢复优先。** 等待、重连、未确认提交和失败状态说明当前情况与下一步。保留已有草稿保护、自动重连和提交确认机制。

## Tokens

唯一令牌入口是 `web/src/design-tokens.css`，由应用的 `styles.css` 引入，Storybook 直接使用同一份样式。

| 层        | 内容                                                                                       | 修改规则                               |
| --------- | ------------------------------------------------------------------------------------------ | -------------------------------------- |
| Primitive | neutral、green、amber、blue 色阶，control 尺寸                                             | 定义原始值，避免散落到业务组件         |
| Semantic  | background、card、popover、foreground、primary、muted、success、warning、destructive、info | 根据用途引用；明暗主题覆盖相同角色     |
| Component | control-xs/sm/default/lg/touch，Tailwind radius-sm/md/lg/xl                                | 控件直接消费尺寸和圆角，页面只控制布局 |

- 主区用 `background`，侧栏和辅助面板用 `rail`，悬停用 `accent`。正文、补充文字和元数据分别使用 `foreground`、`body`、`muted-foreground`。列表用左侧细线标记当前项，面板切换用下划线。
- 同组信息共享外框，内层说明用中性底色。多行选项按行排列，悬停高亮当前行，键盘聚焦时显示单层细线。浮层用阴影区分层级。
- `shell` 与 `shell-foreground` 配对显示命令预览和工具输出。状态文字与同名 `-soft` 浅底成对使用。两种主题下，常规文字与底色的对比度至少为 4.5:1。
- 菜单和弹出框使用 `shadow-panel`，对话框和抽屉使用 `shadow-dialog`。正文与工具列表用间距分组。
- 布局按 8px 排列，图文间距和紧凑控件按 4px 调整：4 / 8 / 12 / 16 / 24 / 32。
- 圆角按角色取值，只使用 `--radius` 派生的 Tailwind 刻度，由 `arch:test` 检查：
  - `rounded-sm`（4px）：标签、徽标、键帽、附件条、复选框，以及菜单、列表、文件树中的行。
  - `rounded-md`（6px）：按钮、输入框、选择器、导航项等控件。
  - `rounded-lg`（8px）：卡片、会话行、提示、聊天气泡与面板、菜单和弹出框、空状态、骨架屏等内容容器。
  - `rounded-xl`（12px）：只用于 Dialog、AlertDialog 与 Drawer 的弹层表面。
  - `rounded-full` 用于圆点、开关、滑块与滚动条；`rounded-none` 用于贴边的行与分段；`rounded-[inherit]` 只用于跟随父级圆角的内层。
  - 不使用裸 `rounded`、`rounded-xs` 或 `rounded-2xl` 及以上；CSS 中的 `border-radius` 只写 `var(--radius-*)`、`0`、`50%`、`999px` 或 `inherit`。
- 默认控件高 36px，紧凑 32px，工具 28px，大控件 44px。信息密集页面（设置、工作区、代码）在触屏或小于 640px 时，常规按钮与图标按钮用紧凑触控高度 36px（`--control-touch-compact`），由 `.settings-layout`、`.workspace-page`、`.code-panel` 统一设置；页面沿用该统一尺寸规则。
- 拉丁界面字体使用内置 Inter，界面中日韩文字使用系统无衬线字体；终端和代码使用内置 Maple Mono NF CN（含拉丁字形、制表符、共享 Nerd Font 图标，中文使用系统字体）。终端标题里的 Nerd Font 私有区图标在界面中回退到同一套内置图标分片，其余界面文字仍使用 Inter 与系统字体。
- ANSI 终端和语法高亮令牌保持独立；业务状态不再借用 ANSI 色板。
- 焦点使用 primary 对应的 ring；不依赖 hover 提供唯一反馈。

## Component system

继续使用 `web/src/lib/components/ui/` 中的 shadcn-svelte 与 bits-ui 组件，保留键盘导航、焦点管理和 ARIA 行为。修改生成组件后，重新运行生成器时需要审查本地差异。这些约定由 [前端架构守卫](frontend-architecture.md) 检查，现有的 variant、size 与例外契约也列在其中。

该目录同时容纳生成基础控件与手工公共组合。生成文件的检查豁免逐文件登记在 `web/ui-generated-files.json`，未登记文件默认接受检查。手工组件保留命名、体量、循环依赖与未使用代码检查；设计系统的模板外观和底层元素封装豁免适用，语义色、圆角与 Svelte 规则继续生效。

| 层级       | 组件                                                             | 约定                                                 |
| ---------- | ---------------------------------------------------------------- | ---------------------------------------------------- |
| 基础操作   | Button、Badge、Input、Textarea、Label、Switch、Select            | 使用 variant 和 size；不以页面选择器覆盖全体按钮外观 |
| 容器和导航 | Card、Item、Tabs、DropdownMenu、Popover                          | 内容层使用边界和留白；浮层使用独立表面和阴影         |
| 弹层       | Dialog、AlertDialog、Drawer                                      | 共享文字与形状规范；危险菜单项保留红色               |
| 公共反馈   | InlineNotice、StripNotice、InfoHint                              | 位于 `ui/`，统一提示语义与按需说明                   |
| 公共组合   | ResponsiveDialog、PickerField、AdvancedSection、KeyValueSummary  | 位于 `ui/`，通过 props、snippet 和回调组合基础控件   |
| 业务模式   | SessionStatus、WorkspaceGroup、SessionRow、TerminalInputComposer | 位于 `components/`，负责领域状态和业务操作           |

- `SessionStatus` 区分需立即处理的提醒（需要回答、等待授权、出错停止）与普通等待，以及正常退出与非零退出码。
- `InlineNotice` 的 danger 使用 `role="alert"`，其他提示使用 `role="status"`；可选 `actions` 插槽统一对齐图标、正文与行尾按钮，`surface="floating"` 用于固定在视口上的实心阴影浮层提示；常规静态说明可继续使用普通段落，避免过多实时播报。
- 一条动态消息只占用一个实时区域。`StripNotice` 的错误与说明一起播报；密钥、恢复码和配对链接放在实时区域外，复制只播报结果。
- 多个底部提示在同一可滚动区域内排列，避开输入区和重连操作。错误说明与输入字段关联，复制失败时原位提供手动复制。

表单标签应使用 `for` 关联控件；帮助和错误使用 `aria-describedby`，无效字段设置 `aria-invalid`。字段在手机上使用 16px 文字，避免阅读困难和输入缩放。图标按钮需要可访问名称。

异步操作需要保留按钮焦点时，可以用 `aria-disabled` 表达暂时不可用，并在事件处理函数中拦截重复激活。

长路径可在列表中截断，但应保留完整可访问名称或 `title`。错误描述、警告、表单标签必须换行。终端预览、代码视图和单行输入的内部滚动/截断属于明确的产品行为。

- 多信息选择器使用 `Select`：
  - 启动配置显示图标、名称与等宽命令摘要，仓库和工作树显示名称与路径摘要。
  - 触发器和展开选项使用相同主题、焦点环与选中标记，长内容保留完整提示。
  - 使用键盘方向键、Enter 和 Escape 选择或关闭。
- 可搜索选择器的搜索栏铺满候选面板，与面板共用底色，左侧放搜索图标，底部细线分隔搜索与候选项。输入框获得焦点时，分隔线加粗并使用焦点色；窄屏和触屏上搜索栏高度为 44px。
- 多选一按语义选组件：
  - 切换带关联面板的内容区域（如 Tailscale 模式、会话视图、代码根）用 `Tabs.List variant="line"`；隐藏面板不能影响当前方式的校验或提交。
  - 只选一个值（如分屏方向、主题、状态筛选、显示方式）用 `SegmentedControl`：基于 RadioGroup（`role="radiogroup"` 与 `radio`），方向键切换，已选项不能被再次点击清空。
  - 表单选择用 `size="form"`。同组共用浅槽，细边框标出当前值，图标跟随主题强调色。导航继续用下划线，键盘焦点独立可见。
  - 不用一组普通按钮模拟分段控件。每个选项都需要说明文字时用 `RadioGroup`（如新建会话的起始端）：选项卡片带标题与说明，边框标出当前项。

### 面板控制栏

- 桌面工作区以六点拖动手柄和固定在右侧的收起、放大或还原、更多按钮标识面板。标题、当前标签和留白支持双击放大或还原。放大时隐藏拖动手柄。
- 导航标签使用下划线；文件路径、统计和阅读工具使用内容区底色，保留文本选择与控件自身的交互。
- 单独显示会话时复用页面顶栏。手机通过「窗口控制」切换面板，省去桌面布局操作。

## Motion

聊天与快速开始共用输入卡片高度动画，发送按钮同步移动；文字不缩放，
重复操作从当前高度继续，窗口尺寸变化或减少动态效果时取消并恢复自然布局。

会话选项使用 `Drawer.Content motion="origin"`：轮廓从齿轮位置展开，
文字和表单控件不缩放；系统开启“减少动态效果”时直接显示。
它用于表达入口与面板的关联，其他抽屉仍沿用默认滑入。

聊天中仍在流式输出的 agent 回复按词淡入（每词 320 ms，约每秒 60 字符依次开始），
到达过快时加速，使新文字最多延后 500 ms 开始显示；只改变不透明度，不移动排版。
开启「减少动态效果」时直接显示。

侧栏按钮切换明暗主题时，从按钮中心展开新配色，反馈触发位置及新主题覆盖范围。
过渡时长为 360 ms。开启「减少动态效果」或浏览器不支持过渡时直接切换。

首次引导（`/onboarding`）完成并进入工作台时，居中引导卡片柔和退场，桌面展开侧栏下品牌图标从卡片平滑过渡到侧栏左上角，侧栏与主工作区按层次依次入场。不支持 View Transitions 的浏览器回退为侧栏与主区平滑入场，开启「减少动态效果」时直接切换。

## Icons

- **统一使用 Iconify。** 新增或调整 UI 图标时使用 Iconify，优先选用 `tabler` 图标集，保持线条、尺寸和视觉风格一致；已有直接依赖图标库的实现随相关 UI 调整逐步迁移。
- **CLI 与系统品牌标志。** 启动配置的 Antigravity CLI、Claude Code、Codex、Gemini CLI、Cursor、GitHub Copilot、OpenCode、Qwen、Kimi、CodeBuddy、Pi / omp 与 Qoder / QoderCN 使用 LobeHub 单色 SVG，经 `unplugin-icons` 编译为本地组件（[图标目录](../web/src/icons/lobehub/README.md)）。
  - 多主机侧栏与目标主机选择器中，Windows、macOS、Debian、Ubuntu、Red Hat 使用 Tabler 图标，其余 Linux/WSL 发行版（Arch、Fedora、Alpine、openSUSE、Kali、NixOS 及通用 Linux）使用本地单色 SVG（[系统图标目录](../web/src/icons/os/README.md)）；通用终端仍使用 Tabler。
- **图标随应用打包。** 仅引入所需图标数据，在本地构建时打包，运行时不依赖公共 Iconify API 或 CDN，保证离线和受限网络下仍可显示。
- **用图标简化常用操作。** 清空、删除、排序、关闭等含义明确的操作可使用纯图标按钮；发送、添加等主要操作或含义不明确的动作保留必要文字。同一动作使用同一图标，不混用 emoji 或另画一套通用操作图标。
- **名称与交互不可省略。** 纯图标按钮必须提供 `aria-label` 或屏幕阅读器文字，并提供可见的悬停提示（`title` 或 Tooltip）；装饰性图标使用 `aria-hidden="true"`。按钮继续遵循现有焦点、禁用态和触摸区域规范。
- **沿用语义样式。** 图标大小随基础控件尺寸，颜色继承文字或语义令牌，不通过图标颜色单独表达状态。本约定针对应用 UI，不替换 PTY 输出中的字符或终端字体字形。

## Storybook

运行 `pnpm --dir web storybook`，打开 `Design system`：

| Story          | 检查内容                                         |
| -------------- | ------------------------------------------------ |
| Foundations    | 设计核心、语义色、文字层级、间距与形状           |
| Actions        | 按钮层级、密度、禁用和处理状态                   |
| Forms          | 常规、无效、只读、禁用字段与开关                 |
| Feedback       | 会话状态、成功、警告、错误和说明                 |
| Surfaces       | 卡片、空状态、加载状态、标签页和菜单             |
| Overlays       | 响应式编辑弹层与危险操作确认                     |
| Session States | 运行、等待、空闲、正常退出和失败退出的真实会话行 |

现有 `Workspace` 展示真实业务布局，`UI/Overflow` 保留极端长文本场景。示例交互只修改内存中的演示数据。

## Preview evidence

以下截图来自运行中的真实 Storybook 组件，使用仓库内的固定示例数据。

| 视图              | 浅色                                                                                                                         | 深色                                                                                                                       |
| ----------------- | ---------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| 设计基础          | [查看](images/design-system/foundations-light.jpg)                                                                           | [查看](images/design-system/foundations-dark.jpg)                                                                          |
| 工作区 · 1280×720 | [修改前](images/design-system/workspace-before-light.jpg) / [修改后](images/design-system/workspace-light.jpg)               | [修改前](images/design-system/workspace-before-dark.jpg) / [修改后](images/design-system/workspace-dark.jpg)               |
| 工作区 · 390×844  | [修改前](images/design-system/workspace-before-mobile-light.jpg) / [修改后](images/design-system/workspace-mobile-light.jpg) | [修改前](images/design-system/workspace-before-mobile-dark.jpg) / [修改后](images/design-system/workspace-mobile-dark.jpg) |

## Verification and scope

新增设计系统场景沿用六种视口/字号与明暗主题矩阵。检查布局、正文颜色对比度、错误文字、表单编辑、菜单语义、弹层关闭与焦点恢复。既有防溢出和组件/E2E 套件继续承担业务行为验证。

本轮统一覆盖核心控件、内容容器、弹层和反馈模式，并应用到工作区、设置、草稿输入和代码变更状态。终端字符网格、语法高亮、虚拟列表行高、会话生命周期和后端协议保持原有实现。

Storybook 的几何与交互检查不是像素快照比较。手机视口和根字号测试不能替代真实 iOS/Android 键盘、触摸及系统缩放验证。
