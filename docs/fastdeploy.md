# FastNews Go / React 部署

发布包包含静态链接的 Linux Go 二进制 `bin/fastnews` 和 React `web/dist`。业务语料、SQLite、`.env` 和开发依赖不进入发布包。报告由 React 在站内读取 JSON，不再发布 `web/dist/reports/handoff.js` 或 `report.css`。接收端 FastDeploy profile 必需文件为 `bin/fastnews` 与 `web/dist/index.html`。

```bash
make install
make test
pnpm --dir web exec playwright install --with-deps chromium
make test-browser
# 浏览器测试使用根路径；发布前按生产路径重建。
FASTNEWS_PUBLIC_PATH=/news make build-release
./scripts/package-release.sh
```

包位于 `dist/release/release.tar.gz`，`manifest.json` 记录 repository、commit SHA 与 archive SHA256。发布前对确切提交完成检查、构建并核对包的校验值。

## GitHub Actions

| 工作流 | 触发 | 行为 |
| --- | --- | --- |
| `ci.yml` | main 的 PR / 推送、手动，以及 `v*` 标签 | Go race / vet、PostgreSQL 兼容测试、格式检查与浏览器测试；标签校验通过后构建生产包并部署 |

采集、摘要检查点和报告全部由服务器保存，`top-conf/data/` 与 `secnews/data/` 不受 Git 跟踪。旧的数据提交 Actions 和 `commit-data.sh` 已删除。定时与手动采集统一由管理员进程页管理；中文总结与报告生成也可在服务器执行 Go CLI，使用服务器运行环境中的模型配置。

2026-11-28 起仅移除 GitHub Release 发布 job，不创建 Release 或上传 Release 附件。部署流程保持正常：main 提交和 PR 执行校验，`v*` 标签对确切提交完成全部校验后构建生产包，deploy job 下载同一次运行的已验证产物，经 production Environment 的 HTTPS 接收端部署并确认健康。

## FastDeploy 接入

[Go profile](../deployments/fastdeploy-profile.json) 与 FastDeploy 的 FastNews 配置同步，定义原生命令、健康检查和共享目录。接收端只用服务器上固定版本的 profile、`remote.py` 和 `launch.py`，不执行上传方提供的部署脚本，也不接收运行时密钥。`FASTNEWS_WEB_DIR` 由平台指向当前发布目录内的前端。

### 首次启用 HTTPS 接收端

以下命令在生产机执行，使用现有运行 `fastnews.service` 的用户。先确认有可用的 Go 1.26 工具链（也可在 CI 之外交叉构建后由管理员安装接收端二进制）、FastDeploy 所需的 Python 3.12 和 `jq`。

```bash
umask 077
config="$HOME/.config/fastnews-deploy"
engine="$HOME/.local/share/fastnews-deploy/FastDeploy"
install -d -m 0700 "$config" "$(dirname "$engine")" "$HOME/.local/bin" "$HOME/.config/systemd/user"
CGO_ENABLED=0 go build -trimpath -o "$HOME/.local/bin/fastnews-deploy" ./cmd/fastnews-deploy
git clone --no-checkout https://github.com/FastR-D/FastDeploy.git "$engine"
git -C "$engine" checkout --detach 5ad81d7d0ceae560fcd0825ebee1dae18a9942e4
```

在 `~/.config/fastnews-deploy/runtime.json` 配置 FastNews 运行环境，格式为 JSON 字符串键值对象。若已有 FastDeploy 发布，可迁移当前版本的本地配置，不把密钥传回 GitHub：

```bash
if [ ! -e "$config/runtime.json" ]; then
  jq -e '.env | select(type == "object") | del(.FASTNEWS_WEB_DIR)' \
    "$HOME/ci-releases/news/current/.fastdeploy/runtime.json" > "$config/runtime.json.tmp" &&
    mv "$config/runtime.json.tmp" "$config/runtime.json"
fi
```

如果没有可迁移的配置，按现有生产配置填写（下方有基础示例），确认 `runtime.json` 已就绪后再启动接收端：

```bash
if [ ! -s "$config/token" ]; then
  openssl rand -hex 32 > "$config/token"
fi
chmod 0600 "$config/runtime.json" "$config/token" &&
install -m 0644 deployments/fastnews-deploy.service "$HOME/.config/systemd/user/fastnews-deploy.service" &&
systemctl --user daemon-reload &&
systemctl --user enable --now fastnews-deploy.service
```

单机部署时，将 `deployments/nginx-upload.conf` 的精确路径配置加入应用机的 **HTTPS** server 块，执行 `nginx -t` 后再 reload。接收器默认监听 `127.0.0.1:8791`，可以用 `--listen` 指定反代或 SSH relay 对应的回环地址和端口。若公网网关与应用机分开，可通过校验服务端证书的 HTTPS 转发该路径，或使用下方的回环中继。不要沿用公网 `:80` 的业务转发规则传送发布令牌，也不要开放接收端的回环端口。若前置代理的请求时限短于激活时间，需要单独为该路径调整超时。不要在反代日志里记录 Authorization 请求头。

接收端令牌与运行配置由服务器管理员保管。GitHub production Environment 中的 `FASTNEWS_DEPLOY_URL` 变量和 `FASTNEWS_DEPLOY_TOKEN` Secret 用于 deploy job；其他项目共享的凭据不变。FastCAS、模型等密钥只放在服务器运行配置中。

使用接收端前，对 HTTPS 入口发一个无令牌的空 `POST`，预期返回 401；404 表示路由未接入，502 表示接收端不可用。正式部署返回 200 才表示 FastDeploy 完成激活和本机健康检查。上传或激活失败时查看 `journalctl --user -u fastnews-deploy.service`；不要用同一个运行强行覆盖失败后保留的发布目录。

```bash
curl -sS -o /dev/null -w '%{http_code}\n' -X POST https://news.fastrd.io/__fastnews/deploy
```

`v*` 标签触发校验和部署，不创建 GitHub Release。不要移动或复用已发布标签。news 独立域名的根入口由浏览器规范化到 `/news/`，兼容网关 strip-prefix；API 与 FastCAS 回调同时支持原根路径。

生产 `runtime.json` 的基础配置示例：

```json
{
  "FASTNEWS_HOST": "127.0.0.1",
  "FASTNEWS_PORT": "8788",
  "FASTNEWS_ROOT": "/home/dev/.local/share/fastnews/corpus",
  "FASTNEWS_DATA_DIR": "/home/dev/FastNews/.fastnews-data",
  "FASTNEWS_PUBLIC_PATH": "/news",
  "FASTNEWS_PUBLIC_ORIGIN": "https://news.fastrd.io",
  "FASTNEWS_COOKIE_SECURE": "true"
}
```

保留现有 FastCAS 的 `FASTNEWS_FASTCAS_ISSUER`、`FASTNEWS_FASTCAS_CLIENT_ID`、`FASTNEWS_FASTCAS_CLIENT_SECRET` 和 `FASTNEWS_FASTCAS_REDIRECT_URI`，以及当前服务使用的其他环境变量。不使用 FastCAS 时才显式设 `FASTNEWS_FASTCAS_ENABLED` 为 `"false"`。不要手工设置 `FASTNEWS_WEB_DIR`，FastDeploy 会按当前版本生成。域名根路径部署时，前端构建和后端运行的 `FASTNEWS_PUBLIC_PATH` 同时设为空。`FASTNEWS_ROOT` 保留现有语料和报告，`FASTNEWS_DATA_DIR` 保留独立账号库。

### 双机回环中继

GitHub Runner 向公网网关发送 HTTPS 请求。应用机主动建立受限 SSH 中继，将网关的 `127.0.0.1:18791` 转发到应用机的 `127.0.0.1:8791`。GitHub 不持有 SSH 密钥，两个回环端口都不对公网开放；现有业务转发路径不变。

- 网关：创建无 shell 的 `fastnews-relay` 系统账户，把专用公钥写入由 root 管理的 `/etc/ssh/authorized_keys/fastnews-relay`。应用 `deployments/sshd-fastnews-relay.conf`，验证 `sshd -t` 后重载 SSH。只允许这一条远程端口转发，不开放登录会话。
- 应用机：由运行 FastNews 的用户生成专用密钥，保存在 `~/.config/fastnews-deploy/relay/`。该目录的 `ssh_config` 定义 `fastnews-gateway` 别名，指定网关地址、`User fastnews-relay`、专用 `IdentityFile` 和已核验的 `UserKnownHostsFile`。开启 `StrictHostKeyChecking yes`、`BatchMode yes`、`IdentitiesOnly yes`、`ExitOnForwardFailure yes`，配置 `RemoteForward 127.0.0.1:18791 127.0.0.1:8791`、`ServerAliveInterval 15` 和 `ServerAliveCountMax 3`，启用 `deployments/fastnews-deploy-relay.service` 用户服务。
- 验证网关本机向 `127.0.0.1:18791/__fastnews/deploy` 发送无令牌的 `POST` 返回 `401` 后，仅在公网网关的 TLS server 块引入 `deployments/nginx-upload-gateway.conf`。完成重载后，从公网复查 `401`，再重跑 GitHub 上传任务。若公网返回 `502`，分别查看网关 Nginx 和应用机的 `fastnews-deploy-relay.service` 日志。

## systemd / nginx

可直接使用 [systemd 样例](../deployments/fastnews.service) 和 [nginx 样例](../deployments/nginx.conf)。业务数据由服务用户持有。`scripts/deploy-local.sh` 用于原生服务的本机构建部署，会检查 unit 启动 Go、安装冻结依赖、测试、构建、重启并检查健康状态；运行前需配置生产环境和前端构建路径。

Go 默认同时提供 SPA。前后端独立部署时，nginx 提供 `web/dist`，将同源 `/news/api/`、`/news/top-conf/data/`、`/news/secnews/data/` 转发到 Go。

回滚使用已归档并验证过的原生发布包，切换发布目录后重启同一 Go unit。SQLite、语料和报告保持在独立共享目录，代码发布与回滚均不清理业务数据。

## 原生报告版本升级

旧版 FastDeploy profile 要求的 `web/dist/reports/handoff.js` 和 `report.css` 已删除。升级前同步服务器受信任 checkout 的 `config/apps.json` 中 FastNews profile，并重启 `fastnews-deploy.service` 重新加载。否则接收端会在完成上传后因必需文件检查返回 502。

报告与信源配置位于 `FASTNEWS_ROOT` 的共享语料目录，不包含在运行时包内。首次升级前，从服务器现有数据目录或备份迁移报告，并单独部署 `config/news-sources.json`；已有报告应先比较校验值，不能覆盖服务器独有内容。迁移期间保留旧 HTML 以支持旧版本回滚，新版本不会公开旧 HTML。要启用全站登录保护，同时将接收端运行配置的 `FASTNEWS_REQUIRE_LOGIN` 设为 `true`。

激活失败的目录保留用于排查；修复前先备份 profile 和运行配置。不得覆盖 current 指向的目录、已激活发布或改动已有标签。2026-11-27 的 CI run 45984638543 曾通过接收端恢复；该记录用于接收端故障排查；当前保留自动部署，移除 GitHub Release 发布。

## 服务器持久语料

生产 `FASTNEWS_ROOT=/home/dev/.local/share/fastnews/corpus`，与代码 checkout、不可变发布目录分离。首次迁移复制现有 `top-conf/data/`、`secnews/data/` 和 `config/`，核对文件内容后更新 FastDeploy 的固定 ROOT 与接收端运行配置。账号数据目录和 PostgreSQL 保持原位置。旧目录留作回滚备份，后续发布只替换二进制与静态资源，不清理或同步采集目录。

新服务器从空目录启动即可，由采集任务创建数据子目录。信源覆盖配置单独部署至 `$FASTNEWS_ROOT/config/news-sources.json`。建议对语料目录和账号状态做定期备份；Git 不再作为语料备份。浏览器测试用 `seed-test-corpus.py` 在临时目录生成合成数据，不依赖生产语料。


## 新加坡采集通道

选定信源通过 FastDeploy 的 `scripts/provision_fetch_relay.py` 配置专用 `fastnews-fetch` SSH 账号。应用只保存 `FASTNEWS_FETCH_RELAY_SSH_CONFIG=/home/dev/.config/fastnews-fetch/ssh_config`，密钥与已核验的 known_hosts 在同目录下以 0600 保存。profile 固定此路径，凭据和语料都独立于发布目录。当前接收端使用 FastDeploy `5ad81d7d0ceae560fcd0825ebee1dae18a9942e4`。

GitHub FastNews `production` Environment 的 `FASTNEWS_RELAY_SSH_{HOST,PORT,USER,PRIVATE_KEY,KNOWN_HOSTS}` 用于恢复专用账号连接。常规发布仍只上传已验证的二进制/前端，运行时凭据不进入 artifact、仓库或浏览器。跳板机程序和公开 HTTPS 端点白名单由 root 管理；普通管理员操作只改变信源订阅，不改变 SSH 授权范围。
