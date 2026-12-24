# 自托管边缘管理系统 · 首版技术设计

根据用户的手工部署记录《定时切换前置VPS和Cloudflare的方案》修订。首版以现有 CNAME 定时切换功能为基础，服务端及节点端分别提供轻量管理界面，支持多台前置机、多个业务网站，以及各站点独立的 GA 第一方统计代理。

## 1. 首版架构

```mermaid
flowchart LR
    S[德国源站管理端] --> WG[WireGuard 服务端]
    S --> DNS[Cloudflare CNAME 调度]
    E[前置机管理端] --> WGC[WireGuard 客户端]
    WGC <-->|主动连接及私有回源| WG
    E --> P[Pingap 容器]
    E --> C[CrowdSec 容器]
    C --> B[宿主机 nftables bouncer]
    P -->|通过 WireGuard| A[源站现有业务容器]
    T[现有 cloudflared] --> A
```

Cloudflare Tunnel 和德国现有业务容器保持原样接入。前置机的 Pingap 使用 host 网络并通过宿主机 WireGuard 回源。源站管理端通过 Cloudflare API 在同一个 CNAME 记录上切换目标地址、代理状态和 TTL。

| 组件 | 部署方式 |
| --- | --- |
| 服务端/节点端管理程序 | 同一 Go 程序两种 Docker Compose 模式，内嵌原生 HTML/CSS/JavaScript 控制台，原子 JSON 持久化 |
| 宿主机助手 | 同一 Go 程序受限宿主机模式，systemd 管理，通过本地 Unix socket 操作指定 WireGuard、防火墙、Docker 和 CrowdSec 资源 |
| WireGuard | 宿主机原生 wg-quick |
| firewalld | 宿主机原生 |
| Pingap | Docker Compose，host 网络 |
| CrowdSec Security Engine | Docker Compose，持久化配置和数据 |
| CrowdSec firewall bouncer | 宿主机官方 nftables 版本 |
| cloudflared、现有业务 | 导入并使用现有部署 |

首版实现普通 CNAME 全局切换。分地区智能解析、Cloudflare for SaaS 并行接入等能力推迟到后续独立需求。

## 2. 管理界面

| 端 | 页面 | 功能 |
| --- | --- | --- |
| 服务端 | 概览 | 每个域名当前入口、节点健康、近期操作 |
| 服务端 | WireGuard | Peer 管理、内网 IP 分配、加入节点、握手和流量、撤销及热加载 |
| 服务端 | 网站与 DNS 调度 | 多站点、容器/回源、节点分配、各站点 GA 第一方、Cloudflare 账号/Zone、定时规则、手动切换、熔断及恢复 |
| 节点端 | 概览 | WG、Pingap、CrowdSec 及 bouncer 的实际状态 |
| 节点端 | WireGuard | 隧道及允许路由、连通性、MTU、恢复和重启 |
| 节点端 | Pingap | 域名、上游地址、证书、路径代理、限流、可选缓存、配置验证和日志 |
| 节点端 | CrowdSec | 采集源、解析指标、bouncer 状态、封禁/解封、白名单、日志 |

节点控制台默认绑定本机或 WireGuard 管理地址。通过已有管理网络或 SSH 转发访问，需要跨节点集中访问时可在源站面板提供经过认证的节点访问入口。禁止直接开放管理端口到公网。

## 3. 新增与更换前置机

### 安装流程

1. 服务端选择添加节点，分配独立的 WireGuard IP、密钥身份和 DNS Only 辅助域名。
2. 生成节点安装命令或一次性配置包。若使用注册 API，新节点可通过已有安全管理入口完成首次注册并本地生成密钥；若源站只允许 WG UDP 入站，首版可使用预创建 Peer 的安全配置包完成首次接入，源站无须额外开放注册端口。必须保护一次性安装凭据，私钥及 Token 不进入普通日志。
3. 新机安装 WireGuard、firewalld 和官方 bouncer，生成项目自身的 Compose 配置，拉起固定版本管理容器、Pingap + CrowdSec，并安装宿主机助手。
4. 先建立隧道，然后生成节点代理及证书配置，验证服务状态、回源、TLS 和日志解析。
5. 节点通过真实 HTTPS 探活后才允许被切换任务选择。

源站监听高位 UDP 端口，前置机主动外连，并按实际网络需要设定 PersistentKeepalive。源站 Peer 不固定客户端 Endpoint，支持客户端地址变化。不同节点使用各自的密钥和 /32 地址；冷迁移可复用原节点身份，但旧节点需要先停机，避免两个节点用同一密钥反复/交替漫游。

更换节点使用新节点独立接入、探活成功、切换 CNAME、旧节点退出及撤销 Peer 的流程。现有节点通过热加载追加或撤销 Peer，尽量避免重启 wg0 和既有业务。

参考 [WireGuard Quick Start](https://www.wireguard.com/quickstart/)。

## 4. 宿主机与 Docker 回源的坑点

手工记录采用直接访问源站 Docker bridge 容器 IP 的方式，可减少对现有业务的改动。首版应保留这个回源模式，并允许目标填写已有私有端口。

| 手工记录中的情况 | 自动化实现要求 |
| --- | --- |
| 两台机器的默认 docker0 常用 172.17.0.0/16 | 同时检查源站和节点真实路由、所有 Docker 网络及目标 IP；优先仅路由获准容器的 /32，任何目标地址冲突必须指出并处理 |
| CrowdSec 自定义 bridge 使用独立网段 | 自动选择无冲突网段，不在所有机器上硬编码同一网段 |
| 容器重建后 IP 可能变化 | 源站读取所选容器当前内网 IP 与端口，配置可绑定容器名/网络并检测 IP 变化，单独更新受影响节点的路由和 Pingap 上游 |
| Docker 新版本默认限制 direct routing | 探测 Docker firewall backend、版本和目标网络模式，验证从 WG 到实际容器 IP:port 的可达性；兼容项目范围的精确规则方案，避免直接更改 Docker 自有链或全局放开转发 |
| 手工使用 wg0 trusted zone 及 DOCKER-USER 全放行 | 作为已有配置接管时识别并保留可用状态；新部署创建受限 WireGuard zone/policy，只允许授权 Peer 访问所选目标及端口；必须验证宿主机和 Docker 两层规则 |
| 原始规则使用 raw PREROUTING ACCEPT | 仅在确认需要且能限制接口/Peer/目标端口的兼容分支下使用，避免将整个 wg0 作为永久无条件例外 |
| 服务商控制台还有安全组 | 启动前检查源站 UDP 入站实际可达性，并显示需手工修改的云安全组；具备厂商权限时可扩展自动配置 |
| firewall-cmd --reload 后服务异常 | 保留已有 SSH 规则，使用幂等配置，检查运行及永久规则、Docker 访问和 nftables 表共存；失败时恢复项目自身变更 |
| BBR、MTU、IP 转发依赖系统 | 识别原有值；MTU 可调整，BBR 作为可选 TCP 优化，由用户启用；确需 IP forwarding 时持久化并验证 |

必须将源站业务公网端口、WG Peer 对数据库/SSH 的访问及节点间隔离纳入测试。Docker 私网地址只授权具体应用。对于新的业务部署，可选绑定 WireGuard 私网 IP 的宿主机发布端口，减少 Docker bridge 直连依赖。

参考 [Docker 防火墙](https://docs.docker.com/engine/network/packet-filtering-firewalls/)、[Docker 直接路由](https://docs.docker.com/engine/network/port-publishing/)、[firewalld zone 规则](https://firewalld.org/documentation/zone/options.html)。

## 5. Cloudflare CNAME 调度

每个前置机拥有独立灰云 A/AAAA 辅助域名。例如 west1.edge.example.com、west2.edge.example.com。站点的既有 CNAME Record ID 为固定操作对象，每次切换只 PATCH 需要变化的目标、代理状态和 TTL；未变化时跳过更新。

| 模式 | CNAME target | proxied | TTL |
| --- | --- | --- | --- |
| Cloudflare Tunnel | 站点原有的 Tunnel CNAME | true | Auto（API 使用 1） |
| 前置机 | 选定节点的 DNS Only 辅助域名 | false | 60 秒，按当前 Zone 能力 |

采用各节点独立辅助域名，可以在多个前置机之间直接切换目标。既有共用辅助域名可导入；若启用多个 A 地址，则必须对每个 IP 单独探活和维护不可用地址。

### 5.1 每站点 DNS 与探活配置

每个站点保存名称、Cloudflare 凭据引用、Zone ID、Record ID、原 Tunnel target、可选择节点、业务探活路径及预期响应。多个域名可组成同一定时规则组，仍由各站点独立保存 Zone 和 API 凭据。用户手工模板包含三个站点、多个 Zone/账号的示例，而当前实际接入一个网站，首版支持多个站点同时接入。

源站通过真实业务域名、指定节点公网 IP 及 TLS 验证进行探活。不要通过正常 DNS 间接测试当前入口。探活必须命中非缓存业务路径并校验预期 HTTP 状态；必要时校验固定响应特征。只有单个站点健康时，不应把其他尚未验证的站点同时切过去。

### 5.2 定时及熔断

默认复现原用户策略，可在面板修改。

| 配置 | 默认值 |
| --- | --- |
| 时区 | Asia/Shanghai |
| 晚高峰切换前置机 | 19:30 |
| 切回 Tunnel | 次日 00:30 |
| 巡检周期 | 2 分钟 |
| 连续探活失败阈值 | 两次，间隔 5 秒 |
| 紧急回切 | 对受影响的站点切回各自原 Tunnel |
| 熔断后恢复策略 | 默认本次时段保持 Tunnel，可选择持续健康后恢复 |

定时器使用用户设定时区计算跨午夜的时间窗口，每次巡检同时核对所有受管记录的真实内容及代理状态。服务重启、错过定时任务和部分站点 API 失败时都能根据真实状态恢复任务。

Cloudflare API 使用 Go JSON 解析，使用明确的 HTTP 超时和状态校验，处理限流及不确定的写入结果。PATCH 超时后先 GET 确认状态；记录级互斥维护切换顺序。单条记录更新原子化，多个站点逐条提交，界面显示各自结果与重试状态。共用 Cloudflare API 故障时应报告失败而非宣称切换成功。

每个动作保存目标、时间、来源、结果及原因，不输出完整凭据。保留用户手动切换和冻结自动切换的入口。原 Shell/cron 与新调度器的接管需要明确交接，避免同时写同一 DNS 记录。

代理记录的 Cloudflare TTL 为 Auto（目前 300 秒），切到灰云后按实际 TTL 生效。已有 DNS 缓存和连接可能延迟切换，界面应区分 API 已生效与客户端观测结果。

参考 [Cloudflare DNS PATCH](https://developers.cloudflare.com/api/dns/records/methods/edit/) 和 [Cloudflare TTL](https://developers.cloudflare.com/dns/manage-dns-records/reference/ttl/)。

## 6. 节点端 Pingap 与 CrowdSec

### Pingap

- 固定经过验证的 Pingap 版本，避免使用 latest 自动改变配置和日志格式。使用 `pingap -t` 检查每次配置，真实请求验证后应用或回滚。
- 沿用 host 网络及独立本地管理端口，访问日志、证书及配置持久化；安装前检查 80/443、管理端口和已有网络冲突。
- 优先使用 Pingap 自带 DNS-01 签发及续期能力，避免依赖当前业务 DNS 指向。站点可分别绑定自己的证书签发凭据。手工 Compose 中只声明了一个 DNS 服务 URL，第二个证书所引用的环境变量没有定义，自动生成时必须校验完整引用。
- 如新增多机导致同域名签发次数增多，可导入已有有效证书、限制重复申请及支持退役节点安全轮换。
- 限流基于直接公网请求的真实 TCP 来源 IP，配置可信转发头处理。缓存默认仅选择明确可公开缓存的路径；探活、登录、用户私有内容及动态接口按站点排除。
- GA 第一方统计（Google Tag Gateway）是首版明确支持的站点功能。每站点填写 Google tag ID 与测量路径（例如 `/mg`），自动生成对应 `*.fps.goog` HTTPS 上游及优先路径匹配，Host/SNI 对应此 Google 上游，并转发真实请求路径及参数。统计路径禁用缓存。记录中同时出现 `/metrics` 和 `/mg`，应选择与实际网站脚本及 Cloudflare 端一致的路径。保留用户现有条件加载脚本，避免重复初始化。Google 官方地域验证还需要真实国家/地区头，原手工版本未明确配置，需真实环境进一步验证。[Google 接入文档](https://developers.google.com/tag-platform/tag-manager/gateway/setup-guide?setup=manual)

参考 [Pingap 配置](https://pingap.io/crates/config)、[Pingap ACME](https://pingap.io/crates/acme) 和 [Pingap cache](https://pingap.io/plugins/cache)。

### CrowdSec

v0.2.0 在节点端提供安全告警、当前封禁、运行日志、采集指标、白名单、封禁策略。节点按需向本机助手读取固定来源，日志不上传源站。可分别调整手动和自动单 IP 封禁时长，白名单由本地 LAPI 管理。范围为整个前置节点，站点的 Pingap 限流仍在源站网站设置。完整操作和测试边界见 README。

- 检测引擎保留 Docker，nftables bouncer 保留原生宿主机安装及独立 IPv4/IPv6 封禁表。
- 安装前检查 LAPI 本机端口、访问日志和数据卷权限，使用独立且可更新的 bouncer key，验证 LAPI 注册成功。
- 手工记录复用了 Nginx collection 和 Pingap 的 combined 日志。Pingap 版本之间的实际预设日志格式及访客 IP 取值有差异，安装器需要生成确定的日志格式与匹配解析配置，实际使用 `cscli explain` 和采集指标验证。
- 内核封禁的生效依据为实际 nftables hook、规则与测试 IP 的丢包结果。防火墙 reload、服务重启、日志轮换后再次验证。
- 健康检查、管理连接及 WireGuard Peer 的豁免范围要精确设置，避免误封导致触发错误熔断。

参考 [Pingap 日志格式](https://pingap.io/crates/logger)、[CrowdSec 日志解析](https://docs.crowdsec.net/u/user_guides/cscli_explain/) 和 [CrowdSec nftables bouncer](https://docs.crowdsec.net/docs/bouncers/firewall/)。

## 7. 首版验收

| 场景 | 验收结果 |
| --- | --- |
| 新节点一键安装 | WG、Pingap、CrowdSec 与 bouncer 运行并通过真实请求、封禁测试 |
| 现有源站接管 | 现有业务容器及 cloudflared 不因接管被重建或重启；原有 CNAME 配置可安全导入 |
| 添加第二个前置机 | 新 Peer 热加载，旧节点不中断，新旧身份及内网 IP 不冲突 |
| Docker 网段冲突 | 安装前识别冲突，给出明确处理方法；无冲突时 WG 仅路由所需地址 |
| 容器重建 IP 改变 | 识别变化并更新受影响的路由和 Pingap 上游 |
| 多账号多站点切换 | 每一条正确记录独立 PATCH；部分失败时可准确重试和回退 |
| 晚高峰及跨午夜 | 指定时区的调度正确；重启或错过时间点后按策略恢复 |
| 前置机宕机或业务异常 | 德国源站独立确认异常并回切对应 Tunnel；单个健康站点不会掩盖其他站点故障 |
| 证书及代理 | 灰云直连时有效 TLS 和业务响应；DNS-01 不依赖业务当前入口 |
| 封禁 | 测试 IP 真实丢包，正常访客仍可访问；firewalld 重载后仍生效 |
| 公网隔离 | 德国业务公网端口不可达，WG Peer 仅具备所授权的应用访问能力 |

## 8. 实施顺序

1. 在测试 Debian 机器上先实现 Compose 安装及原生 WireGuard、防火墙的稳定接管，验证用户现有 direct routing 模式。
2. 实现两个角色的 WireGuard 和节点服务管理界面，支持新机加入、检测容器 IP 变化和节点更换。
3. 实现多账号、多 Zone、多站点的 CNAME 调度、手动切换、定时及健康熔断。
4. 在真实测试域名和两个前置机上执行首版验收后整理开源发布及安装文档。

管理端采用 Docker 容器与本机受限助手配合，避免 Web 容器直接挂载 Docker socket。开发版源代码已经创建在 edge-manager 目录，具体实测范围和安装方式见项目 README。该设计已核对手工部署记录和相关官方文档。实际 Debian、Docker、Cloudflare DNS 及生产线路测试仍需在开发阶段执行。附件包含实际格式的密钥和 API Token，未将其带入本设计；若仍有效，应轮换并撤销旧凭据。
