"use strict";

const securityTabs = {
  alerts: ["安全告警", "最近 100 条本地告警。告警不一定触发封禁。"],
  decisions: [
    "当前封禁",
    "最多显示 100 条本地封禁决策，内核执行情况请查看封禁器日志。",
  ],
  logs: ["运行日志", "最近 200 行，最新记录在前。访问日志隐藏查询参数。"],
  metrics: ["采集指标", "检查 Pingap 访问日志的读取、解析与丢弃情况。"],
  allow: [
    "白名单",
    "仅管理此节点的 edge-manager 白名单，适用于节点上的所有网站。",
  ],
  policy: ["封禁策略", "仅影响此节点新触发的单个 IP 自动封禁。"],
};
const logSources = {
  engine: "CrowdSec 引擎",
  bouncer: "nftables 封禁器",
  access: "Pingap 访问日志",
};
const timeChoices = [
  ["15m", "15 分钟"],
  ["1h", "1 小时"],
  ["4h", "4 小时"],
  ["12h", "12 小时"],
  ["24h", "1 天"],
  ["72h", "3 天"],
  ["168h", "7 天"],
];
let securityTab = "alerts",
  logSource = "engine",
  securityQuery = "",
  securityPaused = false,
  securityRequest = 0,
  securityLoading = false,
  securityData = null;

function securityView(services) {
  const components = [
    ["crowdsec", "检测引擎"],
    ["crowdsec-firewall-bouncer", "nftables 封禁器"],
    ["firewalld", "firewalld"],
  ];
  return (
    header(
      "CrowdSec",
      `${info.name} · ${info.ip}`,
      action("＋ 封禁 IP", "ban", "", "primary"),
    ) +
    `<div class="cs-services">${components
      .map(([key, name]) => {
        const state = services[key];
        return status(
          name +
            " · " +
            (info.demo
              ? "演示"
              : state === "active"
                ? "运行中"
                : state === "inactive"
                  ? "未运行"
                  : "未知"),
          info.demo
            ? "unknown"
            : state === "active"
              ? ""
              : state === "inactive"
                ? "bad"
                : "unknown",
        );
      })
      .join("")}</div>
    <div class="panel cs-panel">
      <div class="cs-tabs" role="group" aria-label="安全管理">${Object.entries(
        securityTabs,
      )
        .map(
          ([k, [name]]) =>
            `<button type="button" aria-pressed="${k === securityTab}" data-action="cs-tab" data-id="${k}">${name}</button>`,
        )
        .join("")}</div>
      <div class="cs-tools">
      ${
        securityTab === "logs"
          ? `<select id="logSource" aria-label="日志来源">${Object.entries(
              logSources,
            )
              .map(
                ([id, name]) =>
                  `<option value="${id}" ${id === logSource ? "selected" : ""}>${name}</option>`,
              )
              .join("")}</select>`
          : ""
      }
      ${securityTab !== "policy" ? `<input type="search" aria-label="筛选当前记录" id="securityQuery" placeholder="筛选当前记录…" value="${esc(securityQuery)}">` : ""}
      ${securityTab === "allow" ? action("添加白名单", "allow") : securityTab === "decisions" ? action("手动解封", "unban") : ""}
      <div class="cs-time"><span id="csTime" class="mini-label"></span>${action(securityPaused ? "恢复刷新" : "暂停刷新", "pause", "", "cs-link")}</div>
      </div>
      <p class="cs-help">${securityTabs[securityTab][1]}</p>
      <div id="csResult">${empty("正在读取…", "")}</div>
    </div>`
  );
}

async function loadSecurity(background = false) {
  const seq = ++securityRequest;
  const target = $("csResult");
  const view = securityTab === "logs" ? logSource : securityTab;
  securityLoading = true;
  try {
    const [data, state] = await Promise.all([
      api("/api/security?view=" + view),
      background ? api("/api/state") : Promise.resolve(info),
    ]);
    if (seq !== securityRequest || !target.isConnected) return;
    if (
      JSON.stringify(state.host?.services) !==
      JSON.stringify(info.host?.services)
    ) {
      info = state;
      render();
      return;
    }
    securityData = data;
    $("csTime").textContent =
      new Date().toLocaleTimeString("zh-CN", { hour12: false }) + " 更新";
    drawSecurity();
  } catch (e) {
    if (seq !== securityRequest || !target.isConnected) return;
    securityData = null;
    $("csTime").textContent = "更新失败";
    target.innerHTML =
      empty("无法读取" + securityTabs[securityTab][0], e.message) +
      `<div class="cs-retry">${action("重新读取", "cs-retry")}</div>`;
  } finally {
    if (seq === securityRequest) securityLoading = false;
  }
}

function drawSecurity() {
  const target = $("csResult"),
    d = securityData;
  if (!target || !d) return;
  const q = securityQuery.trim().toLowerCase();
  const match = (...v) => v.join(" ").toLowerCase().includes(q);
  const none = (title, hint) =>
    q ? empty("没有匹配的记录", "请修改筛选关键词。") : empty(title, hint);
  const ipActions = (ip, kind) =>
    ip && /^[a-f0-9:.]+$/i.test(ip)
      ? `<div class="action-set">${action(kind === "ban" ? "封禁" : "解封", kind, ip)}${action("加入白名单", "allow", ip)}</div>`
      : "—";
  const scenario = (s) => esc((s || "—").replace(/^crowdsecurity\//, ""));
  let rows;
  switch (securityTab) {
    case "alerts":
      rows = (d.alerts || [])
        .map((a) => ({ ...a, ip: a.source?.value || a.source?.ip || "" }))
        .filter((a) => match(a.ip, a.scenario, a.id, fmtTime(a.created_at)))
        .map(
          (
            a,
          ) => `<tr><td><strong class="cs-ip">${esc(a.ip || "—")}</strong><small>${esc(fmtTime(a.created_at))} · #${esc(a.id)}</small></td>
        <td>${scenario(a.scenario)}<small>${a.simulated ? "模拟告警" : a.had_decision ? "关联处置决策" : "未返回处置决策"}</small></td><td>${esc(a.events_count)}</td>
        <td>${ipActions(a.ip, "ban")}</td></tr>`,
        );
      target.innerHTML = rows.length
        ? table(["来源 / 时间", "触发场景", "事件数", "操作"], rows)
        : none("暂无告警", "可在采集指标中确认是否读到了访问日志。");
      break;
    case "decisions":
      rows = (d.bans || [])
        .filter((b) => match(b.value, b.origin, b.scenario))
        .map(
          (b) =>
            `<tr><td><strong class="cs-ip">${esc(b.value)}</strong><small>${esc(b.origin)}</small></td><td>${scenario(b.scenario)}</td><td>${esc(b.duration)}</td><td>${ipActions(b.value, "unban")}</td></tr>`,
        );
      target.innerHTML = rows.length
        ? table(["地址 / 来源", "原因", "剩余时长", "操作"], rows)
        : none("暂无本地封禁", "此处不包含社区黑名单。");
      break;
    case "allow":
      rows = (d.allow || [])
        .filter((i) => match(i.value))
        .map(
          (i) =>
            `<tr><td><strong class="cs-ip">${esc(i.value)}</strong></td><td>${!i.expiration || i.expiration.startsWith("0001") ? "永久" : esc(fmtTime(i.expiration))}</td><td>${!i.value.includes("/") ? action("移除", "revoke", i.value, "danger") : "外部网段"}</td></tr>`,
        );
      target.innerHTML = rows.length
        ? table(["IP 地址", "到期时间", "操作"], rows)
        : none("白名单为空", "可添加需要保护的固定管理 IP。");
      break;
    case "policy": {
      const duration =
        timeChoices.find(([k]) => k === d.policy)?.[1] || "沿用 CrowdSec 配置";
      target.innerHTML = `<div class="cs-policy"><div><h2>自动封禁时长</h2><strong>${esc(duration)}</strong><p>已有封禁和网段策略保持原样。手动封禁时可单独设置时长。</p></div>${action("调整时长", "policy")}</div>`;
      break;
    }
    default: {
      const lines = (d.lines || []).filter((l) => match(l));
      const prev = target.querySelector("pre")?.scrollTop || 0;
      target.innerHTML = lines.length
        ? `<pre class="cs-log ${securityTab === "metrics" ? "metrics" : ""}" tabindex="0">${lines.map((l) => `<span class="${/\b(error|fatal|panic)\b/i.test(l) ? "log-error" : /\bwarn(ing)?\b/i.test(l) ? "log-warn" : ""}">${esc(l)}</span>`).join("\n")}</pre>`
        : none("暂无记录", "检查日志来源或等待下一次刷新。");
      if (target.querySelector("pre"))
        target.querySelector("pre").scrollTop = prev;
    }
  }
}

function securityAction(kind, id) {
  if (kind === "cs-tab") {
    securityTab = id;
    securityQuery = "";
    securityData = null;
    render();
    return;
  }
  if (kind === "pause") {
    securityPaused = !securityPaused;
    document.querySelector('[data-action="pause"]').textContent = securityPaused
      ? "恢复刷新"
      : "暂停刷新";
    if (!securityPaused) loadSecurity();
    return;
  }
  if (kind === "cs-retry") {
    loadSecurity();
    return;
  }
  const choices = {
    ban: [
      "封禁 IP",
      "所有网站共用此节点的防火墙，请核对地址。",
      "提交封禁",
      "已提交封禁",
      "decisions",
    ],
    unban: [
      "解除封禁",
      "删除匹配该 IP 的本地决策，网段或其他防火墙规则可能仍然有效。",
      "确认解封",
      "已提交解封",
      "decisions",
    ],
    allow: [
      "添加白名单",
      "该地址将受到豁免，已有封禁可能同时解除。仅添加可信的固定 IP。",
      "确认添加",
      "已添加至白名单",
      "allow",
    ],
    revoke: [
      "移除白名单",
      "移除后该 IP 将重新接受检测，其他白名单仍可能生效。",
      "确认移除",
      "已从白名单移除",
      "allow",
    ],
    policy: [
      "调整自动封禁时长",
      "保存时校验配置并请求引擎重载。自定义时长会优先于原有的单 IP 处置规则，包括通知设置。",
      "应用策略",
      "已提交封禁策略",
      "policy",
    ],
  };
  if (!Object.hasOwn(choices, kind)) return;
  const [title, desc, submit, success, next] = choices[kind];
  const fields = [];
  if (kind !== "policy")
    fields.push(
      input("IP 地址", "ip", id, {
        req: true,
        full: kind !== "ban" && kind !== "allow",
        placeholder: "203.0.113.40",
      }),
    );
  if (kind === "ban")
    fields.push(select("封禁时长", "duration", timeChoices, "4h"));
  if (kind === "allow")
    fields.push(
      select(
        "白名单期限",
        "duration",
        [
          ["24h", "1 天"],
          ["168h", "7 天"],
          ["permanent", "永久"],
        ],
        "24h",
      ),
    );
  if (kind === "policy")
    fields.push(
      select(
        "单 IP 自动封禁",
        "duration",
        [["default", "沿用 CrowdSec 配置"], ...timeChoices],
        securityData.policy,
        true,
      ),
    );
  open(
    title,
    desc,
    formFields(fields),
    async (data) => {
      await api("/api/security/" + kind, "POST", Object.fromEntries(data));
      securityTab = next;
      securityQuery = "";
      securityData = null;
      notify((info.demo ? "演示 · " : "") + success);
    },
    submit,
  );
  if (kind === "revoke") $("f_ip").readOnly = true;
}
document.addEventListener("input", (e) => {
  if (e.target.id !== "securityQuery") return;
  securityQuery = e.target.value;
  drawSecurity();
});
document.addEventListener("change", (e) => {
  if (e.target.id !== "logSource") return;
  logSource = e.target.value;
  securityQuery = "";
  securityData = null;
  $("securityQuery").value = "";
  $("csResult").innerHTML = empty("正在读取…", "");
  loadSecurity();
});
