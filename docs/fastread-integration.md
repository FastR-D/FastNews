# FastRead 连接

账号页只保留 FastCAS 认证，不再展示单独的 FastRead 连接码配置。跨应用服务根据已绑定的同一 FastCAS 身份授权；个人印象仍按账号隔离，最多 4000 字。

以下连接码接口作为已有服务调用的兼容接口保留，页面不再提供生成、复制和撤销连接码操作。推荐使用下文的 CAS 服务认证。

| 接口 | 认证 | 内容 |
| --- | --- | --- |
| `GET /api/integrations/fastread/token` | 当前会话 | 返回 `{connected, created}` |
| `POST /api/integrations/fastread/token` | 当前会话及 `X-CSRF-Token` | 生成并返回 `{connected, token}` |
| `DELETE /api/integrations/fastread/token` | 当前会话及 `X-CSRF-Token` | 撤销连接 |
| `GET /api/integrations/fastread/directions` | `Authorization: Bearer <连接码>` | 返回 `{text, updatedAt}` |
| `PUT /api/integrations/fastread/directions` | 同上 | 接收 `{text, mode: "append" \| "replace"}`，返回保存后的内容 |

`append` 在现有个人印象后追加一个空行和新方向；`replace` 保存新方向。服务端校验归属账号仍处于启用状态，数据库保存连接码摘要，不保存连接码原文。News 论文页原有的导入 FastRead 按钮继续使用现有元数据交接入口。

## 同一 CAS 身份连接

两端认证同一 CAS 账号后，服务间通过 CAS 身份建立连接，FastNews 账号页不再暴露应用联动设置。接收端新增 `POST /api/integrations/fastread/cas-connect`，仅接收服务身份 `fastread-sync`、scope `fastread:connect`、audience 为本应用实际 CAS client ID 的有效令牌。中心需将本应用 client ID 加入该服务身份 resources；其密钥只配置在 Read 的 `FASTREAD_SYNC_CLIENT_SECRET`。

subject 由 Read 从当前登录账号绑定确定；News 校验中心与本地绑定一致，不按邮箱映射或自动开户。连接凭证固定 CAS 绑定 ID 与版本，每次使用复核。解绑、重绑或账号停用使旧连接失效。手动连接方式保留。

本地 News 账号现在可直接交接论文元数据，无须 Research 授权；要求会话与 CSRF。已绑定 CAS 时入口携带 `auth=cas`，由 Read 发起自己的 CAS 登录；浏览器 URL 不含源应用会话或连接码。旧 Research SSO 票据路径保持兼容。`FASTREAD_URL` 同时用于论文与连接页面跳转。

## 批量导入 FastRead 知识库

Top Conf 论文列表支持多选后批量导入当前用户自己的 FastRead 知识库；论文立即加入知识库（等待 PDF），FastRead worker 随后从其来源页自动下载 PDF、解析分页并建立文档版本。首个入口仅 Top Conf 列表。

- 服务身份：在 FastCAS 登记 `fastnews-sync`（仅 `client_credentials`、scope `fastnews:import`、resources 为 FastRead 实际 CAS client ID）。密钥只配置到 FastNews 的 `FASTNEWS_SYNC_CLIENT_SECRET`；未配置时列表隐藏导入入口。
- 身份：服务端从当前会话的本地 active `cas_links` 取 subject，并复用 `readCASAccount` 复核中心绑定；FastRead 再按同一 subject 校验自己的本地绑定。不按邮箱映射，不自动开户。未绑定返回 409 指引。
- 接口（浏览器）：`GET /api/integrations/fastread/knowledge-bases`（会话）返回 `{enabled, items}`；`POST /api/integrations/fastread/import`（会话 + `X-CSRF-Token`）接收 `{knowledge_base_id, paper_ids, organize, idempotency_key}`，单次 1–100 篇，论文元数据由服务端从 catalog 取权威值。
- 转发到 FastRead：`POST {FASTREAD_API_URL}/api/integrations/fastnews/knowledge-bases` 与 `/api/integrations/fastnews/import`（`Authorization: Bearer <fastnews-sync 服务令牌>`，导入带 `Idempotency-Key`）。服务端令牌缓存至过期前 1 分钟；401 时刷新重试一次。
- 自动整理：导入弹窗「导入后自动智能整理」默认关闭；勾选后每篇论文生成一个计费 `organize` 任务。
- 配置：`FASTREAD_API_URL` 可选（默认取 `FASTREAD_URL` 的 origin，用于服务端直连）；`FASTNEWS_SYNC_CLIENT_SECRET` 要求完整 FastCAS 配置。

验证：`go test ./internal/httpapi` 覆盖服务令牌转发、subject 断言、未知论文与 CSRF；前端 Playwright 覆盖多选、弹窗与默认不勾选整理。


验证：`go test ./internal/httpapi ./internal/store` 与前端构建。CAS 服务校验使用隔离 SDK fixture，实际中心授权需按部署配置登记。
