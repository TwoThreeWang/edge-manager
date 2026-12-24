"use strict";

function guideCode(command) {
  return `<div class="guide-command"><pre>${esc(command)}</pre><button type="button" class="quiet" data-action="guide-copy" data-id="${esc(command)}">复制</button></div>`;
}
function nodeInstallGuide(node) {
  const ip = node?.ip || "203.0.113.20";
  return `<div class="guide-step"><h3>1. 将加入文件上传到前置机</h3><p>在你自己的电脑执行以下命令，使用服务器实际登录用户名，替换下载文件的位置。</p>${guideCode(`scp ~/Downloads/node-join.json admin@${ip}:~/node-join.json`)}<h3>2. 登录前置机并安装</h3><p>提前将与源站相同版本的 Edge Manager 源码目录复制到这台 Debian 机器，例如放在 ~/edge-manager。</p>${guideCode("cd ~/edge-manager\nchmod 600 ~/node-join.json\nsudo ./scripts/install.sh node ~/node-join.json")}<h3>3. 查看接入状态</h3><p>安装完成后，回到服务端的前置节点列表刷新，等待 WireGuard 心跳在线。再从服务端添加网站并分配至此节点。</p><p>加入文件内含私钥与连接凭据。首次连接前可以重新下载；连接后服务端会清除待下载的密钥副本。不要公开分享此文件。</p></div>`;
}
function helpView() {
  const node = info.mode === "node";
  return (
    header("使用帮助", "从安装到多网站接入，按顺序完成即可。") +
    `<div class="guide-layout"><div class="panel guide-index"><div class="panel-head"><h2>目录</h2></div><div class="guide-index-list">${[
      ["intro", "系统如何工作"],
      ["server-install", "安装源站"],
      ["cloudflare", "准备 Cloudflare"],
      ["node-install", "连接前置机"],
      ["sites-help", "添加网站"],
      ["switch-help", "线路切换"],
      ["security-help", "安全与排错"],
    ]
      .map(
        ([id, title]) =>
          `<button class="quiet" type="button" data-action="guide-jump" data-id="${id}">${title} ${icon("right", 14)}</button>`,
      )
      .join("")}</div></div><article class="panel guide-content">
    <section id="intro"><h2>系统如何工作</h2><p>Edge Manager 负责将网站在 Cloudflare Tunnel 与自有前置机之间切换。源站运行原有业务容器，前置机通过 WireGuard 私网访问源站。日常用 Cloudflare，晚高峰可按计划切到自有节点，并在验证失败时回退。</p><div class="guide-flow"><span>${icon("visitor")} 访客</span>${icon("right")}<span>${icon("accounts")} Cloudflare 或前置机</span>${icon("right")}<span>${icon("stack")} 源站业务</span></div><p>准备两台 Debian 服务器、一个已有的 Cloudflare 托管域名和正常工作的 Tunnel CNAME。源码尚需从项目仓库或发布包取得，安装器在各自服务器上运行。</p></section>
    <section id="server-install"><h2>安装源站管理端</h2><ol><li>把项目源码复制到源站并登录 SSH。</li><li>执行以下命令，将示例公网 IP 替换为源站真实 IP。</li></ol>${guideCode("cd ~/edge-manager\nsudo ./scripts/install.sh server 203.0.113.10:51820 10.99.0.1/24")}<p>云服务器安全组需要允许 WireGuard UDP 51820。安装器会创建专用回源 Docker 网络并保留已有业务网络。</p><p>在源站读取管理密码（用户名为 admin）。</p>${guideCode("sudo grep '^EDGE_PASSWORD=' /opt/edge-manager/.env")}<p>在自己的电脑开启 SSH 隧道，随后用浏览器打开 http://127.0.0.1:8787。</p>${guideCode("ssh -N -L 8787:127.0.0.1:18787 admin@203.0.113.10")}</section>
    <section id="cloudflare"><h2>准备 Cloudflare</h2><ol><li>确认网站原有 CNAME 指向 Tunnel，且正常访问。</li><li>在 Cloudflare 控制台找到域名的 Zone ID。</li><li>创建仅对此 Zone 授权的 DNS 编辑 Token，并创建单独用于证书 DNS-01 验证的 Token。证书 Token 应具备该 Zone 的 DNS 写入与 Zone 读取权限。</li><li>在 Edge Manager 的 Cloudflare 页面添加 Zone，填写两类凭据。</li></ol>${node ? "" : action("打开 Cloudflare 设置", "nav", "accounts")}</section>
    <section id="node-install"><h2>连接前置机</h2><p>服务端的「添加节点」需要节点名称、节点公网 IPv4，以及灰云辅助域名（例如 west.edge.example.com）。系统会为节点配置 WireGuard 及辅助 DNS A 记录。</p>${nodeInstallGuide()}<h3>找不到加入 JSON 怎么办？</h3><p>节点从未成功接入时，可以从节点列表再次下载。旧版本已经丢失的加入包可点击「重置」，系统会撤销旧身份并生成新文件；已接入的节点不提供私钥重复下载。若旧节点已失联，先将网站切回 Cloudflare，再按退役、新建节点的流程迁移。</p>${node ? "" : action("打开前置节点列表", "nav", "nodes")}</section>
    <section id="sites-help"><h2>添加网站与固定 IP 回源</h2><ol><li>点击「添加网站」，输入已有的业务域名。</li><li>接入方式选择「自动分配固定 IP」，选择正在运行的业务容器和内部端口。固定 IP 可以自动选择或手动指定。</li><li>已有专用固定 IP 网络时，选择「沿用现有固定 IP 网络」，系统会读取容器实际的静态地址。</li><li>选择 Cloudflare Zone、可用节点、首选节点与探活路径。探活路径应返回 HTTP 200。</li><li>填好调度时间并保存。若使用 Google 第一方统计，展开 GA 设置，填写 Google tag ID 与实际测量路径。</li></ol><p>管理端自动接入、跟踪并在容器重建后恢复固定 IP。需要在业务 Compose 中固化连接时，可从回源网络页面查看配置示例。原应用需监听容器可访问的端口。</p>${node ? "" : action("打开回源网络", "nav", "network")}</section>
    <section id="switch-help"><h2>测试与切换线路</h2><p>在首页选中网站，先点击「检测」，确认前置机能通过真实 HTTPS 探活，再点击「切换线路」。自动调度按设置的时区工作，固定模式用于手动验证。DNS 切换会修改原有 CNAME，客户端缓存仍需等待 TTL 生效。</p><p>若前置机故障，系统会尝试切回 Cloudflare。切换前确认源站 Tunnel 本身仍可访问。</p></section>
    <section id="security-help"><h2>安全与常见问题</h2><h3>登录与忘记密码</h3><p>正式部署默认需要 admin 登录，每台服务器初始密码独立生成。连续 5 次密码错误限制登录 10 分钟，30 分钟无操作或最长 12 小时后需要重新登录。退出登录会立即销毁当前会话。</p><p>若忘记密码，请在对应服务器通过 SSH 执行以下命令，重置后查看新密码。</p>${guideCode("sudo edge-manager-reset-password\\nsudo grep '^EDGE_PASSWORD=' /opt/edge-manager/.env")}<h3>如何访问节点控制台？</h3><p>通过 WireGuard 私网的节点地址与端口 18787 访问。也可在电脑上通过源站 SSH 转发（将示例地址替换为实际节点地址）。</p>${guideCode("ssh -N -L 8788:10.99.0.2:18787 admin@203.0.113.10")}<p>浏览器打开 http://127.0.0.1:8788，节点密码保存在它自己的 /opt/edge-manager/.env。</p><h3>节点长期等待接入</h3><p>确认加入文件对应当前节点，源站 UDP 端口可达，前置机能主动连接。检查 WireGuard 握手和管理服务日志。</p>${guideCode("sudo wg show\ncd /opt/edge-manager\nsudo docker compose logs --tail=100 manager")}<h3>固定 IP 回源失败</h3><p>确认容器正在运行、端口正确，原网络与 WireGuard 路由无冲突。如果 Docker 版本不支持连接网络时设置网关优先级，升级 Docker 或通过业务 Compose 持久化固定 IP 后选择已有网络。</p><h3>CrowdSec 如何查看与解封？</h3><p>打开节点控制台 CrowdSec 页面，按安全告警、当前封禁、运行日志、采集指标、白名单和封禁策略逐项检查。节点的封禁作用于本机代理的网站。</p>${node ? action("打开 CrowdSec", "nav", "security") : ""}</section>
  </article></div>`
  );
}
async function helpAction(kind, id) {
  if (kind === "guide-jump")
    document.getElementById(id)?.scrollIntoView({ block: "start" });
  if (kind === "guide-copy") {
    let copied = false;
    try {
      await navigator.clipboard.writeText(id);
      copied = true;
    } catch {
      const ta = document.createElement("textarea");
      ta.value = id;
      ta.setAttribute("readonly", "");
      ta.className = "copy-buffer";
      ($("modal").open ? $("modal") : document.body).append(ta);
      ta.select();
      copied = document.execCommand("copy");
      ta.remove();
    }
    for (const button of document.querySelectorAll(
      '[data-action="guide-copy"]',
    )) {
      if (button.dataset.id !== id) continue;
      button.textContent = copied ? "已复制" : "复制失败";
      setTimeout(() => {
        if (button.isConnected) button.textContent = "复制";
      }, 2000);
    }
    if (!$("modal").open)
      notify(copied ? "命令已复制" : "请手动选中命令并复制", !copied);
  }
}
