function settingsForm() {
  const s = info.state.settings;
  open(
    "WireGuard 设置",
    "使用已运行的宿主机 WireGuard 配置。",
    formFields([
      input("源站公网 Endpoint", "endpoint", s.endpoint, {
        req: true,
        full: true,
        placeholder: "203.0.113.10:51820",
      }),
      input("WireGuard 地址", "wg_address", s.wg_address, { req: true }),
      input("接口", "interface", s.interface, { req: true }),
      input("节点同步地址", "sync_url", s.sync_url, { req: true, full: true }),
      input("时区", "timezone", s.timezone, {
        req: true,
        full: true,
        placeholder: "Asia/Shanghai",
      }),
    ]),
    async (d) => {
      await api("/api/settings", "POST", {
        ...Object.fromEntries(d),
        public_key: s.public_key || "",
      });
      notify("设置已保存");
    },
    "保存",
    true,
  );
}
