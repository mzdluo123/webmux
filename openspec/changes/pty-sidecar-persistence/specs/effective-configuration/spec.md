# Spec Delta

## MODIFIED Requirements

### Requirement: Allowlisted diagnostic data

人类输出、JSON、日志和来源摘要 SHALL 使用安全 allowlist DTO。token、VAPID 私钥、订阅鉴权材料、完整端点、启动 env 值与快捷指令正文 MUST 不出现在诊断中；凭据只能输出 configured 等布尔元数据。
新增配置项 `pty_backend`（`sidecar` 或 `inproc`，非敏感枚举）SHALL 纳入配置诊断字段白名单，按真实解析元数据报告其配置值与来源（`default`/`toml`），并在 Windows 原生构建下报告实际采用的 `inproc`。

#### Scenario: Secret-bearing corruption

- **WHEN** 解码错误涉及带秘密的 JSON 内容
- **THEN** 错误只包含安全 kind、操作和受控路径，不包含原始错误中的字段值或原文

#### Scenario: New configuration field

- **WHEN** 新增配置字段或诊断分组
- **THEN** 必须声明来源与敏感性，并增加来源/脱敏测试；不能直接序列化内部配置对象

#### Scenario: PTY 后端配置诊断投影

- **WHEN** 用户在 TOML 中显式设置 `pty_backend = "inproc"` 并查询 configured 与 effective 配置诊断
- **THEN** 诊断白名单包含 `pty_backend`，值为 `inproc` 且来源标记为 `toml`
