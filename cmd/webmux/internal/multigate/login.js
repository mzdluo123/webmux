"use strict";
// The server marks only the canonical unauthenticated login response.
if (document.body.hasAttribute("data-webmux-signed-out") && typeof BroadcastChannel === "function") {
 const channel = new BroadcastChannel("webmux:auth:" + (document.body.dataset.base || ""));
 channel.postMessage("signed-out");
 channel.close();
}
const form = document.getElementById("password-form");
const send = document.getElementById("password-submit");
const field = document.getElementById("password");
const toggle = document.getElementById("toggle-password");
const sso = document.getElementById("sso-link");
const progress = document.getElementById("login-progress");
const error = document.getElementById("login-error");
let pending = false;
if (error) error.focus();
if (toggle && field) {
 toggle.hidden = false;
 toggle.addEventListener("click", () => {
  const visible = field.type === "password";
  field.type = visible ? "text" : "password";
  toggle.setAttribute("aria-pressed", String(visible));
  toggle.textContent = visible ? "隐藏" : "显示";
 });
}
function start(message) {
 if (pending) return false;
 pending = true;
 if (send) { send.disabled = true; send.setAttribute("aria-busy", "true"); }
 if (sso) sso.setAttribute("aria-disabled", "true");
 progress.textContent = message;
 return true;
}
if (form) form.addEventListener("submit", event => {
 if (!start("正在验证账号…")) event.preventDefault();
});
if (sso) sso.addEventListener("click", event => {
 if (!start("正在前往统一身份登录…")) event.preventDefault();
});
window.addEventListener("pageshow", event => {
 pending = false;
 if (send) { send.disabled = false; send.removeAttribute("aria-busy"); }
 if (sso) sso.removeAttribute("aria-disabled");
 progress.textContent = "";
 if (field) { field.type = "password"; if (event.persisted) field.value = ""; }
 if (toggle) { toggle.setAttribute("aria-pressed", "false"); toggle.textContent = "显示"; }
});

