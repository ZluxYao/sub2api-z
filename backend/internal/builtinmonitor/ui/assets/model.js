"use strict";
// Pure view helpers: filtering never changes the saved monitoring scope.
(function (root) {
  const api = {
    upstreamLog(record) {
      const code = Number(record.code);
      const message = String(record.message || "").trim();
      const overloaded = code === 503 && /(?:^|[^a-z])overload(?:ed)?(?:$|[^a-z])|过载/i.test([message, record.detail].filter(Boolean).join(" "));
      const recovered = /^recovered upstream error\b/i.test(message);
      const generic = !message || /^(?:upstream request failed(?: after retries)?|upstream error|service unavailable)(?:[ .:：-]*\d{3})?[ .]*$/i.test(message) || /^上游请求失败(?:明细不完整)?$/.test(message);
      let title;
      if (overloaded) title = "上游服务器过载";
      else if (recovered) title = "上游请求错误（已恢复）";
      else if (/[\u4e00-\u9fff]/.test(message) && !generic) title = message;
      else title = ({400:"上游请求参数错误",401:"上游认证或权限错误",403:"上游拒绝访问",404:"上游接口或模型不存在",408:"上游请求超时",429:"上游请求限流",500:"上游内部错误",502:"上游请求失败",503:"上游服务暂不可用",504:"上游响应超时",520:"上游返回未知错误",529:"上游服务器过载"})[code] || "上游请求异常";
      return {title, overloaded, incomplete:generic && !record.detail};
    },
    toPolicies(raw, accounts = []) {
      const c=api.toBank(raw); if(c.policies) return api.scheduleInPolicies(c);
      const legacy=structuredClone(c);
      c.policies=[]; c.group_policies={}; c.account_policies={}; c.default_policy_id="default";
      const add=(id,name,ids,auto)=>{c.policies.push({id,name,model:c.model||"",reasoning:c.reasoning||"medium",interval_minutes:c.interval_minutes||60,timeout_seconds:c.timeout_seconds||120,scheduled:!!c.enabled && api.questions(c,auto).some(t=>t.enabled),question_ids:[...ids],auto_question_ids:[...auto]});return id;};
      const auto=ids=>api.questions(c,ids).filter(t=>!t.manual_only).map(t=>t.id);
      add("default","默认策略",c.default_question_ids,auto(c.default_question_ids));
      const ranked=Object.keys(c.group_profiles||{}).sort((a,b)=>c.group_profiles[a].priority-c.group_profiles[b].priority || Number(a)-Number(b));
      for(const key of [...new Set([...(c.group_ids||[]).map(String),...Object.keys(c.group_profiles||{})])].sort()) {
        const p=c.group_profiles?.[key], ids=p?.question_ids||c.default_question_ids;
        const pid=p ? add("group_"+key,"通道 #"+key+" 策略",ids,p.schedule_override ? ids : auto(ids)) : "default";
        c.group_policies[key]={policy_id:pid,priority:p ? ranked.indexOf(key)+1 : 100000,schedule:(c.all_accounts || (c.group_ids||[]).includes(Number(key))) && c.enabled ? "inherit" : "off"};
      }
      for(const [key,ids] of Object.entries(c.account_questions||{})) {
        const id=add("account_"+key,"账号 #"+key+" 策略",ids,auto(ids));
        c.account_policies[key]=id;
        const account=accounts.find(a=>String(a.id)===key)||{id:Number(key),group_ids:[]};
        c.policies.find(p=>p.id===id).scheduled=!!legacy.enabled && api.selected(account,legacy) && auto(ids).length>0;
      }
      for(const id of c.account_ids||[]) if(!c.account_policies[id]) {const a=accounts.find(a=>a.id===id);const ts=api.profiles(legacy,id,a?.group_ids||[]);c.account_policies[id]=add("account_"+id,"账号 #"+id+" 策略",ts.map(t=>t.id),ts.filter(t=>!t.manual_only).map(t=>t.id));}
      for(const id of c.excluded_account_ids||[]) c.account_policies[id]="off";
      // Legacy scope and profile priority were independent. Preserve effective automatic
      // questions for existing multi-group accounts when channel-level policies cannot.
      for(const account of accounts) {
        if(c.account_policies[account.id])continue;
        const previous=api.profiles(legacy,account.id,account.group_ids||[]);
        const wanted=previous.filter(t=>t.enabled&&!t.manual_only);
        const scheduled=!!legacy.enabled && api.selected(account,legacy) && wanted.length>0;
        const choice=api.policyChoice(c,account.id,account.group_ids||[]);
        const actual=choice.scheduled ? api.policyQuestions(c,choice.policy,choice.policy?.auto_question_ids||[]).filter(t=>t.enabled) : [];
        if(scheduled!==!!actual.length || scheduled && JSON.stringify(wanted.map(t=>t.id))!==JSON.stringify(actual.map(t=>t.id))) {
          const id=add("account_"+account.id,"账号 #"+account.id+" 迁移策略",previous.map(t=>t.id),previous.filter(t=>!t.manual_only).map(t=>t.id));
          c.policies.find(p=>p.id===id).scheduled=scheduled;c.account_policies[account.id]=id;
        }
      }
      c.group_ids=[];c.account_ids=[];c.excluded_account_ids=[];delete c.group_profiles;delete c.account_questions;delete c.account_profiles;
      return api.scheduleInPolicies(c);
    },
    scheduleInPolicies(c) {
      // v0.5.4 allowed channel switches independent of a shared policy. Keep
      // the old behavior by sharing one variant for each conflicting policy.
      const variants = new Map();
      for (const [group, binding] of Object.entries(c.group_policies)) {
        if (!["on", "off"].includes(binding.schedule)) continue;
        const base = api.policy(c, binding.policy_id);
        const scheduled = binding.schedule === "on";
        if (base && base.scheduled !== scheduled) {
          if (!variants.has(base.id)) {
            let id = "schedule_" + group;
            let serial = 0;
            while (api.policy(c,id)) id = `schedule_${group}_${++serial}`;
            const suffix = scheduled ? "（定时）" : "（未定时）";
            let name = base.name;
            while (new TextEncoder().encode(name + suffix).length > 160) name = Array.from(name).slice(0,-1).join("");
            c.policies.push({...structuredClone(base), id, name:name + suffix, scheduled});
            variants.set(base.id,id);
          }
          binding.policy_id = variants.get(base.id);
        }
        binding.schedule = "inherit";
      }
      return c;
    },
    policy(config,id) {return (config.policies||[]).find(p=>p.id===id);},
    // Status mode (see dispatch_status.go): the plugin keeps the three states and
    // stamps each account with its code; the official groups are never changed.
    statusMode(config) {return !!config?.dispatch?.enabled && config.dispatch.mode==="status";},
    // What an account inherits a policy from: its groups, plus its status as a
    // negative pseudo-ID (same encoding as the backend's statusOwner).
    statusOwner(code) {return ({0:-1,1:-2,2:-3})[code];},
    owners(account) {const owner=api.statusOwner(account?.channel), groups=account?.group_ids||[];return owner ? [...groups,owner] : groups;},
    policyChoice(config,id,groups=[]) {
      const fallback=api.policy(config,config.default_policy_id);
      // A supplier channel's own policy ranks first, like the backend.
      const picked=id<0 ? config.site_channels?.find(ch=>ch.id===id)?.policy_id || "off" : (config.suppliers||[]).flatMap(p=>p.channels||[]).find(c=>!c.legacy&&id&&c.account_id===id&&c.policy_id)?.policy_id;
      if(picked) return {policy:api.policy(config,picked)||fallback,scheduled:picked!=="off" && !!api.policy(config,picked)?.scheduled,selected:picked!=="off",kind:"supplier",off:picked==="off"};
      const own=config.account_policies?.[String(id)];
      if(own) return {policy:api.policy(config,own)||fallback,scheduled:own!=="off" && !!api.policy(config,own)?.scheduled,selected:own!=="off",kind:"account",off:own==="off"};
      // The status ranks above the groups, like the backend.
      const code=["0","1","2"].find(c=>groups.includes(api.statusOwner(c)) && config.status_policies?.[c]);
      if(code) {const bound=config.status_policies[code],p=api.policy(config,bound);return {policy:p||fallback,scheduled:bound!=="off" && !!p?.scheduled,selected:bound!=="off",kind:"status",code,off:bound==="off"};}
      const gs=[...new Set(groups)].filter(g=>config.group_policies?.[String(g)]).sort((a,b)=>config.group_policies[a].priority-config.group_policies[b].priority || a-b);
      if(gs.length) {const b=config.group_policies[gs[0]],p=api.policy(config,b.policy_id)||fallback;return {policy:p,scheduled:b.policy_id!=="off" && (b.schedule==="on" || b.schedule!=="off" && p?.scheduled),selected:b.policy_id!=="off",kind:"group",id:gs[0],off:b.policy_id==="off"};}
      return {policy:fallback,scheduled:!!config.all_accounts && !!fallback?.scheduled,selected:!!config.all_accounts,kind:"global"};
    },
    policyQuestions(config,p,ids) {return api.questions(config,ids).map(t=>({...t,model:t.model||p?.model||"",reasoning:t.reasoning||p?.reasoning||"medium",manual_only:!(p?.auto_question_ids||[]).includes(t.id)}));},
    policyConfig(config,id,groups=[]) {const p=api.policyChoice(config,id,groups).policy;return {...config,model:p?.model||"",reasoning:p?.reasoning||"medium",timeout_seconds:p?.timeout_seconds||120};},
    selected(account, config) {
      if(config.policies) return api.policyChoice(config,account.id,api.owners(account)).selected;
      if ((config.excluded_account_ids || []).includes(account.id)) return false;
      return !!config.all_accounts || (config.account_ids || []).includes(account.id) ||
        (account.group_ids || []).some(id => (config.group_ids || []).includes(id));
    },
    groupName(id, directory = []) {
      return directory.find(g => g.id === id)?.name || `分组 #${id}`;
    },
    groups(accounts, configuredIDs = [], directory = []) {
      const counts = new Map(configuredIDs.map(id => [id, 0]));
      for (const account of accounts) {
        for (const id of new Set(account.group_ids || [])) counts.set(id, (counts.get(id) || 0) + 1);
      }
      return [...counts].sort(([a], [b]) => a - b).map(([id, count]) => ({id, count, name: api.groupName(id, directory)}));
    },
    profileSource(config, id, groupIDs = []) {
      if(config.policies) return api.policyChoice(config,id,groupIDs);
      if (config.account_questions?.[String(id)] || config.account_profiles?.[String(id)]) return {kind:"account"};
      const candidates = [...new Set(groupIDs)].filter(gid => config.group_profiles?.[String(gid)]);
      candidates.sort((a,b) => config.group_profiles[String(a)].priority - config.group_profiles[String(b)].priority || a-b);
      return candidates.length ? {kind:"group", id:candidates[0]} : {kind:"global"};
    },
    profiles(config, id, groupIDs = []) {
      if(config.policies) {const p=api.policyChoice(config,id,groupIDs).policy;return api.policyQuestions(config,p,p?.question_ids||[]);}
      const source = api.profileSource(config,id,groupIDs);
      if (config.question_bank) {
        const ids = source.kind === "account" ? config.account_questions[String(id)] : source.kind === "group" ? config.group_profiles[String(source.id)].question_ids : config.default_question_ids;
        const tests = api.questions(config, ids);
        return source.kind === "group" && config.group_profiles[String(source.id)].schedule_override ? tests.map(t=>({...t,manual_only:false})) : tests;
      }
      return source.kind === "account" ? config.account_profiles[String(id)] : source.kind === "group" ? config.group_profiles[String(source.id)].tests : config.tests;
    },
    manualProfiles(config,id,groups=[]) { const bank=config.policies ? api.policyQuestions(config,api.policyChoice(config,id,groups).policy,(config.question_bank||[]).map(t=>t.id)) : config.question_bank || api.profiles(config,id,groups); return bank.filter(t=>t.enabled); },
    resultProfiles(config,account) {
      const owners=api.owners(account), tests=api.profiles(config,account.id,owners), seen=new Set(tests.map(t=>t.id));
      const resultIDs=new Set((account.tests || []).map(t=>t.id));
      return [...tests,...api.manualProfiles(config,account.id,owners).filter(t=>!seen.has(t.id) && resultIDs.has(t.id))];
    },
    groupScheduled(config,id) {
      const p=config.group_profiles?.[String(id)];
      const ts=api.questions(config,p ? p.question_ids : config.default_question_ids);
      return ts.filter(t=>t.enabled && (p?.schedule_override || !t.manual_only));
    },
    sameIDs(a = [], b = []) {
      return JSON.stringify([...new Set(a)].sort((x,y)=>x-y)) === JSON.stringify([...new Set(b)].sort((x,y)=>x-y));
    },
    questionMode(test) { return !test.enabled ? "已停用" : test.manual_only ? "仅手动" : "定时 + 手动"; },
    questions(config, ids = []) {
      const selected = new Set(ids);
      return (config.question_bank || []).filter(t => selected.has(t.id));
    },
    loadConfig(defaults, raw = {}) {
      const merged = {...structuredClone(defaults), ...structuredClone(raw)};
      if (defaults.context503) merged.context503 = {...defaults.context503,...raw.context503};
      if (defaults.manual_test) merged.manual_test = {...defaults.manual_test, ...raw.manual_test};
      if (Object.hasOwn(raw, "question_bank") && !Object.hasOwn(raw, "tests")) delete merged.tests;
      // v0.5.38 adds the Go plan; same upgrade rule as the backend (code 5, else smallest free code).
      if (merged.naming?.tiers && !merged.naming.tiers.go) {
        const used = new Set(Object.values(merged.naming.tiers).map(t => t.code));
        let code = "5";
        for (let n = 0; used.has(code) && n < 10000; n++) code = String(n);
        merged.naming.tiers.go = {code, label:"go"};
      }
      return api.withJudges(api.toBank(merged));
    },
    toBank(config) {
      const c = structuredClone(config);
      if(c.policies) {
        c.group_policies ||= {}; c.account_policies ||= {};
        for(const p of c.policies) { p.question_ids ||= []; p.auto_question_ids ||= []; }
      }
      if (c.question_bank) return c;
      const all = [c.tests || [], ...Object.keys(c.group_profiles || {}).sort().map(k => c.group_profiles[k].tests), ...Object.keys(c.account_profiles || {}).sort().map(k => c.account_profiles[k])];
      const reserved = new Set(all.flat().map(t => t.id)), used = new Set(), variants = new Map();
      c.question_bank = [];
      let next = 1;
      const add = tests => tests.map(raw => {
        const t = {...raw};
        for (const key of ["name", "prompt", "expected", "model"]) t[key] = (t[key] || "").trim();
        const history = t.history_id || t.id;
        const key = JSON.stringify([t.id,history,t.name,!!t.enabled,t.prompt,t.expected,t.match_mode,t.model,t.reasoning || "",!!t.manual_only]);
        if (variants.has(key)) return variants.get(key);
        if (used.has(t.id)) {
          t.history_id = history;
          do { t.id = "q_" + next++; } while (reserved.has(t.id) || used.has(t.id));
        }
        used.add(t.id); variants.set(key,t.id); c.question_bank.push(t); return t.id;
      });
      c.default_question_ids = add(c.tests || []);
      for (const key of Object.keys(c.group_profiles || {}).sort()) {
        const p = c.group_profiles[key]; p.question_ids = add(p.tests); delete p.tests;
      }
      c.account_questions = {};
      for (const key of Object.keys(c.account_profiles || {}).sort()) c.account_questions[key] = add(c.account_profiles[key]);
      delete c.tests; delete c.account_profiles;
      return c;
    },
    questionReferences(config, id) {
      if(config.policies) return config.policies.filter(p=>p.question_ids.includes(id)).map(p=>p.name);
      const refs = [];
      if ((config.default_question_ids || []).includes(id)) refs.push("全局默认");
      for (const [key,p] of Object.entries(config.group_profiles || {})) if ((p.question_ids || []).includes(id)) refs.push(`分组 #${key}`);
      for (const [key,ids] of Object.entries(config.account_questions || {})) if (ids.includes(id)) refs.push(`账号 #${key}`);
      return refs;
    },
    hasActiveQuestions(config) {
      if(config.policies)return config.policies.some(p=>api.questions(config,p.question_ids).some(t=>t.enabled));
      if (!config.question_bank) return [config.tests || [], ...Object.values(config.account_profiles || {}), ...Object.values(config.group_profiles || {}).map(p=>p.tests)].some(ts=>ts.some(t=>t.enabled));
      const ids = [config.default_question_ids || [], ...Object.values(config.account_questions || {}), ...Object.values(config.group_profiles || {}).map(p=>p.question_ids)].flat();
      return api.questions(config, ids).some(t=>t.enabled);
    },
    // Mirrors Config.normalizeJudges: older configs get explicit question roles.
    withJudges(config) {
      const bank = config.question_bank || [];
      if (bank.some(t => t.judge)) { for (const t of bank) t.judge ||= "observe"; return config; }
      const legacy = config.dispatch?.verdict_question || "candy", found = bank.some(t => t.id === legacy);
      for (const t of bank) t.judge = !found || t.id === legacy ? "verdict" : "observe";
      return config;
    },
    // Unnormalized legacy questions keep the old meaning: any wrong answer is degradation.
    isVerdict(test) { return !test?.judge || test.judge === "verdict"; },
    judgeLabel(test) { return api.isVerdict(test) ? "答错判定降智" : "仅观察，答错算波动"; },
    // 503 by user: stored days are UTC+8 dates, the same as the plugin's record.
    who503Range(key, now = Date.now()) {
      const day = ms => new Date(ms + 8 * 3600000).toISOString().slice(0, 10), today = day(now), dayMs = 86400000;
      const [y, m] = today.split("-").map(Number), pad = n => String(n).padStart(2, "0");
      const prev = m === 1 ? [y - 1, 12] : [y, m - 1], lastOfPrev = day(Date.UTC(y, m - 1, 1) - 8 * 3600000 - 1);
      switch (key) {
        case "today": return {from:today, to:today, label:"今天"};
        case "7d": return {from:day(now - 6 * dayMs), to:today, label:"近7天"};
        case "30d": return {from:day(now - 29 * dayMs), to:today, label:"近30天"};
        case "month": return {from:`${y}-${pad(m)}-01`, to:today, label:"本月"};
        case "last": return {from:`${prev[0]}-${pad(prev[1])}-01`, to:lastOfPrev, label:"上月"};
        case "all": return {from:day(now - 399 * dayMs), to:today, label:"全部记录"};
        default: throw Error("统计范围无效");
      }
    },
    // CSV for reconciliation; cells starting with = + - @ are quoted as text.
    who503CSV(users, accountName = id => "#" + id) {
      const cell = v => { let s = String(v ?? ""); if (/^[=+\-@\t\r]/.test(s)) s = "'" + s; return /[",\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s; };
      const who = u => u.email || (u.user_id === -1 ? "其他用户（合并）" : u.user_id ? `用户 #${u.user_id}` : "未关联用户");
      const lines = [["用户ID","用户","503次数","注明过载","最早","最近","API Key","被打到的账号","模型"].join(",")];
      for (const u of users) lines.push([u.user_id, who(u), u.count, u.overloaded || 0, u.first, u.last,
        (u.keys || []).map(k => `${k.name || "Key"}(#${k.id})${k.deleted ? "[已删除]" : ""}:${k.count}`).join("; "),
        (u.accounts || []).map(a => `${accountName(a.id, a.name)}:${a.count}`).join("; "),
        (u.models || []).map(m => `${m.name}:${m.count}`).join("; ")].map(cell).join(","));
      return "\ufeff" + lines.join("\r\n");
    },
    // Status timeline: "6天", "5小时", "12分钟"; precise adds the next unit ("6天4小时").
    duration(ms, precise = false) {
      const minutes = Math.floor(Math.max(0, ms) / 60000), hours = Math.floor(minutes / 60), days = Math.floor(hours / 24);
      if (days) return days + "天" + (precise && hours % 24 ? hours % 24 + "小时" : "");
      if (hours) return hours + "小时" + (precise && minutes % 60 ? minutes % 60 + "分" : "");
      return minutes ? minutes + "分钟" : "不到 1 分钟";
    },
    // Segments newest first with their length; the current one runs until now.
    timeline(view, now = Date.now()) {
      const names = {normal:"正常", degraded:"降智"};
      const segments = (view?.segments || []).map(s => {
        const start = Date.parse(s.start), end = s.end ? Date.parse(s.end) : now;
        return {...s, label:names[s.state] || s.state, current:!s.end, ms:Math.max(0, end - start)};
      });
      const totals = {normal:0, degraded:0};
      for (const s of segments) if (s.state in totals) totals[s.state] += s.ms;
      const pending = view?.pending ? {...view.pending, label:names[view.pending.state] || view.pending.state} : null;
      const st = view?.streak, streak = st ? {...st, ms:Math.max(0, now - Date.parse(st.since))} : null;
      return {segments, totals, pending, count:view?.count ?? segments.length, since:view?.since, seeded:!!view?.seeded,
        degrade:view?.degrade_rounds || 2, recover:view?.recover_rounds || 1, streak, ignoreHours:view?.streak_ignore_hours ?? 2};
    },
    timelineRule(degrade = 2, recover = 1, ignoreHours = 2) {
      return `连续 ${degrade} 轮判定降智才记为降智，连续 ${recover} 轮正常记为恢复；有波动算正常。` +
        (ignoreHours ? `连续正常忽略短于 ${ignoreHours} 小时的降智。` : "连续正常不忽略任何降智。");
    },
    // Only verdict questions decide degradation; other wrong answers are fluctuation.
    // Align per-question bars on one time axis: one column per check run, newest
    // first. A run ends when a question repeats or results are >15 min apart.
    // Returns null if any history lacks timestamps (older plugin snapshot).
    alignRuns(assessments, gap = 900, limit = 30) {
      const items = [];
      for (const [q, a] of assessments.entries()) {
        const h = a?.history || [];
        if (!h.length) continue;
        if (!Array.isArray(a.times) || a.times.length !== h.length) return null;
        h.forEach((_, i) => items.push({t:a.times[i], q, i}));
      }
      items.sort((x, y) => y.t - x.t || x.q - y.q);
      const cols = []; let cur = null;
      for (const it of items) {
        if (!cur || cur.has(it.q) || cur.last - it.t > gap) { if (cols.length === limit) break; cur = new Map(); cols.push(cur); }
        cur.set(it.q, it.i); cur.last = it.t;
      }
      return cols;
    },
    verdict(account, config) {
      const tests = api.resultProfiles(config, account).filter(t => t.enabled);
      const result = {total:tests.length, passed:0, pending:0, degraded:false, wobble:false, judged:0, judgedPassed:0};
      for (const t of tests) {
        const status = (account.tests || []).find(a => a.id === t.id)?.last?.status || "pending";
        if (status === "pass") result.passed++;
        if (api.isVerdict(t)) { result.judged++; if (status === "pass") result.judgedPassed++; }
        if (status === "pending") result.pending++;
        if (status === "wrong") api.isVerdict(t) ? result.degraded = true : result.wobble = true;
      }
      return result;
    },
    outcomes(account, config) {
      const enabled = new Set(api.resultProfiles(config, account).filter(t => t.enabled).map(t => t.id));
      return [...enabled].map(id => (account.tests || []).find(t => t.id === id)?.last?.status || "pending");
    },
    dayDefaults: {upgrade_days:9, expiry_days:7},
    upgradeDays(config) {
      return config.timeline?.upgrade_days ?? api.dayDefaults.upgrade_days;
    },
    expiryDays(config) {
      return config.timeline?.expiry_days ?? api.dayDefaults.expiry_days;
    },
    expiring(account, config, now = Date.now()) {
      const until = api.usedTimestamp(account.subscriptionExpiry);
      return !!account.paid && until > now && until - now <= api.expiryDays(config) * 86400000;
    },
    upgradeStatus(t, config) {
      if (!t.segments.length || !Number.isFinite(t.streak?.ms)) return "";
      return t.streak.ms >= api.upgradeDays(config) * 86400000 ? "ready" : "watch";
    },
    renewalOn(config, id) {
      return !config.renewal_off_ids?.includes(id);
    },
    filter(accounts, config, filters, now = Date.now()) {
      const search = (filters.search || "").trim().toLowerCase();
      return accounts.filter(a => {
        if (search && !`${a.name} ${a.email || ""} ${a.id}`.toLowerCase().includes(search)) return false;
        if (filters.group === "ungrouped" && a.group_ids?.length) return false;
        if (filters.group !== "all" && filters.group !== "ungrouped" && !(a.group_ids || []).includes(Number(filters.group))) return false;
        if (filters.expiring && !api.expiring(a, config, now)) return false;
        if (filters.scope === "included" && !api.selected(a, config)) return false;
        if (filters.scope === "excluded" && api.selected(a, config)) return false;
        if (filters.scope === "renew" && !api.renewalOn(config, a.id)) return false;
        if (filters.scope === "cancel" && api.renewalOn(config, a.id)) return false;
        if (filters.region && filters.region !== "all") {
          const region = config.account_regions?.[String(a.id)] || "";
          if (filters.region === "none" ? region : region !== filters.region) return false;
        }
        if (filters.fingerprint && filters.fingerprint !== "all") {
          const fpApi = root.monitorFingerprint;
          if (fpApi?.filterMatches && !fpApi.filterMatches(config.fingerprint, a, filters.fingerprint)) return false;
        }
        if (filters.upgrade && (!a.paid || api.upgradeStatus(api.timeline(a.timeline, now), config) !== filters.upgrade)) return false;
        if (!filters.status || filters.status === "all") return true;
        if (filters.status === "held") return !!a.held;
        if (filters.status === "401") return !!a.stop?.auth401 || a.held?.code === 401;
        if (a.outside) return false;
        const outcomes = api.outcomes(a, config);
        switch (filters.status) {
          case "pass": return outcomes.length > 0 && outcomes.every(s => s === "pass");
          case "error": return outcomes.some(s => s === "error" || s === "timeout");
          case "wrong": return api.verdict(a, config).degraded;
          case "wobble": { const v = api.verdict(a, config); return !v.degraded && v.wobble; }
          case "limited": case "pending": return outcomes.includes(filters.status);
          default: return true;
        }
      });
    },
    paginate(accounts, page, size) {
      const pages = Math.max(1, Math.ceil(accounts.length / size));
      page = Math.min(pages, Math.max(1, page));
      return {page, pages, rows: accounts.slice((page - 1) * size, page * size)};
    },
    sortAccounts(accounts, key = "name", direction = "asc") {
      const compare = new Intl.Collator("zh-CN", {numeric:true, sensitivity:"base"}).compare;
      const sign = direction === "desc" ? -1 : 1;
      return [...accounts].sort((a,b) => {
        if (key === "streak") {
          // 连续正常时长; accounts degraded now or without judged history sort last either way.
          const ms = x => { const t = api.timeline(x.timeline); return t.segments.length && t.streak ? t.streak.ms : null; };
          const x = ms(a), y = ms(b);
          if (x === null || y === null) return x === y ? a.id-b.id : x === null ? 1 : -1;
          return (x-y)*sign || a.id-b.id;
        }
        if (key === "last_used_at") {
          const x = api.usedTimestamp(api.lastUsage(a).at), y = api.usedTimestamp(api.lastUsage(b).at);
          if (x === null || y === null) return x === y ? a.id-b.id : x === null ? 1 : -1;
          return (x-y)*sign || a.id-b.id;
        }
        return (key === "id" ? a.id-b.id : compare(a.name || "", b.name || ""))*sign || a.id-b.id;
      });
    },
    registeredDays(value, now = Date.now()) {
      const at = api.usedTimestamp(value);
      return at === null ? null : Math.max(0, Math.floor((now - at) / 86400000));
    },
    // Subscription expiry in local calendar days, matching the date the host shows.
    expiry(value, now = Date.now()) {
      const at = api.usedTimestamp(value);
      if (at === null) return null;
      const local = time => { const d = new Date(time); return Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()); };
      const d = new Date(at), days = Math.round((local(at) - local(now)) / 86400000);
      const date = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
      if (at <= now) return {days, date, tone:"red", text:days < 0 ? `已过期 ${-days} 天` : "今天已到期"};
      if (days === 0) return {days, date, tone:"amber", text:"今天到期"};
      return {days, date, tone:days <= 3 ? "amber" : "", text:`${days} 天后到期`};
    },
    usedTimestamp(value) {
      if (typeof value !== "string" || !value || value.startsWith("0001-")) return null;
      const timestamp = Date.parse(value);
      return Number.isFinite(timestamp) ? timestamp : null;
    },
    lastUsage(account) {
      const official = api.usedTimestamp(account.last_used_at);
      const probe = api.usedTimestamp(account.last_probe_use?.at);
      if (probe !== null && (official === null || probe > official)) return {at:account.last_probe_use.at, source:account.last_probe_use.source === "connection" ? "连接测试" : "智商检测"};
      return {at:official === null ? null : account.last_used_at, source:"业务调用"};
    },
    recentUsage(value, now = Date.now()) {
      const timestamp = api.usedTimestamp(value);
      if (timestamp === null) return "—";
      const minutes = Math.max(0, Math.floor((now-timestamp)/60000));
      if (minutes < 1) return "刚刚";
      if (minutes < 60) return `${minutes}分钟前`;
      if (minutes < 1440) return `${Math.floor(minutes/60)}小时前`;
      return `${Math.floor(minutes/1440)}天前`;
    },
    accountMode(config, id) {
      return (config.excluded_account_ids || []).includes(id) ? "exclude" : (config.account_ids || []).includes(id) ? "include" : "follow";
    },
    withAccountMode(config, id, mode) {
      if (!["follow","include","exclude"].includes(mode)) throw new Error("检测方式无效");
      const next = structuredClone(config);
      next.account_ids = (next.account_ids || []).filter(value => value !== id);
      next.excluded_account_ids = (next.excluded_account_ids || []).filter(value => value !== id);
      if (mode === "include") next.account_ids.push(id);
      if (mode === "exclude") next.excluded_account_ids.push(id);
      return api.normalized(next);
    },
    parseIDs(value) {
      if (!value.trim()) return [];
      const ids = value.trim().split(/[,，\s]+/).map(Number);
      if (ids.some(id => !Number.isSafeInteger(id) || id <= 0)) throw new Error("分组 ID 必须为正整数，以逗号分隔");
      return [...new Set(ids)].sort((a,b) => a-b);
    },
    normalized(config) {
      const result = structuredClone(config);
      result.group_ids = [...new Set(result.group_ids || [])].sort((a,b) => a-b);
      result.account_ids = [...new Set(result.account_ids || [])].sort((a,b) => a-b);
      result.excluded_account_ids = [...new Set(result.excluded_account_ids || [])].sort((a,b) => a-b);
      return result;
    },
    dirty(saved, draft) { return JSON.stringify(api.normalized(saved)) !== JSON.stringify(api.normalized(draft)); }
  };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.monitorModel = api;
})(typeof window !== "undefined" ? window : globalThis);
