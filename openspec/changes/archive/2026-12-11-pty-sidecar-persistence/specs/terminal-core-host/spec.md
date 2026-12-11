# Spec Delta

## MODIFIED Requirements

### Requirement: 不依赖功能的连续输出与输入确认

核心 SHALL 保留回放快照与实时订阅之间无缺口的连接语义、单连接单写者、退出前排空输出、输入取消及提交去重语义。
浏览器断线 SHALL 不终止会话；在 Linux 与 macOS 的 `sidecar` 后端下，服务重启 SHALL 通过 `webmux ptyd` 保留普通 PTY 与环形缓冲并在重启后重新接管（见 `pty-sidecar-persistence`）；在 `inproc` 后端或 Windows 原生模式下，服务重启 SHALL 终止进程内 PTY。
不得把混合会话的聊天恢复等同于进程内 PTY 跨重启存活。
功能订阅缓慢或断开 SHALL 不阻塞 PTY 读取，不得要求所有终端原始字节经过通用功能分发。

#### Scenario: 无功能断线回放

- **WHEN** 客户端断开期间 shell 持续输出，随后使用输出游标重连
- **THEN** 在缓冲可用范围内按序续接输出，不因功能为空产生缺口或重复提交

#### Scenario: 零功能服务重启保留普通终端

- **WHEN** Linux 或 macOS 上使用空功能集与默认 `sidecar` 后端运行的实例发生服务重启
- **THEN** 普通终端进程与环形缓冲在重启期间继续运行，新实例启动后重新接管并按原游标续接输出

#### Scenario: 扩展消费过慢

- **WHEN** 已启用功能无法及时消费会话事件
- **THEN** 功能按有界订阅策略被断开或标记失效，核心终端仍能接收真实输出和输入
