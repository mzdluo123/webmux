# Spec Delta

## MODIFIED Requirements

### Requirement: 混合会话卡片

首页的会话展示（包括默认工作台队列行 `WorkbenchQueueRow` 与分支/列表卡片 `SessionRow`）对混合会话 SHALL 在状态旁标出所在端（终端、聊天、切换中）。

- 会话在聊天端时，卡片 SHALL 以最新一条 agent 消息（最多三行）代替终端预览，且不使用终端预览的固定高度；等待授权、已完成等关注 SHALL 使用与普通会话相同的状态标签。
- 会话在聊天端且存在有效的 Prompt Cache 窗口时，队列行与会话卡片（含紧凑模式）SHALL 在进入预警窗口后展示紧凑的秒级倒计时徽标，已开启订阅时显示可辨识的订阅标识，并通过行操作菜单（`SessionRow` 下拉菜单、`SidebarSessionMenu` 及 `TerminalHeader` 终端/会话二级菜单）提供一键开启或取消到期前提醒入口。
- 混合会话 SHALL 留在原有的仓库、工作树或直接会话分组中，SHALL NOT 改变分组与排序规则。
- 普通会话的卡片 SHALL 不变。

#### Scenario: 聊天端卡片

- **WHEN** 一个工作树下同时有聊天端的 omp 混合会话、终端端的 OpenCode 混合会话和一个普通 shell 会话
- **THEN** 三者在同一工作树分组中；omp 卡片标注“聊天”并显示最新 agent 消息，OpenCode 卡片标注“终端”并显示终端预览，shell 卡片与以前相同

#### Scenario: 队列行与分支卡片展示缓存倒计时与订阅控制

- **WHEN** 某个处于聊天端的 Claude Code 会话距离 Prompt Cache 过期剩余 40 秒且已开启提醒订阅
- **THEN** 默认工作台队列行与分支卡片均在状态区展示 `40s` 倒计时与已订阅标识，行菜单与终端二级菜单均可一键切换订阅，且会话分组与排序保持不变

## ADDED Requirements

### Requirement: 二级菜单按需查看宿主机资源与 Agent 配额

首页总览与会话页 SHALL 保持主视图简洁，不常驻展示配额与用量数字；宿主机状态与 Agent 配额/本地消耗明细统一收纳在侧栏底部主机状态二级弹窗（`SidebarFooter`）中按需查看：

- 二级弹窗展开时按需拉取 `/api/agent-quotas` 并支持手动刷新，窄屏与 320px 手机下约束在视口宽度内纵向滚动、不产生横向滚动条；
- 配额数据拉取与刷新 SHALL 与会话列表、Git 工作树及宿主机状态展示相互隔离，接口超时或失败仅在配额区块内显示可重试提示。

#### Scenario: 二级弹窗局部失败隔离

- **WHEN** 用户打开侧栏底部主机状态二级弹窗，`/api/health` 正常返回而 `/api/agent-quotas` 返回错误
- **THEN** 弹窗正常展示宿主机状态详情，首页会话列表不受影响，仅配额区块显示可重试的轻量降级状态
