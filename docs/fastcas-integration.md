# FastNews 账号与 FastCAS

当前 Go 服务拥有独立 SQLite 账号与个人内容。本地登录、单次邀请注册、恢复与管理命令不依赖中心可用性。正式 Go SDK 固定为 `github.com/FastR-D/FastCAS/sdk/go v0.1.2`，不使用同级源码 replace。

配置四项：`FASTNEWS_FASTCAS_ISSUER`、`FASTNEWS_FASTCAS_CLIENT_ID`、`FASTNEWS_FASTCAS_CLIENT_SECRET`、`FASTNEWS_FASTCAS_REDIRECT_URI`。部分配置会启动失败，未配置时不会发起中心请求。登录/绑定还可分别通过 `FASTNEWS_FASTCAS_LOGIN_ENABLED` 和 `FASTNEWS_FASTCAS_LINK_ENABLED` 关闭；本地密码与恢复保持独立。

`/api/auth/fastcas/` 保留 `available/login/callback/status/link/reconcile/revoke/events/backchannel-logout`。本地账号绑定需要当前会话、密码和 CSRF。事务持久化并原子消费，回调绑定原浏览器，pending 关系可对账；同邮箱或同名不会自动创建或合并账号。

签名通知经 SDK 验证后在 SQLite 事务内去重、更新关系、撤销对应 CAS 来源会话。解绑、停用或后端退出不会删除本地用户、个人内容与本地密码会话。会话有效性每五分钟复核关系；refresh token 使用 AES-GCM 并绑定来源会话。

账号页只展示账号资料与 FastCAS 认证，已移除 Research Key 与快照导入控件。Research 工作台通过同一 FastCAS 身份及服务令牌读取个人摘要，不要求用户手动配对。旧的委托读取接口仍须明确授权，启用它需要 `FASTNEWS_FASTCAS_RESEARCH_CONNECT=true`、独立 vault key 以及中心的相应 scope 和 token exchange 策略。

迁移和本地验收范围见 [Go / React 重构](go-react-migration.md)，接口与 CSRF 使用见 [API 说明](api.md)。正式上线前需与实际身份提供方完成环境验收。

## 活动遥测

遥测复用 issuer、client ID 和 secret，以 Basic Auth 向 `<issuer>/api/v1/telemetry/events` 发送事件；缺少任一项时 reporter 静默停用。后台每 10 秒或累计 20 个事件发送，HTTP 超时为 4 秒。请求线程只向有界内存队列投递；身份查询与网络请求均在后台执行。队列满或发送失败时丢弃事件，不重试、不落盘。正常关闭时尝试发送剩余队列。

仅有有效本地会话、且关联当前 issuer/client 的 active FastCAS 身份的事件会同步；发送的是 FastCAS subject，不是本地 user ID。未绑定账号和旧 Research 会话不会同步。

浏览器使用带会话和 CSRF 的 `POST /api/telemetry/activity`，JSON 为 `{"metric_type":"active_seconds","value":10}`。只接受整数 `active_seconds`（1–300，seconds）和 `articles_read`（1–20，count）；其他字段和指标会被拒绝。可见页面在最近 60 秒有交互时累计活动时间，资讯详情打开时记录阅读。

服务端成功生成摘要或领域简报时记录 `ai_runs`（ai_assistant）及 `digests_generated`（digest），成功生成趋势报告时记录 `digests_generated`。收件箱仅对新标记已读的条目记录 `articles_read`（reader）。当前没有文章收藏接口，保存 `PUT /api/content/settings` 中非 null 的 `readingList`、`filters` 或 `queries` 字段时，每次保存记录一个 `bookmarks_saved`（bookmarks）；普通偏好设置不计入。客户端不能直接上报 AI、摘要或收藏计数。
