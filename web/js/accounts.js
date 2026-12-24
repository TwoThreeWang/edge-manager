function accountForm(a = {}) {
  open(
    a.id ? "编辑 Zone" : "添加 Cloudflare Zone",
    "DNS 切换和证书签发分别使用独立凭据。",
    formFields([
      input("名称", "name", a.name, {
        req: true,
        placeholder: "我的网站 Zone",
      }),
      input("Zone ID", "zone", a.zone, { req: true }),
      input("DNS API Token", "token", "", {
        type: "password",
        req: !a.id && !info.demo,
        full: true,
        hint: a.id ? "留空保留原凭据" : "DNS Edit，限定到该 Zone",
      }),
      input("证书 DNS-01 Token", "acme_token", "", {
        type: "password",
        full: true,
        hint: "单独用于前置机证书验证；留空编辑时保留原值",
      }),
    ]),
    async (d) => {
      await api("/api/accounts", "POST", {
        ...Object.fromEntries(d),
        id: a.id || "",
      });
      notify("Zone 已保存");
    },
    "保存",
    true,
  );
}
