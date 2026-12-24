"use strict";
const $ = (id) => document.getElementById(id);
const esc = (v) =>
  String(v ?? "").replace(
    /[&<>"']/g,
    (c) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        c
      ],
  );
let info = null,
  page = location.hash.slice(1) || "overview",
  submitAction = null,
  toastTimer,
  working = false;
let activityPending = true;
for (const event of ["pointerdown", "keydown", "input", "wheel", "touchstart"])
  document.addEventListener(
    event,
    () => {
      activityPending = true;
    },
    { passive: true },
  );
const sessionChannel =
  typeof BroadcastChannel === "function"
    ? new BroadcastChannel("edge-manager-session")
    : null;
if (sessionChannel)
  sessionChannel.addEventListener("message", (event) => {
    if (event.data === "logout" && info?.auth_required)
      location.replace("/login");
  });
const labels = {
  overview: "概览",
  sites: "网站管理",
  nodes: "前置节点",
  accounts: "Cloudflare",
  settings: "WireGuard 设置",
  security: "CrowdSec",
  events: "调度记录",
  network: "回源网络",
  help: "使用帮助",
};
async function api(path, method = "GET", body) {
  const options = {
    method,
    credentials: "same-origin",
    headers: { "X-Edge-Request": "1" },
  };
  if (activityPending) {
    options.headers["X-Edge-Activity"] = "1";
    activityPending = false;
  }
  if (body !== undefined) {
    options.headers["Content-Type"] = "application/json";
    options.body = JSON.stringify(body);
  }
  const res = await fetch(path, options);
  if (res.status === 401) {
    location.replace("/login");
    throw new Error("登录已失效，请重新登录");
  }
  let data;
  try {
    data = await res.json();
  } catch {
    throw new Error(`请求失败（${res.status}）`);
  }
  if (!res.ok) throw new Error(data.error || `请求失败（${res.status}）`);
  return data;
}
