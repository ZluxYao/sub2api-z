"use strict";
(() => {
  const e = (tag, text, cls) => {
    const el = document.createElement(tag);
    if (text != null) el.textContent = text;
    if (cls) el.className = cls;
    return el;
  };
  const wrap = (cls, ...children) => {
    const el = e("div", null, cls);
    el.append(...children.filter(Boolean));
    return el;
  };
  const button = (text, action, cls) => {
    const b = e("button", text, cls);
    b.type = "button";
    b.addEventListener("click", action);
    return b;
  };
  const hint = text => e("p", text, "sp-hint");
  const badge = (text, tone = "") => e("span", text, "badge " + tone);
  const money = (n, unit = "¥") => Number.isFinite(n) ? unit + n.toLocaleString("zh-CN",{minimumFractionDigits:2,maximumFractionDigits:Math.abs(n)<1?5:2}) : "—";
  const pct = n => Number.isFinite(n) ? n.toFixed(1) + "%" : "—";
  const fast = n => Number.isFinite(n) ? n >= 1000 ? (n/1000).toFixed(1)+"s" : Math.round(n)+"ms" : "—";
  const tps = n => Number.isFinite(n) ? n.toFixed(1) : "—";
  const delay = n => Number.isFinite(n) ? n >= 1000 ? (n/1000).toFixed(2)+" 秒" : Math.round(n)+" ms" : "—";
  const valid = d => d && !String(d).startsWith("0001");
  const stamp = d => valid(d) ? new Date(d).toLocaleString("zh-CN",{hour12:false,timeZone:"Asia/Shanghai",month:"2-digit",day:"2-digit",hour:"2-digit",minute:"2-digit"}) : "—";
  const tone = n => n < 0 ? "sp-loss" : n > 0 ? "sp-gain" : "";
  const factor = n => Number.isFinite(n) ? Number(n.toFixed(5)) + "×" : "未知";
  const states = {"调度中":"green","熔断中":"red","余额不足":"red","原版暂停":"amber","待核对":"amber","待接管":"amber","保留原值":"amber","人工停调":"","暂停管理":"","待采样":""};
  const minErrors = 5, minUsers = 2, minCache = 20;
  const isStandalone = p => p?.kind === "standalone";
  const isOwnPool = p => isStandalone(p) && !!p?.own_pool;
  const shortHost = raw => { try { const u = new URL(raw); return u.host + (u.pathname && u.pathname !== "/" ? u.pathname.replace(/\/+$/, "") : ""); } catch { return raw || ""; } };
  function channelPolicy(cfg,ch){
    const picked=ch.policy_id;
    const inherited=window.monitorModel?.policyChoice(cfg,ch.account_id||0,ch.groups||[]);
    const policy=picked?cfg.policies?.find(v=>v.id===picked):inherited?.selected?inherited.policy:null;
    if(!policy)return {description:picked==="off"?"已关闭检测":"未分配策略，请在检测设置中配置"};
    const auto=picked?policy.scheduled:inherited.scheduled;
    const tests=(cfg.question_bank||[]).filter(t=>t.enabled&&policy.question_ids?.includes(t.id));
    const scheduled=tests.filter(t=>policy.auto_question_ids?.includes(t.id)).length;
    const source=picked?"通道指定":inherited.kind==="group"?"跟随分组 #"+inherited.id:"跟随默认";
    const models=[...new Set(tests.map(t=>t.model||policy.model))];
    return {policy,tests,count:tests.length,models,scheduled:!!(auto&&scheduled),description:source+" · "+policy.name+" · "+(models.join("、")||"无有效题目")+" · "+(auto&&scheduled?"每 "+policy.interval_minutes+" 分钟 "+scheduled+" 题":"定时关闭")};
  }
  // The breaker rules, shown the same way in the detail and settings windows.
  function breakerRules(p){
    const list=e("ul",null,"sp-rules");
    for(const [k,v] of [["智商","和账号共用检测；定时检测判为降智立即复测 2 次，3 轮都降智即熔断"],
      ["报错","近 1 小时上游报错率 ≥ "+(p.error_limit||20)+"%，且至少 "+minErrors+" 次、"+minUsers+" 个用户，连续 2 次同步"],
      ["缓存",p.cache_floor?"今日本地请求满 "+minCache+" 次后，连续 2 次有新增请求且缓存率低于 "+p.cache_floor+"% 才熔断":"未设下限，只显示不熔断"],
      ["恢复","熔断后继续定时检测，连续 "+(p.recover||3)+" 轮正常自动恢复（有波动也算正常）；人工停调不会被开启"]]){
      const li=e("li");li.append(e("b",k),e("span",v));list.append(li);
    }
    return list;
  }
  function cacheView(p,ch,row,day){
    const sample=row.local_cache;
    if(!ch.account_id||!sample||sample.day!==day||sample.account_id!==ch.account_id)
      return {value:"—",note:ch.account_id?"暂无今日本地数据，等待同步":"未绑定本地账号"};
    const n=sample.requests, rate=pct(sample.rate);
    if(!n)return {value:"暂无请求",note:"本地 0 次，未参与熔断"};
    if(n<minCache)return {value:"样本少 "+n+"/"+minCache,note:rate+" · 本地 "+n+" 次，样本不足，未参与熔断"};
    if(!Number.isFinite(sample.rate))return {value:"—",note:"本地 "+n+" 次，缺少缓存数据，未参与熔断"};
    return {value:rate,note:rate+" · 本地 "+n+" 次",cls:p.cache_floor&&sample.rate<p.cache_floor?"sp-loss":""};
  }
  function errorView(p,errors){
    if(!errors)return {value:"—",note:"等待第二次同步",cls:""};
    const minutes=Math.max(1,Math.round((Date.parse(errors.until)-Date.parse(errors.since))/60000));
    const window=Number.isFinite(minutes)?"近 "+minutes+" 分钟":"近 1 小时";
    const funds=errors.funds?" · 余额不足 "+errors.funds+" 次（不计入）":"";
    if(!errors.errors)return {value:errors.total?pct(errors.rate??0):"—",note:window+" · 无上游报错"+funds,cls:""};
    const bad=errors.rate>=(p.error_limit||20)&&errors.errors>=minErrors&&errors.users>=minUsers;
    return {value:pct(errors.rate),note:window+" · "+errors.errors+" 次 / "+errors.users+" 人"+funds,cls:bad?"sp-loss":""};
  }
  function pop(title, intro, cls) {
    const dialog=e("dialog",null,"sp-dialog "+(cls||"")), body=wrap("dialog-scroll"), foot=wrap("dialog-footer"), error=wrap("sp-warning");
    const close=button("×",()=>dialog.close(),"icon-button close-button");
    close.setAttribute("aria-label","关闭"+title);
    dialog.setAttribute("aria-label",title);
    error.hidden=true;
    dialog.append(wrap("dialog-head",wrap("sp-grow",e("h2",title),hint(intro)),close),body,error,foot);
    document.body.append(dialog);
    dialog.addEventListener("close",()=>dialog.remove(),{once:true});
    return {dialog,body,foot,fail(msg){error.textContent=msg;error.hidden=!msg;},busy(on){dialog.inert=on;}};
  }
  // Sum of the channels that have the figure; the rest are counted as missing.
  function summary(bills,field) {
    const known=bills.filter(d=>Number.isFinite(d?.[field]));
    return {value:known.length?known.reduce((n,d)=>n+d[field],0):null,missing:bills.length-known.length};
  }
  function metric(label,value,note,cls="") {
    return wrap("sp-metric",e("span",label),e("strong",value,cls),hint(note));
  }
  function pair(label,value,cls="") {
    const b=typeof value==="string"?e("b",value,cls):value;
    return wrap("sp-pair",e("span",label),b);
  }
  function changes(prices, label) {
    const box=wrap("sp-section",e("h3",label));
    const records=prices?.changes||[];
    if(!records.length) box.append(hint("暂无变更。首次同步建立比较基准。"));
    for(const v of records.slice(0,10)) box.append(pair(stamp(v.at)+" · "+v.field,v.before+" → "+v.after,"sp-loss"));
    const entries=Object.entries(prices?.values||{});
    if(entries.length) {
      const list=e("details");
      list.append(e("summary","最近一次有效报价和账单样本"));
      for (const [k,v] of entries) list.append(pair(k,v));
      box.append(list);
    }
    return box;
  }
  // Derive one status for a channel row from config, route and local account.
  function channelState(p,ch,route,account){
    if(ch.legacy)return {state:"待接管",reason:"旧版绑定，请在设置中核对并保存"};
    if(!ch.account_id)return {state:"待接管",reason:"尚未创建本地账号"};
    if(p.paused)return {state:"暂停管理",reason:"不同步、不测题、不熔断"};
    if(!route)return {state:account?.schedulable===false?"人工停调":"待采样",reason:"等待首次核对"};
    if(route.warning)return {state:"待核对",reason:route.warning};
    if(route.open&&route.kind==="funds")return {state:"余额不足",reason:route.reason};
    if(route.open)return {state:"熔断中",reason:"恢复 "+route.normal+"/"+route.recover+" · "+route.reason};
    return {state:route.state,reason:route.reason||""};
  }
  const wsNames={off:"关闭",ctx_pool:"上下文池",passthrough:"透传",http_bridge:"HTTP 桥接"};
  // Account multiplier from the original account, plus where it comes from.
  function rateView(s,row){
    const cost="成本 "+factor(row.cost_rate);
    if(!s)return {value:"—",source:"未读取账号",cost};
    const o=s.options||{}, declared=Number.isFinite(s.declared)?"上游声明 "+factor(s.declared):"";
    const source=o.rate_sync?(declared||"等待探测")+" · 已同步":o.billing_probe?declared||"等待探测":"手动设置";
    return {value:factor(s.rate),source,cost};
  }
  function settingsView(s){
    const box=wrap("sp-section",e("h3","模型与账号选项"));
    if(!s)return box.append(hint("尚未读取到原版账号设置，请等待下次核对。")),box;
    const o=s.options||{}, map=Object.entries(s.mapping||{});
    box.append(pair(map.length?"模型映射":"模型白名单",map.length?map.length+" 条":s.models?.length?s.models.length+" 个":"不限模型"),
      hint(map.length?map.map(([a,b])=>a+" → "+b).join("、"):s.models?.join("、")||"接受所有模型请求"),
      pair("WS 模式",wsNames[o.ws_mode]||"关闭"),pair("Responses API",o.responses_mode==="force_responses"?"强制 Responses":o.responses_mode==="force_chat_completions"?"强制 Chat Completions":"自动"),
      pair("池模式",o.pool_mode?"开启":"关闭"),pair("生图结果 URL 转 base64",o.image_b64?"开启":"关闭"),
      pair("Codex 图片桥接",{enabled:"启用 Hosted 桥接",disabled:"不注入 Hosted 工具",strip:"移除客户端图片工具"}[o.image_tool]||"跟随渠道"),
      pair("账号倍率",factor(s.rate)),pair("自动探测上游声明倍率",o.billing_probe?(Number.isFinite(s.declared)?"上游声明 "+factor(s.declared):"已开启 · 等待探测"):"关闭"),
      pair("同步上游声明倍率",o.rate_sync?"开启":"关闭"));
    return box;
  }
  // Per-model price check: the group multiplier is what the supplier shows,
  // the model price behind it can change silently.
  const tokens=n=>!Number.isFinite(n)?"—":n>=1e6?(n/1e6).toFixed(2)+"M":n>=1e3?(n/1e3).toFixed(1)+"K":String(n);
  const usd=n=>Number.isFinite(n)?"$"+(Math.abs(n)>=1?n.toFixed(2):String(Number(n.toPrecision(3)))):"—";
  const cny=n=>Number.isFinite(n)?"¥"+(Math.abs(n)>=1?n.toFixed(2):String(Number(n.toPrecision(3)))):"—";
  const times=n=>Number.isFinite(n)?(Math.abs(n)>=1?n.toFixed(2):String(Number(n.toFixed(3))))+"×":"—";
  function priceTone(v){return !Number.isFinite(v)?"":v>1.05?"sp-loss":v<0.95?"sp-gain":"";}
  function priceNote(v){return !Number.isFinite(v)?"无官方价":v>1.05?"高于官方 "+Math.round((v-1)*100)+"%":v<0.95?"低于官方 "+Math.round((1-v)*100)+"%":"与官方一致";}
  function compare(p,ch,bridge){
    const {dialog,body,foot,fail,busy}=pop("模型价格对比 · "+ch.name,p.name+" · Key #"+ch.key_id+(ch.account_id?" · 本地账号 #"+ch.account_id:""),"sp-compare");
    const ranges=[["today","今天"],["7d","近 7 天"],["30d","近 30 天"]];
    let span="today", seq=0;
    const picker=wrap("sp-segment");picker.setAttribute("role","group");picker.setAttribute("aria-label","时间范围");
    const tabs=ranges.map(([k,label])=>{const b=button(label,()=>{span=k;load();});b.dataset.range=k;picker.append(b);return b;});
    const summary=wrap("sp-compare-sum"), table=wrap("sp-table-wrap"), notes=wrap("sp-compare-notes");
    body.append(picker,summary,table,notes);
    const refresh=button("重新读取",()=>load());
    foot.append(hint("读取上游与本地实时数据，不会写入任何设置"),wrap("",refresh,button("关闭",()=>dialog.close(),"primary")));
    async function load(){
      const mine=++seq;fail("");busy(true);
      for(const b of tabs)b.setAttribute("aria-pressed",String(b.dataset.range===span));
      summary.replaceChildren(hint("正在读取上游和本地的模型用量…"));table.replaceChildren();notes.replaceChildren();
      try{
        const v=await bridge.request("suppliers.compare",{id:p.id,key_id:ch.key_id,range:span});
        if(mine===seq)render(v);
      }catch(err){if(mine===seq){summary.replaceChildren();fail(err.message);}}
      finally{if(mine===seq)busy(false);}
    }
    function render(v){
      const t=v.total||{}, loss=(income,cost)=>Number.isFinite(income)&&Number.isFinite(cost)&&income<cost;
      const kinds=[Number.isFinite(v.wallet_rate)?"余额 "+times(v.wallet_rate):"",Number.isFinite(v.sub_rate)?"订阅 "+times(v.sub_rate):""].filter(Boolean).join(" · ");
      const billDiff=Number.isFinite(t.bill_rate)&&Number.isFinite(v.shown)&&Math.abs(t.bill_rate-v.shown)>0.02;
      summary.replaceChildren(
        metric("展示倍率",times(v.shown),(v.group?"分组「"+v.group+"」":"上游分组倍率")+(billDiff?" · 实扣 "+times(t.bill_rate):"")),
        metric("上游标价 ÷ 官方",times(t.price_ratio),priceNote(t.price_ratio),priceTone(t.price_ratio)),
        metric("成本倍率",times(t.cost_rate),v.up_rate?"上游实扣 ÷ 充值倍率 ÷ 官方价":"缺上游充值倍率"),
        metric("收入倍率",times(t.income_rate),kinds||"本地收入 ÷ 官方价",loss(t.income_rate,t.cost_rate)?"sp-loss":""),
        metric("毛利",cny(t.profit_cny),Number.isFinite(t.income_cny)?"收入 "+cny(t.income_cny)+" − 成本 "+cny(t.cost_cny):"本地收入未知",tone(t.profit_cny)));
      const tb=e("table",null,"sp-table sp-compare-table"), head=e("tr"), tbody=e("tbody");
      const columns=["模型","上游 请求 / Token","上游 标准 / 实际","官方价","上游标价 ÷ 官方","成本倍率","本地标价 ÷ 官方","收入倍率","毛利"];
      for(const c of columns)head.append(e("th",c));
      const thead=e("thead");thead.append(head);tb.append(thead,tbody);
      const line=(r,total)=>{
        const u=r.upstream, l=r.local, tr=e("tr");
        if(total)tr.className="sp-total";
        const cell=(label,main,note,cls)=>{const td=e("td");td.dataset.label=label;td.append(e("b",main,cls||""));if(note)td.append(hint(note));tr.append(td);};
        const uses=[r.wallet?"余额 "+r.wallet.requests:"",r.subscription?"订阅 "+r.subscription.requests:""].filter(Boolean).join(" · ");
        const income=Number.isFinite(r.sub_income_cny)?"余额 "+cny(r.wallet_income_cny)+" · 订阅 "+cny(r.sub_income_cny):Number.isFinite(r.income_cny)?"收入 "+cny(r.income_cny):"";
        cell(columns[0],r.model,r.small&&!total?"样本少，比值仅供参考":"");
        cell(columns[1],u?String(u.requests):"—",u?tokens(u.total_tokens)+" Token":"上游无记录");
        cell(columns[2],u?usd(u.cost)+" / "+usd(u.actual_cost):"—",u&&Number.isFinite(r.bill_rate)?"实扣 "+times(r.bill_rate):"");
        cell(columns[3],usd(r.official),Number.isFinite(r.listed)?"上游公示 "+usd(r.listed):"");
        cell(columns[4],times(r.price_ratio),Number.isFinite(r.listed_ratio)?"÷ 公示 "+times(r.listed_ratio):priceNote(r.price_ratio),priceTone(r.price_ratio));
        cell(columns[5],times(r.cost_rate),Number.isFinite(r.cost_cny)?"成本 "+cny(r.cost_cny):"");
        cell(columns[6],l?times(r.markup):"—",l?uses+" 次":"本地无记录");
        cell(columns[7],times(r.income_rate),income,loss(r.income_rate,r.cost_rate)?"sp-loss":"");
        cell(columns[8],cny(r.profit_cny),r.income_cny>0&&Number.isFinite(r.profit_cny)?"毛利率 "+Math.round(r.profit_cny/r.income_cny*100)+"%":"",tone(r.profit_cny));
        tbody.append(tr);
      };
      for(const r of v.rows)line(r);
      if(v.rows.length>1)line(t,true);
      table.replaceChildren(v.rows.length?tb:hint("所选时间内上游和本地都没有该通道的用量。"));
      const plans=(v.plans||[]).map(x=>"「"+x.group+"」¥"+String(Number(x.low.toFixed(3)))+(x.high-x.low>0.0005?"–"+String(Number(x.high.toFixed(3))):"")).join("、");
      notes.replaceChildren(...(v.notes||[]).map(n=>e("p",n,"sp-hint sp-loss")),
        hint("标准 = 上游按自己的模型单价算出的费用；官方价 = 原版默认价目对同样 Token 的价格。「上游标价 ÷ 官方」高于 1 说明上游调高了模型单价，即使展示倍率没变；「本地标价 ÷ 官方」是本地渠道对该模型的加价。"),
        hint("成本倍率 = 上游实扣 ÷ 上游充值倍率 ÷ 官方价；收入倍率 = 本地收入 ÷ 官方价。两者都是每 1 美元官方价对应的人民币，收入倍率低于成本倍率即亏损（标红）。顶部「余额 / 订阅」倍率 = 该类收入 ÷ 本地标准价。"),
        hint("余额收入 = 用户实付 ÷ 本地充值倍率 "+(v.local_rate||"—")+"。订阅收入 = 订阅额度消耗 × 套餐单价"+(plans?"（"+plans+" / 额度美元）":"")+"，按该分组最便宜的在售套餐且额度用满折算，用户用不满时实际收入更高。"),
        hint("按基础单价估算，长上下文、优先级档位和推理加价会使比值偏高。上游请求含测题和其他使用同一 Key 的请求。上游充值倍率 "+(v.up_rate||"—")+"。时间 "+v.start+" 至 "+v.end+"（北京时间）。"));
    }
    dialog.showModal();load();
  }
  function detail(p,ch,r,row,route,ctx,question,account) {
    const {editAt,recover,cells,bridge}=ctx;
    const standalone=isStandalone(p), ownPoolFlag=isOwnPool(p);
    const subtitle=standalone
      ?(p.name+(ownPoolFlag?" · 自营号池":" · 独立 API")+" · 本地账号 #"+ch.account_id)
      :(p.name+" · Key #"+ch.key_id+" · "+(ch.account_id?"本地账号 #"+ch.account_id:"未建号"));
    const {dialog,body,foot,fail}=pop(ch.name,subtitle,"sp-detail");
    const state=channelState(p,ch,route,null), d=row.bills?.find(v=>v.account_id===ch.account_id);
    const status=wrap("sp-section",e("h3","状态与熔断"));
    status.append(pair("状态",badge(state.state,states[state.state]??"")),...(state.reason?[hint(state.reason)]:[]),
      pair("并发 当前 / 上限",(route?.current??"—")+" / "+(route?.max??ch.limit??"—")),
      ...(ownPoolFlag
        ?[pair("成本口径","自营号池"),hint("月费归入「成本与产出」台账，不计入外部采购余额成本，也不触发余额不足停调")]
        :[pair(standalone?"固定成本倍率":"成本倍率",factor(row.cost_rate)),hint((row.source||(standalone?"未设固定成本倍率":"等待上游报价"))+" · 每 1 美元官方用量折合人民币")]),
      pair("账号倍率",rateView(route?.settings,row).value),hint(rateView(route?.settings,row).source+" · 原版计费使用的账号倍率"),
      breakerRules(p));
    if(route?.open&&!question.scheduled)status.append(e("p","当前策略未开启定时检测，熔断不会自动恢复。请手动测题或点「恢复调度」。","sp-hint sp-loss"));
    for(const msg of [r.error,row.error])if(msg)status.append(hint(msg));
    const events=route?.events||[];
    if(events.length){
      const list=e("details");list.open=events.length<=3;
      list.append(e("summary","熔断记录 · "+events.length+" 条"));
      for(const log of events)list.append(pair(stamp(log.at)+" · "+log.action,log.reason));
      status.append(list);
    }
    const iq=wrap("sp-section",e("h3","智商检测"));
    iq.append(pair("检测策略",question.description));
    if(cells&&account){
      // The account table's own cell: verdict, status time, per-question bars and answers on hover.
      const cell=cells.intelligence(account), box=wrap("sp-iq-detail");
      box.append(...cell.childNodes);iq.append(box);
    }else iq.append(hint("保存通道并建号后开始检测。"));
    iq.append(hint("和账号管理共用题库、策略与历史。定时检测判为降智会立即复测 2 次；悬停色条查看每次的回答。"));
    const errors=row.errors,err=errorView(p,errors);
    const quality=wrap("sp-section",e("h3","缓存、延迟与上游报错"));
    const cache=cacheView(p,ch,row,ctx.day);
    quality.append(pair("今日本地缓存命中率",cache.note,cache.cls),
      hint("缓存读取 ÷（未缓存输入 + 缓存写入 + 缓存读取）。按本地账号统计，不含探针直连测试。满 "+minCache+" 次请求后才判断是否低于下限。"),
      ...(!standalone&&d?.day===ctx.day?[pair("上游账单缓存率",pct(d.cache)+" · "+d.requests+" 次（含测试，仅供参考）")]:[]),
      ...(row.speed?[pair("平均首字 · 近 1 小时",delay(row.speed.ttft_1h)+" · "+row.speed.ttft_1h_n+" 次"),pair("平均首字 · 近 1 天",delay(row.speed.ttft_1d)+" · "+row.speed.ttft_1d_n+" 次"),
        pair("平均输出 TPS · 近 1 小时 / 1 天",tps(row.speed.tps_1h)+" / "+tps(row.speed.tps_1d)),
        hint("本地账号的真实请求，由原版网关计时（含网络）：首字只统计流式请求；TPS = 输出 Token ÷ 总耗时，按请求平均，与原版运维看板口径一致。每次同步增量读取，按 5 分钟归档，更新于 "+stamp(row.speed.at)+"。"+(row.speed.partial?"近一天有一次读取超过 2000 条上限，部分请求未计入。":""))]
        :[...(standalone?[hint("等待同步本地首字与输出速度。")]:[pair("平均首字 · 上游最近 "+(row.first_count||0)+" 条",delay(row.first))]),row.error?.includes("速度读取失败")?e("p","本地首字与输出速度读取失败，下次同步自动重试。","sp-hint sp-loss"):hint(ch.account_id?"等待同步本地请求记录。":"建号后显示本地用户近 1 小时 / 1 天的平均首字和 TPS。")]),
      pair("今日平均耗时",delay(d?.duration)),
      pair("上游报错率",err.value,err.cls),hint(err.note+(errors?.errors?" · 5xx "+errors.server+" · 429 "+errors.limited+" · 超时 "+errors.timeout+" · 其他 "+errors.other:"")+"。只统计原版判定为上游责任的报错，含重试。"));
    const bill=wrap("sp-section",e("h3",(ownPoolFlag?"本地收入与用量":"成本和毛利")+(d?" · "+d.day:"")));
    if(d) {
      if(standalone){
        if(!ownPoolFlag&&Number.isFinite(d.cost))bill.append(pair("估算上游成本（官方价 × 固定倍率）",money(d.debit,"$")+" × "+factor(row.cost_rate)+" = "+money(d.cost)));
        bill.append(pair("本地钱包扣费 ÷ 充值倍率",money(d.sales,"$")+" ÷ "+(d.local_rate||"—")+" = "+money(d.local_rate>0&&Number.isFinite(d.sales)?d.sales/d.local_rate:NaN)),
          ...(Number.isFinite(d.sub_sales)?[pair("订阅额度消耗 × 套餐单价",money(d.sub_sales,"$")+" → "+money(d.sub_income))]:[]),
          pair("本地收入",money(d.income)),
          ...(!ownPoolFlag&&Number.isFinite(d.profit)?[pair("估算毛利 / 毛利率",money(d.profit)+" / "+pct(d.margin),tone(d.profit))]:[]),
          pair("本地请求",String(d.requests)+(d.sub_requests?" · 订阅 "+d.sub_requests:"")));
        if(d.warning)bill.append(hint(d.warning));
        bill.append(hint("更新于 "+stamp(d.at)+"。按北京时间自然日汇总。"+(ownPoolFlag?"自营号池不计外部按次成本，月费请统一记入「成本与产出」台账。":"估算成本基于本地记录的官方价与手动固定成本倍率折算。")));
      }else{
        bill.append(pair("上游实扣 ÷ 充值倍率",money(d.debit,"$")+" ÷ "+(d.up_rate||"—")+" = "+money(d.cost)),
          pair("本地钱包扣费 ÷ 充值倍率",money(d.sales,"$")+" ÷ "+(d.local_rate||"—")+" = "+money(d.local_rate>0&&Number.isFinite(d.sales)?d.sales/d.local_rate:NaN)),
          ...(Number.isFinite(d.sub_sales)?[pair("订阅额度消耗 × 套餐单价",money(d.sub_sales,"$")+" → "+money(d.sub_income))]:[]),
          pair("本地收入",money(d.income)),
          pair("估算毛利 / 毛利率",money(d.profit)+" / "+pct(d.margin),tone(d.profit)),
          pair("上游 / 本地请求",d.requests+" / "+(d.local_requests??"—")+(d.sub_requests?" · 订阅 "+d.sub_requests:"")));
        if(d.warning) bill.append(hint(d.warning));
        bill.append(hint("更新于 "+stamp(d.at)+"。按北京时间自然日汇总，含测题用量。订阅按该分组最便宜的在售套餐、额度用满折算（价格 ÷ 额度），未计赠额和手续费。"));
      }
      if(row.bills.length>1){
        const list=e("details");
        list.append(e("summary","每日账单 · "+row.bills.length+" 天"));
        for(const v of row.bills) list.append(pair(v.day,ownPoolFlag?"本地收入 "+money(v.income):"成本 "+money(v.cost)+" · 毛利 "+money(v.profit)));
        bill.append(list);
      }
    }else bill.append(hint(standalone?"等待同步本地用量数据。":"等待上游用量数据。"));
    body.append(status,...(ctx.mix?[ctx.mix.section(p,ch,route,fail)]:[]),iq,settingsView(route?.settings),quality,bill,...(standalone?[]:[changes(row.prices,"通道调价记录"),changes(r.prices,"供应商充值变更")]));
    const test=button("立即检测",()=>{dialog.close();cells.run(ch.account_id,"intelligence");},"primary");
    test.disabled=!cells||!account||p.paused||ch.legacy;
    const actions=[];
    if(!standalone){const cmp=button("模型对比",()=>{dialog.close();compare(p,ch,bridge);});cmp.disabled=ch.legacy;actions.push(cmp);}
    actions.push(button("设置通道",()=>{dialog.close();editAt(ch.key_id);}));
    if(route?.open)actions.push(button("恢复调度",async()=>{
      fail("");
      try{await recover(p,ch);dialog.close();}catch(err){fail(err.message);}
    }));
    foot.append(hint(test.disabled?"请先完成通道设置并建号":standalone?"检测直连该本地 API Key 账号":"检测使用供应商额度"),wrap("",...actions,test));
    dialog.showModal();
  }
  // One rolling window, fixed to the last completed minute for both cards.
  function trafficWindow(bridge,repaint) {
    const bar=wrap("sp-period"),status=hint(""),notice=wrap("sp-inline");
    bar.setAttribute("role","group");bar.setAttribute("aria-label","本站与号池统计时段");
    notice.hidden=true;notice.setAttribute("role","status");
    let hours=1,end=0,pending=null,stats=null,revision=0;
    const controls=wrap("sp-range",wrap("sp-line",e("b","本站与号池"),bar),status);
    status.setAttribute("role","status");
    const ranges=[[1,"1h"],[6,"6h"],[24,"24h"],[72,"3d"],[168,"7d"]];
    function label(){return hours>24?"近 "+hours/24+" 天":"近 "+hours+" 小时";}
    for(const [h,text] of ranges){
      const b=button(text,()=>{
        if(h===hours)return;
        hours=h;cancel();end=0;stats=null;
        refresh(true);
      });
      b.title=h>24?"近 "+h/24+" 天":"近 "+h+" 小时";
      b.dataset.hours=String(h);bar.append(b);
    }
    function cancel(){pending?.abort();pending=null;}
    async function refresh(force){
      if(pending||(!force&&document.hidden))return;
      const at=Math.floor(Date.now()/60000)*60000;
      if(!force&&at===end&&stats)return;
      const reload=!!stats&&force;
      const controller=new AbortController();
      pending=controller;
      for(const b of bar.children)b.setAttribute("aria-pressed",String(Number(b.dataset.hours)===hours));
      const range=until=>"北京时间 "+stamp(until-hours*3600000)+" – "+stamp(until);
      const displayed=range(end||at);
      status.textContent=displayed+(stats?" · 正在刷新…":" · 正在读取…");
      if(!stats){notice.hidden=true;repaint();}
      try{
        const data=await bridge.request("suppliers.traffic",{hours,end:at,force:reload,signal:controller.signal,onProgress:n=>{
          if(pending===controller&&n&&!stats)status.textContent=displayed+" · 已读取 "+n.toLocaleString("zh-CN")+" 次请求";
        }});
        if(pending!==controller)return;
        stats=data;
      }catch{
        if(pending!==controller)return;
        stats={usage:"failed",errors:"failed"};
      }
      pending=null;end=at;revision++;
      const notes=[];
      if(stats.usage!=="ok")notes.push("用量读取不完整，请刷新重试。");
      if(stats.errors==="disabled")notes.push("原版运维监控未开启，无法显示上游报错。");
      else if(stats.errors!=="ok")notes.push("上游报错读取不完整，请刷新重试。");
      notice.hidden=!notes.length;notice.textContent=notes.join(" ");
      status.textContent=range(end)+" · 约每分钟刷新";
      repaint();
    }
    function metrics(values,group,ids){
      const t={n:0,input:0,created:0,read:0,output:0,actual:0,first:0,firstN:0,tps:0,tpsN:0,errors:0,e503:0};
      const fields=Object.keys(t);
      let missingCost=false,missingTokens=false;
      for(const b of stats?.buckets||[]){
        if((ids&&!ids.has(b.id))||(group&&group!==b.group))continue;
        for(const k of fields)t[k]+=b[k]||0;
        missingCost||=!!b.missingCost;missingTokens||=!!b.missingTokens;
      }
      const usage=stats?.usage==="ok",ops=stats?.errors==="ok";
      const {n,input,created,read,output,actual,first,firstN,tps:outputTPS,tpsN,errors,e503}=t;
      const base=input+created+read,cache=usage&&!missingTokens&&base?100*read/base:null;
      const rate=usage&&ops&&n+errors?100*errors/(n+errors):null;
      values.replaceChildren(
        metric("成功请求",usage?n.toLocaleString("zh-CN"):"—",usage&&!missingTokens?tokens(base+output)+" Token":""),
        metric("缓存率",pct(cache),!usage?"":!n?"暂无请求":cache==null?"缺少缓存数据":n<minCache?"样本少 "+n+"/"+minCache:"读取 "+tokens(read)+" Token"),
        metric("实际扣费",money(usage&&!missingCost?actual:null,"$"),usage?(missingCost?"缺少扣费数据":"含余额和订阅"):""),
        metric("上游报错率",rate>0&&rate<0.1?"<0.1%":pct(rate),ops?errors+" 次 · 503 共 "+e503+" 次":""),
        metric("平均首字",fast(usage&&firstN?first/firstN:null),usage?firstN+" 次采样":""),
        metric("输出 TPS",tps(usage&&tpsN?outputTPS/tpsN:null),usage?tpsN+" 次采样":""));
      values.children[3].title="上游错误次数 ÷（成功请求数 + 上游错误次数），包含重试";
      return usage&&!missingTokens?t:null;
    }
    return {controls,notice,metrics,refresh,cancel,label,range:()=>({hours,end,revision})};
  }
  function siteCard({bridge,siteGroups},traffic) {
    const group=e("select"),updated=hint(""),values=wrap("sp-site-values"),detail=wrap("sp-site-detail");
    group.setAttribute("aria-label","本站统计分组");
    const expand=button("查看明细",()=>{
      detail.hidden=!detail.hidden;
      expand.textContent=detail.hidden?"查看明细":"收起明细";
      expand.setAttribute("aria-expanded",String(!detail.hidden));paint();
    });
    expand.setAttribute("aria-expanded","false");detail.hidden=true;
    const title=wrap("sp-line",e("h2","本站"),badge("只读","teal"),hint(location.host));
    const head=wrap("sp-card-head",wrap("sp-grow",title,updated),wrap("sp-site-controls",group,expand));
    const card=wrap("sp-card sp-site",head,values,detail);
    const count=n=>Number.isFinite(n)?n.toLocaleString("zh-CN"):"—";
    let signature="",ops;
    function paint(){
      const groups=siteGroups?.()||[],next=JSON.stringify(groups);
      if(next!==signature){
        signature=next;
        const selected=group.value;
        group.replaceChildren(new Option("全站","0"),...groups.map(g=>new Option(g.name+" (#"+g.id+")",String(g.id))));
        if([...group.options].some(v=>v.value===selected))group.value=selected;
        group.hidden=!groups.length;
      }
      group.title=group.selectedOptions[0]?.text||"全站";
      const group_id=Number(group.value),u=traffic.metrics(values,group_id);
      updated.textContent=traffic.label()+" · 包含自有及外部通道";
      if(detail.hidden)return;
      const {hours,end,revision}=traffic.range(),key=group_id+"/"+revision;
      if(!end)ops=null;
      if(end&&ops?.key!==key){
        const entry=ops={key};
        bridge.request("suppliers.site-ops",{group_id,hours,end}).then(data=>{entry.data=data;},error=>{
          entry.error=error.opsDisabled?"原版运维监控未开启。":"运维明细读取失败，请刷新重试。";
        }).finally(()=>{if(ops===entry&&!detail.hidden)paint();});
      }
      const o=ops?.data;
      detail.replaceChildren(
        wrap("sp-section",e("h3",traffic.label()+" · 用量"),
          pair("未缓存输入 / 输出",tokens(u?.input)+" / "+tokens(u?.output)),
          pair("缓存写入 / 读取",tokens(u?.created)+" / "+tokens(u?.read)),
          hint("缓存率按读取量占未缓存输入、缓存写入和读取总量计算。实际扣费包含订阅额度。")),
        wrap("sp-section",e("h3","原版运维 · 请求"),
          pair("成功 / 总请求",count(o?.success)+" / "+count(o?.requests)),
          pair("平均每秒请求",count(o?.qps)),pair("平均耗时",delay(o?.duration)),pair("首字 P95",fast(o?.p95)),
          hint(ops?.error||(!o?"正在读取…":"首字和输出速度按有记录的请求取平均。"))),
        wrap("sp-section",e("h3","原版运维 · 报错"),
          pair("运维报错率",pct(o?.eligible&&o.errors!=null?100*o.errors/o.eligible:null)),
          pair("业务限制",count(o?.limited)),pair("上游 429 / 529",count(o?.upstream429)+" / "+count(o?.upstream529)),
          pair("其他上游报错",count(o?.upstream)),
          hint("运维报错率排除业务限制。两张卡片的上游报错率均计入上游重试。"))
      );
    }
    group.addEventListener("change",paint);
    return {card,paint};
  }
  // Key probes are routed by the site's gateway, independently of the
  // traffic filter. Use the same question, history and timeline cells as upstreams.
  function siteTests(ctx,paint){
    const {getConfig,siteChannels,cells}=ctx;
    const edit=ch=>window.monitorSupplierEditor.siteKey({...ctx,paint},ch);
    const intro=hint(""),add=button("添加本站 Key",()=>edit(null),"sp-view");
    const table=e("table",null,"sp-key-table"),head=e("thead"),tr=e("tr"),rows=e("tbody");
    const labels=["本站检测通道","检测策略","智商检测","操作"];
    for(const name of labels)tr.append(e("th",name));
    head.append(tr);table.append(head,rows);
    const section=wrap("sp-key-tests",wrap("sp-spread",intro,add),table);
    function render(){
      const cfg=getConfig(),channels=cfg.site_channels||[],items=siteChannels?.()||[];
      table.hidden=!channels.length;
      intro.textContent=channels.length?"本站 Key 独立检测 · 按 Key 绑定的通道路由，不受上方流量筛选影响":"添加本站 API Key，按绑定通道独立记录智商检测和状态时长。";
      rows.replaceChildren();
      for(const ch of channels){
        const a=items.find(v=>v.id===ch.id),row=e("tr");
        const name=e("td"),scope=e("td"),actions=e("td");
        name.append(e("b",ch.name));
        const p=window.monitorModel.policy(cfg,ch.policy_id==="off"?cfg.default_policy_id:ch.policy_id);
        scope.append(badge(ch.policy_id==="off"?"仅手动":p?.name||"未分配",ch.policy_id==="off"?"":"teal"));
        scope.append(hint(ch.policy_id==="off"?"使用"+(p?.name||"默认策略"):p?.scheduled?"每 "+p.interval_minutes+" 分钟":"未开定时"));
        if(a?.next_run)scope.append(cells.countdown(a.next_run,ch.id));
        const connect=button("连接测试",()=>cells.run(ch.id,"connection")),run=button("立即检测",()=>cells.run(ch.id,"intelligence"),"sp-view");
        connect.disabled=run.disabled=!a;
        actions.append(wrap("sp-line",connect,run,button("设置",()=>edit(ch))));
        row.append(name,scope,a?cells.intelligence(a):e("td","等待同步…","meta"),actions);
        [...row.cells].forEach((td,i)=>td.dataset.label=labels[i]);
        rows.append(row);
      }
    }
    return {section,render};
  }
  // One supplier for our own pool: local OAuth accounts + standalone own_pool channels (e.g. CPR).
  function ownPool(ctx,traffic,ownPoolChannels) {
    const {poolAccounts,poolReady,cells,getConfig}=ctx;
    const group=e("select"), summary=hint(""), count=badge("","teal"), values=wrap("sp-site-values");
    group.setAttribute("aria-label","自有号池通道");
    const tests=siteTests(ctx,paint);
    const heading=e("h2","自有 OAuth 号池"), modeBadge=badge("仅检测");
    const title=wrap("sp-line",heading,count,modeBadge);
    const card=wrap("sp-card sp-site sp-pool",wrap("sp-card-head",wrap("sp-grow",title,summary),
      wrap("sp-site-controls",hint("流量分组"),group)),values,tests.section);
    let signature="";
    const members=()=>poolReady()?poolAccounts():[];
    const matches=a=>!Number(group.value)||a.group_ids?.includes(Number(group.value));
    function paint(){
      if(!poolAccounts){card.hidden=true;return;}
      const oauthPool=members(), config=getConfig();
      const selfPool=ownPoolChannels?ownPoolChannels():[];
      const hasSelfVendor=(config.suppliers||[]).some(isOwnPool);
      const pool=[...oauthPool,...selfPool];
      heading.textContent=hasSelfVendor?"自有号池":"自有 OAuth 号池";
      modeBadge.textContent=hasSelfVendor?"含自营通道":"仅检测";
      const ids=[...new Set(pool.flatMap(a=>a.group_ids||[]))].sort((a,b)=>a-b);
      const entries=ids.map(id=>[String(id),cells.groupName(id)]);
      const key=JSON.stringify(entries);
      if(key!==signature){
        const last=group.value;
        group.replaceChildren(new Option("全部通道","0"),...entries.map(([id,name])=>new Option(name==="分组 #"+id?name:name+" (#"+id+")",id)));
        if(ids.includes(Number(last)))group.value=last;
        group.parentElement.hidden=!ids.length;signature=key;
      }
      group.title=group.selectedOptions[0]?.text||"全部通道";
      const accounts=pool.filter(matches), selected=new Set(accounts.map(a=>a.id));
      if(!cells.busy?.())tests.render();
      values.hidden=!accounts.length;
      const classified=window.monitorModel.statusMode(config)||Object.keys(config.naming?.channels||{}).length;
      if(!poolReady()&&!selfPool.length){
        count.textContent="目录未同步";
      }else if(hasSelfVendor){
        count.textContent=(oauthPool.length?(classified?"正常池 ":"自有 ")+oauthPool.length+" · ":"")+"自营通道 "+selfPool.length+" 个";
      }else{
        count.textContent=(classified?"正常池可调度 ":"可调度 ")+oauthPool.length+" 个";
      }
      if(!accounts.length){
        summary.textContent=!poolReady()&&!hasSelfVendor?"账号目录暂时不可用，请刷新重试。":hasSelfVendor?"暂无正常可用的自有账号或自营通道。":"暂无正常可用的自有 OAuth 账号。";
        values.replaceChildren();return;
      }
      summary.textContent=traffic.label()+" · "+(selfPool.length&&oauthPool.length?"含自有 OAuth 账号及自营号池通道":selfPool.length?"含当前可调度的自营号池通道":"仅含当前可调度的自有账号");
      traffic.metrics(values,Number(group.value),selected);
    }
    group.addEventListener("change",paint);
    return {card,paint};
  }
  function mount(ctx) {
    const {bridge,getConfig,ready,apply,cells}=ctx;
    const open=document.getElementById("open-suppliers"), main=document.querySelector("main");
    const page=wrap("sp-page"), list=wrap("sp-list"), metrics=wrap("sp-metrics"), notice=wrap("sp-warning"), viewBar=wrap("sp-view-bar");
    let data={}, timer, loading=false, accounts=[], groups=[], groupsReady=false, native=null, lastPool=0, lastNotice=0, viewTab="active";
    const edited=new Map(); // account id -> time of a priority typed in the shared cell
    const vendors=()=>getConfig().suppliers||[];
    const showNotice=(msg,success=false)=>{
      notice.className=success?"sp-ok":"sp-warning";notice.textContent=msg;notice.hidden=!msg;lastNotice=Date.now();
    };
    const back=button("‹ 账号管理",()=>{clearTimeout(timer);traffic.cancel();page.hidden=true;main.classList.remove("sp-active");open.focus();});
    const editor=(p,extra={})=>window.monitorSupplierEditor.open({...ctx,save,accounts,groups,groupsReady,native,mixSettings:()=>mix?.settings(),...extra},p);
    const reload=button("刷新",()=>load(true));
    const ownPoolChannels=()=>{
      const out=[];
      for(const p of vendors()){
        if(!isOwnPool(p)||p.paused||p.archived)continue;
        for(const ch of p.channels||[]){
          if(ch.legacy||!ch.account_id)continue;
          const a=accounts.find(v=>v.id===ch.account_id);
          const route=data.routes?.[ch.account_id];
          if(a&&a.available===false)continue;
          if(route?.open)continue;
          out.push({id:ch.account_id,name:ch.name,group_ids:a?.group_ids||ch.groups||[]});
        }
      }
      return out;
    };
    const traffic=trafficWindow(bridge,()=>{if(!page.hidden){site.paint();pool.paint();}});
    const site=siteCard(ctx,traffic),pool=ownPool(ctx,traffic,ownPoolChannels);
    // Own accounts and channels in one order: overview card, settings and per-channel verdict.
    const mix=window.monitorSupplierMix?.mount({bridge,getConfig,apply,notify:showNotice,settings:()=>getConfig().supplier_mix||data.mix_settings,native:()=>native,refresh:()=>load(false),
      onPriority:(id,value)=>{const a=accounts.find(v=>v.id===id);if(a){a.priority=value;edited.set(id,Date.now());}}});
    const profit=window.monitorProfit?button("真实利润",()=>window.monitorProfit.open({bridge,getConfig,apply})):null;
    if(profit)profit.title="实收订单 − 自有账号月费 − 外部通道成本";
    page.append(wrap("sp-heading",wrap("sp-line",back,e("h1","供应商")),wrap("sp-line",reload,profit,button("接入供应商",()=>editor(null),"primary"))),notice,traffic.controls,traffic.notice,site.card,pool.card,metrics,...(mix?[mix.card]:[]),viewBar,list);
    notice.hidden=page.hidden=viewBar.hidden=true;
    main.append(page);open.hidden=false;
    open.addEventListener("click",()=>{
      if(!ready()) return;
      page.hidden=false;main.classList.add("sp-active");pool.paint();list.replaceChildren(wrap("sp-card sp-empty",hint("正在读取供应商数据…")));load(true);back.focus();
    });
    async function save(previous,next,adminKey,commit,customNotice) {
      const {config}=await bridge.request("config.load");
      const updated=structuredClone(config.suppliers||[]);
      const existing=previous && updated.find(v=>v.id===previous.id);
      if(previous && JSON.stringify(existing)!==JSON.stringify(previous))throw Error("供应商设置已在其他页面修改，请重新打开核对。");
      if(!previous && updated.some(v=>v.id===next.id))throw Error("这个账号已经接入，请在原供应商中编辑。");
      if(next){
        for(const ch of next.channels){
          const conflict=updated.find(v=>v.id!==next.id && ch.account_id && v.channels.some(c=>c.account_id===ch.account_id));
          if(conflict)throw Error("本地账号 #"+ch.account_id+" 已由「"+conflict.name+"」使用。");
        }
        if(previous)updated[updated.indexOf(existing)]=next;else updated.push(next);
      }else updated.splice(updated.indexOf(existing),1);
      if(adminKey && adminKey!==config.dispatch?.admin_key){
        if((config.dispatch?.admin_key||"")!==(getConfig().dispatch?.admin_key||""))throw Error("本地管理员 Key 已变化，请重新打开。");
        config.dispatch={...(config.dispatch||getConfig().dispatch),admin_key:adminKey};
      }
      if(updated.length>20||updated.reduce((n,p)=>n+p.channels.length,0)>100)throw Error("最多托管 20 个供应商、100 个通道。");
      await commit();
      const latest=(await bridge.request("config.load")).config;
      if(JSON.stringify(latest.suppliers||[])!==JSON.stringify(config.suppliers||[]))throw Error("供应商配置已变化，已完成的账号操作保留，请重新打开核对。");
      if(adminKey)latest.dispatch=config.dispatch;
      latest.suppliers=updated;
      const result=await bridge.request("config.save",{config:latest});
      const saved=result.config.suppliers?.find(p=>p.id===(next||previous).id);
      if(next?!saved||saved.channels.length!==next.channels.length||next.channels.some(ch=>{
        const row=saved.channels.find(c=>c.key_id===ch.key_id);
        if(!row||row.account_id!==ch.account_id)return true;
        return !isStandalone(next)&&(row.base_url||saved.origin)!==(ch.base_url||next.origin);
      }):!!saved)throw Error("未确认通道绑定或请求地址已保存，请刷新核对。已完成的原版操作会保留。");
      apply(result.config);
      if(next&&isStandalone(next)){
        for(const ch of next.channels){
          const prevCh=previous?.channels?.find(c=>c.key_id===ch.key_id);
          if((!prevCh||prevCh.mix_mode!==ch.mix_mode)&&["ahead","own","behind","manual"].includes(ch.mix_mode)){
            await bridge.request("suppliers.mix-mode",{id:next.id,key_id:ch.key_id,mode:ch.mix_mode}).catch(()=>{});
          }
        }
        bridge.request("suppliers.refresh",{id:next.id}).catch(()=>{});
      }
      showNotice(customNotice||(next?"已保存，后台将自动同步。":"已移除供应商，账号已按选择处理。"),true);
      pool.paint();render();load(true);
    }
    async function quickUpdate(p,patch,noticeText,btn){
      if(btn)btn.disabled=true;
      try{
        const next=structuredClone(p);
        Object.assign(next,patch);
        if(!next.archived)delete next.archived;
        await save(p,next,"",async()=>{},noticeText);
        if(patch.archived===false&&viewTab==="archived"&&!vendors().some(v=>v.archived)){
          viewTab="active";render();
        }
      }catch(err){showNotice(err.message);}
      finally{if(btn)btn.disabled=false;}
    }
    async function sync(p){
      try{
        await bridge.request("suppliers.refresh",{id:p.id});
        showNotice("已开始同步余额、报价和账单。",true);
        await load(false);
      }catch(err){showNotice(err.message);}
    }
    // Same switch as the account table; the breaker reads it on its next pass.
    async function schedule(ch,a,enabled){
      try{
        await bridge.request("account.schedule",{account_id:a.id,enabled,original_enabled:a.schedulable});
        a.schedulable=enabled;
        showNotice("已"+(enabled?"开启":"关闭")+"「"+ch.name+"」参与调度"+(enabled?"。":"，系统不会自动开启。"),true);
        lastPool=0;await load(false);
      }catch(err){showNotice(err.message);}
    }
    async function recover(p,ch){
      await bridge.request("suppliers.recover",{id:p.id,key_id:ch.key_id});
      showNotice(ch.name+" 已恢复调度。",true);
      lastPool=0;await load(false);
    }
    function render(){
      const allVendors=vendors();
      const activeVendors=allVendors.filter(p=>!p.archived);
      const archivedVendors=allVendors.filter(p=>!!p.archived);
      viewBar.hidden=!allVendors.length;
      if(!viewBar.hidden){
        const seg=wrap("sp-segment");
        seg.setAttribute("role","group");seg.setAttribute("aria-label","供应商视图筛选");
        const activeBtn=button("使用中 ("+activeVendors.length+")",()=>{if(viewTab!=="active"){viewTab="active";render();}});
        activeBtn.setAttribute("aria-pressed",String(viewTab==="active"));
        const archivedBtn=button("已收藏 ("+archivedVendors.length+")",()=>{if(viewTab!=="archived"){viewTab="archived";render();}});
        archivedBtn.setAttribute("aria-pressed",String(viewTab==="archived"));
        seg.append(activeBtn,archivedBtn);
        if(viewTab==="archived")viewBar.replaceChildren(seg,hint("已收藏的供应商不计入上方看板汇总与融合调度，历史账单仍保留在「真实利润」。"));
        else viewBar.replaceChildren(seg);
      }
      const extBills=[], ownBills=[], cards=[], loads={};
      const tally={ahead:[],level:[],behind:[],idle:[],held:[],total:0}, own=mix?.settings()?.own;
      let extTotal=0, extRunning=0, extBroken=0, extUnpaid=0;
      let ownTotal=0, ownRunning=0, ownBroken=0;
      const visibleVendors=viewTab==="archived"?archivedVendors:activeVendors;
      for(const p of activeVendors){
        const ownPoolFlag=isOwnPool(p);
        const item=data.items?.[p.id]||{},r=item.report||{};
        for(const ch of p.channels){
          const row=r.channels?.[ch.key_id]||{};
          const route=ch.legacy||p.paused?null:data.routes?.[ch.account_id];
          const a=accounts.find(v=>v.id===ch.account_id);
          const bill=row.bills?.find(v=>v.day===data.day&&v.account_id===ch.account_id);
          const st=channelState(p,ch,route,a);
          if(ownPoolFlag){
            ownTotal++;
            ownBills.push(bill);
            if(st.state==="调度中")ownRunning++;
            if(st.state==="熔断中"||st.state==="余额不足")ownBroken++;
          }else{
            extTotal++;
            extBills.push(bill);
            if(st.state==="调度中")extRunning++;
            if(st.state==="熔断中"||st.state==="余额不足")extBroken++;
            if(st.state==="余额不足")extUnpaid++;
          }
          const missing=ch.legacy||!ch.account_id;
          if(a&&Number.isSafeInteger(route?.mix?.priority)&&!(Date.now()-edited.get(a.id)<20000))a.priority=route.mix.priority;
          if(!missing&&route?.mix?.held&&!route?.mix?.fixed)tally.held.push(ch.name);
          if(!missing&&Number.isSafeInteger(own)){
            const at=a?.priority;
            const displayName=ownPoolFlag?ch.name+"(自营)":ch.name;
            tally[st.state!=="调度中"||!Number.isSafeInteger(at)?"idle":at<own?"ahead":at===own?"level":"behind"].push(displayName);tally.total++;
          }
        }
      }
      for(const p of visibleVendors){
        const standalone=isStandalone(p), ownPoolFlag=isOwnPool(p);
        const item=data.items?.[p.id]||{},r=item.report||{},busy=!!item.running;
        const editAt=key=>editor(p,{report:r,focusKey:key});
        const syncButton=button(busy?"同步中…":"同步",()=>sync(p));syncButton.disabled=busy;
        const archiveBtn=button(p.archived?"移回使用中":"移入收藏",()=>{
          const nextArchived=!p.archived;
          const tip=nextArchived
            ?("已将「"+p.name+"」移入收藏，可在「已收藏」随时移回。"+(p.paused?"":"（若无需继续同步或测题，可在已收藏中点「暂停管理」）"))
            :("已将「"+p.name+"」移回使用中。");
          quickUpdate(p,{archived:nextArchived},tip,archiveBtn);
        });
        archiveBtn.title=p.archived?"移回「使用中」主列表":"收起到「已收藏」标签，不占主列表";
        const pauseBtn=p.archived?button(p.paused?"恢复管理":"暂停管理",()=>{
          const nextPaused=!p.paused;
          quickUpdate(p,{paused:nextPaused},nextPaused?"已暂停「"+p.name+"」的同步、测题和熔断管理。":"已恢复「"+p.name+"」的同步、测题和熔断管理。",pauseBtn);
        }):null;
        const kindBadge=standalone?badge(ownPoolFlag?"自营号池":"独立 API",ownPoolFlag?"teal":"blue"):null;
        const title=wrap("sp-line",e("h2",p.name),kindBadge,p.archived?badge("已收藏"):null,p.paused?badge("暂停管理"):null);
        const originLabel=standalone?(p.origin||(ownPoolFlag?"自营号池 · 绑定本地 OpenAI API Key":"独立 API · 绑定本地 OpenAI API Key")):p.origin;
        const status=r.error?e("p",r.error,"sp-hint sp-loss"):hint(originLabel+" · "+(valid(r.at)?"更新于 "+stamp(r.at):"等待首次同步"));
        const wallet=standalone
          ?wrap("sp-wallet",wrap("",e("span","通道"),e("strong",p.channels.length+" 个")),
              ownPoolFlag?wrap("",e("span","成本口径"),e("strong","自营台账")):wrap("",e("span","默认成本倍率"),e("strong",p.cost_rate?factor(p.cost_rate):"未设")))
          :wrap("sp-wallet",wrap("",e("span","余额"),e("strong",money(r.balance,"$"))),wrap("",e("span","充值倍率"),e("strong",String(p.up_rate||r.recharge||"—"))));
        const card=wrap("sp-card"+(p.archived?" sp-archived-card":""),wrap("sp-card-head",wrap("sp-grow",title,status),wallet,wrap("sp-line",pauseBtn,archiveBtn,syncButton,button("设置",()=>editAt()))));
        const table=e("table",null,"sp-table"),head=e("tr"),tbody=e("tbody");
        const columns=["通道","账号状态","状态 / 分组","检测策略","智商检测","倍率","缓存 / 报错 / 速度",ownPoolFlag?"今日收入 / 口径":"今日成本 / 毛利","操作"];
        for(const label of columns)head.append(e("th",label));
        const thead=e("thead");thead.append(head);table.append(thead,tbody);
        for(const ch of p.channels){
          const row=r.channels?.[ch.key_id]||{};
          const route=ch.legacy||p.paused?null:data.routes?.[ch.account_id];
          const a=accounts.find(v=>v.id===ch.account_id);
          const bill=row.bills?.find(v=>v.day===data.day&&v.account_id===ch.account_id);
          const policy=channelPolicy(getConfig(),ch), st=channelState(p,ch,route,a);
          if(route?.open&&!policy.scheduled)st.reason+=" · 策略未定时，需手动恢复";
          const missing=ch.legacy||!ch.account_id;
          // The account row the detection pipeline keeps for this channel.
          const account=missing?null:{id:ch.account_id,name:ch.name,group_ids:a?.group_ids||ch.groups||[],tests:[],...(cells?.accounts().find(v=>v.id===ch.account_id)||{})};
          if(account&&typeof a?.schedulable==="boolean")account.schedule_enabled=a.schedulable;
          // The routing pass reads priorities more often than the page; a value just typed here wins.
          if(a&&Number.isSafeInteger(route?.mix?.priority)&&!(Date.now()-edited.get(a.id)<20000))a.priority=route.mix.priority;
          if(!missing)loads[ch.account_id]={current:route?.current??a?.current??0,max:route?.max??a?.max??ch.limit??0,...(Number.isSafeInteger(a?.priority)?{priority:a.priority}:{})};
          const more=()=>detail(p,ch,r,row,route,{editAt,recover,cells,bridge,mix,day:data.day},policy,account);
          const err=errorView(p,row.errors), rate=rateView(route?.settings,row);
          const cache=cacheView(p,ch,row,data.day), cacheValue=e("b",cache.value,cache.cls);
          cacheValue.title="今日本地缓存命中率 · "+cache.note+"（不含探针直连测试）";
          const td=(label,...children)=>{const c=e("td");c.dataset.label=label;c.append(...children.filter(Boolean));return c;};
          const name=button(ch.name,more,"sp-name");name.title="查看通道明细";
          const tr=e("tr");
          const metaLine=standalone
            ?("#"+ch.account_id+(a?.name&&a.name!==ch.name?" · "+a.name:"")+(a?.url?" · "+shortHost(a.url):""))
            :((ch.account_id?"#"+ch.account_id+" · ":"")+"Key #"+ch.key_id+(a?.name&&a.name!==ch.name?" · "+a.name:""));
          tr.append(td(columns[0],wrap("sp-line",name,!standalone&&row.prices?.changes?.length?badge("调价","amber"):null),
            e("div",metaLine,"meta")));
          // 账号状态: the original schedule switch, live concurrency, priority and mix tier.
          const status=td(columns[1]);
          if(account&&a){
            const known=typeof a.schedulable==="boolean", toggle=e("button",null,"account-switch");
            toggle.type="button";toggle.setAttribute("role","switch");toggle.setAttribute("aria-checked",String(a.schedulable===true));
            toggle.setAttribute("aria-label","通道 "+ch.name+" 参与调度");toggle.dataset.available=String(known);toggle.disabled=p.paused;
            toggle.title=route?.open?(route.kind==="funds"?"余额不足：充值后自动恢复，也可打开即人工恢复":"熔断中：打开即人工恢复调度"):"同步原版账号管理的参与调度开关；手动关闭后系统不会自动开启";
            toggle.append(e("span"));toggle.addEventListener("click",()=>schedule(ch,a,!a.schedulable));
            const load=e("span",null,"conc-badge");load.dataset.concId=String(ch.account_id);
            status.append(toggle,e("div",!known?"状态待同步":a.schedulable?"调度开启":route?.open?(route.kind==="funds"?"余额不足停调":"熔断停调"):"手动暂停","meta"),load);
            if(cells){cells.paintLoad(load);status.append(cells.priority(ch.account_id));}
            const tier=mix?.chip(route);if(tier)status.append(tier);
            const auto=standalone?mix?.modeControl(p,ch,route):mix?.toggle(p,ch,route);if(auto)status.append(auto);
          }else status.append(e("div",missing?"未建号":"读取中","meta"));
          tr.append(status);
          // 状态 / 分组: the breaker state takes the place of the account channel.
          tr.append(td(columns[2],badge(st.state,states[st.state]??""),st.reason?e("div",st.reason,"meta sp-reason"):null,
            account&&cells?cells.groups(account):e("div",(a?.group_ids||ch.groups||[]).map(id=>groups.find(g=>g.id===id)?.name||("已删除分组 #"+id)).join("、")||"未选分组","meta")));
          const choice=account&&window.monitorModel?.policyChoice(getConfig(),ch.account_id,a?.group_ids||ch.groups||[]);
          const scope=td(columns[3]);scope.classList.add("scope-cell");
          if(choice){
            scope.append(badge(choice.selected?choice.policy?.name||"已删除的策略":"未分配",choice.scheduled?"teal":""),
              e("div",!choice.selected?"不自动检测":(cells?.policySource[choice.kind]||"")+" · "+(choice.scheduled?"定时":"未开定时"),"meta"));
            if(account.next_run&&cells)scope.append(cells.countdown(account.next_run,account.id));
          }else scope.append(e("div",policy.description,"meta"));
          tr.append(scope);
          if(account&&cells){const iq=cells.intelligence(account);iq.dataset.label=columns[4];tr.append(iq);}
          else tr.append(td(columns[4],e("div",missing?"保存通道并建号后开始检测":"读取中","meta")));
          const rateCell=standalone
            ?td(columns[5],e("b",rate.value),hint(rate.source),hint(ownPoolFlag?"自营号池 · 台账核算":row.cost_rate!=null?"固定成本 "+factor(row.cost_rate):"未设固定成本"))
            :(()=>{const check=button("模型对比",()=>compare(p,ch,bridge),"text-button sp-compare-link");check.disabled=ch.legacy;check.title="按模型对比上游标价、官方价和本地实收";return td(columns[5],e("b",rate.value),hint(rate.source),hint(rate.cost),check);})();
          const billCell=ownPoolFlag
            ?td(columns[7],e("b",bill&&Number.isFinite(bill.income)?money(bill.income):"—"),hint(bill?"本地收入 · 自营":"等待本地用量"))
            :standalone&&!Number.isFinite(bill?.cost)
              ?td(columns[7],e("b","未设成本"),hint(bill&&Number.isFinite(bill.income)?"收入 "+money(bill.income):"等待本地用量"))
              :td(columns[7],e("b",money(bill?.cost)),(()=>{const n=hint(bill?"毛利 "+money(bill.profit):"等待账单");const c=Number.isFinite(bill?.profit)?tone(bill.profit)||"sp-neutral":"";if(c)n.classList.add(c);return n;})());
          tr.append(rateCell,
            td(columns[6],wrap("sp-kv",e("span","缓存"),cacheValue),wrap("sp-kv",e("span","报错"),e("b",err.value,err.cls)),
              ...(row.speed?[wrap("sp-kv",e("span","首字"),e("b",fast(row.speed.ttft_1h)+" / "+fast(row.speed.ttft_1d))),wrap("sp-kv",e("span","TPS"),e("b",tps(row.speed.tps_1h)+" / "+tps(row.speed.tps_1d)))]:[]),
              hint(err.note+(row.speed?" · 速度 1h / 1d":""))),
            billCell);
          const actions=wrap("row-actions");
          if(account&&cells){
            for(const [label,mode] of [["连接测试","connection"],["立即检测","intelligence"]]){
              const b=button(label,()=>cells.run(ch.account_id,mode),"text-button");b.disabled=p.paused;if(p.paused)b.title="供应商已暂停管理";actions.append(b);
            }
            const logs=button("日志",()=>cells.logs({id:ch.account_id,name:ch.name}),"text-button");logs.setAttribute("aria-label",ch.name+" 上游错误日志");actions.append(logs);
          }
          actions.append(button("明细",more,"text-button"));
          if(route?.open)actions.append(button("恢复",()=>recover(p,ch).catch(err=>showNotice(err.message)),"text-button"));
          const set=button(missing?"去设置":"设置",()=>editAt(ch.key_id),"text-button");set.setAttribute("aria-label","设置通道 "+ch.name);actions.append(set);
          tr.append(td(columns[8],actions));
          if(st.state==="熔断中")tr.className="sp-tripped";
          tbody.append(tr);
        }
        card.append(wrap("sp-table-wrap",table));cards.push(card);
      }
      const total=extTotal+ownTotal, broken=extBroken+ownBroken;
      const cost=summary(extBills,"cost"), profit=summary(extBills,"profit"), ownIncome=summary(ownBills,"income");
      const lack=n=>n?"，"+n+" 个通道缺数据未计入":"";
      if(ownTotal&&!extTotal){
        metrics.replaceChildren(
          metric("自营号池 · 调度中",ownRunning+" / "+ownTotal,"个自营通道正常接单"),
          metric("自营号池 · 停调中",ownBroken+" 个",ownBroken?"已熔断，继续定时检测":"没有熔断的自营通道",ownBroken?"sp-loss":""),
          metric("今日自营收入",money(ownIncome.value),"本地钱包 + 订阅折算收入"+lack(ownIncome.missing)),
          metric("今日外部成本","¥0.00","自营月费归入「成本与产出」台账"));
      }else if(ownTotal&&extTotal){
        metrics.replaceChildren(
          metric("通道 · 调度中",(ownRunning+extRunning)+" / "+total,"自营 "+ownRunning+"/"+ownTotal+" · 外部 "+extRunning+"/"+extTotal),
          metric("通道 · 停调中",broken+" 个",!broken?"没有熔断或欠费的通道":extUnpaid?(broken-extUnpaid?broken-extUnpaid+" 个熔断 · ":"")+extUnpaid+" 个余额不足，充值后自动恢复":"已熔断，继续定时检测",broken?"sp-loss":""),
          metric("今日外部成本",money(cost.value),"不含自营号池"+lack(cost.missing)),
          metric("今日外部毛利",money(profit.value),(profit.missing?"已计入部分"+lack(profit.missing):"仅统计外部通道成本与收入"),tone(profit.value)));
      }else{
        metrics.replaceChildren(metric("外部通道 · 调度中",extRunning+" / "+extTotal,"个通道正常接单"),
          metric("外部通道 · 停调中",extBroken+" 个",!extBroken?"没有熔断或欠费的通道":extUnpaid?(extBroken-extUnpaid?extBroken-extUnpaid+" 个熔断 · ":"")+extUnpaid+" 个余额不足，充值后自动恢复":"已熔断，继续定时检测",extBroken?"sp-loss":""),
          metric("今日上游成本",money(cost.value),"含测题用量"+lack(cost.missing)),
          metric("今日估算毛利",money(profit.value),(profit.missing?"已计入部分"+lack(profit.missing):"上游成本与本地收入均已计入"),tone(profit.value)));
      }
      metrics.hidden=!total;
      mix?.paint(tally,data.mix);
      if(!cards.length){
        if(!allVendors.length){
          cards.push(wrap("sp-card sp-empty",e("h2","还没有接入供应商或自营号池"),hint("本站统计可直接查看。点右上角「接入供应商」，可登录上游 sub2api，也可免登录绑定本地 CPR / 独立 API 账号。")));
        }else if(viewTab==="archived"){
          cards.push(wrap("sp-card sp-empty",e("h2","收藏夹为空"),hint("在「使用中」列表点击供应商卡片右上角的「移入收藏」，即可将暂时不用的供应商收纳到这里。")));
        }else{
          const openFav=button("查看已收藏 ("+archivedVendors.length+")",()=>{viewTab="archived";render();});
          cards.push(wrap("sp-card sp-empty",e("h2","当前没有「使用中」的供应商"),hint("已有 "+archivedVendors.length+" 个供应商收纳在「已收藏」中，可随时移回主列表。"),wrap("sp-line",openFav)));
        }
      }
      const top=page.scrollTop;
      const offsets=[...list.querySelectorAll(".sp-table-wrap")].map(el=>el.scrollLeft);
      list.replaceChildren(...cards);page.scrollTop=top;
      cells?.setLoad(loads);
      list.querySelectorAll(".sp-table-wrap").forEach((el,i)=>el.scrollLeft=offsets[i]||0);
    }
    async function load(force) {
      if(!page.hidden)traffic.refresh(force);
      if(loading||page.hidden)return;
      loading=true;clearTimeout(timer);reload.disabled=true;
      try{
        if(force||Date.now()-lastPool>30000){
          lastPool=Date.now();
          const jobs=[
            bridge.request("suppliers.accounts").catch(()=>null),
            bridge.request("suppliers.policy").catch(()=>null),
            bridge.request("suppliers.groups").then(v=>({ok:true,list:v||[]})).catch(()=>({ok:false,list:[]}))
          ];
          if(force)jobs.push(bridge.request("config.load"));
          const [localAccounts,cfg,groupRes,fresh]=await Promise.all(jobs);
          if(fresh){apply(fresh.config);pool.paint();}
          accounts=localAccounts||[];native=cfg;
          if(groupRes?.ok){groups=groupRes.list;groupsReady=true;}
          else if(!groups.length){groupsReady=false;}
          if(!localAccounts)showNotice("本地账号列表暂时不可用，已保存的绑定会保留。");
        }
        data=await bridge.request("suppliers.load");
        if(Date.now()-lastNotice>8000)showNotice("");
        if(!page.hidden&&!cells?.busy()){pool.paint();render();}
      }catch(err){showNotice(err.message+" 请点击刷新重试。");if(!data.items)list.replaceChildren();}
      finally{loading=false;reload.disabled=false;if(!page.hidden)timer=setTimeout(()=>load(false),Object.values(data.items||{}).some(v=>v.running)?2000:6000);}
    }
    for (const ev of ["pagehide","monitor.auth-lost"])window.addEventListener(ev,()=>{page.hidden=true;traffic.cancel();clearTimeout(timer);});
    // Called after each status poll so new answers show without waiting.
    return {update(){if(!page.hidden&&!cells?.busy()){site.paint();pool.paint();if(data.items)render();}},
      // A priority saved in the shared cell, kept until the next account list read.
      priority(id,value){const a=accounts.find(v=>v.id===id);if(a){a.priority=value;edited.set(id,Date.now());}}};
  }
  window.monitorSuppliers={mount,e,wrap,button,hint,badge,pop,summary,channelPolicy,factor,breakerRules,metric,pair,stamp};
})();
