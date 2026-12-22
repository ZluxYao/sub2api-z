"use strict";
// Mixed scheduling of own accounts and supplier channels: the overview card,
// its settings window and the verdict of each channel.
(() => {
  const {e,wrap,button,hint,badge,pop,metric,pair,stamp}=window.monitorSuppliers;
  const tiers={ahead:["优先","teal"],level:["并列","blue"],behind:["兜底","amber"]};
  const marks={pass:["达标","sp-gain"],fail:["不达标","sp-loss"],unknown:["待定",""]};
  const keys=["enabled","own","ahead","behind","cache_min","ttft_max","error_max","cost_max"];
  const same=(a,b)=>keys.every(k=>(a?.[k]||0)===(b?.[k]||0));
  const num=n=>String(Number(Number(n).toFixed(4)));
  // Not a weighted score: four pass / fail checks decide the tier.
  function score(mix){
    const list=mix?.checks||[];
    if(!list.length)return "";
    const pass=list.filter(c=>c.state==="pass").length, unknown=list.filter(c=>c.state==="unknown").length;
    return "达标 "+pass+"/"+list.length+(unknown?" · 待定 "+unknown:"");
  }
  // One short label for the row and a full sentence for the detail window.
  function verdict(mix,on){
    if(!mix)return null;
    if(mix.warning)return {text:"待核对",tone:"amber",title:mix.warning};
    if(mix.held)return {text:"不参与",tone:"",title:"自动排位已关闭：优先级 "+mix.priority+" 保持你设定的值，插件不调整。"+(mix.tier?"按规则应为"+tiers[mix.tier][0]+"档（"+score(mix)+"）。":"")};
    if(!mix.tier)return {text:"未评估",tone:"",title:mix.note||"等待同步"};
    const [name,tone]=tiers[mix.tier], moving=mix.priority!==mix.target, sc=score(mix);
    if(!on)return {text:"建议"+name+" · "+sc,tone,title:"融合调度未开启，只给建议：优先级 "+(moving?mix.priority+" → "+mix.target:mix.priority+"，已在"+name+"档")+"。"};
    if(!moving)return {text:name+" · "+sc,tone,title:"优先级 "+mix.priority+"，已在"+name+"档。"};
    return {text:"→ "+name+" · "+sc,tone,title:"目标优先级 "+mix.target+"（"+name+"档）。连续 "+mix.need+" 次同步结论一致后写入，已确认 "+mix.seen+" 次。"};
  }
  function rules(m){
    const list=e("ul",null,"sp-rules");
    for(const [k,v] of [
      ["优先","缓存率 ≥ "+num(m.cache_min)+"%、首字 ≤ "+num(m.ttft_max)+" 秒、报错率 ≤ "+num(m.error_max)+"%"+(m.cost_max?"、成本倍率 ≤ "+num(m.cost_max):"")+" 全部达标：优先级 "+m.ahead+" 起，成本低的排前面"],
      ["并列","有指标样本不足或成本未知：优先级 "+m.own+"，和自有账号一起按负载分配"],
      ["兜底","任一项不达标"+(m.cost_max?"或成本超过价格线":"")+"：优先级 "+m.behind+"，自有账号满载或不可用时才用"],
      ["写入","连续 2 次同步结论一致才改优先级；熔断、停调和待核对的通道不调整"],
      ["频率","约 15 秒核对一次；指标随各供应商同步更新（默认 10 分钟），所以改动一次最快约 2 个同步间隔"],
      ["人工","通道行「自动排位」开关关闭即不参与，插件不改它的优先级；手动改优先级也会自动关闭，打开开关交回插件"]]){
      const li=e("li");li.append(e("b",k),e("span",v));list.append(li);
    }
    return list;
  }
  function mount(ctx){
    const {bridge,getConfig,apply,notify,settings,native,refresh}=ctx;
    const card=wrap("sp-card sp-mix");card.hidden=true;
    const brief=names=>names.slice(0,3).join("、")+(names.length>3?" 等 "+names.length+" 个":"");
    // The card shows where channels stand right now, by their actual priority.
    function paint(tally,sum){
      const m=settings();
      card.hidden=!m||!tally.total;
      if(card.hidden)return;
      const head=wrap("sp-card-head",wrap("sp-grow",wrap("sp-line",e("h2","融合调度"),badge(m.enabled?"已开启":"未开启",m.enabled?"teal":"")),
        hint((m.enabled?"按四项规则（缓存率、首字、报错率、成本）判定档位并自动改通道优先级。原版先用数值小的，同级按负载分配，满载才用下一级。":"未开启，只在通道行显示建议，不改优先级。下面是各通道现在的实际排位。")+
          " 约 15 秒核对一次，指标随供应商同步更新（默认 10 分钟），连续 2 次同步结论一致才改。")),
        button("调度设置",edit));
      // Only own accounts actually at the configured priority stand in this tier.
      const level=sum?sum.own_total-sum.own_off:0;
      const own=!sum?"自有账号":level?level+" 个自有账号":sum.own_total?"0 个自有账号":"暂无可用自有账号";
      const values=wrap("sp-mix-tiers",
        metric("先用 · 优先级小于 "+m.own,tally.ahead.length+" 个通道",tally.ahead.length?brief(tally.ahead):"暂无通道"),
        metric("并列 · 优先级 "+m.own,own+(tally.level.length?" + "+tally.level.length+" 个通道":""),tally.level.length?brief(tally.level):"按负载分配"),
        metric("兜底 · 优先级大于 "+m.own,tally.behind.length+" 个通道",tally.behind.length?brief(tally.behind):"前两档满载或不可用时才用"),
        metric("未参与",tally.idle.length+" 个通道",tally.idle.length?brief(tally.idle):"熔断、停调和待核对的通道"));
      const notes=[], nat=native();
      if(tally.held?.length)notes.push(tally.held.length+" 个通道关闭了自动排位（"+brief(tally.held)+"），保持你设定的优先级。在通道行打开「自动排位」交回插件。");
      if(sum?.own_off)notes.push("同分组有 "+sum.own_off+" 个自有账号的优先级不是 "+m.own+"（现为 "+sum.own_other.join("、")+"），排位对它们不准。请在「调度设置」修改自有账号优先级，或调整这些账号。");
      if(nat?.advanced)notes.push("原版已开启高级调度：优先级只是评分项之一，排位不是严格的先后顺序。");
      else if(nat?.low)notes.push("原版已开启「低倍率优先」：会先按账号倍率排序，再看优先级。");
      card.replaceChildren(head,values,...notes.map(t=>e("p",t,"sp-inline")));
    }
    function edit(){
      const m=settings(), opened=getConfig().supplier_mix||null;
      const {dialog,body,foot,fail,busy}=pop("融合调度设置","自有账号和外部通道一起调度。插件按下面的规则改写通道账号的优先级，不转发请求，也不改自有账号。","sp-detail sp-mix-edit");
      const field=(label,value,min,max,step,placeholder)=>{
        const el=e("input"),l=e("label",label,"sp-field");
        el.type="number";el.value=value??"";el.min=min;el.max=max;el.step=step;el.placeholder=placeholder||"";el.autocomplete="off";el.setAttribute("aria-label",label);
        l.append(el);return [l,el];
      };
      const toggle=e("label",null,"sp-check"),box=e("input");
      box.type="checkbox";box.checked=!!m.enabled;toggle.append(box,e("span","开启融合调度，自动调整通道优先级"));
      const [aheadL,ahead]=field("优先档起始优先级",m.ahead,1,99999,1),[ownL,own]=field("自有账号优先级",m.own,2,99999,1),[behindL,behind]=field("兜底档优先级",m.behind,3,100000,1);
      const [cacheL,cache]=field("缓存率下限 %",m.cache_min,0,100,"any"),[ttftL,ttft]=field("首字上限（秒）",m.ttft_max,0.1,600,"any"),[errL,err]=field("报错率上限 %",m.error_max,0,100,"any");
      const [costL,cost]=field("价格线（成本倍率上限）",m.cost_max||"",0,1000000,"any","不限");
      const read=()=>{
        const next={enabled:box.checked,own:own.valueAsNumber,ahead:ahead.valueAsNumber,behind:behind.valueAsNumber,cache_min:cache.valueAsNumber,ttft_max:ttft.valueAsNumber,error_max:err.valueAsNumber};
        if(![next.own,next.ahead,next.behind].every(Number.isInteger)||next.ahead<1||next.ahead>=next.own||next.own>=next.behind||next.behind>100000)
          throw Error("优先级须为整数，并满足 1 ≤ 优先档 < 自有账号 < 兜底档 ≤ 100000。");
        if(!(next.cache_min>=0&&next.cache_min<=100)||!(next.error_max>=0&&next.error_max<=100)||!(next.ttft_max>=0.1&&next.ttft_max<=600))
          throw Error("请核对质量线：缓存率和报错率 0–100%，首字 0.1–600 秒。");
        if(cost.value.trim()){
          if(!(cost.valueAsNumber>0&&cost.valueAsNumber<=1000000))throw Error("价格线须为正数，留空表示不限。");
          next.cost_max=cost.valueAsNumber;
        }
        return next;
      };
      const preview=wrap("");
      const show=()=>{let draft;try{draft=read();}catch{draft=null;}preview.replaceChildren(draft?rules(draft):hint("填写完整后显示规则。"));};
      for(const el of [box,ahead,own,behind,cache,ttft,err,cost])el.addEventListener("input",show);
      show();
      body.append(wrap("sp-section",toggle,hint("关闭后保留各通道现有的优先级，不再调整。已有会话仍粘在原账号上，调整只影响新会话。")),
        wrap("sp-section",e("h3","优先级"),wrap("sp-form",aheadL,ownL,behindL),hint("自有账号优先级填你现在给自有账号用的数值，插件不改它；数值越小越先用。")),
        wrap("sp-section",e("h3","质量线和价格线"),wrap("sp-form",cacheL,ttftL,errL),wrap("sp-form",costL),
          hint("缓存率看今日本地请求（满 20 次），首字和报错率看近 1 小时（首字满 10 个样本、报错满 20 次请求）；样本不足不算不达标。成本倍率是通道行「倍率」列里的成本，即每 1 美元官方用量折合的人民币。")),
        wrap("sp-section",e("h3","规则"),preview));
      const submit=button("保存并完成",async()=>{
        fail("");
        let next;
        try{next=read();}catch(error){fail(error.message);return;}
        busy(true);submit.textContent="保存中…";
        try{
          const {config}=await bridge.request("config.load");
          if(!same(config.supplier_mix,opened))throw Error("融合调度设置已在其他页面修改，请重新打开核对。");
          config.supplier_mix=next;
          const result=await bridge.request("config.save",{config});
          if(!same(result.config.supplier_mix,next))throw Error("未确认设置已保存，请刷新核对。");
          apply(result.config);
          notify(next.enabled?"融合调度已开启，连续 2 次同步结论一致后调整优先级。":"已保存，融合调度未开启，只显示建议。",true);
          dialog.close();refresh();
        }catch(error){fail(error.message);}
        finally{busy(false);submit.textContent="保存并完成";}
      },"primary");
      foot.append(hint("取消不保存；保存失败会保留填写的内容"),wrap("",button("取消",()=>dialog.close()),submit));
      dialog.showModal();
    }
    function chip(route){
      const m=settings(), v=m&&verdict(route?.mix,m.enabled);
      if(!v)return null;
      const b=badge(v.text,v.tone);b.classList.add("sp-mix-chip");b.title="融合调度 · "+v.title;return b;
    }
    // Whether the plugin may set this channel's priority. Off keeps the value you set.
    async function hold(p,ch,mix,held){
      await bridge.request("suppliers.mix-hold",{id:p.id,key_id:ch.key_id,held});
      mix.held=held;
      notify(ch.name+(held?" 已关闭自动排位，保持当前优先级。":" 已交回自动排位，下次核对生效。"),true);
      refresh();
    }
    function toggle(p,ch,route){
      const mix=route?.mix;
      if(!settings()||!mix)return null;
      const box=wrap("sp-mix-switch"), sw=e("button",null,"account-switch");
      sw.type="button";sw.setAttribute("role","switch");sw.setAttribute("aria-checked",String(!mix.held));sw.setAttribute("aria-label","通道 "+ch.name+" 参与自动排位");
      sw.title=mix.held?"打开：交回插件按规则调整优先级":"关闭：保持当前优先级，插件不再调整";sw.disabled=p.paused;
      sw.append(e("span"));
      sw.addEventListener("click",async()=>{sw.disabled=true;try{await hold(p,ch,mix,!mix.held);}catch(error){notify(error.message,false);sw.disabled=false;}});
      box.append(sw,e("span","自动排位","meta"));
      return box;
    }
    // Detail window: the verdict, the four checks behind it and the record.
    function section(p,ch,route,fail){
      const box=wrap("sp-section");
      const fill=()=>{
        const m=settings(), mix=route?.mix, v=m&&verdict(mix,m.enabled);
        box.replaceChildren(e("h3","融合调度"));
        if(!v){box.append(hint("调度核对后显示档位，约 15 秒一次。"));return;}
        box.append(pair("档位",badge(v.text,v.tone)),hint(v.title),
          pair("当前优先级",mix.priority+(mix.tier&&mix.target!==mix.priority?" · 目标 "+mix.target:"")));
        for(const c of mix.checks||[]){const [label,cls]=marks[c.state]||marks.unknown;box.append(pair(c.name,label+" · "+c.text,cls));}
        if(mix.checks?.length)box.append(pair("规则判定",score(mix)+" · 任一不达标进兜底，全部达标进优先，其余并列"));
        {
          const flip=button(mix.held?"打开自动排位":"关闭自动排位",async()=>{
            fail("");flip.disabled=true;
            try{await hold(p,ch,mix,!mix.held);fill();}
            catch(error){fail(error.message);flip.disabled=false;}
          },"sp-link");
          box.append(wrap("sp-spread",hint(mix.held?"已关闭：插件不改这个通道的优先级（手动改优先级也会自动关闭）。":"开启中：插件按规则调整优先级；手动改优先级会自动关闭。"),flip));
        }
        const events=mix.events||[];
        if(events.length){
          const list=e("details");
          list.append(e("summary","调度记录 · "+events.length+" 条"));
          for(const log of events)list.append(pair(stamp(log.at)+" · "+log.action,log.reason));
          box.append(list);
        }
      };
      fill();
      return box;
    }
    return {card,paint,chip,toggle,section,settings};
  }
  window.monitorSupplierMix={mount,verdict,rules};
})();
