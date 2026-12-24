"use strict";

const form = document.getElementById("loginForm");
const password = document.getElementById("password");
const toggle = document.getElementById("togglePassword");
const error = document.getElementById("loginError");
const submit = document.getElementById("loginSubmit");

toggle.addEventListener("click", () => {
  const showing = password.type === "password";
  password.type = showing ? "text" : "password";
  toggle.textContent = showing ? "隐藏" : "显示";
  toggle.setAttribute("aria-label", showing ? "隐藏密码" : "显示密码");
  toggle.setAttribute("aria-pressed", String(showing));
});

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (submit.disabled) return;
  error.hidden = true;
  submit.disabled = true;
  submit.textContent = "正在登录…";
  try {
    const res = await fetch("/api/auth/login", {
      method: "POST",
      headers: { "Content-Type": "application/json", "X-Edge-Request": "1" },
      credentials: "same-origin",
      body: JSON.stringify(Object.fromEntries(new FormData(form))),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "登录失败");
    password.value = "";
    location.replace("/");
  } catch (e) {
    error.textContent = e.message || "无法连接管理端";
    error.hidden = false;
    password.focus();
  } finally {
    submit.disabled = false;
    submit.textContent = "登录";
  }
});
