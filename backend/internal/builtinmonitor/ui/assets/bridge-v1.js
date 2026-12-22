"use strict";
(() => {
  const token = new URLSearchParams(location.hash.slice(1)).get("bridge_token");
  const pending = new Map();
  function send(type, values = {}) {
    if (!token || parent === window) throw new Error("请从 sub2api 插件管理中打开此页面");
    const request_id = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2,"0")).join("");
    parent.postMessage({source:"sub2api-plugin-ui", bridge_token:token, type, request_id, ...values}, "*");
    return request_id;
  }
  function request(type, values = {}) {
    return new Promise((resolve, reject) => {
      let id;
      try { id = send(type, values); } catch (error) { reject(error); return; }
      const timer = setTimeout(() => { pending.delete(id); reject(new Error("宿主响应超时，请重试")); }, 120000);
      pending.set(id, {resolve, reject, timer, type});
    });
  }
  addEventListener("message", event => {
    const message = event.data;
    if (event.source !== parent || !message || message.source !== "sub2api-plugin-host" || message.bridge_token !== token) return;
    const item = pending.get(message.request_id);
    if (!item || message.type !== item.type + ".result") return;
    clearTimeout(item.timer); pending.delete(message.request_id);
    if (message.ok) item.resolve(message);
    else item.reject(new Error(message.error || message.result?.message || "宿主拒绝了此操作"));
  });
  addEventListener("pagehide", () => { for (const item of pending.values()) { clearTimeout(item.timer); item.reject(new Error("页面已关闭")); } pending.clear(); });
  window.monitorBridge = {request, send};
})();
