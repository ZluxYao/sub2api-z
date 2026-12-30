"use strict";
(() => {
  // The host's sandbox panel keeps using its original postMessage bridge.
  if (!location.pathname.startsWith("/account-monitor/")) return;
  const url = new URL(location.href);
  let menuToken = url.searchParams.get("token") || "";
  // The original custom-menu implementation appends the login token. Never keep
  // it in the visible URL, storage, links, logs, or subsequent Referer headers.
  history.replaceState(null, "", location.pathname);
  let storageSeen = false;
  let pluginIDPromise = null;
  let identity = "";
  let authLost = false;
  let stepUpPending = null;
  let groupCache = {token:"", groups:[], nextRefresh:0, warning:""};
  const element = (tag, text, className) => {
    const el = document.createElement(tag);
    if (text !== undefined) el.textContent = text;
    if (className) el.className = className;
    return el;
  };
  function currentToken() {
    try {
      const stored = localStorage.getItem("auth_token");
      if (stored) { storageSeen = true; menuToken = ""; return stored; }
      if (storageSeen) return ""; // Do not resurrect an old URL token after logout.
    } catch { /* A menu token can be used in memory if browser storage is blocked. */ }
    return menuToken;
  }
  function requireLogin(message) {
    if (authLost) return;
    authLost = true;
    window.dispatchEvent(new Event("monitor.auth-lost"));
    if (stepUpPending) stepUpPending.cancel();
    for (const dialog of document.querySelectorAll("dialog[open]")) dialog.close();
    document.querySelector("main").hidden = true;
    const panel = element("section", undefined, "web-login");
    panel.append(element("div", "账号管理", "web-login-brand"), element("h1", "需要管理员登录"), element("p", message));
    const actions = element("div", undefined, "web-login-actions");
    const login = element("a", "前往登录", "web-button primary");
    login.href = "/login"; login.target = "_top";
    const retry = element("button", "登录后重新连接"); retry.addEventListener("click", () => location.reload());
    actions.append(login, retry); panel.append(actions); document.body.append(panel);
  }
  function apiError(status, body) {
    const markers = [body?.reason, body?.code];
    const marker = markers.find(v => typeof v === "string" && v.startsWith("STEP_UP")) || "";
    let message = typeof body?.message === "string" ? body.message : `请求失败（HTTP ${status}）`;
    if (marker === "STEP_UP_TOTP_NOT_ENABLED") message = "请先在原版后台个人设置中开启两步验证，再重试。";
    else if (marker && marker !== "STEP_UP_REQUIRED") message = "当前会话无法完成二次验证，请返回原版后台检查登录和两步验证设置。";
    if (markers.includes("OPS_DISABLED")) message = "官方运维监控未开启，无法读取上游错误日志。";
    const error = new Error(message); error.status = status; error.marker = marker;
    if (markers.includes("OPS_DISABLED")) error.opsDisabled = true;
    return error;
  }
  async function api(path, {method = "GET", body, token = currentToken(), raw = false, local = false, signal} = {}) {
    if (!token || authLost) {
      requireLogin("请先在同一个 sub2api 站点登录管理员账户，再重新打开此页面。");
      throw new Error("请先登录管理员账户。");
    }
    const controller = new AbortController();
    const abort=()=>controller.abort();
    if(signal?.aborted)abort();
    signal?.addEventListener("abort",abort,{once:true});
    const timer = setTimeout(abort, 30000);
    try {
      const headers = {Authorization: "Bearer " + token, "Accept": "application/json", "X-Admin-UI-Request": "1"};
      if (body !== undefined) headers["Content-Type"] = "application/json";
      if (local) {
        headers["X-Account-Monitor-Authorization"] = headers.Authorization; delete headers.Authorization;
        // The site's proxy forwards `$uri` without the query string; repeat it in a header.
        const query = path.includes("?") ? path.slice(path.indexOf("?") + 1) : "";
        if (query) headers["X-Account-Monitor-Query"] = query;
      }
      const response = await fetch((local ? "/account-monitor/api" : "/api/v1") + path, {
        method, headers, body: body === undefined ? undefined : JSON.stringify(body),
        credentials: "same-origin", cache: "no-store", redirect: "error", referrerPolicy: "no-referrer", signal: controller.signal
      });
      let data;
      try { data = await response.json(); } catch { throw new Error("后台返回了非 JSON 内容，请检查网页反向代理路径。"); }
      if (!response.ok || (!raw && data.code !== 0)) {
        const error = apiError(response.status, data);
        if (response.status === 401 || (response.status === 403 && !error.marker)) requireLogin("登录已失效或当前账户没有管理员权限，请返回原版后台重新登录。");
        throw error;
      }
      if (currentToken() !== token || authLost) { requireLogin("登录账户已变化，请重新连接。"); throw new Error("登录账户已变化，请重新连接。"); }
      return raw ? data : data.data;
    } catch (error) {
      if (error.name === "AbortError") throw new Error("后台响应超时，请重试。");
      throw error;
    } finally { clearTimeout(timer);signal?.removeEventListener("abort",abort); }
  }
  async function pluginID() {
    const token = currentToken();
    if (token !== identity) { identity = token; pluginIDPromise = null; }
    if (!pluginIDPromise) {
      pluginIDPromise = api("/admin/plugins").then(items => {
        const plugin = Array.isArray(items) && items.find(item => item.plugin_key === "local.account-monitor");
        if (!plugin || !Number.isSafeInteger(plugin.id) || plugin.id <= 0) throw new Error("未找到账号检测插件，请先在原版插件管理中安装并启用。");
        return plugin.id;
      }).catch(error => { pluginIDPromise = null; throw error; });
    }
    return pluginIDPromise;
  }
  function verifyStepUp(token) {
    if (stepUpPending) return stepUpPending.promise;
    const dialog = element("dialog", undefined, "web-step-up");
    dialog.setAttribute("aria-labelledby", "web-step-up-title");
    const head = element("div", undefined, "dialog-head");
    const title = element("h2", "管理员二次验证"); title.id = "web-step-up-title"; head.append(title);
    const form = element("form", undefined, "web-step-up-form");
    form.append(element("p", "输入身份验证器中的 6 位验证码，验证后继续刚才的操作。", "field-hint"));
    const label = element("label", "验证码"), input = element("input");
    input.inputMode = "numeric"; input.autocomplete = "one-time-code"; input.maxLength = 6; input.pattern = "[0-9]{6}"; input.required = true;
    label.append(input); form.append(label);
    const errorText = element("p", "", "web-step-up-error"); errorText.setAttribute("role", "alert"); form.append(errorText);
    const buttons = element("div", undefined, "web-login-actions");
    const cancel = element("button", "取消"), submit = element("button", "验证并继续", "primary"); cancel.type = "button"; submit.type = "submit";
    buttons.append(cancel, submit); form.append(buttons); dialog.append(head, form); document.body.append(dialog);
    let resolve, reject;
    const promise = new Promise((yes, no) => { resolve = yes; reject = no; });
    function finish(ok) {
      input.value = ""; dialog.close(); dialog.remove(); stepUpPending = null;
      ok ? resolve() : reject(Object.assign(new Error("已取消二次验证，操作未重试。"),{cancelled:true}));
    }
    stepUpPending = {promise, cancel:() => finish(false)};
    cancel.addEventListener("click", () => finish(false));
    dialog.addEventListener("cancel", event => { event.preventDefault(); if (!submit.disabled) finish(false); });
    form.addEventListener("submit", async event => {
      event.preventDefault();
      if (!/^[0-9]{6}$/.test(input.value)) { errorText.textContent = "请输入 6 位数字。"; return; }
      if (currentToken() !== token) { finish(false); requireLogin("登录账户已变化，请重新连接。"); return; }
      cancel.disabled = true; submit.disabled = true; errorText.textContent = "";
      const code = input.value; input.value = "";
      try {
        const result = await api("/user/totp/step-up", {method:"POST", body:{code}, token});
        if (result?.verified !== true) throw new Error("未取得二次验证授权，请重试。");
        if (stepUpPending?.promise === promise) finish(true);
      } catch (error) { errorText.textContent = error.message; }
      finally { cancel.disabled = false; submit.disabled = false; input.focus(); }
    });
    dialog.showModal(); input.focus(); return promise;
  }
  async function sensitive(action) {
    const token = currentToken();
    try { return await action(token); }
    catch (error) {
      if (error.marker !== "STEP_UP_REQUIRED") throw error;
      await verifyStepUp(token);
      if (currentToken() !== token) throw new Error("登录账户已变化，请重新打开页面。");
      return action(token); // Retry once, only after the host has granted step-up.
    }
  }
  async function groupDirectory(force) {
    const token = currentToken();
    if (groupCache.token !== token) groupCache = {token, groups:[], nextRefresh:0, warning:""};
    const cache = groupCache;
    if (!force && Date.now() < cache.nextRefresh) return cache;
    try {
      const groups = await api("/admin/groups/all?include_inactive=true", {token});
      if (!Array.isArray(groups)) throw new Error("分组接口返回格式不正确");
      cache.groups = groups.filter(g => Number.isSafeInteger(g?.id) && g.id > 0 && typeof g.name === "string" && g.name.trim()).map(g => ({id:g.id, name:g.name.trim()}));
      cache.warning = "";
    } catch (error) {
      if (error.status === 401 || error.status === 403 || authLost) throw error;
      cache.warning = "分组名称暂时同步失败，已保留上次名称；未知分组显示 ID。点击刷新可重试。";
    }
    cache.nextRefresh = Date.now() + 60000;
    return cache;
  }
  function groupIDs(value) {
    if (!Array.isArray(value) || value.length > 1000 || value.some(id => !Number.isSafeInteger(id) || id <= 0)) throw new Error("账号分组 ID 无效");
    return [...new Set(value)].sort((a,b)=>a-b);
  }
  const authModeOf = row => (String(row?.openai_auth_mode || row?.credentials?.auth_mode || "").trim().toLowerCase() === "siwc") ? "siwc" : "";
  const dualAuthOf = row => {
    const auth_mode = authModeOf(row);
    const has_siwc_auth = typeof row?.has_openai_siwc_auth === "boolean" ? row.has_openai_siwc_auth : auth_mode === "siwc";
    const has_oa_auth = typeof row?.has_openai_oa_auth === "boolean" ? row.has_openai_oa_auth : (row?.type === "oauth" && auth_mode !== "siwc");
    const siwc_eligibility = has_siwc_auth ? String(row?.siwc_eligibility || row?.credentials?.siwc_eligibility || "unverified").trim().toLowerCase() : "";
    const siwc_eligibility_error = has_siwc_auth ? String(row?.siwc_eligibility_error || row?.credentials?.siwc_eligibility_error || "").trim() : "";
    const siwc_checked_at = has_siwc_auth ? String(row?.siwc_checked_at || row?.credentials?.siwc_checked_at || "").trim() : "";
    return {auth_mode, has_oa_auth, has_siwc_auth, siwc_eligibility, siwc_eligibility_error, siwc_checked_at};
  };
  // apikey: standalone OpenAI API key accounts and supplier channel accounts.
  function accountView(account, id, apikey = false) {
    if (account?.id !== id || account.platform !== "openai" || !(account.type === "oauth" || apikey && account.type === "apikey") || typeof account.schedulable !== "boolean") throw new Error("账号数据不匹配，请刷新后重试。");
    return {id, account_type:account.type, ...dualAuthOf(account), name:account.name, schedule_enabled:account.schedulable, status:account.status, group_ids:groupIDs(account.group_ids ?? []), proxy_id:Number.isSafeInteger(account.proxy_id) && account.proxy_id > 0 ? account.proxy_id : 0,
      concurrency:Number.isSafeInteger(account.concurrency) ? account.concurrency : 0, load_factor:Number.isSafeInteger(account.load_factor) && account.load_factor > 0 ? account.load_factor : 0,
      priority:Number.isSafeInteger(account.priority) ? account.priority : 0, rate_multiplier:Number.isFinite(account.rate_multiplier) ? account.rate_multiplier : 1};
  }
  // Model restriction as the original account editor stores it: credentials.model_mapping,
  // identity entries are the whitelist, other entries are mappings. Passthrough without the
  // model filter ignores it (the original editor then disables this section).
  function modelsOf(row) {
    const m = row?.credentials?.model_mapping, mapping = Object.create(null);
    for (const [k, v] of Object.entries(m && typeof m === "object" ? m : {})) if (typeof v === "string") mapping[k] = v;
    const e = row?.extra || {};
    return {mapping, shadow:!!row?.parent_plan_type || !!row?.parent_email,
      disabled:(e.openai_passthrough === true || e.openai_oauth_passthrough === true) && e.openai_passthrough_model_filter !== true};
  }
  const sameMapping = (a, b) => JSON.stringify(Object.entries(a || {}).sort()) === JSON.stringify(Object.entries(b || {}).sort());
  const isShadow = row => !!(row.parent_account_id || row.parent_plan_type || row.parent_email || row.quota_dimension === "spark");
  function protectionOf(row) {
    if (!row || row.platform !== "openai" || !["oauth", "setup-token"].includes(row.type) || isShadow(row)) return null;
    const e = row.extra && typeof row.extra === "object" ? row.extra : {};
    const hasSessions = Object.prototype.hasOwnProperty.call(e, "max_sessions") && e.max_sessions != null;
    const hasRpm = Object.prototype.hasOwnProperty.call(e, "base_rpm") && e.base_rpm != null;
    const rawSessions = hasSessions ? Number(e.max_sessions) : null;
    const rawRpm = hasRpm ? Number(e.base_rpm) : null;
    const rawIdle = typeof e.session_idle_timeout_minutes === "number" && e.session_idle_timeout_minutes > 0 ? Math.trunc(e.session_idle_timeout_minutes) : null;
    const mode = (hasSessions && rawSessions <= 0) || (hasRpm && rawRpm <= 0) ? "disabled" : (hasSessions || hasRpm) ? "manual" : "preset";
    return {
      global_enabled: row.protection_global_enabled !== false,
      plan_tier: String(row.protection_plan_tier || "plus"),
      recommended_concurrency: Number.isSafeInteger(row.recommended_concurrency) && row.recommended_concurrency > 0 ? row.recommended_concurrency : 0,
      max_sessions: Number.isSafeInteger(row.max_sessions) && row.max_sessions > 0 ? row.max_sessions : 0,
      session_idle_timeout_minutes: Number.isSafeInteger(row.session_idle_timeout_minutes) && row.session_idle_timeout_minutes > 0 ? row.session_idle_timeout_minutes : 5,
      active_sessions: Number.isSafeInteger(row.active_sessions) && row.active_sessions > 0 ? row.active_sessions : 0,
      max_sessions_source: String(row.max_sessions_source || ""),
      base_rpm: Number.isSafeInteger(row.base_rpm) && row.base_rpm > 0 ? row.base_rpm : 0,
      current_rpm: Number.isSafeInteger(row.current_rpm) && row.current_rpm > 0 ? row.current_rpm : 0,
      rpm_soft_limit: Number.isSafeInteger(row.rpm_soft_limit) && row.rpm_soft_limit > 0 ? row.rpm_soft_limit : 0,
      base_rpm_source: String(row.base_rpm_source || ""),
      mode,
      raw_sessions: rawSessions,
      raw_rpm: rawRpm,
      raw_idle: rawIdle
    };
  }
  // The host deletes Spark children with their parent. Read every page before
  // offering deletion, then recheck the exact scope, including after step-up.
  async function deletionScope(id, token) {
    const children = [], seen = new Set();
    const describe = (row, allowAPIKey = false) => {
      const a = accountView(row, row.id, allowAPIKey);
      if (typeof a.name !== "string") throw Error("无法核对账号名称。");
      return {id:a.id, name:a.name, group_ids:a.group_ids, created_at:row.created_at || "", account_type:row.type};
    };
    const row = await api("/admin/accounts/" + id, {token});
    if (row?.id !== id || row.platform !== "openai" || isShadow(row) || !["oauth", "apikey"].includes(row.type)) {
      throw Error("仅支持删除 OpenAI OAuth 主账号或 OpenAI API Key 账号。");
    }
    if (row.type === "apikey") {
      for await (const items of apiKeyPages(token, {strict:true})) {
        for (const item of items) {
          if (!Number.isSafeInteger(item.id) || item.id <= 0 || seen.has(item.id)) throw Error("账号列表有变化，请重新核对。");
          seen.add(item.id);
        }
      }
      if (!seen.has(id)) throw Error("账号已不在原版列表，请刷新。");
      return {account:describe(row, true), children};
    }
    for await (const items of oauthPages(token, {strict:true})) {
      for (const item of items) {
        if (!Number.isSafeInteger(item.id) || item.id <= 0 || seen.has(item.id)) throw Error("账号列表有变化，请重新核对。");
        seen.add(item.id);
        if (item.parent_account_id === id) children.push(describe(item));
      }
    }
    if (!seen.has(id)) throw Error("账号已不在原版列表，请刷新。");
    return {account:describe(row), children};
  }
  const tokenKeys = ["refresh_token","id_token","email","chatgpt_account_id","chatgpt_user_id","organization_id","plan_type","subscription_expires_at","client_id","auth_mode","scope","device_id","siwc_subject","earliest_refresh_at"];
  async function accountRequest(type, values) {
    const id = values.account_id;
    if (!Number.isSafeInteger(id) || id <= 0) throw new Error("账号 ID 无效");
    const path = "/admin/accounts/" + id;
    if (type === "account.delete-preview") return deletionScope(id, currentToken());
    if (type === "account.delete") return sensitive(async token => {
      const scope = await deletionScope(id, token);
      if (values.scope?.account?.account_type && scope.account.account_type !== values.scope.account.account_type) {
        throw Error("账号类型不匹配，请重新核对。");
      }
      if (JSON.stringify(values.scope) !== JSON.stringify(scope)) throw Error("账号名称、分组或关联账号已变化，请重新核对。");
      try {
        const result = await api(path, {method:"DELETE", token});
        if (!result?.message) throw Error();
      } catch (error) {
        if (error.marker) throw error;
        throw Error("未确认删除结果，请先刷新原版账号列表，核对主账号和关联账号。");
      }
      return {deleted:true};
    });
    if (type === "account.load") {
      const row = await api(path);
      const isKey = row?.type === "apikey";
      return {account:accountView(row, id, true), naming:namingMetadata(row), subscription:isKey ? {label:"API", expires_at:""} : subscriptionOf(row), pause:isKey ? null : window.monitorConcurrency.pauseOf(row), protection:isKey ? null : protectionOf(row), models:modelsOf(row)};
    }
    if (type === "account.refresh") {
      // Original "刷新令牌": exchanges the stored refresh token, also re-reads plan and expiry.
      const data = await sensitive(token => api(path + "/refresh", {method:"POST", token}));
      const row = data && typeof data === "object" && data.account && typeof data.account === "object" ? data.account : data;
      return {account:accountView(row, id), subscription:subscriptionOf(row), plan:rawPlan(row),
        warning:data?.warning === "missing_project_id_temporary" ? "令牌已刷新，但暂未取到 project_id，后台会自动重试。" : ""};
    }
    if (type === "account.reauth-url") {
      // Native sub2api-z PKCE OAuth2 (Codex or SIWC) using this account's saved proxy.
      const row = accountView(await api(path), id);
      const flow = values.flow === "siwc" ? "siwc" : "";
      const body = {...(row.proxy_id ? {proxy_id:row.proxy_id} : {}), ...(flow ? {flow, account_id:id} : {})};
      const data = await api("/admin/openai/generate-auth-url", {method:"POST", body});
      if (typeof data?.auth_url !== "string" || typeof data?.session_id !== "string") throw Error("授权链接生成失败");
      let state = String(data.state || "");
      if (!state) { try { state = new URL(data.auth_url).searchParams.get("state") || ""; } catch {} }
      return {
        auth_url: data.auth_url,
        session_id: data.session_id,
        state,
        redirect_uri: data.redirect_uri || "",
        flow: flow || "codex",
        native_oauth: true,
      };
    }
    if (type === "account.reauth") {
      // Accepts the full callback URL (required for SIWC so code/state/client_id stay intact) or bare code for Codex OAuth.
      const flow = values.flow === "siwc" ? "siwc" : "codex";
      const raw = String(values.code || "").trim();
      let code = raw, state = String(values.state || ""), clientId = "";
      try {
        const u = new URL(raw);
        code = u.searchParams.get("code") || "";
        state = u.searchParams.get("state") || state;
        clientId = u.searchParams.get("client_id") || "";
      } catch {}
      if (flow === "siwc") {
        if (!code || !values.session_id || !state) throw Error("SIWC 重新授权请粘贴浏览器地址栏中的完整回调地址（需包含 code、state 和 client_id）");
      } else if (!code || !values.session_id || !state) {
        throw Error("请粘贴授权后浏览器地址栏中的完整回调地址（含 code 和 state）");
      }
      const row = accountView(await api(path), id);
      const exchangeBody = {
        session_id: values.session_id,
        code: flow === "siwc" && raw.includes("://") ? raw : code,
        state,
        ...(clientId ? {client_id: clientId} : {}),
        ...(row.proxy_id ? {proxy_id: row.proxy_id} : {}),
      };
      const updated = await sensitive(async token => {
        const t = await api("/admin/openai/exchange-code", {method:"POST", token, body:exchangeBody});
        if (!t?.access_token) throw Error("授权码换取令牌失败");
        const credentials = {access_token:t.access_token, expires_at:t.expires_at};
        for (const k of tokenKeys) {
          const val = t[k];
          if (val !== undefined && val !== null && val !== "" && val !== 0) credentials[k] = val;
        }
        const extra = {};
        for (const k of ["email","name","privacy_mode"]) if (t[k]) extra[k] = t[k];
        // Dual-auth preservation: binding SIWC preserves OA and saves SIWC as unverified standby
        // (user manually verifies via /siwc-verify before enabling SIWC for live requests).
        if (flow === "siwc") {
          return api(path + "/siwc-binding", {method:"POST", token, body:{action:"bind_siwc", credentials, ...(Object.keys(extra).length ? {extra} : {})}});
        }
        if (row.has_siwc_auth) {
          return api(path + "/siwc-binding", {method:"POST", token, body:{action:"bind_oa", credentials, ...(Object.keys(extra).length ? {extra} : {})}});
        }
        return api(path + "/apply-oauth-credentials", {method:"POST", token, body:{type:"oauth", credentials, ...(Object.keys(extra).length ? {extra} : {})}});
      });
      const fresh = updated && typeof updated === "object" && updated.id === id ? updated : await api(path);
      return {account:accountView(fresh, id), subscription:subscriptionOf(fresh), naming:namingMetadata(fresh)};
    }
    if (type === "account.siwc-mode") {
      const mode = values.mode === "siwc" ? "siwc" : "codex";
      const updated = await sensitive(token => api(path + "/siwc-binding", {method:"POST", token, body:{action:"set_mode", mode}}));
      const fresh = updated && typeof updated === "object" && updated.id === id ? updated : await api(path);
      return {account:accountView(fresh, id), subscription:subscriptionOf(fresh)};
    }
    if (type === "account.siwc-verify") {
      const res = await sensitive(token => api(path + "/siwc-verify", {method:"POST", token}));
      const fresh = res?.account && typeof res.account === "object" && res.account.id === id ? res.account : await api(path);
      return {
        verified: Boolean(res?.verified),
        eligibility: String(res?.eligibility || ""),
        status_code: Number(res?.status_code || 0),
        model: String(res?.model || ""),
        error: String(res?.error || ""),
        checked_at: String(res?.checked_at || ""),
        account: accountView(fresh, id),
        subscription: subscriptionOf(fresh),
      };
    }
    if (type === "account.group-options") {
      const directory = await groupDirectory(true);
      if (directory.warning) throw new Error(directory.warning);
      return {groups:directory.groups};
    }
    if (type === "account.update") {
      const changes=values.changes||{}, original=values.original||{};
      if(Object.keys(changes).some(k=>!["name","group_ids","proxy_id","concurrency","load_factor","priority","rate_multiplier"].includes(k)))throw Error("不支持的账号字段");
      // Same limits as the original account editor; load_factor 0 clears it (follows concurrency).
      const ints={concurrency:[1,10000,"并发"],load_factor:[0,10000,"负载因子"],priority:[1,100000,"优先级"]};
      for(const [k,[min,max,label]] of Object.entries(ints))if(Object.hasOwn(changes,k)&&(!Number.isSafeInteger(changes[k])||changes[k]<min||changes[k]>max))throw Error(`${label}须为 ${min}–${max} 的整数`);
      if(Object.hasOwn(changes,"rate_multiplier")&&(!Number.isFinite(changes.rate_multiplier)||changes.rate_multiplier<0||changes.rate_multiplier>1000))throw Error("费率倍数须为 0–1000");
      if(Object.hasOwn(changes,"proxy_id") && (!Number.isSafeInteger(changes.proxy_id)||changes.proxy_id<0))throw Error("代理无效");
      if(Object.hasOwn(changes,"name") && (typeof changes.name!=="string"||!changes.name.trim()||changes.name.length>200))throw Error("账号名称须为 1–200 个字符");
      if(Object.hasOwn(changes,"group_ids"))changes.group_ids=groupIDs(changes.group_ids);
      const same=(k,a,b)=>k==="group_ids"?JSON.stringify(groupIDs(a))===JSON.stringify(groupIDs(b)):k==="rate_multiplier"?Math.abs(a-b)<1e-9:a===b;
      const result=await sensitive(async token=>{
        const row = await api(path,{token});
        const current = accountView(row,id,true), body = {};
        if (values.naming) {
          const fresh = namingMetadata(row);
          if (!same("group_ids", fresh.group_ids, values.naming.group_ids) || fresh.email !== values.naming.email || fresh.plan !== values.naming.plan || row.status !== "active") {
            throw Error("账号通道、套餐、邮箱或状态已变化，请重新预览。");
          }
        }
        for(const [key,value] of Object.entries(changes)) {
          if(same(key,current[key],value))continue;
          if(!same(key,current[key],original[key]))throw Error("账号资料已被其他页面修改，请关闭后重新打开核对。");
          body[key]=value;
        }
        if(!Object.keys(body).length)return current;
        return accountView(await api(path,{method:"PUT",token,body}),id,true);
      });
      for(const [key,value] of Object.entries(changes))if(!same(key,result[key],value))throw Error("后台未确认账号修改，请重新打开核对。");
      return {account:result};
    }
    if (type === "account.model-mapping") {
      const mapping = values.mapping;
      validateMapping(mapping);
      const saved = await sensitive(async token => {
        const row = await api(path, {token});
        if (row?.id !== id || row.platform !== "openai" || !["oauth", "apikey"].includes(row.type)) throw Error("账号数据不匹配，请刷新后重试。");
        const cur = modelsOf(row);
        if (cur.shadow) throw Error("影子账号跟随母账号，不能单独设置模型");
        if (!sameMapping(cur.mapping, values.original)) throw Error("模型设置已被其他页面修改，请关闭后重新打开核对。");
        if (sameMapping(cur.mapping, mapping)) return row;
        // Send back all (redacted) credentials like the original editor: the host keeps
        // tokens it did not receive, but non-secret keys not sent would be removed.
        const credentials = {...(row.credentials || {})};
        if (Object.keys(mapping).length) credentials.model_mapping = {...mapping}; else delete credentials.model_mapping;
        return api(path, {method:"PUT", token, body:{credentials}});
      });
      const after = modelsOf(saved);
      if (!sameMapping(after.mapping, mapping)) throw Error("后台未确认模型设置，请重新打开核对。");
      return {models:after};
    }
    if (type === "account.pause") {
      // Auto-pause thresholds (share 0–1, 0 = follow the ops default). Written through the
      // original bulk edit, which merges extra key by key, so no other account setting changes.
      const wanted = values.thresholds || {}, extra = {};
      for (const [w, v] of Object.entries(wanted)) {
        if (!["5h","7d"].includes(w) || typeof v !== "number" || !Number.isFinite(v) || v < 0 || v > 1) throw Error("停调阈值须为 1–100%，或留空跟随默认");
        extra[`auto_pause_${w}_threshold`] = Math.round(v * 1000) / 1000;
      }
      if (!Object.keys(extra).length) throw Error("没有要修改的停调阈值");
      const pause = await sensitive(async token => {
        const before = window.monitorConcurrency.pauseOf(await api(path, {token}));
        for (const w of Object.keys(wanted)) if (values.original && typeof values.original[w] === "number" && Math.abs(before[w].own - values.original[w]) > 1e-6) throw Error("停调阈值已被其他页面修改，请刷新后重试。");
        const r = await api("/admin/accounts/bulk-update", {method:"POST", token, body:{account_ids:[id], extra}});
        const failed = (Array.isArray(r?.results) ? r.results : []).find(x => x && !x.success);
        if (failed || r?.failed_ids?.length) throw Error(String(failed?.error || "后台未保存停调阈值"));
        return window.monitorConcurrency.pauseOf(await api(path, {token}));
      });
      for (const w of Object.keys(wanted)) if (Math.abs(pause[w].own - extra[`auto_pause_${w}_threshold`]) > 1e-6) throw Error("后台未确认停调阈值，请刷新核对。");
      return {pause};
    }
    if (type === "account.protection") {
      const mode = String(values.mode || "");
      if (!["preset", "manual", "disabled"].includes(mode)) throw Error("保号模式无效");
      let maxSessions = 0, idleMinutes = 5, baseRpm = 0;
      if (mode === "manual") {
        maxSessions = Number(values.max_sessions);
        idleMinutes = Number(values.session_idle_timeout_minutes ?? 5);
        baseRpm = Number(values.base_rpm);
        if (!Number.isSafeInteger(maxSessions) || maxSessions < 1 || maxSessions > 200) throw Error("最大活跃会话数须为 1–200 的整数");
        if (!Number.isSafeInteger(idleMinutes) || idleMinutes < 1 || idleMinutes > 120) throw Error("会话空闲窗口须为 1–120 分钟");
        if (!Number.isSafeInteger(baseRpm) || baseRpm < 1 || baseRpm > 10000) throw Error("本地严格 RPM 硬上限须为 1–10000 的整数");
      }
      const saved = await sensitive(async token => {
        const row = await api(path, {token});
        if (row?.id !== id || row.platform !== "openai" || !["oauth", "setup-token"].includes(row.type) || isShadow(row)) {
          throw Error("仅支持 OpenAI OAuth 主账号设置保号护栏");
        }
        const extra = {...(row.extra && typeof row.extra === "object" ? row.extra : {})};
        if (mode === "manual") {
          extra.max_sessions = maxSessions;
          extra.session_idle_timeout_minutes = idleMinutes;
          extra.base_rpm = baseRpm;
        } else if (mode === "disabled") {
          extra.max_sessions = 0;
          extra.base_rpm = 0;
          delete extra.session_idle_timeout_minutes;
        } else {
          delete extra.max_sessions;
          delete extra.session_idle_timeout_minutes;
          delete extra.base_rpm;
        }
        await api(path, {method:"PUT", token, body:{extra}});
        return api(path, {token});
      });
      return {protection:protectionOf(saved)};
    }
    if (type === "account.priority") {
      const p = values.priority;
      if (!Number.isSafeInteger(p) || p < 1 || p > 100000) throw Error("优先级须为 1–100000 的整数");
      // Same partial update as the original inline priority cell: only priority.
      const row = await sensitive(token => api(path, {method:"PUT", token, body:{priority:p}}));
      if (row?.id !== id || row.priority !== p) throw Error("后台未确认优先级，请刷新核对。");
      return {priority:row.priority};
    }
    if (type === "account.groups") {
      const selected = groupIDs(values.group_ids), previous = groupIDs(values.original_group_ids);
      const account = await sensitive(async token => {
        // Recheck after TOTP as well: the account may have changed while waiting.
        const current = accountView(await api(path, {token}),id,true);
        if (JSON.stringify(current.group_ids) !== JSON.stringify(previous)) throw new Error("账号分组已在后台变更，请关闭后重新打开设置再保存。");
        return accountView(await api(path, {method:"PUT",token,body:{group_ids:selected}}),id,true);
      });
      if (JSON.stringify(account.group_ids) !== JSON.stringify(selected)) throw new Error("后台未确认所选分组，请刷新账号设置核对。");
      return {account};
    }
    if (type === "account.models") {
      const items = await api(path + "/models");
      if (!Array.isArray(items)) throw new Error("模型列表格式无效，可直接手填模型 ID");
      return {models:items.filter(item => typeof item?.id === "string").map(item => ({id:item.id, name:item.display_name || item.name || item.id}))};
    }
    const original = accountView(await api(path), id, true);
    if (type === "account.schedule") {
      if (typeof values.enabled !== "boolean") throw new Error("调度开关值无效");
      return {account:await sensitive(async token=>{
        if(typeof values.original_enabled==="boolean") {
          const current=accountView(await api(path,{token}),id,true);
          if(current.schedule_enabled===values.enabled)return current;
          if(current.schedule_enabled!==values.original_enabled)throw Error("调度开关已被其他页面修改，请重新打开核对。");
        }
        const current=accountView(await api(path+"/schedulable",{method:"POST",token,body:{schedulable:values.enabled}}),id,true);
        if(current.schedule_enabled!==values.enabled)throw Error("后台未确认调度开关，请重新打开核对。");return current;
      })};
    }
    if (type === "account.rename") {
      const name = typeof values.name === "string" ? values.name.trim() : "";
      if (!name || name.length > 200) throw new Error("账号名称须为 1–200 个字符");
      if (original.name !== values.original_name) throw new Error("账号名称已在后台变更，请关闭后重新打开设置。");
      return {account:accountView(await sensitive(token => api(path, {method:"PUT", token, body:{name}})), id, true)};
    }
    throw new Error("不支持的账号操作");
  }
  function quotaView(value) {
    if (!value || typeof value !== "object") return null;
    const result = {updated_at:typeof value.updated_at === "string" ? value.updated_at : null};
    for (const key of ["five_hour", "seven_day"]) {
      const item = value[key];
      if (!item || typeof item !== "object") { result[key] = null; continue; }
      const known = item.utilization_unknown !== true && typeof item.utilization === "number" && Number.isFinite(item.utilization) && item.utilization >= 0;
      result[key] = {utilization:known ? item.utilization : null, utilization_unknown:!known, resets_at:typeof item.resets_at === "string" ? item.resets_at : null};
      if (item.window_stats) {
        const stats = {};
        for (const field of ["requests", "tokens", "cost", "user_cost"]) {
          const amount = item.window_stats[field];
          if (Number.isFinite(amount)) stats[field] = amount;
        }
        result[key].window_stats = stats;
      }
    }
    if (value.error || value.error_code) result.error = "原版额度刷新失败";
    return result;
  }
  // Mirror the OpenAI labels used by the host account list (PlatformTypeBadge).
  const planLabels = new Map(Object.entries({free:"Free", basic:"Free", go:"Go", plus:"Plus",
    prolite:"Pro 100", pro:"Pro 200", chatgptpro:"Pro 200", promax:"Pro 500", team:"Business",
    selfservebusinessusagebased:"Business", selfservebusinessprolite:"Business Premium", business:"Enterprise",
    enterprise:"Enterprise", ent26:"Enterprise", enterprisecbpusagebased:"Enterprise",
    enterprisecbpautomation:"Enterprise (Automation)", edu:"Edu", eduplus:"Edu Plus", edupro:"Edu Pro",
    unknown:"Unknown", abnormal:"异常", xbasic:"X Basic", heavy:"Heavy", supergrok:"SuperGrok", supergroklite:"SuperGrok Lite", supergrokplus:"SuperGrok Plus", supergrokheavy:"SuperGrok Heavy"}));
  function rawPlan(row) {
    return [row.credentials?.plan_type, row.parent_plan_type].find(v => typeof v === "string" && v.trim())?.trim() || "";
  }
  const planKey = raw => raw.toLowerCase().replace(/[\s_-]+/g, "");
  // Same source and free-plan exclusions as the host's subscription expiry label.
  function subscriptionOf(row) {
    const raw = rawPlan(row), key = planKey(raw);
    const value = [row.credentials?.subscription_expires_at, row.parent_subscription_expires_at].find(v => typeof v === "string" && v.trim())?.trim() || "";
    const paid = raw && !["free", "basic", "xbasic"].includes(key);
    return {label:planLabels.get(key) ?? raw, expires_at:paid && Number.isFinite(Date.parse(value)) ? value : ""};
  }
  function namingMetadata(row) {
    const email = [row.extra?.email_address, row.extra?.email, row.credentials?.email, row.parent_email]
      .find(v => typeof v === "string" && v.trim())?.trim() || "";
    return {email, plan:rawPlan(row), group_ids:groupIDs(row.group_ids ?? [])};
  }
  async function* oauthPages(token, {strict = false, limit = Infinity} = {}) {
    let count = 0;
    for (let page = 1; ; page++) {
      const data = await api(`/admin/accounts?platform=openai&type=oauth&lite=1&sort_by=id&sort_order=asc&page_size=100&page=${page}`, {token});
      if (!Array.isArray(data?.items)) throw Error("账号列表读取失败");
      const paged = Number.isSafeInteger(data.pages);
      count += data.items.length;
      if (strict && (!paged || data.pages < page || (data.page != null && data.page !== page) ||
        (data.pages === page && data.total != null && data.total !== count))) throw Error("账号列表未读取完整，请刷新。");
      yield data.items;
      if (!paged || page >= data.pages) return;
      if (!data.items.length || page >= limit) throw Error("账号列表未读取完整，请稍后重试");
    }
  }
  async function* apiKeyPages(token, {strict = false, limit = Infinity} = {}) {
    let count = 0;
    for (let page = 1; ; page++) {
      const data = await api(`/admin/accounts?platform=openai&type=apikey&lite=1&sort_by=id&sort_order=asc&page_size=100&page=${page}`, {token});
      if (!Array.isArray(data?.items)) throw Error("API Key 账号列表读取失败");
      const paged = Number.isSafeInteger(data.pages);
      count += data.items.length;
      if (strict && (!paged || data.pages < page || (data.page != null && data.page !== page) ||
        (data.pages === page && data.total != null && data.total !== count))) throw Error("API Key 账号列表未读取完整，请刷新。");
      yield data.items;
      if (!paged || page >= data.pages) return;
      if (!data.items.length || page >= limit) throw Error("API Key 账号列表未读取完整，请稍后重试");
    }
  }
  async function accountDirectory(ids) {
    const wanted = new Set(ids), plans = {};
    if (!wanted.size) return plans;
    for await (const items of oauthPages(currentToken())) {
      for (const row of items) {
        if (!wanted.delete(row.id)) continue;
        plans[row.id] = {name:row.name, ...dualAuthOf(row), ...subscriptionOf(row), ...namingMetadata(row)};
      }
      if (!wanted.size) break;
    }
    if (wanted.size) {
      try {
        for await (const items of apiKeyPages(currentToken(), {limit:20})) {
          for (const row of items) {
            if (!wanted.delete(row.id)) continue;
            plans[row.id] = {name:row.name, plan:"api", label:"API", expires_at:"", email:"", group_ids:groupIDs(row.group_ids ?? [])};
          }
          if (!wanted.size) break;
        }
      } catch { /* Older mocks may not implement type=apikey query. */ }
    }
    return plans;
  }
  function is401(reason) {
    const text = String(reason || "").trim();
    if (text.startsWith("{")) {
      try { return Number(JSON.parse(text)?.status_code) === 401; } catch { return false; }
    }
    return /^(?:401\b|(?:Token revoked|Unauthorized|(?:Chat Completions )?Authentication failed)\s*\(401\))/i.test(text)
      || /\b(?:OAuth|HTTP(?:\/\d(?:\.\d)?)?|status(?:[ _]code)?)[\s:=]+401\b/i.test(text);
  }
  // Non-active accounts are absent from the plugin directory. Keep only
  // display fields, never the host's raw error body or credentials.
  function stoppedAccount(row, now) {
    if (row.platform !== "openai" || row.type !== "oauth" || isShadow(row)) return;
    const temporary = Date.parse(row.temp_unschedulable_until) > now && is401(row.temp_unschedulable_reason);
    const auth = (row.status !== "active" || row.schedulable === false) && is401(row.error_message);
    if (!auth && !temporary && row.status !== "error") return;
    return {id:row.id, name:row.name, schedule_enabled:row.schedulable, schedulable:false, last_used_at:row.last_used_at,
      group_ids:groupIDs(row.group_ids ?? []), planInfo:{...subscriptionOf(row), ...namingMetadata(row)},
      auth401:auth || temporary, until:temporary && !auth ? row.temp_unschedulable_until : "", inactive:row.status !== "active"};
  }
  // Live concurrency from the same compact list the original account page polls.
  async function accountConcurrency() {
    const out = {}, rows = new Map(), token = currentToken(), now = Date.now();
    // Read system defaults on every refresh so admin edits take effect promptly.
    const defaultsRequest = api("/admin/ops/advanced-settings", {token})
      .then(data => {
        const value = data?.openai_account_quota_auto_pause;
        return value && [value.default_threshold_5h, value.default_threshold_7d].every(v => typeof v === "number" && Number.isFinite(v)) ? value : null;
      }).catch(() => null);
    const protGlobalRequest = api("/admin/settings/openai-oauth-protection", {token})
      .then(data => data && typeof data === "object" && typeof data.enabled === "boolean" ? data : null)
      .catch(() => null);
    const stopped = {};
    for await (const items of oauthPages(token, {limit:20})) {
      for (const row of items) {
        if (!Number.isSafeInteger(row.id)) continue;
        const stop = stoppedAccount(row, now);
        if (stop) stopped[row.id] = stop;
        const current = Number.isSafeInteger(row.current_concurrency) && row.current_concurrency > 0 ? row.current_concurrency : 0;
        const max = Number.isSafeInteger(row.concurrency) && row.concurrency > 0 ? row.concurrency : 0;
        // Match the host's Account.IsSchedulable for OpenAI OAuth accounts.
        // Concurrency saturation does not remove capacity from the denominator.
        const blockedUntil = [row.rate_limit_reset_at, row.overload_until, row.temp_unschedulable_until]
          .some(value => Date.parse(value) > now);
        const expired = row.auto_pause_on_expired && row.expires_at != null && Number(row.expires_at) * 1000 <= now;
        const available = row.status === "active" && row.schedulable === true && !blockedUntil && !expired;
        // Request models the account accepts (whitelist + mapping keys); absent = no restriction.
        const mapping = row.credentials?.model_mapping, models = mapping && typeof mapping === "object" ? Object.keys(mapping).filter(k => typeof mapping[k] === "string") : [];
        const protection = protectionOf(row);
        const activeSessions = Number.isSafeInteger(row.active_sessions) && row.active_sessions >= 0 ? row.active_sessions : 0;
        const currentRpm = Number.isSafeInteger(row.current_rpm) && row.current_rpm >= 0 ? row.current_rpm : 0;
        const dual = dualAuthOf(row);
        out[row.id] = {current, max, available, active_sessions:activeSessions, current_rpm:currentRpm, ...dual, group_ids:groupIDs(row.group_ids ?? []), ...(Number.isSafeInteger(row.priority) ? {priority:row.priority} : {}), ...(models.length ? {models} : {}), ...(protection ? {protection} : {})};
        rows.set(row.id, row);
      }
    }
    const [quotaDefaults, protectionConfig] = await Promise.all([defaultsRequest, protGlobalRequest]);
    for (const [id, row] of rows) {
      const week = window.monitorConcurrency.sevenDay(row, quotaDefaults, now);
      out[id].used_7d = week.used; out[id].limit_7d = week.limit; out[id].limit_7d_known = week.limit_known;
      out[id].pause = window.monitorConcurrency.pauseOf(row);
      if (!out[id].available) continue;
      const quota = window.monitorConcurrency.quotaState(row, quotaDefaults, now);
      if (quota.blocked) { out[id].available = false; out[id].quota_windows = quota.windows; }
      if (quota.unknown) { out[id].available = false; out[id].quota_unknown = true; }
    }
    const apikeyAccounts = [];
    try {
      for await (const items of apiKeyPages(token, {limit:20})) {
        for (const row of items) {
          if (!Number.isSafeInteger(row.id) || row.platform !== "openai" || row.type !== "apikey" || isShadow(row)) continue;
          const current = Number.isSafeInteger(row.current_concurrency) && row.current_concurrency > 0 ? row.current_concurrency : 0;
          const max = Number.isSafeInteger(row.concurrency) && row.concurrency > 0 ? row.concurrency : 0;
          const blockedUntil = [row.rate_limit_reset_at, row.overload_until, row.temp_unschedulable_until]
            .some(value => Date.parse(value) > now);
          const expired = row.auto_pause_on_expired && row.expires_at != null && Number(row.expires_at) * 1000 <= now;
          const available = row.status === "active" && row.schedulable === true && !blockedUntil && !expired;
          const mapping = row.credentials?.model_mapping, models = mapping && typeof mapping === "object" ? Object.keys(mapping).filter(k => typeof mapping[k] === "string") : [];
          const activeSessions = Number.isSafeInteger(row.active_sessions) && row.active_sessions >= 0 ? row.active_sessions : 0;
          const currentRpm = Number.isSafeInteger(row.current_rpm) && row.current_rpm >= 0 ? row.current_rpm : 0;
          out[row.id] = {current, max, available, active_sessions:activeSessions, current_rpm:currentRpm, group_ids:groupIDs(row.group_ids ?? []), ...(Number.isSafeInteger(row.priority) ? {priority:row.priority} : {}), ...(models.length ? {models} : {})};
          apikeyAccounts.push({
            id:row.id,
            account_type:"apikey",
            name:row.name,
            status:row.status,
            schedulable:available,
            schedule_enabled:row.schedulable === true,
            group_ids:groupIDs(row.group_ids ?? []),
            last_used_at:row.last_used_at || null,
            inactive:row.status !== "active",
          });
        }
      }
    } catch { /* Older mocks or restricted keys without apikey list stay OAuth-only. */ }
    return {concurrency:out, stopped, apikey_accounts:apikeyAccounts, quota_defaults:quotaDefaults, protection_config:protectionConfig, at:new Date(now).toISOString()};
  }
  // Upstream 503 records grouped by account, newest first, at most 10 000 rows.
  const overloadPattern = /(?:^|[^a-z])overload(?:ed)?(?:$|[^a-z])|过载/i;
 const isOverloaded503 = row => (row.error_code || row.code) === "server_is_overloaded" || overloadPattern.test(String(row.message || ""));
  async function upstreamStats(values) {
    const hours = values.hours;
    if (![1, 24, 168].includes(hours)) throw Error("统计时间范围无效");
    const end = Date.now(), start = end - hours * 3600000, pageSize = 500, maxPages = 20, accounts = new Map(), users = new Map();
    const bump = (map, id, name, extra) => { const e = map.get(id) || {id, name:"", count:0, ...extra}; e.count++; if (name) e.name = name; map.set(id, e); return e; };
    let counted = 0, total = 0, truncated = false;
    for (let page = 1; ; page++) {
      const query = new URLSearchParams({platform:"openai", status_codes:"503", view:"all", start_time:new Date(start).toISOString(),
        end_time:new Date(end).toISOString(), page:String(page), page_size:String(pageSize), sort_by:"created_at", sort_order:"desc"});
      const data = await api(`/admin/ops/upstream-errors?${query}`);
      if (!Array.isArray(data?.items) || !Number.isSafeInteger(data.pages) || !Number.isSafeInteger(data.total)) throw Error("官方日志返回格式无效");
      total = data.total;
      for (const row of data.items) {
        const id = Number.isSafeInteger(row.account_id) && row.account_id > 0 ? row.account_id : 0;
        const entry = accounts.get(id) || {account_id:id, name:"", count:0, overloaded:0, last:""};
        entry.count++; counted++;
        if (isOverloaded503(row)) entry.overloaded++;
        if (!entry.last || Date.parse(row.created_at) > Date.parse(entry.last)) entry.last = row.created_at;
        if (!entry.name && typeof row.account_name === "string") entry.name = row.account_name.slice(0, 200);
        accounts.set(id, entry);
        // Same shape as the plugin's long-term record (api/who503).
        const uid = Number.isSafeInteger(row.user_id) && row.user_id > 0 ? row.user_id : 0;
        const user = users.get(uid) || {user_id:uid, email:"", count:0, overloaded:0, first:row.created_at, last:row.created_at, keys:new Map(), accounts:new Map(), models:new Map()};
        user.count++;
        if (isOverloaded503(row)) user.overloaded++;
        if (typeof row.user_email === "string" && row.user_email) user.email = row.user_email.slice(0, 200);
        if (Date.parse(row.created_at) < Date.parse(user.first)) user.first = row.created_at;
        if (Date.parse(row.created_at) > Date.parse(user.last)) user.last = row.created_at;
        if (Number.isSafeInteger(row.api_key_id) && row.api_key_id > 0) bump(user.keys, row.api_key_id, String(row.api_key_name || "").slice(0, 120)).deleted = row.api_key_deleted === true;
        if (id) bump(user.accounts, id, String(row.account_name || "").slice(0, 200));
        const model = String(row.requested_model || row.model || "").trim().slice(0, 80);
        if (model) bump(user.models, model, model);
        users.set(uid, user);
      }
      if (!data.items.length || page >= data.pages) break;
      if (page >= maxPages) { truncated = true; break; }
    }
    const rows = [...accounts.values()].sort((a, b) => b.count - a.count || Date.parse(b.last) - Date.parse(a.last));
    const list = map => [...map.values()].sort((a, b) => b.count - a.count);
    const userRows = [...users.values()].map(u => ({...u, keys:list(u.keys), accounts:list(u.accounts), models:list(u.models)}))
      .sort((a, b) => b.count - a.count || (b.user_id > 0) - (a.user_id > 0) || a.user_id - b.user_id);
    return {accounts:rows, users:userRows, counted, total, truncated, start:new Date(start).toISOString(), end:new Date(end).toISOString()};
  }
  // Total requests (success + error) per account in the same window as the 503
  // ranking, from the host's request drilldown; at most 60 accounts, 4 at a time.
  // Latest 15 (or 150) usage records per account (first-token latency), 4 accounts at a time.
  async function accountFirstToken(values) {
    const ids = values.account_ids, limit = values.limit === undefined ? 15 : values.limit;
    if (!Array.isArray(ids) || ids.length > 100 || ids.some(id => !Number.isSafeInteger(id) || id <= 0) || ![15, 150].includes(limit)) throw Error("参数无效");
    const out = {}, queue = [...new Set(ids)], token = currentToken();
    async function worker() {
      for (let id; (id = queue.shift()) !== undefined;) {
        try {
          const q = new URLSearchParams({account_id:String(id), page:"1", page_size:String(limit), sort_by:"created_at", sort_order:"desc"});
          const data = await api(`/admin/usage?${q}`, {token});
          if (!Array.isArray(data?.items)) continue;
          out[id] = data.items.slice(0, limit).map(r => ({at:String(r.created_at || ""), first_token_ms:Number.isSafeInteger(r.first_token_ms) ? r.first_token_ms : null, duration_ms:Number.isSafeInteger(r.duration_ms) ? r.duration_ms : null, stream:!!r.stream}));
        } catch { /* keep others */ }
      }
    }
    await Promise.all([1,2,3,4].map(worker));
    return {records:out};
  }
  async function accountRequests(values) {
    const ids = values.account_ids, start = Date.parse(values.start), end = Date.parse(values.end);
    if (!Array.isArray(ids) || ids.length > 60 || ids.some(id => !Number.isSafeInteger(id) || id <= 0) || !Number.isFinite(start) || !Number.isFinite(end) || end < start || end - start > 30 * 86400000) throw Error("请求总数参数无效");
    const out = {}, errors = {}, queue = [...new Set(ids)], token = currentToken();
    async function worker() {
      for (let id; (id = queue.shift()) !== undefined;) {
        try {
          const q = new URLSearchParams({platform:"openai", account_id:String(id), kind:"all", start_time:new Date(start).toISOString(), end_time:new Date(end).toISOString(), page:"1", page_size:"1"});
          const data = await api(`/admin/ops/requests?${q}`, {token});
          if (!Number.isSafeInteger(data?.total)) throw Error("格式无效");
          out[id] = data.total;
        } catch (error) { errors[id] = error.message; }
      }
    }
    await Promise.all([1,2,3,4].map(worker));
    return {totals:out, errors};
  }
  // Per-plan model whitelist. The host stores the whitelist as identity entries
  // (model -> same model) in credentials.model_mapping; other entries are real mappings.
  const splitMapping = m => {
    const allowed = [], mapped = Object.create(null);
    for (const [from, to] of Object.entries(m && typeof m === "object" ? m : {})) {
      if (typeof to !== "string") continue;
      if (from === to) allowed.push(from); else mapped[from] = to;
    }
    return {allowed, mapped};
  };
  // Same resolution order as the host's OpenAI OAuth WS mode (service/account.go).
  const wsModes = ["off","ctx_pool","passthrough","http_bridge"];
  function wsModeOf(extra) {
    const e = extra && typeof extra === "object" ? extra : {};
    let m = typeof e.openai_oauth_responses_websockets_v2_mode === "string" ? e.openai_oauth_responses_websockets_v2_mode.trim().toLowerCase() : "";
    if (m === "shared" || m === "dedicated") m = "ctx_pool";
    if (wsModes.includes(m)) return m;
    for (const k of ["openai_oauth_responses_websockets_v2_enabled","responses_websockets_v2_enabled","openai_ws_enabled"]) if (typeof e[k] === "boolean") return e[k] ? "ctx_pool" : "off";
    return "default";
  }
  // One request through the original bulk edit; extra is merged key by key, other settings stay.
  async function wsApply(values) {
    const ids = values.account_ids, mode = values.mode;
    if (!wsModes.includes(mode) || !Array.isArray(ids) || !ids.length || ids.length > 2000 || ids.some(id => !Number.isSafeInteger(id) || id <= 0)) throw Error("参数无效");
    const r = await sensitive(token => api("/admin/accounts/bulk-update", {method:"POST", token, body:{account_ids:[...new Set(ids)], extra:{openai_oauth_responses_websockets_v2_mode:mode, openai_oauth_responses_websockets_v2_enabled:mode !== "off"}}}));
    const failed = {};
    for (const x of Array.isArray(r?.results) ? r.results : []) if (x && !x.success) failed[x.account_id] = String(x.error || "失败");
    for (const id of Array.isArray(r?.failed_ids) ? r.failed_ids : []) failed[id] ||= "失败";
    return {success:Number(r?.success) || 0, failed};
  }
  // Same original bulk edit; only priority is sent, other settings stay.
  async function priorityApply(values) {
    const ids = values.account_ids, priority = values.priority;
    if (!Number.isSafeInteger(priority) || priority < 1 || priority > 100000 || !Array.isArray(ids) || !ids.length || ids.length > 2000 || ids.some(id => !Number.isSafeInteger(id) || id <= 0)) throw Error("参数无效");
    const r = await sensitive(token => api("/admin/accounts/bulk-update", {method:"POST", token, body:{account_ids:[...new Set(ids)], priority}}));
    const failed = {};
    for (const x of Array.isArray(r?.results) ? r.results : []) if (x && !x.success) failed[x.account_id] = String(x.error || "失败");
    for (const id of Array.isArray(r?.failed_ids) ? r.failed_ids : []) failed[id] ||= "失败";
    return {success:Number(r?.success) || 0, failed};
  }
  const defaultProtectionPresets = {
    plus:   {concurrency:1,  max_sessions:2, session_idle_timeout_minutes:5, base_rpm:20},
    team:   {concurrency:0,  max_sessions:0, session_idle_timeout_minutes:5, base_rpm:0},
    pro:    {concurrency:4,  max_sessions:5, session_idle_timeout_minutes:5, base_rpm:40},
    pro500: {concurrency:6,  max_sessions:8, session_idle_timeout_minutes:5, base_rpm:60},
    burst:  {concurrency:50, max_sessions:0, base_rpm:0}
  };
  async function protectionApply(values) {
    const ids = values.account_ids, preset = String(values.preset || "");
    if (!["plus", "team", "pro", "pro500", "burst", "auto"].includes(preset) || !Array.isArray(ids) || !ids.length || ids.length > 2000 || ids.some(id => !Number.isSafeInteger(id) || id <= 0)) throw Error("参数无效");
    const unique = [...new Set(ids)];
    if (preset === "auto") {
      // Auto preset requires removing explicit extra keys per account (JSONB merge won't delete keys).
      const failed = {}; let success = 0;
      await sensitive(async token => {
        for (const id of unique) {
          try {
            const row = await api("/admin/accounts/" + id, {token});
            const extra = {...(row?.extra && typeof row.extra === "object" ? row.extra : {})};
            delete extra.max_sessions; delete extra.session_idle_timeout_minutes; delete extra.base_rpm;
            await api("/admin/accounts/" + id, {method:"PUT", token, body:{extra}});
            success++;
          } catch (e) { failed[id] = String(e?.message || "失败"); }
        }
      });
      return {success, failed};
    }
    let p = defaultProtectionPresets[preset];
    if (preset !== "burst") {
      try {
        const g = await api("/admin/settings/openai-oauth-protection");
        const tierCfg = g && typeof g === "object" ? g[preset] : null;
        if (tierCfg && Number.isSafeInteger(tierCfg.max_sessions) && tierCfg.max_sessions >= 0 && Number.isSafeInteger(tierCfg.base_rpm) && tierCfg.base_rpm >= 0) {
          p = {
            concurrency: Number.isSafeInteger(tierCfg.recommended_concurrency) && tierCfg.recommended_concurrency >= 0 ? tierCfg.recommended_concurrency : p.concurrency,
            max_sessions: tierCfg.max_sessions,
            session_idle_timeout_minutes: Number.isSafeInteger(g.session_idle_timeout_minutes) && g.session_idle_timeout_minutes > 0 ? g.session_idle_timeout_minutes : 5,
            base_rpm: tierCfg.base_rpm
          };
        }
      } catch { /* Fall back to built-in defaults when global endpoint is unavailable. */ }
    }
    const extra = {max_sessions:p.max_sessions, base_rpm:p.base_rpm};
    if (p.session_idle_timeout_minutes && p.max_sessions > 0) extra.session_idle_timeout_minutes = p.session_idle_timeout_minutes;
    const body = {account_ids:unique, extra, ...(values.apply_concurrency !== false && p.concurrency > 0 ? {concurrency:p.concurrency} : {})};
    const r = await sensitive(token => api("/admin/accounts/bulk-update", {method:"POST", token, body}));
    const failed = {};
    for (const x of Array.isArray(r?.results) ? r.results : []) if (x && !x.success) failed[x.account_id] = String(x.error || "失败");
    for (const id of Array.isArray(r?.failed_ids) ? r.failed_ids : []) failed[id] ||= "失败";
    return {success:Number(r?.success) || 0, failed};
  }
  async function planAccounts() {
    const rows = [], token = currentToken();
    for (let page = 1; page <= 20; page++) {
      const data = await api(`/admin/accounts?platform=openai&type=oauth&lite=1&sort_by=id&sort_order=asc&page_size=100&page=${page}`, {token});
      if (!Array.isArray(data?.items)) throw Error("账号列表读取失败");
      for (const row of data.items) {
        if (!Number.isSafeInteger(row.id)) continue;
        const shadow = !!row.parent_plan_type || !!row.parent_email;
        rows.push({id:row.id, name:String(row.name || ""), plan:rawPlan(row), shadow, disabled:modelsOf(row).disabled, ws:wsModeOf(row.extra), concurrency:Number.isSafeInteger(row.concurrency) ? row.concurrency : 0, protection:protectionOf(row), priority:Number.isSafeInteger(row.priority) ? row.priority : null, group_ids:groupIDs(row.group_ids ?? []), ...splitMapping(row.credentials?.model_mapping)});
      }
      if (!data.items.length || page >= data.pages || !Number.isSafeInteger(data.pages)) break;
      if (page === 20) throw Error("账号超过 2000 个，未读取完整");
    }
    return {accounts:rows};
  }
  function validateMapping(mapping) {
    if (!mapping || typeof mapping !== "object" || Array.isArray(mapping) || Object.keys(mapping).length > 500) throw Error("模型设置无效");
    for (const [from, to] of Object.entries(mapping)) {
      if (typeof to !== "string" || !from.trim() || !to.trim() || from.length > 200 || to.length > 200 || to.includes("*") || (from.includes("*") && !/^[^*]+\*$/.test(from))) throw Error(`模型设置「${from.slice(0, 40)}」无效`);
      if (from === to && from.includes("*")) throw Error("白名单模型不能用 *");
    }
  }
  async function planApply(values) {
    const {account_id:id, models, expected, expectedMapped, mapped, plan} = values;
    if (!Number.isSafeInteger(id) || id <= 0 || !Array.isArray(models) || !Array.isArray(expected)) throw Error("参数无效");
    const path = "/admin/accounts/" + id;
    return sensitive(async token => {
      const row = await api(path, {token});
      if (row?.id !== id || row.platform !== "openai" || row.type !== "oauth") throw Error("账号数据不匹配，请重新预览");
      const current = modelsOf(row);
      if (current.shadow || current.disabled) throw Error("影子账号或自动透传未开启模型过滤，不能修改模型");
      if (plan !== undefined && rawPlan(row) !== plan) throw Error("套餐已变化，请重新预览");
      const before = splitMapping(current.mapping);
      if (JSON.stringify(before.allowed.sort()) !== JSON.stringify([...expected].sort()) ||
          (expectedMapped !== undefined && !sameMapping(before.mapped, expectedMapped))) throw Error("白名单或映射已变化，请重新预览");
      if (mapped !== undefined && expectedMapped === undefined) throw Error("缺少原映射，请重新预览");
      const redirects = mapped ?? before.mapped;
      if (models.some(id => Object.hasOwn(redirects, id))) throw Error("白名单与映射冲突，请重新预览");
      const mapping = {...Object.fromEntries(models.map(m => [m,m])), ...redirects};
      validateMapping(mapping);
      const credentials = {...row.credentials};
      if (Object.keys(mapping).length) credentials.model_mapping = mapping;
      else delete credentials.model_mapping;
      await api(path, {method:"PUT", token, body:{credentials}});
      const after = await api(path, {token});
      if (after?.id !== id || !after.credentials || !sameMapping(modelsOf(after).mapping, mapping)) throw Error("后台未确认白名单和映射，请重新预览核对");
      return splitMapping(mapping);
    });
  }
  async function proxyList() {
    const items = await api("/admin/proxies/all");
    if (!Array.isArray(items)) throw Error("代理列表读取失败");
    return {proxies:items.filter(p => Number.isSafeInteger(p?.id)).map(p => ({id:p.id, name:String(p.name || ""), protocol:String(p.protocol || ""), host:String(p.host || ""), port:p.port, status:String(p.status || "")}))};
  }
  function logRange(values) {
    const days = values.days ?? 7, end = values.end ? Date.parse(values.end) : Date.now();
    if (![1,7,30].includes(days) || !Number.isFinite(end)) throw Error("日志时间范围无效");
    return {days, end};
  }
  async function upstreamErrors(type, values) {
    const id = values.account_id;
    if (!Number.isSafeInteger(id) || id < 1) throw Error("账号 ID 无效");
    const path = "/admin/ops/upstream-errors";
    if (type === "upstream.detail") {
      if (!Number.isSafeInteger(values.id) || values.id < 1) throw Error("日志 ID 无效");
      const row = await api(`${path}/${values.id}`);
      if (row.id !== values.id || row.account_id !== id) throw Error("日志与当前账号不匹配");
      let attempt;
      if (typeof row.upstream_errors === "string") {
        try {
          const events = JSON.parse(row.upstream_errors);
          if (Array.isArray(events)) attempt = events.findLast(e => e?.account_id === id);
        } catch { /* Older rows may not contain structured attempt details. */ }
      }
      const detail = row.upstream_error_detail || attempt?.detail;
      return {code:row.upstream_status_code || attempt?.upstream_status_code || row.status_code,
        message:row.upstream_error_message || attempt?.message || row.message || "",
        detail:typeof detail === "string" ? detail.slice(0,8192) : ""};
    }
    const {days, end} = logRange(values), page = values.page;
    if (!Number.isFinite(end) || !Number.isSafeInteger(page) || page < 1) throw Error("日志查询参数无效");
    const query = new URLSearchParams({account_id:String(id), view:"all", start_time:new Date(end-days*86400000).toISOString(),
      end_time:new Date(end).toISOString(), page:String(page), page_size:"25", sort_by:"created_at", sort_order:"desc"});
    const data = await api(`${path}?${query}`);
    if (!Array.isArray(data?.items) || !Number.isSafeInteger(data.pages) || !Number.isSafeInteger(data.total)) throw Error("官方日志返回格式无效");
    const entries = data.items.map(row => {
      if (row.account_id !== id) throw Error("官方日志未按账号筛选，请检查宿主版本");
      return {id:row.id, at:row.created_at, code:row.status_code, message:row.message, model:row.upstream_model || row.model};
    });
    return {entries, pages:data.pages, total:data.total};
  }
  // 「添加账号」: native sub2api-z PKCE OAuth2 (Codex or SIWC) → POST /admin/accounts.
  const proxyBody = id => Number.isSafeInteger(id) && id > 0 ? {proxy_id:id} : {};
  const fpBody = fp => fp && typeof fp === "object" ? {fingerprint:{mode:String(fp.mode || "inherit"), platform:String(fp.platform || ""), template_id:String(fp.template_id || "")}} : {};
  async function addAccount(type, values) {
    if (type === "account.add-url") {
      const flow = values.flow === "siwc" ? "siwc" : "";
      const data = await api("/admin/openai/generate-auth-url", {method:"POST", body:{...proxyBody(values.proxy_id), ...(flow ? {flow} : {})}});
      if (typeof data?.auth_url !== "string" || typeof data?.session_id !== "string") throw Error("授权链接生成失败");
      let state = String(data.state || "");
      if (!state) { try { state = new URL(data.auth_url).searchParams.get("state") || ""; } catch {} }
      return {
        auth_url: data.auth_url,
        session_id: data.session_id,
        state,
        redirect_uri: data.redirect_uri || "",
        flow: flow || "codex",
        native_oauth: true,
      };
    }
    if (type === "account.add-exchange") {
      const flow = values.flow === "siwc" ? "siwc" : "codex";
      const raw = String(values.code || "").trim();
      let code = raw, state = String(values.state || ""), clientId = "";
      try {
        const u = new URL(raw);
        code = u.searchParams.get("code") || "";
        state = u.searchParams.get("state") || state;
        clientId = u.searchParams.get("client_id") || "";
      } catch {}
      if (flow === "siwc") {
        if (!code || !values.session_id || !state || !clientId) {
          throw Error("SIWC 授权请粘贴浏览器地址栏中的完整回调地址（必须同时包含 code、state 和 client_id）");
        }
      } else if (!code || !values.session_id || !state) {
        throw Error("请粘贴授权后浏览器地址栏中的完整回调地址（含 code 和 state）");
      }
      const exchangeBody = {
        session_id: values.session_id,
        code: flow === "siwc" && raw.includes("://") ? raw : code,
        state,
        ...(clientId ? {client_id: clientId} : {}),
        ...proxyBody(values.proxy_id),
      };
      const t = await sensitive(token => api("/admin/openai/exchange-code", {method:"POST", token, body:exchangeBody}));
      if (!t?.access_token) throw Error("授权码换取令牌失败");
      const credentials = {access_token:t.access_token, expires_at:t.expires_at};
      for (const k of tokenKeys) {
        const val = t[k];
        if (val !== undefined && val !== null && val !== "" && val !== 0) credentials[k] = val;
      }
      const extra = {};
      for (const k of ["email","name","privacy_mode"]) if (t[k]) extra[k] = t[k];
      return {
        credentials,
        extra,
        auth_mode: String(t.auth_mode || (flow === "siwc" ? "siwc" : "")),
        email: String(t.email || ""),
        plan: String(t.plan_type || ""),
        subscription: subscriptionOf({credentials}),
        profile_bind_token: "",
      };
    }
    if (type === "account.bind-profile") {
      const id = Number(values?.account_id), token = String(values?.profile_bind_token || "").trim();
      if (!Number.isSafeInteger(id) || id <= 0 || !token) throw Error("绑定设备档案参数无效");
      return api("/oauth/bind-profile", {method:"POST", local:true, raw:true, body:{account_id:id, profile_bind_token:token}});
    }
    // account.add-create
    const v = values, ws = ["off","ctx_pool","passthrough","http_bridge"];
    if (typeof v.name !== "string" || !v.name.trim() || v.name.length > 200) throw Error("账号名称须为 1–200 个字符");
    if (!v.credentials?.access_token) throw Error("请先完成授权");
    if (!Number.isSafeInteger(v.concurrency) || v.concurrency < 1 || v.concurrency > 10000) throw Error("并发须为 1–10000");
    if (!Number.isSafeInteger(v.priority) || v.priority < 0 || v.priority > 100000) throw Error("优先级须为 0–100000");
    if (!Number.isFinite(v.rate_multiplier) || v.rate_multiplier < 0 || v.rate_multiplier > 1000) throw Error("费率倍数须为 0–1000");
    if (!ws.includes(v.ws_mode)) throw Error("WS mode 无效");
    if (v.notes != null && (typeof v.notes !== "string" || v.notes.length > 1000)) throw Error("备注最多 1000 个字符");
    if (v.expires_at != null && (!Number.isSafeInteger(v.expires_at) || v.expires_at <= 0)) throw Error("过期时间无效");
    const credentials = {...v.credentials};
    if (v.models?.length || v.mappings?.length) {
      const mapping = Object.fromEntries([...(v.models || []).map(m => [m,m]), ...(v.mappings || []).map(({from,to}) => [from,to])]);
      validateMapping(mapping);
      credentials.model_mapping = mapping;
    }
    const extra = {...(v.extra || {}), openai_oauth_responses_websockets_v2_mode:v.ws_mode, openai_oauth_responses_websockets_v2_enabled:v.ws_mode !== "off", openai_long_context_billing_enabled:false, codex_fingerprint_mode:"full", codex_experimental_fingerprint_convergence:true};
    const body = {name:v.name.trim(), platform:"openai", type:"oauth", credentials, extra, proxy_id:v.proxy_id > 0 ? v.proxy_id : null,
      concurrency:v.concurrency, priority:v.priority, rate_multiplier:v.rate_multiplier, group_ids:groupIDs(v.group_ids || []), expires_at:v.expires_at ?? null, auto_pause_on_expired:!!v.auto_pause_on_expired};
    if (v.notes?.trim()) body.notes = v.notes.trim();
    const created = await sensitive(token => api("/admin/accounts", {method:"POST", token, body}));
    if (!Number.isSafeInteger(created?.id)) throw Error("账号创建返回格式无效");
    const row = await api("/admin/accounts/" + created.id).catch(() => created);
    const check = [["名称", row.name === body.name], ["分组", JSON.stringify(groupIDs(row.group_ids ?? [])) === JSON.stringify(body.group_ids)],
      ["模型", !credentials.model_mapping || sameMapping(modelsOf(row).mapping, credentials.model_mapping)], ["优先级", row.priority === body.priority], ["并发", row.concurrency === body.concurrency]];
    return {account:{id:row.id, name:row.name, group_ids:groupIDs(row.group_ids ?? [])}, mismatched:check.filter(([, ok]) => !ok).map(([k]) => k)};
  }
  const trafficHours=[1,6,24,72,168];
  const minute=60000, day=86400000;
  const trafficFields=["n","input","created","read","output","actual","first","firstN","tps","tpsN","errors","e503"];
  let trafficCache={};
  // The host accepts dates for usage, timestamps for operations. Keep
  // compact minute counters in this tab only; refresh the overlap for late writes.
  async function trafficStats({hours,end,signal,onProgress,force=false}) {
    if(!trafficHours.includes(hours)||!Number.isSafeInteger(end)||end%minute!==0||end<=0)throw Error("统计范围无效");
    const token=currentToken(),start=end-hours*3600000;
    if(trafficCache.token!==token)trafficCache={token};
    const cache=trafficCache, totals=new Map();
    function check(){
      if(signal?.aborted||cache!==trafficCache||token!==currentToken())throw Error("统计查询已取消");
    }
    let read=0;
    async function collect(kind){
      const errors=kind==="errors",old=cache[kind];
      let rows=[],from=start;
      const ranges=[];
      if(old&&old.end>=start&&old.start<end&&old.end<=end){
        const tail=force||old.end!==end?Math.max(old.start,old.end-2*minute):end;
        from=Math.max(end-7*day,Math.min(start,old.start));
        rows=old.rows.filter(r=>r.minute>=from&&r.minute<tail);
        if(start<old.start)ranges.push([start,old.start]);
        if(tail<end)ranges.push([tail,end]);
      }else ranges.push([start,end]);
      for(const [lo,hi] of ranges){
        // Cap offsets by querying one Beijing calendar day at a time.
        for(let upper=hi;upper>lo;){
          const lower=errors?lo:Math.max(lo,Math.floor((upper-1+8*3600000)/day)*day-8*3600000);
          let cursor;
          do {
            check();
            const data=await api("/suppliers/traffic",{method:"POST",local:true,raw:true,token,signal,body:{start:lower,end:upper,errors,cursor}});
            check();
            if(errors&&data?.disabled){delete cache[kind];return "disabled";}
            if(!Array.isArray(data?.buckets)||(data.next&&!(data.next.page>(cursor?.page||1))))throw Error("统计返回不完整");
            for(const row of data.buckets){
              if(!Number.isSafeInteger(row.minute)||row.minute<lower||row.minute>=upper||row.minute%minute!==0)throw Error("统计时间无效");
              rows.push(row);read+=row.n||0;
            }
            cursor=data.next;
            if(!errors)onProgress?.(read);
          }while(cursor);
          upper=lower;
        }
      }
      check();
      cache[kind]={start:from,end,rows};
      for(const row of rows){
        if(row.minute<start||row.minute>=end)continue;
        const key=row.id+"/"+row.group;
        let b=totals.get(key);
        if(!b){b={id:row.id,group:row.group};totals.set(key,b);}
        for(const k of trafficFields)if(row[k])b[k]=(b[k]||0)+row[k];
        if(row.missingCost)b.missingCost=true;
        if(row.missingTokens)b.missingTokens=true;
      }
      return "ok";
    }
    const [usage,errors]=await Promise.all(["usage","errors"].map(k=>collect(k).catch(()=>"failed")));
    check();
    return {usage,errors,buckets:[...totals.values()]};
  }
  async function siteOps({group_id=0,hours,end}) {
    if(!Number.isSafeInteger(group_id)||group_id<0||!trafficHours.includes(hours)||!Number.isSafeInteger(end)||end%minute!==0)throw Error("本站统计范围无效");
    const q=new URLSearchParams({start_time:new Date(end-hours*3600000).toISOString(),end_time:new Date(end).toISOString()});
    if(group_id)q.set("group_id",String(group_id));
    const value=n=>Number.isFinite(n)&&n>=0?n:null;
    const count=n=>Number.isSafeInteger(n)&&n>=0?n:null;
    const r=await api("/admin/ops/dashboard/overview?"+q);
    const requests=count(r?.request_count_total);
    if(requests===null||(r.group_id??0)!==group_id)throw Error("本站运维数据不完整");
    return {requests,success:count(r.success_count),limited:count(r.business_limited_count),
      errors:count(r.error_count_sla),eligible:count(r.request_count_sla),
      upstream:count(r.upstream_error_count_excl_429_529),upstream429:count(r.upstream_429_count),upstream529:count(r.upstream_529_count),
      p95:value(r.ttft?.p95_ms),duration:value(r.duration?.avg_ms),qps:value(r.qps?.avg)};
  }
  async function request(type, values = {}) {
    if(type==="suppliers.traffic")return trafficStats(values);
    if(type==="suppliers.site-ops")return siteOps(values);
    if (type === "suppliers.load") return api("/suppliers", {raw:true, local:true});
    if (["suppliers.site-key","suppliers.apply","suppliers.detach","suppliers.connect", "suppliers.catalog", "suppliers.refresh", "suppliers.recover", "suppliers.mix-hold", "suppliers.mix-mode", "suppliers.compare", "suppliers.profit", "suppliers.models", "suppliers.account"].includes(type)) {
      return api("/suppliers/" + type.split(".")[1], {method:"POST", body:values, raw:true, local:true});
    }
    if (type === "suppliers.policy") {
      const cfg = await api("/admin/settings");
      return {low:cfg.openai_low_upstream_rate_priority_enabled,advanced:cfg.openai_advanced_scheduler_enabled, subscription:cfg.openai_advanced_scheduler_subscription_priority_enabled,
        weighted:cfg.openai_advanced_scheduler_sticky_weighted_enabled, rate:cfg.payment_balance_recharge_multiplier};
    }
    if (type === "suppliers.groups") {
      // sub2api-z: 拉取含已停用分组的完整目录，返回名称与不可用原因，避免设置页出现无名 #ID 且能自动清理不可用分组。
      const list = await api("/admin/groups/all?include_inactive=true");
      return (Array.isArray(list) ? list : []).map(g => {
        const reason = g.platform !== "openai" ? "非 OpenAI 分组" : g.status !== "active" ? "已停用" : g.require_oauth_only ? "仅限 OAuth" : "";
        return {id:g.id, name:(g.name||"").trim(), platform:g.platform||"", status:g.status||"", require_oauth_only:!!g.require_oauth_only, usable:!reason, reason};
      });
    }
    if (type === "suppliers.accounts") {
      const list = [], token = currentToken();
      for (let page = 1; page <= 20; page++) {
        const data = await api(`/admin/accounts?type=apikey&lite=1&sort_by=id&sort_order=asc&page_size=100&page=${page}`, {token});
        for (const a of data.items) if (a.type === "apikey") {
          const blocked = [a.rate_limit_reset_at,a.overload_until,a.temp_unschedulable_until].some(v=>Date.parse(v)>Date.now());
          const expired = a.auto_pause_on_expired && a.expires_at != null && Number(a.expires_at)*1000<=Date.now();
          list.push({id:a.id, name:a.name, platform:a.platform, url:a.credentials?.base_url || "", group_ids:a.group_ids||[],
            current:a.current_concurrency, max:a.concurrency, ...(Number.isSafeInteger(a.priority)?{priority:a.priority}:{}), models:Object.keys(a.credentials?.model_mapping||{}), schedulable:a.schedulable,
            available:a.schedulable && a.status==="active" && !blocked && !expired});
        }
        if (page >= data.pages || data.items.length < 100) return list;
      }
      throw Error("本地账号列表超过 2000 条，请缩小账号范围。");
    }
    if (type === "account.add-url" || type === "account.add-exchange" || type === "account.add-create" || type === "account.bind-profile") return addAccount(type, values);
    if (type === "upstream.logs" || type === "upstream.detail") return upstreamErrors(type, values);
    if (type === "account.directory") return accountDirectory(values.account_ids);
    if (type === "account.concurrency") return accountConcurrency();
    if (type === "upstream.stats") return upstreamStats(values);
    if (type === "account.requests") return accountRequests(values);
    if (type === "account.firsttoken") return accountFirstToken(values);
    if (type === "plan.accounts") return planAccounts();
    if (type === "plan.apply") return planApply(values);
    if (type === "ws.apply") return wsApply(values);
    if (type === "protection.apply") return protectionApply(values);
    if (type === "protection.global-get") return api("/admin/settings/openai-oauth-protection");
    if (type === "protection.global-save") return sensitive(token => api("/admin/settings/openai-oauth-protection", {method:"PUT", token, body:values}));
    if (type === "priority.apply") return priorityApply(values);
    if (type === "proxy.list") return proxyList();
    if(type === "context503.binding") return api("/binding", {raw:true, local:true});
    if(type === "context503.list") return api(`/context503?${new URLSearchParams(values)}`,{raw:true,local:true});
    if(type === "context503.detail") {if(!/^c\.[0-9]+\.[0-9]+$/.test(values.key))throw Error("请求标识无效");return api(`/context503/${values.key}`,{raw:true,local:true});}
    if(type === "fingerprint.get") {const id=Number(values?.account_id);if(!Number.isSafeInteger(id)||id<=0)throw Error("账号 ID 无效");return api(`/fingerprint/${id}`,{raw:true,local:true});}
    if(type === "fingerprint.reset") {const id=Number(values?.account_id);if(!Number.isSafeInteger(id)||id<=0)throw Error("账号 ID 无效");return api(`/fingerprint/${id}/reset`,{method:"POST",raw:true,local:true});}
    if(type === "fingerprint.outbound-capture") {const id=Number(values?.account_id);if(!Number.isSafeInteger(id)||id<=0)throw Error("账号 ID 无效");return api(`/fingerprint/${id}/outbound-capture`,{method:"POST",body:{enabled:values?.enabled === true},raw:true,local:true});}
    if(type === "fingerprint.capture-list") return api(`/fingerprint/capture`,{raw:true,local:true});
    if(type === "fingerprint.capture-start") return api(`/fingerprint/capture/start`,{method:"POST",body:{label:String(values?.label||""),target_key:String(values?.target_key||""),ttl_minutes:Number(values?.ttl_minutes)||30,max_hits:Number(values?.max_hits)||5},raw:true,local:true});
    if(type === "fingerprint.capture-stop") return api(`/fingerprint/capture/stop`,{method:"POST",body:{id:String(values?.id||""),remove:values?.remove === true},raw:true,local:true});
    if(type === "fingerprint.capture-clear") return api(`/fingerprint/capture/clear`,{method:"POST",body:{id:String(values?.id||"")},raw:true,local:true});
    if (type === "who503.load") {
      const day = /^\d{4}-\d{2}-\d{2}$/;
      if (!day.test(values.from) || !day.test(values.to)) throw Error("日期范围无效");
      return api(`/who503?${new URLSearchParams({from:values.from, to:values.to})}`, {raw:true, local:true});
    }
    if (type === "logs.load") {
      const {account_id:id, cursor} = values;
      if (!Number.isSafeInteger(id) || id <= 0 || (cursor && !/^[0-9]{1,19}$/.test(cursor))) throw Error("日志参数无效");
      const {days, end} = logRange(values);
      const query = new URLSearchParams({days:String(days), end:new Date(end).toISOString()});
      return api(`/logs/${id}` + (cursor ? `/${cursor}` : "") + `?${query}`, {raw:true, local:true});
    }
    if (type === "account.usage") {
      const ids = values.account_ids;
      if (!Array.isArray(ids) || !ids.length || ids.length > 100 || ids.some(id => !Number.isSafeInteger(id) || id <= 0)) throw new Error("额度查询账号 ID 无效");
      const result = await api("/admin/accounts/usage/batch", {method:"POST", body:{account_ids:[...new Set(ids)], force:values.force === true}});
      const usage = {}, errors = {};
      for (const id of ids) {
        const data = quotaView(result?.usage?.[String(id)]);
        if (data) usage[String(id)] = data;
        if (result?.errors?.[String(id)]) errors[String(id)] = "原版额度接口查询失败";
      }
      return {usage, errors};
    }
    if (["account.load","account.refresh","account.schedule","account.rename","account.models","account.group-options","account.groups","account.update","account.priority","account.pause","account.protection","account.model-mapping","account.reauth-url","account.reauth","account.siwc-mode","account.siwc-verify","account.delete-preview","account.delete"].includes(type)) return accountRequest(type, values);
    if (type === "history.load") {
      if(!Number.isSafeInteger(values.account_id) || values.account_id===0 || !/^[a-f0-9]{16}$/.test(values.suite))throw Error("历史记录参数无效");
      return api(`/history/${values.account_id}/${values.suite}`,{raw:true,local:true});
    }
    if (type === "timeline.load") {
      if (!Number.isSafeInteger(values.account_id) || values.account_id === 0) throw Error("账号 ID 无效");
      return api(`/timeline/${values.account_id}`, {raw:true, local:true});
    }
    if (type === "diagnostics.load") return api("/diagnostics", {raw:true, local:true});
    if (type === "dispatch.events") {
      const id = values.account_id ?? 0;
      if (!Number.isSafeInteger(id) || id < 0) throw Error("账号 ID 无效");
      return api(`/dispatch/events${id ? `?account_id=${id}` : ""}`, {raw:true, local:true});
    }
    if (type === "dispatch.confirm") {
      if (!Number.isSafeInteger(values.account_id) || values.account_id <= 0) throw Error("账号 ID 无效");
      return api(`/dispatch/${values.account_id}`, {method:"POST", body:{mode:"confirm"}, raw:true, local:true});
    }
    if (type === "dispatch.mode") {
      if (!Number.isSafeInteger(values.account_id) || values.account_id <= 0 || !["auto","manual"].includes(values.mode)) throw Error("调度参数无效");
      return api(`/dispatch/${values.account_id}`, {method:"POST", body:{mode:values.mode}, raw:true, local:true});
    }
    if (type === "dispatch.status") {
      if (!Number.isSafeInteger(values.account_id) || values.account_id <= 0 || !["0","1","2"].includes(values.status)) throw Error("账号状态无效");
      return api(`/dispatch/${values.account_id}`, {method:"POST", body:{status:values.status}, raw:true, local:true});
    }
    if (type === "manual.account") {
      if (!Number.isSafeInteger(values.account_id) || values.account_id === 0) throw Error("账号 ID 无效");
      return api("/runs/account/" + values.account_id, {raw:true, local:true});
    }
    if (type === "manual.cancelAll") return api("/runs/cancel-all", {method:"POST", raw:true, local:true});
    if (type === "manual.start") return api("/runs", {method:"POST", body:values, raw:true, local:true});
    if (type === "manual.status" || type === "manual.cancel") {
      if (!/^[a-zA-Z0-9_-]{16,80}$/.test(values.request_id)) throw new Error("测试 ID 无效");
      return api("/runs/" + values.request_id + (type === "manual.cancel" ? "/cancel" : ""), {method:type === "manual.cancel" ? "POST" : "GET", raw:true, local:true});
    }
    try {
      switch (type) {
        case "config.load": return {config:await api("/config", {raw:true, local:true})};
        case "plugin.status": {
          const [result, directory] = await Promise.all([api("/status", {raw:true, local:true}), groupDirectory(values.refresh_groups === true)]);
          return {result, groups:directory.groups, group_warning:directory.warning};
        }
        case "config.save": return {config:await api("/config", {method:"PUT", body:values.config, raw:true, local:true})};
        case "config.test": {
          const result = await api("/test", {method:"POST", raw:true, local:true});
          if (!result.success) throw new Error(result.message || "未能启动检测。");
          return {result};
        }
        default: throw new Error("不支持的网页操作。");
      }
    } catch (error) { if (error.status === 404) pluginIDPromise = null; throw error; }
  }
  window.monitorBridge = {request, accounts:true, manual:true, send:() => {}};

  // Custom menu iframes in the original host allow fullscreen. Normal standalone
  // tabs can also use this control; all navigation links remain credential-free.
  const toolbar = document.querySelector(".toolbar-actions");
  const expand = element("button", "全屏", "subtle-button"); expand.type = "button";
  expand.addEventListener("click", async () => {
    try {
      if (document.fullscreenElement) await document.exitFullscreen();
      else await document.documentElement.requestFullscreen();
    } catch { const notice = document.getElementById("notice"); notice.textContent = "浏览器未允许此页面全屏，可使用“独立打开”。"; notice.hidden = false; }
  });
  document.addEventListener("fullscreenchange", () => { expand.textContent = document.fullscreenElement ? "退出全屏" : "全屏"; });
  const open = element("a", "独立打开", "web-button"); open.href = location.pathname; open.target = "_blank"; open.rel = "noopener noreferrer";
  toolbar.prepend(expand, open);
})();
