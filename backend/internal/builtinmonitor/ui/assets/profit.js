"use strict";
// Real profit of the site: paid orders − own account subscriptions − supplier
// channel costs. Opened from the supplier page; the monthly fees of own
// accounts are edited in their own window and saved to the plugin config.
(() => {
  const {e,wrap,button,hint,badge,pop,metric}=window.monitorSuppliers;
  const tiers=["pro500","pro200","pro100","plus","team","go"];
  const tierNames={pro500:"Pro 500",pro200:"Pro 200",pro100:"Pro 100",plus:"Plus",team:"Team",go:"Go"};
  const cny=n=>Number.isFinite(n)?(n<0?"-¥":"¥")+Math.abs(n).toLocaleString("zh-CN",{minimumFractionDigits:2,maximumFractionDigits:2}):"—";
  const usd=n=>Number.isFinite(n)?"$"+n.toLocaleString("en-US",{minimumFractionDigits:2,maximumFractionDigits:2}):"—";
  const rate=n=>Number.isFinite(n)?String(Number(n.toFixed(3))):"—";
  const tone=n=>n<0?"sp-loss":n>0?"sp-gain":"";
  const ranges=[["today","今天"],["7d","近 7 天"],["30d","近 30 天"],["month","本月"]];
  const fees=c=>({...(c?.profit?.fees||{})});
  // A monthly fee as typed: empty = not set, otherwise 0–1000000 yuan.
  function parseFee(text,label){
    const v=String(text).trim();
    if(!v)return null;
    const n=Number(v);
    if(!Number.isFinite(n)||n<0||n>1e6)throw Error(label+" 的月费须为 0–1000000 元。");
    return Math.round(n*100)/100;
  }
  function validate(c){
    for(const [k,v] of Object.entries(c?.profit?.fees||{})){
      const [tier,region]=k.split("@");
      if(!tiers.includes(tier)||(k.includes("@")&&!region))throw Error("账号月费：套餐或地区无效。");
      if(!Number.isFinite(v)||v<0||v>1e6)throw Error("账号月费：金额须在 0–1000000 元之间。");
    }
  }

  function open(ctx){
    const {bridge}=ctx;
    const {dialog,body,foot,fail,busy}=pop("真实利润","实收订单 − 自有账号月费 − 外部通道成本 · 人民币","sp-compare sp-profit");
    let span="month", seq=0, last=null;
    const picker=wrap("sp-segment");picker.setAttribute("role","group");picker.setAttribute("aria-label","时间范围");
    const tabs=ranges.map(([k,label])=>{const b=button(label,()=>{span=k;load();});b.dataset.range=k;picker.append(b);return b;});
    const sum=wrap("sp-compare-sum"), parts=wrap("sp-profit-parts"), usage=wrap("sp-profit-usage"), days=wrap("sp-table-wrap"), notes=wrap("sp-compare-notes");
    body.append(picker,sum,parts,usage,days,notes);
    const setFees=button("设置账号月费",()=>editFees(ctx,last?.fees?.groups||[],()=>load()));
    foot.append(hint("按原版支付订单和插件记录的通道账单计算，只读"),wrap("",setFees,button("重新读取",()=>load()),button("关闭",()=>dialog.close(),"primary")));
    async function load(){
      const mine=++seq;fail("");busy(true);
      for(const b of tabs)b.setAttribute("aria-pressed",String(b.dataset.range===span));
      sum.replaceChildren(hint("正在读取订单、账号和通道账单…"));for(const el of [parts,usage,days,notes])el.replaceChildren();
      try{
        const v=await bridge.request("suppliers.profit",{range:span});
        if(mine===seq){last=v;render(v);}
      }catch(err){if(mine===seq){sum.replaceChildren();fail(err.message);}}
      finally{if(mine===seq)busy(false);}
    }
    function render(v){
      const o=v.orders, f=v.fees, s=v.supplier, n=v.days||1;
      const feeNote=f.error?"读取失败":f.unset?f.unset+" 个账号未填月费":f.accounts+" 个付费账号 · 按天分摊";
      sum.replaceChildren(
        metric("实收",cny(o.income),"余额 "+cny(o.wallet)+" · 订阅 "+cny(o.subscription)+(o.refund?" · 退款 "+cny(o.refund):"")),
        metric("自有账号月费",f.error?"—":cny(f.total),feeNote,f.error||f.unset?"sp-loss":""),
        metric("外部通道成本",cny(s.cost),s.channels?s.channels+" 个通道"+(s.missing?" · "+s.missing+" 个通道·天缺数据":""):"未接入外部通道"),
        metric("真实利润",cny(v.profit),[f.unset?"未含 "+f.unset+" 个账号月费":"",s.missing?"通道缺数据按 0":"",Number.isFinite(v.margin)?"利润率 "+Math.round(v.margin)+"%":"实收为 0"].filter(Boolean).join(" · "),tone(v.profit)),
        metric("日均利润",Number.isFinite(v.profit)?cny(v.profit/n):"—",v.start+(v.end!==v.start?" 至 "+v.end:"")+" · "+n+" 天"));
      // Account fee groups: where the cost comes from and which are missing.
      const feeBox=wrap("sp-section",wrap("sp-line sp-spread",e("h3","自有账号月费"),hint("每月按 30 天分摊；期间内新加的账号从加入当天算起")));
      if(f.error)feeBox.append(e("p",f.error,"sp-hint sp-loss"));
      else if(!f.groups?.length)feeBox.append(hint("没有付费的 OpenAI OAuth 主账号。"));
      else{
        const list=wrap("sp-profit-fees");
        for(const g of f.groups){
          const name=(tierNames[g.tier]||g.tier)+(g.region?" · "+g.region:" · 未设地区");
          const value=g.source?cny(g.monthly)+" / 月":"未填";
          const row=wrap("sp-profit-fee"+(g.source?"":" sp-unset"),e("span",name),e("span",g.count+" 个","meta"),e("b",value,g.source?"":"sp-loss"),e("span",g.source?cny(g.cost):"未计入","meta"));
          if(g.source==="tier"&&g.region)row.title="该地区没有单独月费，用套餐默认月费";
          list.append(row);
        }
        feeBox.append(list);
      }
      parts.replaceChildren(feeBox);
      // Usage: what the consumed quota stands for, beside the cash.
      const u=v.usage;
      if(u){
        const w=u.wallet, sb=u.subscription, own=u.own;
        const box=wrap("sp-section",wrap("sp-line sp-spread",e("h3","额度消耗（按用量折算，不计入利润）"),hint("官方价 = 原版账号成本口径（官方价 × 账号倍率）")));
        const grid=wrap("sp-compare-sum sp-profit-use");
        grid.append(
          metric("余额消耗",cny(w.income_cny),usd(w.actual)+" ÷ 充值倍率 "+rate(u.local_rate)+(Number.isFinite(w.rate)?" · 每官方 $1 收 ¥"+rate(w.rate):"")),
          metric("订阅消耗",cny(sb.income_cny),usd(sb.actual)+" 额度"+(Number.isFinite(sb.rate)?" · 每官方 $1 收 ¥"+rate(sb.rate):" · 套餐价不可折算")),
          metric("订阅未用完",Number.isFinite(u.sub_unspent)?cny(u.sub_unspent):"—",Number.isFinite(u.sub_unspent)?"订阅实收 − 已消耗额度折算（含之前买的套餐在本期的消耗）":"部分订阅分组没有在售套餐",tone(u.sub_unspent)),
          metric("自有账号进货倍率",Number.isFinite(u.own_rate)?"¥"+rate(u.own_rate):"—",Number.isFinite(own.official)?"月费 ÷ 官方价用量 "+usd(own.official)+(Number.isFinite(u.own_rate)?"":"（需填全月费）"):"自有账号用量不可读"));
        box.append(grid);
        usage.replaceChildren(box);
      }
      // Daily table, newest first.
      const tb=e("table",null,"sp-table sp-compare-table sp-profit-table"), head=e("tr"), tbody=e("tbody");
      const columns=["日期","余额充值","订阅购买","退款","实收","账号月费","通道成本","利润"];
      for(const c of columns)head.append(e("th",c));
      const thead=e("thead");thead.append(head);tb.append(thead,tbody);
      for(const d of v.daily){
        const tr=e("tr");
        const cell=(label,text,cls,note)=>{const td=e("td");td.dataset.label=label;td.append(e("b",text,cls||""));if(note)td.append(hint(note));tr.append(td);};
        cell(columns[0],d.day.slice(5));
        cell(columns[1],cny(d.wallet));cell(columns[2],cny(d.subscription));cell(columns[3],d.refund?cny(-d.refund):"—",d.refund?"sp-loss":"");
        cell(columns[4],cny(d.income));cell(columns[5],cny(d.fees));
        cell(columns[6],d.supplier==null&&!d.supplier_missing?"—":cny(d.supplier||0),"",d.supplier_missing?d.supplier_missing+" 个通道缺数据":"");
        cell(columns[7],cny(d.profit),tone(d.profit));
        tbody.append(tr);
      }
      days.replaceChildren(v.daily.length>1?tb:wrap(""));
      notes.replaceChildren(...(v.notes||[]).map(t=>e("p",t,"sp-hint sp-loss")),
        hint("实收 = 已支付的余额充值和订阅订单的实付金额（含手续费）减去已完成的退款，按支付时间统计。手动加余额、兑换码和赠送不是收入，不计入。"),
        hint("自有账号月费 = 各付费 OAuth 主账号按套餐（可按充值地区单独设置）填写的月费 ÷ 30 × 天数；原版不记录账号订阅费用，需要在「设置账号月费」里填写。外部通道成本 = 上游实扣 ÷ 上游充值倍率，来自通道每日账单（保留 30 天）。"),
        hint("额度消耗只用来对比：余额按本地充值倍率折算，订阅按该分组最便宜在售套餐的「价格 ÷ 额度」折算。进货倍率 = 期间账号月费 ÷ 自有账号按官方价算出的用量，越低说明订阅号越划算。"));
    }
    dialog.showModal();load();
  }

  // Monthly fee per plan, optionally per 充值地区. Only the plans and regions in
  // use are listed; saving writes config.profit in one step.
  function editFees(ctx,groups,done){
    const {bridge,getConfig,apply}=ctx;
    const opened=fees(getConfig());
    const {dialog,body,foot,fail,busy}=pop("设置账号月费","原版不记录 OAuth 账号的订阅费用。按套餐填写每月实际支付的人民币，可按充值地区单独设置。","sp-fee-dialog");
    const used=new Map();
    for(const g of groups){if(!used.has(g.tier))used.set(g.tier,new Map());used.get(g.tier).set(g.region,g.count);}
    const inputs=[];
    const field=(key,label,count,placeholder)=>{
      const l=e("label",null,"sp-fee-field"), w=wrap("input-unit"), input=e("input");
      input.type="number";input.min="0";input.step="any";input.inputMode="decimal";input.placeholder=placeholder;
      input.value=opened[key]??"";input.setAttribute("aria-label",label+" 月费");
      w.append(input,e("span","元/月"));
      l.append(wrap("sp-line sp-spread",e("span",label),count?e("span",count+" 个账号","meta"):null),w);
      inputs.push({key,label,input});
      return l;
    };
    const list=wrap("sp-fee-list");
    const shown=tiers.filter(t=>used.has(t)||Object.keys(opened).some(k=>k===t||k.startsWith(t+"@")));
    for(const t of (shown.length?shown:["plus","pro200"])){
      const regions=new Map(used.get(t)||[]);
      for(const k of Object.keys(opened))if(k.startsWith(t+"@"))regions.set(k.slice(t.length+1),regions.get(k.slice(t.length+1))||0);
      const total=[...regions.values()].reduce((a,b)=>a+b,0);
      const box=wrap("sp-section");
      box.append(field(t,tierNames[t]+" 默认",total,"未填"));
      const named=[...regions.keys()].filter(Boolean).sort();
      if(named.length){
        const sub=wrap("sp-form sp-fee-regions");
        for(const r of named)sub.append(field(t+"@"+r,r,regions.get(r),"同默认"));
        box.append(sub);
      }
      list.append(box);
    }
    body.append(list,hint("地区留空则用该套餐的默认月费。列表按当前付费账号的套餐和充值地区生成；账号的充值地区在账号设置里修改。"));
    const submit=button("保存并完成",async()=>{
      fail("");
      const next={};
      try{for(const {key,label,input} of inputs){const v=parseFee(input.value,label);if(v!==null)next[key]=v;}}
      catch(err){fail(err.message);return;}
      // Keep fees of plans or regions not shown (no account uses them now).
      for(const [k,v] of Object.entries(opened))if(!inputs.some(i=>i.key===k))next[k]=v;
      busy(true);submit.textContent="保存中…";
      try{
        const {config}=await bridge.request("config.load");
        if(JSON.stringify(fees(config))!==JSON.stringify(opened))throw Error("账号月费已在其他页面修改，请重新打开核对。");
        if(Object.keys(next).length)config.profit={fees:next};else delete config.profit;
        const result=await bridge.request("config.save",{config});
        if(JSON.stringify(fees(result.config))!==JSON.stringify(next))throw Error("未确认月费已保存，请刷新核对。");
        apply(result.config);dialog.close();done?.();
      }catch(err){fail(err.message);}
      finally{busy(false);submit.textContent="保存并完成";}
    },"primary");
    foot.append(hint("取消不保存；保存失败会保留填写的内容"),wrap("",button("取消",()=>dialog.close()),submit));
    dialog.showModal();
  }
  window.monitorProfit={open,editFees,validate,parseFee};
})();
