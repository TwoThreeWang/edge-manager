function live(n) {
  return (
    !n.disabled &&
    n.seen &&
    !n.seen.startsWith("0001") &&
    Date.now() - new Date(n.seen).getTime() < 180000 &&
    !n.error
  );
}
function routeStatus(site, nodes) {
  const route = currentRoute(site, nodes);
  const glyph =
    route.type === "cf"
      ? "accounts"
      : route.type === "edge"
        ? "nodes"
        : "alert";
  return `<span class="route-label ${route.type}">${icon(glyph, 16)}${esc(route.name)}</span>`;
}
function siteTable(sites, compact = false) {
  const nodes = info.state.nodes || [];
  const rows = sites.map(
    (s) => `<tr>
    <td><button class="site-name" type="button" title="编辑网站" data-action="site-edit" data-id="${esc(s.id)}"><span class="site-icon">${icon("sites", 17)}</span><span><strong>${esc(s.domain)}</strong><small class="mono">${esc(s.origin)}</small>${s.origin_mode ? `<small>${esc(s.origin_mode === "managed" ? "固定 IP · 自动" : "固定 IP · 已有网络")}</small>` : ""}</span></button></td>
    <td>${routeStatus(s, nodes)}<small class="${routeIssue(s) ? "route-warning" : ""}">${esc(s.message || "等待同步")}</small></td>
    <td>${s.mode === "auto" ? `<span class="mono">${esc(s.start)}–${esc(s.end)}</span><small>自动调度</small>` : esc(s.mode === "cf" ? "固定 Cloudflare" : "固定前置机")}</td>
    ${compact ? "" : `<td>${s.ga_id ? status("已配置") + "<small>" + esc(s.ga_path) + "</small>" : status("未启用", "unknown")}</td>`}
    <td><div class="action-set">${action("切换", "switch", s.id)}${compact ? action("编辑", "site-edit", s.id, "quiet") : action("更多", "site-actions", s.id, "quiet")}</div></td></tr>`,
  );
  return sites.length
    ? table(
        compact
          ? ["网站 / 回源", "当前入口", "调度", "操作"]
          : ["网站 / 回源", "当前入口", "调度", "GA 第一方", "操作"],
        rows,
      )
    : empty(
        "尚未添加网站",
        "选择 Cloudflare Zone 和前置节点后，创建第一个站点。",
      );
}
function stats(items) {
  return `<div class="summary">${items.map(([t, v, d]) => `<div class="summary-item"><small>${esc(t)}</small><strong>${esc(v)}</strong><span class="detail">${esc(d)}</span></div>`).join("")}</div>`;
}
function eventList(events, limit = events.length) {
  if (!events.length)
    return empty("暂无事件", "配置修改和切换结果会显示在这里。");
  return `<div class="events">${events
    .slice(0, limit)
    .map(
      (e) =>
        `<div class="event"><time class="mono">${esc(fmtTime(e.time))}</time><div class="event-domain">${icon(/失败|故障|熔断|不可用/.test(e.message) ? "alert" : "clock", 16)}<strong>${esc(e.site || "系统")}</strong></div><div class="event-text">${esc(e.message)}</div></div>`,
    )
    .join("")}</div>`;
}
function serverView() {
  const s = info.state,
    sites = s.sites || [],
    nodes = s.nodes || [],
    accounts = s.accounts || [];
  switch (page) {
    case "network":
      return originNetworkView();
    case "help":
      return helpView();
    case "overview": {
      const online = nodes.filter(live).length;
      const routes = sites.map((site) => currentRoute(site, nodes));
      const edge = routes.filter((route) => route.type === "edge").length;
      const cloud = routes.filter((route) => route.type === "cf").length;
      return (
        header(
          "运行概览",
          "查看网站访问线路与节点运行状态。",
          action("+ 添加网站", "site-add", "", "primary"),
        ) +
        stats([
          [
            "接入网站",
            sites.length,
            `${routes.length - edge - cloud} 个入口待确认`,
          ],
          ["节点心跳在线", `${online} / ${nodes.length}`, "最近 3 分钟"],
          ["前置节点入口", edge, `${cloud} 个走 Cloudflare`],
        ]) +
        serverTopology(sites, s) +
        panel(
          "网站调度",
          siteTable(sites, true),
          "",
          action("全部网站", "nav", "sites", "quiet"),
        ) +
        panel(
          "近期调度事件",
          eventList(s.events || [], 5),
          "",
          action("查看记录", "nav", "events", "quiet"),
        )
      );
    }
    case "events":
      return (
        header("调度记录", "最近 200 条配置变更及调度事件。") +
        panel("全部事件", eventList(s.events || []))
      );
    case "sites":
      return (
        header(
          "网站管理",
          "每个网站独立配置 DNS、回源、证书与第一方统计。",
          action("+ 添加网站", "site-add", "", "primary"),
        ) +
        panel(
          "所有网站",
          siteTable(sites),
          "支持多个 Cloudflare Zone 和前置机。",
        )
      );
    case "nodes":
      return (
        header(
          "前置节点",
          "管理 WireGuard Peer、注册配置和 DNS 辅助地址。",
          action("+ 添加节点", "node-add", "", "primary"),
        ) +
        `<div class="guide-inline"><div>${icon("help", 20)}<strong>第一次接入前置机？</strong><small>创建节点后下载加入 JSON，上传至前置机并运行安装命令。</small></div>${action("查看接入教程", "nav", "help", "secondary")}</div>` +
        panel(
          "节点列表",
          nodes.length
            ? table(
                ["节点", "公网 IP / DNS 目标", "WireGuard", "状态", "操作"],
                nodes.map(
                  (n) =>
                    `<tr><td><strong>${esc(n.name)}</strong></td><td class="mono">${esc(n.ip)}<small>${esc(n.target)}</small></td><td class="mono">${esc(n.tunnel_ip)}</td><td>${status(...nodeState(n))}<small>${esc(n.error || fmtTime(n.seen))}</small></td><td><div class="action-set">${nodeActions(n)}</div></td></tr>`,
                ),
              )
            : empty(
                "暂无前置机",
                "先设置源站 WireGuard，再生成新节点的加入配置。",
              ),
        )
      );
    case "accounts":
      return (
        header(
          "Cloudflare 账号",
          "按 Zone 保存最小权限的 DNS 与证书验证凭据。",
          action("+ 添加 Zone", "account-add", "", "primary"),
        ) +
        panel(
          "Zone 列表",
          accounts.length
            ? table(
                ["名称", "Zone ID", "凭据", "操作"],
                accounts.map(
                  (a) =>
                    `<tr><td><strong>${esc(a.name)}</strong></td><td class="mono">${esc(a.zone)}</td><td>${status("已配置")}</td><td>${action("编辑", "account-edit", a.id)}</td></tr>`,
                ),
              )
            : empty(
                "还没有 Cloudflare Zone",
                "添加 DNS API Token，系统将识别原有 CNAME 记录。",
              ),
        )
      );
    case "settings": {
      const x = s.settings;
      return (
        header(
          "WireGuard 设置",
          "源站隧道与节点管理入口。",
          action("修改设置", "settings-edit", "", "primary"),
        ) +
        panel(
          "源站配置",
          `<div class="settings-grid">${[
            ["公网 Endpoint", x.endpoint],
            ["私网地址", x.wg_address],
            ["接口名称", x.interface],
            ["调度时区", x.timezone],
            ["节点同步地址", x.sync_url],
            ["公钥", x.public_key],
          ]
            .map(
              ([k, v]) =>
                `<div class="form-group"><label>${esc(k)}</label><div class="data-preview">${esc(v || "未配置")}</div></div>`,
            )
            .join(
              "",
            )}</div><div class="fw-note">源站 WireGuard 与管理容器通过本地宿主机助手协同。</div>`,
        )
      );
    }
  }
}
