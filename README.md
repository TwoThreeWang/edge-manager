# Edge Manager

轻量的自托管前置机管理与 Cloudflare CNAME 自动切换控制台。Go 后端，原生 HTML、CSS、JavaScript 前端。支持多个网站、多个 Cloudflare Zone 和多前置节点。

> 当前为 v0.2.0 开发版。已验证 Go 测试、模拟 Cloudflare API、真实浏览器中的主要操作及配置生成。Debian 宿主机、Docker 镜像、WireGuard/firewalld/CrowdSec 实际部署和真实 Cloudflare 账号接入须在测试服务器完成集成验证后使用。不要直接在正在承担生产流量的旧前置机执行安装脚本。

**第一次使用？** 请阅读 [新手完整使用教程](docs/QUICKSTART.zh-CN.md)，也可打开控制台的「使用帮助」页面。

## 本地预览

需要 Go 1.23 或更新版本。演示模式只使用本地示例数据，不操作 Cloudflare、Docker、WireGuard 或防火墙。

```bash
go run . -demo -mode server -listen 127.0.0.1:8787 -data ./demo-server
```

节点界面可另行运行：

```bash
go run . -demo -mode node -listen 127.0.0.1:8788 -data ./demo-node
```

打开 `http://127.0.0.1:8787` 或 `http://127.0.0.1:8788`。默认仅在回环地址运行的演示模式免登录；如需体验登录流程，在演示命令前设置 `EDGE_PASSWORD`（例如示例密码 `edge-demo-only-123`），用户名为 admin。

## 架构

- 源站管理容器负责 Cloudflare 账号与站点、WireGuard Peer、前置节点身份、定时和故障切换。
- 前置机管理容器通过 WireGuard 拉取分配的站点及证书配置，运行一个共享 HTTPS Pingap 实例。支持按 Host 匹配多个网站及每个站点独立的 Google tag gateway 路由。
- 两侧管理程序以 Docker Compose 部署。原生 Go 宿主机助手通过本地 Unix socket 完成有限的 WireGuard、Docker Compose、防火墙及 CrowdSec 操作；管理容器没有宿主机 Docker socket 或 privileged 权限。
- 现有云端 cloudflared 和德国业务容器保持各自的部署。项目不代理业务流量，Cloudflare 与前置机之间通过每条原有 CNAME 记录更新切换。
- 持久配置使用原子写入的本地 JSON 文件，权限 0600。单主控场景无需独立数据库服务。管理和证书 Token 不从普通状态接口返回；持久 JSON 和加入包属于敏感文件，备份须妥善保护。

## 日常代码增量升级

已用 `install.sh` 完成首次安装后，日常只修改 Go/JS 代码不需要重跑全量安装器（它每次会做 apt update、重装检查、防火墙与 bouncer 重配）。在代码目录 `git pull` 到最新提交后执行：

```bash
# 源站（先升）
sudo ./scripts/upgrade.sh server
# 前置机（逐台升；升级时自动清除本地已应用版本标记以触发重渲染）
sudo ./scripts/upgrade.sh node
```

`scripts/upgrade.sh` 会构建带 BuildKit 模块/编译缓存的新镜像、仅在宿主机二进制内容变化时才替换并重启 `edge-manager-host`，节点只先停止 `manager` 清理版本标记再统一按需拉起变更容器，不动无关服务；节点清除 `node-applied.json` 后重启管理器触发重渲染，若监听配置未变化（`serversChanged` 为假），Pingap 只热加载不重启。仅在新增 apt 包、变更 systemd 单元模板或首次初始化网段/防火墙端口时重跑 `install.sh`。

## 安装到测试服务器

当前安装器以 Debian、Docker iptables 防火墙后端和原生 wg0 为目标。建议先在干净的 Debian 前置机上试验。源站应已拥有可用的原有 Cloudflare Tunnel CNAME，且云厂商安全组允许 WireGuard UDP 连接。

分别将本项目目录拷贝到两台测试机器。以下命令使用示例 IP 和端口，按真实环境修改。

### 1. 源站

```bash
sudo ./scripts/install.sh server 203.0.113.10:51820 10.99.0.1/24
```

如果存在正在运行的原有 wg0，安装器使用已有配置，确认 Endpoint 端口相同，并在新增节点时热加载独立 Peer。当前版本要求现有源站 Docker 使用 iptables 后端并存在 DOCKER-USER 链。新建 WG 使用 `/24`，每节点拥有独立 `/32`、密钥及 PSK。

管理程序默认绑定源站 `127.0.0.1:18787`（避免与常见本机 8787 服务冲突），节点同步端点绑定 WireGuard 私网 `:18788`。通过 SSH 本地转发访问控制台（本地端口仍可用 8787，转发目标改为 18787），例如：

```bash
ssh -N -L 8787:127.0.0.1:18787 admin@203.0.113.10
```

源站管理容器名固定为 `edge-manager-server`；前置机三个容器名固定为 `edge-manager-node`、`edge-manager-pingap`、`edge-manager-crowdsec`（Compose 服务名仍为 `manager`、`pingap`、`crowdsec`，文档中的 `docker compose exec crowdsec` 等命令不受影响）。

管理用户名 `admin`，随机初始密码保存在源站 `/opt/edge-manager/.env`，只允许有权限的管理员读取。前置机的管理员密码独立生成。

### 管理端登录与安全

- 正式模式必须登录，安装器生成 36 位十六进制随机密码。自行设置的密码至少 12 个字符。
- 浏览器获得 HttpOnly、SameSite=Strict 的会话 Cookie，令牌摘要保存在服务端内存。30 分钟无操作或最长 12 小时到期。退出登录立即撤销当前会话，重启管理程序会撤销全部会话。
- 同一来源连续 5 次密码错误会限制登录 10 分钟，状态修改需要同源请求及管理请求头。节点同步端点独立验证 WireGuard 地址与节点 Token。
- 源站管理端仅允许回环监听，节点仅允许自己的 WireGuard 地址或回环监听。管理页面通过 SSH 本地转发或 WireGuard 私网访问，不将控制台端口转发到公网。浏览器内的 HTTP 管理连接应走这些加密隧道。
- 管理页和敏感接口禁止缓存、限制内联脚本及第三方资源加载。普通状态接口不返回 API Token 或节点的待下载私钥。

忘记密码或需要轮换时，在对应服务器运行（只重建管理容器）：

```bash
sudo edge-manager-reset-password
sudo grep '^EDGE_PASSWORD=' /opt/edge-manager/.env
```

若该服务器尚未安装新版重置命令，也可从项目源码目录运行 `sudo ./scripts/reset-password.sh`。所有旧会话随管理容器重启失效。

### 2. 添加 Cloudflare Zone 和前置机

在控制台添加 Zone ID、专用 DNS 编辑 Token 与独立 DNS-01 签发 Token。Token 按域名 Zone 授权，节点仅接收其指定网站的证书验证凭据。每台节点选择一个已经托管在 Cloudflare 的灰云辅助域名，系统创建或验证对应 DNS Only A 记录；若名称已经指向不同记录会中止并提示核对。

点击添加节点，保存下载的 `node-join.json`。未成功接入时可在节点列表重新下载；旧版本丢失且从未接入的节点可重置加入配置。该文件包含独立的 WireGuard 和节点管理凭据，应安全传给新 VPS。

### 3. 前置机

```bash
sudo ./scripts/install.sh node /secure/path/node-join.json
```

节点主动建立 WireGuard 连接，然后拉取网站配置。管理端、Pingap、CrowdSec 检测引擎为容器。WireGuard、firewalld 及 nftables bouncer 由宿主机运行。节点管理界面绑定私网 `http://10.99.0.2:18787`（实际地址以加入包为准，与源站面板统一使用 18787 端口），需要从 WireGuard 管理路径访问。

当前节点安装器要求没有未受本项目管理的 wg0；已有手工部署的生产节点应采用新节点先接入、探活后切换 DNS 的迁移方式，以免端口和原有服务冲突。旧定时脚本与本控制器只能由一个负责同一 DNS 记录，请在交接时停止旧任务。

### 4. 接入多个网站

在服务端「添加网站」中填写域名、所选 Cloudflare Zone、自动分配专用网络的固定 IP 或选择已有固定 IP 网络，也可手动填写回源地址、可用节点、首选节点与探活路径。每个业务域名已有的 CNAME 记录 ID 可自动查找，原目标为 `<UUID>.cfargotunnel.com` 时自动记录。若当前已经指向前置机，手动提供原 Tunnel 目标。选择可选 GA tag ID 和测量路径。

- 普通业务域名走 WireGuard 回源，新增站点共享节点上的 80/443 Listener，独立按 Host 路由与限流，并在响应中返回 `X-Edge-Node` 节点标识头（取节点名称，非 ASCII 字符如中文按 UTF-8 百分号编码，保证在 HTTP 头中可读且不串节点）。可选静态目录缓存仅作用于填写的非根静态子路径（须以 `/` 结尾，且不包含探活与 GA 路径），使用节点磁盘目录 `/opt/pingap/cache`（站点间 namespace 隔离，全局上限 4096MB，单文件 20MB，`max_ttl` 30 天并开启 `check_cache_control`）；不填写缓存路径则无缓存，根路径 `/` 不做全站缓存。
- 证书默认按 Cloudflare Zone（账户分组）、主域名和 DNS-01 Token 合并申请一张 `*.主域名,主域名` 泛域名证书，同一主域下新增一级子域名会复用原证书并保留 ACME 状态，无需重新签发。域名处于 `*.` 无法覆盖的更深多级子域时，自动回退为该子域名单独申请证书。首次部署仍须在真实域名上验证 DNS-01 签发与续期。
- GA/GTM 可设置为 `G-...`、`GTM-...` 等及已有 `/mg` 或其他专用路径。生成配置保留真实 Host、HTTPS SNI、路径和 query，对应 `*.fps.goog` 上游，高于普通业务路由，无缓存。
- GA 接入需保证源网站已有脚本或条件加载逻辑使用相同路径，并避免重复初始化。Pingap 代理不会自动修改应用 HTML。前置机保持 Google Tag Gateway 路径转发；更完整的访客地理头传递及真实 Tag Assistant 采集需要在所选 Pingap 版本和站点中验证。
- 默认北京时间 19:30 开始优选前置机，次日 00:30 切回 Tunnel；每 2 分钟巡检。每个站点可设置独立时段、首选和备用节点、手动切换。首次引流要通过实际 HTTPS 探活。

### 固定回源网络

安装源站时自动创建无网段冲突的专用桥接网络，静态地址与 Docker 动态分配池分离。管理端按容器身份恢复已分配的静态 IP（约 15 秒检查一次），不会修改原业务 Compose 文件。需要持久配置时从「回源网络」页面查看示例。自动接入须支持 `docker network connect --gw-priority`，已有静态网络仍可直接采用现有 Compose 配置，无须重新连接。详细步骤见 [教程](docs/QUICKSTART.zh-CN.md#5-添加网站与固定-ip-回源)。

## 节点控制台的 CrowdSec 页面

运行上面的节点演示命令后打开 [本地 CrowdSec 页面](http://127.0.0.1:8788/#security)。演示数据在内存中，重启即重置，不执行真实封禁或到期清理。正式节点由管理容器和同版本宿主机助手配合工作。升级旧节点要同时更新这两项，保留原来的 Compose 项目、数据卷和加入凭据。

| 页面 | 可以查看或调整的内容 |
| --- | --- |
| 安全告警 | 最近 100 条本地告警，包含时间、来源、触发场景、事件数和是否返回关联决策。可以直接封禁或加入白名单。 |
| 当前封禁 | 最多 100 条本地非模拟 ban 决策，显示原因、来源及剩余时间。支持手动封禁单个 IP 或解除该 IP 的 ban。此列表不含完整社区名单，也不能证明 nftables 已经丢包。 |
| 运行日志 | 引擎的 Docker 日志、宿主机 /var/log/crowdsec-firewall-bouncer.log 及 Pingap 的 JSON 访问日志。每次最多 200 行，支持关键词筛选和暂停 20 秒一次的自动刷新。访问日志只显示时间、地址、域名、方法、路径和响应码。其他日志按常见敏感字段过滤，仍应限制访问。 |
| 采集指标 | 本机 cscli metrics 输出。遇到访问日志有记录、却一直没告警时，先检查读取量和解析量。 |
| 白名单 | 本地 edge-manager 名单支持单个 IPv4 或 IPv6，期限 1 天、7 天或永久。添加前确认 IP 可信，添加可能同时解除该地址已有的封禁。操作后复查决策和实际访问。 |
| 封禁策略 | 单 IP 自动封禁和手动封禁分别可选 15 分钟至 7 天。自动策略默认沿用 CrowdSec 配置，调整仅影响新决策，适用于本节点全部网站。 |

自动策略通过容器内的 profiles.yaml.local 管理。若发现已有手写文件，控制台拒绝覆盖。自定义时长会优先匹配单 IP 处置，可能跳过原规则中的自定义通知。选择“沿用 CrowdSec 配置”可移除本工具写入的覆盖项。提交后执行 crowdsec -t 校验，通过后发送 HUP 并检查本地 API。校验失败时恢复原文件，重载后 API 未就绪时尝试恢复并再次重载。若容器退出或超时，请核对文件、引擎日志和实际决策。这里不提供任意 YAML、检测规则、日志路径或宿主机命令编辑。

参考 [CrowdSec 白名单](https://docs.crowdsec.net/docs/local_api/centralized_allowlists/)、[处置策略与顺序](https://docs.crowdsec.net/docs/local_api/profiles/intro/) 和 [原生封禁器日志](https://docs.crowdsec.net/docs/bouncers/firewall/)。

## 源码目录

- `main.go` 是所有运行模式的入口。`go run .` 和 `go run main.go` 使用相同参数。
- `internal/app` 负责启动、路由、按业务拆分的接口和跨模块调度。`internal/api` 统一处理 JSON 请求和响应，`internal/auth` 维护认证与会话。
- `internal/store` 保存数据模型、校验和文件读写。`internal/cloudflare`、`scheduler`、`origin` 分别处理 DNS、调度时段与探活、回源规划。
- `internal/node` 处理接入与同步，`internal/pingap` 生成配置并保留证书，`internal/security` 处理安全事件和策略，`internal/host` 通过 Unix socket 提供宿主机操作。
- `web/` 放置页面、`js/`、`css/` 和 `assets/`。Go 编译时嵌入资源，启动时按 `web/embed.go` 指定的顺序组合 `/app.js` 和 `/style.css`。新增分片时同步更新清单，无需前端构建。
- `deploy/` 和 `scripts/` 保留部署配置和运维命令。[首版设计文档](docs/ARCHITECTURE.zh-CN.md) 记录初始方案。

## 验证

```bash
go test -race ./...
go vet ./...
for script in web/js/*.js; do node --check "$script" || exit 1; done
bash -n scripts/install.sh
bash -n scripts/reset-password.sh
```

CrowdSec 回归使用模拟 CLI 与隔离脚本检查权限、操作参数、日志脱敏、策略校验和文件回滚。自动化测试还覆盖跨午夜时段、Cloudflare 记录匹配与幂等 PATCH、多站点配置生成与独立 GA 路径、ACME 证书状态保留、节点配置隔离、源站容器地址跟踪、状态文件和敏感字段脱敏、模拟站点新增及切换。已通过本地 Go 竞态测试、静态检查、Linux amd64/arm64 交叉编译、部署 YAML 解析，以及浏览器 1440px/375px 的主要交互检查。

测试服务器上必须补齐以下真实验证后才能承载生产流量：

1. 检查 `wg show` 握手，并从新节点直连指定源站容器。
2. 确认宿主机权限及源站精准 ACL，公网、节点与未经批准的应用端口隔离；重载 firewalld、重启 Docker 和主机后复核规则。
3. 校验 Pingap `-t`、自动续期、不同 Host 的真实 HTTPS；确认多个网站可同时访问。
4. 通过 `docker compose exec -T crowdsec cscli explain` 和 `cscli metrics` 确认实际 JSON 访问日志解析成功，并测试原生 nftables 封禁和解封。
5. 通过每个站点的实际测量路径 `/mg/healthy`（或自定义路径），结合 Tag Assistant 确认 Google 请求和统计事件。
6. 使用测试域名验证定时切换、熔断、跨 Zone 部分失败、回切后的 TTL 缓存及访问表现。

相关文档：[Cloudflare DNS API](https://developers.cloudflare.com/api/dns/records/methods/edit/)、[Docker 直接路由](https://docs.docker.com/engine/network/port-publishing/)、[Pingap](https://pingap.io/)、[CrowdSec](https://docs.crowdsec.net/)、[Google tag gateway](https://developers.google.com/tag-platform/tag-manager/gateway/setup-guide?setup=manual)。
