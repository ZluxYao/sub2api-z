"use strict";
(() => {
  const keys = ["pro500", "pro200", "pro100", "plus", "team", "go", "free"];
  const tierNames = ["Pro 500", "Pro 200", "Pro 100", "Plus", "Team", "Go", "Free"];
  const defaultCodes = {pro500:"1", pro200:"2", pro100:"3", plus:"4", team:"0", go:"5", free:"6"};
  const format = "{通道码}{档位码} {套餐} {邮箱}";
  const tokens = /\{(通道码|状态码|档位码|套餐|邮箱)\}/g;
  const newRule = () => ({format, tiers:Object.fromEntries(keys.map(key => [key, {code:defaultCodes[key], label:key}]))});
  // Rules saved before v0.5.38 have no Go tier: same rule as the backend (code 5, else smallest free code).
  function upgrade(rule) {
    if (!rule?.tiers || rule.tiers.go) return rule;
    const used = new Set(Object.values(rule.tiers).map(t => t.code));
    let code = "5";
    for (let n = 0; used.has(code) && n < 10000; n++) code = String(n);
    rule.tiers.go = {code, label:"go"};
    return rule;
  }
  function validate(rule) {
    const bound = new Set();
    for (const [code,id] of Object.entries(rule.channels || {})) {
      if (!["0","1","2"].includes(code) || !Number.isSafeInteger(id) || id < 1 || bound.has(id)) throw Error("每个通道只能绑定一个通道码。");
      bound.add(id);
    }
    for (const [code, ids] of Object.entries(rule.carry || {})) {
      if (!["0","1","2"].includes(code) || !Array.isArray(ids) || ids.length > 200) throw Error("携带分组只能配在 0、1、2 三个通道下，每个通道最多 200 个。");
      if (ids.some(id => !Number.isSafeInteger(id) || id < 1) || new Set(ids).size !== ids.length) throw Error("携带分组无效或重复。");
      if (ids.some(id => bound.has(id))) throw Error("通道的主分组不能同时作为携带分组。");
    }
    const f = rule.format;
    if (Array.from(f).length > 100 || /[{}\r\n\t]/.test(f.replace(tokens, "")) || !f.endsWith("{邮箱}") || f.split("{邮箱}").length !== 2 || !(f.includes("{状态码}") || f.includes("{通道码}")) || !(f.includes("{档位码}") || f.includes("{套餐}"))) {
      throw Error("名称格式须包含 {通道码}、{档位码} 或 {套餐}，并以唯一的 {邮箱} 结尾。");
    }
    const seen = new Set();
    for (const key of keys) {
      const {code, label} = rule.tiers[key];
      if (!/^\d{1,4}$/.test(code) || seen.has(code)) throw Error("档位码须为互不重复的 1–4 位数字。");
      if (!label.trim() || Array.from(label).length > 30 || /[{}\r\n\t]/.test(label)) throw Error("请填写 1–30 字的套餐名称。");
      seen.add(code);
    }
  }
  const aliases = new Map(Object.entries({promax:"pro500",pro500:"pro500",pro:"pro200",chatgptpro:"pro200",pro200:"pro200",prolite:"pro100",pro100:"pro100",plus:"plus",go:"go",chatgptgo:"go",team:"team",selfservebusinessusagebased:"team",selfservebusinessprolite:"team",free:"free",basic:"free"}));
  function emailOf(official, name) {
    const email = official || name.trim().split(/\s+/).pop();
    return /^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(email) ? email : "";
  }
  const channelLabels = {0:"不降智",1:"微降",2:"降智"};
  function channelCode(rule, groups) {
    const channels = Object.entries(rule.channels || {});
    if (!channels.length) throw Error("请先在统一命名里绑定通道。");
    const matches = channels.filter(([, id]) => groups?.includes(id));
    if (!matches.length) throw Error("未匹配命名通道，保留原名。");
    if (matches.length > 1) throw Error("同时属于多个命名通道，保留原名。");
    return matches[0][0];
  }
  function channelCodeForAccount(rule, groups, customHealthy) {
    const healthy = Array.isArray(customHealthy) ? customHealthy.filter(id => Number.isSafeInteger(id) && id > 0) : [];
    if (!healthy.length) return channelCode(rule, groups);
    const ch = rule?.channels || {};
    const has = id => !!id && Array.isArray(groups) && groups.includes(id);
    const has0 = has(ch["0"]), has1 = has(ch["1"]), has2 = has(ch["2"]);
    if ((has1 && has2) || (has1 && has0) || (has2 && has0)) throw Error("同时属于多个命名通道，保留原名。");
    if (has1) return "1";
    if (has2) return "2";
    if (has0 || healthy.some(has)) return "0";
    throw Error("未匹配命名通道，保留原名。");
  }
  // Same as the backend's NamingRule.channelGroupsForAccount: in channel `to` an
  // account gets its bound healthy groups when moving to normal ("0") if set,
  // otherwise the channel's own group + carried groups; groups outside stay.
  function channelGroupsForAccount(rule, current, to, customHealthy) {
    const healthy = Array.isArray(customHealthy) ? customHealthy.filter(id => Number.isSafeInteger(id) && id > 0) : [];
    const owned = new Set([...Object.values(rule?.channels || {}), ...Object.values(rule?.carry || {}).flat(), ...healthy]);
    const target = to === "0" && healthy.length ? healthy : [rule?.channels?.[to], ...(rule?.carry?.[to] || [])];
    const next = new Set([...target, ...(current || []).filter(id => !owned.has(id))]);
    next.delete(undefined);
    return [...next].sort((a, b) => a - b);
  }
  function channelGroups(rule, current, to) {
    return channelGroupsForAccount(rule, current, to, null);
  }
  // What an account's groups lack or have too much for the channel it is in;
  // null when it is in no channel or already matches.
  function carryGap(rule, groups, customHealthy) {
    let code;
    try { code = channelCodeForAccount(rule || {}, groups, customHealthy); } catch { return null; }
    const want = new Set(channelGroupsForAccount(rule, groups, code, customHealthy)), have = new Set(groups || []);
    const missing = [...want].filter(id => !have.has(id)), extra = [...have].filter(id => !want.has(id));
    return missing.length || extra.length ? {code, missing, extra} : null;
  }
  // The code an account's name carries: its kept status in status mode, else the
  // naming channel among its groups (honoring per-account bound healthy groups).
  function channelOf(config, account) {
    if (config?.dispatch?.enabled && config.dispatch.mode === "status") {
      if (!["0","1","2"].includes(account?.channel)) throw Error("账号状态尚未读取，保留原名。");
      return account.channel;
    }
    const customHealthy = account?.id != null ? config?.account_healthy_groups?.[String(account.id)] : null;
    return channelCodeForAccount(config?.naming || {}, account?.group_ids, customHealthy);
  }
  function generate(rule, grade, metadata, currentName) {
    const tier = aliases.get((metadata?.plan || "").toLowerCase().replace(/[\s_-]+/g,""));
    if (!tier) throw Error("当前账号没有可匹配的套餐，已保留原名。");
    const email = emailOf(metadata?.email, currentName);
    if (!email) throw Error("未识别到账号邮箱，已保留原名。");
    if (!["0", "1", "2"].includes(grade)) throw Error("请选择账号状态。");
    const values = {通道码:grade, 状态码:grade, 档位码:rule.tiers[tier].code, 套餐:rule.tiers[tier].label, 邮箱:email};
    const name = rule.format.replace(tokens, (_, key) => values[key]);
    if (name.length > 200) throw Error("生成的名称超过 200 个字符。");
    return name;
  }
  function editor(container, draft, changed, groups) {
    const statusMode = draft.dispatch?.mode === "status";
    const rule = upgrade(draft.naming) || newRule();
    const make = (tag, text, className) => {const el=document.createElement(tag); if(text) el.textContent=text; if(className) el.className=className; return el;};
    const preview = make("p"); preview.className = "field-hint";
    function update() {
      try {validate(rule); preview.textContent = "微降 Team 示例　" + generate(rule,"1",{plan:"team",email:"demo@example.com"},"");}
      catch (error) {preview.textContent=error.message;}
    }
    function input(obj, key, title, limit) {
      const el = make("input"); el.value=obj[key]; el.maxLength=limit; el.setAttribute("aria-label", title);
      el.addEventListener("input", () => {obj[key]=el.value;draft.naming=rule;update();changed();});return el;
    }
    const formatLabel = make("label","名称格式");formatLabel.append(input(rule,"format","名称格式",100));
    const grid = make("div");grid.className="naming-grid";
    for(const title of ["官方套餐","档位码","名称中的套餐"]) grid.append(make("strong",title));
    keys.forEach((key,i) => grid.append(make("span",tierNames[i]), input(rule.tiers[key],"code",tierNames[i]+" 档位码",4), input(rule.tiers[key],"label",tierNames[i]+" 名称",30)));
    const bindings = make("div"); bindings.className = "channel-bindings";
    for (const [code, name] of Object.entries(channelLabels)) {
      const text = `${code} · ${name}`;
      const label = make("label",text), select = make("select");
      select.setAttribute("aria-label", `${text} 通道`);
      select.append(new Option("选择通道", ""));
      for (const group of groups) select.append(new Option(group.name, String(group.id)));
      const id = rule.channels?.[code];
      if (id && !groups.some(group => group.id === id)) select.append(new Option(`通道 #${id}（目录中未找到）`,String(id)));
      select.value = id ? String(id) : "";
      select.addEventListener("change", () => {
        rule.channels ||= {};
        if (select.value) rule.channels[code] = Number(select.value);
        else delete rule.channels[code];
        // A channel's own group cannot also be carried.
        for (const [key, ids] of Object.entries(rule.carry || {})) setCarry(key, ids.filter(g => !Object.values(rule.channels).includes(g)));
        draft.naming=rule;update();changed();renderCarry();
      });
      label.append(select);bindings.append(label);
    }
    // Carried groups: the packages that come with a channel. Moving an account
    // to a channel swaps its groups to that channel's whole set.
    const carry = make("div", undefined, "carry-groups"), opened = new Set();
    const groupName = id => groups.find(g => g.id === id)?.name || `通道 #${id}（目录中未找到）`;
    function setCarry(code, ids) {
      rule.carry ||= {};
      if (ids.length) rule.carry[code] = ids; else delete rule.carry[code];
      if (!Object.keys(rule.carry).length) delete rule.carry;
    }
    function renderCarry() {
      const mains = new Set(Object.values(rule.channels || {}));
      const head = make("div", undefined, "carry-head");
      head.append(make("strong", "默认携带分组"), make("p", "各通道默认自带的分组（如默认正常通道带上一整套业务分组）。恢复正常时：未单独绑定健康分组的账号使用这里设置的默认正常分组；已在单账号「设置」中绑定专属健康分组的账号自动恢复到自己的健康分组。", "field-hint"));
      const blocks = Object.entries(channelLabels).map(([code, name]) => {
        const picked = rule.carry?.[code] || [], box = make("details", undefined, "carry-channel"), summary = make("summary");
        box.open = opened.has(code);
        box.addEventListener("toggle", () => { box.open ? opened.add(code) : opened.delete(code); });
        const count = make("span", picked.length ? `已选 ${picked.length} 个` : "不携带", "badge" + (picked.length ? " teal" : ""));
        const names = make("span", picked.map(groupName).join("、"), "carry-names");
        summary.append(make("strong", `${code} · ${name}`), count, names);
        const list = make("div", undefined, "account-group-options");
        // Known groups first, then picked ones the directory no longer lists.
        const options = [...groups.filter(g => !mains.has(g.id)), ...picked.filter(id => !groups.some(g => g.id === id)).map(id => ({id, name:groupName(id)}))];
        for (const group of options) {
          const item = make("label", undefined, "check account-group-option"), check = make("input");
          check.type = "checkbox"; check.value = String(group.id); check.checked = picked.includes(group.id);
          check.setAttribute("aria-label", `${code} · ${name} 携带 ${group.name}`);
          check.addEventListener("change", () => {
            const now = rule.carry?.[code] || [];
            setCarry(code, check.checked ? [...now, group.id].sort((a, b) => a - b) : now.filter(id => id !== group.id));
            draft.naming = rule; update(); changed();
            const fresh = rule.carry?.[code] || [];
            count.textContent = fresh.length ? `已选 ${fresh.length} 个` : "不携带"; count.className = "badge" + (fresh.length ? " teal" : "");
            names.textContent = fresh.map(groupName).join("、");
          });
          const text = make("span", group.name); text.title = `${group.name} · #${group.id}`;
          item.append(check, text); list.append(item);
        }
        if (!options.length) list.append(make("p", "没有可携带的分组。", "field-hint"));
        box.append(summary, list);
        return box;
      });
      carry.replaceChildren(head, ...blocks);
    }
    renderCarry();
    // Status mode needs no group binding: the code comes from the account's status.
    const source = make("p", "当前调度方式为「状态标记」：{通道码} 取账号状态（0 正常、1 微降智、2 降智），不需要绑定分组。", "field-hint");
    container.replaceChildren(formatLabel,...(statusMode ? [source] : [bindings,carry]),grid,preview);update();
  }
  window.monitorNaming = {newRule,upgrade,validate,generate,editor,channelCode,channelCodeForAccount,channelOf,channelGroups,channelGroupsForAccount,carryGap,emailOf,keys,tierNames,aliases};
})();
