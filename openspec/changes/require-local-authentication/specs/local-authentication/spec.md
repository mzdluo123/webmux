## ADDED Requirements

### Requirement: 本机请求身份认证

服务 SHALL 校验受保护的 HTTP 和 WebSocket 请求所携带的凭据。

#### Scenario: 本机浏览器缺少凭据

- **WHEN** 同源回环浏览器未携带凭据请求业务接口或建立终端连接
- **THEN** 服务拒绝访问

#### Scenario: 迁移本机实例

- **WHEN** 未设置静态凭据的默认本机实例首次启动或从仅本机模式升级
- **THEN** 服务生成持久化访问密钥，重启沿用同一密钥

#### Scenario: 托盘打开浏览器

- **WHEN** 用户点击托盘图标打开已确认的本机密钥实例
- **THEN** 托盘通过本地接口取得凭据并用 URL 片段交接，页面消费后清除片段

#### Scenario: 升级保护

- **WHEN** 用户凭访问密钥在本机完成密码或 Passkey 设置
- **THEN** 服务签发登录会话并撤销原密钥
