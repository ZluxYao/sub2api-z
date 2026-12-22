"use strict";
// Automatic channel moves: settings editor plus compact status views.
// What to test and how often lives in the strategy library; this only decides moves.
// Move parameters live in reusable rules: one default rule plus optional per-plan rules.
(function (root) {
  const globalDefaults = () => ({enabled:false, mode:"group", admin_key:"", stop_codes:[], verdict_question:"candy", probe_question:"ciallo", count_overloaded_503:false, count_other_503:true,
    window_seconds:60, probe_seconds:10, breaker_percent:30, min_normal:1, locked_account_ids:[]});
  const ruleDefaults = () => ({id:"default", name:"默认", threshold_503:3, action_503:"to_wobble", review_minutes:3, pass_rounds:3, fail_rounds:3, cooldown_days:4, recool_days:3,
    cooldown_basis:"last_used", auto_retest:false, retest_minutes:3, retest_pass_rounds:3, hold_recovered:true,
    verdict_to:"1", to_503:"1", recover_to:"1", obs_question:"", obs_503_fail:true, obs_pass_to:"0", review_serving:false});
  // Two ways to act on a verdict. "group": the three channels are official groups
  // and accounts move between them. "status": the plugin keeps the three states,
  // turns the scheduling switch on or off and renames; groups are never changed.
  const modes = {
    group:{label:"换组（号池）", text:"三个通道各绑定一个分组，状态变化时把账号移到对应分组。分组就是账号状态时用。"},
    status:{label:"状态标记（不改分组）", text:"状态记在内置调度里，状态变化时开关调度并改名，账号的分组不动。分组是对外套餐时用。"}};
  const isStatus = d => d?.mode === "status";
  // Wording that differs between the two modes.
  const words = d => isStatus(d) ? {noun:"状态", move:"改状态", policy:"检测策略", manual:"改状态", into:"改为", back:"改回正常"} : {noun:"通道", move:"换组", policy:"通道策略", manual:"移动", into:"移入", back:"放回正常通道"};
  const limits = {window_seconds:[10,3600,"计数时间"], probe_seconds:[3,300,"503 后复测间隔"], breaker_percent:[0,100,"熔断比例"], min_normal:[0,1000,"最少保留账号"]};
  const ruleLimits = {threshold_503:[1,50,"503 次数"], review_minutes:[0,1440,"复查间隔"], pass_rounds:[1,20,"连续正常回正常"], fail_rounds:[1,20,"连续答错判降智"], cooldown_days:[1,30,"首次冷却天数"],
    recool_days:[1,30,"之后每次冷却天数"], retest_minutes:[1,1440,"冷却期满复测间隔"], retest_pass_rounds:[1,20,"冷却期满连续正常轮数"]};
  const legacyRuleKeys = ["review_minutes","pass_rounds","fail_rounds","cooldown_days","recool_days","cooldown_basis","auto_retest","retest_minutes","retest_pass_rounds"];
  const legacyKeys = ["plus_503","pro_503","go_503","plus_503_action","pro_503_action","go_503_action",...legacyRuleKeys];
  const tiers = ["pro500","pro200","pro100","plus","team","go","free"];
  const tierNames = {pro500:"Pro 500", pro200:"Pro 200", pro100:"Pro 100", plus:"Plus", team:"Team", go:"Go", free:"Free"};
  const bases = {last_used:"按最近使用时间", entered:"按进入冷却时间"};
  const actions503 = {retest_clear:"复测清零", to_wobble:"转微降智观察", none:"不处理"};
  const retest503Rule = "判定题连续返回 503 时，从第 2 轮起每轮算一次答错";
  const channelLabels = {0:"正常", 1:"微降智", 2:"降智"};
  // Where each automatic move goes; the other two routes have only one sensible target.
  const targets = {
    verdict_to:{label:"判定答错后", options:{1:"微降智（开始复查）", 2:"降智（开始冷却）", none:"不换组（只记录）"}},
    to_503:{label:"503 达到次数后", options:{1:"微降智（观察）", 2:"降智（开始冷却）"}},
    recover_to:{label:"复测通过后", options:{1:"微降智", 0:"正常"}},
    obs_pass_to:{label:"503 观察复测通过后", options:{0:"回正常", 1:"停在微降智"}}};
  const obsName = (c, r) => { const t = r.obs_question && (c.question_bank || []).find(q => q.id === r.obs_question); return t ? `「${t.name}」` : "全部判定题"; };
  const verdictQuestions = c => (c.question_bank || []).filter(t => t.enabled && t.judge === "verdict");
  const names = list => list.length ? list.map(t => `「${t.name}」`).join("") : "「未设置」";
  // Same migration as the backend: the single pre-v0.5.53 parameter set becomes
  // a default rule (Plus values) plus Pro / Go rules only where they differed.
  function migrate(raw) {
    const d = {...globalDefaults(), ...raw};
    if (!Array.isArray(d.rules) || !d.rules.length) {
      const old = {plus_503:3, pro_503:5, go_503:3, plus_503_action:"to_wobble", pro_503_action:"retest_clear", go_503_action:"to_wobble", ...ruleDefaults(), ...raw};
      const base = {...ruleDefaults(), ...Object.fromEntries(legacyRuleKeys.map(k => [k, old[k]])), threshold_503:old.plus_503, action_503:old.plus_503_action};
      d.rules = [base]; d.default_rule = "default"; d.plan_rules = {};
      if (old.pro_503 !== old.plus_503 || old.pro_503_action !== old.plus_503_action) {
        d.rules.push({...base, id:"pro", name:"Pro", threshold_503:old.pro_503, action_503:old.pro_503_action});
        for (const t of ["pro500","pro200","pro100"]) d.plan_rules[t] = "pro";
      }
      if (old.go_503 !== old.plus_503 || old.go_503_action !== old.plus_503_action) {
        d.rules.push({...base, id:"go", name:"Go", threshold_503:old.go_503, action_503:old.go_503_action});
        d.plan_rules.go = "go";
      }
    } else d.rules = d.rules.map(r => ({...ruleDefaults(), ...r}));
    for (const k of legacyKeys) delete d[k];
    d.plan_rules = {...(d.plan_rules || {})};
    if (!d.default_rule) d.default_rule = d.rules[0].id;
    return d;
  }
  const defaults = () => migrate({});
  function config(c) { return migrate(structuredClone(c.dispatch || {})); }
  const ruleByID = (d, id) => d.rules.find(r => r.id === id);
  const ruleFor = (d, tier) => ruleByID(d, d.plan_rules[tier]) || ruleByID(d, d.default_rule) || d.rules[0];
  // Plans whose effective rule is this one.
  const usedBy = (d, id) => tiers.filter(t => ruleFor(d, t)?.id === id).map(t => tierNames[t]);
  function validate(c) {
    if (c.sync_token && !/^[A-Za-z0-9_-]{32,128}$/.test(c.sync_token)) throw Error("同步 Token 格式无效，请重新生成。");
    if (c.timeline) for (const [key, name] of [["degrade_rounds","记为降智的连续轮数"],["recover_rounds","记为恢复的连续轮数"]]) {
      const v = c.timeline[key];
      if (!Number.isInteger(v) || v < 1 || v > 20) throw Error(`状态时间线：${name}须为 1–20 的整数。`);
    }
    if (c.timeline && "streak_ignore_hours" in c.timeline) { const v = c.timeline.streak_ignore_hours;
      if (!Number.isInteger(v) || v < 0 || v > 168) throw Error("状态时间线：连续正常忽略的降智时长须为 0–168 的整数小时。"); }
    for (const [key, label] of [["upgrade_days","可升级所需连续正常天数"],["expiry_days","快到期提醒天数"]]) {
      const days = c.timeline?.[key];
      if (days != null && (!Number.isInteger(days) || days < 1 || days > 3650)) throw Error(`状态时间线：${label}须为 1–3650 的整数。`);
    }
    if (!c.dispatch) return;
    const d = config(c);
    for (const [key,[min,max,name]] of Object.entries(limits)) {
      if (!Number.isInteger(d[key]) || d[key] < min || d[key] > max) throw Error(`${name}须为 ${min}–${max} 的整数。`);
    }
    if (!d.rules.length || d.rules.length > 20) throw Error("调度规则须为 1–20 套。");
    const ids = new Set();
    for (const r of d.rules) {
      const name = String(r.name || "").trim();
      if (!/^[a-z][a-z0-9_-]{0,31}$/.test(r.id) || ids.has(r.id)) throw Error("调度规则 ID 无效或重复。");
      ids.add(r.id);
      if (!name || [...name].length > 40) throw Error("调度规则名称须为 1–40 个字符。");
      for (const [key,[min,max,label]] of Object.entries(ruleLimits)) {
        if (!Number.isInteger(r[key]) || r[key] < min || r[key] > max) throw Error(`调度规则「${name}」：${label}须为 ${min}–${max} 的整数。`);
      }
      if (!Object.hasOwn(actions503, r.action_503)) throw Error(`调度规则「${name}」：503 达到阈值后的处理方式无效。`);
      if (!Object.hasOwn(bases, r.cooldown_basis)) throw Error(`调度规则「${name}」：冷却起算方式无效。`);
      for (const [key, t] of Object.entries(targets)) if (!Object.hasOwn(t.options, r[key])) throw Error(`调度规则「${name}」：${t.label}的去向无效。`);
      if (r.obs_question && !/^[a-z][a-z0-9_-]{0,31}$/.test(r.obs_question)) throw Error(`调度规则「${name}」：503 观察复测题无效。`);
    }
    if (!Object.hasOwn(modes, d.mode)) throw Error("调度方式无效。");
    if (!ids.has(d.default_rule)) throw Error("请选择默认调度规则。");
    for (const [tier, id] of Object.entries(d.plan_rules)) {
      if (!tiers.includes(tier)) throw Error("调度规则分配的套餐无效。");
      if (id && !ids.has(id)) throw Error("套餐分配的调度规则不存在。");
    }
    if (/\s/.test(d.admin_key) || d.admin_key.length > 512) throw Error("管理员 Key 格式无效。");
    if (!Array.isArray(d.stop_codes) || d.stop_codes.some(code => !Number.isInteger(code) || code < 400 || code > 599)) throw Error("停调状态码须为 400–599 的整数，多个用逗号或空格分隔。");
    if (!d.enabled) return;
    if ((d.count_other_503 || d.count_overloaded_503) && d.rules.some(r => r.action_503 === "retest_clear") && !(c.question_bank || []).some(t => t.id === d.probe_question && t.enabled)) throw Error("503 复测题不存在或已停用。");
    if (!verdictQuestions(c).length) throw Error("开启自动调度前，请在「题库」中至少把一道启用的题设为「答错时：判定为降智」。");
    for (const r of d.rules) if (r.obs_question && !verdictQuestions(c).some(t => t.id === r.obs_question)) throw Error(`调度规则「${r.name}」：503 观察复测题须为启用的降智判定题。`);
    if (!isStatus(d) && ["0","1","2"].some(code => !c.naming?.channels?.[code])) throw Error("开启自动调度前，请在「统一命名」绑定 0、1、2 三个通道；分组是对外套餐时，可把调度方式改为「状态标记」。");
  }
  function filterSummary(d) {
    const kinds = [d.count_other_503 && "其他", d.count_overloaded_503 && "过载"].filter(Boolean);
    return (kinds.length ? "窗口内计入" + kinds.join("、") + " 503。" : "已关闭窗口内的 503 计数。") + "判定题复测单独计数。";
  }
  function countsSummary(view) {
    if (!view || !(view.other_503 || view.overloaded_503)) return "";
    return `${view.window_seconds} 秒内 503：其他 ${view.other_503 || 0}${view.count_other_503 ? "" : "（未计入）"} · 过载 ${view.overloaded_503 || 0}${view.count_overloaded_503 ? "" : "（未计入）"}`;
  }
  // Describes one rule (default: the default rule) in plain words.
  function summary(d, c, ruleID) {
    d = migrate(d || {});
    const r = ruleByID(d, ruleID) || ruleByID(d, d.default_rule) || d.rules[0];
    const probe = (c.question_bank || []).find(t => t.id === d.probe_question);
    const verdict = verdictQuestions(c), many = verdict.length > 1, plans = usedBy(d, r.id), w = words(d);
    const action = {retest_clear:`时复测清零：每次计入的 503 后约 ${d.probe_seconds} 秒复测「${probe?.name || "所选题目"}」，能正常回复即清零，仍达到阈值${w.into}${channelLabels[r.to_503]}`,
      to_wobble:r.to_503 === "2" ? `时${w.into}降智开始冷却` : `时${w.into}微降智等复测：用${obsName(c, r)}复测，连续 ${r.pass_rounds} 轮正常${r.obs_pass_to === "1" ? `停在微降智（不再自动${w.move}）` : "回正常"}，连续 ${r.fail_rounds} 轮答错${w.into}降智${r.obs_503_fail ? "（连续 503 从第 2 轮起每轮计错）" : "（复测 503 或超时不计轮次）"}`, none:`也不处理（不复测、不${w.move}）`}[r.action_503];
    const verdictMove = {1:`${w.into}微降智`, 2:`直接${w.into}降智开始冷却`, none:`不${w.move}（只记录）`}[r.verdict_to];
    return `${filterSummary(d)}规则「${r.name}」（${plans.length ? "用于 " + plans.join("、") : "暂无套餐使用"}）：${d.window_seconds} 秒内计入的 503 达到 ${r.threshold_503} 次${action}。判定题${names(verdict)}${many ? "任一" : ""}答错，${verdictMove}。`+
      `微降智账号${r.review_minutes ? `每 ${r.review_minutes} 分钟自动测一轮判定题（${w.policy}的定时结果也计入）` : `按${w.policy}定时检测`}，每轮${many ? "本轮测到的判定题全部答对才算正常、任一答错算答错" : "判定题答对算正常"}：连续 ${r.pass_rounds} 轮正常${w.back}，连续 ${r.fail_rounds} 轮答错${w.into}降智。`+
      `普通复查和冷却期满复测中，${retest503Rule}。`+
      `降智首次冷却 ${r.cooldown_days} 天，之后每次 ${r.recool_days} 天，${r.cooldown_basis === "entered" ? "从进入冷却时起算" : "从最近使用时间起算（冷却期内被业务请求使用会顺延，智商探针检测不算）"}；冷却期满${r.auto_retest ? `自动复测（每 ${r.retest_minutes} 分钟一轮）` : "等你手动检测"}，连续 ${r.retest_pass_rounds} 轮正常${r.recover_to === "0" ? `直接${w.back}` : `${w.into}微降智`}，任一轮答错再冷却。`+
      (r.recover_to === "0" ? "" : r.hold_recovered ? `冷却恢复进入微降智的账号停在微降智：不再自动复查或${w.move}，检测结果只记录，需要时人工${w.manual}。` : "冷却恢复进入微降智后照常复查，再回正常或降智。")+
      (isStatus(d) ? `状态标记：账号分组不变；正常账号开启调度开关，微降智${r.review_serving ? "继续接客" : "关闭调度开关"}，降智关闭调度开关；状态变化时按统一命名改名。` : "");
  }
  // Explains which strategy drives review rounds for the mild channel.
  function reviewSource(c, groupName, policyFor) {
    const d = config(c), rule = ruleByID(d, d.default_rule) || d.rules[0], status = isStatus(d);
    // Status mode: the policy of the mild status (-2 is its policy owner, see model.statusOwner).
    const id = status ? -2 : c.naming?.channels?.[1];
    if (!id) return {text:"绑定微降智通道后，这里会显示复查所用的策略。", warn:true};
    if (rule.review_minutes > 0) return {text:`默认规则每 ${rule.review_minutes} 分钟复查启用的判定题（各规则可单独设置），模型按账号独立策略、${status ? "状态策略、" : ""}通道策略、全局默认依次继承；策略定时结果也计入。`, warn:false};
    const choice = policyFor(id), p = choice.policy, verdict = verdictQuestions(c).map(t => t.id);
    const name = status ? "微降智账号" : `「${groupName(id)}」通道`;
    if (!choice.selected || !p) return {text:`${name}未分配策略：复查不会自动进行，只能手动检测。可在「通道策略」中分配。`, warn:true};
    if (!choice.scheduled) return {text:`${name}使用策略「${p.name}」，但未开定时：复查只能靠手动检测。可在「策略库」中开启。`, warn:true};
    const auto = (p.auto_question_ids || []).filter(q => verdict.includes(q));
    if (!auto.length) return {text:`${name}的策略「${p.name}」定时题目里没有判定题，复查不会推进。请在「策略库」中勾选判定题。`, warn:true};
    const tested = (c.question_bank || []).filter(t => auto.includes(t.id)).map(t => t.name).join("、");
    return {text:`${name}的策略「${p.name}」每 ${p.interval_minutes} 分钟${p.jitter_minutes ? `（±${p.jitter_minutes}）` : ""}检测一轮，其中判定题：${tested}；这些结果也计入复查。`, warn:false};
  }
  const newID = d => { let id; do id = "r" + Math.random().toString(36).slice(2, 8); while (ruleByID(d, id)); return id; };
  const uniqueName = (d, base) => { let name = base, n = 2; while (d.rules.some(r => r.name === name)) name = `${base} ${n++}`; return name; };
  function editor(container, draft, changed, options) {
    const {groupName, openTab, policyFor} = options;
    const d = config(draft), status = isStatus(d), w = words(d);
    let current = ruleByID(d, options.current) ? options.current : d.default_rule, confirming = false;
    const make = (tag, text, className) => { const el = document.createElement(tag); if (text !== undefined) el.textContent = text; if (className) el.className = className; return el; };
    const link = (text, tab) => { const b = make("button", text, "text-button"); b.type = "button"; b.addEventListener("click", () => openTab(tab)); return b; };
    const commit = () => { draft.dispatch = d; filterHint.textContent = filterSummary(d); review.replaceChildren(sourceLine()); info.textContent = summary(d, draft, current); changed(); };
    const numberField = (obj, field, text, unit, table, aria = text) => {
      const label = make("label", text), wrap = make("div", undefined, "input-unit"), input = make("input");
      const [min, max] = table[field];
      input.type = "number"; input.min = min; input.max = max; input.step = 1; input.value = obj[field]; input.inputMode = "numeric";
      input.setAttribute("aria-label", aria);
      input.addEventListener("input", () => { obj[field] = input.value === "" ? NaN : Number(input.value); commit(); });
      wrap.append(input, make("span", unit)); label.append(wrap);
      return {label, input};
    };
    const head = make("div", undefined, "section-heading"), title = make("div");
    title.append(make("h3", "自动调度"), make("p", status ? "按检测结果和 503 规则自动改账号状态，不改分组；各套餐按下方「调度规则」处理，模型沿用账号、状态或通道策略。" : "按检测结果和 503 规则自动换组；各套餐按下方「调度规则」处理，模型沿用账号或通道策略。"));
    const toggle = make("label", "开启", "switch-label"), enabled = make("input");
    enabled.type = "checkbox"; enabled.checked = d.enabled; enabled.setAttribute("aria-label", "开启自动调度");
    enabled.addEventListener("change", () => { d.enabled = enabled.checked; commit(); });
    toggle.prepend(enabled); head.append(title, toggle);

    // The mode decides what a change of state does; switching redraws this editor.
    const modeBox = make("fieldset", undefined, "dispatch-modes");
    modeBox.append(make("legend", "调度方式"));
    for (const [value, info] of Object.entries(modes)) {
      const card = make("label", undefined, "dispatch-mode" + (d.mode === value ? " chosen" : "")), radio = make("input"), text = make("span");
      radio.type = "radio"; radio.name = "dispatch-mode"; radio.value = value; radio.checked = d.mode === value;
      radio.addEventListener("change", () => {
        d.mode = value; draft.dispatch = d; changed();
        editor(container, draft, changed, {...options, current});
        container.querySelector('input[name="dispatch-mode"]:checked')?.focus();
      });
      text.append(make("strong", info.label), make("small", info.text));
      card.append(radio, text); modeBox.append(card);
    }
    const channels = make("div", undefined, "dispatch-channels");
    const defaultRule = ruleByID(d, d.default_rule) || d.rules[0];
    for (const code of ["0","1","2"]) {
      const id = draft.naming?.channels?.[code];
      // Status mode shows what each state does to the scheduling switch instead of a group.
      const serving = code === "0" || code === "1" && defaultRule.review_serving;
      const item = make("div", undefined, "dispatch-channel" + (status || id ? "" : " missing"));
      item.append(make("span", `${code} · ${channelLabels[code]}`, "dispatch-code"),
        make("strong", status ? (serving ? "接客 · 调度开启" : "不接客 · 调度关闭") + (code === "1" ? "（默认规则）" : "") : id ? groupName(id) + (draft.naming?.carry?.[code]?.length ? ` + 携带 ${draft.naming.carry[code].length} 个` : "") : "未绑定"));
      channels.append(item);
    }
    const channelRow = make("div", undefined, "dispatch-channel-row"); channelRow.append(channels, link(status ? "名称格式在统一命名中修改" : "通道和携带分组在统一命名中修改", "naming"));

    const keyLabel = make("label", "管理员 Key"), key = make("input");
    key.type = "password"; key.autocomplete = "off"; key.spellcheck = false; key.value = d.admin_key; key.placeholder = "内置通道自动接管，无需填写";
    key.addEventListener("input", () => { d.admin_key = key.value.trim(); commit(); });
    keyLabel.append(key);
    keyLabel.hidden = true;
    const keyHint = make("p", `已自动接入 sub2api-z 内置管理员通道（无需手动填写管理员 Key），可直接开启自动调度、按状态码停调、503 统计与供应商管理。`, "field-hint");

    const stopBox = make("fieldset", undefined, "dispatch-group dispatch-stop");
    const stopLine = make("div", undefined, "stop-line"), stopInput = make("input");
    stopInput.id = "dispatch-stop-codes";
    stopInput.placeholder = "输入 400–599，多个用逗号分隔";
    stopInput.setAttribute("aria-label", "停调状态码");
    stopInput.spellcheck = false;
    stopInput.value = d.stop_codes.join(", ");
    const quick = make("div", undefined, "stop-quick"), stopHint = make("p", "", "field-hint");
    const showCodes = () => {
      for (const b of quick.children) b.setAttribute("aria-pressed", String(d.stop_codes.includes(Number(b.value))));
      const invalid = d.stop_codes.some(code => !Number.isInteger(code));
      stopInput.setAttribute("aria-invalid", String(invalid));
      stopHint.classList.toggle("danger-text", invalid || d.stop_codes.includes(503) || d.stop_codes.includes(429));
      stopHint.textContent = invalid ? "请输入 400–599 的整数，多个用逗号或空格分隔。" :
        d.stop_codes.includes(503) ? "选中 503 后，首次命中即停调，优先于下方 503 计数规则。" :
        d.stop_codes.includes(429) ? "选中 429 后，5h/7d 额度耗尽或普通限流也会永久关闭调度并需人工恢复（普通限流原版会自动冷却恢复，建议只保留 401、403）。" :
        d.stop_codes.length ? "保存后生效，独立于上方自动调度开关。清空只停止新增停调。" : "留空关闭。填写后独立生效，无需开启自动调度。";
    };
    const editCodes = () => {
      const values = stopInput.value.split(/[,，、\s]+/).filter(Boolean);
      d.stop_codes = [...new Set(values.map(v => /^[45]\d{2}$/.test(v) ? Number(v) : v))];
      showCodes(); commit();
    };
    stopInput.addEventListener("input", editCodes);
    for (const [code, label] of [[401,"认证失败"],[403,"拒绝访问"],[429,"限流"]]) {
      const b = make("button", String(code));
      b.type = "button"; b.value = String(code); b.title = label;
      b.addEventListener("click", () => {
        stopInput.value = (d.stop_codes.includes(code) ? d.stop_codes.filter(n => n !== code) : [...d.stop_codes, code]).join(", ");
        editCodes();
      });
      quick.append(b);
    }
    showCodes();
    stopLine.append(stopInput, quick);
    stopBox.append(make("legend","按状态码停调"), stopLine, stopHint,
      make("p","所有自有 OAuth 账号适用。探针检测或上游日志命中一次，就关闭该账号的调度和自动检测。处理后手动恢复，临时停调到期也不会自动开启。","field-hint"));

    const questions = make("div", undefined, "form-grid");
    // Same setting as「答错时」in the bank, offered here as a multi-select.
    const verdictBox = make("fieldset", undefined, "dispatch-verdicts");
    verdictBox.append(make("legend", "降智判定题（可多选，任一答错算降智）"));
    const verdictList = make("div", undefined, "dispatch-verdict-list");
    for (const t of draft.question_bank || []) {
      const item = make("label", undefined, "check dispatch-verdict" + (t.enabled ? "" : " disabled")), box = make("input");
      box.type = "checkbox"; box.checked = t.judge === "verdict"; box.setAttribute("aria-label", `判定题：${t.name}`);
      box.addEventListener("change", () => { t.judge = box.checked ? "verdict" : "observe"; review.replaceChildren(sourceLine()); commit(); });
      item.append(box, make("span", t.name + (t.enabled ? "" : "（已停用）")));
      verdictList.append(item);
    }
    verdictBox.append(verdictList);
    const probeLabel = make("label", "503 复测题（仅「复测清零」规则生效）"), probe = make("select");
    const bank = (draft.question_bank || []).filter(t => t.enabled);
    for (const t of bank) probe.append(new Option(t.name, t.id));
    if (!bank.some(t => t.id === d.probe_question)) probe.append(new Option("题目不存在或已停用", d.probe_question));
    probe.value = d.probe_question;
    probe.addEventListener("change", () => { d.probe_question = probe.value; commit(); });
    probe.setAttribute("aria-label", "503 复测题");
    probeLabel.append(probe); questions.append(probeLabel);

    const review = make("div", undefined, "dispatch-review");
    const sourceLine = () => { const source = reviewSource(draft, groupName, policyFor); return make("p", source.text, "field-hint" + (source.warn ? " warn" : "")); };
    review.append(sourceLine());

    // Shared by every rule: what counts as a 503, and the safety limits.
    const base = make("div", undefined, "dispatch-params dispatch-base");
    const counting = make("fieldset", undefined, "dispatch-group"); counting.append(make("legend", "503 计数（所有规则共用）"));
    const filters = make("div", undefined, "dispatch-filters");
    for (const [field, text] of [["count_overloaded_503","过载 503 计入"],["count_other_503","其他 503 计入"]]) {
      const label = make("label", undefined, "check"), input = make("input");
      input.type = "checkbox"; input.checked = d[field]; input.setAttribute("aria-label", text);
      input.addEventListener("change", () => { d[field] = input.checked; commit(); });
      label.append(input, make("span", text)); filters.append(label);
    }
    const filterHint = make("p", filterSummary(d), "field-hint dispatch-filter-hint");
    const pair = make("div", undefined, "dispatch-pair");
    pair.append(numberField(d, "window_seconds", "计数时间", "秒", limits).label, numberField(d, "probe_seconds", "503 后复测", "秒", limits).label);
    counting.append(filters, pair, filterHint);
    const safety = make("fieldset", undefined, "dispatch-group"); safety.append(make("legend", "安全保护"));
    safety.append(numberField(d, "breaker_percent", "熔断比例", "%", limits).label, numberField(d, "min_normal", `正常${w.noun}最少保留`, "个", limits).label);
    base.append(counting, safety);

    // Rule library: pick a rule, edit it below; changes stay in the draft.
    const rulesBox = make("section", undefined, "dispatch-rules");
    const rulesHead = make("div", undefined, "section-heading"), rulesText = make("div");
    rulesText.append(make("h3", "调度规则"), make("p", "每套规则包含 503 处理、微降智复查和降智冷却。在下方「套餐分配」选择各套餐使用哪套。"));
    rulesHead.append(rulesText);
    const bar = make("div", undefined, "dispatch-rule-bar"), ruleBody = make("div", undefined, "dispatch-rule-body");
    rulesBox.append(rulesHead, bar, ruleBody);
    const assignBox = make("section", undefined, "dispatch-rules dispatch-assign");
    const assignHead = make("div", undefined, "section-heading"), assignText = make("div");
    assignText.append(make("h3", "套餐分配"), make("p", "未单独分配的套餐跟随默认规则；还没读到套餐的账号也用默认规则。"));
    assignHead.append(assignText);
    const assignGrid = make("div", undefined, "dispatch-assign-grid");
    assignBox.append(assignHead, assignGrid);

    const button = (text, action, className = "text-button") => { const b = make("button", text, className); b.type = "button"; b.addEventListener("click", action); return b; };
    function renderBar() {
      const chips = d.rules.map(r => {
        const chip = button("", () => { current = r.id; confirming = false; renderRules(); commit(); }, "dispatch-rule-chip");
        chip.setAttribute("aria-pressed", String(r.id === current)); chip.title = r.name;
        const plans = usedBy(d, r.id).length;
        chip.append(make("span", r.name || "未命名", "dispatch-rule-name"));
        if (r.id === d.default_rule) chip.append(make("small", "默认", "badge teal"));
        else chip.append(make("small", plans ? `${plans} 个套餐` : "未使用"));
        return chip;
      });
      const add = button("+ 新建规则", () => { const r = {...ruleDefaults(), id:newID(d), name:uniqueName(d, "新规则")}; d.rules.push(r); current = r.id; confirming = false; renderAll(); commit(); });
      const copy = button("复制当前", () => { const src = ruleByID(d, current), r = {...src, id:newID(d), name:uniqueName(d, src.name + " 副本")}; d.rules.push(r); current = r.id; confirming = false; renderAll(); commit(); });
      add.disabled = copy.disabled = d.rules.length >= 20;
      bar.replaceChildren(...chips, add, copy);
    }
    function renderRules() {
      renderBar();
      const r = ruleByID(d, current);
      const top = make("div", undefined, "dispatch-rule-head");
      const nameLabel = make("label", "规则名称"), name = make("input");
      name.value = r.name; name.maxLength = 40; name.setAttribute("aria-label", "规则名称");
      name.addEventListener("input", () => { r.name = name.value; renderBar(); renderAssign(); commit(); });
      nameLabel.append(name);
      const used = make("p", "", "field-hint dispatch-rule-used");
      const plans = usedBy(d, r.id);
      used.textContent = (r.id === d.default_rule ? "默认规则 · " : "") + (plans.length ? "使用此规则：" + plans.join("、") : "暂无套餐使用此规则");
      const del = button("删除规则", () => {
        if (tiers.some(t => d.plan_rules[t] === r.id) && !confirming) { confirming = true; renderRules(); return; }
        remove(r.id);
      }, "text-button danger-text");
      const isDefault = r.id === d.default_rule;
      del.disabled = isDefault; if (isDefault) del.title = "默认规则不能删除，请先在「套餐分配」把默认改成其他规则";
      top.append(nameLabel, used, del);
      const parts = [top];
      if (confirming) {
        const refs = tiers.filter(t => d.plan_rules[t] === r.id).map(t => tierNames[t]), fallback = ruleByID(d, d.default_rule);
        const box = make("div", undefined, "policy-delete-panel dispatch-confirm");
        box.append(make("p", `「${r.name}」正在被 ${refs.join("、")} 使用。删除后这些套餐改为跟随默认规则「${fallback.name}」，保存后生效。`));
        const actions = make("div", undefined, "profile-add");
        actions.append(button("取消", () => { confirming = false; renderRules(); }, ""), button("解绑并删除", () => remove(r.id), "danger-text"));
        box.append(actions); parts.push(box);
      }
      const target = (key, caption, onChange) => {
        const label = make("label", caption), select = make("select");
        select.setAttribute("aria-label", caption);
        for (const [value, text] of Object.entries(targets[key].options)) select.append(new Option(value === "none" ? `不${w.move}（只记录）` : text, value));
        select.value = r[key]; select.addEventListener("change", () => { r[key] = select.value; onChange?.(); commit(); });
        label.append(select); return label;
      };
      const params = make("div", undefined, "dispatch-params");
      const g503 = make("fieldset", undefined, "dispatch-group"); g503.append(make("legend", "503 处理"));
      const action = make("label", "达到阈值后"), select = make("select");
      select.setAttribute("aria-label", "503 达到阈值后");
      for (const [value, caption] of Object.entries(actions503)) select.append(new Option(caption, value));
      select.value = r.action_503; select.addEventListener("change", () => { r.action_503 = select.value; commit(); renderRules(); });
      action.append(select);
      g503.append(numberField(r, "threshold_503", "503 次数", "次", ruleLimits).label, action, target("to_503", status ? "去向" : "换组去向", () => renderRules()));
      // 503 observation: the account waits in the mild channel for retests.
      const obsQ = make("label", "观察复测题"), obsSel = make("select");
      obsSel.setAttribute("aria-label", "503 观察复测题");
      obsSel.append(new Option("全部判定题", ""));
      for (const t of verdictQuestions(draft)) obsSel.append(new Option(t.name, t.id));
      if (r.obs_question && !verdictQuestions(draft).some(t => t.id === r.obs_question)) obsSel.append(new Option("题目不是启用的判定题", r.obs_question));
      obsSel.value = r.obs_question; obsSel.addEventListener("change", () => { r.obs_question = obsSel.value; commit(); });
      obsQ.append(obsSel);
      const fail503 = make("label", undefined, "check"), failBox = make("input");
      const obsFailLabel = "观察时连续 503 从第 2 轮起每轮计错";
      failBox.type = "checkbox"; failBox.checked = r.obs_503_fail; failBox.setAttribute("aria-label", obsFailLabel);
      failBox.addEventListener("change", () => { r.obs_503_fail = failBox.checked; commit(); });
      fail503.append(failBox, make("span", obsFailLabel));
      const obsOn = r.action_503 === "to_wobble" && r.to_503 === "1";
      for (const el of [obsSel, failBox]) el.disabled = !obsOn;
      const obsTo = target("obs_pass_to", "观察复测通过后");
      obsTo.querySelector("select").disabled = !obsOn;
      g503.append(obsQ, obsTo, fail503,
        make("p", obsOn ? "观察沿用微降智复查的间隔和轮数。取消勾选后，观察期间的 503 不计答错。" : `观察复测设置仅在「转微降智观察」且${status ? "" : "换组"}去向为微降智时生效。`, "field-hint"));
      const gReview = make("fieldset", undefined, "dispatch-group"); gReview.append(make("legend", "微降智复查"));
      gReview.append(target("verdict_to", status ? "正常账号判定答错后去" : "正常通道判定答错后去"), numberField(r, "review_minutes", "复查间隔", "分钟", ruleLimits).label, numberField(r, "pass_rounds", "连续正常回正常", "轮", ruleLimits).label,
        numberField(r, "fail_rounds", "连续答错判降智", "轮", ruleLimits).label,
        make("p",`普通复查中，${retest503Rule}。同轮多题只计一次，中断后重新计数。`,"field-hint"));
      const hold = make("label", undefined, "check"), holdBox = make("input");
      holdBox.type = "checkbox"; holdBox.checked = r.hold_recovered; holdBox.setAttribute("aria-label", "降智恢复后停在微降智");
      holdBox.addEventListener("change", () => { r.hold_recovered = holdBox.checked; commit(); });
      holdBox.disabled = r.recover_to === "0";
      if (holdBox.disabled) hold.title = "冷却复测通过后直接回正常时不适用";
      hold.append(holdBox, make("span", "降智恢复后停在微降智"));
      gReview.append(hold, make("p", `只影响冷却期满复测通过、进入微降智的账号：不再自动复查或${w.move}，检测结果只记录。从正常进入的仍按复查回正常或降智。`, "field-hint"));
      if (status) {
        const serve = make("label", undefined, "check"), serveBox = make("input");
        serveBox.type = "checkbox"; serveBox.checked = r.review_serving; serveBox.setAttribute("aria-label", "微降智时继续接客");
        serveBox.addEventListener("change", () => { r.review_serving = serveBox.checked; commit(); if (r.id === d.default_rule) { redraw(); container.querySelector('[aria-label="微降智时继续接客"]')?.focus(); } });
        serve.append(serveBox, make("span", "微降智时继续接客"));
        gReview.append(serve, make("p", "不勾选：微降智账号关闭调度开关，不对外，照常复查。勾选：只改名，调度开关保持开启。降智始终关闭调度开关。", "field-hint"));
      }
      const gCool = make("fieldset", undefined, "dispatch-group"); gCool.append(make("legend", "降智冷却"));
      const basisLabel = make("label", "冷却起算"), basis = make("select");
      basis.setAttribute("aria-label", "冷却起算");
      for (const [value, caption] of Object.entries(bases)) basis.append(new Option(caption, value));
      basis.value = r.cooldown_basis; basis.addEventListener("change", () => { r.cooldown_basis = basis.value; commit(); });
      basisLabel.append(basis);
      const retestMinutes = numberField(r, "retest_minutes", "复测间隔", "分钟", ruleLimits);
      retestMinutes.input.disabled = !r.auto_retest;
      const retest = make("label", undefined, "check"), check = make("input");
      check.type = "checkbox"; check.checked = r.auto_retest; check.setAttribute("aria-label", "冷却期满自动复测");
      check.addEventListener("change", () => { r.auto_retest = check.checked; retestMinutes.input.disabled = !check.checked; commit(); });
      retest.append(check, make("span", "冷却期满自动复测"));
      gCool.append(numberField(r, "cooldown_days", "首次冷却", "天", ruleLimits).label, numberField(r, "recool_days", "之后每次冷却", "天", ruleLimits).label,
        basisLabel, retest, retestMinutes.label, numberField(r, "retest_pass_rounds", "复测连续正常", "轮", ruleLimits).label,
        target("recover_to", "复测通过后去", () => renderRules()),
        make("p","期满后，判定题答错或连续两轮 503 都会再次冷却。","field-hint"));
      params.append(g503, gReview, gCool);
      parts.push(params);
      ruleBody.replaceChildren(...parts);
    }
    function remove(id) {
      for (const t of tiers) if (d.plan_rules[t] === id) delete d.plan_rules[t];
      d.rules = d.rules.filter(r => r.id !== id);
      current = d.default_rule; confirming = false;
      renderAll(); commit();
    }
    function renderAssign() {
      const options = (select, value, follow) => {
        if (follow) select.append(new Option(`跟随默认（${ruleByID(d, d.default_rule)?.name || "未设置"}）`, ""));
        for (const r of d.rules) select.append(new Option(r.name || "未命名", r.id));
        select.value = value || "";
      };
      const defLabel = make("label", "默认规则", "dispatch-assign-default"), def = make("select");
      def.setAttribute("aria-label", "默认调度规则"); options(def, d.default_rule, false);
      def.addEventListener("change", () => { d.default_rule = def.value; renderAll(); commit(); });
      defLabel.append(def);
      const items = tiers.map(t => {
        const label = make("label", tierNames[t]), select = make("select");
        select.setAttribute("aria-label", `${tierNames[t]} 调度规则`); options(select, d.plan_rules[t], true);
        select.addEventListener("change", () => { if (select.value) d.plan_rules[t] = select.value; else delete d.plan_rules[t]; confirming = false; renderBar(); renderRules(); commit(); });
        label.append(select); return label;
      });
      assignGrid.replaceChildren(defLabel, ...items);
    }
    function renderAll() { renderRules(); renderAssign(); }
    // The state strip above shows the default rule's switch behaviour.
    const redraw = () => { editor(container, draft, changed, {...options, current}); };
    renderAll();
    const hint = make("p", (status
      ? "所有账号默认自动：新账号按名称里的通道码接管，认不出的算正常，接管时不动调度开关。想自己掌控的账号，在账号表「检测策略」列关掉「自动调度」，系统就不再定时检测、复查或改它的状态。自动账号的调度开关由自动调度按状态维护，你手动改的开关会在下次状态变化时被覆盖。人工改状态在账号表「状态 / 分组」列或账号设置里选。复查间隔设为 0 时只用检测策略的定时结果。熔断：较多正常账号同时频繁 503 时暂停 10 分钟 503 处理，设为 0 关闭。"
      : "三个通道（含已绑定专属健康分组）的账号默认全部自动；想自己测试的账号，点账号表「分组」列的标签改为手动，自动调度就不会测试或换组它。复查间隔设为 0 时只用通道策略的定时结果。熔断：较多正常账号同时频繁 503 时暂停 10 分钟 503 换组，设为 0 关闭。") + "降智冷却：按最近使用时间起算时，冷却期内账号每被业务请求使用一次，就从那次使用重新计满天数（智商探针检测不算）；期满后不再顺延，回到正常" + w.noun + "后重新从首次算。", "field-hint");
    const info = make("p", summary(d, draft, current), "info-box dispatch-summary");
    container.replaceChildren(head, modeBox, channelRow, keyLabel, keyHint, stopBox, verdictBox, questions, review, base, rulesBox, assignBox, hint, info, syncSection(draft, make, changed), timelineSection(draft, make, changed));
  }
  // Read-only sync for the account manager, authenticated by its own token.
  function syncSection(draft, make, changed) {
    const box = make("section", undefined, "dispatch-sync");
    const title = make("div", undefined, "section-heading"), text = make("div");
    text.append(make("h3", "账号管理器同步"), make("p", "账号管理器用这个 Token 读取各账号是否降智（按最新有效判定题结论，答错算降智；全部正常和波动算正常，不按通道判断），并把 GPT 注册时间同步回来。"));
    title.append(text);
    const row = make("div", undefined, "dispatch-sync-row"), token = make("input");
    token.type = "password"; token.readOnly = true; token.value = draft.sync_token || ""; token.placeholder = "未开启"; token.setAttribute("aria-label", "同步 Token");
    const button = (label, action) => { const b = make("button", label); b.type = "button"; b.addEventListener("click", action); return b; };
    const status = make("p", "", "field-hint");
    const update = () => { token.value = draft.sync_token || ""; copy.disabled = clear.disabled = !draft.sync_token; generate.textContent = draft.sync_token ? "重新生成" : "生成 Token"; changed(); };
    const generate = button("生成 Token", () => {
      const bytes = crypto.getRandomValues(new Uint8Array(32));
      draft.sync_token = btoa(String.fromCharCode(...bytes)).replaceAll("+", "-").replaceAll("/", "_").replace(/=+$/, "");
      status.textContent = "已生成，保存后生效；旧 Token 随即失效。"; update();
    });
    const copy = button("复制", async () => {
      try { await navigator.clipboard.writeText(draft.sync_token); status.textContent = "已复制，请粘贴到账号管理器的插件同步设置。"; }
      catch { token.type = "text"; token.select(); status.textContent = "浏览器未允许写剪贴板，已显示 Token，请手动复制。"; }
    });
    const clear = button("停用", () => { delete draft.sync_token; status.textContent = "保存后停止同步。"; update(); });
    row.append(token, generate, copy, clear);
    const address = make("p", `接口地址：${location.origin}/account-monitor/api/sync/states`, "field-hint");
    box.append(title, row, address, status);
    update();
    return box;
  }
  // Display rule for the table's「状态时长」; the stored rounds are regrouped on save.
  const timelineDefaults = () => ({degrade_rounds:2, recover_rounds:1, streak_ignore_hours:2});
  function timelineSection(draft, make, changed) {
    const box = make("section", undefined, "dispatch-sync dispatch-timeline"); box.id = "timeline-settings-section";
    const title = make("div", undefined, "section-heading"), text = make("div");
    text.append(make("h3", "状态时间线"), make("p", "判定题答错和复测 503 计错都算降智，全部正常和有波动算正常。连续达到设定轮数才切换状态。「连续正常」忽略短于设定时长的降智段（0 表示不忽略）。保存后按已有记录重新计算，不影响调度和同步。"));
    title.append(text);
    const grid = make("div", undefined, "form-grid");
    for (const [field, label, unit, min, max] of [["degrade_rounds","连续几轮判定降智记为降智","轮",1,20],["recover_rounds","连续几轮正常记为恢复","轮",1,20],["streak_ignore_hours","连续正常忽略短于几小时的降智","小时",0,168],["upgrade_days","可升级所需连续正常天数","天",1,3650],["expiry_days","快到期提醒天数","天",1,3650]]) {
      const item = make("label", label), wrap = make("div", undefined, "input-unit"), input = make("input");
      input.type = "number"; input.min = min; input.max = max; input.step = 1; input.inputMode = "numeric"; input.setAttribute("aria-label", label);
      input.value = draft.timeline?.[field] ?? timelineDefaults()[field] ?? root.monitorModel.dayDefaults[field];
      input.addEventListener("input", () => { draft.timeline = {...timelineDefaults(), ...(draft.timeline || {}), [field]:input.value === "" ? NaN : Number(input.value)}; changed(); });
      wrap.append(input, make("span", unit)); item.append(wrap); grid.append(item);
    }
    box.append(title, grid, make("p", "主页面的三个快捷筛选只看付费账号。连续正常满设定天数为「可升级」，不足为「观察中」，不会自动升级。「快到期」只看仍有效且剩余时间不超过设定天数的账号。", "field-hint"));
    return box;
  }
  // The same record kinds read as group moves or as status changes.
  const kindNames = mode => { const move = mode === "status" ? "改状态" : "换组";
    return {stop:"状态码停调", stop_failed:"停调未确认", resume:"恢复调度", move, move_failed:move + "失败", skip:"取消" + move, round:"复查", cooldown:"冷却", adopt:"接管", human:mode === "status" ? "人工改状态" : "人工改组", mode:"手动/自动", breaker:"熔断"}; };
  const channelNames = {0:"正常", 1:"微降智", 2:"降智"};
  function eventView(event, mode) {
    const path = event.from && event.to && event.from !== event.to ? `${channelNames[event.from]} → ${channelNames[event.to]}` : "";
    const tone = {stop:"red", stop_failed:"amber", resume:"green", move:"green", move_failed:"red", breaker:"red", skip:"", round:"amber", cooldown:"red", human:"blue", mode:"", adopt:"teal"}[event.kind] ?? "";
    return {kind:kindNames(mode)[event.kind] || event.kind, tone, path, account:event.account_id ? `${event.name || "账号"} · #${event.account_id}` : "全部账号"};
  }
  const shortTime = value => new Date(value).toLocaleString("zh-CN", {month:"numeric", day:"numeric", hour:"2-digit", minute:"2-digit", hour12:false});
  // Compact table badge for one account; null when nothing needs showing.
  // statusMode: the page offers its own status and auto/manual controls, so the
  // texts name a change of status instead of a move between groups.
  function badge(view, statusMode = false) {
    if (!view) return null;
    const move = statusMode ? "改状态" : "换组", byHand = statusMode ? "人工改状态" : "人工移动分组", into = statusMode ? "改为" : "移入";
    const lines = [view.reason].filter(Boolean);
    let text, tone, next = view.mode === "manual" ? "auto" : "manual";
    if (view.mode === "manual") {
      text = {normal:"手动管理", review:"微降智 · 手动", cooldown:"降智 · 手动"}[view.phase]; tone = "";
      lines.push(`你自己测试和${move}，自动调度不会动它。点击交给自动调度。`);
      if (view.phase === "review") lines.push("交给自动后从 0 开始计连续轮数。");
      if (view.phase === "cooldown") lines.push("交给自动后按最近一次判定题答错时间计算冷却。");
    } else if (view.phase === "review" && view.hold) {
      text = "微降智 · 停留"; tone = "amber";
      if (view.held) lines.push(`503 观察复测通过，按规则停在微降智：不再自动复查或${move}，检测结果只记录。需要时${byHand}。点击改为手动。`); else lines.push(`冷却期满复测通过后进入微降智，按规则停在这里：不再自动复查或${move}，检测结果只记录。需要时${byHand}，或在规则里取消「降智恢复后停在微降智」。点击改为手动。`);
    } else if (view.phase === "review") {
      const label = view.reason === "503" ? "503 观察" : "复查";
      text = view.fail_streak ? `${label} · 错 ${view.fail_streak}/${view.need_fail}` : `${label} · 对 ${view.pass_streak || 0}/${view.need_pass}`; tone = "amber";
      lines.push("按轮计数：一轮里测到的判定题全部答对算一轮正常。");
      lines.push("按规则的复查间隔检测，策略定时结果也计入。点击改为手动。");
      if (view.reason !== "503" || view.obs_503_fail) lines.push(retest503Rule + "。");
      else lines.push("503 或超时不计轮次，也不打断连续答对或答错的计数。");
      if (view.reason === "503" && view.since) lines.push("进入时间：" + shortTime(view.since));
    } else if (view.phase === "cooldown") {
      if (view.expired) { text = view.need_pass ? `冷却已满 · 对 ${view.pass_streak || 0}/${view.need_pass}` : "冷却已满 · 待复测"; tone = "amber";
        lines.push(`${view.auto_retest ? "自动复测中，手动检测也计入" : "等你手动检测判定题"}：连续 ${view.need_pass || 1} 轮正常后按规则恢复，答错或连续两轮 503 再冷却。`); }
      else { text = view.until ? "冷却至 " + shortTime(view.until) : "降智冷却"; tone = "red";
        if (view.cooldown_days) lines.push(`第 ${view.cooldown_round || 1} 次冷却 · ${view.cooldown_days} 天，${view.cooldown_basis === "entered" ? "从进入冷却时起算" : "从最近使用时间起算，期间被使用会顺延"}。`); }
      lines.push("点击改为手动。");
    } else if (view.hits) { text = `503 ${view.hits}/${view.threshold}`; tone = "amber"; next = ""; lines.push(view.action_503 === "none" ? "仅显示计数；此套餐的规则不处理 503。" : `计数时间内的 503 次数，达到后${into}${view.to_503 === "2" ? "降智" : "微降智"}`); }
    else return null;
    if (view.pending_503) lines.push("复测 503 进度 1/2，下一轮判定题仍为 503 则计一轮降智。");
    if (view.counted_503) lines.push(`复测已连续 ${view.counted_503 + 1} 轮 503，已计 ${view.counted_503} 轮降智。下一轮仍为 503 就再计一轮。`);
    if (view.rule) lines.push(`调度规则：${view.rule}`);
    if (view.busy) lines.push("正在自动检测或" + move);
    return {text, tone, title:lines.join("\n"), next};
  }
  function status(snapshot) {
    const s = snapshot?.dispatch;
    if (!s) return null;
    const held = Object.keys(s.stops || {}).length;
    if (!s.enabled && !s.watching && !held && !s.error) return null;
    if (s.error) return {text:(s.enabled ? "自动调度异常：" : "状态码停调异常：") + s.error, tone:"error", title:s.error + "\n点击打开自动调度设置"};
    if (!s.enabled) return {text:held ? `状态码停调 · ${held} 个待处理` : "状态码停调 · 监测中", tone:held ? "warn" : "", title:"点击查看调度记录"};
    if (s.breaker_until) return {text:"熔断中，至 " + shortTime(s.breaker_until) + " 恢复 503 处理", tone:"warn", title:s.notice || "短时间内较多账号同时 503"};
    return {text:`自动调度 · 复查 ${s.review} · 冷却 ${s.cooldown} · 手动 ${s.manual || 0}` + (held ? ` · 待处理 ${held}` : ""), tone:held ? "warn" : "", title:s.notice ? "最近：" + s.notice : "运行中"};
  }
  const api = {countsSummary, timelineDefaults, defaults, ruleDefaults, migrate, config, validate, summary, reviewSource, editor, badge, status, eventView, modes, isStatus, kindNames, channelNames};
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.monitorDispatch = api;
})(typeof window !== "undefined" ? window : globalThis);
