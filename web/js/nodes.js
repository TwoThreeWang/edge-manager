function nodeForm() {
  open(
    "添加前置机",
    "生成独立 WireGuard 加入配置，由新节点主动连接。",
    formFields([
      input("节点名称", "name", "", { req: true, placeholder: "US West" }),
      input("公网 IPv4", "ip", "", { req: true, placeholder: "203.0.113.20" }),
      input("灰云辅助域名", "target", "", {
        req: true,
        full: true,
        placeholder: "west.edge.example.com",
        hint: "自动创建或验证 DNS Only A 记录",
      }),
      select(
        "辅助域名 Zone",
        "dns_account",
        info.state.accounts.map((x) => [x.id, x.name]),
        "",
        true,
      ),
    ]),
    async (d) => {
      const j = await api("/api/nodes", "POST", Object.fromEntries(d));
      downloadNodeJoin(j);
      page = "nodes";
      history.replaceState(null, "", "#nodes");
      notify("加入配置已生成。可在节点列表查看安装步骤或再次下载。");
    },
    "生成加入配置",
    true,
  );
}
function pendingNode(n) {
  return !n.disabled && (!n.seen || n.seen.startsWith("0001"));
}
function nodeActions(n) {
  return `${action("接入步骤", "node-guide", n.id, "quiet")}${pendingNode(n) ? (n.join_available ? action("下载 JSON", "node-join", n.id) : action("重新生成 JSON", "node-reset", n.id)) : ""}${pendingNode(n) && n.join_available ? action("重置", "node-reset", n.id, "quiet") : ""}${action(n.disabled ? "启用" : "停用", "node-disable", n.id, n.disabled ? "secondary" : "quiet")}${n.disabled ? action("退役", "node-remove", n.id, "danger") : ""}`;
}
function downloadNodeJoin(j) {
  const blob = new Blob([JSON.stringify(j, null, 2)], {
    type: "application/json",
  });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = "node-join.json";
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 2000);
}
