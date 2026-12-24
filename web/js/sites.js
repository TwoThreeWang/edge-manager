async function siteForm(s = {}) {
  const st = info.state;
  if (!st.accounts.length || !st.nodes.length) {
    notify("请先添加 Cloudflare Zone 和前置机。", true);
    page = st.accounts.length ? "nodes" : "accounts";
    render();
    return;
  }
  let origins = [],
    inventory = { containers: [], available: [] },
    inventoryError = "";
  const [inventoryResult, legacyResult] = await Promise.allSettled([
    api("/api/origin-network"),
    api("/api/origins"),
  ]);
  if (inventoryResult.status === "fulfilled") inventory = inventoryResult.value;
  else inventoryError = inventoryResult.reason.message;
  if (legacyResult.status === "fulfilled") origins = legacyResult.value || [];
  const nodes = st.nodes
    .map(
      (n) =>
        `<label class="check"><input type="checkbox" name="nodes" value="${esc(n.id)}" ${(s.nodes || []).includes(n.id) ? "checked" : ""}>${esc(n.name)}</label>`,
    )
    .join("");
  open(
    s.id ? "编辑网站" : "添加网站",
    "一个网站可以分配到多个已注册的前置机。",
    formFields([
      input("业务域名", "domain", s.domain, {
        req: true,
        full: true,
        placeholder: "www.example.com",
      }),
      originModes(s),
      select(
        "Cloudflare Zone",
        "account",
        st.accounts.map((x) => [x.id, x.name]),
        s.account,
      ),
      input("原 Tunnel 目标（已代理记录可自动识别）", "tunnel", s.tunnel, {
        full: true,
        placeholder: "UUID.cfargotunnel.com",
      }),
      `<div class="section-label full">访问线路</div>`,
      `<div class="form-group full"><label>可用前置机</label><div class="checkbox-list">${nodes}</div></div>`,
      select(
        "首选前置机",
        "preferred",
        st.nodes.map((x) => [x.id, x.name]),
        s.preferred,
      ),
      input("非缓存探活路径", "health", s.health || "/health", { req: true }),
      `<div class="section-label full">定时调度</div>`,
      select(
        "调度模式",
        "mode",
        [
          ["cf", "固定 Cloudflare Tunnel"],
          ["edge", "固定前置机（需通过探活）"],
          ["auto", "按定时自动调度"],
        ],
        s.mode || "cf",
      ),
      input("切至前置机", "start", s.start || "19:30", {
        type: "time",
        req: true,
      }),
      input("切回 Cloudflare", "end", s.end || "00:30", {
        type: "time",
        req: true,
      }),
      `<details class="config-section full" ${s.ga_id ? "open" : ""}><summary><span>GA 第一方统计</span><small>${s.ga_id ? "已启用" : "可选"}</small></summary>${formFields(
        [
          input("Google tag ID", "ga_id", s.ga_id, {
            placeholder: "G-XXXXXXXXXX",
            hint: "留空不启用",
          }),
          input("第一方测量路径", "ga_path", s.ga_path || "/mg", {
            placeholder: "/mg",
            hint: "与站点使用的路径保持一致",
          }),
        ],
      )}</details>`,
      `<details class="config-section full" ${s.cache_paths?.length || (s.rate !== undefined && s.rate !== 200) ? "open" : ""}><summary><span>高级设置</span><small>限流与缓存</small></summary>${formFields(
        [
          input("每 IP / 10 秒请求上限（0 为关闭）", "rate", s.rate ?? 200, {
            type: "number",
            full: true,
          }),
          input(
            "静态缓存目录（逗号分隔）",
            "cache_paths",
            (s.cache_paths || []).join(", "),
            {
              full: true,
              placeholder: "/assets/, /static/",
              hint: "留空关闭；仅缓存源站允许公开缓存的响应",
            },
          ),
        ],
      )}</details>`,
    ]),
    async (d) => {
      let v = originRequest(Object.fromEntries(d));
      v.nodes = d.getAll("nodes");
      v.rate = Number(v.rate || 0);
      v.cache_paths = (v.cache_paths || "")
        .split(",")
        .map((p) => p.trim())
        .filter(Boolean);
      v.id = s.id || "";
      v.record = s.record || "";
      v.mode = v.mode || s.mode || "cf";
      await api("/api/sites", "POST", v);
      notify("网站配置已保存，等待节点同步。");
    },
    "保存",
    true,
  );
  setupOriginForm(s, inventory, origins, inventoryError);
}
