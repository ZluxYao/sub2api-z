"use strict";
// Whitelists and redirects share the host model_mapping field. Preview both before writing.
(() => {
  const node = (tag, text, cls) => { const e = document.createElement(tag); if (text !== undefined) e.textContent = text; if (cls) e.className = cls; return e; };
  const parse = text => [...new Set(String(text || "").split(/[\s,，]+/).map(s => s.trim()).filter(Boolean))];
  function validate(map) {
    for (const [plan, models] of Object.entries(map || {})) {
      if (models.length > 300) throw Error(`${plan}：最多 300 个模型`);
      for (const m of models) if (m.length > 128 || m.includes("*")) throw Error(`模型 ID「${m.slice(0, 40)}」无效：最长 128 字符，不能用 *`);
    }
  }
  function clean(map) {
    const out = {};
    for (const [k, v] of Object.entries(map || {})) if (v?.length) out[k] = [...v];
    return out;
  }
  function validateModels(draft) {
    validate(clean(draft.plan_models));
    const n = window.monitorNaming;
    for (const [key, rows] of Object.entries(draft.plan_mappings || {})) {
      const title = n.tierNames[n.keys.indexOf(key)], allowed = draft.plan_models?.[key] || [];
      if (!title || !Array.isArray(rows)) throw Error("套餐模型映射格式无效。");
      if (rows.length + allowed.length > 500) throw Error(title + "：白名单与映射合计最多 500 条。");
      const seen = new Set();
      for (const [i, {from, to}] of rows.entries()) {
        const prefix = title + " 映射 " + (i + 1) + "：";
        if (!from || !to) throw Error(prefix + "请填写请求模型和实际模型。");
        if (/\s/.test(from + to) || [from,to].some(v => new TextEncoder().encode(v).length > 200)) throw Error(prefix + "模型 ID 不能含空格或超过 200 字节。");
        if (to.includes("*") || (from.includes("*") && !/^[^*]+\*$/.test(from))) throw Error(prefix + "只有请求模型末尾可用 *。");
        if (from === to) throw Error(prefix + "同名模型请加入白名单。");
        if (allowed.includes(from)) throw Error(prefix + "请求模型已在白名单中，请先从白名单移除。");
        if (seen.has(from)) throw Error(prefix + "请求模型重复。");
        seen.add(from);
      }
    }
  }
  function mappingEditor(draft, changed) {
    const n = window.monitorNaming, box = node("div", undefined, "plan-mappings");
    const options = node("datalist"); options.id = "plan-mapping-options";
    for (const id of new Set([...catalog, ...Object.values(draft.plan_models).flat()])) options.append(new Option(id, id));
    box.append(options);
    n.keys.forEach((key, i) => {
      const name = n.tierNames[i], card = node("section", undefined, "plan-mapping-card");
      card.dataset.tier = key;
      const head = node("div", undefined, "plan-model-head"), count = node("small", "", "meta");
      const mode = node("select"), list = node("div"), add = node("button", "＋ 添加映射", "text-button");
      mode.setAttribute("aria-label", name + " 映射方式");
      mode.append(new Option("保留现有", "keep"), new Option("整组替换", "replace"), new Option("清空映射", "clear"));
      const initial = draft.plan_mappings?.[key];
      mode.value = !initial ? "keep" : initial.length ? "replace" : "clear";
      const rows = structuredClone(initial || []);
      add.type = "button"; add.setAttribute("aria-label", name + " 添加映射");
      head.append(node("strong", name), count, mode, add);
      card.append(head, list); box.append(card);
      function commit() {
        if (mode.value === "keep") {
          if (draft.plan_mappings) {
            delete draft.plan_mappings[key];
            if (!Object.keys(draft.plan_mappings).length) delete draft.plan_mappings;
          }
        } else {
          draft.plan_mappings ||= {};
          draft.plan_mappings[key] = mode.value === "clear" ? [] : rows.map(r => ({...r}));
        }
        changed();
      }
      function paint() {
        list.replaceChildren();
        count.textContent = mode.value === "replace" ? rows.length + " 条" : "";
        if (mode.value === "clear") list.append(node("p", "应用时删除该套餐所选账号的全部映射。", "field-hint danger-text"));
        if (mode.value !== "replace") return;
        rows.forEach((pair, j) => {
          const line = node("div", undefined, "model-map-row");
          for (const [field, label] of [["from","请求模型"],["to","实际模型"]]) {
            const input = node("input"); input.placeholder = label; input.value = pair[field];
            input.setAttribute("aria-label", name + " 映射 " + (j+1) + " " + label);
            input.setAttribute("list", options.id); input.autocomplete = "off"; input.spellcheck = false;
            input.addEventListener("input", () => { pair[field] = input.value.trim(); commit(); });
            if (field === "to") line.append(node("span", "→", "meta"));
            line.append(input);
          }
          const del = node("button", "×", "icon-button"); del.type = "button";
          del.setAttribute("aria-label", name + " 删除映射 " + (j+1));
          del.addEventListener("click", () => {
            rows.splice(j,1); if (!rows.length) mode.value = "keep";
            commit(); paint(); add.focus();
          });
          line.append(del); list.append(line);
        });
      }
      mode.addEventListener("change", () => {
        if (mode.value === "replace" && !rows.length) rows.push({from:"",to:""});
        commit(); paint();
      });
      add.addEventListener("click", () => {
        mode.value = "replace"; rows.push({from:"",to:""}); commit(); paint();
        list.lastChild.querySelector("input").focus();
      });
      paint();
    });
    return box;
  }
  function planOf(raw) {
    const n = window.monitorNaming;
    return n.aliases.get(String(raw || "").toLowerCase().replace(/[\s_-]+/g, "")) || "";
  }
  // Same OpenAI list as the original account editor (frontend useModelWhitelist.ts).
  const catalog = ["gpt-5.2","gpt-5.2-2025-12-11","gpt-5.2-chat-latest","gpt-5.2-pro","gpt-5.2-pro-2025-12-11",
    "gpt-5.6","gpt-5.6-sol","gpt-5.6-terra","gpt-5.6-luna",
    "gpt-6","gpt-6-astra","gpt-6.2-sol","gpt-6.2-astra","gpt-6.1-sol","gpt-6.1-terra","gpt-6-sol","gpt-6-luna",
    "gpt-5.5","gpt-5.4","gpt-5.4-mini","gpt-5.4-2026-03-05","gpt-5.3-codex-spark","codex-auto-review",
    "gpt-4o-audio-preview","gpt-4o-realtime-preview",
    "gpt-image-1","gpt-image-1.5","gpt-image-2","gpt-image-2.5-flare","gpt-image-2.5-sunburst","gpt-image-2.6-flare","gpt-image-2.6-sunburst"];
  let openPicker = null;
  document.addEventListener("click", e => { if (openPicker && !openPicker.el.contains(e.target)) openPicker.close(); });
  function modelPicker(title, get, onChange, emptyText = "未设置：一键应用时不改动该套餐的账号") {
    const el = node("div", undefined, "model-picker"), chips = node("div", undefined, "model-chips");
    const foot = node("button", undefined, "model-picker-foot"), footText = node("span"), chevron = node("span", "⌄", "model-chevron");
    foot.type = "button"; foot.setAttribute("aria-label", `${title} 模型选择`); foot.setAttribute("aria-expanded", "false"); foot.append(footText, chevron);
    const drop = node("div", undefined, "model-drop"), search = node("input"), list = node("div", undefined, "model-options");
    search.type = "search"; search.placeholder = "搜索模型，或输入模型 ID 回车添加…"; search.setAttribute("aria-label", `${title} 搜索模型`);
    drop.hidden = true; drop.append(search, list); el.append(chips, foot, drop);
    const api = {el, close() { drop.hidden = true; foot.setAttribute("aria-expanded", "false"); search.value = ""; if (openPicker === api) openPicker = null; }, set(v) { commit(v); }};
    function commit(v) { onChange([...new Set(v)]); paint(); }
    function paint() {
      const sel = get();
      chips.replaceChildren(...sel.map(m => { const c = node("span", undefined, "model-chip"), x = node("button", "×", "model-chip-x"); x.type = "button"; x.setAttribute("aria-label", "移除 " + m); x.addEventListener("click", e => { e.stopPropagation(); commit(get().filter(v => v !== m)); }); c.append(node("span", m, "model-chip-name"), x); return c; }));
      chips.hidden = !sel.length;
      footText.textContent = sel.length ? `${sel.length} 个模型` : emptyText;
      if (!drop.hidden) options();
    }
    function options() {
      const q = search.value.trim().toLowerCase(), sel = new Set(get());
      const all = [...new Set([...catalog, ...get()])].filter(m => m.toLowerCase().includes(q));
      const rows = all.map(m => { const r = node("label", undefined, "model-option"), c = node("input"); c.type = "checkbox"; c.checked = sel.has(m); c.addEventListener("change", () => commit(c.checked ? [...get(), m] : get().filter(v => v !== m))); r.append(c, node("span", m)); return r; });
      const typed = search.value.trim();
      if (typed && !all.includes(typed)) { const add = node("button", `添加自定义模型「${typed}」`, "model-option model-add"); add.type = "button"; add.addEventListener("click", addTyped); rows.unshift(add); }
      if (!rows.length) rows.push(node("p", "没有匹配的模型", "field-hint"));
      list.replaceChildren(...rows);
    }
    function addTyped() {
      const id = search.value.trim();
      if (!id) return;
      if (id.length > 128 || /[\s*]/.test(id)) { search.setCustomValidity("模型 ID 最长 128 字符，不能含空格或 *"); search.reportValidity?.(); return; }
      search.setCustomValidity(""); search.value = ""; commit([...get(), id]);
    }
    foot.addEventListener("click", () => { if (!drop.hidden) return api.close(); openPicker?.close(); openPicker = api; drop.hidden = false; foot.setAttribute("aria-expanded", "true"); options(); search.focus(); });
    search.addEventListener("input", () => { search.setCustomValidity(""); options(); });
    search.addEventListener("keydown", e => { if (e.key === "Enter") { e.preventDefault(); const exact = catalog.find(m => m === search.value.trim()); if (exact && !get().includes(exact)) { search.value = ""; commit([...get(), exact]); } else addTyped(); } if (e.key === "Escape") { e.stopPropagation(); api.close(); } });
    paint();
    return api;
  }
  const wsLabels = {off:"关闭（off）", ctx_pool:"上下文池（ctx_pool）", passthrough:"透传（passthrough）", http_bridge:"HTTP 桥接（http_bridge）", default:"未设置（跟随全局）"};
  function create({bridge, getDraft, changed, settingsChanged, saveModels, onApplied, scopeIDs}) {
    const $ = id => document.getElementById(id);
    let ws = null;
    function wsRender() {
      const target = $("ws-target").value, inScope = $("ws-range").value === "all" ? null : new Set(scopeIDs());
      const frag = document.createDocumentFragment(); let need = 0, same = 0, skip = 0, shown = 0;
      for (const a of ws.accounts) {
        if (inScope && !inScope.has(a.id)) continue;
        shown++;
        const line = node("label", undefined, "bulk-row"), check = node("input"), text = node("span");
        check.type = "checkbox"; check.dataset.id = a.id; a.check = check;
        text.append(node("small", `#${a.id}　${a.name}`));
        if (a.shadow) { skip++; check.disabled = true; text.append(node("strong", "影子账号，跟随母账号，跳过", "muted")); }
        else if (a.ws === target) { same++; check.disabled = true; text.append(node("strong", `已是 ${wsLabels[target]}`, "muted")); }
        else { need++; check.checked = ws.keep?.has(a.id) ?? true; const t = node("strong"); t.append(node("span", wsLabels[a.ws] || a.ws), node("span", "　→　"), node("span", wsLabels[target], "plan-add")); text.append(t); }
        if (a.result) text.append(a.result);
        check.addEventListener("change", wsCount);
        line.append(check, text); frag.append(line);
      }
      if (!shown) frag.append(node("p", "范围内没有 OpenAI OAuth 账号。", "field-hint"));
      $("ws-list").replaceChildren(frag);
      $("ws-scope").textContent = `范围内 ${shown} 个账号 · 需修改 ${need} · 已是目标 ${same} · 跳过 ${skip}`;
      wsCount();
    }
    const wsSelected = () => ws ? ws.accounts.filter(a => a.check?.checked && !a.check.disabled && a.check.isConnected) : [];
    function wsCount() { const k = wsSelected().length; $("ws-apply").textContent = `改为 ${wsLabels[$("ws-target").value]} · ${k} 个账号`; $("ws-apply").disabled = !k || ws?.running; if (!ws?.running && !ws?.done) $("ws-status").textContent = k ? "" : "没有需要修改的账号"; }
    async function wsOpen() {
      ws = {accounts:[], running:false};
      $("ws-dialog").showModal(); $("ws-list").replaceChildren(node("p", "正在读取账号…", "field-hint")); $("ws-apply").disabled = true; $("ws-status").textContent = "";
      try { ws.accounts = (await bridge.request("plan.accounts")).accounts; wsRender(); }
      catch (e) { $("ws-list").replaceChildren(node("p", "读取账号失败：" + e.message, "field-hint danger-text")); }
    }
    async function wsApplyAll() {
      const rows = wsSelected(), mode = $("ws-target").value; if (!rows.length || ws.running) return;
      ws.running = true; wsCount(); $("ws-status").textContent = "正在提交…";
      try {
        const r = await bridge.request("ws.apply", {account_ids:rows.map(a => a.id), mode});
        let ok = 0, bad = 0;
        for (const a of rows) { const err = r.failed[a.id]; if (err) { bad++; a.result = node("em", "　失败：" + err, "danger-text"); } else { ok++; a.ws = mode; a.result = node("em", "　已修改", "plan-add"); } }
        ws.done = true; ws.keep = new Set(); wsRender();
        $("ws-status").textContent = `已修改 ${ok} 个，失败 ${bad} 个。原版后台立即生效。`;
      } catch (e) { $("ws-status").textContent = "提交失败，未确认任何修改：" + e.message; }
      finally { ws.running = false; wsCount(); }
    }
    $("ws-target").addEventListener("change", () => { if (ws) { ws.done = false; ws.keep = null; for (const a of ws.accounts) a.result = null; wsRender(); } });
    $("ws-range").addEventListener("change", () => { if (ws) wsRender(); });
    $("ws-all").addEventListener("click", () => { for (const a of ws?.accounts || []) if (a.check && !a.check.disabled) a.check.checked = true; wsCount(); });
    $("ws-none").addEventListener("click", () => { for (const a of ws?.accounts || []) if (a.check && !a.check.disabled) a.check.checked = false; wsCount(); });
    $("ws-apply").addEventListener("click", wsApplyAll);
    $("ws-close").addEventListener("click", () => { if (!ws?.running) { $("ws-dialog").close(); if (ws?.done) onApplied?.(); } });
    $("ws-dialog").addEventListener("cancel", e => { if (ws?.running) e.preventDefault(); });
    const protPresetLabel = key => {
      const g = window.monitorProtectionGlobal?.get?.();
      const formatTier = (k, name, fallback) => {
        const t = g?.[k];
        if (!t) return `${name}（${fallback}）`;
        if (!t.max_sessions && !t.base_rpm) return `${name} 无上限（${t.recommended_concurrency > 0 ? `${t.recommended_concurrency}并发 / ` : ""}不限会话与RPM）`;
        return `${name} 保号（${t.recommended_concurrency > 0 ? `${t.recommended_concurrency}并发` : "并发不限"} / ${t.max_sessions || "不限"}会话 / ${t.base_rpm || "不限"}RPM）`;
      };
      if (key === "plus") return formatTier("plus", "Plus", "1并发 / 2会话 / 20RPM");
      if (key === "team") return formatTier("team", "Team", "不限会话与RPM");
      if (key === "pro") return formatTier("pro", "Pro", "4并发 / 5会话 / 40RPM");
      if (key === "pro500") return formatTier("pro500", "Pro 500", "6并发 / 8会话 / 60RPM");
      if (key === "burst") return "Team 速刷（50并发 / 不限）";
      return "恢复套餐自动预设";
    };
    function syncProtTargetLabels() {
      const sel = $("protection-target");
      if (!sel) return;
      for (const opt of sel.options) {
        if (["plus", "team", "pro", "pro500"].includes(opt.value)) opt.textContent = protPresetLabel(opt.value);
      }
    }
    const describeProt = a => {
      const p = a.protection;
      if (!p) return `并发 ${a.concurrency || 0}`;
      if (p.global_enabled === false || p.max_sessions_source === "global_disabled" || p.base_rpm_source === "global_disabled") {
        return `并发 ${a.concurrency} · 护栏全局已关`;
      }
      if (!p.max_sessions && !p.base_rpm) {
        if (p.max_sessions_source === "burst" || p.max_sessions_source === "disabled") return `并发 ${a.concurrency} · 速刷免限`;
        return `并发 ${a.concurrency} · 预设无上限`;
      }
      const tag = p.max_sessions_source === "manual" || p.base_rpm_source === "manual" ? "手动" : "预设";
      return `并发 ${a.concurrency} · 会话 ${p.max_sessions || "不限"} · RPM ${p.base_rpm || "不限"}（${tag}）`;
    };
    let protBulk = null;
    function protRender() {
      syncProtTargetLabels();
      const target = $("protection-target").value, inScope = $("protection-range").value === "all" ? null : new Set(scopeIDs());
      const frag = document.createDocumentFragment(); let need = 0, skip = 0, shown = 0;
      for (const a of protBulk.accounts) {
        if (inScope && !inScope.has(a.id)) continue;
        shown++;
        const line = node("label", undefined, "bulk-row"), check = node("input"), text = node("span");
        check.type = "checkbox"; check.dataset.id = a.id; a.protCheck = check;
        text.append(node("small", `#${a.id}　${a.name}`));
        if (a.shadow) { skip++; check.disabled = true; text.append(node("strong", "影子账号，跟随母账号，跳过", "muted")); }
        else {
          need++; check.checked = protBulk.keep ? protBulk.keep.has(a.id) : true;
          const t = node("strong");
          t.append(node("span", describeProt(a)), node("span", "　→　"), node("span", protPresetLabel(target), "plan-add"));
          text.append(t);
        }
        if (a.protResult) text.append(a.protResult);
        check.addEventListener("change", protCount);
        line.append(check, text); frag.append(line);
      }
      if (!shown) frag.append(node("p", "范围内没有 OpenAI OAuth 账号。", "field-hint"));
      $("protection-list").replaceChildren(frag);
      $("protection-scope").textContent = `范围内 ${shown} 个账号 · 可修改 ${need} · 跳过 ${skip}`;
      protCount();
    }
    const protSelected = () => protBulk ? protBulk.accounts.filter(a => a.protCheck?.checked && !a.protCheck.disabled && a.protCheck.isConnected) : [];
    function protCount() {
      const k = protSelected().length;
      $("protection-apply").textContent = `应用到 ${k} 个账号`;
      $("protection-apply").disabled = !k || protBulk?.running;
      if (!protBulk?.running && !protBulk?.done) $("protection-status").textContent = k ? "" : "请先勾选要修改的账号";
    }
    async function protOpen() {
      protBulk = {accounts:[], running:false};
      $("protection-dialog").showModal(); $("protection-list").replaceChildren(node("p", "正在读取账号…", "field-hint")); $("protection-apply").disabled = true; $("protection-status").textContent = "";
      try { protBulk.accounts = (await bridge.request("plan.accounts")).accounts; protRender(); }
      catch (e) { $("protection-list").replaceChildren(node("p", "读取账号失败：" + e.message, "field-hint danger-text")); }
    }
    async function protApplyAll() {
      const rows = protSelected(), preset = $("protection-target").value; if (!rows.length || protBulk.running) return;
      protBulk.running = true; protCount(); $("protection-status").textContent = "正在提交…";
      try {
        const r = await bridge.request("protection.apply", {account_ids:rows.map(a => a.id), preset});
        let ok = 0, bad = 0;
        for (const a of rows) {
          const err = r.failed?.[a.id];
          if (err) { bad++; a.protResult = node("em", "　失败：" + err, "danger-text"); }
          else { ok++; a.protResult = node("em", "　已更新", "plan-add"); }
        }
        protBulk.done = true; protBulk.keep = new Set(); protRender();
        $("protection-status").textContent = `已修改 ${ok} 个，失败 ${bad} 个。原版后台立即生效。`;
      } catch (e) { $("protection-status").textContent = "提交失败：" + e.message; }
      finally { protBulk.running = false; protCount(); }
    }
    $("protection-target")?.addEventListener("change", () => { if (protBulk) { protBulk.done = false; protBulk.keep = null; for (const a of protBulk.accounts) a.protResult = null; protRender(); } });
    $("protection-range")?.addEventListener("change", () => { if (protBulk) protRender(); });
    $("protection-all")?.addEventListener("click", () => { for (const a of protBulk?.accounts || []) if (a.protCheck && !a.protCheck.disabled) a.protCheck.checked = true; protCount(); });
    $("protection-none")?.addEventListener("click", () => { for (const a of protBulk?.accounts || []) if (a.protCheck && !a.protCheck.disabled) a.protCheck.checked = false; protCount(); });
    $("protection-apply")?.addEventListener("click", protApplyAll);
    $("protection-close")?.addEventListener("click", () => { if (!protBulk?.running) { $("protection-dialog").close(); if (protBulk?.done) onApplied?.(); } });
    $("protection-dialog")?.addEventListener("cancel", e => { if (protBulk?.running) e.preventDefault(); });
    const n = window.monitorNaming;
    let session = null;
    function editor(container) {
      const draft = getDraft();
      draft.plan_models = clean(draft.plan_models);
      const grid = node("div", undefined, "plan-model-grid");
      n.keys.forEach((key, i) => {
        const field = node("div", undefined, "plan-model-field"), head = node("div", undefined, "plan-model-head");
        const count = node("small", "", "meta");
        const picker = modelPicker(n.tierNames[i], () => draft.plan_models[key] || [], list => {
          if (list.length) draft.plan_models[key] = list; else delete draft.plan_models[key];
          count.textContent = list.length ? `${list.length} 个模型` : "未设置"; changed();
        });
        count.textContent = (draft.plan_models[key] || []).length ? `${draft.plan_models[key].length} 个模型` : "未设置";
        const fill = node("button", "读取现有", "text-button"); fill.type = "button"; fill.title = "选中该套餐账号当前白名单的并集";
        fill.addEventListener("click", async () => {
          fill.disabled = true;
          try {
            const {accounts} = await bridge.request("plan.accounts");
            const set = new Set();
            for (const a of accounts) if (!a.shadow && planOf(a.plan) === key) a.allowed.forEach(m => set.add(m));
            if (!set.size) { count.textContent = "该套餐账号都没有白名单"; return; }
            picker.set([...set].sort());
          } catch (e) { count.textContent = "读取失败：" + e.message; }
          finally { fill.disabled = false; }
        });
        head.append(node("strong", n.tierNames[i]), count, fill);
        field.append(head, picker.el); grid.append(field);
      });
      const tabs = node("div", undefined, "model-mode"), white = node("button","模型白名单"), map = node("button","模型映射");
      white.type = map.type = "button"; map.id = "plan-mapping-tab"; white.id = "plan-whitelist-tab";
      tabs.append(white, map);
      const hint = node("p", "", "field-hint"), mappings = mappingEditor(draft, changed);
      function switchTab(showMap) {
        openPicker?.close();
        white.setAttribute("aria-pressed", String(!showMap)); map.setAttribute("aria-pressed", String(showMap));
        grid.hidden = showMap; mappings.hidden = !showMap;
        hint.textContent = showMap
          ? "请求模型 → 实际模型。请求模型末尾可用 *。整组替换会删除未列出的旧映射，应用前可逐条核对。"
          : "可搜索、勾选或输入模型 ID 后回车添加。应用时替换白名单，未设置的保持原样。账号已有同名映射时，可在预览里改用白名单。";
      }
      white.onclick = () => switchTab(false); map.onclick = () => switchTab(true); switchTab(false);
      const wsButton = node("button", "批量修改 WS mode…"); wsButton.type = "button"; wsButton.id = "ws-open"; wsButton.addEventListener("click", wsOpen);
      const protGlobalButton = node("button", "全局保号护栏设置（开关 & 默认阈值）…"); protGlobalButton.type = "button"; protGlobalButton.id = "protection-global-open-from-settings"; protGlobalButton.addEventListener("click", () => window.monitorProtectionGlobal?.open?.());
      const protButton = node("button", "批量设置保号 / 速刷预设…"); protButton.type = "button"; protButton.id = "protection-open"; protButton.addEventListener("click", protOpen);
      const protActions = node("div", undefined, "prot-inline-actions"); protActions.append(protGlobalButton, protButton);
      const open = node("button", "按套餐应用（模型 + 优先级）…"); open.type = "button"; open.id = "plan-models-open";
      open.addEventListener("click", preview);
      container.replaceChildren(
        node("h3", "套餐模型"), tabs, hint, grid, mappings, open,
        node("p", "套餐优先级在预览窗口里设置（每个套餐一个值，账号可单独设为「手动优先级」不跟随）。套餐按账号的官方套餐识别；影子账号和套餐未识别的账号不会修改。写入使用原版账号接口，需要时会要求二次验证。主页面顶部「按套餐应用」可直接打开。", "field-hint"),
        node("h3", "OpenAI OAuth 保号 / 速刷护栏", "section-gap"),
        node("p", "全局一键开启/关闭保号护栏并自定义 Plus / Team / Pro / Pro 500 四档默认并发、活跃会话与严格 RPM；或将多个账号批量设为指定预设、Team 50 并发速刷放开模式与恢复套餐自动预设。", "field-hint"),
        protActions,
        node("h3", "WS mode", "section-gap"),
        node("p", "一次把多个 OpenAI OAuth 账号的 WS mode 改成关闭 / 上下文池 / 透传 / HTTP 桥接，与原版账号编辑里的同一设置。预览后提交，只改这一项，账号其他设置不变。", "field-hint"),
        wsButton);
    }
    const validPrio = p => Number.isSafeInteger(p) && p >= 1 && p <= 100000;
    const sortIDs = set => [...set].sort((x, y) => x - y);
    function recompute() {
      for (const row of session.rows) {
        Object.assign(row, {reason:"", added:[], removed:[], collisions:[], modelChange:false, prioTarget:null, prioChange:false, manual:session.manual.has(row.id)});
        if (row.shadow) { row.reason = "影子账号，跟随母账号，跳过"; continue; }
        if (!row.tier) { row.reason = "套餐未识别，跳过"; continue; }
        const allowed = session.models[row.tier], rules = session.mappings[row.tier], p = session.prio[row.tier];
        row.mapDiff = [];
        row.target = row.allowed;
        row.nextMap = row.mapped;
        row.modelNote = "";
        if (allowed || rules) {
          if (row.disabled) row.modelNote = "自动透传未开启模型过滤，跳过模型设置";
          else {
            // Work on a copy: row.mapped is the original value checked again at write time.
            const next = rules ? Object.fromEntries(rules.map(r => [r.from, r.to])) : {...row.mapped};
            if (!rules && allowed) {
              row.collisions = allowed.filter(id => Object.hasOwn(next, id));
              if (session.preferWhitelist) {
                for (const id of row.collisions) delete next[id];
              } else if (row.collisions.length) {
                row.modelNote = "保留同名映射，未加入白名单：" + row.collisions.join("、");
              }
            }
            row.target = (allowed || row.allowed).filter(id => !Object.hasOwn(next,id));
            row.nextMap = next;
            if (row.target.length + Object.keys(next).length > 500) {
              row.collisions = []; row.reason = "白名单与映射合计超过 500 条，跳过"; continue;
            }
            row.added = row.target.filter(id => !row.allowed.includes(id));
            row.removed = row.allowed.filter(id => !row.target.includes(id));
            for (const [from,to] of Object.entries(row.mapped)) {
              if (!Object.hasOwn(next,from)) row.mapDiff.push(["plan-remove", `删除映射　${from} → ${to}`]);
              else if (next[from] !== to) row.mapDiff.push(["", `修改映射　${from} → ${to}　改为　${from} → ${next[from]}`]);
            }
            for (const [from,to] of Object.entries(next)) {
              if (!Object.hasOwn(row.mapped,from)) row.mapDiff.push(["plan-add", `新增映射　${from} → ${to}`]);
            }
            row.modelChange = !!(row.added.length || row.removed.length || row.mapDiff.length);
          }
        }
        if (validPrio(p)) { row.prioTarget = p; row.prioChange = !row.manual && row.priority !== p; }
        if (!allowed && !rules && p === undefined) row.reason = "该套餐未设置模型和优先级，不改动";
        if (row.disabled && (allowed || rules) && p === undefined) row.reason = row.modelNote;
      }
    }
    function prioBar() {
      const bar = $("plan-prio"), grid = node("div", undefined, "plan-prio-grid");
      n.keys.forEach((key, i) => {
        const label = node("label", n.tierNames[i]), input = node("input");
        input.type = "number"; input.min = "1"; input.max = "100000"; input.step = "1"; input.placeholder = "不改";
        input.value = session.prio[key] ?? ""; input.setAttribute("aria-label", `${n.tierNames[i]} 优先级`);
        input.addEventListener("input", () => { const v = input.value.trim(); if (v === "") delete session.prio[key]; else session.prio[key] = Number(v); recompute(); render(); });
        label.append(input); grid.append(label);
      });
      bar.replaceChildren(node("div", undefined, "plan-prio-head"), grid);
      bar.firstChild.append(node("strong", "套餐优先级"), node("span", "留空＝不改 · 数值越小越优先使用 · 设为「手动优先级」的账号保持自己的值", "meta"));
    }
    function renderConflicts() {
      const box = $("plan-conflicts");
      const rows = session.rows.filter(row => row.collisions.length);
      box.hidden = !rows.length;
      if (!rows.length) return;
      const total = rows.reduce((n, row) => n + row.collisions.length, 0);
      $("plan-conflict-title").textContent = `${rows.length} 个账号有 ${total} 条映射与套餐白名单同名`;
      $("plan-conflict-hint").textContent = session.preferWhitelist
        ? "提交时移除勾选账号的同名映射，保留其他映射。"
        : "当前保留原映射。改用白名单后，可在下方勾选要修改的账号。";
      $("plan-conflict-action").textContent = session.preferWhitelist ? "保留原映射" : "改用白名单";
    }
    $("plan-conflict-action").addEventListener("click", () => {
      if (!session || session.running) return;
      session.preferWhitelist = !session.preferWhitelist;
      recompute(); render();
      $("plan-list").parentElement.scrollTop = 0;
    });
    function render() {
      renderConflicts();
      const list = $("plan-list"), frag = document.createDocumentFragment();
      let change = 0, same = 0, skip = 0, conflicts = 0;
      const rank = row => {
        if (row.reason) return 4;
        if (row.modelChange || row.prioChange) return row.collisions.length ? 0 : 1;
        return row.collisions.length ? 2 : 3;
      };
      for (const row of [...session.rows].sort((a,b) => rank(a) - rank(b))) {
        const line = node("label", undefined, "bulk-row"), check = node("input"), text = node("span");
        check.type = "checkbox"; row.check = check; row.text = text;
        const tier = row.tier ? n.tierNames[n.keys.indexOf(row.tier)] : "";
        text.append(node("small", `#${row.id}　${row.name}　${tier || row.plan || "套餐未知"}`));
        if (row.reason) { skip++; check.disabled = true; text.append(node("strong", row.reason, "muted")); }
        else {
          const changed = row.modelChange || row.prioChange;
          if (changed) { change++; check.checked = !session.unchecked.has(row.id); } else {
            if (row.collisions.length) conflicts++; else same++;
            check.disabled = true;
          }
          const diff = node("strong");
          if (row.added.length || row.removed.length) {
            diff.append(node("span", `白名单 → ${row.target.length} 个`));
            if (row.added.length) diff.append(node("span", `　+${row.added.length}：${row.added.join("、")}`, "plan-add"));
            if (row.removed.length) diff.append(node("span", `　−${row.removed.length}：${row.removed.join("、")}`, "plan-remove"));
          } else diff.append(node("span", `白名单不变（${row.allowed.length} 个）`, "muted"));
          if (row.modelNote) diff.append(node("span", row.modelNote, "mapping-change plan-remove"));
          for (const [tone, label] of row.mapDiff) diff.append(node("span", label, "mapping-change " + tone));
          if (!row.mapDiff.length) diff.append(node("span", `　映射不变（${Object.keys(row.mapped).length} 条）`, "muted"));
          if (row.modelChange && !row.allowed.length && !Object.keys(row.mapped).length)
            diff.append(node("span", "原来没有白名单或映射，应用后仅允许列出的请求模型", "mapping-change plan-remove"));
          if (row.modelChange && !row.target.length && !Object.keys(row.nextMap).length)
            diff.append(node("span", "应用后将不限制模型", "mapping-change plan-remove"));
          const cur = Number.isSafeInteger(row.priority) ? String(row.priority) : "未知";
          const prio = node("span", undefined, "plan-prio-diff");
          if (row.prioChange) prio.append(node("span", `优先级 ${cur} → `), node("span", String(row.prioTarget), "plan-add"));
          else prio.append(node("span", `优先级 ${cur}` + (row.manual ? "（手动，不跟随套餐）" : row.prioTarget !== null ? "（已符合）" : "（不改）"), "muted"));
          const mode = node("button", row.manual ? "手动优先级" : "自动优先级", "text-button prio-mode"); mode.type = "button";
          mode.dataset.manual = String(row.manual); mode.setAttribute("aria-pressed", String(row.manual));
          mode.title = row.manual ? "点击改为自动：跟随套餐优先级" : "点击改为手动：保持该账号自己的优先级，套餐优先级不改它";
          mode.addEventListener("click", e => { e.preventDefault(); if (session.running) return; if (session.manual.has(row.id)) session.manual.delete(row.id); else session.manual.add(row.id); row.status = null; recompute(); render(); });
          prio.append(mode);
          text.append(diff, prio);
        }
        check.addEventListener("change", () => { if (check.checked) session.unchecked.delete(row.id); else session.unchecked.add(row.id); count(); });
        line.append(check, text); frag.append(line);
        if (row.status) text.append(row.status);
      }
      if (!session.rows.length) frag.append(node("p", "没有 OpenAI OAuth 账号。", "field-hint"));
      list.replaceChildren(frag);
      $("plan-scope").textContent = `共 ${session.rows.length} 个账号 · 需修改 ${change}${conflicts ? ` · 仅同名冲突 ${conflicts}` : ""} · 已符合 ${same} · 跳过 ${skip} · 手动优先级 ${session.manual.size}`;
      $("plan-selection").hidden = change < 2;
      count();
    }
    function selected() { return session.rows.filter(r => r.check?.checked && !r.check.disabled); }
    $("plan-selection").addEventListener("click", () => {
      if (!session || session.running) return;
      const select = !selected().length;
      for (const row of session.rows) {
        if (row.check.disabled) continue;
        row.check.checked = select;
        if (select) session.unchecked.delete(row.id); else session.unchecked.add(row.id);
      }
      count();
    });
    const settings = () => ({
      plan_models:session.models, plan_mappings:session.mappings,
      plan_priority:{...session.prio}, priority_manual_ids:sortIDs(session.manual)
    });
    function count() {
      const chosen = selected();
      const removed = chosen.reduce((sum, row) => sum + row.mapDiff.filter(([tone]) => tone === "plan-remove").length, 0);
      const k = chosen.length, b = $("plan-apply"), bad = Object.values(session.prio).some(p => !validPrio(p));
      const kept = !session.preferWhitelist && session.rows.some(row => row.collisions.length);
      $("plan-selection").textContent = k ? "取消选择" : "全选需修改";
      $("plan-selection").disabled = session.running;
      b.textContent = bad ? "优先级需为 1–100000 的整数" : k ? `保存设置并应用到 ${k} 个账号` : "仅保存设置";
      const dirty = !k && settingsChanged(settings());
      b.disabled = bad || session.running || (!k && !dirty);
      if (!session.running) {
        const status = k ? `已选 ${k} 个账号` + (removed ? `，将删除 ${removed} 条映射` : "")
          : dirty ? "未选择账号，可只保存设置" : kept ? "点「改用白名单」处理同名映射"
          : session.rows.some(row => row.modelChange || row.prioChange) ? "请选择要修改的账号" : "没有需要修改的账号";
        $("plan-status").textContent = bad ? "" : status;
      }
    }
    async function preview() {
      const draft = getDraft(), models = clean(draft.plan_models);
      try { validateModels(draft); } catch (e) { $("settings-error").hidden = false; $("settings-error").textContent = e.message; return; }
      const prio = {...(draft.plan_priority || {})}, manual = new Set(draft.priority_manual_ids || []);
      session = {models, preferWhitelist:false, mappings:structuredClone(draft.plan_mappings || {}), prio, manual, unchecked:new Set(), rows:[], running:false};
      const current = session;
      $("plan-selection").hidden = true;
      $("plan-conflicts").hidden = true;
      $("plan-scope").textContent = "读取账号后请核对模型和优先级变化";
      $("plan-prio").inert = true;
      $("plan-dialog").showModal(); prioBar(); $("plan-list").replaceChildren(node("p", "正在读取账号…", "field-hint")); $("plan-apply").disabled = true; $("plan-status").textContent = "";
      try {
        const {accounts} = await bridge.request("plan.accounts");
        if (session !== current) return;
        $("plan-prio").inert = false;
        session.rows = accounts.map(a => ({mapped:{}, ...a, tier:planOf(a.plan)}))
          .sort((x, y) => (!!(x.shadow || !x.tier) - !!(y.shadow || !y.tier)) || (n.keys.indexOf(x.tier) - n.keys.indexOf(y.tier)) || x.id - y.id);
        recompute(); render();
      } catch (e) { if (session === current) $("plan-list").replaceChildren(node("p", "读取账号失败：" + e.message, "field-hint danger-text")); }
    }
    async function apply() {
      const rows = selected(); if (session.running) return;
      function running(value) {
        session.running = value; $("plan-conflict-action").disabled = value; $("plan-prio").inert = value; $("plan-list").inert = value;
        $("plan-close").disabled = value; count();
      }
      running(true);
      $("plan-status").textContent = "正在保存设置…";
      try { await saveModels(settings()); }
      catch (e) { running(false); $("plan-status").textContent = "保存设置失败，未修改任何账号：" + e.message; return; }
      if (rows.length) $("plan-status").textContent = "正在应用到所选账号…";
      const errs = new Map(), mark = (row, text, cls) => { row.status?.remove(); row.status = node("em", text, cls); row.text.append(row.status); };
      let cancelled = false;
      const modelWrites = new Set();
      for (const row of rows) {
        row.check.disabled = true;
        if (!row.modelChange) continue;
        mark(row, "　正在写入…", "meta");
        try {
          await bridge.request("plan.apply", {account_id:row.id, plan:row.plan, models:row.target, expected:row.allowed,
            mapped:row.nextMap, expectedMapped:row.mapped});
          modelWrites.add(row.id); row.allowed = [...row.target]; row.mapped = {...row.nextMap};
        } catch (e) { errs.set(row.id, e.message); if (e.cancelled) { cancelled = true; break; } }
      }
      const groups = new Map();
      if (!cancelled) for (const row of rows) if (row.prioChange && !errs.has(row.id)) groups.set(row.prioTarget, [...(groups.get(row.prioTarget) || []), row]);
      for (const [p, list] of groups) {
        try {
          const r = await bridge.request("priority.apply", {account_ids:list.map(x => x.id), priority:p});
          for (const row of list) { if (r.failed[row.id]) errs.set(row.id, "优先级：" + r.failed[row.id]); else row.priority = p; }
        } catch (e) { for (const row of list) errs.set(row.id, "优先级：" + e.message); if (e.cancelled) { cancelled = true; break; } }
      }
      let ok = 0, failed = 0, skipped = 0;
      for (const row of rows) {
        const modelDone = modelWrites.has(row.id);
        const pendingPriority = row.prioChange && row.priority !== row.prioTarget;
        if (errs.has(row.id)) {
          failed++;
          const message = errs.get(row.id);
          mark(row, (modelDone ? "模型已更新，" : "") + "失败：" + message, "danger-text");
        } else if (pendingPriority || (row.modelChange && !modelDone)) {
          skipped++; mark(row, modelDone ? "模型已更新，优先级未执行" : "未执行", "muted");
        } else { ok++; mark(row, "已更新", "plan-add"); }
      }
      running(false);
      recompute(); render();
      const kept = session.preferWhitelist ? 0 : session.rows.filter(row => row.collisions.length).length;
      $("plan-status").textContent = `设置已保存，已修改 ${ok} 个账号，失败 ${failed} 个` +
        (cancelled ? `（已取消二次验证，${skipped} 个未完成）` : "") + (kept ? `，${kept} 个账号保留同名映射` : "");
      if (failed) $("plan-list").querySelector(".danger-text")?.closest("label")?.scrollIntoView?.({block:"start"});
      onApplied?.();
    }
    $("plan-apply").addEventListener("click", apply);
    $("plan-close").addEventListener("click", () => { if (!session?.running) $("plan-dialog").close(); });
    $("plan-dialog").addEventListener("cancel", e => { if (session?.running) e.preventDefault(); });
    return {editor, preview, validate:() => validateModels(getDraft())};
  }
  window.monitorPlanModels = {create, parse, planOf, clean, catalog, modelPicker};
})();
