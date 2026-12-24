# Edge Manager

轻量的自托管前置机管理与 Cloudflare CNAME 自动切换控制台。Go 后端，原生 HTML、CSS、JavaScript 前端。支持多个网站、多个 Cloudflare Zone 和多前置节点。

> 当前为 v0.2.0 开发版。自动化测试覆盖配置生成、DNS 幂等切换、证书状态保留、权限与脱敏等；真实 Debian、Docker、WireGuard、firewalld、CrowdSec 和 Cloudflare 账号接入仍建议先在测试域名与低峰窗口完成验收。不要直接在正在承担生产流量且未切回 Tunnel 的旧前置机上执行安装脚本。

## 本地预览

需要 Go 1.23 或更新版本。演示模式只使用本地示例数据，不操作 Cloudflare、Docker、WireGuard 或防火墙。

```bash
go run . -demo -mode server -listen 127.0.0.1:8787 -data ./demo-server
go run . -demo -mode node -listen 127.0.0.1:8788 -data ./demo-node
```

打开 `http://127.0.0.1:8787` 或 `http://127.0.0.1:8788`。默认仅在回环地址运行的演示模式免登录；如需体验登录流程，在演示命令前设置 `EDGE_PASSWORD`（至少 12 个字符），用户名为 `admin`。新手图文教程另见 [新手完整使用教程](docs/QUICKSTART.zh-CN.md)，控制台内也有「使用帮助」。

## 架构与核心机制

- **源站管理容器（server）**：管理 Cloudflare Zone/Token、网站、WireGuard Peer 与节点身份、定时调度和故障熔断。通过修改每条原有 CNAME 的目标、代理状态和 TTL 切换入口，自身**不代理业务流量**。
- **前置机管理容器（node）**：主动通过 WireGuard 连接源站，拉取分配给本机的站点和证书配置，运行一个共享的 HTTPS **Pingap** 实例（`host` 网络，监听 80/443，按 Host 路由、限流、缓存及 Google Tag Gateway 路径转发），并配合 CrowdSec 容器与宿主机 nftables bouncer 封禁恶意 IP。
- **权限隔离**：两侧以 Docker Compose 部署，管理容器不挂载 Docker socket、非 privileged。宿主机原生 Go 助手（systemd 的 `edge-manager-host`）通过 `/run/edge-manager` 下的本地 Unix socket 执行受限的 WireGuard、Docker Compose、iptables 精确 ACL、nftables 和 CrowdSec 操作。
- **零改动底线资产**：源站现有业务容器和 `cloudflared` 保持原部署，安装器不会重启它们。业务回源走 WireGuard 直连指定私网 `IP:端口`。
- **热加载与重启边界**：Pingap 对路由、证书、限流插件支持热加载，但**新增/删除监听端口（例如首次添加网站从无 HTTPS server 变成新增 `servers.https`）必须重启进程**。节点助手在应用配置时会对比 `servers` 监听结构（忽略可热加载的 `locations` 列表），发生变化才自动执行 `docker compose restart pingap`；配置校验会先对 `candidate.toml` 执行 `pingap -t`，失败不覆盖线上 `managed.toml`。

## 端口、容器名与目录约定（部署前必读）

| 用途 | 监听地址 / 位置 | 说明 |
| --- | --- | --- |
| 源站管理面板 | `127.0.0.1:18787` | 仅源站回环，通过 SSH 本地转发访问，容器名 `edge-manager-server` |
| 源站节点同步接口 | `<源站WG_IP>:18788`（默认 `10.99.0.1:18788`） | 仅绑 WireGuard 私网 IP，供节点同步与心跳；每个 Peer 的 ACL 会自动放行 `SyncURL` 里的该端口 |
| 节点管理面板 | `<节点WG_IP>:18787` | 与源站面板统一使用 `18787`，只绑节点自己的 WG 私网 IP，容器名 `edge-manager-node` |
| 节点 Pingap 业务入口 | 公网 / 私网 `80`、`443` | `host` 网络监听，容器名 `edge-manager-pingap` |
| 节点 CrowdSec LAPI | `127.0.0.1:18080` → 容器 8080 | 容器名 `edge-manager-crowdsec`；避开常见被占用的 `8080` |

- **Compose 服务名与容器名**：服务名仍是 `manager`、`pingap`、`crowdsec`；`container_name` 分别为 `edge-manager-server`（源站）、`edge-manager-node` / `edge-manager-pingap` / `edge-manager-crowdsec`（节点）。因此 `docker compose exec -T crowdsec cscli ...` 等按服务名执行的命令保持不变。
- **代码目录与运行目录分开**：
  - 代码目录（如 `/data/edge-manager`）：`git clone` 的仓库，普通用户可读写。目录根下**没有**直接的 `compose.yml`，在代码目录直接运行 `docker compose stop` 会报 `no configuration file provided`。
  - 运行目录 `/opt/edge-manager`：安装器创建，`root` 所有、`0700` 权限（安全隔离，**不要 chmod 777 或 chown 放宽**），存放正式 `compose.yml`、`.env`、`data/state.json`、`join.json`、Pingap 数据与证书缓存。
- **权限操作习惯**：
  - `sudo cd` 不存在（`cd` 是 shell 内置命令）。普通用户进不去 `/opt/edge-manager` 时，用 `sudo` 加绝对路径读写（如 `sudo grep ... /opt/edge-manager/.env`）；需要执行 `docker compose` 时先 `sudo -i` 进入 root shell 再 `cd /opt/edge-manager`，用完 `exit`。
  - 若一定要在外面执行 `docker compose -f /opt/edge-manager/compose.yml`，必须同时加 `--project-directory /opt/edge-manager`，否则 Compose 会去当前目录找 `.env` 导致变量缺失报错。

---

## 完整部署与上线教程

### 0. 前置条件与 Git 准备

**两台机器要求**：
- Debian 系统，源站 Docker 使用 iptables 防火墙后端且存在 `DOCKER-USER` 链（`sudo iptables -S DOCKER-USER` 有输出）；源站建议已装 Docker 支持 `docker compose`。
- 源站云厂商安全组放行 WireGuard UDP 端口（示例 `58182/udp`）；前置机安全组放行 TCP `80/443`。SSH 端口务必保持可访问。
- 域名已托管在 Cloudflare，业务 CNAME 已存在并指向可用的 `<UUID>.cfargotunnel.com`（Tunnel 正常工作）。
- 准备每个 Zone 的两类 Token：① DNS 编辑 Token（建议官方「编辑区域 DNS」模板，含 Zone Read，用于改 CNAME 和查记录/建灰云 A 记录）；② 独立 DNS-01 Token（Zone Read + DNS Edit，签发泛域名证书）。Token 泄露过就先轮换再用。

**代码走 Git，不走手工打包**：
1. 本地改完代码确认测试通过（`go test ./...`、`node --check web/js/*.js`），提交并 `git push`。
2. 在源站和前置机上克隆/拉取到代码目录（示例 `/data/edge-manager`）：
   ```bash
   cd /data
   git clone git@github.com:TwoThreeWang/edge-manager.git
   cd edge-manager && git log -1 --oneline
   ```
   - VPS 拉私有仓库报 `Permission denied (publickey)`：给 VPS 生成 SSH 密钥并把公钥加为 GitHub 仓库 **Settings → Deploy keys** 的只读 key（长期方便在 VPS 上直接 `git pull`）；或从 Mac 用 `ssh -A` 转发 agent 登录 VPS 临时借用密钥。
   - 以后在 VPS 源码目录更新代码用 `git pull --ff-only`（仓库里不要有未提交的手动修改）。

### 1. 源站：停旧调度、备份并安装 server

若源站已有手工 `switch-route.sh` 之类的定时切换，**必须先停掉旧的 cron/systemd timer**，确保同一组 CNAME 只有一个写入者：

```bash
# 备份
sudo mkdir -p /root/edge-migrate-backup
sudo cp -a /etc/wireguard/wg0.conf /root/edge-migrate-backup/ 2>/dev/null || true
sudo cp /usr/local/bin/switch-route.sh /root/edge-migrate-backup/ 2>/dev/null || true
crontab -l | sudo tee /root/edge-migrate-backup/crontab.bak

# 记录业务容器状态和当前内网 IP（后面填回源地址参考）
docker ps --format 'table {{.Names}}\t{{.Status}}'
docker inspect -f '{{.Name}} -> {{range $k,$v := .NetworkSettings.Networks}}{{$k}}: {{$v.IPAddress}}  {{end}}' $(docker ps -q)

# 手动执行 crontab -e，把旧 switch-route.sh 相关行全部在行首加 # 注释
crontab -e
```

然后安装（若已有运行中的 `/etc/wireguard/wg0.conf` 会被复用，Endpoint 端口必须等于现有 `wg0` 的 `ListenPort`）：

```bash
cd /data/edge-manager
sudo ./scripts/install.sh server 203.0.113.10:58182 10.99.0.1/24
```

安装器保留现有 `wg0.conf` 与既有 Peer，新加 Peer 时自动避开已占用的隧道 IP（例如 `.2` 已占用则新节点分 `.3`），热加载 `wg set`，不重启 `wg-quick@wg0`；对托管 Peer 下发精确 ACL 链（`EMWG_...`），只放行同步端口与批准的业务回源 `IP:端口`。安装时还会创建专用回源网桥、启动 `edge-manager-host` 并打开 WireGuard zone 里的 `18788/tcp`。

**验证源站安装**：

```bash
docker ps --format 'table {{.Names}}\t{{.Status}}'   # 业务容器和 cloudflared Up 时长未重置
sudo docker ps --filter name=edge-manager            # edge-manager-server 稳定 Up
sudo ss -lntp | grep -E ':(18787|18788)\b'            # 127.0.0.1:18787 与 <WG_IP>:18788
sudo grep -o '"sync_url": *"[^"]*"' /opt/edge-manager/data/state.json  # 应为 :18788
sudo grep '^EDGE_PASSWORD=' /opt/edge-manager/.env    # 管理员初始密码（用户 admin）
```

在 Mac 建立 SSH 转发（源站面板在 `127.0.0.1:18787`）：

```bash
ssh -N -L 18787:127.0.0.1:18787 admin@203.0.113.10
```

浏览器打开 `http://127.0.0.1:18787`，用 `admin` 和上面的密码登录。源站面板只许回环监听，**不要**把 `18787` 映射到公网。

### 2. 在面板添加 Zone 和前置节点

**添加顺序固定**：先添加 Zone → 再添加前置节点 → 最后添加网站（面板在前置节点为空时会拦截“添加网站”并跳转节点页）。

1. **Cloudflare → 添加 Zone**：填写名称（建议主域名）、`Zone ID`、`DNS API Token`、`证书 DNS-01 Token`。每个不同 Zone 分别添加，Token 按 Zone 授权。
2. **前置节点 → 添加节点**：填节点名称、公网 IPv4、灰云辅助域名（自动创建或校验 DNS Only A 记录；若名字已存在但指向不同 IP 会中止）、辅助域名 Zone。点「生成加入配置」浏览器自动下载 `node-join.json`。
   - `node-join.json` 内含 WireGuard 私钥和节点 Token，生成时的 `server_url` 取自当前 `SyncURL`（例如 `http://10.99.0.1:18788`）。**如果在生成后又改了同步端口，已生成的加入包仍保留旧端口**：未接入的节点需在节点列表点「重新生成 JSON」（会撤销旧身份并生成新凭据），或删除重建节点后再下载。

### 3. 前置机安装 node

把 `node-join.json` 安全传到前置机并收紧权限（放在代码目录里也可以，`.gitignore` 和 `.dockerignore` 都已忽略它，但不要执行 `git clean -fdx`）：

```bash
chmod 600 ~/node-join.json
cd /data/edge-manager
sudo ./scripts/install.sh node ~/node-join.json
```

安装器会配置新 WireGuard、安装原生 bouncer、构建镜像并启动管理容器与 CrowdSec，等 `bouncers list` 里真正出现 `firewall` 注册行后才启动宿主机 `crowdsec-firewall-bouncer`（避免 LAPI 刚就绪但密钥尚未写库导致的启动失败竞态）。

**如果是替换已在跑手工服务的前置机（原地替换）**：
确认所有业务域名**已经全部切回 Cloudflare Tunnel**（此时停美西旧 Pingap 不影响访客），然后：

```bash
# 备份旧配置
sudo tar -czf /root/edge-cdn-config-backup.tar.gz -C /data/edge-cdn .env docker-compose.yml crowdsec pingap_data/conf 2>/dev/null || true

# 停旧手工 Compose（不删目录，留作回退备份）和旧 wg0，释放 80/443 并移走未托管 wg0.conf
cd /data/edge-cdn && sudo docker compose down
sudo systemctl stop wg-quick@wg0
sudo mv /etc/wireguard/wg0.conf /root/wg0.conf.manual-bak
sudo ss -lntp | grep -E ':(80|443|18080)\b' || echo "ports free"

# 在新节点 JSON 就位后执行安装（如 JSON 在代码目录 /data/edge-manager/node-join.json）
chmod 600 /data/edge-manager/node-join.json
cd /data/edge-manager
sudo ./scripts/install.sh node /data/edge-manager/node-join.json
```

安装完成后验证：
- `sudo wg show`：与源站 Endpoint 在几十秒内有最新握手，双向流量增长。
- `curl -i --max-time 5 http://<源站WG_IP>:18788/`：返回任意 HTTP 状态码（如 `401`/`405`）即隧道与同步端口正常。**注意端口必须是 `SyncURL` 里的那个端口**：同步 ACL 只放行 `SyncURL` 指定的端口，curl 其他未放行端口会被 ACL 静默 `DROP` 表现为超时。
- 源站控制台「前置节点」出现心跳在线。
- **Pingap 容器何时启动**：节点初次安装只先拉起 `manager` 和 `crowdsec`；`pingap` 在同步并应用网站配置后由宿主机助手通过 `pingap -t` 校验拉起。未分配网站时 `managed.toml` 里只有 HTTP server（监听 80），添加首个网站产生 `servers.https` 时新版本助手会自动重启 Pingap 绑上 443。

### 4. 打开节点控制台与密码说明

源站与节点密码相互独立，各自存在本机 `/opt/edge-manager/.env` 中，连续 5 次密码错误锁定来源 10 分钟。

- **节点面板直连转发（推荐从 Mac 直接 SSH 到美西，少绕一跳）**：
  ```bash
  ssh -p <节点SSH端口> -N -L 18788:10.99.0.2:18787 admin@<节点公网IP>
  # 本地浏览器打开 http://127.0.0.1:18788（远端目标端口是节点面板 18787）
  ```
  也可经源站中转：`ssh -N -L 18788:10.99.0.2:18787 admin@<源站IP>`（假设节点 WG IP 为 `10.99.0.2`）。节点管理界面只绑定自己的 WG 私网 IP `18787`，直接 curl 节点上的 `127.0.0.1:18787` 是不通的，要 curl 它的 WG IP。

忘记密码或轮换（只重建本机管理容器，重启后旧会话全部失效）：

```bash
sudo edge-manager-reset-password
sudo grep '^EDGE_PASSWORD=' /opt/edge-manager/.env
```

### 5. 添加网站与字段说明

源站「网站管理」→「添加网站」：

| 表单项 | 填写说明 |
| --- | --- |
| 业务域名 | 已有 Tunnel CNAME 的域名，如 `www.example.com` |
| 接入方式 | 「手动填写回源地址」填 `http://<源站容器私网IP>:<端口>`（如 `http://172.28.0.12:5007`），不改动容器网络，但容器重建 IP 变了需同步更新；「自动分配固定 IP」选运行中容器与端口，系统在运行时把业务容器 `docker network connect` 到专用网桥（**不重启容器**），约 15 秒检查恢复固定 IP，需 Docker 支持 `docker network connect --gw-priority`；也支持沿用已有固定 IP 网络 |
| Cloudflare Zone | 所属 Zone（每个域名的 Record ID 自动查找；原目标为已代理 `<UUID>.cfargotunnel.com` 时自动记录 Tunnel 目标，否则手动填） |
| 可用 / 首选前置机 | 至少勾选一个节点并设首选；切换和故障时优先用首选，再试其他勾选节点 |
| 非缓存探活路径 | 返回 **HTTP 200** 的轻量路径（不能填 404/重定向路径），源站探活会直连节点公网 IP 443 并带域名 SNI 验证整条链路 |
| 调度模式 | 新建默认「**固定 Cloudflare Tunnel**」（`cf`），保存不会切走线上 DNS；可选 `edge`（固定前置机）或 `auto`（按定时自动调度） |
| 切至 / 切回时间 | 默认 `19:30` / `00:30`（支持跨午夜），按 `Settings.Timezone`（默认 `Asia/Shanghai`）计算，仅在 `auto` 模式生效 |
| GA 第一方统计 | 可选 `G-...` / `GTM-...` / `AW-...` 等 ID 与独立非根测量路径（默认 `/mg`）。须保证网页条件加载脚本用的也是同一 `/mg` 路径并避免重复初始化；Pingap 不会自动改应用 HTML |
| 高级设置 | 每 IP 每 10 秒请求上限（默认 `200`，`0` 关闭）；静态缓存目录逗号分隔（如 `/assets/, /_next/static/`），留空则不缓存 |

**自动生成的 Pingap 行为与边界**：
- **回源与路由下发**：网站保存并分配给节点后，源站把回源 IP 加进该节点的精确 ACL 白名单；节点助手自动把回源 `/32` 加入节点 `wg0` 的 `AllowedIPs` 和 `ip route`（无需手改节点 `wg0.conf`）。同时会检查回源 IP 不与节点本地 Docker 网段/容器冲突。
- **证书（泛域名复用）**：按 Zone 账户分组 + 主域名 + ACME Token 合并签发一张 `*.主域名,主域名` 的 Let's Encrypt DNS-01 泛域名证书（`global_certificates` 按 SNI 匹配）。`domains` 字符串稳定，同一主域下新增一级子域名时 `MergeState` 保留原证书和 ACME 账户，不重复申请。`co.uk`/`com.br` 等双后缀按完整 Public Suffix List 正确识别，绝不向公共后缀申请证书；`a.b.example.com` 这类泛域名覆盖不到的深子域自动回退单独签精确证书。
- **缓存**：仅对显式填写的非根静态子路径（以 `/` 结尾，不与探活、GA 路径重叠）生效；`/` 根路径永不缓存。后端为节点磁盘目录 `/opt/pingap/cache`（通过 `directory` 查询参数设置 `max_size=4096mb` 磁盘预算与 `inactive=30d` 清理，站点间 `namespace` 隔离），单文件 `20MB`、`max_ttl` 30 天且 `check_cache_control = true`（尊重源站 `Cache-Control`）。
- **标识与请求头**：业务 location 响应返回 `X-Edge-Node: <节点名>`（中文等非 ASCII 按 UTF-8 百分号编码，可用它快速判断流量落在哪台节点）。回源请求显式写入真实 TCP 来源 `X-Forwarded-For` 和 `CF-Connecting-IP`（覆盖客户端伪造值）。GA 上游为 `<小写 tag id>.fps.goog:443`，保留原 Host/SNI 要求并禁用缓存。

> **关于保存后“当前入口”下方出现“等待节点同步”小字**：这是保存网站时写入的初始状态文案，只会在每次 `reconcile`（线路核对）完成后刷新；节点上报同步的接口只更新节点的 `Applied`/`Seen`/`Error`，不直接改这句文案。线路核对在**每 2 分钟全量巡检**、点击「**切换**」确认（立即同步执行一次）、或源站管理器重启时运行。在 `cf` 模式下核对成功会把它改成 `Cloudflare Tunnel`。所以判断“节点有没有同步上”请以节点日志和 `managed.toml` 内容为准，不要只看这句小字；想立刻刷新文案，在「切换」弹窗里保持当前模式点一次「确认切换」即可。

### 6. 切流前验收（保持 `cf` 模式，在 Tunnel 下零风险验证）

1. **回源直连验证（在美西执行）**：等节点同步后（通常 15～30 秒），
   ```bash
   ip route get <回源私网IP>                 # 应显示 dev wg0
   sudo wg show                              # AllowedIPs 应包含回源 /32
   curl -I --max-time 5 http://<回源IP>:<端口>/
   ```
2. **真实 HTTPS 绕过 DNS 验证（在 Mac 或任意机器执行）**：
   ```bash
   curl -I --resolve <业务域名>:443:<节点公网IP> https://<业务域名>/<探活路径>
   ```
   预期返回业务预期状态码（如 200）且响应头带 `x-edge-node`。再测 GA（若开启）：`curl -I --resolve <业务域名>:443:<节点公网IP> "https://<业务域名>/mg/gtag/js?id=<GA_ID>"` 返回 200。
3. **CrowdSec 与证书确认**：
   - 在美西 `cd /opt/edge-manager`（root shell）执行 `docker compose exec -T crowdsec cscli bouncers list`，确认 `firewall` 的 `Valid` 为 ✔、`systemctl is-active crowdsec-firewall-bouncer` 为 `active`。
   - 节点控制台 CrowdSec 页「采集指标」`Lines parsed` 随测试请求增长。
   - Pingap 日志里看到 `renew certificate success`（DNS-01 签发成功）；同名 `_acme-challenge` 在泛域名+裸域验证期间短暂出现两条 TXT 值属正常现象，完成后自动清理。
4. 源站面板该网站「更多」→「**HTTPS 探活**」通过后再进入切流步骤。

### 7. 三种调度模式与灰度上线

`mode` 有两种前端修改入口：网站表单里的「调度模式」下拉框（新建默认 `cf`，编辑保留原模式），以及首页/网站列表行的「**切换**」弹窗（改完点确认立即触发一次线路核对，不等巡检）。

| `mode` | 面板名称 | 行为 |
| --- | --- | --- |
| `cf` | 固定 Cloudflare Tunnel | 始终指向原 Tunnel CNAME（小黄云、TTL Auto），不管时间窗口。适合作为接入测试期的安全停车位 |
| `edge` | 固定前置机（需通过探活） | 不看时间窗口，立即按首选→备选节点做真实 HTTPS 探活，通过才 PATCH CNAME 到该节点灰云辅助域名（`proxied=false`、TTL 60）。手动切且全部探活失败时保持 Tunnel 并报错 |
| `auto` | 按定时自动调度 | 在 `[开始, 结束)` 窗口内优选前置机，窗口外回 Tunnel。前置机故障（重试 2 次）熔断回 Tunnel 后，本轮时间窗口通过 Latch 保持 Tunnel 不反复横跳；手动切换会清空 Latch |

**推荐上线节奏**：
1. 先把一个网站用「切换」改为「固定前置机」，在 Cloudflare 后台确认 CNAME 已变成灰云辅助域名，并用 `curl -sI https://<业务域名> | grep -i x-edge-node` 和浏览器实际测试验证（本地/递归 DNS 受 TTL 60 秒缓存影响，刚切完稍等片刻再测，以 CF 后台记录为准）。
2. 观察 30～60 分钟稳定后逐个迁移其余站点。全部验证通过再决定保持 `edge` 或改 `auto`。
3. **随时回退**：面板「切换」→「固定 Cloudflare Tunnel」即可立即改回原 Tunnel CNAME；即使管理端不可用，也可在 Cloudflare 网页后台手动改回 `<UUID>.cfargotunnel.com` 并开启 Proxied，Tunnel 与 `cloudflared` 全程未改动。

### 8. 旧手工方案收尾

新链路稳定运行 24～48 小时后再清理：
- 保持旧 `crontab` 中 `switch-route.sh` 全部注释，不再手动执行旧脚本的 `us`。
- 清理源站 `/etc/wireguard/wg0.conf` 里已无流量的旧手工 Peer（`10.99.0.2/32` 等非 `# edge-manager peer` 标记段）：先用 `sudo wg set wg0 peer <旧公钥> remove` 热移除，再编辑文件删对应旧 `[Peer]` 块，切勿删带 `# edge-manager peer` 的新块。
- 旧 `/data/edge-cdn` 目录和 `/root/wg0.conf.manual-bak` 等备份建议保留至少 1 个月再删除；旧灰云辅助域名 A 记录不再使用可删。

---

## 管理端安全说明

- 正式模式必须登录，安装器生成 36 位十六进制随机密码；自行设置的密码至少 12 个字符。
- 浏览器会话 Cookie 为 HttpOnly、SameSite=Strict，令牌摘要仅存服务端内存；30 分钟无操作或最长 12 小时到期，退出登录立即撤销，管理进程重启后全部会话失效。
- 状态修改要求同源请求与管理请求头；普通状态接口不返回 API Token 或节点待下载私钥；管理页禁缓存并限制第三方资源加载。
- 不要将管理端口暴露公网：源站只绑回环 `18787`，节点只绑自身 WG 私网 `18787`，统一走 SSH 本地转发或加密隧道访问。

## 日常代码增量升级（推荐）

已用 `install.sh` 完成首次安装后，日常只修改 Go/JS 代码**不要重跑全量安装器**（它每次会做 `apt-get update`、包检查、防火墙与 bouncer 配置重写并重启 bouncer）。改用增量脚本：

1. Mac 提交推送代码后，在 VPS 源码目录 `git pull --ff-only`。
2. **先升源站，再逐台升前置机**：
   ```bash
   cd /data/edge-manager
   git pull --ff-only

   # 源站：
   sudo ./scripts/upgrade.sh server
   # 前置机：
   sudo ./scripts/upgrade.sh node
   ```

`scripts/upgrade.sh` 行为与好处：
- 跳过 apt、防火墙和 bouncer 改动；用 BuildKit 模块缓存与 Go 编译缓存挂载（配合 `.dockerignore` 排除 `.git`）构建 `edge-manager:local` 镜像。
- 从镜像提取宿主机助手二进制，**只有与 `/usr/local/bin/edge-manager` 内容字节不一致时才替换并重启 `edge-manager-host`**；二进制未变则不碰宿主机 socket 服务。
- 用仓库的 `deploy/<角色>.compose.yml` 覆盖 `/opt/edge-manager/compose.yml`（所以端口/容器名等定制要改在仓库里提交，不要手改 `/opt` 的 compose）。
- 节点升级时在一个脚本进程里串行执行：先停止 `manager`、删除本地已应用版本标记 `data/node-applied.json`，再统一 `docker compose up -d` 拉起变更容器（避免多个 Compose 并发抢锁，也不用再手动删文件）。节点重启后立即重新渲染配置；只要监听结构没变，`serversChanged` 为假，Pingap 只热加载不重启，网站流量不中断；即便渲染失败也有 `pingap -t` 拦截，不会覆盖现有 `managed.toml`。
- 节点升级**不需要**提供 `node-join.json` 路径。只有以下情况才重新运行全量 `install.sh`：首次安装、新增系统 apt 依赖、修改了 `install.sh` 中的 systemd 单元模板、新增防火墙端口或重写 bouncer 配置模板。全量 `install.sh` 升级时会保留 `state.json`、`.env` 密码和 WG 密钥（节点全量命令为 `sudo ./scripts/install.sh node /路径/node-join.json`，同一 token 不会动隧道）。

## 节点控制台的 CrowdSec 页面

节点控制台（`<节点WG_IP>:18787`）可查看和操作以下安全信息。封禁策略、手动封禁和白名单作用于该节点全部网站；健康检查和回退策略应确保不误封源站探活与自身管理流量。

| 页面 | 可以查看或调整的内容 |
| --- | --- |
| 安全告警 | 最近 100 条本地告警（时间、来源、触发场景、事件数、是否返回关联决策），可直接封禁或加入白名单 |
| 当前封禁 | 最多 100 条本地非模拟 ban 决策（原因、来源、剩余时间），支持手动封禁或解封单个 IP；不含完整社区名单 |
| 运行日志 | 引擎 Docker 日志、宿主机 `/var/log/crowdsec-firewall-bouncer.log` 与 Pingap JSON 访问日志（每次最多 200 行，支持筛选与暂停自动刷新） |
| 采集指标 | 本机 `cscli metrics` 输出；访问日志有记录但没告警时先看读取量和解析量 |
| 白名单 | 本地 `edge-manager` 名单支持 IPv4/IPv6，期限 1 天、7 天或永久；添加前确认 IP 可信，可能同时解除已有封禁 |
| 封禁策略 | 自动单 IP 与手动封禁分别可选 15 分钟～7 天；通过 `profiles.yaml.local` 管理并先跑 `crowdsec -t` 校验，失败恢复原文件。不提供任意 YAML/规则/命令编辑 |

命令行核对（在美西 root shell 且 `cd /opt/edge-manager` 下）：

```bash
docker compose exec -T crowdsec cscli bouncers list
docker compose exec -T crowdsec cscli metrics
docker compose exec -T crowdsec cscli explain --log "一条访问日志原文" --type pingap
```

## 故障排查速查表

| 现象 | 原因与处理 |
| --- | --- |
| `listen tcp 127.0.0.1:8787: bind: address already in use` | 宿主机回环已有进程占用 8787。当前版本源站面板已改用 `18787`；确认 `/opt/edge-manager/compose.yml` 的 `-listen` 为 `127.0.0.1:18787`，用 `sudo ss -lntp` 查占用者（不要随便 kill 陌生业务进程），再重跑 `upgrade.sh server` 或同步 compose 后 `docker compose up -d` |
| `docker compose` 报 `no configuration file provided` | 在代码目录 `/data/edge-manager` 执行了 compose。改在 root shell 下 `cd /opt/edge-manager` 执行，或同时加 `-f` 与 `--project-directory /opt/edge-manager` |
| `cd /opt/edge-manager` 报 `Permission denied` / `sudo: cd: command not found` | `/opt` 是 root `0700` 保护目录属正常设计；用 `sudo` 加绝对路径操作，或 `sudo -i` 进 root 后再 `cd` |
| `curl 源站WG_IP:旧端口` 超时（timeout 而非 refused） | `EMWG` 精确 ACL 只放行 `state.json` 里 `SyncURL` 端口，访问其他端口会被 DROP。先用 `sudo grep sync_url .../state.json` 和源站 `ss -lntp` 对齐端口（当前同步为 `18788`） |
| 面板 HTTPS 探活报 `dial tcp <节点公网IP>:443: connection refused` | 请求已到达节点公网，但节点 443 未监听：查 `sudo docker ps -a` 看 Pingap 是否 Up/Restarting、`sudo ss -lntp \| grep :443`、`docker logs edge-manager-pingap`。新版本已支持监听器变化自动重启 Pingap；临时恢复可在节点 `docker compose restart pingap`（证书与配置已在磁盘上时几秒恢复） |
| 不确定配置本身是否有错 | 在美西 root shell 的 `/opt/edge-manager` 下手动跑只读校验拿详细错误行（`-t` 不启动进程，不影响线上）：`docker compose run --rm --no-deps pingap pingap -c /opt/pingap/managed.toml -t`（不要只看 Go 助手省略 stderr 后的概括报错） |
| 安装节点最后报 `crowdsec-firewall-bouncer.service` failed，且 `cscli bouncers list` 为空 | 旧版安装脚本在 `firewall` 密钥写库前抢跑启动 bouncer（`dc53436` 起脚本已改为等 `firewall` 行出现再启动）。恢复：root shell 下 `docker compose restart crowdsec && sleep 20 && systemctl restart crowdsec-firewall-bouncer`，再查 `is-active` 与 `bouncers list`；仍失败看 `sudo journalctl -u crowdsec-firewall-bouncer -n 30 --no-pager` |
| `docker compose up` 卡在 `Container ... Recreated` 不动 | 多半有另一个 `install.sh` / `docker compose` 进程还在跑或持锁。按一次 Ctrl+C 退出等待客户端，执行 `ps aux \| grep -E 'docker compose\|install.sh' \| grep -v grep` 找出残留进程结束它，再用 `sudo docker ps -a` 看容器是否其实已 Up，未 Up 时 `sudo docker start <容器名>` 拉起 |
| 已切灰云但 `curl` 还没看到 `x-edge-node` | 递归 DNS / 本机缓存 TTL（切灰云 60 秒）未过期。以 Cloudflare 后台该 CNAME 实际内容为准，或用 `curl --resolve` 直连节点 IP 验证 |
| `git clone` 报 `Permission denied (publickey)` | VPS 上没有授权私钥。配只读 Deploy Key 到 GitHub 仓库 Settings → Deploy keys，或复制已有授权私钥到 `~/.ssh/id_ed25519`（`chmod 600`），或从 Mac 用 `ssh -A` 登录后拉取 |
| `scp` 自定义端口 | `scp` 用大写 `-P`（如 `scp -P 28411 file user@ip:/tmp/`），不要与 `ssh -p` 小写混淆 |

## 固定回源网络补充

安装源站时自动创建无网段冲突的专用桥接网络（默认从 `10.200.0.0/24` 起选），静态地址与 Docker 动态池分离。管理端按 Compose 项目/服务/副本身份（或容器名）恢复已分配静态 IP，不改写原业务 Compose 文件。选「自动分配固定 IP」会在运行时把业务容器接入专用网络；需在代码/Compose 层固化连接时，可从控制台「回源网络」页面复制示例。删除网站时保留容器现有网络连接以免误断业务。

## 源码目录

- `main.go`：运行模式入口（server / node / host / init-origin-network 等）。
- `internal/app`：启动、路由、接口、线路核对与调度器；`internal/api` JSON 编解码；`internal/auth` 认证会话与同源校验。
- `internal/store`：数据模型、校验与 JSON 原子持久化；`internal/cloudflare`：CF DNS 记录查询与幂等 PATCH；`internal/scheduler`：HTTPS 探活与时间窗口。
- `internal/origin`：回源固定 IP 规划与容器绑定；`internal/node`：加入包、配置同步与运行时；`internal/pingap`：Pingap TOML 渲染与 ACME 状态合并；`internal/security`：安全日志/策略；`internal/host`：通过 Unix socket 提供受限宿主机操作与 ACL。
- `web/`：内嵌前端静态资源，编译进同一个二进制（改前端后需重新编译镜像才生效）。
- `deploy/`：两个角色的 Compose 模板；`scripts/`：`install.sh`（首次安装/全量对齐）、`upgrade.sh`（日常增量升级）、`reset-password.sh`；`Dockerfile` 与 `.dockerignore`（构建缓存优化与上下文裁剪）。

## 验证与上线前测试清单

在提交代码前运行：

```bash
go test -race ./...
go vet ./...
for script in web/js/*.js; do node --check "$script" || exit 1; done
bash -n scripts/install.sh
bash -n scripts/upgrade.sh
bash -n scripts/reset-password.sh
```

测试服务器承载生产流量前仍需逐项真实验收：
1. `wg show` 握手正常，新节点直连指定源站回源 `IP:端口` 成功，未授权端口/其他内网地址被 ACL 拦截。
2. 重载 firewalld、重启 Docker/主机后确认精确 ACL、NAT 转发与 CrowdSec nftables 规则仍生效且业务端口未意外暴露。
3. `pingap -t` 通过、泛域名证书真实签发与续期正常、多网站不同 Host 同时可访问、增删监听配置后自动重启生效。
4. `cscli explain` / `cscli metrics` 确认 JSON 访问日志解析成功，并用备用测试 IP 验证 nftables 实际封禁和解封（勿拿自己当前 SSH 来源 IP 盲试）。
5. 测量路径 `/mg` 下通过 Tag Assistant 验证 Google 请求与事件，避免页面重复加载统计脚本。
6. 用测试域名验证定时切换、故障熔断、跨 Zone 部分失败重试，以及回切 Tunnel 后 TTL 缓存对客户端感知的影响。
