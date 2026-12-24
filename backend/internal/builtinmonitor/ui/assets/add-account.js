"use strict";
// 「添加账号」: one button on the main toolbar. One form with the original OpenAI OAuth
// create fields, authorization at the bottom, defaults from the settings, automatic
// name by the naming rule and models by the plan model list.
(function (root) {
  const make = (tag, text, cls) => { const e = document.createElement(tag); if (text !== undefined) e.textContent = text; if (cls) e.className = cls; return e; };
  // Defaults match sub2api-z OAuth defaults (concurrency 10, priority 1, rate 1, WS ctx_pool, auto pause on expiry).
  const defaults = () => ({group_ids:[], proxy_id:0, concurrency:10, priority:1, priority_by_plan:true, rate_multiplier:1, ws_mode:"ctx_pool", auto_pause_on_expired:true, auto_name:true, plan_models:true, fingerprint_mode:"", fingerprint_platform:"", fingerprint_template_id:""});
  const config = c => ({...defaults(), ...(c?.add_account || {}), group_ids:[...(c?.add_account?.group_ids || [])]});
  const wsModes = {off:"关闭", ctx_pool:"上下文池", passthrough:"透传", http_bridge:"HTTP 桥接"};
  function fpRuleOf(a) {
    if (!a) return {mode:"inherit", platform:"", template_id:""};
    return {
      mode: a.fingerprint_mode || "inherit",
      platform: a.fingerprint_platform || "",
      template_id: a.fingerprint_template_id || "",
    };
  }
  function fpPresetOptions(cfg) {
    if (root.monitorFingerprint?.presetOptions) return root.monitorFingerprint.presetOptions(cfg?.fingerprint);
    return [["inherit", "跟随全局"], ["on:macos", "单独开启 · macOS（Codex Desktop）"], ["on:windows", "单独开启 · Windows（Codex Desktop）"], ["on:linux", "单独开启 · Linux（vm2api）"], ["off", "单独关闭（不使用指纹）"]];
  }
  function fpFormatPreset(a) {
    if (root.monitorFingerprint?.formatPresetValue) return root.monitorFingerprint.formatPresetValue(fpRuleOf(a));
    if (a?.fingerprint_mode === "off") return "off";
    if (a?.fingerprint_mode === "on") return a.fingerprint_template_id ? `on:tpl:${a.fingerprint_template_id}` : `on:${a.fingerprint_platform || "linux"}`;
    return "inherit";
  }
  function fpParsePreset(v) {
    if (root.monitorFingerprint?.parsePresetValue) return root.monitorFingerprint.parsePresetValue(v);
    if (v === "off") return {mode:"off", platform:"", template_id:""};
    if (String(v).startsWith("on:tpl:")) return {mode:"on", platform:"", template_id:String(v).slice(7)};
    if (String(v).startsWith("on:")) return {mode:"on", platform:String(v).slice(3), template_id:""};
    return {mode:"inherit", platform:"", template_id:""};
  }
  function check(a, label = "添加账号") {
    if (!Number.isInteger(a.concurrency) || a.concurrency < 1 || a.concurrency > 10000) throw Error(`${label}：并发须为 1–10000 的整数。`);
    if (!Number.isInteger(a.priority) || a.priority < 0 || a.priority > 100000) throw Error(`${label}：优先级须为 0–100000 的整数。`);
    if (!Number.isFinite(a.rate_multiplier) || a.rate_multiplier < 0 || a.rate_multiplier > 1000) throw Error(`${label}：费率倍数须为 0–1000。`);
    if (!Object.hasOwn(wsModes, a.ws_mode)) throw Error(`${label}：WS mode 无效。`);
  }
  function validate(c) { if (c.add_account) check(config(c), "添加账号默认参数"); }
  // Shared field builders for the settings editor and the dialog.
  function numberField(obj, key, label, opts = {}) {
    const wrap = make("label", label), input = make("input");
    input.type = "number"; input.min = String(opts.min ?? 0); input.step = opts.step || "1"; input.value = obj[key]; input.setAttribute("aria-label", label);
    input.addEventListener("input", () => { obj[key] = input.value === "" ? NaN : Number(input.value); opts.onChange?.(); });
    wrap.append(input); return {label:wrap, input};
  }
  function selectField(obj, key, label, options, onChange) {
    const wrap = make("label", label), select = make("select");
    select.setAttribute("aria-label", label);
    for (const [v, t] of options) select.append(new Option(t, String(v)));
    select.value = String(obj[key]);
    select.addEventListener("change", () => { obj[key] = typeof obj[key] === "number" ? Number(select.value) : select.value; onChange?.(); });
    wrap.append(select); return {label:wrap, select};
  }
  function checkField(obj, key, label, onChange) {
    const wrap = make("label", undefined, "check"), input = make("input");
    input.type = "checkbox"; input.checked = !!obj[key]; input.setAttribute("aria-label", label);
    input.addEventListener("change", () => { obj[key] = input.checked; onChange?.(); });
    wrap.append(input, make("span", label)); return {label:wrap, input};
  }
  // Group checkboxes; a search box appears above when there are more than 5 groups (same as the original GroupSelector).
  function groupPicker(groups, selected, onChange) {
    const wrap = make("div", undefined, "add-groups-wrap"), box = make("div", undefined, "account-group-options add-groups");
    const ids = new Set(selected), count = make("small", "", "muted");
    for (const id of selected) if (!groups.some(g => g.id === id)) groups = [...groups, {id, name:"#" + id}];
    const head = make("div", undefined, "add-groups-head"); head.append(make("span", "分组", "add-subhead"), count);
    const paintCount = () => { count.textContent = `已选 ${ids.size} 个`; };
    wrap.append(head);
    if (groups.length > 5) {
      const search = make("input"); search.type = "search"; search.placeholder = "搜索分组名称或 ID"; search.setAttribute("aria-label", "搜索分组");
      search.addEventListener("input", () => {
        const q = search.value.trim().toLowerCase(); let shown = 0;
        for (const l of box.querySelectorAll(".account-group-option")) { const hit = l.dataset.key.includes(q); l.hidden = !hit; shown += hit; }
        empty.hidden = shown > 0;
      });
      wrap.append(search);
    }
    const empty = make("p", groups.length ? "没有匹配的分组" : "暂无分组", "field-hint add-empty"); empty.hidden = groups.length > 0;
    for (const g of [...groups].sort((a, b) => a.id - b.id)) {
      const label = make("label", undefined, "check account-group-option"), input = make("input");
      label.dataset.key = `${g.name} #${g.id}`.toLowerCase(); label.title = g.name;
      input.type = "checkbox"; input.checked = ids.has(g.id); input.setAttribute("aria-label", `分组：${g.name}`);
      input.addEventListener("change", () => { input.checked ? ids.add(g.id) : ids.delete(g.id); paintCount(); onChange([...ids].sort((a, b) => a - b)); });
      label.append(input, make("span", g.name), make("small", `#${g.id}`, "muted")); box.append(label);
    }
    box.append(empty); wrap.append(box); paintCount();
    return wrap;
  }
  const proxyOptions = proxies => [[0, "不使用代理"], ...proxies.map(p => [p.id, `${p.name || "#" + p.id}（${p.protocol}://${p.host}:${p.port}）`])];
  // Searchable single select (proxy), styled like the model picker.
  const openSelects = new Set();
  if (typeof document !== "undefined") document.addEventListener("click", e => { for (const x of openSelects) if (!x.el.contains(e.target)) x.close(); });
  function searchSelect(label, getOptions, value, onChange, what = label) {
    const wrap = make("div", undefined, "add-field"), el = make("div", undefined, "model-picker add-select");
    const foot = make("button", undefined, "model-picker-foot"), txt = make("span"), chev = make("span", "⌄", "model-chevron");
    foot.type = "button"; foot.setAttribute("aria-label", label); foot.setAttribute("aria-expanded", "false"); foot.append(txt, chev);
    const drop = make("div", undefined, "model-drop"), search = make("input"), list = make("div", undefined, "model-options");
    search.type = "search"; search.placeholder = `搜索${what}…`; search.setAttribute("aria-label", `搜索${what}`);
    drop.hidden = true; drop.append(search, list); el.append(foot, drop);
    let cur = value;
    const x = {el, close() { drop.hidden = true; foot.setAttribute("aria-expanded", "false"); search.value = ""; openSelects.delete(x); }};
    const paint = () => { const o = getOptions().find(([v]) => v === cur); txt.textContent = o ? o[1] : `#${cur}`; foot.title = txt.textContent; };
    function options() {
      const q = search.value.trim().toLowerCase();
      const rows = getOptions().filter(([, t]) => t.toLowerCase().includes(q)).map(([v, t]) => {
        const b = make("button", t, "model-option" + (v === cur ? " chosen" : "")); b.type = "button";
        b.addEventListener("click", () => { cur = v; onChange(v); paint(); x.close(); foot.focus(); });
        return b;
      });
      list.replaceChildren(...(rows.length ? rows : [make("p", `没有匹配的${what}`, "field-hint")]));
    }
    foot.addEventListener("click", () => { if (!drop.hidden) return x.close(); for (const o of openSelects) o.close(); openSelects.add(x); drop.hidden = false; foot.setAttribute("aria-expanded", "true"); options(); search.focus(); });
    search.addEventListener("input", options);
    search.addEventListener("keydown", e => {
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); x.close(); foot.focus(); }
      if (e.key === "Enter") { e.preventDefault(); list.querySelector("button")?.click(); }
    });
    paint(); wrap.append(make("span", label, "add-label"), el);
    return {label:wrap, refresh() { paint(); if (!drop.hidden) options(); }, set disabled(v) { foot.disabled = v; if (v) x.close(); }, get value() { return cur; }};
  }

  function editor(container, draft, changed, {groups, bridge}) {
    const a = config(draft);
    const commit = () => { draft.add_account = {...a, group_ids:[...a.group_ids]}; changed(); };
    const box = make("section", undefined, "qs-settings add-settings");
    box.append(make("h3", "添加账号默认参数", "section-gap"), make("p", "首页「添加账号」打开时的初始值，每次添加时都可以临时修改。字段与原版添加 OpenAI OAuth 账号一致。", "field-hint"));
    const grid = make("div", undefined, "add-grid");
    let proxies = [], proxyError = false;
    const proxy = searchSelect("代理", () => [...proxyOptions(proxies), ...(a.proxy_id && !proxies.some(p => p.id === a.proxy_id) ? [[a.proxy_id, proxyError ? `#${a.proxy_id}（代理列表读取失败）` : `#${a.proxy_id}（已不存在或读取中）`]] : [])], a.proxy_id, v => { a.proxy_id = v; commit(); }, "代理");
    proxy.label.classList.add("add-span2");
    bridge.request("proxy.list").then(r => { proxies = r.proxies || []; proxy.refresh(); }).catch(() => { proxyError = true; proxy.refresh(); });
    grid.append(proxy.label, selectField(a, "ws_mode", "WS mode", Object.entries(wsModes), commit).label, numberField(a, "concurrency", "并发", {min:1, onChange:commit}).label,
      numberField(a, "priority", "优先级", {onChange:commit}).label, numberField(a, "rate_multiplier", "费率倍数", {step:"0.01", onChange:commit}).label);
    const fpWrap = make("label", "默认设备指纹"), fpSel = make("select");
    fpSel.setAttribute("aria-label", "默认设备指纹");
    for (const [v, t] of fpPresetOptions(draft)) fpSel.append(new Option(t, v));
    const curFP = fpFormatPreset(a);
    fpSel.value = [...fpSel.options].some(o => o.value === curFP) ? curFP : "inherit";
    fpSel.addEventListener("change", () => {
      const parsed = fpParsePreset(fpSel.value);
      a.fingerprint_mode = parsed.mode === "inherit" ? "" : parsed.mode;
      a.fingerprint_platform = parsed.platform || "";
      a.fingerprint_template_id = parsed.template_id || "";
      commit();
    });
    fpWrap.append(fpSel);
    fpWrap.classList.add("add-span2");
    fpWrap.hidden = true;
    grid.append(fpWrap);
    box.append(grid, groupPicker(groups, a.group_ids, ids => { a.group_ids = ids; commit(); }),
      checkField(a, "priority_by_plan", "优先级按套餐（「按套餐应用」里设置了该套餐的优先级时使用，否则用上面的值）", commit).label,
      checkField(a, "plan_models", "按套餐填入模型白名单和映射", commit).label,
      checkField(a, "auto_name", "名称留空或填邮箱时按统一命名自动起名（通道按所选分组，也可在添加时手选；关闭则用邮箱）", commit).label,
      checkField(a, "auto_pause_on_expired", "过期自动暂停调度", commit).label);
    container.append(box);
  }

  // datetime-local <-> unix seconds (same as the original account form).
  const toLocal = sec => { if (!sec) return ""; const d = new Date(sec * 1000), p = n => String(n).padStart(2, "0"); return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`; };
  const fromLocal = v => { const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(v || ""); if (!m) return null; const d = new Date(+m[1], m[2] - 1, +m[3], +m[4], +m[5]); return Number.isNaN(d.getTime()) ? null : Math.floor(d.getTime() / 1000); };

  // One form, like the original create dialog: fill the fields, authorize at the bottom, then「授权并添加」.
  function create({bridge, getConfig, getGroups, saveRegion, savePostConfig, onCreated}) {
    const d = make("dialog"); d.id = "add-dialog"; d.setAttribute("aria-labelledby", "add-title");
    const head = make("div", undefined, "dialog-head"), titles = make("div"), title = make("h2", "添加账号"), sub = make("p", "OpenAI OAuth · 请在表单下方授权");
    title.id = "add-title";
    const close = make("button", "×", "icon-button close-button"); close.setAttribute("aria-label", "关闭添加账号");
    titles.append(title, sub); head.append(titles, close);
    const body = make("div", undefined, "dialog-scroll add-body"), error = make("div", "", "form-error"), message = make("div", "", "account-message");
    error.setAttribute("role", "alert"); message.setAttribute("role", "status"); error.hidden = message.hidden = true;
    const footer = make("div", undefined, "dialog-footer"), status = make("span", "", "muted"), buttons = make("div");
    const cancel = make("button", "取消"), next = make("button", "继续添加下一个"), submit = make("button", "授权并添加", "primary");
    const retry = make("button", "重试保存地区", "primary");
    buttons.append(cancel, next, retry, submit); footer.append(status, buttons);
    d.append(head, body, error, message, footer); document.body.append(d);
    let s = null, proxies = [], groups = [];
    const fail = text => { error.textContent = text; error.hidden = !text; };
    const note = text => { message.textContent = text; message.hidden = !text; };
    const tierOf = plan => root.monitorPlanModels?.planOf(plan) || "";
    // Naming: an empty name or a plain email goes through the unified naming rule; any other text is kept as typed.
    const isEmail = v => /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(v);
    const useRule = () => { const typed = s.form.name.trim(); return s.form.auto_name && !!getConfig().naming && (!typed || isEmail(typed)); };
    // Channel code: chosen explicitly, else from the groups bound in 统一命名.
    // In status mode a new account has no status yet and starts as normal.
    function channelOf() {
      const f = s.form;
      if (f.channel !== "auto") return {code:f.channel, from:"手动选择"};
      if (getConfig().dispatch?.enabled && getConfig().dispatch.mode === "status") return {code:"0", from:"新账号按正常"};
      try { return {code:root.monitorNaming.channelCode(getConfig().naming, f.group_ids), from:"按分组"}; }
      catch (e) { return {error:e.message.replace(/[，,]?(已)?保留原名。?/, "")}; }
    }
    function resolveName(plan, officialEmail) {
      const f = s.form, typed = f.name.trim();
      if (typed && !isEmail(typed)) return {name:typed, why:"使用填写的名称。"};
      const email = officialEmail || typed;
      if (!useRule()) return {name:email, why:f.auto_name ? "未设置统一命名规则，名称使用邮箱。" : "未开启自动命名，名称使用邮箱。"};
      const ch = channelOf();
      if (ch.error) throw Error(ch.error);
      try { return {name:root.monitorNaming.generate(getConfig().naming, ch.code, {plan, email}, ""), why:`名称按统一命名规则生成（通道 ${ch.code}，${ch.from}）。`}; }
      catch (e) { return {name:email, why:`${e.message.replace(/[，,]?(已)?保留原名。?/, "")}，名称使用邮箱。`}; }
    }
    // Live preview under the name field, so the result is visible before authorizing.
    function namePreview() {
      const f = s.form, rule = getConfig().naming, typed = f.name.trim();
      if (typed && !isEmail(typed)) return {text:"将使用填写的名称（填邮箱或留空则按统一命名生成）。"};
      if (!f.auto_name) return {text:"未开启自动命名：名称使用邮箱。"};
      if (!rule) return {text:"未设置统一命名规则：名称使用邮箱。可在「检测设置 → 统一命名」设置。", warn:true};
      const ch = channelOf();
      if (ch.error) return {text:`${ch.error}：请在「通道」里选择，或在统一命名里绑定所选分组。`, warn:true};
      const tier = s.token ? tierOf(s.token.plan) : "";
      const vals = {通道码:ch.code, 状态码:ch.code, 档位码:tier ? rule.tiers[tier].code : "[档位码]", 套餐:tier ? rule.tiers[tier].label : "[套餐]", 邮箱:s.token?.email || typed || "[授权邮箱]"};
      return {text:"名称预览：" + rule.format.replace(/\{(通道码|状态码|档位码|套餐|邮箱)\}/g, (_, k) => vals[k]) + (s.token ? "" : "（档位和套餐授权后按账号填入）")};
    }
    function controls() {
      const done = s.step === "done";
      body.inert = s.busy;
      submit.hidden = done; next.hidden = !done || s.postPending;
      retry.hidden = !s.postPending;
      const postWhat = s.result?.region && s.result?.fpRule ? "地区和指纹" : s.result?.fpRule ? "设备指纹" : "地区";
      retry.textContent = s.busy ? `正在保存${postWhat}…` : `重试保存${postWhat}`;
      submit.disabled = retry.disabled = close.disabled = cancel.disabled = s.busy;
      submit.textContent = s.busy ? (s.token ? "正在添加…" : "正在授权…") : s.token ? "添加账号" : "授权并添加";
      cancel.textContent = done ? "关闭" : "取消";
      status.textContent = done ? "" : s.token ? "已授权，可重试添加" : "粘贴回调地址后提交";
      s.proxySelect && (s.proxySelect.disabled = !!s.token || s.busy);
      s.fpSelect && (s.fpSelect.disabled = !!s.token || s.busy);
    }
    function renderForm() {
      const f = s.form, box = make("div", undefined, "add-form"), cfg = config(getConfig());
      // Name + notes
      const nameWrap = make("label", "账号名称"), name = make("input");
      name.value = f.name; name.maxLength = 200; name.setAttribute("aria-label", "账号名称");
      name.placeholder = "留空或填邮箱：按统一命名生成";
      const preview = make("p", "", "field-hint add-name-preview");
      const paintPreview = () => { const p = namePreview(); preview.textContent = p.text; preview.classList.toggle("warn", !!p.warn); };
      s.paintPreview = paintPreview;
      name.addEventListener("input", () => { f.name = name.value; paintPreview(); });
      nameWrap.append(name);
      const channel = selectField(f, "channel", "通道（命名用）", [["auto", "按分组自动"], ["0", "0 不降智"], ["1", "1 微降智"], ["2", "2 降智"]], paintPreview);
      const notesWrap = make("label", "备注"), notes = make("input");
      notes.value = f.notes; notes.maxLength = 1000; notes.placeholder = "可选"; notes.setAttribute("aria-label", "备注");
      notes.addEventListener("input", () => { f.notes = notes.value; });
      notesWrap.append(notes);
      const top = make("div", undefined, "add-two"); top.append(nameWrap, channel.label);
      const regionRow = make("div", undefined, "add-region"), regionLabel = make("label", "充值地区"), region = make("input");
      region.id = "add-region"; region.placeholder = "可选，也可手动输入"; region.setAttribute("aria-label", "充值地区");
      regionLabel.append(region); s.regionInput = region;
      const chips = make("div", undefined, "region-chips");
      chips.setAttribute("role", "group"); chips.setAttribute("aria-label", "常用地区");
      root.monitorQuotaStats.regionChips(region, chips, getConfig());
      regionRow.append(regionLabel, chips);
      const fpRow = make("div", undefined, "add-fp-row"), fpLabel = make("label", "设备指纹（提前选择，授权与换票即生效）"), fpSel = make("select");
      fpRow.hidden = true;
      fpSel.id = "add-fingerprint"; fpSel.setAttribute("aria-label", "新账号设备指纹");
      s.fpSelect = fpSel;
      for (const [v, t] of fpPresetOptions(getConfig())) fpSel.append(new Option(t, v));
      const curFP = fpFormatPreset(f);
      fpSel.value = [...fpSel.options].some(o => o.value === curFP) ? curFP : "inherit";
      const fpHint = make("p", "", "field-hint");
      const paintFPHint = (fromUser = false) => {
        const parsed = fpParsePreset(fpSel.value);
        f.fingerprint_mode = parsed.mode === "inherit" ? "" : parsed.mode;
        f.fingerprint_platform = parsed.platform || "";
        f.fingerprint_template_id = parsed.template_id || "";
        const label = root.monitorFingerprint?.ruleSummary ? root.monitorFingerprint.ruleSummary(getConfig().fingerprint, parsed) : fpSel.selectedOptions[0]?.textContent || "跟随全局";
        fpHint.textContent = `提前生效：${label}（本次 OAuth 授权链接、插件换票及建号后转发/检测共用同一套设备指纹与代理）。`;
        if (fromUser && s.auth && !s.token) {
          s.auth = null;
          renderAuth();
          note("设备指纹已更改，请重新生成授权链接。");
        }
      };
      fpSel.addEventListener("change", () => paintFPHint(true));
      fpLabel.append(fpSel);
      fpRow.append(fpLabel, fpHint);
      paintFPHint(false);
      s.groupPicker = () => groupPicker(groups, f.group_ids, ids => { f.group_ids = ids; paintPreview(); });
      box.append(top, preview, regionRow, fpRow, s.groupPicker());
      // Fields
      const grid = make("div", undefined, "add-grid");
      s.proxySelect = searchSelect("代理（授权和账号都使用）", () => proxyOptions(proxies), f.proxy_id, v => {
        f.proxy_id = v;
        if (s.auth) { s.auth = null; renderAuth(); note("代理已更改，请重新生成授权链接。"); }
      }, "代理");
      s.proxySelect.label.classList.add("add-span2");
      const expWrap = make("label", "过期时间"), exp = make("input");
      exp.type = "datetime-local"; exp.value = toLocal(f.expires_at); exp.setAttribute("aria-label", "过期时间");
      exp.addEventListener("input", () => { f.expires_at = fromLocal(exp.value); });
      expWrap.append(exp);
      const prio = numberField(f, "priority", "优先级", {onChange:() => { s.priorityTouched = true; }});
      grid.append(s.proxySelect.label, selectField(f, "ws_mode", "WS mode", Object.entries(wsModes)).label,
        numberField(f, "concurrency", "并发", {min:1}).label, prio.label, numberField(f, "rate_multiplier", "费率倍数", {step:"0.01"}).label,
        expWrap, notesWrap);
      notesWrap.classList.add("add-span2");
      const prioHint = make("p", cfg.priority_by_plan && !s.priorityTouched ? "优先级：若「按套餐应用」设置了该套餐的优先级，授权后自动使用；手动修改后以填写为准。" : "", "field-hint");
      // Models
      const models = make("div", undefined, "add-models"), mh = make("p", "", "field-hint");
      const hint = () => { mh.textContent = f.models.length ? `限制为 ${f.models.length} 个模型。` : s.modelsTouched || !cfg.plan_models ? "未选择：不限制模型。" : "授权后自动填入套餐白名单和映射。手动选择模型后只用本次白名单。"; };
      const picker = root.monitorPlanModels.modelPicker("新账号", () => f.models, list => { f.models = list; s.modelsTouched = true; hint(); }, "未选择：不限制模型");
      models.append(make("p", "模型白名单", "add-subhead"), picker.el, mh); hint();
      // Authorization
      s.authBox = make("section", undefined, "add-auth");
      box.append(grid, checkField(f, "auto_pause_on_expired", "过期自动暂停调度").label, prioHint, models, s.authBox);
      renderAuth(); paintPreview();
      return box;
    }
    function renderAuth() {
      const box = s.authBox; box.replaceChildren(make("p", "OpenAI 授权", "add-subhead"));
      if (s.token) {
        const modeLabel = s.token.auth_mode === "siwc" ? "SIWC" : "Codex OAuth";
        box.append(make("p", `已授权（${modeLabel}）：${s.token.email || "未返回邮箱"} · ${s.token.subscription?.label || s.token.plan || "套餐未识别"}。点「添加账号」重试，无需重新授权。`, "field-hint add-authed"));
        return;
      }
      const isSIWC = s.form.auth_flow === "siwc";
      const modeTabs = make("div", undefined, "model-mode");
      modeTabs.setAttribute("role", "group"); modeTabs.setAttribute("aria-label", "OpenAI 授权方式");
      const codexBtn = make("button", "OpenAI OAuth（原生 Codex）"), siwcBtn = make("button", "Sign in with ChatGPT（SIWC）");
      codexBtn.type = siwcBtn.type = "button";
      codexBtn.setAttribute("aria-pressed", String(!isSIWC));
      siwcBtn.setAttribute("aria-pressed", String(isSIWC));
      const switchFlow = nextFlow => {
        if (s.busy || s.form.auth_flow === nextFlow) return;
        s.form.auth_flow = nextFlow;
        if (s.auth) { s.auth = null; s.callback = ""; note("授权方式已切换，请重新生成授权链接。"); }
        renderAuth();
      };
      codexBtn.addEventListener("click", () => switchFlow("codex"));
      siwcBtn.addEventListener("click", () => switchFlow("siwc"));
      modeTabs.append(codexBtn, siwcBtn);
      box.append(modeTabs);

      const row = make("div", undefined, "account-field-row"), gen = make("button", s.auth ? "重新生成授权链接" : "生成授权链接", s.auth ? "" : "primary");
      gen.type = "button"; row.append(gen);
      gen.addEventListener("click", async () => {
        if (s.busy) return; s.busy = true; fail(""); note(""); gen.disabled = true; gen.textContent = "正在生成…"; controls();
        try { s.auth = await bridge.request("account.add-url", {proxy_id:s.form.proxy_id, flow:s.form.auth_flow, fingerprint:fpRuleOf(s.form)}); s.callback = ""; renderAuth(); }
        catch (e) { fail("生成授权链接失败：" + e.message); gen.disabled = false; gen.textContent = "生成授权链接"; }
        finally { s.busy = false; controls(); }
      });
      box.append(row);
      if (!s.auth) {
        box.append(make("p", isSIWC
          ? "SIWC 使用动态客户端直连官方 api.openai.com（无需 Codex 指纹伪装，需要账号具备 SIWC 资格）。请先在上方选好代理再生成链接。"
          : "请先在上方选好代理，再生成授权链接，用要添加的 ChatGPT 账号登录并同意。", "field-hint"));
        return;
      }
      const authFPInfo = isSIWC
        ? "Sign in with ChatGPT（SIWC）：走官方动态客户端 OAuth + OpenAI JWKS 验签，完成后直连 api.openai.com（HTTP/WS 双通道）。"
        : "使用 sub2api-z 原生 Codex OAuth2 通道换票（自动对齐 Linux Codex CLI 指纹与当前所选代理）。";
      const link = make("div", undefined, "reauth-link"), url = make("input"), copy = make("button", "复制"), open = make("button", "打开");
      url.readOnly = true; url.value = s.auth.auth_url; url.setAttribute("aria-label", "授权链接"); copy.type = open.type = "button";
      copy.addEventListener("click", async () => { try { await navigator.clipboard.writeText(url.value); note("授权链接已复制。"); } catch { url.select(); note("浏览器不允许复制，已选中链接，请手动复制。"); } });
      open.addEventListener("click", () => { if (/^https:\/\//.test(url.value)) window.open(url.value, "_blank", "noopener"); });
      link.append(url, copy, open);
      const code = make("textarea"); code.rows = 2; code.value = s.callback || "";
      code.placeholder = isSIWC
        ? "http://localhost:1455/auth/callback?code=…&state=…&client_id=…"
        : "http://127.0.0.1:1455/auth/callback?code=…&state=…";
      code.setAttribute("aria-label", "授权回调地址");
      const checkHint = make("p", "", "field-hint");
      const paintCheck = () => {
        if (!isSIWC) { checkHint.hidden = true; return; }
        const v = code.value.trim();
        if (!v) { checkHint.hidden = true; return; }
        let okCode = false, okState = false, okCid = false;
        try { const u = new URL(v); okCode = !!u.searchParams.get("code"); okState = !!u.searchParams.get("state"); okCid = !!u.searchParams.get("client_id"); } catch {}
        checkHint.hidden = false;
        checkHint.textContent = okCode && okState && okCid
          ? "已识别完整 SIWC 回调参数（code + state + client_id），可直接点右下角「授权并添加」。"
          : "请粘贴完整回调 URL（需同时包含 code、state 和 client_id，不要只复制 code）。";
        checkHint.classList.toggle("warn", !(okCode && okState && okCid));
      };
      code.addEventListener("input", () => { s.callback = code.value; paintCheck(); });
      paintCheck();
      box.append(make("p", authFPInfo, "field-hint"), link, make("p", isSIWC
        ? "登录后浏览器会跳到一个打不开的本地回调地址，请完整复制地址栏内容（包含 code、state、client_id）粘贴到下方，再点右下角「授权并添加」。"
        : "登录后浏览器会跳到打不开的 127.0.0.1 地址，复制地址栏完整内容粘贴到这里，再点右下角「授权并添加」。", "field-hint"), code, checkHint);
    }
    function renderDone() {
      const box = make("section", undefined, "add-done"), r = s.result;
      box.append(make("p", `已添加 #${r.account.id}「${r.account.name}」。`, "add-done-title"));
      const info = make("div", undefined, "add-info");
      const gname = id => groups.find(g => g.id === id)?.name || `#${id}`;
      const region = r.region || "未设置";
      const fpText = r.fpSummary || "跟随全局";
      const pendingTag = s.postPending ? (s.busy ? "（保存中…）" : "（待确认）") : "";
      info.append(make("span", "授权方式"), make("strong", r.authMode === "siwc" ? "Sign in with ChatGPT (SIWC)" : "OpenAI OAuth (Codex)"),
        make("span", "套餐"), make("strong", r.planLabel),
        make("span", "充值地区"), make("strong", region + (r.region ? pendingTag : "")),
        make("span", "分组"), make("strong", r.account.group_ids.map(gname).join("、") || "未分组"),
        make("span", "模型"), make("strong", r.models.length ? r.models.join("、") : "不限制"), make("span", "名称"), make("strong", r.why));
      box.append(info);
      if (r.mismatched?.length) box.append(make("p", `回读核对发现以下项与提交不一致：${r.mismatched.join("、")}。账号已创建，请在该账号的「设置」里检查。`, "field-hint model-order-error"));
      else box.append(make("p", "名称、分组、模型、优先级和并发已回读核对一致。", "field-hint"));
      return box;
    }
    function render() {
      sub.hidden = s.step === "done";
      body.replaceChildren(s.step === "done" ? renderDone() : renderForm());
      body.scrollTop = 0; controls();
    }
    // Creation is final. A failed or unconfirmed plugin-side config write (region / fingerprint) can only retry this step.
    async function persistPostConfig() {
      if (s.busy || !s.postPending) return;
      s.busy = true; fail(""); render();
      try {
        if (savePostConfig) {
          await savePostConfig(s.result.account.id, {region:s.result.region, fpRule:s.result.fpRule, profileBindToken:s.result.profileBindToken});
        } else if (saveRegion && s.result.region) {
          await saveRegion(s.result.account.id, s.result.region);
        }
        s.postPending = false;
      } catch (e) {
        const postWhat = s.result?.region && s.result?.fpRule ? "充值地区和设备指纹" : s.result?.fpRule ? "设备指纹" : "充值地区";
        fail(`账号已添加，${postWhat}未确认保存。` + e.message + " 可重试或稍后在账号设置中核对。");
      } finally { s.busy = false; render(); }
    }
    async function submitAccount() {
      if (s.busy || s.step === "done") return;
      const f = s.form, region = s.regionInput.value.trim();
      try {
        if (f.name.length > 200) throw Error("账号名称最多 200 个字符。");
        if (region && !root.monitorQuotaStats.validRegion(region)) {
          s.regionInput.focus();
          throw Error("充值地区最多 20 个字符，不能包含制表符或换行。");
        }
        check(f);
        if (!s.token && !s.auth) throw Error("请先在下方生成授权链接并完成登录。");
        if (!s.token && !String(s.callback || "").trim()) throw Error("请粘贴授权后的回调地址。");
        if (useRule()) { const ch = channelOf(); if (ch.error) throw Error(`${ch.error}：请在「通道」里选择通道，或在统一命名里绑定所选分组。`); }
      } catch (e) { fail(e.message); return; }
      s.busy = true; fail(""); note(""); controls();
      try {
        if (!s.token) {
          s.token = await bridge.request("account.add-exchange", {code:s.callback, session_id:s.auth.session_id, state:s.auth.state, flow:s.auth.flow || f.auth_flow, proxy_id:f.proxy_id});
          renderAuth(); s.paintPreview?.(); controls();
        }
        const t = s.token, tier = tierOf(t.plan), cfg = config(getConfig());
        const byPlan = !s.modelsTouched && cfg.plan_models && tier;
        const models = byPlan ? [...(getConfig().plan_models?.[tier] || [])] : [...f.models];
        const mappings = byPlan ? getConfig().plan_mappings?.[tier] || [] : [];
        let priority = f.priority;
        if (!s.priorityTouched && cfg.priority_by_plan && tier && Number.isInteger(getConfig().plan_priority?.[tier])) priority = getConfig().plan_priority[tier];
        const named = resolveName(t.plan, t.email);
        if (!named.name) throw Error("授权未返回邮箱，请填写账号名称后重试。");
        const r = await bridge.request("account.add-create", {name:named.name, notes:f.notes.trim(), credentials:t.credentials, extra:t.extra, proxy_id:f.proxy_id, concurrency:f.concurrency,
          priority, rate_multiplier:f.rate_multiplier, group_ids:f.group_ids, ws_mode:f.ws_mode, expires_at:f.expires_at, auto_pause_on_expired:f.auto_pause_on_expired, models, mappings});
        const planLabel = (t.subscription?.label || t.plan || "未识别") + (tier ? "" : "（未识别套餐：未按套餐填模型和优先级）");
        const rawFPRule = fpRuleOf(f);
        const fpRule = rawFPRule.mode && rawFPRule.mode !== "inherit" ? rawFPRule : null;
        const fpSummary = root.monitorFingerprint?.ruleSummary ? root.monitorFingerprint.ruleSummary(getConfig().fingerprint, rawFPRule) : (fpRule ? fpRule.mode : "跟随全局");
        s.result = {...r, region, fpRule, fpSummary, authMode:t.auth_mode || "", profileBindToken:t.profile_bind_token || "", models:[...models, ...mappings.map(m => `${m.from} → ${m.to}`)], planLabel, why:named.why};
      } catch (e) {
        fail((s.token ? "添加失败（授权已保留，可修改后直接点「添加账号」重试）：" : "授权失败：") + e.message);
        s.busy = false; controls(); return;
      }
      const needPost = !!(s.result.region || s.result.fpRule || s.result.profileBindToken);
      s = {step:"done", result:s.result, busy:false, postPending:needPost};
      if (needPost) await persistPostConfig(); else render();
      onCreated?.(s.result.account);
    }
    function tryClose() {
      if (s?.busy) return;
      if (s?.token && s.step !== "done" && !s.confirmClose) { s.confirmClose = true; fail("已授权但还没添加。再点一次「取消」将放弃这次授权（需要重新登录授权）。"); return; }
      for (const x of openSelects) x.close();
      d.close();
    }
    async function open() {
      const cfg = config(getConfig());
      s = {step:"form", busy:false, form:{...cfg, auth_flow:"codex", group_ids:[...cfg.group_ids], models:[], name:"", notes:"", expires_at:null, channel:"auto"}};
      fail(""); note(""); groups = getGroups() || []; render(); if (!d.open) d.showModal();
      const session = s;
      const [p, g] = await Promise.allSettled([bridge.request("proxy.list"), bridge.request("account.group-options")]);
      if (s !== session || !d.open) return;
      if (p.status === "fulfilled") proxies = p.value.proxies || []; else note("代理列表读取失败，只能不使用代理。");
      s.proxySelect.refresh();
      // Keep focus and any input already typed while the directory was loading.
      if (g.status === "fulfilled") {
        groups = g.value.groups || [];
        body.querySelector(".add-groups-wrap").replaceWith(s.groupPicker());
      }
    }
    close.addEventListener("click", tryClose); cancel.addEventListener("click", tryClose);
    d.addEventListener("cancel", e => { e.preventDefault(); tryClose(); });
    submit.addEventListener("click", submitAccount);
    retry.addEventListener("click", persistPostConfig);
    next.addEventListener("click", open);
    return {open};
  }
  const api = {defaults, config, validate, editor, create};
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.monitorAddAccount = api;
})(typeof window !== "undefined" ? window : globalThis);
