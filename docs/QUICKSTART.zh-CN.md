# Edge Manager 新手使用教程

Edge Manager 把源站网站的访问入口在 Cloudflare Tunnel 与自有前置机之间切换。服务端管理网站、DNS、WireGuard 和回源网络，节点端运行 Pingap、CrowdSec 和 nftables 封禁器。

> 当前为开发版。请先使用测试域名、测试前置机完成安装、真实 HTTPS 探活与故障回退验证。下文所有公网 IP、域名和用户名均为示例，请替换为自己的信息。

## 1. 准备工作

- 一台 Debian 源站，运行现有业务 Docker 容器及 Cloudflare Tunnel。
- 一台或多台 Debian 前置机，拥有可访问的公网 IPv4。
- 已在 Cloudflare 管理的域名，已有指向 Tunnel 的业务 CNAME。
- 源站 Docker 使用 iptables 防火墙后端，存在 `DOCKER-USER` 链。
- 两侧具备 SSH 登录及 sudo 权限。源站安全组允许 WireGuard UDP 端口（默认 51820），前置机安全组允许 TCP 80/443。

将同一版本的项目源码复制到每台机器，例如复制到用户家目录下的 `edge-manager`。可以在自己的电脑使用 `scp -r edge-manager admin@203.0.113.10:~/edge-manager` 上传源站，再将示例 IP 换成前置机 IP 上传节点。当前没有发布版在线安装地址时，使用源码目录执行安装脚本即可。

## 2. 安装服务端并打开控制台

登录源站后执行：

```bash
cd ~/edge-manager
sudo ./scripts/install.sh server 203.0.113.10:51820 10.99.0.1/24
```

第一个参数是源站公网 Endpoint，第二个参数是 WireGuard 私网地址（须为私有 IPv4 /24）。安装器会安装 WireGuard、firewalld 和管理程序，并创建专用 Docker 回源网络。如果已经存在兼容的 WireGuard 配置，将保留原配置。

查看服务端管理密码：

```bash
sudo grep '^EDGE_PASSWORD=' /opt/edge-manager/.env
```

管理用户名是 `admin`。在自己的电脑打开一个终端并保持 SSH 隧道运行：

```bash
ssh -N -L 8787:127.0.0.1:18787 admin@203.0.113.10
```

在浏览器打开 [http://127.0.0.1:8787](http://127.0.0.1:8787) 登录。控制台的「使用帮助」包含安装和接入指引。

### 登录、安全与密码重置

正式部署使用独立管理员登录页。用户名是 `admin`，每台服务器的安装器生成不同的随机密码。源站登录密码和节点登录密码分别在对应服务器的 `/opt/edge-manager/.env` 中。

连续 5 次密码错误将限制同一来源 10 分钟。会话 30 分钟无操作后到期，最长有效 12 小时。使用完控制台，点击右上角「退出登录」。

忘记密码时，先 SSH 登录对应服务器，然后执行：

```bash
sudo edge-manager-reset-password
sudo grep '^EDGE_PASSWORD=' /opt/edge-manager/.env
```

密码重置命令由新版安装器安装，它生成新的随机密码并重建管理容器，旧会话全部失效。源站控制台应通过 SSH 本地转发访问，节点通过 WireGuard 私网或 SSH 转发访问，不开放管理端口到公网。

## 3. 添加 Cloudflare Zone

1. 登录 Cloudflare 控制台，进入目标域名的概览页并复制 Zone ID。
2. 创建限定到该 Zone 的 DNS 编辑 API Token，用于修改业务 CNAME 和创建节点辅助 A 记录。
3. 单独创建用于 DNS-01 验证的 Token，授权该 Zone 的 DNS Edit 与 Zone Read。
4. 在 Edge Manager 的「Cloudflare」页面点击「添加 Zone」，输入名称、Zone ID 和两类 Token。

已有业务 CNAME 应保持可用的 Cloudflare Tunnel。每个节点另用一个 DNS Only 辅助域名，例如 `west.edge.example.com`，不应与业务域名重复。系统会创建或校验该辅助 A 记录。

## 4. 创建前置节点并使用 JSON

打开源站控制台的「前置节点」，填写名称、公网 IPv4、辅助域名和所属 Zone。完成后浏览器会下载 `node-join.json`。

加入包包含本节点的 WireGuard 私钥、预共享密钥、源站地址与同步凭据，切勿在多个节点之间共用，也不要上传至公开仓库。

### 4.1 将文件上传至前置机

在自己的电脑执行（按实际下载位置、SSH 用户名与节点 IP 修改）：

```bash
scp ~/Downloads/node-join.json admin@203.0.113.20:~/node-join.json
```

### 4.2 在前置机安装

登录这台前置机，确保已复制相同版本的源码目录，然后运行：

```bash
cd ~/edge-manager
chmod 600 ~/node-join.json
sudo ./scripts/install.sh node ~/node-join.json
```

脚本将配置宿主机 WireGuard，安装 Pingap、CrowdSec、防火墙封禁器和节点管理程序。安装成功后，回到源站控制台刷新「前置节点」，查看是否出现心跳在线。每个前置机有独立的管理密码，查看方式同源站，在该机上读取 `/opt/edge-manager/.env`。

### 4.3 加入 JSON 遗失

- 新版本创建且未成功接入的节点，在列表中点击「下载 JSON」可以重新下载。
- 早期版本创建但从未连接的节点，若列表显示「重新生成 JSON」，点击后确认重置。旧身份被撤销，新文件生成，使用新文件执行上面的安装命令。若先前已在该节点尝试安装，脚本可以在同一节点 ID 下使用新凭据重新接入。
- 已成功接入的节点，服务端会清除待下载的私钥副本。它不提供原始私钥重新下载。如需更换机器，请先将相关网站切换至 Cloudflare 或其他可用节点，再解除分配、停用、退役旧节点并创建新节点。

完成连接后，妥善删除或离线保管电脑和节点上完整的加入文件；节点运行所需的密钥已写入其本地 WireGuard 配置。

## 5. 添加网站与固定 IP 回源

打开「网站管理」，点击「添加网站」。

1. 输入已有的业务域名，例如 `www.example.com`。
2. 接入方式默认选择「自动分配固定 IP」。选中业务容器，填写它的内部监听端口（例如 8080）和 HTTP/HTTPS 协议。
3. 固定 IP 可选择自动分配或指定静态地址池内的空闲地址。同一容器的多个网站会复用已分配的 IP。
4. 选择 Cloudflare Zone、首选前置机及可用节点。若已有正常的 Tunnel CNAME，服务端可自动识别原 Tunnel 目标，否则手动填写。
5. 填写非缓存探活路径，例如 `/health`，该路径应返回 HTTP 200。
6. 选择调度模式并设置调度时间。新建网站默认「固定 Cloudflare Tunnel」，保存不会切走线上 DNS；验证通过后可改为「按定时自动调度」（默认北京时间 19:30 到次日 00:30 走前置节点，其余时间走 Tunnel）或「固定前置机」。GA 第一方统计、限流和缓存可按需配置。
7. 保存后等待节点同步。首页选择刚添加的网站，点击「检测」，确认 HTTPS 探活通过后再切换。

### 已经有固定 IP 网络

选择「沿用现有固定 IP 网络」，从容器网络中选择已在 Docker 中声明静态地址的网络。在该模式下系统验证原地址与容器身份，业务 Compose 仍负责恢复静态网络；这适合已有部署。旧站点的手动回源和动态 IP 跟踪仍可使用，也可以通过编辑网站迁移到新的固定 IP 模式。

### 系统如何自动分配和恢复

安装时自动选择与宿主机 IPv4 路由及 Docker 网络不冲突的 `/24` 网段，默认从 `10.200.0.0/24` 开始选择；若重名会创建不同名称的专用网络。低半区供固定 IP 分配，高半区为 Docker 动态分配池，实际范围在「回源网络」页面显示。系统仅对项目专用网络自动连接业务容器，并尽量保留其原有默认网关与原有网络。

普通容器重启时 Docker 会重新使用其声明的静态地址。容器被重新创建后，Edge Manager 约每 15 秒按 Compose 项目、服务和副本身份（独立容器使用名称）检查并恢复专用网络和原地址。容器暂时停机、地址冲突或网络不匹配时，标记回源不可用并尝试回退至 Tunnel。系统在运行时连接网络，业务 Compose 文件不需要自动改写。

Docker 较旧或容器需要在管理端离线时立即获得地址时，可在「回源网络」查看固定 IP 的持久化 Compose 示例，保留原有网络并追加专用外部网络。示意如下（服务名、网络名和 IP 都应替换；网关优先级需 Docker/Compose 支持）：

```yaml
services:
  web:
    networks:
      default: {}
      edge_origin:
        ipv4_address: 10.200.0.10
        gw_priority: -1
networks:
  edge_origin:
    external: true
    name: edge-origin
```

不要将其它应用手动接入专用静态地址池后占用已分配地址。删除站点时系统保留容器与其现有网络连接，避免误断正在运行的业务；容器被移除且没有其它网站保留该地址后，才可重新分配。

## 6. 线路切换与前置机管理

- **自动调度** 根据所设时区及时间窗口判断，优先使用首选节点，再尝试其他分配的节点。
- **固定 Cloudflare Tunnel** 手动切回 Cloudflare，保留现有 CNAME 记录。
- **固定前置机** 指定优先节点并进行真实 HTTPS 探活，失败时不将 DNS 切至未通过验证的入口。

DNS 记录成功更新后，客户端的 DNS 缓存可能仍在 TTL 有效期内。不要仅凭控制台的 CNAME 状态判断所有访客已切换。

管理端关闭或网络中断时，节点会保留最近一次已应用配置。源站的调度程序负责回退，节点状态和日志通过本地管理端查看。

## 7. 打开节点控制台并管理 CrowdSec

节点控制台绑定 WireGuard 私网地址（示例 10.99.0.2:18787，与源站面板统一使用 18787 端口）。如果你的电脑不在该私网，可以通过源站 SSH 转发：

```bash
ssh -N -L 8788:10.99.0.2:18787 admin@203.0.113.10
```

浏览器打开 [http://127.0.0.1:8788](http://127.0.0.1:8788)，用该节点自己的 admin 密码登录。在 CrowdSec 页面可查看告警、当前封禁、检测引擎日志、nftables 封禁器日志、Pingap 访问日志、采集指标，配置白名单、封禁与解封、自动封禁时长。封禁策略作用于该前置节点承载的所有网站。

## 8. 常见问题

| 现象 | 排查方法 |
| --- | --- |
| 节点没有心跳 | 检查加入文件、WireGuard UDP 安全组、`sudo wg show` 的握手时间、源站 Endpoint。 |
| 控制台无法打开 | 保持 SSH 转发运行，检查服务监听端口和 `/opt/edge-manager/.env` 的管理密码。 |
| 添加网站时没有容器 | 确认容器在源站运行，使用可接入的桥接网络，检查宿主机助手。宿主机模式应用可手动配置私网端口。 |
| 固定 IP 接入失败 | 检查「回源网络」地址是否冲突，Docker 的 `network connect --gw-priority` 支持情况，业务容器内部端口。若已有固定网络选择兼容模式。 |
| 前置机 HTTPS 探活失败 | 检查证书签发 Token、PINGAP 配置、应用探活路径和源站 WireGuard 路由。 |
| 发现误封 | 节点 CrowdSec 页面搜索 IP 并解封，必要时添加可信固定 IP 到白名单。 |

辅助命令（在相应服务器上运行）：

```bash
sudo wg show
sudo systemctl status edge-manager-host --no-pager
cd /opt/edge-manager
sudo docker compose ps
sudo docker compose logs --tail=100 manager
```

保护 `/opt/edge-manager/data/state.json`、管理密码、WireGuard 配置及加入文件，不要将其提交到开源仓库。真实生产接入前，使用测试域名完成节点重启、业务容器重建、HTTPS 探活、DNS 回退及原生 nftables 封禁的集成验证。

相关参考：[Docker 静态网络接入](https://docs.docker.com/reference/cli/docker/network/connect/)、[Compose 网络配置](https://docs.docker.com/compose/how-tos/networking/)、[Cloudflare DNS API](https://developers.cloudflare.com/api/dns/records/methods/edit/)。
