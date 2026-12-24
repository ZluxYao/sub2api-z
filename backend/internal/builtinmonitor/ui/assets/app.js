"use strict";
(() => {
  const $ = id => document.getElementById(id);
  const model = window.monitorModel;
  const bridge = window.monitorBridge;
  const defaults = window.MONITOR_DEFAULTS;
  const statusNames = {pass:"正常", wrong:"降智", limited:"429 限流", timeout:"超时", error:"检测错误", skipped:"已跳过", moved:"自动换组"};
  const dispatch = window.monitorDispatch;
  const state = {
    saved: model.toPolicies(defaults), draft: null, snapshot: {accounts:[]},
    groups: [], groupWarning: "", loaded: false, connected: false, busy: false, polling: false, autoRefresh: true, alive: true,
    sortKey:"name", sortDirection:"asc", accountPanel:null, accountOverrides:new Map(), groupsOpen:new Set(), statusTouch:0, timer: null, page: 1, tab: "scope", directorySignature: "", noticeTimer: null, optimisticQueued: false
  };
  const filters = {search:"", group:"all", status:"all", scope:"all", region:"all", fingerprint:"all", upgrade:"", expiring:false};
  const node = (tag, text, className) => {
    const element = document.createElement(tag);
    if (text !== undefined) element.textContent = text;
    if (className) element.className = className;
    return element;
  };
  // Keep the execution directory separate from the administrator's display list.
  const deletedIDs = new Set();
  const accounts = () => (state.snapshot.accounts || []).filter(a => !deletedIDs.has(a.id) && !conc.stopped[a.id]?.inactive).map(raw => {
    const isKey = raw.account_type === "apikey";
    const plan = isKey ? {plan:"api", label:"API", expires_at:"", email:""} : plans.directory[raw.id], qs = window.monitorQuotaStats;
    const account = {...raw, held:state.snapshot.dispatch?.stops?.[raw.id], stop:conc.stopped[raw.id], email:plan?.email, subscriptionExpiry:plan?.expires_at,
      paid:!isKey && !!qs && qs.paidTier(qs.tierOf(plan?.plan))};
    const override = state.accountOverrides.get(account.id);
    if (account.held) state.accountOverrides.delete(account.id);
    if (!override || account.held) return account;
    if (Date.now() > override.until || (account.name === override.account.name && account.schedule_enabled === override.account.schedule_enabled && model.sameIDs(account.group_ids,override.account.group_ids))) { state.accountOverrides.delete(account.id); return account; }
    return {...account, ...override.account, pending_schedule:account.schedule_enabled !== override.account.schedule_enabled};
  });
  function supplierBoundIDs() {
    const ids = new Set();
    for (const s of state.saved?.suppliers || []) {
      for (const ch of s.channels || []) if (!ch.legacy && ch.account > 0) ids.add(ch.account);
    }
    return ids;
  }
  function tableAccounts() {
    const list = accounts(), active = new Set(list.map(a => a.id)), boundSuppliers = supplierBoundIDs();
    for (const rawKey of conc.apikeyAccounts || []) {
      if (active.has(rawKey.id) || deletedIDs.has(rawKey.id) || boundSuppliers.has(rawKey.id)) continue;
      let acc = {
        ...rawKey,
        account_type: "apikey",
        outside: !!rawKey.inactive,
        tests: [],
        paid: false,
      };
      const override = state.accountOverrides.get(acc.id);
      if (override && Date.now() <= override.until) {
        acc = {...acc, ...override.account, account_type: "apikey", pending_schedule: acc.schedule_enabled !== override.account.schedule_enabled};
      }
      active.add(acc.id);
      list.push(acc);
    }
    for (const stop of Object.values(conc.stopped)) {
      if (active.has(stop.id) || deletedIDs.has(stop.id)) continue;
      const plan = stop.planInfo, qs = window.monitorQuotaStats;
      list.push({...stop, held:state.snapshot.dispatch?.stops?.[stop.id], stop, outside:true, email:plan?.email, subscriptionExpiry:plan?.expires_at,
        paid:!!qs && qs.paidTier(qs.tierOf(plan?.plan))});
    }
    return list;
  }
  // Supplier channel accounts: tested like any account, listed only on the supplier page.
  const supplierAccounts = () => state.snapshot.supplier_accounts || [];
  const siteChannels = () => state.snapshot.site_channels || [];
  const allAccounts = () => [...tableAccounts().filter(a => !a.outside), ...supplierAccounts(), ...siteChannels()];
  const groupName = id => model.groupName(id, state.groups);
  // Status mode: the plugin keeps the three states itself and never changes groups.
  const statusMode = () => model.statusMode(state.saved);
  const stateNames = {0:"正常", 1:"微降智", 2:"降智"};
  const time = value => !value || value.startsWith("0001-") ? "—" : new Date(value).toLocaleString("zh-CN", {hour12:false});
  const badge = (text, tone = "") => node("span", text, "badge " + tone);

  const plans = {directory:{}, expires:0, pending:false, error:false};
  async function syncPlans(force) {
    if (!bridge.accounts || plans.pending || (!force && Date.now() < plans.expires)) return;
    const ids = (state.snapshot.accounts || []).map(a => a.id);
    if (!ids.length) return;
    plans.pending = true;
    try {
      const directory = await bridge.request("account.directory", {account_ids:ids});
      if (!state.alive) return;
      plans.directory = directory; plans.error = false; plans.expires = Date.now() + 300000;
    } catch {
      plans.error = true; plans.expires = Date.now() + 60000;
    } finally {
      plans.pending = false;
      if (state.alive && preview.hidden) renderTable();
    }
  }
  // Live concurrency (standalone only): polled with the 5 s refresh, painted in place.
  const conc = {data:{}, stopped:{}, apikeyAccounts:[], extra:{}, at:"", pending:false, next:0, error:false, group:"follow", groupSignature:""};
  $("status-filter").add(new Option("停调待处理", "held"));
  if (bridge.accounts) $("status-filter").add(new Option("401 停调", "401"));
  // conc.extra: load of supplier channel accounts, painted the same way but never summed.
  const loadOf = id => conc.data[id] ?? conc.extra[id];
  try { if (localStorage.getItem("account-monitor.concurrency-mode") === "total") $("concurrency-mode").value = "total"; } catch { /* Storage can be disabled. */ }
  try {
    const savedGroup = localStorage.getItem("account-monitor.concurrency-group");
    if (["follow", "all", "ungrouped"].includes(savedGroup) || /^[1-9]\d*$/.test(savedGroup)) conc.group = savedGroup;
  } catch { /* Storage can be disabled. */ }
  $("concurrency-group").addEventListener("change", () => {
    conc.group = $("concurrency-group").value;
    try { localStorage.setItem("account-monitor.concurrency-group", conc.group); } catch { /* Keep the choice for this page. */ }
    updateConcurrency();
  });
  $("concurrency-mode").addEventListener("change", () => {
    try { localStorage.setItem("account-monitor.concurrency-mode", $("concurrency-mode").value); } catch { /* Keep the choice for this page. */ }
    updateConcurrency();
  });
  async function syncConcurrency(force) {
    if (!bridge.accounts || conc.pending || document.hidden || (!force && Date.now() < conc.next)) return;
    conc.pending = true;
    const wasError = conc.error, first = !conc.at;
    let changed = false;
    try {
      const r = await bridge.request("account.concurrency");
      if (!state.alive || usage.busy?.()) return;
      const stopped = r.stopped || {};
      const apikeyAccounts = Array.isArray(r.apikey_accounts) ? r.apikey_accounts.filter(a => !deletedIDs.has(a.id)) : [];
      conc.data = r.concurrency || {};
      for (const id of deletedIDs) { delete stopped[id]; delete conc.data[id]; }
      changed = JSON.stringify(stopped) !== JSON.stringify(conc.stopped) || JSON.stringify(apikeyAccounts) !== JSON.stringify(conc.apikeyAccounts);
      conc.stopped = stopped;
      conc.apikeyAccounts = apikeyAccounts;
      conc.defaults = r.quota_defaults || null; conc.at = r.at || new Date().toISOString(); conc.error = false; conc.errorMsg = "";
      if (r.protection_config) applyProtGlobalConfig(r.protection_config);
    }
    catch (err) { conc.error = true; conc.errorMsg = err?.message || String(err || ""); /* Keep the last values, visibly marked as stale. */ }
    finally {
      conc.pending = false; conc.next = Date.now() + 4000;
      if (state.alive && changed) updateDirectory();
      const emptyState = (first || wasError !== conc.error) && (filters.status === "401" || !tableAccounts().length);
      if (state.alive && (changed || emptyState) && preview.hidden && !prioBusy() && !statusBusy() && !usage.busy?.()) renderTable();
      else if (state.alive) updateConcurrency();
    }
  }
  const defaultProtGlobalConfig = () => ({
    enabled: true,
    session_idle_timeout_minutes: 5,
    rpm_soft_ratio_percent: 80,
    burst_concurrency_threshold: 20,
    plus:   {recommended_concurrency:1, max_sessions:2, base_rpm:20},
    team:   {recommended_concurrency:0, max_sessions:0, base_rpm:0},
    pro:    {recommended_concurrency:4, max_sessions:5, base_rpm:40},
    pro500: {recommended_concurrency:6, max_sessions:8, base_rpm:60}
  });
  let protGlobal = defaultProtGlobalConfig();
  let protGlobalLoaded = false;
  let protGlobalBusy = false;
  function normalizeProtGlobalConfig(raw) {
    const def = defaultProtGlobalConfig();
    if (!raw || typeof raw !== "object") return def;
    const tier = (v, d) => ({
      recommended_concurrency: Number.isSafeInteger(v?.recommended_concurrency) && v.recommended_concurrency >= 0 ? v.recommended_concurrency : d.recommended_concurrency,
      max_sessions: Number.isSafeInteger(v?.max_sessions) && v.max_sessions >= 0 ? v.max_sessions : d.max_sessions,
      base_rpm: Number.isSafeInteger(v?.base_rpm) && v.base_rpm >= 0 ? v.base_rpm : d.base_rpm
    });
    return {
      enabled: raw.enabled !== false,
      session_idle_timeout_minutes: Number.isSafeInteger(raw.session_idle_timeout_minutes) && raw.session_idle_timeout_minutes > 0 ? raw.session_idle_timeout_minutes : def.session_idle_timeout_minutes,
      rpm_soft_ratio_percent: Number.isSafeInteger(raw.rpm_soft_ratio_percent) && raw.rpm_soft_ratio_percent >= 50 && raw.rpm_soft_ratio_percent <= 95 ? raw.rpm_soft_ratio_percent : def.rpm_soft_ratio_percent,
      burst_concurrency_threshold: Number.isSafeInteger(raw.burst_concurrency_threshold) && raw.burst_concurrency_threshold >= 0 ? raw.burst_concurrency_threshold : def.burst_concurrency_threshold,
      plus: tier(raw.plus, def.plus),
      team: tier(raw.team, def.team),
      pro: tier(raw.pro, def.pro),
      pro500: tier(raw.pro500, def.pro500)
    };
  }
  const protTierName = tier => tier === "pro500" ? "Pro 500" : tier === "pro" ? "Pro" : tier === "team" ? "Team" : tier === "free" ? "Free" : "Plus";
  const protSoftRpm = (base, ratio = protGlobal.rpm_soft_ratio_percent) => base <= 0 ? 0 : base === 1 ? 1 : Math.max(1, Math.min(base - 1, Math.ceil(base * ((ratio || 80) / 100))));
  const protDefaultsForTier = tier => {
    const key = tier === "pro500" ? "pro500" : tier === "pro" ? "pro" : tier === "team" ? "team" : "plus";
    const t = protGlobal[key] || defaultProtGlobalConfig()[key];
    return {
      concurrency: t.recommended_concurrency,
      max_sessions: t.max_sessions,
      base_rpm: t.base_rpm,
      soft_rpm: protSoftRpm(t.base_rpm),
      idle_minutes: protGlobal.session_idle_timeout_minutes || 5
    };
  };
  const protSourceLabel = (src, tier) => src === "global_disabled" ? "全局保号护栏已关闭" : src === "manual" ? "手动设置" : src === "disabled" ? "已关闭" : src === "burst" ? `速刷免限（并发 ≥ ${protGlobal.burst_concurrency_threshold || 20}）` : `${protTierName(tier)} 套餐预设`;
  const isProtGlobalOff = p => !!p && (p.global_enabled === false || p.max_sessions_source === "global_disabled" || p.base_rpm_source === "global_disabled");
  const isProtBurst = p => !!p && !isProtGlobalOff(p) && !p.max_sessions && !p.base_rpm && (["burst", "disabled"].includes(p.max_sessions_source) || ["burst", "disabled"].includes(p.base_rpm_source));
  const isProtPresetUnlimited = p => !!p && !isProtGlobalOff(p) && !isProtBurst(p) && !p.max_sessions && !p.base_rpm;
  function syncProtPresetButtonLabels() {
    const labels = {plus:"Plus", team:"Team", pro:"Pro", pro500:"Pro 500"};
    for (const [k, label] of Object.entries(labels)) {
      const btn = document.querySelector(`[data-prot-preset="${k}"]`);
      if (!btn) continue;
      const d = protDefaultsForTier(k);
      btn.textContent = (!d.max_sessions && !d.base_rpm)
        ? `${label} 无上限 (不限)`
        : `${label} 保号 (${d.concurrency || "不限"}/${d.max_sessions || "不限"}/${d.base_rpm || "不限"})`;
    }
  }
  function renderProtGlobalBar() {
    const bar = $("prot-global-bar");
    if (!bar) return;
    bar.hidden = !protGlobalLoaded;
    if (!protGlobalLoaded) return;
    const on = protGlobal.enabled !== false;
    bar.dataset.enabled = String(on);
    $("prot-global-state").textContent = on ? "已开启" : "已关闭";
    const toggle = $("prot-global-toggle");
    toggle.setAttribute("aria-checked", String(on));
    toggle.disabled = protGlobalBusy;
    const p = protGlobal;
    const fmt = t => (!t.max_sessions && !t.base_rpm) ? "无上限" : `${t.recommended_concurrency || "∞"}/${t.max_sessions || "∞"}/${t.base_rpm || "∞"}`;
    $("prot-global-open").title = on
      ? `全局保号护栏已开启（点击调整阈值）\nPlus ${fmt(p.plus)} · Team ${fmt(p.team)} · Pro ${fmt(p.pro)} · Pro 500 ${fmt(p.pro500)}`
      : "全局保号护栏已关闭：当前所有 OpenAI OAuth 账号暂不限制活跃会话与本地 RPM（仍实时观测，点击打开设置或直接拨动右侧开关恢复）";
  }
  function applyProtGlobalConfig(raw) {
    protGlobal = normalizeProtGlobalConfig(raw);
    protGlobalLoaded = true;
    renderProtGlobalBar();
    syncProtPresetButtonLabels();
    if (state.accountPanel?.protection) paintProtectionPanel(state.accountPanel);
  }
  function paintConcurrency(el) {
    const v = loadOf(el.dataset.concId);
    el.hidden = !v; if (!v) return;
    const p = v.protection, rec = p?.recommended_concurrency || 0;
    const over = !!p && !isProtGlobalOff(p) && !isProtBurst(p) && !isProtPresetUnlimited(p) && rec > 0 && v.max > rec;
    el.textContent = over ? `并发 ${v.current}/${v.max} (>${rec})` : `并发 ${v.current}/${v.max}`;
    el.dataset.tone = v.max && v.current >= v.max ? "full" : v.current > 0 ? "busy" : over ? "over" : "";
    const recNote = p ? (isProtGlobalOff(p) ? `\n全局保号护栏已关闭${rec > 0 ? `（推荐并发参考 ${rec}）` : ""}，当前仅实时观测不限流` : isProtBurst(p) ? `\n速刷放开模式（并发上限 ${v.max}，不限会话与 RPM）` : isProtPresetUnlimited(p) ? `\n套餐 ${protTierName(p.plan_tier)} 默认无上限（不限会话与 RPM，仅实时观测）` : rec > 0 ? `\n套餐 ${protTierName(p.plan_tier)} 推荐并发 ${rec}${over ? "（当前高于推荐值，高并发可能增加风控风险）" : ""}` : "") : "";
    el.title = `正在占用 ${v.current} 个并发槽位，上限 ${v.max}（与原版账号管理一致）${recNote}\n更新于 ${time(conc.at)}`;
  }
  function paintProtection(el) {
    const v = loadOf(el.dataset.protId);
    el.replaceChildren();
    if (!v) { el.hidden = true; return; }
    const p = v.protection;
    const activeSess = Number.isSafeInteger(v.active_sessions) ? v.active_sessions : (p?.active_sessions || 0);
    const curRpm = Number.isSafeInteger(v.current_rpm) ? v.current_rpm : (p?.current_rpm || 0);
    const idleWin = p?.session_idle_timeout_minutes || protGlobal.session_idle_timeout_minutes || 5;
    el.hidden = false;

    if (isProtGlobalOff(p)) {
      const modeTag = node("span", "护栏·全局关", "prot-badge");
      modeTag.dataset.tone = "globaloff";
      modeTag.title = "全局保号护栏已关闭：当前所有 OpenAI OAuth 账号不限制活跃会话与本地 RPM（下方仍实时观测）。点击顶部「保号护栏」开关可随时恢复。";
      el.append(modeTag);
    } else if (isProtBurst(p)) {
      const modeTag = node("span", "⚡ 速刷·不限", "prot-badge");
      modeTag.dataset.tone = "burst";
      modeTag.title = `速刷放开模式：不限制活跃会话数与本地 RPM（${protSourceLabel(p.max_sessions_source || p.base_rpm_source, p.plan_tier)}），下方仍实时观测。`;
      el.append(modeTag);
    } else if (isProtPresetUnlimited(p)) {
      const modeTag = node("span", `${protTierName(p.plan_tier)}·无上限`, "prot-badge");
      modeTag.dataset.tone = "observe";
      modeTag.title = `${protTierName(p.plan_tier)} 套餐默认无上限（不限活跃会话与本地 RPM，仅实时观测；如需限流可在全局保号设置或单账号设置中配置）。`;
      el.append(modeTag);
    }

    // 活跃会话：有限流显示 现有/上限 [A|M]，无上限或 API Key 账号照常实时观测显示 会话 n
    if (p && p.max_sessions > 0) {
      const tag = node("span", `会话 ${activeSess}/${p.max_sessions} ${p.max_sessions_source === "manual" ? "[M]" : "[A]"}`, "prot-badge");
      tag.dataset.tone = activeSess >= p.max_sessions ? "full" : activeSess >= p.max_sessions * 0.8 ? "warn" : "";
      tag.title = `活跃会话 ${activeSess}/${p.max_sessions}（空闲窗口 ${idleWin} 分钟 · 来源：${protSourceLabel(p.max_sessions_source, p.plan_tier)}）\n同会话及其 Codex 子代理共享 1 个会话槽位；满员时优先分流其他账号，全池满自动平滑溢出（不报 503）`;
      el.append(tag);
    } else {
      const tag = node("span", `会话 ${activeSess}`, "prot-badge");
      tag.dataset.tone = activeSess > 0 ? "active" : "observe";
      tag.title = `实时活跃会话 ${activeSess}（近 ${idleWin} 分钟窗口 · 无上限，仅观测）`;
      el.append(tag);
    }

    // RPM：有限流显示 现有/上限 [A|M]，无上限或 API Key 账号照常实时观测显示 RPM n
    if (p && p.base_rpm > 0) {
      const ratio = protGlobal.rpm_soft_ratio_percent || 80;
      const soft = p.rpm_soft_limit > 0 ? p.rpm_soft_limit : protSoftRpm(p.base_rpm, ratio);
      const tag = node("span", `RPM ${curRpm}/${p.base_rpm} ${p.base_rpm_source === "manual" ? "[M]" : "[A]"}`, "prot-badge");
      tag.dataset.tone = curRpm >= p.base_rpm ? "full" : curRpm >= soft ? "soft" : curRpm >= p.base_rpm * 0.6 ? "warn" : "";
      tag.title = `本地严格 RPM ${curRpm}/${p.base_rpm}（${ratio}% 软水线 ${soft} 优先避让新会话 · 100% 硬停 ${p.base_rpm} 本地切号防超发 · 来源：${protSourceLabel(p.base_rpm_source, p.plan_tier)}）`;
      el.append(tag);
    } else {
      const tag = node("span", `RPM ${curRpm}`, "prot-badge");
      tag.dataset.tone = curRpm > 0 ? "active" : "observe";
      tag.title = `当前分钟实时 RPM ${curRpm}（无上限，仅观测）`;
      el.append(tag);
    }
  }
  // Inline priority, same interaction as the original account list: −/+ on hover,
  // click the number to type; consecutive steps are merged into one save.
  const prio = {edits:new Map()}; // id -> {draft, timer, saving, typing}
  const prioBusy = () => [...prio.edits.values()].some(e => e.typing || e.timer || e.saving);
  function paintPriority(el) {
    const id = Number(el.dataset.prioId), p = loadOf(id)?.priority, e = prio.edits.get(id);
    el.hidden = !Number.isSafeInteger(p); if (el.hidden || e?.typing) return;
    const value = e ? e.draft : p, manual = (state.saved?.priority_manual_ids || []).includes(id);
    el.querySelector(".prio-value").textContent = String(value);
    el.querySelector(".prio-manual").hidden = !manual;
    el.dataset.dirty = String(!!e && e.draft !== p); el.dataset.saving = String(!!e?.saving);
    el.querySelector("[data-step='-1']").disabled = !!e?.saving || value <= 1;
    el.querySelector("[data-step='1']").disabled = !!e?.saving || value >= 100000;
    el.title = `优先级 ${value}：数值越小越优先使用（与原版账号管理同一设置）\n${manual ? "手动优先级：按套餐应用时不改它" : "自动：按套餐应用时跟随套餐优先级"}`;
  }
  async function savePriority(id) {
    const e = prio.edits.get(id); if (!e) return;
    clearTimeout(e.timer); e.timer = null;
    const current = loadOf(id)?.priority;
    if (e.draft === current) { prio.edits.delete(id); updateConcurrency(); return; }
    e.saving = true; updateConcurrency();
    try {
      const r = await bridge.request("account.priority", {account_id:id, priority:e.draft});
      if (loadOf(id)) loadOf(id).priority = r.priority;
      if (conc.extra[id]) suppliersPage?.priority(id, r.priority);
    } catch (error) { notify("更新优先级失败：" + error.message); }
    finally { prio.edits.delete(id); updateConcurrency(); }
  }
  function stepPriority(id, delta) {
    const base = prio.edits.get(id)?.draft ?? loadOf(id)?.priority;
    if (!Number.isSafeInteger(base) || prio.edits.get(id)?.saving) return;
    const next = Math.min(100000, Math.max(1, base + delta)); if (next === base) return;
    const e = prio.edits.get(id) || {}; clearTimeout(e.timer);
    prio.edits.set(id, {...e, draft:next, timer:setTimeout(() => savePriority(id), 450)}); updateConcurrency();
  }
  function priorityCell(id) {
    const el = node("span", undefined, "prio-cell"); el.dataset.prioId = String(id);
    const minus = node("button", "−", "prio-step"), value = node("button", "", "prio-value"), plus = node("button", "+", "prio-step");
    for (const [b, d, label] of [[minus, -1, "提高优先级（数值 -1）"], [plus, 1, "降低优先级（数值 +1）"]]) {
      b.type = "button"; b.dataset.step = String(d); b.title = label; b.setAttribute("aria-label", label);
      b.addEventListener("click", () => stepPriority(id, d));
    }
    value.type = "button"; value.setAttribute("aria-label", "优先级，点击直接输入");
    value.addEventListener("click", () => {
      const e = prio.edits.get(id); if (e?.saving) return;
      const start = e?.draft ?? loadOf(id)?.priority; if (!Number.isSafeInteger(start)) return;
      clearTimeout(e?.timer); prio.edits.set(id, {draft:start, typing:true});
      const input = node("input", undefined, "prio-input"); input.type = "text"; input.inputMode = "numeric"; input.value = String(start); input.setAttribute("aria-label", "优先级");
      let done = false;
      const finish = commit => {
        if (done) return; done = true;
        const v = Number(input.value.trim()), ok = commit && Number.isSafeInteger(v) && v >= 1 && v <= 100000;
        input.replaceWith(value); prio.edits.set(id, {draft:ok ? v : start});
        if (!ok && commit && input.value.trim() !== String(start)) notify("优先级须为 1–100000 的整数");
        savePriority(id);
      };
      input.addEventListener("keydown", ev => {
        if (ev.key === "Enter") { ev.preventDefault(); finish(true); }
        else if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); input.value = String(start); finish(false); }
        else if (ev.key === "ArrowUp" || ev.key === "ArrowDown") { ev.preventDefault(); const v = Number(input.value) || start; input.value = String(Math.min(100000, Math.max(1, v + (ev.key === "ArrowUp" ? 1 : -1)))); }
      });
      input.addEventListener("blur", () => finish(true));
      value.replaceWith(input); input.focus(); input.select();
    });
    const manual = node("span", "手动", "prio-manual"); manual.hidden = true;
    el.append(node("span", "优先级", "prio-label"), minus, value, plus, manual);
    paintPriority(el); return el;
  }
  // Header counts and normal-channel 7-day quota (standalone only).
  function updateQuotaStats() {
    const qs = window.monitorQuotaStats, el = $("quota-stats");
    if (!qs || !bridge.accounts || !conc.at) { el.hidden = true; return; }
    const cfg = qs.config(state.saved), rule = state.saved.naming, now = Date.now();
    const rows = tableAccounts().map(a => {
      const timeline = model.timeline(a.timeline, now);
      const current = timeline.segments.find(seg => seg.current);
      let channel = "";
      // Unmatched or ambiguous groups, or a status not read yet, have no channel.
      if (!a.outside && (rule || statusMode())) {
        try { channel = window.monitorNaming.channelOf(state.saved, a); } catch {}
      }
      return {id:a.id, plan:a.stop?.planInfo?.plan || plans.directory[a.id]?.plan || "", region:state.saved.account_regions?.[String(a.id)] || "",
        channel, degraded:current ? current.state === "degraded" : null,
        ready:model.upgradeStatus(timeline, state.saved) === "ready"};
    });
    // Account cost is needed only for the estimate, and only for normal-channel accounts.
    if (cfg.estimate) usage.ensure(rows.filter(r => r.channel === "0").map(r => r.id));
    const planNotice = plans.error ? "套餐同步失败，仅统计已读取的付费账号，请刷新重试。" :
      plans.pending && !plans.expires ? "正在读取账号套餐…" : "";
    qs.render(el, qs.compute(rows, cfg, conc.data, id => usage.data?.(id)), model.upgradeDays(state.saved), planNotice);
  }
  function updateConcurrency() {
    // The header summary must never stop the concurrency display.
    try { updateQuotaStats(); } catch (error) { $("quota-stats").hidden = true; console.error(error); }
    usage.paint?.();
    document.querySelectorAll("[data-conc-id]").forEach(paintConcurrency); document.querySelectorAll("[data-prot-id]").forEach(paintProtection); document.querySelectorAll("[data-prio-id]").forEach(paintPriority);
    const summary = $("concurrency-summary"), total = $("concurrency-total"), note = $("concurrency-note");
    summary.hidden = !bridge.accounts;
    if (summary.hidden) return;
    const ids = [...new Set([...state.groups.map(g => g.id), ...accounts().flatMap(a => a.group_ids || []), ...Object.values(conc.data).flatMap(v => v.group_ids)])].sort((a,b) => a-b);
    if (/^[1-9]\d*$/.test(conc.group) && !ids.includes(Number(conc.group))) ids.push(Number(conc.group));
    const groupEntries = [["follow", "跟随列表分组"], ["all", "固定：全部分组"], ["ungrouped", "固定：未分组"], ...ids.map(id => [String(id), `固定：${groupName(id)}`])];
    const signature = JSON.stringify(groupEntries);
    if (signature !== conc.groupSignature) {
      $("concurrency-group").replaceChildren(...groupEntries.map(([value, label]) => new Option(label, value)));
      conc.groupSignature = signature;
    }
    $("concurrency-group").value = conc.group;
    const group = conc.group === "follow" ? filters.group : conc.group;
    const scope = group === "all" ? "全部分组" : group === "ungrouped" ? "未分组" : groupName(Number(group));
    $("concurrency-group").title = conc.group === "follow" ? `跟随列表：${scope}；选择其他选项可固定统计分组` : `已固定：${scope}，不随列表分组切换；在当前浏览器自动记住`;
    $("concurrency-scope").hidden = conc.group !== "follow";
    $("concurrency-scope").textContent = scope;
    $("concurrency-scope").title = scope;
    total.dataset.tone = "";
    if (!conc.at) {
      total.textContent = conc.error ? "读取失败" : "读取中…";
      total.title = conc.error && conc.errorMsg ? `读取失败：${conc.errorMsg}（点击刷新重试）` : "点击刷新检测状态可重试";
      note.textContent = conc.error ? "请刷新重试" : "";
      return;
    }
    // Only the group changes this scope: search, test result and pagination do not.
    const rows = Object.values(conc.data).filter(v => group === "all" ||
      (group === "ungrouped" ? !v.group_ids.length : v.group_ids.includes(Number(group))));
    const available = rows.filter(v => v.available), onlyAvailable = $("concurrency-mode").value === "available";
    const values = onlyAvailable ? available : rows;
    const used = values.reduce((s, v) => s + v.current, 0), max = values.reduce((s, v) => s + v.max, 0);
    const ratio = max ? `${Number((used / max * 100).toFixed(1))}%` : onlyAvailable ? "暂无可用容量" : "未配置容量";
    total.textContent = rows.length ? `${used}/${max} · ${ratio}` : "暂无账号";
    total.dataset.tone = max && used >= max ? "full" : used ? "busy" : "";
    const unknown = rows.filter(v => v.quota_unknown).length, quotaBlocked = rows.filter(v => v.quota_windows?.length).length;
    const excluded = rows.length - available.length - unknown;
    if (onlyAvailable && unknown) { total.textContent = "额度阈值待确认"; total.dataset.tone = ""; }
    note.textContent = conc.error ? "更新失败 · 上次数据" : unknown ? `${unknown} 个待确认 · 请刷新` : excluded ? `${excluded} 个不可用` + (quotaBlocked ? `（额度 ${quotaBlocked}）` : "") : "";
    note.dataset.error = String(conc.error || unknown > 0);
    summary.title = `${scope} · 仅统计当前检测目录的 OpenAI OAuth 账号；跨组账号在全部分组中只计一次。\n` +
      (onlyAvailable ? "可用账号的占用 ÷ 可用账号的并发上限；排除暂停、异常、限流、过载冷却、临时不可调度、过期自动暂停及达到 5h / 周额度停调阈值的账号。阈值按账号手动值优先、否则继承系统默认；尊重单窗口关闭停调及自动重置卡规则。占满的账号仍计入容量。" : "组内全部账号的占用 ÷ 全部账号的并发上限，包含不可用账号。") +
      `\n确认可用 ${available.length} / 全部 ${rows.length} 个账号；不受搜索、检测结果筛选或分页影响。\n更新于 ${time(conc.at)}`;
    total.title = "";
    conc.modelRows = values; conc.modelScope = `${scope} · ${onlyAvailable ? "可用并发" : "总并发"}`;
    if (previewAnchor === total) paintModelPreview();
    note.title = conc.error ? `读取失败${conc.errorMsg ? `（${conc.errorMsg}）` : ""}，以上为 ${time(conc.at)} 的数据；点击刷新重试。` : unknown ? "系统默认额度阈值读取失败，无法确认继承默认值的账号是否可用；可切到总并发查看总容量，或点击刷新重试。" : "不可用账号已从可用并发的占用和容量中一并排除；总并发包含这些账号。额度阈值检查同时包含 5h 与周额度。";
  }

  function updatePlan(el) {
    if (el.dataset.accountType === "apikey") {
      el.textContent = "API";
      el.hidden = false;
      el.dataset.tone = "api";
      el.title = "OpenAI API Key 账号（非 OAuth 订阅套餐）";
      return;
    }
    const label = conc.stopped[el.dataset.planId]?.planInfo?.label || plans.directory[el.dataset.planId]?.label;
    el.textContent = label || (plans.error ? "套餐读取失败" : "");
    el.hidden = !el.textContent;
    el.dataset.tone = label === "Free" ? "free" : label === "Plus" ? "plus" : /^Pro /.test(label) ? "pro" : label === "异常" ? "error" : "";
    el.title = plans.error ? "套餐同步失败，可点击刷新重试" : "账号套餐";
  }
  function tickDeadline(el, now) {
    const seconds = Math.ceil((Date.parse(el.dateTime) - now) / 1000);
    if (seconds <= 0) { el.textContent = "已到计划时间"; return; }
    const hrs = Math.floor(seconds / 3600), mins = Math.floor(seconds / 60) % 60;
    el.textContent = "下次 " + (hrs ? hrs + "时 " : "") + (hrs || mins ? mins + "分 " : "") + (seconds % 60) + "秒后";
  }
  function countdown(deadline, accountID = "") {
    const el = node("time", undefined, "next-deadline");
    el.dataset.owner = accountID; el.dateTime = deadline; el.title = "下次计划时间 " + time(deadline);
    tickDeadline(el, Date.now()); return el;
  }
  const clock = setInterval(() => {
    const now = Date.now(); document.querySelectorAll(".next-deadline").forEach(el => tickDeadline(el, now));
  }, 1000);
  let logPanel, suppliersPage;
  function updateLogWarning(panel, request) {
    if (logPanel !== panel || panel.request !== request) return;
    const count = $("logs-list").querySelectorAll(".log-overloaded").length;
    $("logs-warning").hidden = !count;
    $("logs-warning").textContent = `本页发现 ${count} 条 503 overloaded，建议关注并手动复测。此信号仅作预警，不自动判定降智。`;
  }
  function upstreamRow(panel, record, request) {
    const item = node("details", undefined, "log-entry"), summary = node("summary");
    const code = badge(String(record.code || "未知"), "error-code"), title = node("strong", model.upstreamLog(record).title);
    const flag = badge("过载预警", "overload-tag");
    summary.append(code, title, flag,
      node("small", [`#${record.id}`, time(record.at), `上游账号 #${panel.id}`, record.model].filter(Boolean).join(" · "), "meta"));
    const text = node("pre");
    const missing = badge("明细不完整", ""); missing.hidden = true; summary.insertBefore(missing, summary.lastChild);
    let pending, loaded = false;
    const mark = data => {
      const view = model.upstreamLog(data);
      title.textContent = view.title;
      flag.hidden = !view.overloaded;
      item.classList.toggle("log-overloaded", !flag.hidden);
      updateLogWarning(panel, request);
    };
    mark(record);
    const loadDetail = () => {
      if (loaded) return Promise.resolve();
      if (pending) return pending;
      text.textContent = "正在读取官方明细…";
      pending = (async () => {
        try {
          const detail = await bridge.request("upstream.detail", {account_id:panel.id,id:record.id});
          if (logPanel !== panel || panel.request !== request || !state.alive) return;
          const lines = [record.message,detail.message,detail.detail].filter(Boolean);
          text.textContent = lines.length ? "原始报错：\n" + [...new Set(lines)].join("\n") : "官方未保存原始报错。";
          if (detail.code) code.textContent = String(detail.code);
          const merged = {...record, ...detail, code:detail.code || record.code, message:detail.message || record.message};
          mark(merged);
          missing.hidden = !model.upstreamLog(merged).incomplete;
          loaded = true;
        } catch (error) { text.textContent = error.message + " · 收起后可重试"; }
        finally { pending = null; }
      })();
      return pending;
    };
    item.addEventListener("toggle", () => { if (item.open) loadDetail(); });
    item.append(summary,text);
    return {item, loadDetail, needsDetail:Number(record.code) === 503 && !model.upstreamLog(record).overloaded};
  }
  async function loadLogs(panel, cursor = "") {
    if (!panel) return;
    const request = panel.request = (panel.request || 0) + 1;
    const current = () => logPanel === panel && panel.request === request && state.alive;
    $("logs-list").replaceChildren(); $("logs-status").textContent = "正在读取…";
    $("logs-warning").hidden = true;
    $("logs-more").hidden = true; $("logs-latest").hidden = true;
    try {
      if (panel.source === "upstream") {
        const number = Number(cursor) || 1;
        const page = await bridge.request("upstream.logs", {account_id:panel.id, days:panel.days, end:panel.end, page:number});
        if (!current()) return;
        const rows = page.entries.map(record => upstreamRow(panel,record,request));
        $("logs-list").replaceChildren(...rows.map(row => row.item));
        updateLogWarning(panel, request);
        $("logs-status").textContent = page.total ? `共 ${page.total} 条 · 第 ${number} / ${page.pages} 页` : `官方近 ${panel.days} 天内没有此账号的上游错误记录`;
        panel.next = number < page.pages ? number+1 : null;
        $("logs-more").textContent = "更早记录"; $("logs-more").hidden = !panel.next;
        $("logs-latest").hidden = number === 1; $("logs-list").scrollTop = 0;
        // Only enrich ambiguous 503s on this page, with bounded concurrency.
        const queue = rows.filter(row => row.needsDetail);
        const worker = async () => { while (queue.length && current()) await queue.shift().loadDetail(); };
        await Promise.all(Array.from({length:Math.min(3,queue.length)}, worker));
        return;
      }
      const page = await bridge.request("logs.load", {account_id:panel.id, cursor, days:panel.days, end:panel.end});
      if (!current()) return;
      for (const record of page.entries) {
        const item = node("details", undefined, "log-entry"), summary = node("summary");
        const status = record.source === "connection" && record.status === "pass" ? "连接成功" : statusNames[record.status];
        const source = {scheduled:"定时", intelligence:"手动", pool:"号池检测", connection:"手动", legacy:"旧版", dispatch:"自动调度"}[record.source];
        summary.append(badge(status || "未知", record.status === "pass" ? "green" : record.status === "moved" ? "amber" : ""), node("strong", record.question),
          node("small", [time(record.at), source, record.model].filter(Boolean).join(" · "), "meta"));
        item.append(summary, node("pre", [record.message,record.answer].filter(Boolean).join("\n") || "本次没有保存回复。"));
        window.monitorTesting.append503Label(summary.querySelector("strong"), record);
        window.monitorTesting.appendDetail(item, record);
        if (record.detail || record.response_preview) item.open = true;
        $("logs-list").append(item);
      }
      $("logs-status").textContent = page.entries.length ? `本页 ${page.entries.length} 条` : `近 ${panel.days} 天内没有更多检测记录`;
      panel.next = page.previous; $("logs-more").textContent = "更早记录"; $("logs-more").hidden = !panel.next;
    } catch (error) {
      if (!current()) return;
      $("logs-status").textContent = error.message; panel.next = cursor;
      $("logs-more").textContent = "重试"; $("logs-more").hidden = false;
    }
    $("logs-latest").hidden = !cursor; $("logs-list").scrollTop = 0;
  }
  function openLogs(account) {
    logPanel = {id:account.id, days:7}; $("logs-account").textContent = `${account.name} · #${account.id}`;
    $("logs-dialog").showModal(); selectLogSource("upstream");
  }
  function selectLogSource(source, days = logPanel?.days) {
    if (!logPanel) return;
    logPanel = {id:logPanel.id, source, days, end:new Date().toISOString()};
    $("logs-upstream").setAttribute("aria-pressed", String(source === "upstream"));
    $("logs-probes").setAttribute("aria-pressed", String(source === "probes"));
    for (const button of $("logs-range").querySelectorAll("button")) button.setAttribute("aria-pressed", String(Number(button.dataset.days) === days));
    $("logs-period").textContent = `近${days}天`;
    $("logs-period").title = `${time(new Date(Date.parse(logPanel.end)-days*86400000).toISOString())} — ${time(logPanel.end)}`;
    loadLogs(logPanel);
  }
  $("logs-upstream").addEventListener("click", () => selectLogSource("upstream"));
  $("logs-probes").addEventListener("click", () => selectLogSource("probes"));
  for (const button of $("logs-range").querySelectorAll("button")) button.addEventListener("click", () => { if (logPanel) selectLogSource(logPanel.source, Number(button.dataset.days)); });
  $("close-logs").addEventListener("click", () => { logPanel = null; $("logs-dialog").close(); });
  $("logs-dialog").addEventListener("cancel", () => { logPanel = null; });
  $("logs-more").addEventListener("click", () => { if (logPanel) loadLogs(logPanel, logPanel.next); });
  $("logs-latest").addEventListener("click", () => loadLogs(logPanel));
  function notify(text, success = false) {
    clearTimeout(state.noticeTimer);
    $("notice").textContent = text;
    $("notice").hidden = !text;
    $("notice").className = "notice" + (success ? " success" : "");
    // A failure must stay long enough to be read; the 5-second poll would otherwise clear it at once.
    state.noticeHold = text && !success ? Date.now() + 8000 : 0;
    if (success) state.noticeTimer = setTimeout(() => { $("notice").hidden = true; }, 5000);
  }
  function controls() {
    $("save").disabled = state.busy || !state.loaded;
    $("open-settings").disabled = state.busy || !state.loaded;
    $("edit-filter-days").disabled = state.busy || !state.loaded;
    $("edit-scope").disabled = state.busy || !state.loaded;
    $("dispatch-summary").disabled = state.busy || !state.loaded;
    $("run").disabled = state.busy || !state.loaded || !state.connected || state.snapshot.running || state.snapshot.queued || state.optimisticQueued;
    $("run").querySelector("span").textContent = state.snapshot.running ? "检测中…" : (state.snapshot.queued || state.optimisticQueued ? "已排队" : "立即检测");
    $("refresh").disabled = state.polling;
    for (const button of $("rows").querySelectorAll(".renewal-switch")) {
      button.disabled = state.busy || !state.loaded;
      if (state.renewalSaving === Number(button.dataset.renewalId)) {
        button.setAttribute("aria-busy", "true");
        button.lastChild.textContent = "保存中…";
      }
    }
    for (const button of $("rows").querySelectorAll(".account-switch")) button.disabled = state.busy || button.dataset.available !== "true";
    for (const select of $("rows").querySelectorAll(".status-select, .carry-sync")) select.disabled = state.busy;
    accountControls();
    for (const button of $("rows").querySelectorAll(".text-button")) button.disabled = state.busy || !state.loaded;
    for (const id of ["close-settings", "cancel-settings"]) $(id).disabled = state.busy;
  }
  function groupOptions(select, configured = []) {
    const value = select.value || "all";
    const options = [new Option("全部分组", "all"), new Option("未分组", "ungrouped")];
    for (const group of model.groups(tableAccounts(), configured, state.groups)) options.push(new Option(`${group.name} (${group.count})`, String(group.id)));
    if (!options.some(o => o.value === value)) options.push(new Option(`${groupName(Number(value))} (0)`, value));
    select.replaceChildren(...options);
    select.value = value;
  }
  function usedRegions() {
    const ids = new Set(tableAccounts().map(a => String(a.id))), count = new Map();
    for (const [id, r] of Object.entries(state.saved?.account_regions || {})) if (ids.has(id)) count.set(r, (count.get(r) || 0) + 1);
    return count;
  }
  function regionOptions() {
    const select = $("region-filter"), count = usedRegions();
    const signature = JSON.stringify([tableAccounts().length, [...count].sort()]);
    if (signature === state.regionSignature) return;
    state.regionSignature = signature;
    let value = select.value;
    const names = [...count.keys()].sort(new Intl.Collator("zh-CN").compare);
    const unset = tableAccounts().length - [...count.values()].reduce((a, b) => a + b, 0);
    select.replaceChildren(new Option("全部地区", "all"), ...names.map(r => new Option(`${r} (${count.get(r)})`, r)), new Option(`未设置地区 (${unset})`, "none"));
    if (![...select.options].some(o => o.value === value)) value = "all";
    select.value = value; filters.region = value;
    // Only show once some account has a region.
    select.hidden = !names.length && value === "all";
  }
  function fingerprintOptions() {
    const select = $("fingerprint-filter");
    if (select) { select.value = "all"; select.hidden = true; }
    filters.fingerprint = "all";
    return;
  }
  function _unusedLegacyFingerprintOptions() {
    const select = $("fingerprint-filter");
    const fpApi = window.monitorFingerprint;
    if (!select || !fpApi) return;
    const fpCfg = fpApi.normalized(state.saved?.fingerprint);
    const list = tableAccounts();
    const hasRules = fpCfg.enabled || Object.keys(fpCfg.accounts || {}).length > 0;
    const counts = { enabled: 0, macos: 0, windows: 0, linux: 0, off: 0, none: 0 };
    const tpls = new Map();
    for (const a of list) {
      const b = fpApi.accountBadge(fpCfg, a.id, a);
      if (!b) { counts.none++; continue; }
      if (b.key === "off") { counts.off++; continue; }
      counts.enabled++;
      if (counts[b.platform] !== undefined) counts[b.platform]++;
      if (b.templateID) tpls.set(b.templateID, { name: b.templateName || b.templateID, count: (tpls.get(b.templateID)?.count || 0) + 1 });
    }
    const signature = JSON.stringify([hasRules, counts, [...tpls.entries()]]);
    if (signature === state.fpFilterSignature) return;
    state.fpFilterSignature = signature;
    let value = select.value || "all";
    const opts = [new Option("全部指纹", "all")];
    if (counts.enabled) opts.push(new Option(`指纹已启用 (${counts.enabled})`, "enabled"));
    if (counts.macos) opts.push(new Option(`macOS (${counts.macos})`, "macos"));
    if (counts.windows) opts.push(new Option(`Windows (${counts.windows})`, "windows"));
    if (counts.linux) opts.push(new Option(`Linux (${counts.linux})`, "linux"));
    for (const [tid, info] of tpls) opts.push(new Option(`模板：${info.name} (${info.count})`, `tpl:${tid}`));
    if (counts.off) opts.push(new Option(`单独关闭 (${counts.off})`, "off"));
    if (counts.none) opts.push(new Option(`未启用 (${counts.none})`, "none"));
    select.replaceChildren(...opts);
    if (![...select.options].some(o => o.value === value)) value = "all";
    select.value = value; filters.fingerprint = value;
    select.hidden = !hasRules && value === "all";
  }
  function setAccountRegion(config, id, original, region) {
    const regions = {...config.account_regions}, current = regions[id] || "";
    if (current !== original && current !== region) throw Error("充值地区已被其他页面修改，请打开账号设置核对。");
    if (region) regions[id] = region; else delete regions[id];
    if (Object.keys(regions).length) config.account_regions = regions; else delete config.account_regions;
  }
  function accountHealthyGroups(config, id) {
    const ids = config?.account_healthy_groups?.[String(id)];
    return Array.isArray(ids) ? ids.filter(v => Number.isSafeInteger(v) && v > 0) : [];
  }
  function setAccountHealthyGroups(config, id, original, nextIDs) {
    const map = {...(config.account_healthy_groups || {})};
    const key = String(id), current = accountHealthyGroups(config, id);
    if (!model.sameIDs(current, original) && !model.sameIDs(current, nextIDs)) {
      throw Error("账号健康分组已被其他页面修改，请打开账号设置核对。");
    }
    const clean = [...new Set(nextIDs || [])].filter(v => Number.isSafeInteger(v) && v > 0).sort((a, b) => a - b);
    if (clean.length) map[key] = clean; else delete map[key];
    if (Object.keys(map).length) config.account_healthy_groups = map; else delete config.account_healthy_groups;
  }
  function setAccountFingerprint(config, id, original, rule) {
    const fpApi = window.monitorFingerprint;
    if (!fpApi) return;
    const fp = fpApi.normalized(config.fingerprint);
    const idKey = String(id);
    const curRule = fpApi.normalizeRule(fp.accounts[idKey] || {});
    const origRule = fpApi.normalizeRule(original || {});
    const nextRule = fpApi.normalizeRule(rule || {});
    if (JSON.stringify(curRule) !== JSON.stringify(origRule) && JSON.stringify(curRule) !== JSON.stringify(nextRule)) {
      throw Error("设备指纹规则已被其他页面修改，请重新打开账号设置核对。");
    }
    const nextAccounts = { ...fp.accounts };
    if (fpApi.isRuleEmpty(nextRule)) delete nextAccounts[idKey];
    else nextAccounts[idKey] = nextRule;
    fp.accounts = nextAccounts;
    fpApi.validate(fp);
    config.fingerprint = fpApi.compactForSave(fp);
  }
  async function saveNewAccountRegion(id, region) {
    return saveNewAccountPostConfig(id, {region});
  }
  async function saveNewAccountPostConfig(id, {region = "", fpRule = null, profileBindToken = ""} = {}) {
    // Merge just the new ID after OAuth. A retry may find a previous write already applied.
    const fpApi = window.monitorFingerprint;
    const idKey = String(id);
    const wantRule = fpRule && fpApi && !fpApi.isRuleEmpty(fpRule) ? fpApi.normalizeRule(fpRule) : null;
    if (profileBindToken) {
      try {
        await bridge.request("account.bind-profile", {account_id:id, profile_bind_token:profileBindToken});
      } catch { /* Profile bind is best-effort; account will still derive a consistent profile for the bound platform. */ }
    }
    let {config} = await bridge.request("config.load");
    const needRegion = region && config.account_regions?.[idKey] !== region;
    const curFP = fpApi ? fpApi.normalizeRule(config.fingerprint?.accounts?.[idKey] || {}) : null;
    const needFP = !!(wantRule && JSON.stringify(curFP) !== JSON.stringify(wantRule));
    if (needRegion || needFP) {
      const next = structuredClone(config);
      if (needRegion) setAccountRegion(next, idKey, "", region);
      if (needFP) setAccountFingerprint(next, idKey, {}, wantRule);
      ({config} = await bridge.request("config.save", {config:next}));
    }
    if (region && config?.account_regions?.[idKey] !== region) throw Error("保存结果中未找到所选地区。");
    if (wantRule) {
      const savedRule = fpApi.normalizeRule(config?.fingerprint?.accounts?.[idKey] || {});
      if (JSON.stringify(savedRule) !== JSON.stringify(wantRule)) throw Error("保存结果中未找到所选设备指纹规则。");
    }
    state.saved = model.toPolicies(model.loadConfig(defaults, config), accounts());
    renderTable();
  }
  function updateDirectory() {
    const signature = JSON.stringify([tableAccounts().map(a => [a.id, a.name, a.group_ids, a.schedulable, a.outside]), state.groups]);
    if (signature === state.directorySignature) return;
    state.directorySignature = signature;
    groupOptions($("group-filter"), state.saved.group_ids);
    if (state.draft) renderScope();
  }
  const deleteDialog = $("delete-account-dialog"), confirmDelete = $("delete-confirm"), cancelDelete = $("delete-cancel");
  let deletion = null;
  function deletionCard(account, config, child) {
    const card = node("section"), id = account.id;
    const names = account.group_ids.map(g => {
      const name = state.groups.find(group => group.id === g)?.name;
      return name ? `${name} (#${g})` : `分组 #${g}`;
    });
    card.append(node("strong", `${child ? "关联影子账号 · " : ""}${account.name} #${id}`),
      node("div", names.length ? "所属分组　" + names.join("、") : "未分组"));
    const policy = config.account_policies?.[id], flags = [];
    if (policy) flags.push(policy === "off" ? "单独停检" : "单独策略「" + (model.policy(config, policy)?.name || policy) + "」");
    if (config.account_regions?.[id]) flags.push("地区 " + config.account_regions[id]);
    if (config.fingerprint?.accounts?.[String(id)] && window.monitorFingerprint?.ruleSummary) {
      flags.push("设备指纹：" + window.monitorFingerprint.ruleSummary(config.fingerprint, config.fingerprint.accounts[String(id)]));
    }
    if (config.renewal_off_ids?.includes(id)) flags.push("取消订阅标记");
    if (config.priority_manual_ids?.includes(id)) flags.push("手动优先级");
    if (flags.length) card.append(node("div", flags.join(" · ")));
    return card;
  }
  async function openDelete(id) {
    if (!bridge.accounts || state.busy) return;
    const panel = deletion = {id};
    $("delete-account-title").textContent = "删除账号";
    $("delete-warning").hidden = false;
    $("delete-error").textContent = "";
    $("delete-scope").textContent = "正在核对账号和关联分组…";
    confirmDelete.disabled = true; confirmDelete.textContent = "确认删除";
    cancelDelete.textContent = "取消";
    if (!deleteDialog.open) deleteDialog.showModal();
    cancelDelete.focus();
    try {
      const [scope, {config}] = await Promise.all([bridge.request("account.delete-preview", {account_id:id}), bridge.request("config.load")]);
      if (deletion !== panel) return;
      const rows = [scope.account, ...scope.children];
      $("delete-scope").replaceChildren(...rows.map(a => deletionCard(a, config, a.id !== id)));
      panel.scope = scope; panel.ids = new Set(rows.map(a => a.id));
      confirmDelete.textContent = rows.length === 1 ? "确认删除" : `删除 ${rows.length} 个账号`;
    } catch (error) {
      if (deletion !== panel) return;
      $("delete-scope").replaceChildren();
      $("delete-error").textContent = "无法核对删除范围。" + error.message;
      confirmDelete.textContent = "重新核对";
    } finally { if (deletion === panel) confirmDelete.disabled = false; }
  }
  function closeDelete() {
    if (state.busy) return;
    deletion = null; deleteDialog.close();
  }
  deleteDialog.addEventListener("cancel", event => { event.preventDefault(); closeDelete(); });
  cancelDelete.addEventListener("click", closeDelete);
  function removeAccountBindings(config, ids) {
    const next = structuredClone(config);
    for (const key of ["account_policies","account_regions","account_healthy_groups","account_questions","account_profiles"]) {
      for (const id of ids) if (next[key]) delete next[key][id];
    }
    if (next.fingerprint?.accounts) {
      for (const id of ids) delete next.fingerprint.accounts[String(id)];
      if (!Object.keys(next.fingerprint.accounts).length) delete next.fingerprint.accounts;
    }
    for (const key of ["priority_manual_ids","renewal_off_ids","account_ids","excluded_account_ids"]) {
      if (next[key]) next[key] = next[key].filter(id => !ids.has(id));
    }
    return next;
  }
  async function clearBindings(ids) {
    let {config} = await bridge.request("config.load");
    const next = removeAccountBindings(config, ids);
    if (JSON.stringify(config) !== JSON.stringify(next)) {
      ({config} = await bridge.request("config.save", {config:next}));
      if (!config || JSON.stringify(config) !== JSON.stringify(removeAccountBindings(config, ids))) throw Error("请核对检测设置。");
    }
    state.saved = model.toPolicies(model.loadConfig(defaults, config), accounts());
  }
  confirmDelete.addEventListener("click", async () => {
    const panel = deletion;
    if (!panel || state.busy) return;
    if (!panel.scope) return openDelete(panel.id);
    state.busy = true; controls(); confirmDelete.disabled = cancelDelete.disabled = true;
    $("delete-error").textContent = "";
    try {
      if (!panel.deleted) {
        confirmDelete.textContent = "正在删除…";
        const result = await bridge.request("account.delete", {account_id:panel.id, scope:panel.scope});
        if (!result?.deleted) throw Error("未确认删除结果，请刷新核对。");
        panel.deleted = true;
        for (const id of panel.ids) {
          deletedIDs.add(id); state.accountOverrides.delete(id);
          delete conc.data[id]; delete conc.stopped[id]; delete plans.directory[id];
        }
        conc.apikeyAccounts = (conc.apikeyAccounts || []).filter(a => !panel.ids.has(a.id));
        updateDirectory(); renderTable();
      }
      confirmDelete.textContent = "正在清理…";
      await clearBindings(panel.ids);
      deletion = null; deleteDialog.close(); renderTable();
      notify(`已从原版删除 ${panel.ids.size} 个账号，并清理对应的单账号设置。`, true);
      await refresh(true);
    } catch (error) {
      if (panel.deleted) {
        $("delete-account-title").textContent = "账号已删除";
        $("delete-warning").hidden = true;
        $("delete-error").textContent = "账号管理面板中的单账号设置未确认清理完成。重试只会清理设置。" + error.message;
        confirmDelete.textContent = "重试清理"; cancelDelete.textContent = "关闭";
      } else {
        panel.scope = null;
        $("delete-error").textContent = error.message;
        confirmDelete.textContent = "重新核对";
      }
      $("delete-error").scrollIntoView?.({block:"nearest"});
    } finally { state.busy = false; controls(); confirmDelete.disabled = cancelDelete.disabled = false; }
  });
  function renewalSwitch(account) {
    const on = model.renewalOn(state.saved, account.id);
    const button = node("button", undefined, "renewal-switch");
    button.type = "button";
    button.dataset.renewalId = account.id;
    button.setAttribute("role", "switch");
    button.setAttribute("aria-checked", String(on));
    button.setAttribute("aria-label", `${account.name || "#" + account.id} 继续订阅（仅手动标记，不影响扣费）`);
    button.title = `点击标记为「${on ? "取消订阅" : "继续订阅"}」，仅记录决定，不影响实际扣费`;
    button.append(node("span"), on ? "继续订阅" : "取消订阅");
    button.addEventListener("click", () => setRenewal(account.id, !on));
    return button;
  }
  async function setRenewal(id, on) {
    if (state.busy || !state.loaded) return;
    state.busy = true;
    state.renewalSaving = id;
    const selector = `[data-renewal-id="${id}"]`;
    const focused = $("rows").querySelector(selector) === document.activeElement;
    controls();
    try {
      // Merge only this mark into the latest raw config, including legacy configurations.
      let {config} = await bridge.request("config.load");
      if (model.renewalOn(config, id) !== on) {
        const off = new Set(config.renewal_off_ids);
        if (on) off.delete(id); else off.add(id);
        const next = {...config, renewal_off_ids:[...off]};
        if (!off.size) delete next.renewal_off_ids;
        ({config} = await bridge.request("config.save", {config:next}));
      }
      if (!config || model.renewalOn(config, id) !== on) throw Error("未确认保存结果，请重新打开页面核对。");
      state.saved = model.toPolicies(model.loadConfig(defaults, config), accounts());
      notify(`#${id} 已标记为「${on ? "继续订阅" : "取消订阅"}」，不影响实际扣费。`, true);
    } catch (error) {
      notify(`#${id} 订阅标记未更新：${error.message}`);
    } finally {
      state.busy = false;
      state.renewalSaving = null;
      renderTable();
      if (focused && document.activeElement === document.body) {
        ($("rows").querySelector(selector) || $("scope-filter")).focus({preventScroll:true});
      }
    }
  }
  // Where an account's strategy comes from, as shown in the table.
  const policySource = {supplier:"通道指定", account:"账号指定", status:"跟随状态", group:"跟随通道", global:"跟随默认"};
  // Group tags: long lists (one group per package sold) fold to the first few.
  // The row is about four lines tall; the status control takes one of them in status mode.
  const groupFold = () => picks() ? 2 : 3;
  // Which control picks an account's state: its kept status (status mode), its
  // channel among the three bound groups (group mode with dispatch on), or none.
  const picks = () => statusMode() ? "status" : state.saved.dispatch?.enabled && ["0","1","2"].every(c => state.saved.naming?.channels?.[c]) ? "group" : "";
  function accountChannel(account) {
    if (statusMode()) return stateNames[account.channel] ? account.channel : "";
    try { return window.monitorNaming.channelCodeForAccount(state.saved.naming || {}, account.group_ids, accountHealthyGroups(state.saved, account.id)); } catch { return ""; }
  }
  function groupTags(account) {
    const channels = new Set(Object.values(state.saved.naming?.channels || {}));
    const healthy = accountHealthyGroups(state.saved, account.id);
    const code = accountChannel(account);
    // Group mode with the channel control: hide default channel main group (already shown in dropdown),
    // unless the account is in normal channel using custom healthy groups (keep custom groups visible).
    const hideMains = picks() === "group" && code && !(code === "0" && healthy.length > 0);
    const shown = hideMains ? (account.group_ids || []).filter(id => !channels.has(id)) : account.group_ids || [];
    const ids = [...shown].sort((a, b) => channels.has(b) - channels.has(a));
    const fold = groupFold(), tags = node("div", undefined, "badge-group"), folds = ids.length > fold + 1, open = state.groupsOpen.has(account.id);
    for (const id of folds && !open ? ids.slice(0, fold) : ids) { const tag = badge(groupName(id), "group-tag"); tag.title = `${groupName(id)} · #${id}`; tags.append(tag); }
    if (!ids.length) tags.append(node("span", shown === account.group_ids || !account.group_ids?.length ? "未分组" : "无携带分组", "meta"));
    if (folds) {
      const more = node("button", open ? "收起" : `另 ${ids.length - fold} 个`, "badge group-more"); more.type = "button";
      more.setAttribute("aria-expanded", String(open));
      more.setAttribute("aria-label", `${account.name}：共 ${ids.length} 个分组，${open ? "收起" : "展开全部"}`);
      more.title = open ? "只显示前几个分组" : ids.slice(fold).map(groupName).join("、");
      more.addEventListener("click", () => { open ? state.groupsOpen.delete(account.id) : state.groupsOpen.add(account.id); renderTable(); });
      tags.append(more);
    }
    if (healthy.length > 0 && picks() === "group" && account.account_type !== "apikey") {
      const names = healthy.map(groupName).join("、");
      const mark = node("div", code === "0" ? "健康组已绑" : `恢复→${names}`, "meta");
      mark.title = `恢复正常时自动回到已绑定的健康分组：${names}`;
      tags.append(mark);
    }
    return tags;
  }
  // Status mode: the account's state, changed here by hand like moving it to another group.
  function statusControl(account) {
    const byGroup = picks() === "group", code = accountChannel(account);
    if (!code && !byGroup) { const wait = node("span", "状态读取中", "meta status-wait"); wait.title = "读到套餐后按名称接管账号状态"; return wait; }
    if (!bridge.manual || account.held) return badge(stateNames[code] || "未归入通道", "status-badge " + (({0:"green", 1:"amber", 2:"red"})[code] || ""));
    const select = node("select", undefined, "status-select"); select.dataset.tone = code; select.disabled = state.busy;
    // Group mode: an account in none of the three channels is placed by choosing one.
    if (!code) { const none = new Option("未归入通道", ""); none.disabled = true; select.append(none); }
    for (const [value, name] of Object.entries(stateNames)) select.append(new Option(name, value));
    select.value = code;
    select.setAttribute("aria-label", `${account.name} 的${byGroup ? "通道" : "状态"}`);
    select.title = byGroup ? (code ? `主分组「${groupName(state.saved.naming.channels[code])}」。` : "") + "选择通道后，分组整套更换为该通道的主分组和携带分组，并按统一命名改名" : "账号状态：改为降智会关闭调度开关并改名，分组不变";
    // The table is redrawn on every poll; keep an open list in place while it is used.
    for (const type of ["focus", "pointerdown", "keydown"]) select.addEventListener(type, () => { state.statusTouch = Date.now(); });
    select.addEventListener("change", () => { const next = select.value; select.blur(); setDispatchStatus(account, next); });
    return select;
  }
  const statusBusy = () => document.activeElement?.classList?.contains("status-select") && Date.now() - (state.statusTouch || 0) < 15000;
  // Status mode: one click turns the plugin's own checks of this account on or off.
  function autoSwitch(account, on) {
    const line = node("div", undefined, "auto-line"), toggle = node("button", undefined, "account-switch small"); toggle.type = "button";
    toggle.setAttribute("role", "switch"); toggle.setAttribute("aria-checked", String(on)); toggle.setAttribute("aria-label", `${account.name} 自动调度`);
    toggle.title = on ? "自动：按策略定时检测，按规则复查和改状态。关闭后只在你手动检测时才测，状态和调度开关都不再自动变化" : "手动：不定时检测、不自动复查、不自动改状态。打开后交给自动调度";
    toggle.dataset.available = "true"; toggle.disabled = state.busy;
    toggle.append(node("span")); toggle.addEventListener("click", () => setDispatchMode(account, on ? "manual" : "auto"));
    line.append(toggle, node("span", "自动调度", "meta"));
    return line;
  }
  function renderTable() {
    closePreview();
    const saved = state.saved;

    const list = tableAccounts();
    const selectedCount = list.filter(a => model.selected(a, saved)).length;
    $("account-count").textContent = list.length;
    $("selected-count").textContent = selectedCount;
    const next = time(state.snapshot.next_run);
    const status = statusMode();
    // Status mode: a manual account is checked only when asked.
    const autoCount=accounts().filter(a=>!a.held && model.policyChoice(saved,a.id,model.owners(a)).scheduled && !(status && a.dispatch?.mode==="manual")).length;
    $("schedule-summary").textContent = `${autoCount} 个账号定时检测`;
    if (next !== "—") $("schedule-summary").append(" · ", countdown(state.snapshot.next_run));
    $("progress").textContent = state.snapshot.running ? `检测中 ${state.snapshot.completed}/${state.snapshot.total}` : (state.snapshot.queued || state.optimisticQueued ? "任务已排队" : "");
    const pill = dispatch.status(state.snapshot);
    $("dispatch-summary").hidden = !pill;
    if (pill) { $("dispatch-summary").textContent = pill.text; $("dispatch-summary").title = pill.title; $("dispatch-summary").dataset.tone = pill.tone; }
    $("refreshed").textContent = "目录更新 " + time(state.snapshot.refreshed_at);
    $("connection").textContent = state.connected ? "已连接" : "未连接";
    $("connection-dot").className = "dot" + (state.connected ? " green" : "");
    regionOptions();
    fingerprintOptions();
    const now = Date.now(), days = model.upgradeDays(saved);
    $("paid-filters").hidden = !bridge.accounts;
    if (bridge.accounts) {
      const expiryDays = model.expiryDays(saved);
      const labels = [
        ["ready", `可升级 ≥ ${days} 天`, filters.upgrade === "ready"],
        ["watch", `观察中 < ${days} 天`, filters.upgrade === "watch"],
        ["expiry", `快到期 ≤ ${expiryDays} 天`, filters.expiring]
      ];
      for (const [key, label, active] of labels) {
        const button = $(key + "-filter");
        button.textContent = label;
        button.setAttribute("aria-pressed", String(active));
        button.disabled = !state.loaded || (!plans.expires && plans.pending);
        button.title = (key === "expiry" ? "付费账号剩余订阅时间，已过期不计" : "付费账号连续正常时长") + "，再次点击取消筛选";
      }
    }
    const filtered = model.filter(list, saved, filters, now);
    const page = model.paginate(model.sortAccounts(filtered, state.sortKey, state.sortDirection), state.page, Number($("page-size").value));
    state.page = page.page;
    const columns = ["账号 / 邮箱 · 订阅标记", "账号 ID", "平台 / 类型", "账号状态", status ? "状态 / 分组" : picks() ? "通道 / 分组" : "分组", "检测策略", "额度（已用）", "智商检测", "最近使用", "操作"];
    $("columns").replaceChildren(...columns.map((name, index) => {
      const th = node("th", undefined, index === 0 ? "name-column" : "");
      const key = index === 0 ? "name" : index === 1 ? "id" : name === "最近使用" ? "last_used_at" : name === "智商检测" ? "streak" : null;
      if (!key) { th.textContent = name; return th; }
      const active = state.sortKey === key;
      th.setAttribute("aria-sort", active ? (state.sortDirection === "asc" ? "ascending" : "descending") : "none");
      const button = node("button", name + (active ? (state.sortDirection === "asc" ? " ↑" : " ↓") : " ↕"), "sort-button");
      button.addEventListener("click", () => { state.sortDirection = active ? (state.sortDirection === "asc" ? "desc" : "asc") : key === "last_used_at" || key === "streak" ? "desc" : "asc"; state.sortKey = key; state.page = 1; renderTable(); });
      if (key === "streak") button.title = "按连续正常时长排序（当前降智或暂无判定的排最后）";
      th.append(button); return th;
    }));
    const fragment = document.createDocumentFragment();
    for (const account of page.rows) {
      const row = node("tr");
      const name = node("td", undefined, "name-column");
      const email = window.monitorNaming.emailOf(account.email, account.name);
      const nameText = node("div", account.name || email, "account-name");
      nameText.title = account.name;
      name.append(nameText);
      if (email && account.name && email !== account.name) {
        name.append(node("div", email, "account-email meta"));
      }
      const isAPIKey = account.account_type === "apikey";
      const marks = node("div", undefined, "account-marks");
      if (!isAPIKey) marks.append(renewalSwitch(account));
      const region = saved.account_regions?.[String(account.id)];
      if (region) { const tag = badge(region, "region-tag"); tag.title = "充值地区：" + region; marks.append(tag); }
      if (marks.childNodes.length) name.append(marks);
      row.append(name, node("td", "#" + account.id, "mono"));
      const platform = node("td");
      const loadItem = loadOf(account.id), dirItem = plans.directory[account.id];
      const authMode = loadItem?.auth_mode || dirItem?.auth_mode || "";
      const hasOA = !isAPIKey && (typeof loadItem?.has_oa_auth === "boolean" ? loadItem.has_oa_auth : typeof dirItem?.has_oa_auth === "boolean" ? dirItem.has_oa_auth : authMode !== "siwc");
      const hasSIWC = !isAPIKey && (typeof loadItem?.has_siwc_auth === "boolean" ? loadItem.has_siwc_auth : typeof dirItem?.has_siwc_auth === "boolean" ? dirItem.has_siwc_auth : authMode === "siwc");
      const siwcElig = hasSIWC ? (loadItem?.siwc_eligibility || dirItem?.siwc_eligibility || "unverified") : "";
      const siwcErr = hasSIWC ? (loadItem?.siwc_eligibility_error || dirItem?.siwc_eligibility_error || "") : "";
      const isSIWC = !isAPIKey && authMode === "siwc";
      platform.append(badge("OpenAI", "green"));
      if (isSIWC) {
        if (siwcElig === "ineligible") {
          const st = badge("SIWC 403无资格", "siwc-ineligible-tag");
          st.title = siwcErr || "SIWC 返回 403 subscription_sharing_user_not_eligible，当前账号无 SIWC 资格";
          platform.append(st);
        } else {
          const st = badge(siwcElig === "unverified" ? "SIWC 待验证" : "SIWC", siwcElig === "unverified" ? "siwc-unverified-tag" : "siwc-tag");
          st.title = hasOA
            ? "双授权：当前由 SIWC 专职打推理与检测请求，已停止 OA 推理；OA 仅用于查看 5h/7d 额度与套餐"
            : "Sign in with ChatGPT (SIWC) 单授权";
          platform.append(st);
        }
        if (hasOA) {
          const ot = badge("OA额度", "oa-quota-tag");
          ot.title = "已绑定 OA 授权：仅用于查询 5h/7d 剩余额度、套餐与到期时间，不打任何推理请求";
          platform.append(ot);
        }
      } else if (hasSIWC) {
        if (siwcElig === "ineligible") {
          const sb = badge("SIWC 403无资格", "siwc-ineligible-tag");
          sb.title = siwcErr || "SIWC 验证返回 403 无资格（当前保持 OA 通道不受影响）";
          platform.append(sb);
        } else if (siwcElig === "verified") {
          const sb = badge("SIWC 已验证", "siwc-verified-tag");
          sb.title = "SIWC 已手动验证可用（当前仍走 OA 通道，可点击右侧「启用」一键开启 SIWC）";
          platform.append(sb);
        } else {
          const sb = badge("SIWC 待验证", "siwc-unverified-tag");
          sb.title = "已绑定 SIWC 授权（尚未验证；当前仍走 OA 通道，点击右侧「验证」立即检测非 403）";
          platform.append(sb);
        }
      }
      if (hasSIWC && bridge.accounts) {
        const inlineBusy = siwcInlineBusy.has(account.id);
        if (siwcElig !== "verified") {
          const vb = node("button", inlineBusy ? "验证中…" : (siwcElig === "ineligible" ? "重验" : "验证SIWC"), "siwc-inline-btn");
          vb.type = "button";
          vb.disabled = inlineBusy || state.busy;
          vb.title = "直接向官方 /v1/responses 验证该账号 SIWC 资格（不切流量、不碰 OA）";
          vb.addEventListener("click", () => verifyAccountSIWCInline(account));
          platform.append(vb);
        } else if (!isSIWC && hasOA) {
          const eb = node("button", inlineBusy ? "开启中…" : "启用SIWC", "siwc-inline-btn siwc-inline-enable");
          eb.type = "button";
          eb.disabled = inlineBusy || state.busy;
          eb.title = "已验证通过：一键开启 SIWC 打全部请求，停止 OA 推理（OA 仅查额度）";
          eb.addEventListener("click", () => enableAccountSIWCInline(account));
          platform.append(eb);
        }
      }
      platform.append(node("div", isAPIKey ? "Key" : isSIWC ? (hasOA ? "SIWC · OA查额" : "OAuth · SIWC") : "OAuth", isAPIKey ? "meta account-type-key" : "meta"));
      if (bridge.accounts || isAPIKey) {
        const tag = badge("", "plan-tag"), line = node("div", undefined, "plan-line");
        tag.dataset.planId = account.id;
        if (isAPIKey) tag.dataset.accountType = "apikey";
        updatePlan(tag); line.append(tag);
        const expiry = !isAPIKey ? model.expiry(account.subscriptionExpiry, now) : null;
        if (expiry) {
          const soon = model.expiring(account, saved, now);
          const due = node("span", expiry.text, "plan-expiry " + (soon ? "amber" : expiry.tone === "red" ? "red" : ""));
          due.title = `订阅到期：${expiry.date} ${new Date(account.subscriptionExpiry).toLocaleTimeString("zh-CN", {hour12:false})}`;
          line.append(due);
          if (soon) {
            const mark = badge("快到期", "amber expiry-mark");
            mark.title = due.title;
            marks.append(mark);
          }
        }
        platform.append(line);
        if (!isAPIKey) {
          const days = model.registeredDays(account.registered_at);
          if (days !== null) { const age = node("div", `注册 ${days} 天`, "meta registered-age"); age.title = `GPT 注册时间（来自账号管理器）：${time(account.registered_at)}`; platform.append(age); }
        }
      }
      // sub2api-z natively handles Codex CLI fingerprints; hide legacy plugin fingerprint badge.
      row.append(platform);
      const cell = node("td");
      if (account.held) {
        const h = account.held;
        const mark = badge(h.code + (h.pending ? h.failed ? " · 停调失败" : " · 停调中" : " · 待处理"), h.pending ? "amber" : "host-stop");
        mark.title = holdDetail(h);
        cell.append(mark, node("div", h.failed ? "自动重试中" : h.source, "meta"));
        if (bridge.accounts && !h.pending && !account.outside) {
          const resume = node("button", "恢复调度", "text-button resume-stop");
          resume.type = "button"; resume.disabled = state.busy;
          resume.title = "处理完成后重新开启该账号的调度和自动检测";
          resume.addEventListener("click", () => setAccountSchedule(account.id, true, true));
          cell.append(resume);
        } else if (account.outside) cell.append(node("div", "请先处理原版异常", "meta"));
      }
      if (bridge.accounts) {
        if (!account.held && account.stop) {
          const {auth401, until} = account.stop;
          const mark = badge(auth401 ? "401 · 已停调" : "原版异常", "host-stop");
          mark.title = stopDetail(account.stop);
          const hint = until ? "暂停至 " + new Date(until).toLocaleTimeString("zh-CN", {hour12:false}) : auth401 ? "需重新授权" : "已停止调度";
          cell.append(mark, node("div", hint, "meta"));
        } else if (!account.held) {
          const known = typeof account.schedule_enabled === "boolean";
          const toggle = node("button", undefined, "account-switch"); toggle.type = "button"; toggle.setAttribute("role","switch");
          toggle.setAttribute("aria-checked", String(account.schedule_enabled === true)); toggle.setAttribute("aria-label", `账号 ${account.name} 参与调度`);
          // Status mode: the switch says whether the account serves customers; the plugin sets it with the status.
          toggle.dataset.available = String(known); toggle.title = !known ? "请打开账号设置读取调度开关" : status ? "原版账号管理的调度开关：决定是否接客。自动账号由自动调度按状态开关，你手动改的会在下次状态变化时被覆盖" : "同步原版账号管理的参与调度开关";
          toggle.append(node("span")); toggle.addEventListener("click", () => setAccountSchedule(account.id, !account.schedule_enabled)); cell.append(toggle);
          cell.append(node("div", known ? (account.schedule_enabled ? (status ? "接客中" : "调度开启") : (status ? "已停调" : "手动暂停")) : "状态待同步", "meta"));
          if (account.schedule_enabled && !account.schedulable) cell.append(node("div", account.pending_schedule ? "可用性同步中" : "暂不可调度", "meta"));
        }
        const load = node("span", undefined, "conc-badge"); load.dataset.concId = String(account.id); paintConcurrency(load);
        const prot = node("div", undefined, "prot-badges"); prot.dataset.protId = String(account.id); paintProtection(prot);
        cell.append(load, prot, priorityCell(account.id));
      } else if (!account.held) cell.append(badge(account.schedulable ? "正常" : "不可调度", account.schedulable ? "green" : ""));
      row.append(cell);
      const groups = node("td");
      if (picks() && !account.outside) groups.append(statusControl(account));
      groups.append(groupTags(account));
      const gap = !account.held && !account.outside && picks() === "group" && bridge.manual ? window.monitorNaming.carryGap(state.saved.naming, account.group_ids, accountHealthyGroups(state.saved, account.id)) : null;
      if (gap) {
        // The account's groups differ from what its channel carries: one click re-applies the set.
        const sync = node("button", "同步携带分组", "badge amber carry-sync"); sync.type = "button"; sync.disabled = state.busy;
        sync.title = [gap.missing.length && "缺少：" + gap.missing.map(groupName).join("、"), gap.extra.length && "多出：" + gap.extra.map(groupName).join("、")].filter(Boolean).join("\n");
        sync.setAttribute("aria-label", `${account.name}：同步${stateNames[gap.code]}通道的携带分组`);
        sync.addEventListener("click", () => setDispatchStatus(account, gap.code));
        groups.append(sync);
      }
      // Status mode has its own controls for manual accounts (see the strategy column).
      const manual = status && account.dispatch?.mode === "manual";
      const move = manual || account.held ? null : dispatch.badge(account.dispatch, status);
      if (move) {
        const interactive = move.next && bridge.manual && !status;
        const tag = interactive ? node("button", move.text, "badge dispatch-tag " + move.tone) : badge(move.text, "dispatch-tag " + move.tone);
        tag.title = interactive ? move.title : move.title.replace(/点击[^。]*。/g, "").trim();
        if (interactive) {
          tag.type = "button"; tag.disabled = state.busy;
          tag.setAttribute("aria-label", `${account.name}：${move.text}，${move.next === "auto" ? "交给自动调度" : "改为手动管理"}`);
          tag.addEventListener("click", () => setDispatchMode(account, move.next));
        }
        groups.append(tag);
        if (account.dispatch.pending_503) groups.append(node("div", "复测 503 · 1/2", "meta dispatch-counts"));
      }
      const counts503 = dispatch.countsSummary(account.dispatch);
 if (counts503) groups.append(node("div",counts503,"meta dispatch-counts"));
 row.append(groups);
      const scope = node("td", undefined, "scope-cell"), choice=model.policyChoice(saved,account.id,model.owners(account));
      scope.append(badge(choice.selected ? choice.policy.name : "未分配", choice.scheduled && !manual && !account.held && !account.outside ? "teal" : ""));
      scope.append(node("div",account.held?"暂停自动检测":account.outside?"暂停检测":manual?"手动 · 不自动检测":!choice.selected?"不自动检测":`${policySource[choice.kind]} · ${choice.scheduled?"定时":"未开定时"}`,"meta"));
      if (!account.held && account.next_run) scope.append(countdown(account.next_run, account.id));
      if (status && account.dispatch && bridge.manual && !account.held) scope.append(autoSwitch(account, !manual));
      row.append(scope);
      if (account.outside) row.append(node("td", "—", "meta"), node("td", "原版停调中", "meta"));
      else if (account.account_type === "apikey") {
        const apiUsage = node("td", undefined, "meta");
        apiUsage.append(node("div", "—"), node("div", "API Key", "meta"));
        apiUsage.title = "OpenAI API Key 账号无 OAuth 5h/7d 额度窗口";
        row.append(apiUsage, intelligenceCell(account, now));
      } else row.append(usage.cell(account), intelligenceCell(account, now));
      const recent = model.lastUsage(account);
      const lastUsed = node("td", undefined, "last-used-cell"), usedTime = node("time", model.recentUsage(recent.at));
      if (recent.at) {
        usedTime.dateTime = recent.at;
        usedTime.title = `最近使用：${time(recent.at)}（${recent.source}）\n业务调用：${model.usedTimestamp(account.last_used_at) === null ? "暂无记录" : time(account.last_used_at)}\n智商检测：${model.usedTimestamp(account.last_probe_use?.at) === null ? "暂无记录" : time(account.last_probe_use.at)}（含请求失败的尝试）`;
      } else usedTime.title = "暂无业务调用或智商检测记录";
      lastUsed.append(usedTime);
      if (bridge.accounts && !account.outside) { const ft = node("div", undefined, "first-token"); ft.dataset.ftId = String(account.id); paintFirstToken(ft); lastUsed.append(ft); }
      row.append(lastUsed);
      const action = node("td"), button = node("button", "设置", "text-button");
      button.setAttribute("aria-label", `设置账号 ${account.name}`);
      button.disabled = !state.loaded || state.busy;
      button.addEventListener("click", () => openAccount(account.id));
      const actions = node("div", undefined, "row-actions");
      if (bridge.manual && !account.outside) for (const [label, mode] of [["连接测试","connection"],["立即检测","intelligence"]]) {
        const testButton = node("button", label, "text-button");
        testButton.addEventListener("click", () => testing.openRun(account.id, mode)); actions.append(testButton);
      }
      if (bridge.manual) {
        const logs = node("button", "日志", "text-button"); logs.setAttribute("aria-label", `${account.name} 上游错误日志`);
        logs.addEventListener("click", () => openLogs(account)); actions.append(logs);
      }
      if (account.id > 0) {
        const lc = node("a", "生命周期", "text-button");
        lc.href = `/admin/account-lifecycle?account_id=${account.id}`;
        lc.target = "_top";
        lc.title = "查看该账号的生命周期档案（产出额度、Token、成功率与降智记录）";
        lc.setAttribute("aria-label", `查看 ${account.name} 的生命周期档案`);
        actions.append(lc);
      }
      actions.append(button);
      if (bridge.accounts) {
        const remove = node("button", "删除", "text-button danger-text");
        remove.setAttribute("aria-label", `删除账号 ${account.name} #${account.id}`);
        remove.addEventListener("click", () => openDelete(account.id));
        actions.append(remove);
      }
      action.append(actions); row.append(action); fragment.append(row);
    }
    $("rows").replaceChildren(fragment);
    updateConcurrency();
    $("empty").hidden = page.rows.length > 0;
    if (!page.rows.length) {
      $("empty").querySelector("h2").textContent = list.length ? "没有符合条件的账号" : (state.loaded ? "暂无可见账号" : "正在读取账号");
      $("empty").querySelector("p").textContent = list.length ? "试试切换分组或清除筛选条件。" : "OpenAI OAuth 账号和所属分组会自动同步读取。";
      if (bridge.accounts && (filters.status === "401" || !list.length) && (conc.error || (!conc.at && conc.pending))) {
        $("empty").querySelector("h2").textContent = conc.error ? "原版账号状态同步失败" : "正在读取原版账号状态";
        $("empty").querySelector("p").textContent = conc.error ? "暂时无法确认停调账号，请点击刷新重试。" : "";
      }
    }
    if ((filters.upgrade || filters.expiring) && plans.error) {
      $("empty").querySelector("h2").textContent = "套餐同步失败";
      $("empty").querySelector("p").textContent = "请点击刷新重试。";
    }
    $("result-count").textContent = `共 ${filtered.length} 个账号` + (filtered.length !== list.length ? ` / 全部 ${list.length} 个` : "");
    $("page-number").textContent = `${page.page} / ${page.pages}`;
    $("previous").disabled = page.page <= 1;
    $("next").disabled = page.page >= page.pages;
    controls();
    state.visibleIDs = page.rows.filter(a => !a.outside).map(a => a.id);
    usage.ensure(page.rows.filter(a => !a.outside && a.account_type !== "apikey").map(a => a.id));
    syncFirstToken(state.visibleIDs);
  }
  // First-token latency averages of the latest 3 / 15 / 150 business requests;
  // same bands as the original usage list (10s / 30s / 60s). 3/15 refresh every
  // 30s from 15 records; 150 refreshes every 5 minutes in a separate request.
  const ft = {data:{}, at:{}, pending:false, long:{}, longAt:{}, longPending:false};
  const secs = ms => ms === null ? "—" : `${(ms / 1000).toFixed(ms < 10000 ? 2 : 1)}s`;
  const ftTone = ms => ms >= 60000 ? "critical" : ms >= 30000 ? "slow" : ms >= 10000 ? "warn" : "good";
  const ftAvg = rows => { const v = rows.map(r => r.first_token_ms).filter(x => x !== null); return v.length ? {ms:Math.round(v.reduce((a, b) => a + b, 0) / v.length), n:v.length} : null; };
  function paintFirstToken(el) {
    const rows = ft.data[el.dataset.ftId], long = ft.long[el.dataset.ftId];
    el.hidden = !rows; if (!rows) return;
    if (!rows.length) { el.replaceChildren("首字 暂无记录"); el.title = "原版使用记录中暂无该账号的请求"; return; }
    const sets = [["3次", rows.slice(0, 3), 3], ["15次", rows, 15]];
    if (long) sets.push(["150次", long, 150]);
    const parts = ["首字"], lines = [];
    for (const [label, list, size] of sets) {
      const avg = ftAvg(list), v = node("span", avg ? secs(avg.ms) : "—", "ft-value" + (avg ? " ft-" + ftTone(avg.ms) : ""));
      parts.push(node("span", label, "ft-label"), v);
      lines.push(`最近 ${size} 次平均首字 ${avg ? secs(avg.ms) + `（${list.length < size ? `仅 ${list.length} 条记录，` : ""}${avg.n} 条有首字）` : "—"}`);
    }
    el.replaceChildren(...parts);
    el.title = lines.join("\n") + (long ? "\n150 次每 5 分钟更新" : ft.longAt[el.dataset.ftId] ? "\n150 次读取失败，5 分钟后重试" : "\n150 次读取中") + "\n颜色同原版：<10s 正常 · 10–30s 偏慢 · 30–60s 缓慢 · ≥60s 严重\n\n最近 3 条（新→旧）：\n" + rows.slice(0, 3).map(r => `${time(r.at)}　首字 ${secs(r.first_token_ms)}　总耗时 ${secs(r.duration_ms)}${r.stream ? "" : "（非流式）"}`).join("\n");
  }
  async function syncFirstToken(ids, force) {
    if (!bridge.accounts || document.hidden) return;
    const now = Date.now();
    const pull = async (limit, at, store, flag, maxAge) => {
      if (ft[flag]) return;
      const need = ids.filter(id => force || !(at[id] > now - maxAge));
      if (!need.length) return;
      ft[flag] = true;
      try {
        const r = await bridge.request("account.firsttoken", limit === 15 ? {account_ids:need.slice(0, 100)} : {account_ids:need.slice(0, 100), limit});
        if (!state.alive) return;
        for (const id of need) { at[id] = now; if (r.records[id]) store[id] = r.records[id]; }
      } catch { /* keep last values */ }
      finally { ft[flag] = false; document.querySelectorAll("[data-ft-id]").forEach(paintFirstToken); }
    };
    await pull(15, ft.at, ft.data, "pending", 30000);
    await pull(150, ft.longAt, ft.long, "longPending", 300000);
  }
  function profileSourceLabel(account) {
    const choice = model.policyChoice(state.saved, account.id, model.owners(account));
    return choice.selected ? choice.policy.name : account.id<0 ? "仅手动" : "未分配";
  }
  const preview = node("aside", undefined, "history-preview");
  preview.id = "history-preview";
  preview.setAttribute("role", "tooltip");
  preview.hidden = true;
  document.body.append(preview);
  let previewAnchor, closePreviewTimer;
  function closePreview() {
    clearTimeout(closePreviewTimer);
    previewAnchor?.removeAttribute("aria-describedby");
    preview.setAttribute("role","tooltip");
    preview.removeAttribute("aria-label");
    previewAnchor = null;
    preview.hidden = true;
  }
  function leavePreview(event) {
    if (event?.pointerType === "touch") return;
    clearTimeout(closePreviewTimer);
    closePreviewTimer = setTimeout(() => {
      if (!preview.contains(document.activeElement) && !preview.matches(":hover")) closePreview();
    }, 240);
  }
  preview.addEventListener("pointerenter", () => clearTimeout(closePreviewTimer));
  preview.addEventListener("focusin", () => clearTimeout(closePreviewTimer));
  preview.addEventListener("focusout", leavePreview);
  preview.addEventListener("pointerleave", leavePreview);
  document.addEventListener("keydown", event => {
    if (event.key === "Escape") {
      if (preview.contains(document.activeElement)) previewAnchor?.focus({preventScroll:true});
      closePreview();
    }
  });
  document.addEventListener("pointerdown", event => {
    if (!preview.contains(event.target) && event.target !== previewAnchor) closePreview();
  });
  function placePreview(bar) {
    const box = bar.getBoundingClientRect(), gap = 6;
    preview.style.left = Math.max(gap, Math.min(box.left, innerWidth-preview.offsetWidth-gap))+"px";
    const top = box.bottom+gap+preview.offsetHeight <= innerHeight ? box.bottom+gap : box.top-gap-preview.offsetHeight;
    preview.style.top = Math.max(gap,top)+"px";
  }
  // Per-model concurrency: an account counts for every model in its whitelist /
  // mapping; accounts without a model restriction count for every model.
  function modelConcurrency(rows) {
    const open = rows.filter(v => !v.models), per = new Map();
    for (const v of rows) for (const m of v.models || []) {
      const e = per.get(m) || {model:m, used:0, max:0, n:0}; e.used += v.current; e.max += v.max; e.n++; per.set(m, e);
    }
    const base = {used:open.reduce((a, v) => a + v.current, 0), max:open.reduce((a, v) => a + v.max, 0), n:open.length};
    const list = [...per.values()].map(e => ({...e, used:e.used + base.used, max:e.max + base.max, n:e.n + base.n}));
    const qs = window.monitorQuotaStats;
    return {list:qs ? qs.sortModels(list, qs.modelOrderOf(state.saved)) : list, open:base};
  }
  function paintModelPreview() {
    const total = $("concurrency-total"), rows = conc.modelRows || [], {list, open} = modelConcurrency(rows);
    const head = node("strong", "各模型剩余并发"), meta = node("small", conc.modelScope || "");
    const parts = [head, meta];
    if (!rows.length) parts.push(node("small", "暂无账号"));
    else if (!list.length) parts.push(node("small", `所有 ${open.n} 个账号都不限模型：剩余 ${open.max - open.used}（${open.used}/${open.max}）`));
    else {
      const table = node("div", undefined, "conc-models");
      for (const e of list.slice(0, 40)) {
        const left = e.max - e.used, value = node("span", String(left), "conc-models-left");
        value.dataset.tone = !e.max ? "" : left <= 0 ? "full" : left / e.max < .2 ? "busy" : "";
        table.append(node("span", e.model, "conc-models-name"), value, node("span", `${e.used}/${e.max} · ${e.n} 个`, "conc-models-meta"));
      }
      parts.push(table);
      if (list.length > 40) parts.push(node("small", `另有 ${list.length - 40} 个模型未列出`));
      parts.push(node("small", open.n ? `含 ${open.n} 个不限模型的账号（${open.used}/${open.max}），计入每个模型。` : "全部账号都设置了模型限制。"));
    }
    parts.push(node("small", "按账号「模型限制」（白名单 + 映射的请求模型）统计；* 结尾为通配。排序在「检测设置 → 批量设置 → 模型排序」调整。"));
    preview.replaceChildren(...parts); preview.hidden = false; placePreview(total);
  }
  {
    const total = $("concurrency-total");
    total.tabIndex = 0; total.setAttribute("aria-label", "并发合计，悬停或点击查看各模型剩余并发");
    const show = () => { clearTimeout(closePreviewTimer); if (previewAnchor === total || !conc.at) return; closePreview(); previewAnchor = total; total.setAttribute("aria-describedby", preview.id); paintModelPreview(); };
    for (const type of ["pointerenter", "focus", "click"]) total.addEventListener(type, show);
    total.addEventListener("pointerleave", leavePreview); total.addEventListener("blur", leavePreview);
  }
  function attachHistory(bars, accountID, test, assessment, history) {
    let records;
    async function show(bar) {
      clearTimeout(closePreviewTimer);
      if(previewAnchor===bar) return;
      closePreview(); previewAnchor=bar;
      bar.setAttribute("aria-describedby",preview.id);
      const index=Number(bar.dataset.index), status=history[index];
      const heading=node("strong",`${test.name} · ${status === "wrong" && !model.isVerdict(test) ? "答错（波动，不判定降智）" : statusNames[status] || "未知"}`);
      const meta=node("small"), content=node("pre", "读取记录中…");
      const diagnostics=node("div");
      preview.replaceChildren(heading,meta,content,diagnostics);
      preview.scrollTop = 0;
      const account = allAccounts().find(a => a.id === accountID);
      const auto = account && model.policyChoice(state.saved, account.id, model.owners(account)).policy?.auto_question_ids?.includes(test.id);
      preview.append(account?.next_run && auto ? countdown(account.next_run, account.id) : node("small", "此题未开定时"));preview.hidden=false;placePreview(bar);
      let record=assessment.details?.[index];
      if(!record && index===history.length-1 && (assessment.last?.answer || assessment.last?.message || assessment.last?.detail || assessment.last?.response_preview))record=assessment.last;
      try {
        if(!record && bridge.manual && assessment.last?.suite) {
          records ??= bridge.request("history.load",{account_id:accountID,suite:assessment.last.suite}).catch(e=>{records=null;throw e;});
          const rows=await records;
          const last=rows.findLastIndex(r=>r.at===assessment.last.at);
          if(last>=0)record=rows[last-(history.length-1-index)];
        }
        if(previewAnchor!==bar)return;
        if(record && record.status===status) {
          meta.textContent=[time(record.at),[record.model,record.reasoning].filter(Boolean).join(" / "),Number.isFinite(record.duration_ms)?`${(record.duration_ms/1000).toFixed(1)} 秒`:null].filter(Boolean).join(" · ");
          content.textContent=[record.message,record.answer].filter(Boolean).join("\n") || "本次没有保存回复。";
          window.monitorTesting.appendDetail(diagnostics, record, true);
          if (diagnostics.childElementCount) {
            preview.setAttribute("role","dialog");
            preview.setAttribute("aria-label",heading.textContent);
          }
          if (["error","limited","timeout"].includes(status) && !record.response_preview && !record.answer) {
            diagnostics.append(node("small", "这条记录没有保存上游返回片段。"));
          }
        } else content.textContent=bridge.manual?"此条历史详情已不可用。":"请在插件独立页面查看该条详情。";
      } catch { if(previewAnchor===bar)content.textContent="读取历史失败，请移开后重试。"; }
      if(previewAnchor===bar)placePreview(bar);
    }
    for(const type of ["pointerover","focusin","click"])bars.addEventListener(type,event=>{
      if(event.target.dataset.index!==undefined)show(event.target);
    });
    bars.addEventListener("pointerleave",leavePreview);bars.addEventListener("focusout",leavePreview);
    bars.addEventListener("keydown",event=>{
      if (previewAnchor === event.target && ["Enter"," "].includes(event.key)) {
        const copy = preview.querySelector("button");
        if (copy) { event.preventDefault(); copy.focus({preventScroll:true}); }
        return;
      }
      let next=event.target;
      do next=event.key==="ArrowLeft"?next.previousElementSibling:event.key==="ArrowRight"?next.nextElementSibling:null; while(next&&next.dataset.index===undefined);
      if(next){event.preventDefault();next.focus();}
    });
  }
  function intelligenceCell(account, now) {
    const cell = node("td", undefined, "result-cell");
    const enabled = model.resultProfiles(state.saved, account).filter(t => t.enabled);
    const v = model.verdict(account, state.saved), passed = v.passed;
    const title = !enabled.length ? "未启用" : v.degraded ? "存在降智" : v.pending === enabled.length ? "待检测" : passed === enabled.length ? "全部正常" : v.wobble && v.judged && v.judgedPassed === v.judged ? "判定正常 · 有波动" : "待完成 / 异常";
    const link = node("button", undefined, "result-link");
    link.append(node("span", title, "verdict " + (v.degraded ? "wrong" : passed === enabled.length && passed ? "pass" : v.wobble ? "wobble" : "pending")));
    link.addEventListener("click", () => testing.showResults(account));
    cell.append(link, node("div", `正常 ${passed}/${enabled.length} 套 · ${profileSourceLabel(account)}`, "meta"), timelineLine(account), streakLine(account, now));
    const runs = model.alignRuns(enabled.map(t => { const a = account.tests?.find(x => x.id === t.id); return a && {...a, history:(a.history || []).slice(-30), times:a.times?.slice(-30)}; }));
    for (const test of enabled) {
      const assessment = account.tests?.find(t => t.id === test.id);
      const history = (assessment?.history || []).slice(-30);
      const line = node("div", undefined, "history-line"), label = node("span", test.name, "history-label");label.title = `${test.name} · ${model.questionMode(test)} · ${model.judgeLabel(test)}`;
      const observe = !model.isVerdict(test);
      const bars = node("div", undefined, "bars history-bars");
      const addBar = index => {
        const safe = Object.hasOwn(statusNames, history[index]) ? history[index] : "pending";
        const bar = node("span", undefined, "bar " + safe + (observe && safe === "wrong" ? " soft" : ""));
        bar.dataset.index=String(index);bar.tabIndex=index===history.length-1?0:-1;
        bar.setAttribute("aria-label",`${test.name} · 最近第 ${history.length-index} 次 · ${observe && safe === "wrong" ? "答错（波动）" : statusNames[safe] || "未知"}`);
        bars.append(bar);
        // Thin divider where the model/reasoning changed between two runs.
        const cur=assessment?.details?.[index], prev=assessment?.details?.[index-1];
        if(cur&&prev&&cur.model&&prev.model&&(cur.model!==prev.model||(cur.reasoning&&prev.reasoning&&cur.reasoning!==prev.reasoning))) {
          const sep=node("span",undefined,"model-sep");sep.title=`此前用 ${[prev.model,prev.reasoning].filter(Boolean).join(" / ")}，之后用 ${[cur.model,cur.reasoning].filter(Boolean).join(" / ")}`;bars.append(sep);
        }
      };
      const qi = enabled.indexOf(test);
      if (runs?.length) {
        // Same column = same check run across all questions; a gap means this question was not run then.
        for (const col of runs) {
          if (col.has(qi)) addBar(col.get(qi));
          else { const g = node("span", undefined, "bar gap"); g.title = "这一轮没有测这道题"; g.setAttribute("aria-hidden", "true"); bars.append(g); }
        }
      } else if (history.length) for (let index = history.length - 1; index >= 0; index--) addBar(index);
      else for (let i = 0; i < 30; i++) { const bar = node("span", undefined, "bar pending"); bar.title = "暂无检测历史"; bars.append(bar); }
      if(history.length)attachHistory(bars,account.id,test,assessment,history);
      bars.setAttribute("role", "group");bars.setAttribute("aria-label", `${test.name}最近 ${history.length} 次检测，正常 ${history.filter(s => s === "pass").length} 次`);
      line.append(label,bars);cell.append(line);
    }
    return cell;
  }
  // Status timeline: oldest → newest so the current state sits at the right end.
  const shortTime = value => value ? new Date(value).toLocaleString("zh-CN", {month:"numeric", day:"numeric", hour:"2-digit", minute:"2-digit", hour12:false}) : "—";
  const from503 = n => `其中 ${n} 轮由复测 503 计入`;
  const pendingText = p => `已连续 ${p.rounds} 轮${p.state === "degraded" ? "判定降智" : "正常"}，满 ${p.need} 轮才记为${p.label}` +
    (p.failures_503 ? `（${from503(p.failures_503)}）` : "");
  function timelineLine(account) {
    const line = node("div", undefined, "history-line timeline-line"), label = node("span", "状态时长", "history-label");
    const t = model.timeline(account.timeline), link = node("button", undefined, "timeline-link");
    link.type = "button"; label.title = "按检测结论统计的正常 / 降智持续时间";
    if (!t.segments.length && !t.pending) link.append(node("span", "暂无判定记录", "timeline-empty"));
    const shown = t.segments.slice(0, t.pending ? 2 : 3).reverse();
    // The oldest shown segment is hidden on narrow tables; the current one always stays.
    const old = shown.length > 1 && shown.length + (t.pending ? 1 : 0) >= 3 ? " timeline-old" : "";
    if (t.count > shown.length || old) link.append(node("span", "…", "timeline-arrow" + (t.count > shown.length ? "" : " timeline-narrow")));
    shown.forEach((s, i) => {
      if (i) link.append(node("span", "→", "timeline-arrow" + (i === 1 ? old : "")));
      link.append(node("span", `${s.label} ${model.duration(s.ms)}`, `timeline-chip ${s.state}${s.current ? " current" : ""}${i === 0 ? old : ""}`));
    });
    if (t.pending) link.append(node("span", `${t.pending.state === "degraded" ? "疑似降智" : "恢复中"} ${t.pending.rounds}/${t.pending.need}`, "timeline-pending"));
    const current = t.segments[0];
    link.title = [current ? `当前${current.label}，已持续 ${model.duration(current.ms, true)}` : "还没有达到切换轮数的判定记录", t.pending && pendingText(t.pending), "点击查看完整时间线"].filter(Boolean).join("\n");
    link.setAttribute("aria-label", `${account.name} 状态时间线：${link.textContent}`);
    link.addEventListener("click", () => openTimeline(account));
    line.append(label, link);
    return line;
  }
  // 「连续正常」: normal time ignoring degraded segments shorter than the threshold.
  const ignoreText = t => t.ignoreHours ? `短于 ${t.ignoreHours} 小时的降智不打断` : "不忽略任何降智";
  function streakSummary(t) {
    const s = t.streak;
    if (!t.segments.length) return {text:"待确认", tone:"pending", title:pendingText(t.pending)};
    if (!s) return {text:"当前降智中", tone:"degraded", title:`当前降智已中断连续正常，${ignoreText(t)}`};
    const extra = s.ignored ? `忽略 ${s.ignored} 次短降智` : "";
    return {text:model.duration(s.ms), extra, tone:"normal",
      title:[`自 ${shortTime(s.since)} 起连续正常 ${model.duration(s.ms, true)}${s.from_start ? "（从开始记录起）" : ""}`,
        s.ignored ? `其中忽略 ${s.ignored} 次短降智，共 ${model.duration(s.ignored_ms, true)}` : "", ignoreText(t)].filter(Boolean).join("\n")};
  }
  function streakLine(account, now) {
    const t = model.timeline(account.timeline, now);
    if (!t.segments.length && !t.pending?.failures_503) return document.createDocumentFragment();
    const line = node("div", undefined, "history-line timeline-line"), label = node("span", "连续正常", "history-label");
    const sum = streakSummary(t), link = node("button", undefined, "timeline-link streak-link");
    link.type = "button"; label.title = "忽略短暂降智后的连续正常时长，" + ignoreText(t);
    link.append(node("span", sum.text + (t.streak?.from_start ? "+" : ""), `timeline-chip current ${sum.tone}`));
    const counted = (t.streak || t.segments[0])?.failures_503 || 0;
    const pending = t.pending?.failures_503 || 0;
    const failures = counted + pending;
    if (failures) {
      link.append(node("span", `503 计 ${failures} 轮降智`, "streak-503"));
      if (t.segments.length) {
        sum.title += `\n${t.streak ? "本段连续正常期间" : "当前降智期间"}，复测 503 共计 ${failures} 轮降智`;
        if (pending) sum.title += `，其中 ${pending} 轮待确认`;
      }
    } else if (sum.extra) link.append(node("span", sum.extra, "streak-extra"));
    link.title = sum.title + "\n点击查看完整时间线";
    link.setAttribute("aria-label", `${account.name} 连续正常：${link.textContent}`);
    link.addEventListener("click", () => openTimeline(account));
    line.append(label, link);
    const upgrade = account.paid && model.upgradeStatus(t, state.saved);
    if (upgrade) {
      const ready = upgrade === "ready";
      const mark = badge(ready ? "可升级" : "观察中", "upgrade-mark " + (ready ? "teal" : "blue"));
      mark.title = `连续正常${ready ? "已满" : "未满"} ${model.upgradeDays(state.saved)} 天，仅统计付费账号`;
      line.append(mark);
    }
    return line;
  }
  // 503 statistics: by user (who triggered, long-term record kept by the plugin)
  // and by account (which account returned 503, live from the official log).
  const stats = {tab:"user", range:"7d", hours:24, request:0, users:null, expanded:new Set()};
  const contextUI=window.monitorContext503?.create({bridge,range:()=>{if(stats.tab==="account")return {from:new Date(Date.now()-stats.hours*3600000).toISOString(),to:new Date().toISOString()};if(stats.range==="live")return {from:new Date(Date.now()-3600000).toISOString(),to:new Date().toISOString()};const r=model.who503Range(stats.range);return {from:r.from,to:r.to};}});
  const accountRanges = [[1,"1小时"],[24,"24小时"],[168,"7天"]];
  const userRanges = [["live","1小时"],["today","今天"],["7d","7天"],["30d","30天"],["month","本月"],["last","上月"],["all","全部"]];
  const intro = {user:"每次上游返回 503 时，是哪个用户、哪个 API Key 的请求。点用户展开看他的 Key、打到的账号和模型。",
    context:"查看已抓取的请求内容；筛选后可导出，点击记录查看摘要和原文。",
    account:"上游返回 503 的记录按账号汇总，包括已换号重试成功的请求。点账号查看它的日志。"};
  const userLabel = u => u.email || (u.user_id === -1 ? "其他用户（合并）" : u.user_id ? `用户 #${u.user_id}` : "未关联用户");
  const accountLabel = (id, fallback) => accounts().find(a => a.id === id)?.name || fallback || "#" + id;
  function statsRow(rank, count, max, overloaded, last) {
    const countBox = node("div", undefined, "stats-count"), bar = node("div", undefined, "stats-bar"), fill = node("span");
    fill.style.width = Math.max(3, Math.round(count / max * 100)) + "%"; bar.append(fill); countBox.append(node("strong", `${count} 次`), bar);
    const side = node("div", undefined, "stats-side"), when = node("time", model.recentUsage(last));
    when.dateTime = last; when.title = "最近一次 " + time(last);
    side.append(node("span", `其他 ${count - (overloaded || 0)} · 过载 ${overloaded || 0}`, overloaded ? "stats-over" : "meta"), when);
    return [node("span", String(rank), "stats-rank"), countBox, side];
  }
  function renderAccountStats(v) {
    const max = v.accounts[0]?.count || 1, list = document.createDocumentFragment(), byID = new Map(accounts().map(a => [a.id, a]));
    v.accounts.forEach((r, i) => {
      const account = byID.get(r.account_id), row = node("button", undefined, "stats-row" + (account ? "" : " outside"));
      const detail=node("div",undefined,"stats-detail");detail.hidden=true;let loaded=false;row.type="button";row.setAttribute("aria-expanded","false");row.addEventListener("click",()=>{detail.hidden=!detail.hidden;row.setAttribute("aria-expanded",String(!detail.hidden));if(!loaded){loaded=true;if(account){const log=node("button","查看账号日志","text-button");log.onclick=()=>{$("stats-dialog").close();openLogs(account)};detail.append(log);}contextUI?.section(detail,{account_id:String(r.account_id)});}});
      row.title="展开账号与请求内容";
      const who = node("div", undefined, "stats-who"), meta = node("div", undefined, "stats-meta");
      who.append(node("strong", account?.name || r.name || (r.account_id ? "账号 #" + r.account_id : "未关联账号")));
      meta.append(node("span", r.account_id ? "#" + r.account_id : "没有账号 ID", "mono"));
      if (account) {
        for (const id of account.group_ids || []) meta.append(badge(groupName(id), "group-tag"));
        const plan = plans.directory[account.id]?.label; if (plan) meta.append(badge(plan, "plan-tag"));
      } else if (r.account_id) meta.append(node("span", "不在当前账号管理列表", "meta"));
      who.append(meta);
      const [rank, count, side] = statsRow(i + 1, r.count, max, r.overloaded, r.last);
      if (r.account_id && i < 60) { const rate = node("span", "请求总数读取中…", "meta stats-rate"); rate.dataset.account = r.account_id; rate.dataset.count = r.count; count.append(rate); }
      row.append(rank, who, count, side); list.append(row,detail);
    });
    if (!v.accounts.length) list.append(node("p", `近${accountRanges.find(r => r[0] === stats.hours)[1]}没有 503 记录。`, "field-hint"));
    $("stats-list").replaceChildren(list);
    const over = v.accounts.reduce((s, r) => s + r.overloaded, 0);
    $("stats-summary").textContent = `共 ${v.counted} 次 · ${v.accounts.length} 个账号` + ` · 其他 ${v.counted - over} 次 · 过载 ${over} 次`;
    $("stats-status").textContent = v.truncated ? `记录较多，只统计了最近 ${v.counted} 条（共 ${v.total} 条）` : "过载按列表错误码或上游消息识别，其余归为其他；统计包含未计入调度的 503。";
    loadAccountRates(v);
  }
  // 503 share = this account's 503 count / all its requests (success + error) in the same window.
  async function loadAccountRates(v) {
    const request = stats.request, cells = [...$("stats-list").querySelectorAll(".stats-rate")];
    if (!cells.length) return;
    try {
      const r = await bridge.request("account.requests", {account_ids:cells.map(c => Number(c.dataset.account)), start:v.start, end:v.end});
      if (request !== stats.request) return;
      for (const c of cells) {
        const total = r.totals?.[c.dataset.account], n = Number(c.dataset.count);
        if (!Number.isSafeInteger(total)) { c.textContent = "请求总数读取失败"; continue; }
        const pct = total ? n / Math.max(total, n) * 100 : 0;
        c.textContent = `请求 ${total} · 503 占 ${pct >= 10 ? Math.round(pct) : pct.toFixed(1)}%`;
        c.classList.toggle("stats-over", pct >= 20);
        c.title = "该账号同时间范围内的全部请求（成功 + 失败，来自原版运维请求明细）";
      }
    } catch (error) { if (request === stats.request) for (const c of cells) c.textContent = "请求总数读取失败"; }
  }
  function detailColumn(title, items, render) {
    const col = node("div", undefined, "stats-detail-col"); col.append(node("h4", title));
    if (!items.length) col.append(node("span", "—", "meta"));
    for (const item of items.slice(0, 20)) { const line = node("div", undefined, "stats-detail-line"); line.append(render(item), node("span", String(item.count), "stats-detail-count")); col.append(line); }
    if (items.length > 20) col.append(node("span", `另有 ${items.length - 20} 项`, "meta"));
    return col;
  }
  function renderUserStats(users, footer, summary) {
    stats.users = users;
    const max = users[0]?.count || 1, list = document.createDocumentFragment();
    users.forEach((u, i) => {
      const key = String(u.user_id), open = stats.expanded.has(key), row = node("button", undefined, "stats-row user-row");
      row.type = "button"; row.setAttribute("aria-expanded", String(open));
      const who = node("div", undefined, "stats-who"), meta = node("div", undefined, "stats-meta");
      who.append(node("strong", userLabel(u)));
      if (u.user_id > 0) meta.append(node("span", "#" + u.user_id, "mono"));
      if (u.trimmed) meta.append(badge("仅次数", "amber"));
      else meta.append(node("span", `${(u.keys || []).length} 个 Key · 打到 ${(u.accounts || []).length} 个账号`, "meta"));
      who.append(meta);
      const [rank, count, side] = statsRow(i + 1, u.count, max, u.overloaded || 0, u.last);
      row.append(rank, who, count, side);
      const detail = node("div", undefined, "stats-detail"); detail.hidden = !open;let contextLoaded=false;const loadContext=()=>{if(!contextLoaded){contextLoaded=true;contextUI?.section(detail,{user_id:String(u.user_id)});}};if(open)queueMicrotask(loadContext);
      row.addEventListener("click", () => { const now = !stats.expanded.has(key); now ? stats.expanded.add(key) : stats.expanded.delete(key); row.setAttribute("aria-expanded", String(now)); detail.hidden = !now;if(now)loadContext(); });
      if (u.trimmed) detail.append(node("p", u.user_id === -1 ? "当天用户太多，次数较少的用户合并在这里，只保留了次数。" : "当天记录过大，这个用户只保留了次数。", "field-hint"));
      else {
        const grid = node("div", undefined, "stats-detail-grid");
        grid.append(detailColumn("API Key", u.keys || [], k => node("span", (k.name || "Key") + ` #${k.id}` + (k.deleted ? "（已删除）" : ""), k.deleted ? "meta" : "")),
          detailColumn("被打到的账号", u.accounts || [], a => {
            const account = accounts().find(x => x.id === a.id), label = accountLabel(a.id, a.name);
            if (!account) return node("span", label, "meta");
            const link = node("button", label, "text-button stats-account-link"); link.type = "button"; link.title = "查看该账号的上游错误日志";
            link.addEventListener("click", () => { $("stats-dialog").close(); openLogs(account); }); return link;
          }),
          detailColumn("模型", u.models || [], m => node("span", m.name)));
        detail.append(grid);
        detail.append(node("p", `最早 ${time(u.first)} · 最近 ${time(u.last)}`, "meta"));
      }
      list.append(row, detail);
    });
    if (!users.length) list.append(node("p", summary.empty, "field-hint"));
    $("stats-list").replaceChildren(list);
    $("stats-summary").textContent = summary.text;
    $("stats-status").textContent = footer;
    $("stats-export").hidden = !users.length;
  }
  function storedFooter(v) {
    const s = v.status || {};
    if (!s.enabled) return "后台长期记录尚未生成数据：系统每 2 分钟自动同步一次上游 503 日志（可先看「1小时」实时数据）。";
    if (s.error) return "后台记录出错：" + s.error;
    if (!s.since) return "后台记录已开启，第一次同步后显示（会先补录原版日志里最近 30 天）。";
    return `后台记录自 ${s.since} 起，保留 400 天 · 上次同步 ${time(s.last_run || "")}` + (s.catchup ? " · 正在补录历史" : "") + (v.more ? ` · 另有 ${v.more} 个用户未列出` : "");
  }
  function renderRanges() {
    const ranges = stats.tab !== "account" ? userRanges : accountRanges, current = stats.tab !== "account" ? stats.range : stats.hours;
    $("stats-range").replaceChildren(...ranges.map(([value, label]) => {
      const b = node("button", label); b.type = "button"; b.setAttribute("aria-pressed", String(value === current));
      b.addEventListener("click", () => { if (stats.tab !== "account") stats.range = value; else stats.hours = value; loadStats(); }); return b;
    }));
    $("stats-by-user").setAttribute("aria-pressed", String(stats.tab === "user"));
    $("stats-by-account").setAttribute("aria-pressed", String(stats.tab === "account"));
    $("stats-by-context").setAttribute("aria-pressed",String(stats.tab==="context"));
    contextUI?.showFilters(stats.tab==="context");
    $("stats-intro").textContent = intro[stats.tab];
  }
  async function loadStats() {
    const request = ++stats.request; contextUI?.invalidate(); renderRanges();
    $("stats-summary").textContent = ""; $("stats-status").textContent = ""; $("stats-export").hidden = true; stats.users = null;
    $("stats-list").replaceChildren(node("p", "正在统计…", "field-hint"));
    try {
      if(stats.tab==="context"){
        const total=await (stats.range==="live"?bridge.request("upstream.stats",{hours:1}):bridge.request("who503.load",model.who503Range(stats.range))).catch(()=>({}));if(request!==stats.request)return;await contextUI?.summary(total.total??total.counted);if(request!==stats.request)return;await contextUI?.list(true);return;
      }
      if (stats.tab === "account") {
        const v = await bridge.request("upstream.stats", {hours:stats.hours}); if (request !== stats.request) return;
        renderAccountStats({...v, accounts:v.accounts || []});contextUI?.summary(v.total??v.counted);
      } else if (stats.range === "live") {
        const v = await bridge.request("upstream.stats", {hours:1}); if (request !== stats.request) return;
        contextUI?.summary(v.total??v.counted);
        const users = v.users || [], over = users.reduce((s, u) => s + u.overloaded, 0);
        stats.period = {from:"近1小时", to:""};
        renderUserStats(users, (v.truncated ? `记录较多，只统计了最近 ${v.counted} 条 · ` : "") + "实时读取原版日志近 1 小时。",
          {text:`共 ${v.counted} 次 · ${users.length} 个用户` + ` · 其他 ${v.counted - over} 次 · 过载 ${over} 次`, empty:"近 1 小时没有 503 记录。"});
      } else {
        const range = model.who503Range(stats.range), v = await bridge.request("who503.load", {from:range.from, to:range.to}); if (request !== stats.request) return;
        contextUI?.summary(v.total??v.counted);
        const users = v.users || [], over = users.reduce((s, u) => s + (u.overloaded || 0), 0);
        stats.period = range;
        renderUserStats(users, storedFooter(v), {text:`${range.from} 至 ${range.to} · 共 ${v.total} 次 · ${users.length + (v.more || 0)} 个用户` + ` · 其他 ${v.total - over} 次 · 过载 ${over} 次`,
          empty:v.status?.enabled ? `${range.label}没有 503 记录。` : "还没有长期记录。"});
      }
    } catch (error) { if (request === stats.request) $("stats-list").replaceChildren(node("p", "读取 503 记录失败：" + error.message, "field-hint danger-text")); }
  }
  function exportStats() {
    if (!stats.users?.length) return;
    const csv = model.who503CSV(stats.users, accountLabel), p = stats.period || {};
    const name = `503-按用户-${p.to ? p.from + "_" + p.to : "近1小时"}.csv`;
    try {
      const url = URL.createObjectURL(new Blob([csv], {type:"text/csv;charset=utf-8"})), a = node("a");
      a.href = url; a.download = name; document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(url), 1000);
      $("stats-status").textContent = `已导出 ${name}`;
    } catch { navigator.clipboard?.writeText(csv).then(() => { $("stats-status").textContent = "浏览器不允许下载，已复制 CSV 内容，可粘贴到表格。"; }, () => {}); }
  }
  $("open-stats").hidden = !bridge.accounts;
  $("open-stats").addEventListener("click", () => { $("stats-dialog").showModal(); loadStats(); });
  $("stats-by-user").addEventListener("click", () => { stats.tab = "user"; loadStats(); });
  $("stats-by-context").addEventListener("click",()=>{stats.tab="context";loadStats();});
  $("stats-by-account").addEventListener("click", () => { stats.tab = "account"; loadStats(); });
  $("stats-reload").addEventListener("click", loadStats);
  $("stats-export").addEventListener("click", exportStats);
  $("close-stats").addEventListener("click", () => { stats.request++; contextUI?.invalidate(); $("stats-dialog").close(); });
  const timelinePanel = {request:0, account:null};
  function renderTimeline(view, partial) {
    const t = model.timeline(view), body = document.createDocumentFragment();
    $("timeline-rule").textContent = model.timelineRule(t.degrade, t.recover, t.ignoreHours);
    for (const event of [...(view?.events || [])].reverse()) {
      const item = node("div", undefined, "timeline-item");
      item.append(node("strong", "503 → 微降智观察"), node("p", `${shortTime(event.at)} · ${event.text}`, "field-hint"));
      body.append(item);
    }
    if (!t.segments.length && !t.pending) {
      body.append(node("p", "还没有判定记录。检测一轮包含判定题的智商检测后开始记录；连接测试和只含观察题的检测不计入。", "field-hint"));
      $("timeline-body").replaceChildren(body); return;
    }
    const current = t.segments[0], stats = node("div", undefined, "timeline-stats");
    const stat = (caption, value, detail, tone = "") => { const box = node("div", undefined, "timeline-stat"); box.append(node("span", caption, "meta"), node("strong", value, tone), node("span", detail, "meta")); return box; };
    const total = t.totals.normal + t.totals.degraded;
    if (current) stats.append(stat("当前", `${current.label} ${model.duration(current.ms, true)}`, `自 ${shortTime(current.start)}`, "timeline-text " + current.state));
    if (current) { const sum = streakSummary(t), s = t.streak;
      stats.append(stat("连续正常", s ? model.duration(s.ms, true) + (s.from_start ? "+" : "") : sum.text,
        s ? [`自 ${shortTime(s.since)}`, sum.extra].filter(Boolean).join(" · ") : ignoreText(t), "timeline-text " + sum.tone)); }
    stats.append(stat(partial ? "最近几段合计" : "累计", `正常 ${model.duration(t.totals.normal)} · 降智 ${model.duration(t.totals.degraded)}`, total ? `降智占 ${Math.round(t.totals.degraded / total * 100)}%` : "—"));
    stats.append(stat("记录", `${t.count} 段 · 切换 ${Math.max(0, t.count - 1)} 次`, `自 ${shortTime(t.since)} 开始记录`));
    body.append(stats);
    if (t.pending) body.append(node("p", "待确认：" + pendingText(t.pending) + "。", "info-box timeline-notice"));
    if (t.pending?.failures_503 || t.segments.some(s => s.failures_503)) {
      body.append(node("p", "复测判定题连续返回 503 时，首轮不计，从第 2 轮起每轮计一次降智。中断后重新计数。", "field-hint timeline-503-rule"));
    }
    if (total) {
      const strip = node("div", undefined, "timeline-strip"); strip.setAttribute("role", "img");
      strip.setAttribute("aria-label", "按时长比例的状态条，从左到右为从早到晚");
      for (const s of [...t.segments].reverse()) {
        const part = node("span", undefined, "timeline-part " + s.state); part.style.flexGrow = String(Math.max(s.ms, total / 200));
        part.title = `${s.label} ${model.duration(s.ms, true)}（${shortTime(s.start)} – ${s.current ? "现在" : shortTime(s.end)}）`; strip.append(part);
      }
      const ends = node("div", undefined, "timeline-strip-ends"); ends.append(node("span", shortTime(t.segments[t.segments.length - 1].start)), node("span", "现在"));
      body.append(strip, ends);
    }
    const list = node("div", undefined, "timeline-list");
    for (const s of t.segments) {
      const item = node("div", undefined, "timeline-item"), head = node("div", undefined, "timeline-item-head");
      head.append(badge(s.label, s.state === "degraded" ? "red" : "green"), node("strong", model.duration(s.ms, true)));
      if (s.current) head.append(badge("当前", "teal"));
      head.append(node("span", `${shortTime(s.start)} – ${s.current ? "现在" : shortTime(s.end)}`, "meta"));
      const notes = [`${s.rounds} 轮${s.label}`];
      if (s.wobble) notes.push(`其中 ${s.wobble} 轮有波动`);
      if (s.blips) notes.push(`${s.blips} 轮${s.state === "normal" ? "判定降智" : "正常"}未达切换轮数`);
      if (s.failures_503) notes.push(from503(s.failures_503));
      notes.push(`最后检测 ${shortTime(s.last)}`);
      item.append(head, node("p", notes.join(" · "), "dispatch-event-text"));
      list.append(item);
    }
    body.append(list);
    if (partial) body.append(node("p", `这里只显示最近 ${t.segments.length} 段；在独立页面打开可查看完整记录。`, "field-hint"));
    if (t.seeded) body.append(node("p", "最早一段由升级前保留的检测记录补建，只能追溯到当时保留的最近几轮。", "field-hint"));
    $("timeline-body").replaceChildren(body);
  }
  async function openTimeline(account) {
    timelinePanel.account = account;
    $("timeline-account").textContent = account.id<0 ? "本站 Key · "+account.name : `${account.name} · #${account.id}`;
    $("timeline-rule").textContent = "";
    $("timeline-dialog").showModal();
    const request = ++timelinePanel.request;
    if (!bridge.manual) { renderTimeline(account.timeline, (account.timeline?.count || 0) > (account.timeline?.segments?.length || 0)); return; }
    $("timeline-body").replaceChildren(node("p", "正在读取…", "field-hint"));
    try { const result = await bridge.request("timeline.load", {account_id:account.id}); if (request === timelinePanel.request) renderTimeline(result.timeline, false); }
    catch (error) { if (request === timelinePanel.request) $("timeline-body").replaceChildren(node("p", "读取状态时间线失败：" + error.message, "field-hint danger-text")); }
  }
  $("close-timeline").addEventListener("click", () => $("timeline-dialog").close());
  $("timeline-settings").addEventListener("click", () => { $("timeline-dialog").close(); openSettings("dispatch"); $("timeline-settings-section")?.scrollIntoView?.({block:"start"}); });
  function accountControls() {
    const panel=state.accountPanel, locked=state.busy||!panel||panel.loading;
    $("naming-grade").disabled=locked||!panel?.editable;
    $("account-name").disabled=locked||!panel?.editable;$("account-schedule").disabled=locked||!panel?.editable||!!panel.account.held?.pending;$("account-dispatch").disabled=locked;
    $("account-groups").inert=locked||!panel?.groupsReady;$("account-group-search").disabled=locked||!panel?.groupsReady;
    $("refresh-account-groups").disabled=locked||!panel?.editable;$("account-policy").disabled=locked;$("account-region").disabled=locked;
    if($("account-healthy-groups"))$("account-healthy-groups").inert=locked||!panel?.groupsReady;
    if($("account-healthy-from-current"))$("account-healthy-from-current").disabled=locked||!panel?.groupsReady;
    if($("account-healthy-clear"))$("account-healthy-clear").disabled=locked||!panel?.healthyGroupIDs?.length;
    for(const b of $("account-region-chips").querySelectorAll("button"))b.disabled=locked;
    $("account-refresh-token").disabled=locked||!panel?.editable;
    for(const id of ["account-reauth","reauth-submit","reauth-copy","reauth-open","reauth-flow-codex","reauth-flow-siwc","account-bind-siwc","account-bind-oa","account-verify-siwc"])$(id).disabled=locked||!panel?.editable;
    const swToggle = $("account-siwc-mode-toggle");
    if (swToggle) {
      const acc = panel?.account;
      const canToggle = !locked && !!panel?.editable && (acc?.auth_mode === "siwc" || acc?.siwc_eligibility === "verified");
      swToggle.disabled = !canToggle;
    }
    $("account-proxy").disabled=locked||!panel?.editable||!panel?.proxiesReady;
    for(const id of ["account-concurrency","account-load-factor","account-priority","account-rate"])$(id).disabled=locked||!panel?.editable||!panel?.sched;
    if($("account-protection-section"))$("account-protection-section").inert=locked||!panel?.editable||!panel?.protection;
    for(const id of ["account-connection","account-iq"])$(id).disabled=locked||!bridge.manual||panel.account.outside;
    for(const id of ["close-account","cancel-account","done-account"])$(id).disabled=state.busy||(id==="done-account"&&locked);
  }
  function accountPolicyHint() {
    const panel=state.accountPanel;if(!panel)return;
    const c=structuredClone(state.saved);if($("account-policy").value)c.account_policies[panel.id]=$("account-policy").value;else delete c.account_policies[panel.id];
    const choice=model.policyChoice(c,panel.id,model.owners(panelAccount(panel)));
    $("account-policy-hint").textContent=!choice.selected?"未分配 · 不自动检测":`${choice.kind==="group"?groupName(choice.id)+" · ":choice.kind==="status"?"状态「"+stateNames[choice.code]+"」 · ":""}${choice.policy?.name||"默认策略"} · ${choice.scheduled?"每 "+choice.policy.interval_minutes+" 分钟":"未开定时"}`;
  }
  // The account as edited in the dialog: draft groups and, in status mode, the chosen status.
  const panelAccount = panel => ({id:panel.id, group_ids:panel.groupIDs, channel:panel.pick === "status" ? $("account-status").value : ""});
  function accountStatusHint() {
    const panel=state.accountPanel;if(!panel?.pick)return;
    const next=$("account-status").value;
    if (panel.pick === "group") {
      const rule=state.saved.naming||{}, carried=rule.carry?.[next]?.length||0, customHealthy=panel.healthyGroupIDs||[];
      $("account-status-hint").textContent=next===panel.status
        ?(next?"账号所在的通道。改通道时分组整套更换；恢复正常时若已绑定健康分组则优先回到健康分组。":"账号不在三个通道里。选择通道后，分组换成该通道的主分组和携带分组。")
        :(next==="0" && customHealthy.length
          ? `保存后移入正常通道：分组恢复为该账号绑定的 ${customHealthy.length} 个健康分组（${customHealthy.map(groupName).join("、")}），移除微降智/降智通道分组，并按统一命名改名。`
          : `保存后移入${stateNames[next]}通道：分组换为主分组「${groupName(rule.channels[next])}」${carried?`和携带的 ${carried} 个分组`:"，不携带其他分组"}，原通道带的分组移除；不属于任何通道的分组保留，并按统一命名改名。`);
      return;
    }
    $("account-status-hint").textContent=next===panel.status
      ?"由内置调度记录，不改分组。自动账号按调度规则自动变化，也可以在这里人工修改。"
      :`保存后改为${stateNames[next]}：${({0:"开启调度开关",1:"按调度规则开关调度（默认关闭）",2:"关闭调度开关"})[next]}，并按统一命名改名；分组不变。`;
  }
  function accountDispatchHint() {
    const panel=state.accountPanel;if(!panel)return;
    const status=statusMode(), view=accounts().find(a=>a.id===panel.id)?.dispatch, move=dispatch.badge(view,status), manual=$("account-dispatch").value==="manual";
    const act=status?"改状态":"换组";
    $("account-dispatch-hint").textContent=!view?(status?"账号状态尚未读取，读到套餐后会自动接管。":"账号需只属于 0、1、2 命名通道中的一个，才会被自动调度。"):
      manual?(status?"不定时检测、不自动复查、不自动改状态和调度开关；你可以随时手动检测和改状态。":"不自动测试、不自动换组；你可以随时手动检测和修改分组。"):
      view.mode==="manual"?"保存后交给自动调度："+(view.phase==="review"?(status?"按规则复查。":"按微降智通道策略复查。"):view.phase==="cooldown"?"视为冷却已满，下一次判定题结果决定去向。":`按规则自动${act}。`):
      move?`当前：${move.text}${move.title?" · "+move.title.split("\n")[0]:""}`:`当前${status?"":"在"}正常${status?"":"通道"}，按规则自动${act}。`;
  }
  async function setDispatchMode(account, mode) {
    if (state.busy || !bridge.manual) return;
    state.busy = true; controls();
    try {
      await bridge.request("dispatch.mode", {account_id:account.id, mode});
      notify(`${account.name}：已${mode === "manual" ? (statusMode() ? "改为手动，不再定时检测、自动复查或改状态" : "改为手动管理，自动调度不会再测试或换组") : "交给自动调度"}。`, true);
      await refresh();
    } catch (error) { notify(error.message); }
    finally { state.busy = false; controls(); }
  }
  // What a change of status did, in plain words; a failed rename is said, not hidden.
  function statusResult(code, result, same = false) {
    const tail = (result.note ? `；${result.note}` : result.name ? `，名称「${result.name}」` : "") + "。";
    if (statusMode()) return `已改为${stateNames[code]}：调度开关${result.serving ? "开启" : "关闭"}` + tail;
    if (!result.changed) return `已在${stateNames[code]}通道，分组无需更改。`;
    if (same) return `已同步${stateNames[code]}通道的携带分组，现有 ${result.group_ids?.length ?? 0} 个分组` + (result.note ? `；${result.note}` : "") + "。";
    return `已移入${stateNames[code]}通道：分组整套更换，现有 ${result.group_ids?.length ?? 0} 个分组` + tail;
  }
  // A change of status rewrites the switch and the name; a pending override from an earlier
  // official write would keep showing the old ones until it expires.
  function statusApplied(id, result) {
    const override = state.accountOverrides.get(id);
    if (override) override.account = {...override.account, name:result.name || override.account.name, schedule_enabled:!!result.serving, ...(result.group_ids ? {group_ids:result.group_ids} : {})};
  }
  async function setDispatchStatus(account, code) {
    if (state.busy || !bridge.manual) { renderTable(); return; }
    state.busy = true; controls();
    const same = picks() === "group" && accountChannel(account) === code;
    try {
      const result = await bridge.request("dispatch.status", {account_id:account.id, status:code});
      statusApplied(account.id, result);
      // Refresh first: a successful refresh clears notices that are not plain successes.
      await refresh();
      notify(`${account.name}：${statusResult(code, result, same)}`, !result.note);
    } catch (error) { notify(`${account.name}：${error.message}`); renderTable(); }
    finally { state.busy = false; controls(); }
  }
  function accountFeedback(message, error = false) {
    $("account-error").hidden = !error || !message;
    $("account-error").textContent = error ? message : "";
    $("account-message").hidden = error || !message;
    $("account-message").textContent = error ? "" : message;
  }
  function paintProtectionPanel(panel) {
    const sec = $("account-protection-section");
    if (!sec) return;
    const p = panel?.protection;
    sec.hidden = !p;
    if (!p) return;
    syncProtPresetButtonLabels();
    const globalOff = !protGlobal.enabled || p.global_enabled === false;
    if ($("account-prot-global-off")) $("account-prot-global-off").hidden = !globalOff;
    const mode = panel.protMode || p.mode || "preset";
    const concVal = Number($("account-concurrency").value) || panel.sched?.concurrency || 1;
    const d = protDefaultsForTier(p.plan_tier);
    const ratio = protGlobal.rpm_soft_ratio_percent || 80;
    const burstAt = protGlobal.burst_concurrency_threshold ?? 20;
    const sessions = Number($("account-prot-sessions").value) || d.max_sessions;
    const idle = Number($("account-prot-idle").value) || d.idle_minutes;
    const rpm = Number($("account-prot-rpm").value) || d.base_rpm;
    const soft = protSoftRpm(rpm, ratio);
    for (const m of ["preset", "manual", "disabled"]) {
      $("account-prot-mode-" + m)?.setAttribute("aria-pressed", String(mode === m));
    }
    $("account-prot-manual").hidden = mode !== "manual";
    const recText = d.concurrency > 0 ? `推荐并发 ${d.concurrency}` : "并发不限";
    const presetUnlimited = !d.max_sessions && !d.base_rpm;
    const summaryText = mode === "disabled"
      ? `套餐 ${protTierName(p.plan_tier)} · ${recText} · 生效模式：已显式关闭（不限活跃会话与 RPM，仅实时观测）`
      : mode === "manual"
        ? `套餐 ${protTierName(p.plan_tier)} · ${recText} · 手动设置：活跃会话 ${sessions}（${idle}m 软隔离）· RPM ${rpm}（${ratio}% 软水线 ${soft}）`
        : (burstAt > 0 && concVal >= burstAt)
          ? `套餐 ${protTierName(p.plan_tier)} · 当前并发 ${concVal} ≥ ${burstAt} · 自动速刷免限（不限活跃会话与 RPM，仅实时观测）`
          : presetUnlimited
            ? `套餐 ${protTierName(p.plan_tier)} · 全局预设：无上限（不限活跃会话与本地 RPM，仅实时观测）`
            : `套餐 ${protTierName(p.plan_tier)} · ${recText} · 全局预设：活跃会话 ${d.max_sessions || "不限"}（${d.idle_minutes}m 软隔离）· RPM ${d.base_rpm || "不限"}${d.base_rpm > 0 ? `（${ratio}% 软水线 ${d.soft_rpm}）` : ""}`;
    $("account-prot-summary").textContent = summaryText;
    $("account-prot-hint").textContent = mode === "disabled"
      ? "保存时写入 0 覆盖套餐自动预设，完全放开活跃会话与本地 RPM（仍实时观测并发、会话与 RPM）。"
      : mode === "manual"
        ? `活跃会话满员与 ${ratio}% 软水线（${soft} RPM）优先分流其他清爽账号，全池满自动平滑溢出不报 503；100% 硬停 ${rpm} RPM 本地切号防超发。随「保存并完成」写入原版账号。`
        : (burstAt > 0 && concVal >= burstAt)
          ? `当前并发 ≥ ${burstAt}，未手动设限时后端自动进入速刷免限模式（仍实时观测）；如需限流，请切换至「手动自定义」或在全局设置中调高/关闭速刷阈值。`
          : presetUnlimited
            ? "当前套餐在全局设置中为无上限（默认 Team / Business 不限流，仅实时观测）；如需限流可在全局保号设置中填写数值，或切至「手动自定义」。"
            : "未显式配置时自动跟随全局套餐预设生效；会话满员优先分流，全池满平滑溢出不报 503，仅 100% RPM 硬停切号。随「保存并完成」写入原版账号。";
  }
  function loadAccountProtection(panel, protection) {
    panel.protection = protection || null;
    if (!protection) { if ($("account-protection-section")) $("account-protection-section").hidden = true; return; }
    const d = protDefaultsForTier(protection.plan_tier);
    const fallbackSess = d.max_sessions > 0 ? d.max_sessions : 3;
    const fallbackRpm = d.base_rpm > 0 ? d.base_rpm : 30;
    panel.protMode = protection.mode || "preset";
    panel.protOriginal = {
      mode: panel.protMode,
      max_sessions: protection.mode === "manual" ? (protection.raw_sessions > 0 ? protection.raw_sessions : (protection.max_sessions || fallbackSess)) : (protection.max_sessions || fallbackSess),
      session_idle_timeout_minutes: protection.raw_idle || protection.session_idle_timeout_minutes || d.idle_minutes,
      base_rpm: protection.mode === "manual" ? (protection.raw_rpm > 0 ? protection.raw_rpm : (protection.base_rpm || fallbackRpm)) : (protection.base_rpm || fallbackRpm)
    };
    $("account-prot-sessions").value = String(panel.protOriginal.max_sessions);
    $("account-prot-idle").value = String(panel.protOriginal.session_idle_timeout_minutes);
    $("account-prot-rpm").value = String(panel.protOriginal.base_rpm);
    paintProtectionPanel(panel);
  }
  function accountProtectionChange(panel) {
    if (!panel?.protection || !panel.protOriginal) return null;
    const mode = panel.protMode || "preset";
    if (mode === "manual") {
      const maxSessions = Number($("account-prot-sessions").value.trim());
      const idle = Number($("account-prot-idle").value.trim());
      const baseRpm = Number($("account-prot-rpm").value.trim());
      if (!Number.isInteger(maxSessions) || maxSessions < 1 || maxSessions > 200) throw Error("最大活跃会话数须为 1–200 的整数。");
      if (!Number.isInteger(idle) || idle < 1 || idle > 120) throw Error("会话空闲窗口须为 1–120 分钟。");
      if (!Number.isInteger(baseRpm) || baseRpm < 1 || baseRpm > 10000) throw Error("严格 RPM 上限须为 1–10000 的整数。");
      if (panel.protOriginal.mode === "manual" && panel.protOriginal.max_sessions === maxSessions && panel.protOriginal.session_idle_timeout_minutes === idle && panel.protOriginal.base_rpm === baseRpm) return null;
      return {mode:"manual", max_sessions:maxSessions, session_idle_timeout_minutes:idle, base_rpm:baseRpm};
    }
    if (panel.protOriginal.mode === mode) return null;
    return {mode};
  }
  // 调度参数 (concurrency, load factor, priority, rate): same fields as the original editor.
  const schedInputs = {concurrency:"account-concurrency", load_factor:"account-load-factor", priority:"account-priority", rate_multiplier:"account-rate"};
  function paintSched(panel) {
    const s = panel.sched; if (!s) return;
    for (const [k, id] of Object.entries(schedInputs)) $(id).value = k === "load_factor" && !s[k] ? "" : String(s[k]);
    $("account-load-factor").placeholder = `跟随并发（${s.concurrency}）`;
    $("account-sched-section").hidden = false;
  }
  function schedChanges(panel) {
    const s = panel.sched; if (!s) return {};
    const read = k => { const v = $(schedInputs[k]).value.trim(); return k === "load_factor" && v === "" ? 0 : v === "" ? NaN : Number(v); };
    const limits = {concurrency:[1,10000,"并发"], load_factor:[0,10000,"负载因子"], priority:[1,100000,"优先级"]}, changes = {};
    for (const k of Object.keys(schedInputs)) {
      const v = read(k);
      if (k === "rate_multiplier") { if (!Number.isFinite(v) || v < 0 || v > 1000) throw Error("费率倍数须为 0–1000。"); if (Math.abs(v - s[k]) > 1e-9) changes[k] = v; continue; }
      const [min, max, label] = limits[k];
      if (!Number.isInteger(v) || v < min || v > max) throw Error(k === "load_factor" ? "负载因子须为 1–10000 的整数，留空跟随并发。" : `${label}须为 ${min}–${max} 的整数。`);
      if (v !== s[k]) changes[k] = v;
    }
    return changes;
  }
  // Status mode: the switch only says whether the account serves customers; checks go on.
  const scheduleDetail = on => statusMode()
    ? (on ? "调度开启，账号接客。自动账号由自动调度按状态开关。" : "调度关闭，账号不接客；检测不受影响。自动账号由自动调度按状态开关。")
    : (on ? "参与调度已开启；限流、过期等限制仍由原版后台决定。" : "已暂停调度和批量检测，仍可单独测试这个账号。");
  function holdDetail(h) {
    const reason = `${time(h.at)} · ${h.source}遇到 HTTP ${h.code}。`;
    if (h.pending) return reason + (h.failed ? "原版未确认停调，已暂停自动检测，正在自动重试，请稍后刷新核对。" : "正在关闭原版调度。");
    return reason + "已停调，等待人工处理。" + (h.code === 401 ? "请检查令牌或重新授权。" : "") + "处理后打开参与调度开关并保存。";
  }
  function stopDetail(stop) {
    if (stop.until) return "原版因 401 临时停调至 " + time(stop.until) + "，到期后以原版状态为准。";
    return stop.auth401 ? "原版因 401 认证失败停止调度，请在下方重新授权。" : "原版账号异常，已停止调度。请在原版账号管理中核对。";
  }
  function applyAccount(account) {
    state.accountOverrides.set(account.id, {account, until:Date.now()+65000});
    if (state.accountPanel?.id === account.id) {
      state.accountPanel.account = {...state.accountPanel.account, ...account};
      $("account-subtitle").textContent = `${account.name} · #${account.id}`;
      $("account-schedule").setAttribute("aria-checked", String(state.accountPanel.schedule));
      const stop = conc.stopped[account.id];
      const held = state.accountPanel.account.held;
      $("account-status-detail").textContent = held ? holdDetail(held) : stop ? stopDetail(stop) : scheduleDetail(account.schedule_enabled);
    }
    updateDirectory(); renderTable();
  }
  async function openAccount(id) {
    if (state.busy) return;
    const account = tableAccounts().find(a => a.id === id);
    if (!account) return;
    const savedHealthy = accountHealthyGroups(state.saved, id);
    const panel = {id, account, name:account.name, policy:state.saved.account_policies?.[id]||"", schedule:account.schedule_enabled===true, loading:true, editable:false, groupsReady:false, groupIDs:[...(account.group_ids || [])], savedGroupIDs:[...(account.group_ids || [])], healthyGroupIDs:[...savedHealthy], savedHealthyGroupIDs:[...savedHealthy], groupOptions:[]};
    state.accountPanel = panel;
    const byStatus = statusMode();
    // Status mode: the plugin renames on every change of status, so "rename with the groups" has no meaning there.
    const isAPIKey = account.account_type === "apikey";
    const followGroups = $("naming-grade").querySelector('option[value="auto"]'); followGroups.hidden = followGroups.disabled = byStatus;
    $("naming-grade").querySelector('option[value="channel"]').text = byStatus ? "立即按当前状态生成" : "立即按所属通道生成";
    $("naming-grade").value = byStatus ? "" : "auto"; $("naming-feedback").textContent = namingIdle();
    $("naming-account-label").hidden = !bridge.accounts || isAPIKey;
    // The state control: status (status mode) or channel (group mode); an account whose status is not read yet has none.
    panel.status = isAPIKey ? "" : accountChannel(account);
    panel.pick = !isAPIKey && !account.held && !account.outside && bridge.manual && (picks() === "group" || picks() === "status" && panel.status) ? picks() : "";
    const outside = $("account-status").querySelector('option[value=""]'); outside.hidden = outside.disabled = !!panel.status;
    $("account-status-title").textContent = panel.pick === "group" ? "通道" : "账号状态"; $("account-status").setAttribute("aria-label", panel.pick === "group" ? "账号通道" : "账号状态");
    $("account-status").value = panel.status; $("account-status-section").hidden = !panel.pick; accountStatusHint();
    for (const [value, text] of Object.entries(byStatus ? {auto:"自动：按规则检测和改状态", manual:"手动：不定时检测、不自动改状态"} : {auto:"自动：按规则测试和换组", manual:"手动：我自己测试和换组"})) $("account-dispatch").querySelector(`option[value="${value}"]`).text = text;
    panel.region=state.saved.account_regions?.[String(id)]||"";$("account-region").value=panel.region;
    $("account-name").value=account.name;policies.options($("account-policy"),state.saved,panel.policy,{follow:true,off:true});accountPolicyHint();
    panel.mode=isAPIKey||account.held?"":account.dispatch?.mode||"";$("account-dispatch").value=panel.mode||"auto";
    $("account-dispatch-section").hidden=!panel.mode||!bridge.manual;accountDispatchHint();
    $("account-group-search").value = ""; renderAccountGroups();
    if ($("account-healthy-section")) {
      $("account-healthy-section").hidden = isAPIKey || byStatus;
      renderAccountHealthyGroups();
    }
    $("account-subtitle").textContent = `${account.name} · #${id}${isAPIKey ? " · API Key" : ""}`;
    $("account-schedule").setAttribute("aria-checked", String(account.schedule_enabled === true));
    $("account-status-detail").textContent = bridge.accounts ? "正在读取后台账号状态…" : "请在独立页面中修改原版账号名称、分组和调度开关。";
    $("account-pause-section").hidden = true;
    $("account-models-section").hidden = true;
    $("account-sched-section").hidden = true;
    if ($("account-protection-section")) $("account-protection-section").hidden = true;
    $("account-token-section").hidden = !bridge.accounts; $("account-token-detail").textContent = "正在读取订阅信息…";
    if ($("account-oauth-head")) $("account-oauth-head").hidden = isAPIKey;
    $("reauth-box").hidden = true; $("reauth-code").value = ""; $("reauth-url").value = "";
    $("account-proxy").replaceChildren(new Option("正在读取代理…","0"));
    accountFeedback(""); accountControls();
    window.monitorQuotaStats?.regionChips($("account-region"), $("account-region-chips"), state.saved);
    if ($("account-fingerprint-section")) $("account-fingerprint-section").hidden = true;
    $("account-dialog").showModal();
    try {
      if (bridge.accounts) {
        const response = await bridge.request("account.load", {account_id:id});
        if (state.accountPanel !== panel) return;
        panel.naming = response.naming;
        panel.name = response.account.name; panel.schedule=response.account.schedule_enabled; panel.editable = true; $("account-name").value = panel.name;
        panel.savedGroupIDs = [...response.account.group_ids]; panel.groupIDs = [...response.account.group_ids];
        panel.proxyID = response.account.proxy_id || 0;
        const ra = response.account;
        // Only when the original account returns valid values; otherwise the section stays hidden.
        panel.sched = Number.isInteger(ra.concurrency) && ra.concurrency >= 1 && Number.isInteger(ra.priority) && Number.isFinite(ra.rate_multiplier)
          ? {concurrency:ra.concurrency, load_factor:ra.load_factor || 0, priority:ra.priority, rate_multiplier:ra.rate_multiplier} : null;
        paintSched(panel);
        loadAccountProtection(panel, response.protection);
        applyAccount(response.account); renderAccountToken(response.subscription);
        panel.pause = response.pause || null; renderAccountPause(panel);
        loadAccountModels(panel, response.models);
        await Promise.all([loadAccountGroups(panel), loadAccountProxies(panel)]);
      }
    } catch (error) { if (state.accountPanel === panel) accountFeedback(error.message, true); }
    finally { if (state.accountPanel === panel) { panel.loading = false; accountControls(); } }
  }
  function renderAccountPause(panel) {
    const p = panel.pause, d = conc.defaults;
    $("account-pause-section").hidden = !p;
    if (!p) return;
    for (const w of ["5h", "7d"]) {
      const input = $("account-pause-" + w), def = Number(d?.[`default_threshold_${w}`]) || 0;
      input.value = p[w].own ? String(Math.round(p[w].own * 100)) : "";
      input.placeholder = p[w].off ? "该窗口已关闭停调" : d ? (def ? `跟随默认 ${Math.round(def * 100)}%` : "跟随默认（未设置）") : "跟随默认";
      input.disabled = p[w].off || state.busy;
    }
  }
  // Model restriction, same storage and rules as the original account editor.
  function loadAccountModels(panel, models) {
    panel.models = models || null;
    const section = $("account-models-section");
    section.hidden = !models || models.shadow;
    if (section.hidden) return;
    panel.modelAllowed = []; panel.modelMaps = [];
    for (const [from, to] of Object.entries(models.mapping)) if (from === to) panel.modelAllowed.push(from); else panel.modelMaps.push({from, to});
    panel.modelMode = panel.modelMaps.length && !panel.modelAllowed.length ? "mapping" : "whitelist";
    $("account-models-disabled").hidden = !models.disabled; $("account-models-body").hidden = models.disabled;
    const picker = window.monitorPlanModels.modelPicker("账号", () => panel.modelAllowed, list => { panel.modelAllowed = list; accountModelsHint(panel); }, "未选择：不限制模型");
    $("account-model-whitelist").replaceChildren(picker.el);
    renderAccountModelRows(panel); accountModelMode(panel);
  }
  function accountModelMode(panel) {
    const w = panel.modelMode === "whitelist";
    $("account-model-whitelist-tab").setAttribute("aria-pressed", String(w)); $("account-model-mapping-tab").setAttribute("aria-pressed", String(!w));
    $("account-model-whitelist").hidden = !w; $("account-model-mapping").hidden = w; accountModelsHint(panel);
  }
  function accountModelsHint(panel) {
    const a = panel.modelAllowed.length, m = panel.modelMaps.filter(x => x.from.trim() && x.to.trim()).length;
    $("account-models-hint").textContent = (!a && !m ? "未限制：支持所有模型。" : `已选 ${a} 个模型${m ? `，${m} 条映射` : ""}；白名单和映射同时生效（与原版一致）。`) + "随「保存并完成」写入原版账号。";
  }
  function renderAccountModelRows(panel) {
    const rows = panel.modelMaps.map((m, i) => {
      const row = node("div", undefined, "model-map-row"), from = node("input"), to = node("input"), del = node("button", "×", "icon-button");
      from.placeholder = "请求模型"; to.placeholder = "实际模型"; from.value = m.from; to.value = m.to;
      from.setAttribute("aria-label", `映射 ${i + 1} 请求模型`); to.setAttribute("aria-label", `映射 ${i + 1} 实际模型`);
      from.addEventListener("input", () => { m.from = from.value; accountModelsHint(panel); }); to.addEventListener("input", () => { m.to = to.value; accountModelsHint(panel); });
      del.type = "button"; del.setAttribute("aria-label", `删除映射 ${i + 1}`); del.addEventListener("click", () => { panel.modelMaps.splice(i, 1); renderAccountModelRows(panel); accountModelsHint(panel); });
      row.append(from, node("span", "→", "meta"), to, del); return row;
    });
    $("account-model-rows").replaceChildren(...rows);
  }
  // The mapping to save, or null when unchanged / not editable. Throws on invalid rows.
  function accountModelChange(panel) {
    const m = panel.models; if (!m || m.shadow || m.disabled) return null;
    const out = {};
    for (const x of panel.modelAllowed) if (!x.includes("*")) out[x] = x;
    for (const x of panel.modelMaps) {
      const from = x.from.trim(), to = x.to.trim();
      if (!from && !to) continue;
      if (!from || !to) throw Error("模型映射的请求模型和实际模型都要填写。");
      if (to.includes("*")) throw Error(`实际模型「${to}」不能含 *。`);
      if (from.includes("*") && !/^[^*]+\*$/.test(from)) throw Error(`请求模型「${from}」的 * 只能放在末尾。`);
      out[from] = to;
    }
    const key = o => JSON.stringify(Object.entries(o).sort());
    return key(out) === key(m.mapping) ? null : out;
  }
  // Changed auto-pause thresholds as shares (0 = follow default), or an error message.
  function accountPauseChanges(panel) {
    if (!panel.pause) return {};
    const out = {};
    for (const w of ["5h", "7d"]) {
      if (panel.pause[w].off) continue;
      const raw = $("account-pause-" + w).value.trim(), v = raw === "" ? 0 : Number(raw);
      if (raw !== "" && (!Number.isInteger(v) || v < 1 || v > 100)) throw Error(`${w} 停调阈值须为 1–100 的整数，或留空跟随默认。`);
      const share = v / 100;
      if (Math.abs(share - panel.pause[w].own) > 0.0005) out[w] = share;
    }
    return out;
  }
  const siwcInlineBusy = new Set();
  async function verifyAccountSIWCInline(account) {
    if (!account?.id || siwcInlineBusy.has(account.id) || state.busy) return;
    siwcInlineBusy.add(account.id);
    renderTable();
    try {
      const r = await bridge.request("account.siwc-verify", {account_id:account.id});
      if (!state.alive) return;
      if (r.account) {
        syncDualAuthCache(account.id, r.account);
        if (state.accountPanel?.id === account.id) {
          state.accountPanel.account = {...state.accountPanel.account, ...r.account};
          renderAccountToken(r.subscription);
        }
      }
      if (r.verified) {
        notify(`#${account.id} ${account.name}：SIWC 验证通过（${r.model ? r.model + " · " : ""}HTTP 200），现可一键启用 SIWC。`, true);
      } else if (r.eligibility === "ineligible") {
        notify(`#${account.id} ${account.name}：SIWC 403 无资格（${r.error || "subscription_sharing_user_not_eligible"}）。`);
      } else {
        notify(`#${account.id} ${account.name}：SIWC 验证未通过（${r.error || ("HTTP " + r.status_code)}）。`);
      }
    } catch (error) {
      if (state.alive) notify(`#${account.id} 验证 SIWC 失败：${error.message}`);
    } finally {
      siwcInlineBusy.delete(account.id);
      if (state.alive) renderTable();
    }
  }
  async function enableAccountSIWCInline(account) {
    if (!account?.id || siwcInlineBusy.has(account.id) || state.busy) return;
    siwcInlineBusy.add(account.id);
    renderTable();
    try {
      const r = await bridge.request("account.siwc-mode", {account_id:account.id, mode:"siwc"});
      if (!state.alive) return;
      if (r.account) {
        syncDualAuthCache(account.id, r.account);
        if (state.accountPanel?.id === account.id) {
          state.accountPanel.account = {...state.accountPanel.account, ...r.account};
          renderAccountToken(r.subscription);
        }
      }
      notify(`#${account.id} ${account.name}：已开启 SIWC 打请求，已停止 OA 推理（OA 仅查额度）。`, true);
    } catch (error) {
      if (state.alive) notify(`#${account.id} 开启 SIWC 失败：${error.message}`);
    } finally {
      siwcInlineBusy.delete(account.id);
      if (state.alive) renderTable();
    }
  }
  function syncDualAuthCache(id, acc) {
    if (!acc) return;
    const patch = {
      auth_mode: acc.auth_mode || "",
      has_oa_auth: !!acc.has_oa_auth,
      has_siwc_auth: !!acc.has_siwc_auth,
      siwc_eligibility: acc.siwc_eligibility || "",
      siwc_eligibility_error: acc.siwc_eligibility_error || "",
      siwc_checked_at: acc.siwc_checked_at || "",
    };
    plans.directory[id] = {...plans.directory[id], ...patch};
    if (conc.data[id]) Object.assign(conc.data[id], patch);
  }
  function renderDualAuthCard(account) {
    const card = $("account-dual-auth");
    if (!card) return;
    if (!account || account.account_type === "apikey") { card.hidden = true; return; }
    card.hidden = false;
    const isSIWC = account.auth_mode === "siwc";
    const hasOA = account.has_oa_auth === true;
    const hasSIWC = account.has_siwc_auth === true || isSIWC;
    const elig = hasSIWC ? (account.siwc_eligibility || "unverified") : "";
    const errText = hasSIWC ? (account.siwc_eligibility_error || "") : "";
    const checkedAt = hasSIWC ? (account.siwc_checked_at || "") : "";

    const oaPill = $("account-oa-pill"), siwcPill = $("account-siwc-pill");
    oaPill.textContent = hasOA ? (isSIWC ? "OA 授权：已绑定（仅查额度）" : "OA 授权：已绑定 · 生效中") : "OA 授权：未绑定";
    oaPill.dataset.state = hasOA ? "oa" : "";
    if (!hasSIWC) {
      siwcPill.textContent = "SIWC 授权：未绑定";
      siwcPill.dataset.state = "";
    } else if (elig === "ineligible") {
      siwcPill.textContent = isSIWC ? "SIWC：403 无资格（请切回 OA）" : "SIWC：403 无资格";
      siwcPill.dataset.state = "siwc-ineligible";
    } else if (elig === "verified") {
      siwcPill.textContent = isSIWC ? "SIWC：已验证 · 打请求中" : "SIWC：已验证可用（未启用）";
      siwcPill.dataset.state = isSIWC ? "siwc-active" : "siwc-verified";
    } else {
      siwcPill.textContent = isSIWC ? "SIWC：待验证 · 打请求中" : "SIWC：已绑定 · 待验证";
      siwcPill.dataset.state = "siwc-unverified";
    }

    const note = $("account-siwc-verify-note");
    if (note) {
      if (!hasSIWC) {
        note.hidden = true;
      } else if (elig === "ineligible") {
        note.hidden = false;
        note.dataset.tone = "red";
        note.textContent = `403 无资格：${errText || "subscription_sharing_user_not_eligible"}${checkedAt ? `（检测于 ${shortTime(checkedAt)}）` : ""}`;
      } else if (elig === "verified") {
        note.hidden = false;
        note.dataset.tone = "green";
        note.textContent = `SIWC 验证通过（可用）${checkedAt ? ` · 检测于 ${shortTime(checkedAt)}` : ""}${errText ? ` · 最近提示：${errText}` : ""}`;
      } else {
        note.hidden = false;
        note.dataset.tone = errText ? "red" : "amber";
        note.textContent = errText
          ? `上次验证未通过：${errText}${checkedAt ? `（${shortTime(checkedAt)}）` : ""}`
          : "已绑定 SIWC 凭据，尚未验证可用性。请先点击下方「验证 SIWC」，确认非 403 后再开启。";
      }
    }

    const swRow = $("account-siwc-switch-row"), sw = $("account-siwc-mode-toggle"), swHint = $("account-siwc-switch-hint");
    swRow.hidden = !(hasOA && hasSIWC);
    sw?.setAttribute("aria-checked", String(isSIWC));
    if (sw) sw.disabled = state.busy || !state.accountPanel?.editable || (!isSIWC && elig !== "verified");
    if (swHint) {
      if (isSIWC) {
        swHint.textContent = "当前全部推理与检测严格走 SIWC，已停止 OA 打任何请求；OA 仅用于查 5h/7d 额度与套餐。";
      } else if (elig === "verified") {
        swHint.textContent = "SIWC 已验证可用，可随时拨动开关启用；启用后停止 OA 打任何请求，OA 仅查额度。";
      } else if (elig === "ineligible") {
        swHint.textContent = "该账号 SIWC 验证返回 403 无资格，已禁止启用（当前保持 OA 正常运行）。";
      } else {
        swHint.textContent = "授权后默认不自动启用：请先点击下方「验证 SIWC」确认可用（非 403），验证通过后再手动开启。";
      }
    }
    const verifyBtn = $("account-verify-siwc");
    if (verifyBtn) {
      verifyBtn.hidden = !hasSIWC;
      verifyBtn.textContent = elig === "verified" ? "重新验证 SIWC" : "验证 SIWC";
    }
    if ($("account-bind-siwc")) $("account-bind-siwc").textContent = hasSIWC ? "重授权 SIWC" : "绑定 SIWC（授权后先验证）";
    if ($("account-bind-oa")) $("account-bind-oa").textContent = hasOA ? "重授权 OA（查额度）" : "绑定 OA（用于查 5h/7d 额度）";
  }
  function renderAccountToken(subscription) {
    const acc = state.accountPanel?.account;
    renderDualAuthCard(acc);
    const modePrefix = acc?.auth_mode === "siwc" ? (acc?.has_oa_auth ? "SIWC打请求 · OA查额 · " : "SIWC · ") : "";
    const label = subscription?.label || "套餐未知", expiry = model.expiry(subscription?.expires_at);
    $("account-token-detail").textContent = `${modePrefix}${label} · ${expiry ? `到期 ${expiry.date}（${expiry.text}）` : "没有订阅到期时间"}。刷新令牌立即生效，同时更新套餐和到期时间。`;
  }
  async function verifyAccountSIWC() {
    const panel = state.accountPanel; if (!panel || state.busy || !panel.editable) return;
    state.busy = true; controls(); accountControls(); accountFeedback("");
    const btn = $("account-verify-siwc"); if (btn) btn.textContent = "正在验证 SIWC…";
    try {
      const r = await bridge.request("account.siwc-verify", {account_id:panel.id});
      if (!state.alive) return;
      if (r.account) {
        panel.account = {...panel.account, ...r.account};
        syncDualAuthCache(panel.id, r.account);
      }
      renderAccountToken(r.subscription);
      renderTable();
      if (r.verified) {
        accountFeedback(`SIWC 验证通过（${r.model ? r.model + " · " : ""}HTTP 200），现在可以手动开启「开启 SIWC 打请求」开关。`);
      } else if (r.eligibility === "ineligible") {
        accountFeedback("SIWC 验证失败（403 无资格）：" + (r.error || "subscription_sharing_user_not_eligible") + "，已标记为 403 无资格。", true);
      } else {
        accountFeedback("SIWC 验证未通过：" + (r.error || ("HTTP " + r.status_code)), true);
      }
    } catch (error) { if (state.accountPanel === panel) accountFeedback("验证 SIWC 失败：" + error.message, true); }
    finally { state.busy = false; controls(); accountControls(); renderDualAuthCard(state.accountPanel?.account); }
  }
  async function toggleAccountSIWCMode() {
    const panel = state.accountPanel; if (!panel || state.busy || !panel.editable) return;
    const nextMode = panel.account?.auth_mode === "siwc" ? "codex" : "siwc";
    if (nextMode === "siwc" && panel.account?.siwc_eligibility !== "verified") {
      accountFeedback(panel.account?.siwc_eligibility === "ineligible"
        ? "该账号 SIWC 验证为 403 无资格，无法启用。"
        : "请先点击「验证 SIWC」确认可用（非 403）后再开启。", true);
      return;
    }
    state.busy = true; controls(); accountControls(); accountFeedback("");
    try {
      const r = await bridge.request("account.siwc-mode", {account_id:panel.id, mode:nextMode});
      if (!state.alive) return;
      if (r.account) {
        panel.account = {...panel.account, ...r.account};
        syncDualAuthCache(panel.id, r.account);
      }
      renderAccountToken(r.subscription);
      renderTable();
      accountFeedback(nextMode === "siwc"
        ? "已开启 SIWC 打请求：已停止 OA 打任何推理与检测请求，OA 仅用于查额度与套餐。"
        : "已切回普通 OA（Codex）通道，SIWC 授权保留为备用。");
    } catch (error) { if (state.accountPanel === panel) accountFeedback("切换通道失败：" + error.message, true); }
    finally { state.busy = false; controls(); accountControls(); }
  }
  async function refreshAccountToken() {
    const panel = state.accountPanel;
    if (!panel || state.busy || !bridge.accounts) return;
    state.busy = true; controls(); accountControls(); accountFeedback(""); $("account-refresh-token").textContent = "正在刷新…";
    try {
      const response = await bridge.request("account.refresh", {account_id:panel.id});
      if (!state.alive) return;
      const entry = plans.directory[panel.id];
      plans.directory[panel.id] = {...entry, ...response.subscription, plan:response.plan ?? entry?.plan};
      renderTable();
      if (state.accountPanel !== panel) return;
      renderAccountToken(response.subscription);
      accountFeedback(response.warning || "令牌已刷新，套餐和到期时间已同步。");
    } catch (error) { if (state.accountPanel === panel) accountFeedback("刷新令牌失败：" + error.message, true); }
    finally { state.busy = false; $("account-refresh-token").textContent = "刷新令牌"; controls(); accountControls(); }
  }
  async function loadAccountProxies(panel) {
    try {
      const {proxies} = await bridge.request("proxy.list");
      if (state.accountPanel !== panel) return;
      const select = $("account-proxy"), opts = [new Option("不使用代理", "0")];
      for (const p of proxies) opts.push(new Option(`${p.name || "代理 #" + p.id}　${p.protocol}://${p.host}:${p.port}${p.status && p.status !== "active" ? "（" + p.status + "）" : ""}`, String(p.id)));
      if (panel.proxyID && !proxies.some(p => p.id === panel.proxyID)) opts.push(new Option(`代理 #${panel.proxyID}（列表中未找到）`, String(panel.proxyID)));
      select.replaceChildren(...opts); select.value = String(panel.proxyID || 0); panel.proxiesReady = true;
      $("account-proxy-hint").textContent = "修改代理随「保存并完成」一起提交；如果换了代理后令牌失效，可再重新授权。";
    } catch (error) { if (state.accountPanel === panel) { $("account-proxy").replaceChildren(new Option("代理列表读取失败", String(panel.proxyID || 0))); $("account-proxy-hint").textContent = "代理列表读取失败：" + error.message; } }
    finally { if (state.accountPanel === panel) accountControls(); }
  }
  function paintReauthFlowUI(flow) {
    const isSIWC = flow === "siwc";
    $("reauth-flow-codex")?.setAttribute("aria-pressed", String(!isSIWC));
    $("reauth-flow-siwc")?.setAttribute("aria-pressed", String(isSIWC));
    if ($("reauth-fp-note")) {
      $("reauth-fp-note").textContent = isSIWC
        ? "Sign in with ChatGPT（SIWC）：走官方动态客户端 OAuth + JWKS 验签（若原账号为 SIWC 会自动复用原 device_id / client_id）。"
        : "使用 sub2api-z 原生 Codex OAuth2 通道换票（自动对齐 Linux Codex CLI 指纹与该账号代理）。";
      $("reauth-fp-note").hidden = false;
    }
    if ($("reauth-instructions")) {
      $("reauth-instructions").textContent = isSIWC
        ? "1. 打开授权链接，用该账号的 ChatGPT 登录并同意；2. 完整复制浏览器地址栏回调地址（需包含 code、state 和 client_id）粘贴到下面；3. 点「完成授权」。授权完成立即生效，不进入「保存并完成」。"
        : "1. 打开授权链接，用该账号的 ChatGPT 登录并同意；2. 浏览器会跳到一个打不开的 127.0.0.1 地址，复制地址栏完整内容粘贴到下面；3. 点「完成授权」。授权完成立即生效，不进入「保存并完成」。";
    }
    if ($("reauth-code")) {
      $("reauth-code").placeholder = isSIWC
        ? "http://localhost:1455/auth/callback?code=…&state=…&client_id=…"
        : "http://127.0.0.1:1455/auth/callback?code=…&state=…";
    }
  }
  async function startReauth(preferredFlow) {
    const panel = state.accountPanel; if (!panel || state.busy || !panel.editable) return;
    if (panel.proxiesReady && Number($("account-proxy").value) !== (panel.proxyID || 0)) { accountFeedback("代理已修改但还没保存。请先「保存并完成」代理，再重新授权（授权链接使用已保存的代理）。", true); return; }
    const flow = preferredFlow === "siwc" || preferredFlow === "codex"
      ? preferredFlow
      : (panel.reauthFlow || (panel.account?.auth_mode === "siwc" ? "siwc" : "codex"));
    panel.reauthFlow = flow;
    paintReauthFlowUI(flow);
    state.busy = true; controls(); accountControls(); accountFeedback("");
    try {
      const r = await bridge.request("account.reauth-url", {account_id:panel.id, flow});
      if (state.accountPanel !== panel) return;
      panel.reauth = r; $("reauth-url").value = r.auth_url; $("reauth-code").value = ""; $("reauth-box").hidden = false; $("reauth-code").focus();
      paintReauthFlowUI(r.flow || flow);
    } catch (error) { if (state.accountPanel === panel) accountFeedback("生成授权链接失败：" + error.message, true); }
    finally { state.busy = false; controls(); accountControls(); }
  }
  async function finishReauth() {
    const panel = state.accountPanel; if (!panel?.reauth || state.busy) return;
    const code = $("reauth-code").value.trim(); if (!code) { accountFeedback("请粘贴授权后的回调地址。", true); return; }
    const flow = panel.reauth.flow || panel.reauthFlow || "codex";
    state.busy = true; controls(); accountControls(); accountFeedback(""); $("reauth-submit").textContent = "正在授权…";
    try {
      const r = await bridge.request("account.reauth", {account_id:panel.id, code, session_id:panel.reauth.session_id, state:panel.reauth.state, flow});
      if (!state.alive) return;
      const entry = plans.directory[panel.id];
      plans.directory[panel.id] = {...entry, ...r.subscription, plan:r.naming?.plan ?? entry?.plan};
      syncDualAuthCache(panel.id, r.account);
      renderTable();
      if (state.accountPanel !== panel) return;
      panel.reauth = null; $("reauth-box").hidden = true; $("reauth-code").value = "";
      if (r.account) panel.account = {...panel.account, ...r.account};
      if (r.naming) panel.naming = r.naming;
      renderAccountToken(r.subscription);
      accountFeedback(flow === "siwc"
        ? (r.account?.has_oa_auth ? "SIWC 凭据已保存（待验证），当前保持 OA 正常运行；请先点击「验证 SIWC」确认非 403 后再手动开启。" : "SIWC 重新授权成功（待验证），请点击「验证 SIWC」确认可用性。")
        : (r.account?.auth_mode === "siwc" ? "OA 授权绑定成功（仅用于查 5h/7d 额度与套餐，当前仍由 SIWC 打请求）。" : "重新授权成功，新令牌已生效。"));
      await refresh(true);
      if (state.accountPanel === panel && r.account?.status === "active") {
        $("account-status-detail").textContent = "授权已更新，实际调度状态以原版账号管理为准。";
      }
    } catch (error) { if (state.accountPanel === panel) accountFeedback("重新授权失败：" + error.message, true); }
    finally { state.busy = false; $("reauth-submit").textContent = "完成授权"; controls(); accountControls(); }
  }
  function closeAccount() {
    const panel = state.accountPanel;
    if (!panel || state.busy) return;
    window.monitorFingerprint?.invalidateAccount();
    state.accountPanel = null; $("account-dialog").close();
  }
  async function confirmResume(id) {
    try {
      await bridge.request("dispatch.confirm", {account_id:id});
      await refresh();
    } catch {
      throw Error("原版调度开关已开启，内置调度尚未确认恢复，请稍后刷新核对。");
    }
  }
  async function setAccountSchedule(id, enabled, resume = false) {
    if (state.busy || !bridge.accounts) return;
    state.busy = true; controls(); accountFeedback("");
    try {
      const response = await bridge.request("account.schedule", {account_id:id, enabled});
      if (!state.alive) return;
      applyAccount(response.account);
      if (resume) await confirmResume(id);
      const message = `已${response.account.schedule_enabled ? "开启" : "关闭"}该账号参与调度，已同步到账号管理。`;
      if (state.accountPanel?.id === id) accountFeedback(message); else notify(message, true);
    } catch (error) { if (state.accountPanel?.id === id) accountFeedback(error.message,true); else notify(error.message); }
    finally { state.busy = false; controls(); }
  }
  function renderAccountGroups() {
    const panel = state.accountPanel;
    if (!panel) return;
    const selected = new Set(panel.groupIDs), known = new Map(panel.groupOptions.map(g => [g.id,g]));
    for (const id of panel.groupIDs) if (!known.has(id)) known.set(id,{id,name:groupName(id)});
    const query = $("account-group-search").value.trim().toLowerCase();
    const fragment = document.createDocumentFragment();
    for (const group of [...known.values()].sort((a,b)=>a.id-b.id)) {
      if (!`${group.name} ${group.id}`.toLowerCase().includes(query)) continue;
      const label = node("label", undefined, "check account-group-option"), check = node("input");
      check.type = "checkbox"; check.checked = selected.has(group.id); check.value = String(group.id);
      check.setAttribute("aria-label", `账号分组：${group.name}`);
      check.addEventListener("change", () => {
        const ids = new Set(panel.groupIDs); check.checked ? ids.add(group.id) : ids.delete(group.id);
        panel.groupIDs = [...ids].sort((a,b)=>a-b); updateAccountGroupSummary();accountPolicyHint();
        if ($("naming-grade").value) previewAccountName();
      });
      label.append(check,node("span",group.name),node("small",`#${group.id}`,"muted"));fragment.append(label);
    }
    if (!fragment.childNodes.length) fragment.append(node("p",panel.groupsReady ? "没有匹配的分组。" : "正在读取分组列表…", "field-hint"));
    $("account-groups").replaceChildren(fragment); updateAccountGroupSummary();accountPolicyHint();
  }
  function updateAccountGroupSummary() {
    const panel = state.accountPanel; if (!panel) return;
    $("account-groups-summary").textContent = `已选 ${panel.groupIDs.length} 个分组${model.sameIDs(panel.groupIDs,panel.savedGroupIDs) ? "" : " · 未保存"}`;
  }
  function forbiddenHealthyGroupIDs() {
    const ch = state.saved.naming?.channels || {};
    return new Set([ch["1"], ch["2"]].filter(v => Number.isSafeInteger(v) && v > 0));
  }
  function renderAccountHealthyGroups() {
    const panel = state.accountPanel, box = $("account-healthy-groups");
    if (!panel || !box) return;
    const forbidden = forbiddenHealthyGroupIDs();
    const selected = new Set(panel.healthyGroupIDs || []);
    const known = new Map(panel.groupOptions.map(g => [g.id, g]));
    for (const id of [...panel.groupIDs, ...(panel.healthyGroupIDs || [])]) {
      if (!known.has(id)) known.set(id, {id, name:groupName(id)});
    }
    const fragment = document.createDocumentFragment();
    for (const group of [...known.values()].sort((a, b) => a.id - b.id)) {
      if (forbidden.has(group.id)) continue;
      const label = node("label", undefined, "check account-group-option"), check = node("input");
      check.type = "checkbox"; check.checked = selected.has(group.id); check.value = String(group.id);
      check.setAttribute("aria-label", `健康分组：${group.name}`);
      check.addEventListener("change", () => {
        const ids = new Set(panel.healthyGroupIDs || []);
        check.checked ? ids.add(group.id) : ids.delete(group.id);
        panel.healthyGroupIDs = [...ids].sort((a, b) => a - b);
        updateAccountHealthySummary();
        accountStatusHint();
        accountControls();
      });
      label.append(check, node("span", group.name), node("small", `#${group.id}`, "muted"));
      fragment.append(label);
    }
    if (!fragment.childNodes.length) fragment.append(node("p", panel.groupsReady ? "没有可选的健康分组。" : "正在读取分组列表…", "field-hint"));
    box.replaceChildren(fragment);
    updateAccountHealthySummary();
  }
  function updateAccountHealthySummary() {
    const panel = state.accountPanel, el = $("account-healthy-summary");
    if (!panel || !el) return;
    const ids = panel.healthyGroupIDs || [];
    const dirty = !model.sameIDs(ids, panel.savedHealthyGroupIDs || []);
    if (ids.length) {
      el.textContent = `当前：恢复正常时自动回到 ${ids.map(groupName).join("、")}（共 ${ids.length} 个）${dirty ? " · 未保存" : ""}`;
      return;
    }
    const rule = state.saved.naming || {};
    const defIDs = [rule.channels?.["0"], ...(rule.carry?.["0"] || [])].filter(v => Number.isSafeInteger(v) && v > 0);
    el.textContent = `当前：跟随默认正常通道${defIDs.length ? `（${defIDs.map(groupName).join("、")}）` : "（未设置）"}${dirty ? " · 未保存" : ""}`;
  }
  async function loadAccountGroups(panel) {
    try {
      const result = await bridge.request("account.group-options",{account_id:panel.id});
      if (state.accountPanel !== panel || !state.alive) return;
      panel.groupOptions = result.groups; panel.groupsReady = true;
      state.groups = result.groups; updateDirectory(); renderAccountGroups(); renderAccountHealthyGroups();
    } catch (error) { if (state.accountPanel === panel) accountFeedback("分组列表读取失败："+error.message,true); }
  }
  async function refreshAccountGroups() {
    const panel = state.accountPanel; if (!panel || state.busy || !panel.editable) return;
    panel.loading = true; accountControls(); accountFeedback("");
    try { await loadAccountGroups(panel); } finally { panel.loading = false; accountControls(); }
  }
  async function saveAccount() {
    const panel=state.accountPanel;if(!panel||state.busy||panel.loading)return;
    const name=$("account-name").value.trim(), chosen=$("account-policy").value, mode=panel.mode?$("account-dispatch").value:"", nextStatus=$("account-status").value;
    let statusPartial=false;
    if(panel.editable && (!name||name.length>200)){accountFeedback("请输入 1–200 个字符的账号名称。",true);return;}
    const region=$("account-region").value.trim();
    if(region && !window.monitorQuotaStats.validRegion(region)){accountFeedback("充值地区最多 20 个字符，不能包含制表符或换行。",true);return;}
    state.busy=true;controls();accountFeedback("");let officialSaved=false;
    try {
      const raw=await bridge.request("config.load");let next=model.toPolicies(model.loadConfig(defaults,raw.config),accounts());
      if (panel.namingApplied) {
        const rule = next.naming || window.monitorNaming.newRule();
        const preview = window.monitorNaming.generate(rule,window.monitorNaming.channelOf({...next,naming:rule},panelAccount(panel)),panel.naming,panel.name);
        if (preview !== name) throw Error("命名规则已变化，请重新打开账号设置。");
      }
      const latestChoice=next.account_policies[panel.id]||"";
      if(latestChoice!==panel.policy && latestChoice!==chosen)throw Error("该账号策略已被其他页面修改，请关闭后重新打开。" );
      if(chosen && chosen!=="off" && !model.policy(next,chosen))throw Error("所选策略已删除，请重新打开设置。");
      if(chosen)next.account_policies[panel.id]=chosen;else delete next.account_policies[panel.id];
      policies.validate(next);testing.validateBank(next);
      const pauseChanges=panel.editable?accountPauseChanges(panel):{};
      const protChange=panel.editable?accountProtectionChange(panel):null;
      const sched=panel.editable?schedChanges(panel):{};
      const modelChange=panel.editable?accountModelChange(panel):null;
      if(panel.editable) {
        const changes={};if(name!==panel.name)changes.name=name;if(panel.groupsReady&&!model.sameIDs(panel.groupIDs,panel.savedGroupIDs))changes.group_ids=[...panel.groupIDs];
        const proxy=Number($("account-proxy").value);if(panel.proxiesReady&&proxy!==(panel.proxyID||0))changes.proxy_id=proxy;Object.assign(changes,sched);
        if(Object.keys(changes).length){
          const response=await bridge.request("account.update",{account_id:panel.id,changes,naming:panel.namingApplied ? {...panel.naming,group_ids:panel.savedGroupIDs} : undefined,original:{name:panel.name,group_ids:[...panel.savedGroupIDs],proxy_id:panel.proxyID||0,...(panel.sched||{})}});panel.proxyID=response.account.proxy_id||0;
          if(panel.sched&&Number.isInteger(response.account.concurrency)){panel.sched={concurrency:response.account.concurrency,load_factor:response.account.load_factor||0,priority:response.account.priority,rate_multiplier:response.account.rate_multiplier};paintSched(panel);}
          officialSaved=true;panel.namingApplied=false;delete panel.beforeNaming;panel.name=response.account.name;panel.savedGroupIDs=[...response.account.group_ids];panel.groupIDs=[...response.account.group_ids];$("account-name").value=panel.name;applyAccount(response.account);renderAccountGroups();
        }
        if(panel.schedule!==panel.account.schedule_enabled){
          const response=await bridge.request("account.schedule",{account_id:panel.id,enabled:panel.schedule,original_enabled:panel.account.schedule_enabled});officialSaved=true;applyAccount(response.account);
          if(panel.account.held && panel.schedule) await confirmResume(panel.id);
        }
      }
      if(Object.keys(pauseChanges).length){
        const original=Object.fromEntries(Object.keys(pauseChanges).map(w=>[w,panel.pause[w].own]));
        const r=await bridge.request("account.pause",{account_id:panel.id,thresholds:pauseChanges,original});officialSaved=true;panel.pause=r.pause;
        if(conc.data[panel.id])conc.data[panel.id].pause=r.pause;
      }
      if(protChange){
        const r=await bridge.request("account.protection",{account_id:panel.id,...protChange});officialSaved=true;
        loadAccountProtection(panel,r.protection);
        if(conc.data[panel.id])conc.data[panel.id].protection=r.protection;
      }
      if(modelChange){
        const r=await bridge.request("account.model-mapping",{account_id:panel.id,mapping:modelChange,original:panel.models.mapping});officialSaved=true;panel.models=r.models;
      }
      if(mode&&mode!==panel.mode){await bridge.request("dispatch.mode",{account_id:panel.id,mode});officialSaved=true;panel.mode=mode;}
      // Last: the status sets the switch and the name, so it wins over the fields above.
      let statusNote="";
      if(panel.pick&&nextStatus&&nextStatus!==panel.status){const r=await bridge.request("dispatch.status",{account_id:panel.id,status:nextStatus});officialSaved=true;panel.status=nextStatus;statusApplied(panel.id,r);statusNote=statusResult(nextStatus,r);statusPartial=!!r.note;}
      const fpApi = window.monitorFingerprint;
      const fpChanged = !!(fpApi && panel.fpRule && JSON.stringify(fpApi.normalizeRule(panel.fpRule)) !== JSON.stringify(fpApi.normalizeRule(panel.fpRuleOriginal || {})));
      const healthyChanged = !model.sameIDs(panel.healthyGroupIDs || [], panel.savedHealthyGroupIDs || []);
      if(chosen!==panel.policy||region!==panel.region||fpChanged||healthyChanged){
        // Re-read after official account writes / possible TOTP and only merge this account's policy, region, healthy groups and fingerprint rule.
        const latest=await bridge.request("config.load");next=model.toPolicies(model.loadConfig(defaults,latest.config),accounts());
        const current=next.account_policies[panel.id]||"";
        if(current!==panel.policy && current!==chosen)throw Error("账号策略已被其他页面修改，请重新打开核对。");
        setAccountRegion(next, panel.id, panel.region, region);
        if(healthyChanged)setAccountHealthyGroups(next, panel.id, panel.savedHealthyGroupIDs || [], panel.healthyGroupIDs || []);
        if(fpChanged)setAccountFingerprint(next, panel.id, panel.fpRuleOriginal, panel.fpRule);
        if(chosen)next.account_policies[panel.id]=chosen;else delete next.account_policies[panel.id];policies.validate(next);
        const response=await bridge.request("config.save",{config:next});state.saved=model.toPolicies(model.loadConfig(defaults,response.config),accounts());panel.policy=chosen;panel.region=region;if(healthyChanged)panel.savedHealthyGroupIDs=[...(panel.healthyGroupIDs||[])];if(fpChanged)panel.fpRuleOriginal=fpApi.normalizeRule(panel.fpRule);
      } else state.saved=next;
      window.monitorFingerprint?.invalidateAccount();
      state.accountPanel=null;$("account-dialog").close();renderTable();notify("账号设置已保存。"+statusNote,!statusPartial);await refresh();if(statusPartial)notify("账号设置已保存。"+statusNote);
    } catch(error){accountFeedback((officialSaved?"账号资料已保存；后续设置未全部完成，可重试。":"")+error.message,true);}
    finally{state.busy=false;controls();}
  }
  function activateTab(name, focus = false) {
    state.tab = name;
    if(name === "scope" && state.draft)renderScope();
    // The naming tab shows group bindings only in group mode, which the dispatch tab may just have changed.
    if(name === "naming" && state.draft)window.monitorNaming.editor($("naming-rule"),state.draft,draftChanged,state.groups);
    if(name === "policies" && state.draft)renderPolicies();
    if(name === "dispatch" && state.draft)renderDispatch();
    if(name === "tests" && state.draft)renderTests();
    for (const tab of document.querySelectorAll("[data-tab]")) {
      const active = tab.dataset.tab === name;
      tab.setAttribute("aria-selected", String(active)); tab.tabIndex = active ? 0 : -1;
      $("panel-" + tab.dataset.tab).hidden = !active;
      if (active && focus) tab.focus();
    }
    $("settings").querySelector(".dialog-scroll").scrollTop = 0;
  }
  function draftChanged() {
    if(state.draft)$("draft-status").textContent=model.dirty(state.saved,state.draft)?"有未保存的修改":"修改仅在保存后生效";
  }
  function openSettings(tab="scope") {
    if(!state.loaded||state.busy)return;
    state.draft=structuredClone(state.saved);$("settings-error").hidden=true;$("channel-search").value="";
    window.monitorNaming.editor($("naming-rule"),state.draft,draftChanged,state.groups);
    $("manual-concurrency").value = state.draft.manual_test?.max_concurrency ?? defaults.manual_test.max_concurrency;
    $("manual-concurrency-hint").textContent = `默认 ${defaults.manual_test.max_concurrency} 个账号，可设为 1–100；每次提交最多 8 道题，每题超时 300 秒。`;
    window.monitorContext503?.editor($("context503-editor"),state.draft,draftChanged);
    window.monitorFingerprint?.editor($("fingerprint-editor"),state.draft,draftChanged,{bridge,accounts:accounts()});
    $("tab-planmodels").hidden=!planModels;if(planModels){planModels.editor($("plan-models-editor"));window.monitorQuotaStats?.editor($("plan-models-editor"),state.draft,draftChanged);window.monitorQuotaStats?.modelOrderEditor($("plan-models-editor"),state.draft,draftChanged);window.monitorQuotaStats?.regionEditor($("plan-models-editor"),state.draft,draftChanged,usedRegions());window.monitorAddAccount?.editor($("plan-models-editor"),state.draft,draftChanged,{groups:state.groups,bridge});}
    renderScope();renderPolicies();renderTests();renderDispatch();activateTab(tab);draftChanged();$("settings-dialog").showModal();
  }
  function closeSettings(){if(state.busy)return;$("settings-dialog").close();state.draft=null;}
  function renderScope() {
    if(!state.draft)return;const c=state.draft;
    const defaults = node("div", undefined, "channel-default");
    const select = node("select");
    select.setAttribute("aria-label", "默认策略");
    policies.options(select, c, c.default_policy_id);
    select.prepend(new Option("未分配", ""));
    select.value = c.all_accounts ? c.default_policy_id : "";
    const inheritedLabel = () => c.all_accounts ? `跟随默认（${model.policy(c, c.default_policy_id).name}）` : "未分配（跟随默认）";
    select.addEventListener("change", () => {
      c.all_accounts = select.value !== "";
      // Retain the fallback model for manual tests when no default is assigned.
      if (c.all_accounts) c.default_policy_id = select.value;
      for (const option of $("groups").querySelectorAll('option[value=""]')) option.text = inheritedLabel();
      draftChanged();
    });
    const label = node("label", "默认策略");
    label.append(select);
    defaults.append(label);
    $("policy-default").replaceChildren(defaults);
    const ids=[...state.groups.map(g=>g.id),...Object.keys(c.group_policies||{}).map(Number)];const query=$("channel-search").value.trim().toLowerCase();const rows=document.createDocumentFragment();
    const byStatus = dispatch.isStatus(c.dispatch);
    $("scope-intro").textContent = byStatus ? "为账号状态和通道分配检测策略，状态策略优先。定时在策略库设置。" : "为通道分配检测策略。定时在策略库设置。";
    $("scope-order").textContent = (byStatus ? "生效顺序：账号自己的策略 → 状态策略 → 通道策略 → 默认策略。" : "") + "账号属于多个通道时，优先级较小的先用；相同时按通道 ID。账号可在自己的设置中指定策略。";
    // Status mode: a strategy per account state, ahead of the groups (which are packages there).
    if (byStatus) for (const [code, name] of Object.entries(stateNames)) {
      if (!`状态 ${name}`.includes(query)) continue;
      const row=node("div",undefined,"channel-row status-row"),info=node("div"),count=accounts().filter(a=>a.channel===code).length;
      // Until the mode is saved the plugin has not read any account's status.
      info.append(node("strong",`状态 · ${name}`),node("p",`${statusMode() ? count + " 个账号" : "保存后按账号状态生效"} · 优先于通道策略`,"meta"));
      const choice=node("select"); choice.setAttribute("aria-label","状态策略："+name);
      policies.options(choice,c,c.status_policies?.[code]||"",{off:true});
      choice.prepend(new Option("跟随通道或默认",""));
      choice.value=c.status_policies?.[code]||"";
      choice.addEventListener("change",()=>{
        const bound={...(c.status_policies||{})}; if(choice.value)bound[code]=choice.value; else delete bound[code];
        if(Object.keys(bound).length)c.status_policies=bound; else delete c.status_policies;
        draftChanged();
      });
      row.append(info,choice,node("span")); rows.append(row);
    }
    for(const group of model.groups(accounts(),ids,state.groups)) {
      if(!`${group.name} ${group.id}`.toLowerCase().includes(query))continue;
      const row=node("div",undefined,"channel-row"),info=node("div");info.append(node("strong",group.name),node("p",`${group.count} 个账号 · #${group.id}`,"meta"));
      const binding = c.group_policies[group.id];
      const choice = node("select");
      choice.setAttribute("aria-label", "通道策略：" + group.name);
      policies.options(choice, c, binding?.policy_id || "", {off:true});
      choice.prepend(new Option(inheritedLabel(), ""));
      choice.value = binding?.policy_id || "";
      const priority = node("input");
      priority.type = "number"; priority.min = 1; priority.max = 100000;
      priority.value = binding?.priority || 100;
      priority.setAttribute("aria-label", "通道优先级：" + group.name);
      function change() {
        if (choice.value) c.group_policies[group.id] = {policy_id:choice.value, schedule:"inherit", priority:Number(priority.value)};
        else delete c.group_policies[group.id];
        advanced.hidden = !choice.value;
        draftChanged();
      }
      choice.addEventListener("change", change);
      priority.addEventListener("input", change);
      const advanced = node("details", undefined, "channel-priority");
      advanced.hidden = !choice.value;
      const caption = node("summary", "多通道顺序");
      caption.title = "账号属于多个通道时，数值小的先用；同值按通道 ID 从小到大。";
      const field = node("label", "数值小的先用"); field.append(priority);
      advanced.append(caption, field);
      row.append(info, choice, advanced); rows.append(row);
    }
    $("groups").replaceChildren(rows);if(!rows.childNodes.length && !$("groups").childNodes.length)$("groups").append(node("p","暂无匹配通道","field-hint"));
  }
  function renderPolicies(){if(state.draft)policies.render($("policy-list"),state.draft);}
  function renderDispatch(){if(state.draft)dispatch.editor($("dispatch-editor"),state.draft,draftChanged,{groupName,openTab:tab=>activateTab(tab,true),policyFor:id=>model.policyChoice(state.draft,0,[id])});}
  function renderTests(){if(state.draft)testing.renderEditor($("test-cases"),state.draft.question_bank,()=>{draftChanged();renderPolicies();},state.draft);}
  function validationError(text, tab, field) {
    activateTab(tab);
    $("settings-error").textContent = text; $("settings-error").hidden = false;
    if (field) $(field).focus();
  }
  $("manual-concurrency").addEventListener("input", () => {
    if (!state.draft) return;
    state.draft.manual_test = {max_concurrency:Number($("manual-concurrency").value)};
    draftChanged();
  });
  function validateDraft() {
    try{window.monitorContext503?.validate(state.draft.context503);}catch(e){validationError(e.message,"context503");return false;}
    try{window.monitorFingerprint?.validate(state.draft.fingerprint);}catch(e){validationError(e.message,"fingerprint");return false;}
    try{planModels?.validate();}catch(e){validationError(e.message,"planmodels");return false;}
    const concurrency = state.draft.manual_test?.max_concurrency;
    if (!Number.isInteger(concurrency) || concurrency < 1 || concurrency > 100) { validationError("手动测试并发账号数须为 1–100 的整数。", "manual", "manual-concurrency"); return false; }
    try{if (state.draft.naming) window.monitorNaming.validate(state.draft.naming);}catch(e){validationError(e.message,"naming");return false;}
    try{testing.validateBank(state.draft);}catch(e){validationError(e.message,"tests");return false;}
    try{policies.validate(state.draft);}catch(e){validationError(e.message,"policies");return false;}
    try{dispatch.validate(state.draft);}catch(e){validationError(e.message,"dispatch",e.message.includes("状态码")?"dispatch-stop-codes":null);return false;}
    try{window.monitorQuotaStats?.validate(state.draft);window.monitorQuotaStats?.validateModelOrder(state.draft);window.monitorQuotaStats?.validateRegionOptions(state.draft);window.monitorAddAccount?.validate(state.draft);}catch(e){validationError(e.message,"planmodels");return false;}return true;
  }
  async function saveSettings() {
    if (state.busy || !state.draft || !validateDraft()) return;
    state.busy = true; controls(); $("settings-error").hidden = true;
    // Prevent editing a different draft while an approved save is in flight.
    $("settings").inert = true; $("settings-dialog").querySelector(".tabs").inert = true;
    try {
      // Subscription switches are independent of this draft, possibly edited in another tab.
      const {config:latest} = await bridge.request("config.load");
      const next = model.normalized(state.draft);
      if (latest.suppliers?.length) {
        next.suppliers=latest.suppliers;
        for(const p of next.suppliers)for(const ch of p.channels){
          const id=ch.policy_id;
          if(id && id!=="off" && !next.policies?.some(policy=>policy.id===id)){
            const previous=state.saved.suppliers?.find(v=>v.id===p.id)?.channels.find(v=>v.key_id===ch.key_id);
            if(previous?.policy_id!==id)throw Error("供应商策略绑定已变化，请重新打开设置。");
            ch.policy_id="off";
          }
        }
      }
      else delete next.suppliers;
      if (latest.site_channels?.length) {
        next.site_channels=latest.site_channels;
        for(const ch of next.site_channels){
          if(ch.policy_id!=="off" && !next.policies.some(p=>p.id===ch.policy_id)){
            if(state.saved.site_channels?.find(v=>v.id===ch.id)?.policy_id!==ch.policy_id)throw Error("本站 Key 策略绑定已变化，请重新打开设置。");
            ch.policy_id="off";
          }
        }
      } else delete next.site_channels;
      // Edited on the supplier page, possibly in another tab.
      if (latest.supplier_mix) next.supplier_mix = latest.supplier_mix; else delete next.supplier_mix;
      if (latest.profit) next.profit = latest.profit; else delete next.profit;
      if (latest.renewal_off_ids?.length) next.renewal_off_ids = latest.renewal_off_ids;
      else delete next.renewal_off_ids;
      const response = await bridge.request("config.save", {config:next});
      const stopCodes = c => [...new Set(c?.dispatch?.stop_codes || [])].sort().join(",");
      if (stopCodes(next) !== stopCodes(response.config)) throw Error("其他设置可能已保存，停调状态码未确认，请核对后重试。");
      state.saved = model.loadConfig(defaults, response.config);
      state.draft = null; $("settings-dialog").close();
      groupOptions($("group-filter"), state.saved.group_ids); renderTable();
      notify("设置已保存" + (state.saved.enabled ? "，定时检测已开启。" : "，可随时手动检测。"), true);
      await refresh();
    } catch (error) { $("settings-error").textContent = error.message; $("settings-error").hidden = false; }
    finally { state.busy = false; $("settings").inert = false; $("settings-dialog").querySelector(".tabs").inert = false; controls(); }
  }
  async function run() {
    if (state.busy || state.optimisticQueued || state.snapshot.running || state.snapshot.queued) return;
    
    if (!accounts().some(a=>model.selected(a,state.saved))) { openSettings("scope"); validationError("请先选择需要检测的分组或账号并保存。","scope"); return; }
    if (!model.hasActiveQuestions(state.saved)) { openSettings("tests"); validationError("请至少启用一项测试并保存。","tests"); return; }
    state.busy = true; controls();
    try { const response = await bridge.request("config.test"); state.optimisticQueued = true; notify(response.result.message, true); await refresh(); }
    catch (error) { notify(error.message); }
    finally { state.busy = false; controls(); }
  }
  async function refresh(forceGroups = false) {
    if (state.polling || !state.alive) return;
    clearTimeout(state.timer); state.polling = true; controls();
    try {
      const response = await bridge.request("plugin.status", {refresh_groups:forceGroups === true});
      if (!state.alive) return;
      state.groups = response.groups || [];
      state.groupWarning = response.group_warning || "";
      $("group-directory-hint").textContent=state.groupWarning||"通道名称与账号自动同步自官方分组。";
      state.connected = !!response.result.healthy;
      state.snapshot = response.result.status_json ? JSON.parse(response.result.status_json) : {accounts:[]};
      state.saved=model.toPolicies(state.saved,state.snapshot.accounts||[]);
      syncPlans(forceGroups === true);
      syncConcurrency(forceGroups === true);
      state.optimisticQueued = false;
      updateDirectory();
      if (preview.hidden && !prioBusy() && !usage.busy?.() && !statusBusy()) { renderTable(); suppliersPage?.update(); }
      else if (preview.hidden) updateConcurrency();
      else {
        // Keep the hovered result stable while deadlines advance between batches.
        const deadlines = new Map([...state.snapshot.accounts, ...supplierAccounts(), ...siteChannels()].map(a => [String(a.id), a.next_run]));
        for (const el of document.querySelectorAll(".next-deadline")) {
          const deadline = el.dataset.owner ? deadlines.get(el.dataset.owner) : state.snapshot.next_run;
          el.hidden = !deadline || deadline.startsWith("0001-");
          if (!el.hidden) { el.dateTime = deadline; el.title = "下次计划时间 " + time(deadline); tickDeadline(el, Date.now()); }
        }
      }
      if (state.snapshot.error) notify(state.snapshot.error);
      else if (!state.connected) notify("正在连接内置检测服务，账号和分组会自动读取。");
      else if (!$("notice").classList.contains("success") && Date.now() >= (state.noticeHold || 0)) notify("");
    } catch (error) { state.connected = false; notify("刷新失败：" + error.message); renderTable(); }
    finally {
      state.polling = false; controls();
      if (state.alive && state.autoRefresh) state.timer = setTimeout(refresh, 5000);
    }
  }
  const dayDialog = $("filter-days-dialog"), dayForm = $("filter-days-form");
  const dayFields = {upgrade_days:$("upgrade-days"), expiry_days:$("expiry-days")};
  const filterDays = config => ({upgrade_days:model.upgradeDays(config), expiry_days:model.expiryDays(config)});
  function previewFilterDays() {
    const {upgrade_days:upgrade, expiry_days:expiry} = dayFields;
    $("upgrade-days-hint").textContent = upgrade.validity.valid
      ? `满 ${upgrade.valueAsNumber} 天为「可升级」，不足 ${upgrade.valueAsNumber} 天为「观察中」。` : "请输入 1–3650 的整数。";
    $("expiry-days-hint").textContent = expiry.validity.valid
      ? `剩余时间不超过 ${expiry.valueAsNumber} 天，已过期的账号不计入。` : "请输入 1–3650 的整数。";
    $("filter-days-error").hidden = true;
  }
  function fillFilterDays(days) {
    for (const [key, input] of Object.entries(dayFields)) input.value = days[key];
    previewFilterDays();
  }
  $("edit-filter-days").addEventListener("click", () => {
    fillFilterDays(filterDays(state.saved));
    dayDialog.showModal();
    dayFields.upgrade_days.focus();
    dayFields.upgrade_days.select();
  });
  dayForm.addEventListener("input", previewFilterDays);
  $("reset-filter-days").addEventListener("click", () => fillFilterDays(model.dayDefaults));
  for (const id of ["cancel-filter-days", "close-filter-days"]) $(id).addEventListener("click", () => dayDialog.close());
  dayDialog.addEventListener("cancel", event => { if (state.busy) event.preventDefault(); });
  dayForm.addEventListener("submit", async event => {
    event.preventDefault();
    if (state.busy) return;
    const previous = filterDays(state.saved), changes = {};
    for (const [key, input] of Object.entries(dayFields)) {
      if (!input.validity.valid) { previewFilterDays(); input.focus(); return; }
      if (input.valueAsNumber !== previous[key]) changes[key] = input.valueAsNumber;
    }
    if (!Object.keys(changes).length) { dayDialog.close(); return; }
    state.busy = true;
    dayForm.inert = true;
    $("save-filter-days").textContent = "保存中…";
    $("filter-days-error").hidden = true;
    controls();
    try {
      // Only patch edited fields. Keep other timeline rules and unrelated settings intact.
      const {config} = await bridge.request("config.load");
      const latest = filterDays(config);
      for (const key of Object.keys(changes)) {
        if (latest[key] !== previous[key] && latest[key] !== changes[key]) {
          throw Error("其他页面已修改筛选天数，请刷新页面后核对。");
        }
      }
      const timeline = {...dispatch.timelineDefaults(), ...config.timeline, ...changes};
      dispatch.validate({timeline});
      const response = await bridge.request("config.save", {config:{...config, timeline}});
      if (Object.keys(changes).some(key => response.config?.timeline?.[key] !== changes[key])) {
        throw Error("未确认保存结果，请刷新页面核对。");
      }
      state.saved = model.toPolicies(model.loadConfig(defaults, response.config), accounts());
      state.page = 1;
      dayDialog.close();
      renderTable();
      notify("筛选天数已保存。", true);
    } catch (error) {
      $("filter-days-error").textContent = error.message;
      $("filter-days-error").hidden = false;
    } finally {
      dayForm.inert = false;
      $("save-filter-days").textContent = "保存并完成";
      state.busy = false;
      controls();
      if (!dayDialog.open) $("edit-filter-days").focus({preventScroll:true});
    }
  });
  for (const key of ["ready", "watch", "expiry"]) $(key + "-filter").addEventListener("click", () => {
    if (key === "expiry") filters.expiring = !filters.expiring;
    else filters.upgrade = filters.upgrade === key ? "" : key;
    onFilterChange();
  });
  function onFilterChange() {
    filters.search = $("search").value; filters.group = $("group-filter").value;
    filters.status = $("status-filter").value; filters.scope = $("scope-filter").value;
    filters.region = $("region-filter").value;
    filters.fingerprint = $("fingerprint-filter")?.value || "all";
    state.page = 1; renderTable();
  }
  for (const id of ["search","group-filter","status-filter","scope-filter","region-filter","fingerprint-filter"]) $(id)?.addEventListener("input", onFilterChange);
  $("page-size").addEventListener("change", () => { state.page = 1; renderTable(); });
  $("previous").addEventListener("click", () => { state.page--; renderTable(); });
  $("next").addEventListener("click", () => { state.page++; renderTable(); });
  $("refresh").addEventListener("click", () => { usage.ensure(state.visibleIDs || [], true); syncFirstToken(state.visibleIDs || [], true); refresh(true); });
  $("auto-refresh").addEventListener("click", () => { state.autoRefresh = !state.autoRefresh; $("auto-refresh").textContent = state.autoRefresh ? "自动刷新：5s" : "自动刷新：关闭"; $("auto-refresh").setAttribute("aria-pressed",String(state.autoRefresh)); if (state.autoRefresh) refresh(); else clearTimeout(state.timer); });
  $("open-settings").addEventListener("click", () => openSettings());
  $("edit-scope").addEventListener("click", () => openSettings("scope"));
  $("run").addEventListener("click", run);
  $("save").addEventListener("click", saveSettings);
  $("settings").addEventListener("submit", event => event.preventDefault());
  for (const id of ["close-settings","cancel-settings"]) $(id).addEventListener("click", () => closeSettings());
  $("settings-dialog").addEventListener("cancel", event => { event.preventDefault(); closeSettings(); });
  for(const id of ["close-account","cancel-account"])$(id).addEventListener("click",closeAccount);
  $("done-account").addEventListener("click",saveAccount);
  $("account-model-whitelist-tab").addEventListener("click",()=>{const p=state.accountPanel;if(p?.models){p.modelMode="whitelist";accountModelMode(p);}});
  $("account-model-mapping-tab").addEventListener("click",()=>{const p=state.accountPanel;if(p?.models){p.modelMode="mapping";accountModelMode(p);}});
  $("account-model-add").addEventListener("click",()=>{const p=state.accountPanel;if(!p?.models)return;p.modelMaps.push({from:"",to:""});renderAccountModelRows(p);$("account-model-rows").lastChild?.querySelector("input")?.focus();});
  $("account-dialog").addEventListener("cancel",e=>{e.preventDefault();closeAccount();});
  function previewAccountName() {
    const panel = state.accountPanel, mode = $("naming-grade").value;
    if (!panel?.editable) return;
    const name = $("account-name");
    // Status mode: groups do not enter the name; the plugin renames when the status changes.
    const shouldName = mode === "channel" || (mode === "auto" && !statusMode() && !model.sameIDs(panel.groupIDs,panel.savedGroupIDs));
    panel.namingApplied = false;
    if (!shouldName) {
      if (panel.beforeNaming !== undefined) name.value = panel.beforeNaming;
      delete panel.beforeNaming;
      $("naming-feedback").textContent = mode === "auto" || statusMode() ? namingIdle() : "保留当前填写的名称。";
      return;
    }
    if (panel.beforeNaming === undefined) panel.beforeNaming = name.value;
    try {
      const rule = state.saved.naming || window.monitorNaming.newRule();
      name.value = window.monitorNaming.generate(rule, window.monitorNaming.channelOf({...state.saved,naming:rule},panelAccount(panel)), panel.naming, panel.name);
      panel.namingApplied = true;
      $("naming-feedback").textContent = "将保存为：" + name.value + (statusMode() ? "；保存并完成后生效。" : "；与分组一起保存。");
    } catch (error) {
      name.value = panel.beforeNaming;
      $("naming-feedback").textContent = error.message;
    }
  }
  const namingIdle = () => statusMode() ? "改状态时由插件按统一规则改名；改分组不影响名称。" : "修改分组后按统一规则预览名称，保存并完成后生效。";
  $("naming-grade").addEventListener("change", previewAccountName);
  $("account-status").addEventListener("change", () => { accountStatusHint(); accountPolicyHint(); if ($("naming-grade").value === "channel") previewAccountName(); });
  $("account-name").addEventListener("input", () => {
    $("naming-grade").value = ""; $("naming-feedback").textContent = statusMode() ? "使用手动名称；之后改状态时仍会按统一规则改名。" : "使用手动名称，修改分组不会覆盖。";
    if (state.accountPanel) {
      state.accountPanel.namingApplied = false;
      delete state.accountPanel.beforeNaming;
    }
  });
  $("account-policy").addEventListener("change",accountPolicyHint);
  $("account-dispatch").addEventListener("change",accountDispatchHint);
  $("dispatch-summary").addEventListener("click",()=>bridge.manual?openDispatchRecord():openSettings("dispatch"));
  const record={kind:"",events:[],request:0};
  function releasableHeldIDs(){
    const stops=state.snapshot?.dispatch?.stops||{};
    return Object.entries(stops).filter(([,h])=>h&&!h.pending).map(([id])=>Number(id)).filter(id=>id>0).sort((a,b)=>a-b);
  }
  function updateDispatchResumeAll(){
    const btn=$("dispatch-resume-all");
    if(!btn)return;
    const ids=bridge.accounts?releasableHeldIDs():[];
    btn.hidden=!ids.length;
    btn.disabled=state.busy;
    if(ids.length)btn.textContent=`一键恢复全部待处理 (${ids.length})`;
  }
  async function resumeAllHeldStops(){
    if(state.busy||!bridge.accounts)return;
    const ids=releasableHeldIDs();
    if(!ids.length)return;
    state.busy=true;controls();updateDispatchResumeAll();
    const okIDs=[],failed=[];
    try{
      for(const id of ids){
        try{
          const response=await bridge.request("account.schedule",{account_id:id,enabled:true});
          if(!state.alive)return;
          applyAccount(response.account);
          await bridge.request("dispatch.confirm",{account_id:id});
          okIDs.push(id);
        }catch(error){
          failed.push(`#${id}（${error.message}）`);
        }
      }
      await refresh();
      if($("dispatch-dialog").open){
        const pill=dispatch.status(state.snapshot);
        $("dispatch-status-line").textContent=pill?.text||"自动调度未开启";
        const result=await bridge.request("dispatch.events",{});
        if(state.alive){record.events=result.events||[];renderDispatchRecord();}
      }
      if(!failed.length){
        notify(`已一键恢复全部 ${okIDs.length} 个待处理账号的调度。`,true);
      }else if(okIDs.length){
        notify(`已恢复 ${okIDs.length} 个账号（#${okIDs.join("、#")}）；仍有 ${failed.length} 个失败：${failed.join("；")}`);
      }else{
        notify(`恢复失败：${failed.join("；")}`);
      }
    }catch(error){
      notify(error.message);
    }finally{
      state.busy=false;controls();updateDispatchResumeAll();
    }
  }
  function renderDispatchRecord(){
    const rows=record.events.filter(e=>!record.kind||e.kind===record.kind||(record.kind==="stop"&&["stop","stop_failed","resume"].includes(e.kind))||(record.kind==="move"&&["move_failed","skip","human"].includes(e.kind))||(record.kind==="round"&&e.kind==="cooldown"));
    $("dispatch-list").replaceChildren(...rows.map(e=>{const v=dispatch.eventView(e,state.saved.dispatch?.mode),item=node("div",undefined,"log-entry dispatch-event"),head=node("div",undefined,"dispatch-event-head");
      head.append(badge(v.kind,v.tone),node("strong",v.account));if(v.path)head.append(node("span",v.path,"dispatch-path"));head.append(node("small",time(e.at),"meta"));
      item.append(head,node("p",e.text,"dispatch-event-text"));return item;}));
    if(!rows.length)$("dispatch-list").append(node("p",record.events.length?"没有这一类的记录。":"还没有自动调度记录。","field-hint"));
    $("dispatch-count").textContent=`共 ${rows.length} 条`;
    updateDispatchResumeAll();
    for(const b of $("dispatch-filter").querySelectorAll("button"))b.setAttribute("aria-pressed",String(b.dataset.kind===record.kind));
  }
  async function openDispatchRecord(){
    const pill=dispatch.status(state.snapshot);$("dispatch-status-line").textContent=pill?.text||"自动调度未开启";
    $("dispatch-filter").querySelector('[data-kind="move"]').textContent=dispatch.kindNames(state.saved.dispatch?.mode).move;
    updateDispatchResumeAll();
    $("dispatch-dialog").showModal();$("dispatch-list").replaceChildren(node("p","正在读取…","field-hint"));
    const request=++record.request;
    try{const result=await bridge.request("dispatch.events",{});if(request!==record.request)return;record.events=result.events||[];renderDispatchRecord();}
    catch(error){if(request===record.request)$("dispatch-list").replaceChildren(node("p",error.message,"field-hint danger-text"));}
  }
  for(const b of $("dispatch-filter").querySelectorAll("button"))b.addEventListener("click",()=>{record.kind=b.dataset.kind;renderDispatchRecord();});
  $("dispatch-resume-all")?.addEventListener("click",resumeAllHeldStops);
  $("close-dispatch").addEventListener("click",()=>$("dispatch-dialog").close());
  // 保号护栏单账号交互：模式切换、一键预设、并发/阈值联动刷新摘要
  for (const mode of ["preset", "manual", "disabled"]) {
    $("account-prot-mode-" + mode)?.addEventListener("click", () => {
      const panel = state.accountPanel; if (!panel?.protection) return;
      panel.protMode = mode;
      paintProtectionPanel(panel);
    });
  }
  for (const btn of document.querySelectorAll("[data-prot-preset]")) {
    btn.addEventListener("click", () => {
      const panel = state.accountPanel; if (!panel?.protection) return;
      const preset = btn.dataset.protPreset;
      if (preset === "auto") {
        const d = protDefaultsForTier(panel.protection.plan_tier);
        if (d.concurrency > 0) $("account-concurrency").value = String(d.concurrency);
        if (d.max_sessions > 0) $("account-prot-sessions").value = String(d.max_sessions);
        $("account-prot-idle").value = String(d.idle_minutes);
        if (d.base_rpm > 0) $("account-prot-rpm").value = String(d.base_rpm);
        panel.protMode = "preset";
      } else if (preset === "burst") {
        $("account-concurrency").value = "50";
        panel.protMode = "disabled";
      } else {
        const d = protDefaultsForTier(preset);
        if (d.concurrency > 0) $("account-concurrency").value = String(d.concurrency);
        if (!d.max_sessions && !d.base_rpm) {
          panel.protMode = "disabled";
        } else {
          $("account-prot-sessions").value = String(d.max_sessions || 3);
          $("account-prot-idle").value = String(d.idle_minutes);
          $("account-prot-rpm").value = String(d.base_rpm || 30);
          panel.protMode = "manual";
        }
      }
      paintProtectionPanel(panel);
    });
  }
  for (const id of ["account-concurrency", "account-prot-sessions", "account-prot-idle", "account-prot-rpm"]) {
    $(id)?.addEventListener("input", () => { if (state.accountPanel?.protection) paintProtectionPanel(state.accountPanel); });
  }
  // 全局保号护栏设置弹窗 & 顶部一键开关
  const protGlobalTiers = ["plus", "team", "pro", "pro500"];
  function updateProtGlobalSoftPreview() {
    const ratio = Number($("prot-g-ratio")?.value) || 80;
    for (const t of protGlobalTiers) {
      const rpm = Number($(`prot-g-${t}-rpm`)?.value) || 0;
      const el = $(`prot-g-${t}-soft`);
      if (el) el.textContent = rpm > 0 ? String(protSoftRpm(rpm, ratio)) : "不限";
    }
  }
  function fillProtGlobalForm(cfg) {
    const c = normalizeProtGlobalConfig(cfg);
    $("prot-global-enabled")?.setAttribute("aria-checked", String(c.enabled));
    for (const t of protGlobalTiers) {
      $(`prot-g-${t}-conc`).value = String(c[t].recommended_concurrency);
      $(`prot-g-${t}-sess`).value = String(c[t].max_sessions);
      $(`prot-g-${t}-rpm`).value = String(c[t].base_rpm);
    }
    $("prot-g-idle").value = String(c.session_idle_timeout_minutes);
    $("prot-g-ratio").value = String(c.rpm_soft_ratio_percent);
    $("prot-g-burst").value = String(c.burst_concurrency_threshold);
    $("prot-global-error").hidden = true;
    updateProtGlobalSoftPreview();
  }
  function readProtGlobalForm() {
    const readInt = (id, min, max, label) => {
      const v = Number($(id).value.trim());
      if (!Number.isInteger(v) || v < min || v > max) throw Error(`${label}须为 ${min}–${max} 的整数。`);
      return v;
    };
    const tierNames = {plus:"Plus", team:"Team", pro:"Pro", pro500:"Pro 500"};
    const out = {
      enabled: $("prot-global-enabled").getAttribute("aria-checked") === "true",
      session_idle_timeout_minutes: readInt("prot-g-idle", 1, 120, "默认空闲窗口"),
      rpm_soft_ratio_percent: readInt("prot-g-ratio", 50, 95, "RPM 软水线比例"),
      burst_concurrency_threshold: readInt("prot-g-burst", 0, 1000, "速刷免限并发阈值")
    };
    for (const t of protGlobalTiers) {
      out[t] = {
        recommended_concurrency: readInt(`prot-g-${t}-conc`, 0, 1000, `${tierNames[t]} 推荐并发`),
        max_sessions: readInt(`prot-g-${t}-sess`, 0, 200, `${tierNames[t]} 活跃会话上限`),
        base_rpm: readInt(`prot-g-${t}-rpm`, 0, 10000, `${tierNames[t]} 严格 RPM 上限`)
      };
    }
    return out;
  }
  async function openProtGlobalDialog() {
    const dlg = $("protection-global-dialog");
    if (!dlg || protGlobalBusy) return;
    fillProtGlobalForm(protGlobal);
    dlg.showModal();
    try {
      const fresh = await bridge.request("protection.global-get");
      if (fresh) { applyProtGlobalConfig(fresh); fillProtGlobalForm(fresh); }
    } catch { /* Keep current loaded/default values visible. */ }
  }
  function closeProtGlobalDialog() {
    if (protGlobalBusy) return;
    $("protection-global-dialog")?.close();
  }
  async function toggleProtGlobalDirect() {
    if (protGlobalBusy) return;
    const nextEnabled = !protGlobal.enabled;
    protGlobalBusy = true; renderProtGlobalBar();
    try {
      const saved = await bridge.request("protection.global-save", {...protGlobal, enabled:nextEnabled});
      applyProtGlobalConfig(saved);
      notify(saved.enabled ? "已全局开启 OpenAI OAuth 保号护栏。" : "已全局关闭 OpenAI OAuth 保号护栏，所有账号活跃会话与本地 RPM 限制已放开。", true);
      await syncConcurrency(true);
    } catch (error) { notify("切换全局保号护栏失败：" + error.message); }
    finally { protGlobalBusy = false; renderProtGlobalBar(); }
  }
  $("prot-global-open")?.addEventListener("click", openProtGlobalDialog);
  $("prot-global-toggle")?.addEventListener("click", toggleProtGlobalDirect);
  $("prot-global-close")?.addEventListener("click", closeProtGlobalDialog);
  $("prot-global-cancel")?.addEventListener("click", closeProtGlobalDialog);
  $("protection-global-dialog")?.addEventListener("cancel", e => { if (protGlobalBusy) e.preventDefault(); });
  $("prot-global-enabled")?.addEventListener("click", () => {
    const btn = $("prot-global-enabled");
    btn.setAttribute("aria-checked", String(btn.getAttribute("aria-checked") !== "true"));
  });
  $("prot-global-reset")?.addEventListener("click", () => fillProtGlobalForm(defaultProtGlobalConfig()));
  for (const id of ["prot-g-ratio", "prot-g-plus-rpm", "prot-g-team-rpm", "prot-g-pro-rpm", "prot-g-pro500-rpm"]) {
    $(id)?.addEventListener("input", updateProtGlobalSoftPreview);
  }
  $("prot-global-form")?.addEventListener("submit", async event => {
    event.preventDefault();
    if (protGlobalBusy) return;
    let payload;
    try { payload = readProtGlobalForm(); }
    catch (error) { $("prot-global-error").textContent = error.message; $("prot-global-error").hidden = false; return; }
    protGlobalBusy = true; $("prot-global-error").hidden = true;
    $("prot-global-save").disabled = true; $("prot-global-cancel").disabled = true; $("prot-global-reset").disabled = true;
    try {
      const saved = await bridge.request("protection.global-save", payload);
      applyProtGlobalConfig(saved);
      $("protection-global-dialog").close();
      notify(saved.enabled ? "全局保号护栏设置已保存并立即生效。" : "全局保号护栏已保存（当前为全局关闭状态）。", true);
      await syncConcurrency(true);
    } catch (error) {
      $("prot-global-error").textContent = "保存失败：" + error.message;
      $("prot-global-error").hidden = false;
    } finally {
      protGlobalBusy = false;
      $("prot-global-save").disabled = false; $("prot-global-cancel").disabled = false; $("prot-global-reset").disabled = false;
      renderProtGlobalBar();
    }
  });
  window.monitorProtectionGlobal = {get: () => protGlobal, open: openProtGlobalDialog};
  // Plugin's own log: the host discards plugin stderr, so crashes are kept here.
  const diag={view:null,request:0,tab:"critical"};
  const diagKinds={probe:["检测失败","amber"],dispatch:["自动调度","amber"],start:["启动","teal"],crash:["崩溃","red"],panic:["内部错误","red"],exit:["进程结束","red"],health:["健康检查慢","amber"]};
  const diagCritical=new Set(["start","crash","panic","exit","health"]);
  function diagText(){const v=diag.view;if(!v)return"";return[`账号检测插件 v${v.version} · 进程 ${v.pid} · 启动 ${time(v.started_at||"")}`,...v.entries.map(e=>`[${time(e.at)}] ${(diagKinds[e.kind]||[e.kind])[0]}：${e.message}${e.detail?"\n"+e.detail:""}`)].join("\n\n");}
  function renderDiag(){
    const v=diag.view,list=document.createDocumentFragment();
    $("diag-status-line").textContent=`v${v.version} · 进程 ${v.pid} · 本次启动 ${time(v.started_at||"")}`+(v.crash_capture?"":" · 崩溃捕获不可用");
    $("diag-tab-critical").setAttribute("aria-pressed",String(diag.tab==="critical"));$("diag-tab-all").setAttribute("aria-pressed",String(diag.tab==="all"));
    const shown=diag.tab==="critical"?v.entries.filter(e=>diagCritical.has(e.kind)):v.entries;
    for(const e of shown){
      const exitInfo=e.kind==="exit"&&e.level!=="error";
      const item=node("div",undefined,"dispatch-event"),head=node("div",undefined,"dispatch-event-head"),[label,tone]=exitInfo?["正常停止","teal"]:diagKinds[e.kind]||[e.kind,""];
      head.append(badge(label,tone),node("span",time(e.at),"meta"));item.append(head,node("div",e.message,"dispatch-event-text"));
      if(e.detail){const more=node("details",undefined,"diag-detail");more.append(node("summary","查看详情"),node("pre",e.detail));item.append(more);}
      list.append(item);
    }
    if(!shown.length)list.append(node("p",diag.tab==="critical"?"没有崩溃或异常重启记录。":"暂无记录。","field-hint"));
    $("diag-list").replaceChildren(list);
    const bad=shown.filter(e=>e.level==="error").length;
    $("diag-count").textContent=`共 ${shown.length} 条`+(bad?` · 严重 ${bad} 条`:"")+(diag.tab==="critical"?" · 保留 90 天、不被检测失败挤掉":" · 最近 30 天");
  }
  async function loadDiag(){
    const request=++diag.request;$("diag-list").replaceChildren(node("p","正在读取…","field-hint"));
    try{const v=await bridge.request("diagnostics.load");if(request!==diag.request)return;diag.view={...v,entries:v.entries||[]};renderDiag();}
    catch(error){if(request===diag.request)$("diag-list").replaceChildren(node("p","读取插件日志失败："+error.message,"field-hint danger-text"));}
  }
  $("open-diag").hidden = true;
  $("open-diag").addEventListener("click",()=>{$("diag-dialog").showModal();loadDiag();});
  $("diag-reload").addEventListener("click",loadDiag);
  $("diag-tab-critical").addEventListener("click",()=>{diag.tab="critical";if(diag.view)renderDiag();});
  $("diag-tab-all").addEventListener("click",()=>{diag.tab="all";if(diag.view)renderDiag();});
  $("close-diag").addEventListener("click",()=>$("diag-dialog").close());
  $("diag-copy").addEventListener("click",async()=>{
    try{await navigator.clipboard.writeText(diagText());$("diag-count").textContent="已复制，可直接发给开发者";}
    catch{$("diag-count").textContent="浏览器不允许复制，请展开后手动选择文字";}
  });
  $("dispatch-settings").addEventListener("click",()=>{$("dispatch-dialog").close();openSettings("dispatch");});
  $("account-connection").addEventListener("click",()=>testing.openRun(state.accountPanel.id,"connection"));
  $("account-iq").addEventListener("click",()=>testing.openRun(state.accountPanel.id,"intelligence"));
  $("refresh-account-groups").addEventListener("click",refreshAccountGroups);
  if ($("account-healthy-from-current")) {
    $("account-healthy-from-current").addEventListener("click", () => {
      const panel = state.accountPanel; if (!panel || !panel.groupsReady) return;
      const forbidden = forbiddenHealthyGroupIDs();
      const picked = (panel.groupIDs || []).filter(id => !forbidden.has(id));
      if (!picked.length) { accountFeedback("当前账号分组仅包含微降智/降智通道，无法直接设为健康分组，请手动勾选。", true); return; }
      panel.healthyGroupIDs = [...new Set(picked)].sort((a, b) => a - b);
      accountFeedback(""); renderAccountHealthyGroups(); accountStatusHint(); accountControls();
    });
  }
  if ($("account-healthy-clear")) {
    $("account-healthy-clear").addEventListener("click", () => {
      const panel = state.accountPanel; if (!panel) return;
      panel.healthyGroupIDs = [];
      accountFeedback(""); renderAccountHealthyGroups(); accountStatusHint(); accountControls();
    });
  }
  $("account-refresh-token").addEventListener("click",refreshAccountToken);
  $("account-reauth").addEventListener("click", () => startReauth());
  $("account-verify-siwc")?.addEventListener("click", verifyAccountSIWC);
  $("account-bind-siwc")?.addEventListener("click", () => startReauth("siwc"));
  $("account-bind-oa")?.addEventListener("click", () => startReauth("codex"));
  $("account-siwc-mode-toggle")?.addEventListener("click", toggleAccountSIWCMode);
  $("reauth-flow-codex")?.addEventListener("click", () => { if (state.accountPanel?.reauthFlow !== "codex") startReauth("codex"); });
  $("reauth-flow-siwc")?.addEventListener("click", () => { if (state.accountPanel?.reauthFlow !== "siwc") startReauth("siwc"); });
  $("reauth-submit").addEventListener("click",finishReauth);
  $("reauth-cancel").addEventListener("click",()=>{if(state.accountPanel)state.accountPanel.reauth=null;$("reauth-box").hidden=true;$("reauth-code").value="";});
  $("reauth-copy").addEventListener("click",async()=>{try{await navigator.clipboard.writeText($("reauth-url").value);accountFeedback("授权链接已复制。");}catch{$("reauth-url").select();accountFeedback("浏览器不允许复制，已选中链接，请手动复制。");}});
  $("reauth-open").addEventListener("click",()=>{const u=$("reauth-url").value;if(/^https:\/\//.test(u))window.open(u,"_blank","noopener");});
  $("account-group-search").addEventListener("input",renderAccountGroups);
  $("account-schedule").addEventListener("click",()=>{const p=state.accountPanel;if(p){p.schedule=!p.schedule;$("account-schedule").setAttribute("aria-checked",String(p.schedule));}});
  $("close-answer").addEventListener("click", () => $("answer-dialog").close());
  for (const tab of document.querySelectorAll("[data-tab]")) {
    tab.addEventListener("click", () => {activateTab(tab.dataset.tab);});
    tab.addEventListener("keydown", event => { if (!['ArrowLeft','ArrowRight','Home','End'].includes(event.key)) return; event.preventDefault(); const tabs=['scope','policies','tests','manual','naming','planmodels','context503','fingerprint','dispatch'].filter(t=>!$("tab-"+t).hidden); const index=tabs.indexOf(state.tab); activateTab(event.key==='Home'?tabs[0]:event.key==='End'?tabs[tabs.length-1]:tabs[(index+(event.key==='ArrowRight'?1:tabs.length-1))%tabs.length], true); });
  }
  $("channel-search").addEventListener("input",renderScope);
  addEventListener("monitor.auth-lost", () => { state.alive = false; clearInterval(clock); clearTimeout(state.timer); });
  addEventListener("pagehide", () => { state.alive = false; clearInterval(clock); clearTimeout(state.timer); clearTimeout(state.noticeTimer); });
  async function init() {
    controls(); renderTable();
    try {
      // Fit the host's panel; the account table owns its scrolling.
      bridge.send("sub2api.plugin.ready");
      const response = await bridge.request("config.load");
      state.saved = model.loadConfig(defaults, response.config); state.loaded = true;
      await refresh();
    } catch (error) { notify(error.message); controls(); }
  }
  const usage = window.monitorUsage.create({bridge, onChange:() => { if (state.alive && preview.hidden && !usage.busy?.()) renderTable(); },
    limits:id => conc.data[id]?.pause ? {pause:conc.data[id].pause, defaults:conc.defaults} : null,
    saveLimit:async (id, w, value, original) => {
      try {
        const r = await bridge.request("account.pause", {account_id:id, thresholds:{[w]:value}, original:{[w]:original}});
        if (conc.data[id]) conc.data[id].pause = r.pause;
        notify(`#${id} ${w} 停调阈值已改为 ${Math.round(value * 100)}%，已同步到原版账号。`, true);
      } catch (error) { notify("修改停调阈值失败：" + error.message); throw error; }
      finally { conc.next = 0; syncConcurrency(true); }
    }});
  const testing = window.monitorTesting.create({bridge, model, defaults,
    getConfig:() => state.saved, getAccounts:allAccounts, refresh, notify,
    setConfig:config => { state.saved = model.loadConfig(defaults, config); renderTable(); refresh(); },
    setBusy:value => { state.busy = value; controls(); }, isBusy:() => state.busy
  });
  const policies=window.monitorPolicies.create({model,bridge,getAccounts:accounts,groupName,onChange:draftChanged});
  const naming = window.monitorNaming;
  window.setupBulkNaming({
    bridge,
    scope:() => model.filter(accounts(),state.saved,filters),
    rules:() => ({rule:structuredClone((state.draft||state.saved).naming || naming.newRule()), prior:structuredClone(state.saved.naming || naming.newRule()), config:state.saved}),
    async saveRule(rule,prior) {
      const same = (a,b) => ["0","1","2"].every(k=>a.channels?.[k]===b.channels?.[k]) && a.format === b.format && Object.keys(a.tiers).every(k=>a.tiers[k].code===b.tiers[k]?.code && a.tiers[k].label===b.tiers[k]?.label);
      const {config} = await bridge.request("config.load");
      const current = config.naming || naming.newRule();
      if (!same(current,rule)) {
        if (!same(current,prior)) throw Error("命名规则已在其他页面修改，请重新打开设置。");
        await bridge.request("config.save", {config:{...config,naming:rule}});
      }
      state.saved.naming=structuredClone(rule);if(state.draft)state.draft.naming=structuredClone(rule);draftChanged();
    },
    onRenamed:account => state.accountOverrides.set(account.id,{account,until:Date.now()+65000}),
    onFinish:() => {renderTable();refresh(true);}
  });
  // Use the same comparison for preview, concurrent edits and save confirmation.
  const planSettingsKey = c => JSON.stringify([window.monitorNaming.keys.map(k => [
    c?.plan_models?.[k] || [], c?.plan_mappings?.[k]?.map(({from,to}) => [from,to]), c?.plan_priority?.[k]
  ]), [...(c?.priority_manual_ids || [])].sort((a,b)=>a-b)]);
  const planModels = bridge.accounts && window.monitorPlanModels ? window.monitorPlanModels.create({
    bridge, getDraft:()=>state.draft||state.saved, changed:draftChanged, scopeIDs:()=>model.filter(accounts(),state.saved,filters).map(a=>a.id),
    settingsChanged: next => planSettingsKey(next) !== planSettingsKey(state.saved),
    async saveModels(next) {
      // Only the plan fields, and only if nobody else changed them meanwhile.
      const keys = ["plan_models","plan_mappings","plan_priority","priority_manual_ids"];
      const {config} = await bridge.request("config.load");
      if (planSettingsKey(config) !== planSettingsKey(next)) {
        if (planSettingsKey(config) !== planSettingsKey(state.saved)) throw Error("套餐设置已在其他页面修改，请重新打开。");
        const cfg = {...config};
        for (const k of keys) { const v = next[k]; if (Array.isArray(v) ? v.length : Object.keys(v || {}).length) cfg[k] = v; else delete cfg[k]; }
        const saved = await bridge.request("config.save", {config:cfg});
        if (planSettingsKey(saved.config) !== planSettingsKey(next)) throw Error("未确认套餐设置，请重新打开核对。");
      }
      for (const k of keys) { state.saved[k] = structuredClone(next[k]); if (state.draft) state.draft[k] = structuredClone(next[k]); }
      draftChanged(); updateConcurrency();
    },
    onApplied:()=>refresh(true)
  }) : null;
  // Quick entries on the main toolbar (standalone page: need the original account API).
  $("quick-rename").hidden = $("quick-plan").hidden = !bridge.accounts || !planModels;
  $("quick-rename").addEventListener("click", () => { if (!state.loaded || state.busy) return; if (!state.saved.naming) { openSettings("naming"); validationError("请先设置统一命名规则并保存。","naming"); return; } $("bulk-open").click(); });
  $("quick-plan").addEventListener("click", () => { if (state.loaded && !state.busy) planModels?.preview(); });
  // 「添加账号」 (standalone page only: needs the original admin account API).
  const addAccount = bridge.accounts && window.monitorAddAccount ? window.monitorAddAccount.create({
    bridge, getConfig:()=>state.saved, getGroups:()=>state.groups, saveRegion:saveNewAccountRegion, savePostConfig:saveNewAccountPostConfig,
    onCreated:()=>{notify("账号已添加。",true);refresh(true);}
  }) : null;
  $("quick-add").hidden = !addAccount;
  $("quick-add").addEventListener("click", () => { if (state.loaded && !state.busy) addAccount?.open(); });
  if (bridge.accounts && window.monitorSuppliers) {
    suppliersPage = window.monitorSuppliers.mount({
      bridge, getConfig:()=>state.saved, ready:()=>state.loaded && !state.busy,
      siteGroups:()=>state.groups,
      poolAccounts:()=>accounts().filter(a=>a.pool_eligible && !a.stop && a.schedule_enabled!==false &&
        !a.pending_schedule && (conc.data[a.id]?.available!==false || conc.data[a.id]?.quota_unknown)),
      poolReady:()=>state.connected && !state.snapshot.error,
      siteChannels, ownAccounts:accounts,
      own:()=>Object.entries(conc.data).filter(([id])=>{
        const plan=String(plans.directory[id]?.plan||"").toLowerCase();
        return plan && !["free","abnormal"].includes(plan);
      }).map(([,row])=>row),
      apply:config=>{ state.saved = model.toPolicies(model.loadConfig(defaults,config),accounts()); },
      // The account table's own cells and actions, reused for channel accounts.
      cells:{
        accounts:supplierAccounts, groupName, policySource,
        intelligence:account => intelligenceCell(account, Date.now()),
        groups:groupTags, priority:priorityCell, countdown,
        setLoad:map => { conc.extra = map; document.querySelectorAll("[data-conc-id]").forEach(paintConcurrency); document.querySelectorAll("[data-prio-id]").forEach(paintPriority); },
        paintLoad:paintConcurrency, busy:() => prioBusy() || !preview.hidden,
        run:(id, mode) => testing.openRun(id, mode), logs:openLogs, refresh:() => refresh()
      }
    });
  }
  init();
})();
