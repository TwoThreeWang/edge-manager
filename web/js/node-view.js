function nodeView() {
  const sites = info.sites || [],
    services = info.host?.services || {};
  if (page === "security") return securityView(services);
  if (page === "help") return helpView();
  const rows = sites.map(
    (s) =>
      `<tr><td><div class="node-site-name"><span class="site-icon">${icon("sites", 17)}</span><strong>${esc(s.domain)}</strong></div></td><td class="mono">${esc(s.origin)}</td><td>${s.ga_id ? status("已配置") + "<small>" + esc(s.ga_id) + " · " + esc(s.ga_path) + "</small>" : status("未启用", "unknown")}</td><td>${esc(s.rate ? `${s.rate} / 10 秒` : "关闭")}</td></tr>`,
  );
  let sitePanel = panel(
    "已分配网站",
    sites.length
      ? table(["域名", "回源", "GA 第一方", "限流"], rows)
      : empty("等待主控下发网站", "通过服务端添加站点并分配至此节点。"),
    "此处显示已经应用的配置。",
  );
  if (page === "sites")
    return (
      header("Pingap 网站", "站点配置通过 WireGuard 从主控同步。") + sitePanel
    );
  const components = [
    [
      Object.keys(services).find((key) => key.startsWith("wg-quick@")) ||
        "wg-quick@wg0",
      "WireGuard",
      "settings",
    ],
    ["pingap", "Pingap", "nodes"],
    ["crowdsec", "CrowdSec", "security"],
    ["crowdsec-firewall-bouncer", "nftables", "security"],
    ["firewalld", "firewalld", "security"],
  ];
  return (
    header(
      info.name || "前置节点",
      "前置节点运行概览 · " + (info.ip || "待接入"),
      action("安全管理", "nav", "security", "secondary"),
    ) +
    (info.error
      ? `<div class="info bad">${icon("alert", 18)} ${esc(info.error)}</div>`
      : "") +
    `<div class="component-strip">${components
      .map(([key, name, glyph]) => {
        const [nameState, type] = serviceStatus(services, key);
        return `<div class="component"><div class="component-name">${icon(glyph, 18)}<strong>${name}</strong></div>${status(nameState, type)}</div>`;
      })
      .join("")}</div>` +
    stats([
      ["代理网站", sites.length, "当前已应用配置"],
      ["隧道 IP", info.ip || "—", "WireGuard"],
      [
        "配置同步",
        info.error ? "异常" : info.applied ? "已应用" : "待接入",
        "最近一次成功应用的配置",
      ],
    ]) +
    nodeTopology(sites, services) +
    sitePanel +
    (info.host?.output
      ? `<details class="panel wireguard-details"><summary>WireGuard 状态详情</summary><pre class="data-preview">${esc(info.host.output)}</pre></details>`
      : "")
  );
}

