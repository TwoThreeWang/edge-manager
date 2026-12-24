async function handle(kind, id) {
  const st = info?.state;
  switch (kind) {
    case "nav":
      page = id;
      history.replaceState(null, "", "#" + id);
      render();
      break;
    case "site-add":
      await siteForm();
      break;
    case "site-edit":
      await siteForm(st.sites.find((s) => s.id === id));
      break;
    case "site-actions": {
      const site = st.sites.find((s) => s.id === id);
      open(
        "网站操作",
        site.domain,
        `<div class="site-actions-menu">${action("编辑网站", "site-edit", id)}${action("HTTPS 探活", "test", id)}${action("移除网站", "site-remove", id, "danger")}</div>`,
        null,
      );
      break;
    }
    case "switch":
      switchForm(st.sites.find((s) => s.id === id));
      break;
    case "node-add":
      nodeForm();
      break;
    case "node-guide": {
      const n = st.nodes.find((n) => n.id === id);
      open("前置机接入步骤", n.name, nodeInstallGuide(n), null, "关闭", true);
      break;
    }
    case "node-join": {
      downloadNodeJoin(await api(`/api/nodes/${id}/join`));
      notify("已下载加入配置");
      break;
    }
    case "node-reset": {
      const n = st.nodes.find((n) => n.id === id);
      open(
        "重新生成加入配置",
        n.name,
        "<p>旧加入文件将失效。仅未接入的节点可以重置。请使用新下载的 JSON 在前置机安装。</p>",
        async () => {
          downloadNodeJoin(
            await api(`/api/nodes/${id}/join/reset`, "POST", {}),
          );
          notify("新的加入配置已下载");
        },
        "重置并下载",
      );
      break;
    }
    case "site-remove": {
      const s = st.sites.find((x) => x.id === id);
      open(
        "移除网站",
        s.domain,
        "<p>请先切回 Cloudflare Tunnel。此操作移除本系统管理配置，保留 Cloudflare DNS 记录。</p>",
        async () => {
          await api(`/api/sites/${id}`, "DELETE");
          notify("网站已移除");
        },
        "确认移除",
      );
      break;
    }
    case "node-remove": {
      const n = st.nodes.find((x) => x.id === id);
      open(
        "退役前置机",
        n.name,
        "<p>请确认节点已停用且解除所有网站分配。将撤销本系统的 WireGuard Peer 和管理身份。</p>",
        async () => {
          await api(`/api/nodes/${id}`, "DELETE");
          notify("节点已退役");
        },
        "确认退役",
      );
      break;
    }
    case "account-add":
      accountForm();
      break;
    case "account-edit":
      accountForm(st.accounts.find((a) => a.id === id));
      break;
    case "settings-edit":
      settingsForm();
      break;
    case "node-disable":
      await api(`/api/nodes/${id}/disable`, "POST", {});
      await refresh();
      notify("节点状态已更新");
      break;
    case "test": {
      notify("正在进行 HTTPS 探活…");
      const result = await api(`/api/sites/${id}/test`, "POST", {});
      $("toast").hidden = true;
      clearTimeout(toastTimer);
      open(
        "探活结果",
        "逐节点直接访问业务域名。",
        `<div class="status-list">${result.map((x) => `<div class="status-row"><div><strong>${esc(x.name)}</strong><small class="muted">${esc(x.message)}</small></div>${status(x.ok ? "通过" : "失败", x.ok ? "" : "bad")}</div>`).join("")}</div>`,
        null,
      );
      break;
    }
    default:
      if (kind.startsWith("origin-")) await originNetworkAction(kind, id);
      else if (kind.startsWith("guide-")) await helpAction(kind, id);
      else if (page === "security") securityAction(kind, id);
  }
}
document.addEventListener("click", async (e) => {
  const b = e.target.closest("[data-action]");
  if (!b || working) return;
  try {
    if ($("modal").open && b.closest(".site-actions-menu")) $("modal").close();
    await handle(b.dataset.action, b.dataset.id);
  } catch (err) {
    notify(err.message, true);
  }
});
document.addEventListener("change", (e) => {
  if (e.target.id === "topologySite") {
    topologySite = e.target.value;
    const panel = e.target.closest(".topology-panel");
    panel.outerHTML =
      info.mode === "server"
        ? serverTopology(info.state.sites || [], info.state)
        : nodeTopology(info.sites || [], info.host?.services || {});
    $("topologySite")?.focus();
  }
});
$("refresh").addEventListener("click", refresh);
$("logout").addEventListener("click", async () => {
  const button = $("logout");
  button.disabled = true;
  try {
    await api("/api/auth/logout", "POST", {});
    sessionChannel?.postMessage("logout");
    info = null;
    location.replace("/login");
  } catch (e) {
    notify(e.message, true);
    button.disabled = false;
  }
});
$("modalClose").addEventListener("click", () => $("modal").close());
$("modalCancel").addEventListener("click", () => $("modal").close());
$("modalForm").addEventListener(
  "invalid",
  (e) => {
    const section = e.target.closest(".config-section");
    if (section) section.open = true;
  },
  true,
);
$("modalForm").addEventListener("submit", async (e) => {
  e.preventDefault();
  if (!submitAction || working) return;
  working = true;
  $("modalSubmit").disabled = true;
  $("formError").hidden = true;
  try {
    await submitAction(new FormData(e.target));
    $("modal").close();
    await refresh();
  } catch (err) {
    $("formError").textContent = err.message;
    $("formError").hidden = false;
  } finally {
    working = false;
    $("modalSubmit").disabled = false;
  }
});
refresh();
window.addEventListener("pageshow", (event) => {
  if (event.persisted) refresh();
});
document.addEventListener("visibilitychange", () => {
  if (!document.hidden && info?.auth_required)
    api("/api/auth/session").catch(() => {});
});
setInterval(() => {
  if (working || document.hidden) return;
  if ($("modal").open || page === "help") {
    if (info?.auth_required) api("/api/auth/session").catch(() => {});
    return;
  }
  if (page === "security") {
    if (!securityPaused && !securityLoading) loadSecurity(true);
  } else refresh();
}, 20000);
