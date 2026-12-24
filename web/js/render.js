function render() {
  if (!info) return;
  const server = info.mode === "server";
  let pages = server
    ? [
        "overview",
        "sites",
        "nodes",
        "events",
        "network",
        "settings",
        "accounts",
        "help",
      ]
    : ["overview", "sites", "security", "help"];
  if (!pages.includes(page)) page = "overview";
  $("modeLabel").textContent = server ? "源站管理端" : "前置节点端";
  $("demo").hidden = !info.demo;
  $("demo").textContent = info.auth_required ? "本地演示" : "本地演示 · 免登录";
  $("logout").hidden = !info.auth_required;
  $("crumb").textContent =
    (server ? "源站控制台" : "节点控制台") + " / " + labels[page];
  $("nav").innerHTML = pages
    .map(
      (p) =>
        `${p === "settings" ? '<div class="nav-section">基础设施</div>' : ""}<button class="nav-button ${p === page ? "active" : ""}" ${p === page ? 'aria-current="page"' : ""} data-action="nav" data-id="${p}" type="button">${icon(p === "events" ? "clock" : p === "network" ? "settings" : p)}<span>${labels[p]}</span></button>`,
    )
    .join("");
  const selectedNav = $("nav").querySelector(".nav-button.active");
  if (selectedNav && $("nav").scrollWidth > $("nav").clientWidth)
    $("nav").scrollLeft = Math.max(
      0,
      selectedNav.offsetLeft - $("nav").offsetLeft - 8,
    );
  const expanded = $("content").querySelector(".wireguard-details")?.open;
  const pickerFocused = document.activeElement?.id === "topologySite";
  $("content").innerHTML = server ? serverView() : nodeView();
  if (pickerFocused) $("topologySite")?.focus({ preventScroll: true });
  if (expanded && $("content").querySelector(".wireguard-details"))
    $("content").querySelector(".wireguard-details").open = true;
  if (page === "security") loadSecurity();
  if (page === "network") loadOriginNetwork();
}
async function refresh() {
  try {
    info = await api("/api/state");
    render();
  } catch (e) {
    if (!info) $("content").innerHTML = empty("无法读取管理数据", e.message);
    else notify(e.message, true);
  }
}
