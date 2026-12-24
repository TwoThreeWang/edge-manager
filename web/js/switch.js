function switchForm(s) {
  open(
    "切换访问线路",
    s.domain,
    formFields([
      select(
        "调度模式",
        "mode",
        [
          ["auto", "按定时自动调度"],
          ["cf", "固定 Cloudflare Tunnel"],
          ["edge", "固定前置机（需通过探活）"],
        ],
        s.mode,
      ),
      select(
        "首选前置机",
        "node",
        info.state.nodes
          .filter((n) => s.nodes.includes(n.id))
          .map((n) => [n.id, n.name]),
        s.preferred,
      ),
    ]),
    async (d) => {
      await api(`/api/sites/${s.id}/mode`, "POST", Object.fromEntries(d));
      notify("切换请求已处理");
    },
    "确认切换",
  );
}
