"use strict";
// Header summary: normal / degraded Plus and Pro counts, and the normal channel's
// 7-day quota (maximum and remaining, USD). Display only.
(function (root) {
  const tiers = ["pro500","pro200","pro100","plus","team","go","free"];
  const tierNames = {pro500:"Pro 500", pro200:"Pro 200", pro100:"Pro 100", plus:"Plus", team:"Team", go:"Go", free:"Free"};
  const aliases = {promax:"pro500",pro500:"pro500",pro:"pro200",chatgptpro:"pro200",pro200:"pro200",prolite:"pro100",pro100:"pro100",plus:"plus",go:"go",chatgptgo:"go",team:"team",selfservebusinessusagebased:"team",selfservebusinessprolite:"team",free:"free",basic:"free"};
  const tierOf = raw => aliases[String(raw || "").toLowerCase().replace(/[\s_-]+/g, "")] || "";
  const paidTier = tier => !!tier && tier !== "free";
  const ESTIMATE_MIN = 0.03;
  const defaults = () => ({count_by:"channel", plan_quota:{}, estimate:false, use_limit:false});
  const config = c => ({...defaults(), ...(c?.quota_stats || {}), plan_quota:{...(c?.quota_stats?.plan_quota || {})}});
  function validate(c) {
    if (!c.quota_stats) return;
    const q = config(c);
    if (!["channel","verdict"].includes(q.count_by)) throw Error("额度统计：账号划分方式无效。");
    for (const [tier, v] of Object.entries(q.plan_quota)) {
      if (!tiers.includes(tier)) throw Error("额度统计：套餐无效。");
      if (!Number.isFinite(v) || v <= 0 || v > 1e6) throw Error(`额度统计：${tierNames[tier]} 的 7 天额度须为大于 0、不超过 1000000 的美元数。`);
    }
  }
  const money = v => "$" + (v >= 10000 ? (v / 1000).toFixed(1) + "K" : v >= 100 ? Math.round(v).toLocaleString("en-US") : v.toFixed(2));
  // accounts: [{id, plan, channel ('0'|'1'|'2'|''), degraded (bool|null), ready (可升级)}]
  // live[id]: {used_7d, limit_7d, limit_7d_known, available}; usage(id): usage API data.
  function compute(accounts, cfg, live, usage) {
    const q = config({quota_stats:cfg});
    const counts = {normal:{plus:0, pro:0}, degraded:{plus:0, pro:0}, untested:0};
    // Region names are user-defined, including valid names like "constructor".
    const byPlan = () => ({plus:Object.create(null), pro:Object.create(null)});
    const regions = {normal:byPlan(), degraded:byPlan()};
    const totals = byPlan();
    const paid = {total:0, normal:0, degraded:0, review:0, unknown:0, tiers:{}, regions:Object.create(null), normalRegions:Object.create(null), readyRegions:Object.create(null)};
    const add = (map, key) => { map[key] = (map[key] || 0) + 1; };
    let max = 0, maxLimited = 0, remainingFree = 0, remaining = 0, priced = 0, unpriced = 0, estimated = 0, limitUnknown = 0, normalTotal = 0, pending = 0;
    for (const a of accounts) {
      const tier = tierOf(a.plan), kind = tier === "plus" ? "plus" : /^pro/.test(tier) ? "pro" : "";
      const state = q.count_by === "verdict" ? (a.degraded == null ? "" : a.degraded ? "degraded" : "normal") : {0:"normal", 2:"degraded"}[a.channel] || "";
      if (q.count_by === "verdict" && a.degraded === null && a.channel) counts.untested++;
      const region = a.region || "";
      if (paidTier(tier)) {
        paid.total++;
        add(paid.tiers, tier);
        add(paid.regions, region);
        if (state === "normal") {
          paid.normal++;
          add(paid.normalRegions, region);
        } else if (state === "degraded") paid.degraded++;
        else if (q.count_by === "channel" && a.channel === "1") paid.review++;
        else paid.unknown++;
        if (a.ready) add(paid.readyRegions, region);
      }
      // Every account of this plan contributes to the local denominator, even without a verdict.
      if (kind) add(totals[kind], region);
      if (kind && state) { counts[state][kind]++; add(regions[state][kind], region); }
      if (a.channel !== "0") continue; // quota always follows the normal channel
      normalTotal++;
      const l = live[a.id], week = usage(a.id)?.seven_day;
      if (!l) { pending++; continue; }
      let cap = q.plan_quota[tier] || 0, source = "plan";
      const share = Number.isFinite(week?.utilization) ? week.utilization / 100 : l.used_7d;
      const cost = week?.window_stats?.cost;
      if (q.estimate && share > ESTIMATE_MIN && cost > 0) { cap = cost / share; source = "estimate"; estimated++; }
      if (!cap) { unpriced++; continue; }
      priced++; max += cap;
      let ceiling = 1;
      if (q.use_limit) { ceiling = l.available === false ? 0 : l.limit_7d; if (!l.limit_7d_known) limitUnknown++; }
      remaining += cap * Math.max(0, Math.min(1, ceiling) - Math.min(1, share || 0));
      remainingFree += cap * Math.max(0, 1 - Math.min(1, share || 0));
      maxLimited += cap * (q.use_limit ? Math.min(1, l.limit_7d || 1) : 1);
      void source;
    }
    return {counts, regions, totals, paid, max, maxLimited, remainingFree, remaining, priced, unpriced, estimated, limitUnknown, normalTotal, pending, cfg:q};
  }
  const percent = (count, total) => Math.round(count / total * 1000) / 10;
  function render(el, r, upgradeDays, planNotice = "") {
    const make = (tag, text, cls) => { const e = document.createElement(tag); if (text !== undefined) e.textContent = text; if (cls) e.className = cls; return e; };
    const item = (label, value, tone, title) => { const s = make("span", undefined, "qs-item" + (tone ? " " + tone : "")); s.append(make("small", label), make("strong", value)); if (title) s.title = title; return s; };
    const by = r.cfg.count_by === "verdict" ? "按状态时长的当前状态（与账号行「状态时长」一致，无记录不计）" : "按通道（0 正常 / 2 降智）";
    const quotaNote = [`按正常通道 ${r.normalTotal} 个账号计算`, r.priced ? `${r.priced} 个计入` : "",
      r.unpriced ? `${r.unpriced} 个套餐未设额度未计入` : "", r.estimated ? `${r.estimated} 个用真实预估（7 天已用 > 3%：7 天账号费用 ÷ 已用比例）` : "",
      r.pending ? `${r.pending} 个额度数据读取中` : "", r.cfg.use_limit ? "剩余算到各账号 7 天停调阈值，已停调或不可调度的算 0" + (r.limitUnknown ? `；${r.limitUnknown} 个阈值未读到，按 100%` : "") : "剩余 = 最大额度 ×（1 − 7 天已用）"].filter(Boolean).join("；");
    const noQuota = !r.priced;
    // Each rate is local to one region and plan. Keep zero matches visible.
    const count = (label, state, kind, tone) => {
      const b = make("button", undefined, "qs-item qs-toggle" + (tone ? " " + tone : ""));
      b.type = "button"; b.dataset.key = state + "." + kind;
      b.append(make("small", label), make("strong", String(r.counts[state][kind])), make("i", undefined, "qs-caret"));
      b.setAttribute("aria-haspopup", "dialog"); b.setAttribute("aria-expanded", "false");
      b.setAttribute("aria-label", `${label} ${r.counts[state][kind]} 个，点击查看各充值地区`);
      const totals = r.totals[kind], plan = kind === "plus" ? "Plus" : "Pro";
      b.regionData = {label, tone, total:r.counts[state][kind], base:Object.values(totals).reduce((a,b) => a+b, 0),
        groups:[{map:r.regions[state][kind], totals, unset:"未设置", status:state === "normal" ? "正常" : "降智"}],
        note:`分母为各地区全部 ${plan} 账号，含所有通道。分子${by}。`};
      b.addEventListener("click", e => { e.stopPropagation(); regionPop.toggle(b); });
      return b;
    };
    const paidBtn = (() => {
      const p = r.paid;
      const b = make("button", undefined, "qs-item qs-toggle qs-paid"); b.type = "button"; b.dataset.key = "paid";
      b.append(make("small", "付费账号"), make("strong", planNotice && !p.total ? "—" : String(p.total)), make("i", undefined, "qs-caret"));
      b.setAttribute("aria-haspopup", "dialog"); b.setAttribute("aria-expanded", "false");
      b.setAttribute("aria-label", `付费账号 ${planNotice && !p.total ? planNotice : p.total + " 个"}，点击查看总体、套餐分布和各充值地区正常率、存活率`);
      const tierMap = Object.fromEntries(tiers.filter(t => p.tiers[t]).map(t => [tierNames[t], p.tiers[t]]));
      b.regionData = {label:"付费账号", tone:"", total:p.total, overview:p, planNotice, groups:[
        {title:"按套餐", map:tierMap, keepOrder:true},
        {title:"按充值地区", map:p.normalRegions, totals:p.regions, unset:"未设置", status:"正常", ready:p.readyRegions, upgradeDays}],
        note:`总体正常率 = 正常数 ÷ 全部付费账号数。${r.cfg.count_by === "verdict" ? "按状态时长的当前状态统计" : "按通道统计（0 正常，2 降智）"}。存活率按同区连续正常 ≥ ${upgradeDays} 天的账号占比计算，天数跟随「可升级」。`};
      b.addEventListener("click", e => { e.stopPropagation(); regionPop.toggle(b); });
      return b;
    })();
    el.replaceChildren(
      paidBtn,
      count("正常 Plus", "normal", "plus", "green"), count("正常 Pro", "normal", "pro", "green"),
      count("降智 Plus", "degraded", "plus", "red"), count("降智 Pro", "degraded", "pro", "red"),
      make("span", undefined, "divider"),
      item(r.cfg.use_limit ? "不限最大额度" : "7 天最大额度", noQuota ? "未设置" : money(r.max), noQuota ? "muted" : "", noQuota ? "在「检测设置 → 批量设置 → 额度统计」按套餐填写 7 天额度" : `不计停调限制的 7 天总额度\n${quotaNote}`),
      ...(r.cfg.use_limit && !noQuota ? [item("按限制最大额度", money(r.maxLimited), "", `各账号 7 天额度 × 停调阈值之和（未读到阈值按 100%）\n${quotaNote}`)] : []),
      ...(r.cfg.use_limit && !noQuota ? [item("剩余可用（不限）", money(r.remainingFree), "", `不计停调限制的剩余 = 各账号 7 天额度 ×（1 − 7 天已用）之和，已停调或不可调度的账号也计入\n${quotaNote}`)] : []),
      item(r.cfg.use_limit ? "剩余可用（按限制）" : "剩余可用", noQuota ? "—" : money(r.remaining), "teal", quotaNote));
    el.hidden = false;
    regionPop.refresh(el);
  }
  // Popover listing accounts per 充值地区 for one header count. Survives the 4-second re-render.
  const regionPop = (() => {
    let pop, key = null, anchor = null, data = null;
    const make = (tag, text, cls) => { const e = document.createElement(tag); if (text !== undefined) e.textContent = text; if (cls) e.className = cls; return e; };
    function ensure() {
      if (pop) return pop;
      pop = make("div", undefined, "qs-pop"); pop.id = "qs-region-pop"; pop.setAttribute("role", "dialog"); pop.hidden = true;
      document.body.append(pop);
      document.addEventListener("pointerdown", e => { if (key && !pop.contains(e.target) && !anchor?.contains(e.target)) close(); });
      document.addEventListener("keydown", e => { if (e.key === "Escape" && key) { const a = anchor; close(); a?.focus(); } });
      addEventListener("resize", () => key && place());
      return pop;
    }
    function close() { key = null; data = null; anchor?.setAttribute("aria-expanded", "false"); anchor = null; if (pop) pop.hidden = true; }
    function place() {
      if (!anchor?.isConnected) return;
      const b = anchor.getBoundingClientRect(), gap = 6;
      pop.style.left = Math.max(8, Math.min(b.left, innerWidth - pop.offsetWidth - 8)) + "px";
      pop.style.top = (b.bottom + gap + pop.offsetHeight <= innerHeight ? b.bottom + gap : Math.max(8, b.top - gap - pop.offsetHeight)) + "px";
    }
    function paint() {
      const {label, tone, total, base, groups, note, overview, planNotice} = data;
      const head = make("div", undefined, "qs-pop-head");
      head.append(make("strong", label), make("span", planNotice && !total ? "—" : base == null ? `${total} 个账号` : `${total} / ${base} 个账号`, "qs-pop-total" + (tone ? " " + tone : "")));
      const parts = [head];
      if (planNotice) parts.push(make("p", planNotice, "qs-pop-empty"));
      if (overview && !(planNotice && !total)) {
        const row = make("div", undefined, "qs-overview");
        row.append(make("strong", "总体"));
        for (const [name, value, tone] of [
          ["正常", overview.normal, "normal"], ["降智", overview.degraded, "degraded"],
          ["正常率", total ? percent(overview.normal, total) + "%" : "—", "rate"]
        ]) {
          const item = make("span", name);
          item.append(make("b", String(value), tone));
          row.append(item);
        }
        parts.push(row);
        const other = [overview.review && `微降智 ${overview.review} 个`, overview.unknown && `未判定 ${overview.unknown} 个`].filter(Boolean);
        if (other.length) parts.push(make("div", other.join(" · ") + "，仅计入总数", "qs-overview-other"));
      }
      if (!(base ?? total)) {
        if (!planNotice) parts.push(make("p", "当前没有账号。", "qs-pop-empty"));
      }
      else for (const g of groups) {
        const map = g.map, all = g.totals || map;
        const matches = key => map[key] || 0;
        const named = Object.keys(all).filter(Boolean).map(k => [k, matches(k)]);
        const order = g.ready ? all : map;
        if (!g.keepOrder) named.sort(([x], [y]) => (order[y] || 0) - (order[x] || 0) || x.localeCompare(y, "zh-CN"));
        if (g.title && !g.totals) parts.push(make("div", g.title, "qs-pop-section"));
        const list = make("div", undefined, "qs-pop-list");
        if (g.totals) {
          list.classList.add("qs-rates");
          const header = make("div", undefined, "qs-pop-row qs-rate-head");
          header.append(make("span", g.title || "充值地区"), make("span"), make("span", g.status + " / 全部"), make("span", g.status + "率"));
          if (g.ready) {
            list.classList.add("qs-paid-rates");
            const survival = make("span", "存活率", "qs-survival-head");
            survival.append(make("span", `≥ ${g.upgradeDays} 天`));
            header.append(survival, make("span", "地区占比"));
          }
          list.append(header);
        }
        const row = (key, n) => {
          const muted = !key, name = key || g.unset;
          const denominator = g.totals ? all[key] : total;
          const pct = percent(n, denominator);
          const r = make("div", undefined, "qs-pop-row" + (muted ? " muted" : "")), bar = make("span", undefined, "qs-pop-bar"), fill = make("i");
          fill.style.width = pct + "%"; bar.append(fill);
          const value = g.totals ? `${n} / ${denominator}` : String(n);
          r.append(make("span", name, "qs-pop-name"), bar, make("strong", value), make("small", (g.totals ? pct : Math.round(n / denominator * 100)) + "%"));
          r.title = `${name} ${value} 个`;
          if (g.ready) {
            const ready = g.ready[key] || 0;
            const survival = make("span", undefined, "qs-survival");
            survival.append(make("span", `${ready} 个`), make("b", percent(ready, denominator) + "%"));
            r.append(survival, make("small", Math.round(denominator / total * 100) + "%"));
            r.title += `，连续正常 ≥ ${g.upgradeDays} 天 ${ready} / ${denominator} 个`;
          }
          list.append(r);
        };
        for (const [k, n] of named) row(k, n);
        if (g.unset && all[""]) row("", matches(""));
        parts.push(list);
      }
      if (base ?? total) parts.push(make("p", note, "qs-pop-note"));
      pop.replaceChildren(...parts); pop.setAttribute("aria-label", `${label} 分布`);
      if (tone) pop.dataset.tone = tone; else delete pop.dataset.tone;
    }
    function open(b, d) {
      ensure(); anchor?.setAttribute("aria-expanded", "false");
      const opening = key !== b.dataset.key;
      key = b.dataset.key; anchor = b; data = d; b.setAttribute("aria-expanded", "true");
      paint(); pop.hidden = false;
      if (opening) pop.scrollTop = 0;
      place();
    }
    return {
      toggle(b) { if (key === b.dataset.key) close(); else open(b, b.regionData); },
      // After a re-render: reattach to the new button and repaint with fresh numbers.
      refresh(el) {
        if (!key) return;
        const b = el.querySelector(`[data-key="${key}"]`);
        if (!b) { close(); return; }
        const focused = document.activeElement === anchor;
        open(b, b.regionData); if (focused) b.focus({preventScroll:true});
      },
      close,
    };
  })();
  function editor(container, draft, changed) {
    const make = (tag, text, cls) => { const e = document.createElement(tag); if (text !== undefined) e.textContent = text; if (cls) e.className = cls; return e; };
    const q = config(draft);
    const commit = () => { draft.quota_stats = q; changed(); };
    const box = make("section", undefined, "qs-settings");
    box.append(make("h3", "额度统计", "section-gap"), make("p", "页面顶部显示正常 / 降智的 Plus、Pro 账号数，以及正常通道的 7 天最大额度和剩余可用额度。只影响显示。", "field-hint"));
    const by = make("label", "账号划分"), select = make("select");
    select.setAttribute("aria-label", "额度统计账号划分");
    select.append(new Option("按通道（0 正常 / 2 降智）", "channel"), new Option("按状态时长（当前正常 / 降智）", "verdict"));
    select.value = q.count_by; select.addEventListener("change", () => { q.count_by = select.value; commit(); });
    by.append(select);
    const grid = make("div", undefined, "qs-grid");
    for (const t of tiers) {
      const label = make("label", tierNames[t] + " 7 天额度"), wrap = make("div", undefined, "input-unit"), input = make("input");
      input.type = "number"; input.min = "0"; input.step = "any"; input.inputMode = "decimal"; input.placeholder = "未设置";
      input.value = q.plan_quota[t] ?? ""; input.setAttribute("aria-label", `${tierNames[t]} 7 天额度`);
      input.addEventListener("input", () => { if (input.value === "") delete q.plan_quota[t]; else q.plan_quota[t] = Number(input.value); commit(); });
      wrap.append(input, make("span", "美元")); label.append(wrap); grid.append(label);
    }
    const check = (field, text, hint) => {
      const label = make("label", undefined, "check"), input = make("input");
      input.type = "checkbox"; input.checked = q[field]; input.setAttribute("aria-label", text);
      input.addEventListener("change", () => { q[field] = input.checked; commit(); });
      label.append(input, make("span", text));
      return [label, make("p", hint, "field-hint qs-check-hint")];
    };
    box.append(by, grid,
      ...check("estimate", "使用真实预估额度", "单个账号 7 天已用超过 3% 时，用「7 天账号费用 ÷ 已用比例」作为它的最大额度；不到 3% 或没有费用数据时仍用上面的套餐额度。"),
      ...check("use_limit", "按停调限制计算剩余", "剩余额度只算到每个账号的 7 天停调阈值（账号自己设置的优先，否则用原版运维设置的默认值）；已停调或不可调度的账号剩余算 0。"),
      make("p", "额度只统计正常通道（0）里的账号；未填额度的套餐不计入。账号数可选按通道，或按账号行「状态时长」的当前状态（正常 / 降智，按状态时间线的切换轮数判定；没有记录的不计）。", "field-hint"));
    container.append(box);
  }
  // Per-model concurrency order: models matching an earlier keyword come first
  // (keyword = a whole "-"-separated part, or a prefix like "gpt-6.2"); within one
  // keyword and for unmatched models, newer gpt versions first, then by name.
  const MODEL_ORDER_DEFAULT = ["astra","sol","terra","luna"];
  const modelOrderOf = c => Array.isArray(c?.model_order) ? c.model_order : MODEL_ORDER_DEFAULT;
  const escape = k => k.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  function sortModels(list, keys) {
    const tests = keys.map(k => new RegExp(`(^|-)${escape(k)}(-|$)`, "i"));
    const rank = name => { const i = tests.findIndex(t => t.test(name)); return i < 0 ? tests.length : i; };
    const version = name => (/^gpt-(\d+(?:\.\d+)*)/i.exec(name)?.[1] || "").split(".").filter(Boolean).map(Number);
    return [...list].sort((a, b) => {
      const d = rank(a.model) - rank(b.model);
      if (d) return d;
      const x = version(a.model), y = version(b.model);
      if (!x.length !== !y.length) return !x.length - !y.length;
      for (let i = 0; i < Math.max(x.length, y.length); i++) { const v = (y[i] || 0) - (x[i] || 0); if (v) return v; }
      return a.model.localeCompare(b.model);
    });
  }
  function validateModelOrder(c) {
    if (c.model_order == null) return;
    const list = c.model_order;
    if (!Array.isArray(list) || list.length > 30) throw Error("模型排序最多 30 个关键词。");
    if (list.some(k => !/^[a-z0-9][a-z0-9._-]{0,39}$/.test(k)) || new Set(list).size !== list.length) throw Error("模型排序：关键词须为 1–40 个小写字母、数字或 . _ -，且不能重复。");
  }
  function modelOrderEditor(container, draft, changed) {
    const make = (tag, text, cls) => { const e = document.createElement(tag); if (text !== undefined) e.textContent = text; if (cls) e.className = cls; return e; };
    const keys = [...modelOrderOf(draft)];
    const commit = () => { draft.model_order = [...keys]; changed(); };
    const box = make("section", undefined, "qs-settings model-order");
    box.append(make("h3", "模型排序", "section-gap"), make("p", "顶部并发「各模型剩余并发」按这里的顺序排列：包含靠前关键词的模型排在前面；同一关键词内和没匹配的模型按 gpt 版本从新到旧。关键词匹配模型名里用 - 分隔的一段（如 astra），也可填版本前缀（如 gpt-6.2）。", "field-hint"));
    const list = make("div", undefined, "model-order-list"), empty = make("p", "没有关键词：全部按版本从新到旧。", "field-hint");
    const addRow = make("div", undefined, "model-order-add"), input = make("input"), add = make("button", "添加", "model-order-add-button");
    input.placeholder = "如 astra、gpt-6.2"; input.maxLength = 40; input.setAttribute("aria-label", "新增模型排序关键词"); add.type = "button";
    const error = make("p", "", "field-hint model-order-error"); error.hidden = true;
    const reset = make("button", "恢复默认（astra、sol、terra、luna）", "text-button"); reset.type = "button";
    function render(focus) {
      list.replaceChildren(); empty.hidden = keys.length > 0;
      keys.forEach((k, index) => {
        const row = make("div", undefined, "bank-question model-order-row");
        row.append(make("span", String(index + 1), "model-order-index"), make("span", k, "model-order-name"));
        const del = make("button", "删除", "text-button danger-text"); del.type = "button"; del.setAttribute("aria-label", `删除关键词 ${k}`);
        del.addEventListener("click", () => { keys.splice(index, 1); render(); commit(); });
        const handle = make("button", undefined, "bank-drag-handle"); handle.type = "button";
        handle.disabled = keys.length < 2; handle.title = "拖动排序，也可用方向键上下移动";
        handle.setAttribute("aria-label", `调整顺序，第 ${index + 1} 个，${k}`); handle.setAttribute("aria-keyshortcuts", "ArrowUp ArrowDown");
        row.append(del, handle); list.append(row);
        root.monitorTesting?.enableDrag?.(list, handle, index, (target) => {
          if (target < 0 || target >= keys.length || target === index) return;
          keys.splice(target, 0, keys.splice(index, 1)[0]); render(target); commit();
        });
      });
      if (focus !== undefined) list.querySelectorAll(".bank-drag-handle")[focus]?.focus({preventScroll:true});
    }
    function addKey() {
      const k = input.value.trim().toLowerCase();
      error.hidden = true;
      if (!k) return;
      if (!/^[a-z0-9][a-z0-9._-]{0,39}$/.test(k)) { error.textContent = "只能用小写字母、数字或 . _ -。"; error.hidden = false; return; }
      if (keys.includes(k)) { error.textContent = `「${k}」已在列表中。`; error.hidden = false; return; }
      if (keys.length >= 30) { error.textContent = "最多 30 个关键词。"; error.hidden = false; return; }
      keys.push(k); input.value = ""; render(); commit();
    }
    add.addEventListener("click", addKey);
    input.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); addKey(); } });
    reset.addEventListener("click", () => { keys.splice(0, keys.length, ...MODEL_ORDER_DEFAULT); render(); commit(); });
    addRow.append(input, add, reset);
    box.append(list, empty, addRow, error);
    container.append(box);
    render();
  }
  // 充值地区 quick-pick list shared by account creation and editing. null = defaults.
  const REGION_DEFAULT = ["美区","菲区","智利","埃及","土区","印度","巴西","尼日利亚"];
  const regionOptionsOf = c => Array.isArray(c?.region_options) ? c.region_options : REGION_DEFAULT;
  const validRegion = r => typeof r === "string" && r === r.trim() && [...r].length >= 1 && [...r].length <= 20 && !/[\r\n\t]/.test(r);
  function regionChips(input, box, config) {
    const list = regionOptionsOf(config);
    box.hidden = !list.length;
    box.replaceChildren(...list.map(region => {
      const b = document.createElement("button");
      b.type = "button"; b.className = "region-chip"; b.textContent = region;
      b.disabled = input.disabled;
      b.addEventListener("click", () => {
        input.value = input.value.trim() === region ? "" : region;
        input.dispatchEvent(new Event("input", {bubbles:true}));
      });
      return b;
    }));
    // Keep keyboard focus on the selected button, including when toggling it off.
    input.oninput = () => {
      const current = input.value.trim();
      for (const b of box.children) b.setAttribute("aria-pressed", String(b.textContent === current));
    };
    input.oninput();
  }
  function validateRegionOptions(c) {
    if (c.region_options == null) return;
    const list = c.region_options;
    if (!Array.isArray(list) || list.length > 30) throw Error("充值地区选项最多 30 个。");
    if (list.some(r => !validRegion(r)) || new Set(list).size !== list.length) throw Error("充值地区选项：名称须为 1–20 个字符，且不能重复。");
  }
  // used: Map region -> account count, shown so deleting an option in use is not a surprise.
  function regionEditor(container, draft, changed, used = new Map()) {
    const make = (tag, text, cls) => { const e = document.createElement(tag); if (text !== undefined) e.textContent = text; if (cls) e.className = cls; return e; };
    const keys = [...regionOptionsOf(draft)];
    const commit = () => { draft.region_options = [...keys]; changed(); };
    const box = make("section", undefined, "qs-settings model-order region-options");
    box.append(make("h3", "充值地区选项", "section-gap"), make("p", "「添加账号」和「账号设置」按这里的顺序显示常用地区，也可以直接输入。删除选项会保留账号已设置的地区。", "field-hint"));
    const list = make("div", undefined, "model-order-list"), empty = make("p", "暂无选项，添加或编辑账号时可直接输入地区。", "field-hint");
    const addRow = make("div", undefined, "model-order-add"), input = make("input"), add = make("button", "添加", "model-order-add-button");
    input.placeholder = "如 哈萨克斯坦"; input.maxLength = 20; input.setAttribute("aria-label", "新增充值地区选项"); add.type = "button";
    const error = make("p", "", "field-hint model-order-error"); error.hidden = true;
    const reset = make("button", "恢复默认", "text-button"); reset.type = "button"; reset.title = REGION_DEFAULT.join("、");
    function render(focus) {
      list.replaceChildren(); empty.hidden = keys.length > 0;
      keys.forEach((k, index) => {
        const row = make("div", undefined, "bank-question model-order-row");
        const n = used.get(k) || 0;
        row.append(make("span", String(index + 1), "model-order-index"), make("span", k, "model-order-name"), make("span", n ? `${n} 个账号` : "", "meta region-used"));
        const del = make("button", "删除", "text-button danger-text"); del.type = "button"; del.setAttribute("aria-label", `删除地区 ${k}`);
        if (n) del.title = `${n} 个账号仍标为「${k}」，删除只移除快捷选项，账号的地区保留`;
        del.addEventListener("click", () => { keys.splice(index, 1); render(); commit(); });
        const handle = make("button", undefined, "bank-drag-handle"); handle.type = "button";
        handle.disabled = keys.length < 2; handle.title = "拖动排序，也可用方向键上下移动";
        handle.setAttribute("aria-label", `调整顺序，第 ${index + 1} 个，${k}`); handle.setAttribute("aria-keyshortcuts", "ArrowUp ArrowDown");
        row.append(del, handle); list.append(row);
        root.monitorTesting?.enableDrag?.(list, handle, index, (target) => {
          if (target < 0 || target >= keys.length || target === index) return;
          keys.splice(target, 0, keys.splice(index, 1)[0]); render(target); commit();
        });
      });
      if (focus !== undefined) list.querySelectorAll(".bank-drag-handle")[focus]?.focus({preventScroll:true});
    }
    function addKey() {
      const k = input.value.trim();
      error.hidden = true;
      if (!k) return;
      if (!validRegion(k)) { error.textContent = "名称须为 1–20 个字符。"; error.hidden = false; return; }
      if (keys.includes(k)) { error.textContent = `「${k}」已在列表中。`; error.hidden = false; return; }
      if (keys.length >= 30) { error.textContent = "最多 30 个地区。"; error.hidden = false; return; }
      keys.push(k); input.value = ""; render(); commit();
    }
    add.addEventListener("click", addKey);
    input.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); addKey(); } });
    reset.addEventListener("click", () => { keys.splice(0, keys.length, ...REGION_DEFAULT); render(); commit(); });
    addRow.append(input, add, reset);
    box.append(list, empty, addRow, error);
    container.append(box);
    render();
  }
  const api = {regionPop, REGION_DEFAULT, regionOptionsOf, regionChips, validRegion, validateRegionOptions, regionEditor, tierOf, paidTier, defaults, config, validate, compute, render, editor, money, ESTIMATE_MIN, sortModels, modelOrderOf, validateModelOrder, modelOrderEditor, MODEL_ORDER_DEFAULT};
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.monitorQuotaStats = api;
})(typeof window !== "undefined" ? window : globalThis);
