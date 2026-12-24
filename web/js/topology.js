"use strict";

let topologySite = "";

function sameTarget(a, b) {
  return Boolean(
    a &&
      b &&
      a.replace(/\.$/, "").toLowerCase() === b.replace(/\.$/, "").toLowerCase(),
  );
}

// The current target is the last result recorded by the scheduler. A heartbeat
// only describes the node's management connection, not end-to-end availability.
function currentRoute(site, nodes) {
  if (sameTarget(site.current, site.tunnel))
    return { name: "Cloudflare", type: "cf" };
  const node = nodes.find((n) => sameTarget(site.current, n.target));
  if (node) return { name: node.name, type: "edge", node };
  return { name: site.current ? "其他 DNS 目标" : "待确认", type: "unknown" };
}

function routeIssue(site) {
  if (site.origin_unavailable) return "关联源站容器不可用";
  if (/^DNS 更新失败/.test(site.message || ""))
    return "DNS 更新失败，显示上次记录的入口";
  if (/熔断|未通过验证/.test(site.message || "")) return site.message;
  return "";
}

function nodeState(node) {
  if (node.disabled) return ["已停用", "unknown"];
  if (node.error) return ["同步异常", "bad"];
  if (live(node)) return ["心跳在线", ""];
  return [
    node.seen && !node.seen.startsWith("0001") ? "心跳超时" : "待接入",
    "unknown",
  ];
}

function selectedSite(sites) {
  const site = sites.find((item) => item.id === topologySite) || sites[0];
  topologySite = site?.id || "";
  return site;
}

function sitePicker(sites) {
  return `<select id="topologySite" aria-label="选择网站">${sites.map((site) => `<option value="${esc(site.id)}" ${site.id === topologySite ? "selected" : ""}>${esc(site.domain)}</option>`).join("")}</select>`;
}

function mapCard(item, cls = "") {
  return `<div class="map-card ${cls}">
    <span class="map-icon">${icon(item.icon, 21)}</span>
    <div class="map-label"><strong title="${esc(item.title)}">${esc(item.title)}</strong><small title="${esc(item.detail || "")}">${esc(item.detail || "")}</small>${item.status ? `<span class="map-status ${item.status[1] || "good"}"><i class="dot"></i>${esc(item.status[0])}</span>` : ""}</div>
  </div>`;
}

// The same cards and lines reflow vertically on small screens; the SVG uses
// the same 84px row height as the layout so any number of nodes is supported.
function networkMap(left, routes, right) {
  const height = routes.length * 84;
  const mobileHeight = (routes.length + 2) * 84;
  const paths = (mobile) =>
    routes
      .map((route, i) => {
        const middle = height / 2;
        const y = (i + 0.5) * 84;
        const mobileY = y + 84;
        const path = mobile
          ? `M180 42 H28 V${mobileY} H180 H332 V${mobileHeight - 42} H180`
          : `M140 ${middle} H290 V${y} H500 H710 V${middle} H860`;
        return { path, kind: route.kind || "standby" };
      })
      .sort(
        (a, b) => Number(a.kind !== "standby") - Number(b.kind !== "standby"),
      )
      .map(
        ({ path, kind }) =>
          `<path d="${path}" class="map-wire ${kind}" vector-effect="non-scaling-stroke"/>`,
      )
      .join("");
  return `<div class="network-map"><div class="map-grid">
    <svg class="map-lines desktop-lines" viewBox="0 0 1000 ${height}" preserveAspectRatio="none" aria-hidden="true">${paths(false)}</svg>
    <svg class="map-lines mobile-lines" viewBox="0 0 360 ${mobileHeight}" preserveAspectRatio="none" aria-hidden="true">${paths(true)}</svg>
    <div class="map-endpoint">${mapCard(left)}</div>
    <div class="map-branches">${routes.map((r) => `<div class="map-lane">${mapCard(r, r.kind || "standby")}</div>`).join("")}</div>
    <div class="map-endpoint">${mapCard(right)}</div>
  </div></div>`;
}

function schedule(site, timezone) {
  if (site.mode !== "auto") {
    const fixed =
      site.mode === "cf" ? "固定 Cloudflare Tunnel" : "固定前置节点";
    return `<div class="schedule-fixed"><span class="schedule-title">${icon("clock", 16)} ${fixed}</span><small>当前未启用定时调度</small></div>`;
  }
  const toMinutes = (s) => {
    const [h, m] = String(s || "")
      .split(":")
      .map(Number);
    return h * 60 + m;
  };
  const start = toMinutes(site.start),
    end = toMinutes(site.end);
  if (!Number.isFinite(start) || !Number.isFinite(end) || start === end)
    return `<div class="schedule-fixed">${status("调度时间待配置", "unknown")}</div>`;
  let parts;
  const clock = (zone) =>
    new Intl.DateTimeFormat("en-GB", {
      timeZone: zone,
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
    }).formatToParts(new Date());
  try {
    parts = clock(timezone);
  } catch {
    timezone = "Asia/Shanghai";
    parts = clock(timezone);
  }
  const now =
    Number(parts.find((p) => p.type === "hour").value) * 60 +
    Number(parts.find((p) => p.type === "minute").value);
  const clockLabel = parts.map((part) => part.value).join("");
  const inside =
    start < end ? now >= start && now < end : now >= start || now < end;
  const next = inside ? end : start;
  const nextTime = inside ? site.end : site.start;
  const heading = `${next < now ? "明日" : "今日"} ${nextTime} ${inside ? "计划切回 Cloudflare" : "计划切至前置节点"}`;
  const ranges =
    start < end
      ? [[start, end]]
      : [
          [0, end],
          [start, 1440],
        ];
  const bars = ranges
    .map(
      ([a, b]) =>
        `<rect class="schedule-edge" x="${a}" y="0" width="${b - a}" height="18"/>`,
    )
    .join("");
  return `<div class="schedule-block">
    <div class="schedule-head"><div><strong>${icon("clock", 16)} ${esc(heading)}</strong><small>${esc(timezone)} · 当前 ${esc(clockLabel)}</small></div><div class="schedule-legend"><span><i></i>Cloudflare</span><span><i class="edge-key"></i>前置节点</span></div></div>
    <svg class="schedule-svg" viewBox="0 -3 1440 24" preserveAspectRatio="none" role="img" aria-label="每日前置节点计划 ${esc(site.start)} 至 ${esc(site.end)}，当前 ${esc(clockLabel)}"><rect class="schedule-base" width="1440" height="18"/>${bars}<line class="schedule-now" x1="${now}" x2="${now}" y1="-3" y2="21" vector-effect="non-scaling-stroke"/></svg>
    <div class="schedule-ticks mono"><span>00:00</span><span>04:00</span><span>08:00</span><span>12:00</span><span>16:00</span><span>20:00</span><span>24:00</span></div>
  </div>`;
}

function serverTopology(sites, state) {
  const site = selectedSite(sites);
  if (!site)
    return panel(
      "访问链路",
      empty(
        "等待接入第一个网站",
        "添加网站后，将显示 Cloudflare 与前置节点的访问线路。",
      ),
    );
  const nodes = state.nodes || [];
  const route = currentRoute(site, nodes);
  const assigned = nodes.filter((n) => (site.nodes || []).includes(n.id));
  const issue = routeIssue(site);
  const paths = [
    {
      title: "Cloudflare",
      detail: "CDN · Tunnel",
      icon: "accounts",
      kind:
        route.type === "cf"
          ? issue && site.origin_unavailable
            ? "problem"
            : "active"
          : "standby",
    },
  ];
  for (const n of assigned) {
    const active = route.node?.id === n.id;
    const health = nodeState(n);
    paths.push({
      title: n.name,
      detail: `${n.tunnel_ip || "—"} · WireGuard`,
      icon: "nodes",
      kind: active
        ? n.disabled || n.error || site.origin_unavailable
          ? "problem"
          : "active"
        : "standby",
      status: health,
    });
  }
  if (
    site.current &&
    route.type !== "cf" &&
    !assigned.some((n) => n.id === route.node?.id)
  ) {
    paths.push({
      title: route.name,
      detail: site.current,
      icon: "sites",
      kind: "problem",
      status: ["未分配的目标", "bad"],
    });
  }
  const map = networkMap(
    { title: "访客", detail: site.domain, icon: "visitor" },
    paths,
    {
      title: "源站",
      detail: site.origin || "私网回源",
      icon: "stack",
      status: site.origin_unavailable ? ["容器不可用", "bad"] : undefined,
    },
  );
  return `<section class="panel topology-panel"><div class="panel-head topology-head"><div><h2>访问链路</h2><p>DNS 最近记录 · 虚线为候选线路</p></div>${sitePicker(sites)}</div>
    ${map}
    <div class="map-footer"><div class="map-current"><span class="route-label ${route.type}">${icon(route.type === "cf" ? "accounts" : route.type === "edge" ? "nodes" : "alert", 18)} 当前入口 · ${esc(route.name)}</span><small>${esc(issue || site.message || "等待调度结果")}</small></div><div class="action-set">${action("检测", "test", site.id)}${action("切换线路", "switch", site.id, "secondary")}</div></div>
    ${schedule(site, state.settings.timezone || "Asia/Shanghai")}
  </section>`;
}

function serviceStatus(services, key) {
  if (info.demo) return ["演示", "unknown"];
  const state = services[key];
  if (state === "active") return ["运行中", ""];
  if (!state) return ["待获取", "unknown"];
  return ["未运行", "bad"];
}

function nodeTopology(sites, services) {
  const site = selectedSite(sites);
  if (!site)
    return panel(
      "回源链路",
      empty("等待分配网站", "在服务端将网站分配到此节点后查看回源配置。"),
    );
  const wg =
    Object.keys(services).find((key) => key.startsWith("wg-quick@")) ||
    "wg-quick@wg0";
  const proxy = serviceStatus(services, "pingap");
  const tunnel = serviceStatus(services, wg);
  const kind =
    proxy[1] === "bad" || tunnel[1] === "bad"
      ? "problem"
      : !proxy[1] && !tunnel[1]
        ? "active"
        : "standby";
  const map = networkMap(
    {
      title: info.name || "前置节点",
      detail: info.ip,
      icon: "nodes",
      status: proxy,
    },
    [
      {
        title: "WireGuard",
        detail: "私有回源隧道",
        icon: "settings",
        kind,
        status: tunnel,
      },
    ],
    { title: "源站应用", detail: site.origin, icon: "stack" },
  );
  return `<section class="panel topology-panel"><div class="panel-head topology-head"><div><h2>回源链路</h2><p>已应用的 Pingap 配置 · ${esc(site.domain)}</p></div>${sitePicker(sites)}</div>${map}<div class="map-footer"><div class="map-current"><span class="route-label ${kind === "problem" ? "bad" : "unknown"}">${icon("settings", 17)} 配置链路</span><small>本机组件状态 · 尚未测量端到端可达性</small></div>${action("网站配置", "nav", "sites")}</div></section>`;
}
