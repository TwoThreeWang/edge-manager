"use strict";

// The source network picker uses the same inventory as the allocation API.
// A blank fixed IP lets the server allocate from the reserved static pool.
function originModes(site) {
  const initialMode =
    site.origin_mode ||
    (site.id ? (site.container ? "legacy" : "manual") : "managed");
  const modes = [
    ["managed", "自动分配固定 IP（推荐）"],
    ["fixed", "沿用现有固定 IP 网络"],
    ["manual", "手动填写回源地址"],
    ["legacy", "旧模式 · 跟踪容器动态 IP"],
  ];
  return `<div class="section-label full">业务容器与回源网络</div>${select("接入方式", "origin_mode_ui", modes, initialMode, true)}<div class="full" id="originFields"></div>`;
}
function originFields(site, inventory, legacy, inventoryError, mode) {
  let parsed;
  try {
    parsed = new URL(site.origin);
  } catch {
    parsed = null;
  }
  const port =
    parsed?.port ||
    (parsed?.protocol === "https:" ? "443" : parsed ? "80" : "8080");
  const scheme = parsed?.protocol === "https:" ? "https" : "http";
  const fields = [];
  if (mode === "managed" || mode === "fixed") {
    const managed = inventory.managed;
    if (mode === "managed" && !managed)
      return `<div class="info warn">${esc(inventoryError || "专用回源网络尚未初始化。")}</div><button id="originInitButton" type="button" class="secondary">初始化专用回源网络</button>`;
    const containers = inventory.containers || [];
    const choices =
      mode === "managed"
        ? containers.map((c) => [c.key, c.name])
        : containers.flatMap((c) =>
            c.networks
              .filter((n) => n.static)
              .map((n) => [
                JSON.stringify({ key: c.key, network: n.network, ip: n.ip }),
                `${c.name} · ${n.network} · ${n.ip}`,
              ]),
          );
    const current =
      mode === "managed"
        ? site.origin_key
        : choices.find(([key]) => {
            const n = JSON.parse(key);
            return n.key === site.origin_key && n.network === site.network;
          })?.[0];
    fields.push(
      select(
        "业务容器" + (mode === "fixed" ? " / 固定网络" : ""),
        "origin_container_ui",
        choices,
        current || "",
        true,
      ),
    );
    if (!choices.length)
      fields.push(
        `<div class="info warn full">${mode === "managed" ? "未发现可接入的运行中容器。" : "未检测到已声明固定 IP 的网络，请核对业务容器配置。"}</div>`,
      );
    if (mode === "managed") {
      fields.push(
        `<div class="origin-network-info full">${icon("settings", 18)}<div><strong>${esc(managed.name)}</strong><small>${esc(managed.subnet)} · 由 Edge Manager 管理</small></div><span class="state unknown">${inventory.available?.length || 0} 个空闲</span></div>`,
      );
      fields.push(
        `<div class="form-group full"><label for="f_fixed_ip">固定 IP</label><select id="f_fixed_ip" name="fixed_ip"><option value="">自动分配</option></select><small>同一容器的多个网站复用固定 IP，重建后自动恢复。</small></div>`,
      );
    }
    fields.push(
      select(
        "回源协议",
        "origin_scheme",
        [
          ["http", "HTTP"],
          ["https", "HTTPS"],
        ],
        scheme,
      ),
    );
    fields.push(
      input("容器内部端口", "origin_port", port, {
        type: "number",
        req: true,
        hint: "填写应用的监听端口，例如 8080",
      }),
    );
  } else {
    if (mode === "legacy") {
      const entries = legacy.flatMap((o) =>
        (o.ports?.length ? o.ports : ["8080"]).map((p) => ({ ...o, port: p })),
      );
      fields.push(
        `<div class="form-group full"><label for="f_origin_choice">业务容器 / 网络</label><select name="origin_choice" id="f_origin_choice" required><option value="">请选择容器</option>${entries.map((o) => `<option value="${esc(JSON.stringify(o))}" ${site.container === o.container && site.network === o.network && String(port) === o.port ? "selected" : ""}>${esc(o.container + " · " + o.network + " · " + o.ip + ":" + o.port)}</option>`).join("")}</select><small>此方式会跟踪容器地址变化。</small></div>`,
      );
    }
    fields.push(
      input("私网回源地址", "origin", site.origin, {
        req: true,
        full: true,
        placeholder: "http://172.18.0.5:8080",
      }),
    );
  }
  return formFields(fields);
}
function setupOriginForm(site, inventory, legacy, inventoryError) {
  const mode = $("f_origin_mode_ui"),
    box = $("originFields");
  const renderFields = () => {
    box.innerHTML = originFields(
      site,
      inventory,
      legacy,
      inventoryError,
      mode.value,
    );
    const init = $("originInitButton");
    if (init)
      init.addEventListener("click", async () => {
        init.disabled = true;
        try {
          Object.assign(
            inventory,
            await api("/api/origin-network", "POST", {}),
          );
          inventoryError = "";
          renderFields();
          notify("专用回源网络已准备好");
        } catch (e) {
          notify(e.message, true);
          init.disabled = false;
        }
      });
    const container = $("f_origin_container_ui");
    if (container && mode.value === "managed") {
      const fixed = $("f_fixed_ip");
      const update = (first) => {
        const c = inventory.containers.find((c) => c.key === container.value);
        const existing = c?.networks.find(
          (n) => n.network === inventory.managed.name && n.static,
        );
        const saved = (info.state.sites || []).find(
          (s) =>
            s.origin_mode === "managed" &&
            s.origin_key === container.value &&
            s.network === inventory.managed.name,
        );
        const assigned =
          existing?.ip || (saved ? new URL(saved.origin).hostname : "");
        const addresses = inventory.available || [];
        fixed.innerHTML = assigned
          ? `<option value="${esc(assigned)}">${esc(assigned)} · 复用已分配地址</option>`
          : `<option value="">自动分配${addresses[0] ? "（建议 " + esc(addresses[0]) + "）" : ""}</option>${addresses.map((ip) => `<option value="${esc(ip)}">${esc(ip)}</option>`).join("")}`;
        if (!first && c?.ports?.length) $("f_origin_port").value = c.ports[0];
      };
      update(true);
      container.addEventListener("change", () => update(false));
    } else if (container && mode.value === "fixed")
      container.addEventListener("change", () => {
        if (!container.value) return;
        const selected = JSON.parse(container.value);
        const c = inventory.containers.find((c) => c.key === selected.key);
        if (c?.ports?.length) $("f_origin_port").value = c.ports[0];
      });
    $("f_origin_choice")?.addEventListener("change", (e) => {
      if (e.target.value) {
        const c = JSON.parse(e.target.value);
        $("f_origin").value = "http://" + c.ip + ":" + c.port;
      }
    });
  };
  mode.addEventListener("change", renderFields);
  renderFields();
}
function originRequest(v) {
  const mode = v.origin_mode_ui;
  if (mode === "managed" || mode === "fixed") {
    if (!v.origin_container_ui)
      throw new Error("请选择运行中的业务容器并确认回源网络");
    v.origin_mode = mode;
    if (mode === "managed") v.origin_key = v.origin_container_ui;
    else {
      const choice = JSON.parse(v.origin_container_ui);
      v.origin_key = choice.key;
      v.network = choice.network;
      v.fixed_ip = choice.ip;
    }
    v.origin_port = Number(v.origin_port);
    v.origin = "";
  } else {
    v.origin_mode = "";
    v.origin_key = "";
    if (mode === "legacy" && v.origin_choice) {
      const c = JSON.parse(v.origin_choice);
      v.container = c.container;
      v.network = c.network;
    } else {
      v.container = "";
      v.network = "";
    }
  }
  delete v.origin_mode_ui;
  delete v.origin_container_ui;
  delete v.origin_choice;
  return v;
}

let originNetworkData = null;
let originNetworkError = "";
let originNetworkRequest = 0;
function originNetworkView() {
  const n = originNetworkData?.managed;
  const sites = info.state.sites || [];
  const rows = sites
    .filter((s) => s.origin_mode)
    .map(
      (s) =>
        `<tr><td><strong>${esc(s.domain)}</strong></td><td>${esc(s.container || "—")}<small>${esc(s.network)}</small></td><td class="mono">${esc(s.origin)}</td><td>${status(s.origin_unavailable ? "回源不可用" : s.origin_mode === "managed" ? "自动固定" : "已有固定", s.origin_unavailable ? "bad" : "")}<small>${esc(s.origin_error || "")}</small></td><td>${action("编辑", "site-edit", s.id)} ${s.origin_mode === "managed" ? action("配置示例", "origin-example", s.id, "quiet") : ""}</td></tr>`,
    );
  return (
    header(
      "回源网络",
      "稳定的业务容器地址与 WireGuard 私网回源。",
      n
        ? action("+ 添加网站", "site-add", "", "primary")
        : action("初始化网络", "origin-init", "", "primary"),
    ) +
    `<div id="originNetworkSummary">${
      originNetworkError
        ? empty("读取网络失败", originNetworkError)
        : n
          ? stats([
              ["专用网络", n.name, n.subnet],
              [
                "可用固定地址",
                originNetworkData.available?.length || 0,
                "与动态分配池分离",
              ],
              ["固定回源网站", rows.length, "包含现有网络"],
            ]) +
            panel(
              "网络配置",
              `<div class="settings-grid">${[
                ["网络名称", n.name],
                ["子网", n.subnet],
                ["默认网关", n.gateway],
                ["动态地址池", n.pool],
              ]
                .map(
                  ([k, v]) =>
                    `<div class="form-group"><label>${esc(k)}</label><div class="data-preview">${esc(v)}</div></div>`,
                )
                .join("")}</div>`,
              "自动恢复已分配的容器地址；业务容器仍保留原网络。",
            )
          : originNetworkData
            ? empty(
                "尚未创建专用网络",
                "点击初始化网络，系统将寻找不冲突的私网网段。",
              )
            : empty("正在读取回源网络…", "")
    }</div>` +
    panel(
      "固定 IP 分配",
      rows.length
        ? table(["网站", "容器 / 网络", "回源地址", "状态", "操作"], rows)
        : empty("暂无固定地址分配", "添加或编辑网站时选择固定 IP 接入。"),
      "每个业务容器可服务多个网站。",
      action("接入教程", "nav", "help", "quiet"),
    )
  );
}
async function loadOriginNetwork() {
  const seq = ++originNetworkRequest;
  try {
    originNetworkData = await api("/api/origin-network");
    originNetworkError = "";
  } catch (e) {
    originNetworkError = e.message;
  }
  if (seq === originNetworkRequest && page === "network")
    $("content").innerHTML = originNetworkView();
}
async function originNetworkAction(kind, id) {
  if (kind === "origin-init") {
    await api("/api/origin-network", "POST", {});
    await loadOriginNetwork();
    notify("专用回源网络已准备好");
    return;
  }
  if (kind === "origin-example") {
    const site = info.state.sites.find((s) => s.id === id);
    const ip = new URL(site.origin).hostname;
    const c = originNetworkData?.containers.find(
      (c) => c.key === site.origin_key,
    );
    const service = c?.service || "app";
    const yaml = `services:\n  ${JSON.stringify(service)}:\n    networks:\n      # 保留业务原有网络配置，再增加以下网络\n      edge_origin:\n        ipv4_address: ${ip}\n        gw_priority: -1\nnetworks:\n  edge_origin:\n    external: true\n    name: ${JSON.stringify(site.network)}`;
    open(
      "固定 IP 持久化示例",
      site.domain,
      `<p>系统会自动恢复地址。若希望业务容器重建时立即加入网络，可以将以下配置合并到业务 Compose 文件中，保留原有网络。服务名需与你的业务一致。</p><pre class="data-preview">${esc(yaml)}</pre><p>需要支持 gw_priority 的 Docker Compose。</p>`,
      null,
    );
  }
}
