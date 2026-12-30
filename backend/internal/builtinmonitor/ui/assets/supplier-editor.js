"use strict";
(() => {
  const {e,wrap,button,hint,badge,pop}=window.monitorSuppliers;
  function input(value,placeholder,type="text") {
    const el=e("input");el.type=type;el.value=value??"";el.placeholder=placeholder||"";
    el.autocomplete=type==="password"?"new-password":"off";
    if(type==="number")el.step="any";
    return el;
  }
  function field(label,el){
    const l=e("label",label,"sp-field");l.append(el);el.setAttribute("aria-label",label);return l;
  }
  function check(label,on,change){
    const l=e("label",null,"sp-check"),box=e("input");box.type="checkbox";box.checked=!!on;
    box.addEventListener("change",()=>change(box.checked));l.append(box,e("span",label));return l;
  }
  const sameSite=(url,origin)=>{
    try{return new URL(url).origin===origin;}catch{return false;}
  };
  function apiBase(raw){
    const value=raw.trim();
    let u;
    try{u=new URL(value);}catch{}
    if(!u||!/^https:\/\/[^/?#@]+/i.test(value)||u.username||u.password||/[?#\\\s]/.test(value)||
       /(?:^|\/)(?:\.|%2e){1,2}(?:\/|$)/i.test(value)||value.length>1024||
       /(^|\.)(localhost|local)$|^(0|10|127|169\.254|192\.168|172\.(1[6-9]|2\d|3[01]))\.|^\[(::1?\]|f[cd]|fe[89ab])/i.test(u.hostname.replace(/\.$/,"")))
      throw Error("请填写公网 HTTPS 请求地址，可带路径，不能含账号、参数或片段。");
    u.hostname=u.hostname.replace(/\.$/,"");
    return u.origin+u.pathname.replace(/\/+$/,"");
  }
  function randomHex32(){
    const b=new Uint8Array(16);
    crypto.getRandomValues(b);
    return [...b].map(x=>x.toString(16).padStart(2,"0")).join("");
  }
  function openStandalone(ctx,previous,switchToSub2API){
    const intro=previous?"独立 API / 自营号池供应商仅纳管本地 OpenAI API Key 账号，不覆盖原账号密钥、代理与模型设置。":"免登录直接勾选已有本地 OpenAI API Key 账号（如自建 CPR 号池、New-API 或第三方纯 Key 上游）。";
    const {dialog,body,foot,fail,busy}=pop(previous?"独立供应商设置":"接入供应商",intro,"sp-edit");
    const {channelPolicy,breakerRules}=window.monitorSuppliers;
    const cfg=ctx.getConfig(), groups=ctx.groups||[];
    const mixOpts=(window.monitorSupplierMix?.modeOptions||((m)=>[["ahead","先用档 · P"+(m?.ahead??5)],["own","基准档 · P"+(m?.own??10)],["behind","兜底档 · P"+(m?.behind??20)],["auto","自动排位"],["manual","手动固定"]]))(ctx.mixSettings?.());
    const localAccounts=(ctx.accounts||[]).filter(a=>a.platform==="openai");
    const accountOf=id=>localAccounts.find(a=>a.id===id);
    const groupName=id=>groups.find(g=>g.id===id)?.name||("已删除分组 #"+id);
    const occupied=new Map();
    for(const s of cfg.suppliers||[]){
      if(previous&&s.id===previous.id)continue;
      for(const ch of s.channels||[])if(ch.account_id)occupied.set(ch.account_id,s.name);
    }
    let pending=false;
    const run=async(fn)=>{
      if(pending)return;
      pending=true;busy(true);fail("");
      try{await fn();}catch(err){fail(err.message);}
      finally{pending=false;busy(false);}
    };
    dialog.addEventListener("cancel",ev=>{if(pending)ev.preventDefault();});

    let ownPool=previous?!!previous.own_pool:true;
    let paused=!!previous?.paused;
    let archived=!!previous?.archived;
    const id=previous?.id||randomHex32();
    const name=input(previous?.name,"例如 CPR 自有号池");
    const origin=input(previous?.origin||"","可选，如 http://127.0.0.1:8317 或 CPR 机房号池");
    origin.maxLength=256;
    const interval=input(previous?.interval??10,"5–1440","number");
    const localRate=input(previous?.local_rate||"",ctx.native?.rate?"自动 · "+ctx.native.rate:"自动读取","number");
    const costRate=input(previous?.cost_rate||"","留空不估算，如 0.35","number");
    const costRateField=field("默认固定成本倍率（元/$1 官方价）",costRate);
    const ownNote=hint("");
    const errorLimit=input(previous?.error_limit??20,"1–100","number"), cacheFloor=input(previous?.cache_floor||"","不检查","number");
    const recoverRounds=input(previous?.recover??3,"1–20","number");
    errorLimit.min=1;errorLimit.max=100;cacheFloor.min=0;cacheFloor.max=100;recoverRounds.min=1;recoverRounds.max=20;recoverRounds.step=1;

    const select=(values,chosen)=>{
      const box=e("select");for(const [val,label] of values)box.append(new Option(label,val));box.value=String(chosen);return box;
    };
    const drafts=new Map((previous?.channels||[]).map(ch=>[ch.account_id,{
      selected:true,account_id:ch.account_id,name:ch.name,policy_id:ch.policy_id||"",
      mix_mode:ch.mix_mode||(ownPool?"own":"auto"),mixTouched:!!ch.mix_mode,
      cost_rate:ch.cost_rate||"",missing:!accountOf(ch.account_id)
    }]));
    const channelRefs=[];
    function syncOwnPoolUI(){
      costRateField.hidden=ownPool;
      ownNote.textContent=ownPool
        ?"自营号池将自动汇总进顶部「自有号池」卡片与「真实利润」的自有产出，不计入外部采购余额成本、不触发余额不足停调；融合调度默认放基准档（可随时切到先用 / 兜底 / 自动排位）。"
        :"外部纯 Key 上游按普通外部渠道统计；填写固定成本倍率后，将按「官方价 × 固定成本倍率」估算成本与毛利并参与融合调度价格线。";
      for(const ref of channelRefs){
        ref.costField.hidden=ownPool;
        if(!ref.draft.mixTouched){
          ref.draft.mix_mode=ownPool?"own":"auto";
          ref.modeSelect.value=ref.draft.mix_mode;
        }
      }
    }
    const ownToggle=check("标记为自有号池（自营，如 CPR）",ownPool,on=>{ownPool=on;syncOwnPoolUI();});
    const rules=wrap("");
    const showRules=()=>rules.replaceChildren(breakerRules({error_limit:errorLimit.valueAsNumber||20,cache_floor:cacheFloor.valueAsNumber||0,recover:recoverRounds.valueAsNumber||3}));
    for(const el of [errorLimit,cacheFloor,recoverRounds])el.addEventListener("input",showRules);
    showRules();

    const config=wrap("sp-section",
      wrap("sp-form sp-duo",field("供应商名称",name),field("地址或备注（可选，支持内网/本机）",origin)),
      wrap("sp-form",field("同步间隔（分钟）",interval),field("本地充值倍率",localRate),costRateField),
      ownToggle,ownNote,
      wrap("sp-subhead",e("h3","熔断")),
      wrap("sp-form",field("上游报错率熔断线 %",errorLimit),field("缓存率下限 %",cacheFloor),field("恢复需连续正常轮数",recoverRounds)),
      rules,
      wrap("sp-spread",
        check("暂停同步、测题和熔断管理",paused,v=>paused=v),
        check("移入收藏（收起到「已收藏」，不占主列表）",archived,v=>archived=v)));

    const search=input("","按本地账号名、ID、地址搜索","search");
    search.setAttribute("aria-label","搜索本地 OpenAI API Key 账号");
    const editor=wrap("sp-choices");
    search.addEventListener("input",()=>{
      const q=search.value.toLowerCase().trim();
      for(const row of editor.children)row.hidden=!row.dataset.search.includes(q);
    });

    const items=[];
    for(const a of localAccounts)items.push({id:a.id,account:a,missing:false});
    for(const ch of previous?.channels||[]){
      if(!accountOf(ch.account_id))items.push({id:ch.account_id,account:null,missing:true});
    }
    items.sort((x,y)=>Number(!!drafts.get(y.id)?.selected)-Number(!!drafts.get(x.id)?.selected)||x.id-y.id);
    search.hidden=items.length<5;

    for(const item of items){
      const a=item.account, busyBy=occupied.get(item.id);
      const d=drafts.get(item.id)||{
        selected:false,account_id:item.id,name:a?.name||("账号 #"+item.id),policy_id:"",
        mix_mode:ownPool?"own":"auto",mixTouched:false,cost_rate:"",missing:item.missing
      };
      drafts.set(item.id,d);
      const fields=wrap("sp-channel-body");
      const label="#"+item.id+" · "+(a?.name||d.name);
      const expand=button("",()=>{fields.hidden=!fields.hidden;setOpen();},"sp-link");
      function setOpen(){expand.hidden=!d.selected;expand.textContent=fields.hidden?"展开":"收起";expand.setAttribute("aria-expanded",String(!fields.hidden));}
      const toggle=check(label,d.selected,on=>{d.selected=on;fields.hidden=!on;box.classList.toggle("sp-selected",on);setOpen();});
      if((busyBy||item.missing)&&!d.selected)toggle.querySelector("input").disabled=true;
      const statusTag=busyBy?badge("已绑定 "+busyBy,"amber")
        :item.missing?badge("原账号已删除","red")
        :a?.schedulable===false?badge("原版停调","amber")
        :badge((Number.isSafeInteger(a?.priority)?"P"+a.priority+" · ":"")+"并发 "+(a?.max??"—"),"teal");
      const box=wrap("sp-choice"+(d.selected?" sp-selected":""),wrap("sp-spread",toggle,statusTag,expand),fields);
      box.dataset.search=[item.id,a?.name,a?.url,d.name].join(" ").toLowerCase();
      box.dataset.key=String(item.id);
      fields.hidden=!d.selected||(!!ctx.focusKey&&ctx.focusKey!==item.id);
      setOpen();

      const chName=input(d.name,"通道显示名称（不改原版账号名）");
      chName.addEventListener("input",()=>{d.name=chName.value.trim();});
      const modeSelect=select(mixOpts,d.mix_mode);
      modeSelect.addEventListener("change",()=>{d.mix_mode=modeSelect.value;d.mixTouched=true;});
      const policySelect=select([["","跟随分组策略"],["off","不检测"],...(cfg.policies||[]).map(v=>[v.id,v.name])],d.policy_id);
      const planHint=hint("");
      const updatePlan=()=>{planHint.textContent=channelPolicy(cfg,{policy_id:d.policy_id,account_id:item.id,groups:a?.group_ids||[]}).description;};
      policySelect.addEventListener("change",()=>{d.policy_id=policySelect.value;updatePlan();});
      updatePlan();
      const chCost=input(d.cost_rate,"留空沿用默认","number");
      chCost.addEventListener("input",()=>{d.cost_rate=chCost.value.trim();});
      const costField=field("单通道成本倍率（可选）",chCost);
      channelRefs.push({draft:d,modeSelect,costField});

      const metaText=item.missing
        ?"原版已找不到本地账号 #"+item.id+"，请取消勾选解除绑定。"
        :"地址："+(a.url||"默认 OpenAI")+" · 分组："+((a.group_ids||[]).map(groupName).join("、")||"未分配")+" · 并发 "+(a.max??"—")+(Number.isSafeInteger(a.priority)?" · 当前优先级 "+a.priority:"")+"。仅纳管监控、智商检测、熔断与排位，不覆盖原账号密钥与模型设置。";
      fields.append(
        wrap("sp-form sp-duo",field("通道显示名称",chName),field("融合调度档位",modeSelect)),
        wrap("sp-form sp-duo",field("检测策略",policySelect),costField),
        planHint,
        e("div",metaText,"sp-standalone-meta"));
      editor.append(box);
    }
    if(!items.length)editor.append(hint("当前没有可绑定的本地 OpenAI API Key 账号。请先在账号管理中添加你的 CPR 或外部 API Key 账号，再回到此处纳管。"));
    syncOwnPoolUI();

    const channels=wrap("sp-section",e("h3","绑定本地 OpenAI API Key 账号"),hint("支持绑定本机 / 内网地址（如 CPR）或公网 API Key 账号；一个供应商下可勾选多个通道。"),search,editor);

    function askStandaloneRemoval(rows){
      return new Promise(resolve=>{
        const panel=pop("解除独立通道绑定","默认仅解除供应商纳管，保持原版账号及其当前调度状态不变。","sp-detail");
        const actions=new Map();
        for(const c of rows){
          const a=accountOf(c.account_id);
          const missing=!a;
          const choice=missing
            ?select([["unlink","账号已不存在，仅解除绑定"]],"unlink")
            :select([["keep","仅解除供应商绑定（保留原账号与调度状态）"],["stop","保留账号并停止调度"],["delete","删除原版账号"]],"keep");
          choice.disabled=missing;
          actions.set(c.key_id,choice);
          panel.body.append(wrap("sp-section",e("b",c.name+" · #"+c.account_id+(a?.name&&a.name!==c.name?" · "+a.name:"")),
            hint("本地分组 · "+((a?.group_ids||c.groups||[]).map(groupName).join("、")||"未分配")),
            field("解绑方式",choice)));
        }
        panel.foot.append(wrap("",button("取消",()=>panel.dialog.close()),button("确认解绑",()=>{
          resolve(new Map([...actions].map(([k,el])=>[k,el.value])));panel.dialog.close();
        },"primary")));
        panel.dialog.addEventListener("close",()=>resolve(null));
        panel.dialog.showModal();
      });
    }

    async function submit(removing){
      const draft={
        id,kind:"standalone",own_pool:ownPool,origin:origin.value.trim(),name:name.value.trim(),
        interval:Number(interval.value),paused,...(archived?{archived:true}:{}),local_rate:Number(localRate.value)||0,
        error_limit:errorLimit.valueAsNumber,recover:recoverRounds.valueAsNumber,channels:[]
      };
      if(cacheFloor.value)draft.cache_floor=cacheFloor.valueAsNumber;
      if(!ownPool&&costRate.value.trim()){
        if(costRate.validity.badInput||!(costRate.valueAsNumber>0))throw Error("默认固定成本倍率须为正数，或留空。");
        draft.cost_rate=costRate.valueAsNumber;
      }
      if(!removing){
        if(!draft.name||draft.name.length>60)throw Error("请填写 1–60 字的供应商名称。");
        if(draft.origin.length>256)throw Error("地址或备注不能超过 256 字。");
        if(!Number.isInteger(draft.interval)||draft.interval<5||draft.interval>1440)throw Error("同步间隔须为 5–1440 分钟的整数。");
        if(!(draft.error_limit>=1&&draft.error_limit<=100)||cacheFloor.value&&!(draft.cache_floor>=0&&draft.cache_floor<=100)||!Number.isInteger(draft.recover)||draft.recover<1||draft.recover>20)
          throw Error("请核对熔断设置：报错率 1–100%，缓存率 0–100% 或留空，恢复轮数 1–20。");
        if(localRate.validity.badInput||localRate.value&&!(localRate.valueAsNumber>0))throw Error("本地充值倍率须大于 0，或留空自动读取。");
        for(const d of drafts.values()){
          if(!d.selected)continue;
          if(d.missing)throw Error(d.name+" 的本地账号 #"+d.account_id+" 已不存在，请取消勾选后再保存。");
          if(!d.name||d.name.length>100)throw Error("请为账号 #"+d.account_id+" 填写 1–100 字的通道名称。");
          const a=accountOf(d.account_id);
          const ch={key_id:d.account_id,group_id:0,name:d.name,account_id:d.account_id,groups:a?.group_ids||[],policy_id:d.policy_id,mix_mode:d.mix_mode};
          if(!ownPool&&d.cost_rate!==""){
            const n=Number(d.cost_rate);
            if(!(Number.isFinite(n)&&n>0&&n<=1e6))throw Error(d.name+" 的单通道成本倍率须为正数，或留空。");
            ch.cost_rate=n;
          }
          draft.channels.push(ch);
        }
        if(!draft.channels.length)throw Error("请至少勾选一个本地 OpenAI API Key 账号。");
        if(draft.channels.length>100)throw Error("最多支持 100 个通道。");
      }
      const removed=(previous?.channels||[]).filter(c=>c.account_id&&!draft.channels.some(d=>d.account_id===c.account_id));
      const actions=removed.length?await askStandaloneRemoval(removed):new Map();
      if(!actions)return;
      if(removing&&!removed.length&&!window.confirm("移除独立供应商「"+previous.name+"」？"))return;
      const commit=async()=>{
        for(const ch of removed){
          const action=actions.get(ch.key_id)||"keep";
          const res=await ctx.bridge.request("suppliers.detach",{supplier:{...previous,channels:[ch]},admin_key:"",action,secret:""});
          if(res.error)throw Error(ch.name+" 解绑失败："+res.error);
        }
      };
      saveBtn.textContent="正在保存…";
      try{
        await ctx.save(previous,removing?null:draft,"",commit);
        dialog.close();
      }finally{saveBtn.textContent="保存并完成";}
    }

    if(!previous&&switchToSub2API){
      const subBtn=button("登录 sub2api 站点",()=>{dialog.close();switchToSub2API();});
      const soloBtn=button("独立 API / 自营号池（免登录）",()=>{});
      subBtn.setAttribute("aria-pressed","false");
      soloBtn.setAttribute("aria-pressed","true");
      const kindBar=wrap("model-mode sp-kind-switch",subBtn,soloBtn);
      kindBar.setAttribute("role","group");kindBar.setAttribute("aria-label","供应商接入类型");
      body.append(kindBar);
    }
    const cancelBtn=button("取消",()=>dialog.close());
    const saveBtn=button("保存并完成",()=>run(()=>submit(false)),"primary");
    const removeBtn=button("移除供应商",()=>run(()=>submit(true)),"sp-remove");
    removeBtn.hidden=!previous;
    const effects=hint("取消会丢弃本次草稿。独立供应商不会修改原账号的密钥、代理或模型配置。");
    body.append(config,channels,effects);
    foot.append(removeBtn,wrap("",cancelBtn,saveBtn));
    dialog.showModal();
    if(ctx.focusKey)editor.querySelector('[data-key="'+ctx.focusKey+'"]')?.scrollIntoView?.({block:"start"});
  }
  function open(ctx,previous,verified) {
    if(previous?.kind==="standalone"){openStandalone(ctx,previous);return;}
    const intro=verified?"已匹配「"+previous.name+"」。保留原通道设置，保存后更新登录会话。":"可登录另一台 sub2api 站点，或免登录绑定本地 CPR / 独立 API Key 账号。";
    const {dialog,body,foot,fail,busy}=pop(previous?"供应商设置":"接入供应商",intro,"sp-edit");
    let auth=verified||previous, options=[], pending=false;
    const drafts=new Map((previous?.channels||[]).map(ch=>[ch.key_id,{...structuredClone(ch),selected:true}]));
    const run=async(fn)=>{
      if(pending)return;
      pending=true;busy(true);fail("");
      try{await fn();}catch(err){fail(err.message);}
      finally{pending=false;busy(false);}
    };
    dialog.addEventListener("cancel",ev=>{if(pending)ev.preventDefault();});
    const name=input(previous?.name,"例如 华南站"),origin=input(previous?.origin,"https://供应商域名","url");
    const email=input("","供应商登录邮箱","email"),password=input("","只用于登录","password"),code=input("","开启两步验证时填写");
    const interval=input(previous?.interval??10,"5–1440","number"),upRate=input(previous?.up_rate||"","自动读取","number");
    const localRate=input(previous?.local_rate||"",ctx.native?.rate?"自动 · "+ctx.native.rate:"自动读取","number");
    const hasAdmin=true;
    const admin=input("","已使用内置管理员通道（无需填写）","password");
    let paused=!!previous?.paused;
    const login=wrap("sp-section"),config=wrap("sp-section"),channels=wrap("sp-section");
    const title=wrap("sp-line");
    const token=input("","粘贴以 rt_ 开头的供应商刷新令牌","password");
    token.autocomplete="off";token.spellcheck=false;token.autocapitalize="none";
    let useToken=false,preview="";
    const passwordMode=button("账号密码",()=>switchMode(false));
    const tokenMode=button("Refresh Token",()=>switchMode(true));
    const modes=wrap("model-mode",passwordMode,tokenMode);
    modes.setAttribute("role","group");modes.setAttribute("aria-label","登录方式");
    function website(){
      const raw=origin.value.trim();
      let url;
      try{url=new URL(raw);}catch{}
      if(!url||!/^https:\/\/[^\s/?#@\\]+\/?$/i.test(raw)||url.protocol!=="https:"||url.username||url.password||url.pathname!=="/")
        throw Error("请填写供应商网站的 HTTPS 根地址，不含路径、参数或账号信息。");
      const host=url.hostname.replace(/\.$/,"");
      if(/(^|\.)(localhost|local)$|^(0|10|127|169\.254|192\.168|172\.(1[6-9]|2\d|3[01]))\.|^\[(::1?\]|f[cd]|fe[89ab])/i.test(host))
        throw Error("仅支持公网供应商地址。");
      url.hostname=host;
      return url.origin;
    }
    const visit=button("打开供应商登录页 ↗",()=>{
      fail("");
      try{window.open(website()+"/login","_blank","noopener,noreferrer");}catch(err){fail(err.message);}
    },"sp-visit");
    const credentials=wrap("sp-form",field("登录邮箱",email),field("登录密码",password),field("动态验证码",code));
    const tokenFields=wrap("sp-auth-fields",field("Refresh Token",token),
      hint("建议单独登录一次，再手动粘贴令牌。登录页不会自动回传凭证。"),
      wrap("sp-warning",e("strong","导入即换新令牌，取消无法撤回。"),e("span","原浏览器可能需重新登录。绑定 IP 或浏览器时可能导入失败。")));
    const retryInfo=wrap("sp-auth-fields",hint("新凭证已加密暂存 1 小时。可在此窗口重试，关闭后需用新令牌重新连接。"),
      wrap("sp-line",button("更换凭证",()=>{clearAuth();renderLogin();fail("");token.focus();})));
    const method=wrap("sp-spread",modes,visit);
    function clearAuth(){
      token.value=password.value=code.value=email.value=preview="";
    }
    function switchMode(next){
      if(useToken===next)return;
      useToken=next;clearAuth();fail("");renderLogin();
    }
    function renderLogin(){
      passwordMode.setAttribute("aria-pressed",String(!useToken));
      tokenMode.setAttribute("aria-pressed",String(useToken));
      origin.disabled=!!auth||!!preview;
      method.hidden=!!preview;
      credentials.hidden=useToken;
      visit.hidden=!useToken;
      tokenFields.hidden=!useToken||!!preview;
      retryInfo.hidden=!preview;
      connect.textContent=preview?"重试读取通道":useToken?"导入并读取通道":"登录并读取通道";
    }
    const connect=button("登录并读取通道",()=>run(async()=>{
      const site=website();
      let payload;
      try{
        if(useToken){
          if(!preview){
            const value=token.value.trim();
            if(!/^rt_[0-9a-f]{64}$/.test(value))throw Error("请填写供应商 sub2api 的 Refresh Token（rt_ 开头，后接 64 位十六进制字符）。");
            connect.textContent="正在导入…";
            const result=await ctx.bridge.request("suppliers.connect",{origin:site,refresh_token:value});
            if(!result.preview||result.origin!==site)throw Error("未收到有效的暂存凭证，请重新连接。");
            preview=result.preview;token.value="";origin.value=site;
            renderLogin();
          }
          payload={origin:site,preview};
          connect.textContent="正在读取通道…";
        }else{
          if(!email.value.trim()||!password.value)throw Error("请填写供应商邮箱和密码。");
          payload={origin:site,email:email.value.trim(),password:password.value,totp:code.value.trim()};
          connect.textContent="正在连接…";
        }
        if(auth)payload.expected_id=auth.id;
        const result=await ctx.bridge.request("suppliers.connect",payload);
        if(result.origin!==site||auth&&auth.id!==result.id)throw Error("登录账号与原供应商不一致。要接入新账号，请返回后选择「接入供应商」。");
        clearAuth();
        // A successful import already consumed the token. Keep the verified
        // session even when the user started from Add for an existing account.
        const existing=!previous && ctx.getConfig().suppliers?.find(v=>v.id===result.id&&v.origin===site);
        if(existing){dialog.close();open(ctx,existing,result);return;}
        auth=result;origin.value=result.origin;
        if(!name.value.trim())name.value=new URL(result.origin).hostname.slice(0,60);
        updateKeys(result.keys);connected();
      }finally{renderLogin();}
    }),"primary");
    login.append(field("供应商网站",origin),method,credentials,tokenFields,retryInfo);
    dialog.addEventListener("close",()=>{clearAuth();admin.value="";},{once:true});
    const catalog=button("更新通道列表",()=>run(async()=>{
      catalog.textContent="读取中…";
      try{updateKeys((await ctx.bridge.request("suppliers.catalog",{id:previous.id})).keys);}
      finally{catalog.textContent="更新通道列表";}
    }));
    const reconnect=button("重新登录",()=>{showLogin();(useToken?token:email).focus();});
    const catalogTitle=wrap("sp-spread",e("h3","通道"),wrap("sp-line",previous?catalog:null));
    const search=input("","按 Key 名称、通道、ID 搜索","search");search.setAttribute("aria-label","搜索通道");
    const editor=wrap("sp-choices");
    search.addEventListener("input",()=>{
      for(const row of editor.children)row.hidden=!row.dataset.search.includes(search.value.toLowerCase().trim());
    });
    const {channelPolicy,factor,breakerRules}=window.monitorSuppliers;
    const cfg=ctx.getConfig(),groups=ctx.groups||[],accounts=ctx.accounts||[];
    const select=(values,chosen)=>{
      const box=e("select");for(const [id,label] of values)box.append(new Option(label,id));box.value=String(chosen);return box;
    };
    const errorLimit=input(previous?.error_limit??20,"1–100","number"),cacheFloor=input(previous?.cache_floor||"","不检查","number");
    const recoverRounds=input(previous?.recover??3,"1–20","number");
    let archived=!!previous?.archived;
    errorLimit.min=1;errorLimit.max=100;cacheFloor.min=0;cacheFloor.max=100;recoverRounds.min=1;recoverRounds.max=20;recoverRounds.step=1;
    const rules=wrap("");
    const showRules=()=>rules.replaceChildren(breakerRules({error_limit:errorLimit.valueAsNumber||20,cache_floor:cacheFloor.valueAsNumber||0,recover:recoverRounds.valueAsNumber||3}));
    for(const el of [errorLimit,cacheFloor,recoverRounds])el.addEventListener("input",showRules);
    showRules();
    const adminField=field("本地管理员 Key",admin);
    adminField.hidden=true;
    config.append(wrap("sp-form",field("供应商名称",name),field("同步间隔（分钟）",interval),adminField),
      wrap("sp-form",field("上游充值倍率",upRate),field("本地充值倍率",localRate)),
      hint("充值倍率指每 1 元到账的美元额度，留空自动读取，用于折算成本和毛利。"),
      wrap("sp-subhead",e("h3","熔断")),
      wrap("sp-form",field("上游报错率熔断线 %",errorLimit),field("缓存率下限 %",cacheFloor),field("恢复需连续正常轮数",recoverRounds)),
      rules,wrap("sp-spread",
        check("暂停同步、测题和熔断管理",paused,v=>paused=v),
        check("移入收藏（收起到「已收藏」，不占主列表）",archived,v=>archived=v)));
    channels.append(catalogTitle,hint("每个通道可单独设置 API 请求地址。登录和账单仍使用供应商网站，测题使用上游额度。"),search,editor);
    const secrets=new Map(),done=new Map(),summaries=new Map(),fetched=new Map();
    const settingsKey=d=>JSON.stringify([[...(d.models||[])].sort(),Object.entries(d.mapping||{}).sort(),
      d.options?Object.entries(d.options).filter(([,v])=>v!==false&&v!==""&&v!=null).sort():null]);
    // Defaults of a new account in the original create dialog.
    const freshOptions=()=>({ws_mode:"off",rate:1});
    const accountOf=id=>accounts.find(a=>a.id===id);
    const groupsReady=ctx.groupsReady!==false&&groups.length>0;
    const usableGroups=groups.filter(g=>g.usable!==false);
    const usableGroupIDs=new Set(usableGroups.map(g=>g.id));
    const groupByID=new Map(groups.map(g=>[g.id,g]));
    const groupName=id=>groupByID.get(id)?.name||("已删除分组 #"+id);
    const invalidGroupLabel=id=>{
      const g=groupByID.get(id);
      if(!g)return "已删除分组 #"+id;
      return (g.name?"「"+g.name+"」":"#"+id)+(g.reason?"（"+g.reason+"）":"（不可用）");
    };
    const pruneInvalidGroups=ids=>{
      const unique=[...new Set((ids||[]).filter(id=>Number.isInteger(id)&&id>0))];
      if(!groupsReady)return {kept:unique,removed:[]};
      return {
        kept:unique.filter(id=>usableGroupIDs.has(id)),
        removed:unique.filter(id=>!usableGroupIDs.has(id))
      };
    };
    const known=id=>previous?.channels.find(x=>x.key_id===id);
    async function confirmEndpoints(rows){
      const changed=rows.filter(ch=>{
        const base=ch.base_url||auth.origin;
        return !sameSite(base,auth.origin)&&base!==known(ch.key_id)?.base_url&&base!==drafts.get(ch.key_id).confirmedBase;
      });
      if(!changed.length)return true;
      const panel=pop("确认 API 请求地址","以下地址与供应商网站不同。通道密钥将用于向这些地址发送请求，请确认地址可信。","sp-detail");
      for(const ch of changed){
        panel.body.append(wrap("sp-section",e("b",ch.name+" · Key #"+ch.key_id),e("b",ch.base_url)));
      }
      return new Promise(resolve=>{
        panel.foot.append(wrap("",button("取消",()=>panel.dialog.close()),button("确认使用",()=>{
          for(const ch of changed)drafts.get(ch.key_id).confirmedBase=ch.base_url;
          resolve(true);panel.dialog.close();
        },"primary")));
        panel.dialog.addEventListener("close",()=>resolve(false));panel.dialog.showModal();
      });
    }
    function refreshCost(){for(const update of summaries.values())update();}
    upRate.addEventListener("input",refreshCost);
    function updateKeys(keys){
      options=keys.slice();
      for(const d of drafts.values())if(!options.some(k=>k.key_id===d.key_id))options.push({...d,status:"missing"});
      options.sort((a,b)=>Number(!!drafts.get(b.key_id)?.selected)-Number(!!drafts.get(a.key_id)?.selected));
      search.value="";search.hidden=options.length<5;
      editor.replaceChildren(...options.map(makeChannel));
      if(!options.length)editor.append(hint("暂时没有可用的通道。"));
    }
    function showLogin(){
      fail("");clearAuth();renderLogin();
      dialog.classList.add("sp-login");
      config.hidden=channels.hidden=save.hidden=title.hidden=effects.hidden=remove.hidden=true;
      login.hidden=connect.hidden=security.hidden=false;
      body.scrollTop=0;
    }
    function connected(){
      dialog.classList.remove("sp-login");
      login.hidden=connect.hidden=security.hidden=true;
      config.hidden=channels.hidden=save.hidden=title.hidden=effects.hidden=false;
      const changed=auth.session!==previous?.session;
      catalog.hidden=changed;remove.hidden=changed||!previous;
      title.replaceChildren(badge(changed?"已验证 · 待保存":"已接入","green"),e("b",auth.origin),reconnect);
      body.scrollTop=0;
    }
    // Whitelist and mapping, as in the original edit dialog.
    function modelEditor(k,d,addModel,tokens){
      const box=wrap("sp-models"),status=hint(""),rows=wrap("sp-map");
      const list=e("datalist");list.id="sp-models-"+k.key_id;
      const white=button("模型白名单",()=>setMode("whitelist")),map=button("模型映射",()=>setMode("mapping"));
      const modes=wrap("model-mode",white,map);modes.setAttribute("role","group");modes.setAttribute("aria-label","模型设置方式");
      let token=null;
      const available=()=>[...new Set([...(fetched.get(k.key_id)||[]),...(k.models||[]),...d.models,...d.rows.map(r=>r[1])].filter(Boolean))];
      const pull=button("同步上游支持的模型",()=>run(async()=>{
        pull.textContent="获取中…";
        try{
          const ch={key_id:d.key_id,group_id:d.group_id,name:d.name||"通道",account_id:d.account_id||0,base_url:apiBase(d.address)};
          if(!await confirmEndpoints([ch]))return;
          const out=await ctx.bridge.request("suppliers.models",{supplier:{id:auth.id,session:auth.session,origin:auth.origin,name:name.value.trim()||"供应商",interval:10,error_limit:20,recover:3,channels:[ch]},admin_key:"",action:"",secret:secrets.get(d.key_id)?.value.trim()||""});
          const fresh=out.models.filter(m=>!available().includes(m)).length;
          fetched.set(k.key_id,out.models||[]);
          status.textContent="上游共 "+out.models.length+" 个模型，新增 "+fresh+" 个可选项"+(out.warnings?"（"+out.warnings+" 条提示）":"")+"，白名单可点选，映射可直接选择。";
          render();
        }finally{pull.textContent="同步上游支持的模型";}
      }));
      const clear=button("清除所有模型",()=>{d.models=[];d.rows=[];render();});
      const add=button("添加",()=>addTyped());
      function addTyped(){
        const added=addModel.value.split(/[\s,，]+/).filter(Boolean);
        if(added.length){d.models=[...new Set([...d.models,...added])];addModel.value="";render();}
      }
      addModel.addEventListener("keydown",ev=>{if(ev.key==="Enter"){ev.preventDefault();addTyped();}});
      function setMode(mode){
        if(d.mode===mode)return;
        // Carry the list over so switching never silently drops models.
        if(mode==="mapping")d.rows=d.models.map(m=>[m,m]);
        else d.models=[...new Set(d.rows.map(r=>r[0]).filter(Boolean))];
        if(mode==="mapping")d.models=[];else d.rows=[];
        d.mode=mode;render();
      }
      function mapRow(r,i){
        const from=input(r[0],"请求模型"),to=input(r[1],"实际模型");
        from.setAttribute("list",list.id);to.setAttribute("list",list.id);
        from.setAttribute("aria-label","请求模型 "+(i+1));to.setAttribute("aria-label","实际模型 "+(i+1));
        from.addEventListener("input",()=>r[0]=from.value.trim());to.addEventListener("input",()=>r[1]=to.value.trim());
        const drop=button("×",()=>{d.rows.splice(d.rows.indexOf(r),1);render();},"icon-button");drop.setAttribute("aria-label","删除映射 "+(i+1));
        return wrap("sp-map-row",from,e("span","→","sp-arrow"),to,drop);
      }
      function render(t=token){
        token=t;status.hidden=!status.textContent;
        white.setAttribute("aria-pressed",String(d.mode!=="mapping"));map.setAttribute("aria-pressed",String(d.mode==="mapping"));
        list.replaceChildren(...available().map(m=>new Option(m)));
        tokens.replaceChildren();rows.replaceChildren();
        const mapping=d.mode==="mapping";
        tokens.hidden=custom.hidden=mapping;rows.hidden=!mapping;
        if(mapping){
          rows.append(...d.rows.map(mapRow),wrap("sp-line",button("添加映射",()=>{d.rows.push(["",""]);render();rows.querySelector(".sp-map-row:last-of-type input")?.focus();})));
          count.replaceChildren(badge(d.rows.length?d.rows.length+" 条映射":"不限模型",d.rows.length?"teal":""));
        }else{
          count.replaceChildren(badge(d.models.length?d.models.length+" 个模型":"不限模型",d.models.length?"teal":""));
          for(const m of available())token?.(tokens,m,m,d.models);
          if(!available().length)tokens.append(hint("点「同步上游支持的模型」读取列表，或在下方自定义添加。"));
        }
      }
      const count=wrap("sp-line"),custom=wrap("sp-map-row sp-custom",addModel,add);
      box.append(wrap("sp-spread",wrap("sp-line",e("b","模型"),count),wrap("sp-line",pull,clear)),modes,tokens,custom,rows,list,status,
        hint("白名单为空表示不限模型；映射模式只接受左侧请求模型并转发为右侧实际模型。* 只能放在请求模型末尾。"));
      return {box,render};
    }
    function makeChannel(k){
      const saved=known(k.key_id);
      const d=drafts.get(k.key_id)||{name:k.name||k.group||"通道 "+k.key_id,key_id:k.key_id,group_id:k.group_id,account_id:0};
      d.limit||=3;
      const liveAccount=accountOf(d.account_id);
      const initialGroups=liveAccount?.group_ids?[...liveAccount.group_ids]:(d.groups??[]);
      const cleaned=pruneInvalidGroups(initialGroups);
      d.groups=cleaned.kept;
      d.prunedGroups=cleaned.removed;
      d.models??=[...(accountOf(d.account_id)?.models||[])];
      d.mapping??={};
      d.mode??=Object.keys(d.mapping).length?"mapping":"whitelist";
      d.rows??=Object.entries(d.mapping);
      if(!d.account_id&&!d.options)d.options=freshOptions();
      d.address??=d.base_url||auth.origin;
      d.policy_id||="";
      drafts.set(k.key_id,d);
      const fields=wrap("sp-channel-body"),label=(k.name||"未命名")+" · #"+k.key_id;
      const expand=button("",()=>{fields.hidden=!fields.hidden;setOpen();},"sp-link");
      function setOpen(){expand.hidden=!d.selected;expand.textContent=fields.hidden?"展开":"收起";expand.setAttribute("aria-expanded",String(!fields.hidden));}
      const toggle=check(label,d.selected,on=>{d.selected=on;fields.hidden=!on;box.classList.toggle("sp-selected",on);setOpen();});
      if((!k.group_id||k.status==="missing"||k.platform&&k.platform!=="openai")&&!d.selected)toggle.querySelector("input").disabled=true;
      const head=wrap("sp-spread",toggle,badge(k.status==="missing"?"Key 已移除":!k.group_id?"未绑分组":(k.group||"分组 #"+k.group_id)),expand);
      const box=wrap("sp-choice"+(d.selected?" sp-selected":""),head,fields);
      box.dataset.search=[k.name,k.group,k.key_id,d.name].join(" ").toLowerCase();
      box.dataset.key=k.key_id;
      fields.hidden=!d.selected||!!ctx.focusKey&&ctx.focusKey!==k.key_id;setOpen();
      if(d.group_id!==k.group_id&&k.group_id){
        const nextGroupLabel=k.group?"#"+k.group_id+"（"+k.group+"）":"#"+k.group_id;
        const warn=wrap("sp-warning sp-group-drift");
        const accept=button("确认新分组",()=>{d.group_id=k.group_id;warn.remove();fail("");},"primary");
        warn.append(e("span","上游分组 #"+d.group_id+" 已改为 "+nextGroupLabel+"，请核对费率并确认。"),accept);
        fields.append(warn);
      }
      const account=e("select"),binding=wrap("sp-spread sp-warning sp-binding");
      const address=input(d.address,auth.origin,"url"),addressNote=hint("");
      address.maxLength=1024;address.spellcheck=false;address.autocapitalize="none";
      const useDefault=button("使用网站地址",()=>{address.value=auth.origin;editAddress();},"sp-link");
      const addressRow=wrap("sp-address",field("API 请求地址",address),wrap("sp-spread",addressNote,useDefault));
      function showAddress(){
        address.disabled=!!d.loading;
        useDefault.hidden=address.disabled||d.address===auth.origin;
        addressNote.textContent=d.loading?"正在核对原版账号地址…":
          d.view?.base_url&&d.view.base_url!==(saved?.base_url||auth.origin)&&saved?.account_id===d.account_id?
          "原版当前地址 · "+d.view.base_url+"，保存后按输入值同步。":
          "用于本地转发、模型同步和检测，可填写不同域名或路径。";
        address.title=d.address;
      }
      function editAddress(){
        d.address=address.value.trim();d.addressEdited=true;
        fetched.delete(d.key_id);showAddress();
        if(!d.account_id)showBinding();
      }
      address.addEventListener("input",editAddress);
      function showBinding(){
        binding.hidden=!d.missing&&!d.replace;
        account.disabled=!!saved?.account_id||!!d.written;
        if(d.missing||d.replace&&!d.account_id){
          const id=saved.account_id;
          account.replaceChildren(new Option(d.replace?"保存时自动创建账号":"原账号 #"+id+" 已不存在",d.account_id));
          const undo=!!d.replace;
          const action=button(undo?"撤销重建":"解绑并重建",()=>{
            d.replace=undo?0:id;d.account_id=undo?id:0;d.missing=undo;
            if(!undo)d.options??=freshOptions();
            showBinding();choices();renderOptions();fail("");
          });
          binding.replaceChildren(e("span",undo?"保存时解除 #"+id+" 的绑定，用当前设置新建本地账号。上游 Key 保留。":
            "原版已找不到账号 #"+id+"。可保留通道配置，重新创建本地账号。"),action);
          return;
        }
        binding.hidden=true;
        let host="";
        try{host=new URL(d.address).origin;}catch{}
        const same=accounts.filter(a=>a.platform==="openai"&&(a.id===d.account_id||sameSite(a.url,host)));
        const list=same.map(a=>new Option("#"+a.id+" · "+(a.schedulable===false?"停调 · ":"")+a.name,a.id));
        if(d.account_id&&!same.some(a=>a.id===d.account_id))list.push(new Option((d.written?"已创建 #":"原绑定 #")+d.account_id,d.account_id));
        account.replaceChildren(new Option("自动创建账号",0),...list);account.value=String(d.account_id);
        account.title=account.selectedOptions[0]?.text||"";
      }
      d.refreshBinding=()=>{showBinding();showAddress();update();};
      const secret=secrets.get(k.key_id)||input("","只用于本次建号","password");
      secret.autocomplete="off";secrets.set(k.key_id,secret);
      const paste=field("通道密钥",secret);
      const channel=input(d.name,"通道名称"),limit=input(d.limit,"1–10000","number");
      channel.addEventListener("input",()=>{d.name=channel.value.trim();previewName()});
      limit.addEventListener("input",()=>d.limit=limit.valueAsNumber);
      const policy=select([["","跟随分组策略"],["off","不检测"],...(cfg.policies||[]).map(v=>[v.id,v.name])],d.policy_id);
      const cost=hint(""),modelBox=wrap("sp-tokens"),groupBox=wrap("sp-tokens"),prunedNote=wrap("sp-inline sp-pruned-note"),plan=hint(""),accountHint=hint("");
      prunedNote.hidden=true;
      const addModel=input("","自定义模型名称，多个用逗号分隔");
      const models=modelEditor(k,d,addModel,modelBox),options=wrap("sp-options");
      function previewName(){
        const format=cfg.naming?.format||"{通道码}{档位码} {套餐} {邮箱}";
        const matched=Object.entries(cfg.naming?.channels||{}).filter(([_,id])=>d.groups.includes(id));
        const code=matched.length===1?matched[0][0]:"0";
        const vars={通道码:code,状态码:code,档位码:d.key_id,套餐:name.value.trim(),邮箱:d.name};
        accountHint.textContent="原版账号名 · "+format.replace(/\{(通道码|状态码|档位码|套餐|邮箱)\}/g,(_,key)=>vars[key]);
      }
      const update=()=>{
        paste.hidden=!!d.account_id||!k.needs_key&&!d.replace;
        secret.placeholder=k.needs_key?"只用于本次建号":"仅在上游隐藏完整密钥时填写";
        const recharge=Number(upRate.value)||k.recharge||ctx.report?.recharge;
        const report=ctx.report?.channels?.[k.key_id];
        const v=k.rate??report?.override??report?.rate;
        const rate=Number.isFinite(v)&&recharge>0?v/recharge:null;
        cost.textContent="成本倍率 "+factor(rate)+" · "+(k.rate_source||report?.source||"待同步");
        plan.textContent=channelPolicy(cfg,d).description;
        previewName();
      };
      summaries.set(k.key_id,update);
      function choices(){
        groupBox.replaceChildren();modelBox.replaceChildren();
        const token=(node,title,id,values)=>{
          const b=button(title,()=>{const i=values.indexOf(id);if(i>=0)values.splice(i,1);else values.push(id);choices();},"sp-token");
          b.setAttribute("aria-pressed",String(values.includes(id)));node.append(b);
        };
        const visibleGroups=groupsReady?usableGroups.map(g=>g.id):[...new Set([...groups.map(g=>g.id),...d.groups])];
        for(const id of visibleGroups)token(groupBox,groupName(id),id,d.groups);
        if(!visibleGroups.length)groupBox.append(hint("未读取到可用的 OpenAI 分组，请检查本地分组权限。"));
        if(d.prunedGroups?.length){
          prunedNote.hidden=false;
          prunedNote.textContent="已自动忽略不可用分组："+d.prunedGroups.map(invalidGroupLabel).join("、")+"（保存后同步清理）。";
        }else{
          prunedNote.hidden=true;
          prunedNote.textContent="";
        }
        models.render(token);
        update();
      }
      account.addEventListener("change",()=>{
        d.account_id=Number(account.value);
        d.view=null;d.addressEdited=false;d.loading=false;d.loadError="";
        const a=accountOf(d.account_id);
        if(a){
          const nextGroups=pruneInvalidGroups(a.group_ids||[]);
          d.groups=nextGroups.kept;d.prunedGroups=nextGroups.removed;
          d.models=[...(a.models||[])];d.limit=Number(a.max)||d.limit;limit.value=d.limit;
        }else{
          d.prunedGroups=[];
        }
        d.options=d.account_id?undefined:freshOptions();d.loaded=false;
        choices();loadSettings();
      });
      // The original account is the source of truth for models and options.
      function loadSettings(){d.loadPromise=readSettings();}
      async function readSettings(){
        if(!d.account_id||d.loaded){showAddress();showBinding();renderOptions();return;}
        const id=d.account_id,version=d.readVersion=(d.readVersion||0)+1;
        d.loading=true;d.loadError="";showAddress();showBinding();renderOptions();
        try{
          const v=await ctx.bridge.request("suppliers.account",{account_id:id});
          if(d.account_id!==id||version!==d.readVersion)return;
          if(v.missing){
            if(saved?.account_id!==id)throw Error("所选账号已不存在，请重新选择。");
            d.missing=d.loaded=true;fields.hidden=false;setOpen();return;
          }
          if(v.base_url&&!d.addressEdited)d.address=address.value=v.base_url;
          d.mapping=v.mapping||{};d.models=Object.keys(d.mapping).length?[]:[...(v.models||[])];
          d.mode=Object.keys(d.mapping).length?"mapping":"whitelist";d.rows=Object.entries(d.mapping);
          d.options={...v.options};d.view=v;d.loaded=true;d.base=settingsKey(d);
        }catch(err){if(d.account_id===id&&version===d.readVersion)d.loadError=err.message;}
        finally{if(d.account_id===id&&version===d.readVersion){d.loading=false;showAddress();showBinding();choices();renderOptions();}}
      }
      function renderOptions(){
        options.replaceChildren();
        if(d.loading)return options.append(hint("正在读取原版账号设置…"));
        if(d.missing&&!d.options)return options.append(hint("重建时可编辑新账号的选项。"));
        if(!d.options){
          options.append(wrap("sp-warning",e("span","未读取到原版账号选项"+(d.loadError?"："+d.loadError:"")+"。保存时不改动这些选项。"),button("重试",loadSettings)));
          return;
        }
        const o=d.options;
        const pick=(label,values,key,fallback="")=>{
          const box=select(values,o[key]||fallback);box.addEventListener("change",()=>{o[key]=box.value;if(!o[key])delete o[key];});return field(label,box);
        };
        const rate=input(o.rate??1,"1","number");rate.min=0;rate.disabled=!!o.rate_sync;
        rate.addEventListener("input",()=>o.rate=rate.valueAsNumber);
        const v=d.view, declared=Number.isFinite(v?.declared)?"上游声明 "+factor(v.declared)+(v.probe_at?" · "+new Date(v.probe_at).toLocaleString("zh-CN",{hour12:false,month:"2-digit",day:"2-digit",hour:"2-digit",minute:"2-digit"}):""):o.billing_probe?"已开启，等待原版探测":"未探测上游声明倍率";
        const sync=check("同步上游声明倍率",o.rate_sync,on=>{o.rate_sync=on;renderOptions();});
        sync.querySelector("input").disabled=!o.billing_probe;
        options.append(
          wrap("sp-form",pick("WS 模式",[["off","关闭"],["ctx_pool","上下文池"],["passthrough","透传"],["http_bridge","HTTP 桥接"]],"ws_mode","off"),
            pick("Responses API 支持",[["","自动"],["force_responses","强制 Responses"],["force_chat_completions","强制 Chat Completions"]],"responses_mode"),
            pick("Codex 图片桥接策略",[["","跟随渠道"],["enabled","启用 Hosted 桥接"],["disabled","不注入 Hosted 工具"],["strip","移除客户端图片工具"]],"image_tool")),
          wrap("sp-form sp-duo",wrap("",check("池模式",o.pool_mode,on=>o.pool_mode=on),hint("上游为账号池时启用，错误不标记本地账号状态")),
            wrap("",check("生图结果 URL 转 base64",o.image_b64,on=>o.image_b64=on),hint("上游返回图片链接时转为 b64_json"))),
          e("b","倍率"),
          wrap("sp-form sp-rate",check("自动探测上游声明倍率",o.billing_probe,on=>{o.billing_probe=on;if(!on)o.rate_sync=false;renderOptions();}),sync,field("账号倍率",rate)),
          hint(declared+(o.rate_sync?" · 账号倍率由原版按上游声明自动更新":" · 账号倍率用于原版计费")));
      }
      policy.addEventListener("change",()=>{d.policy_id=policy.value;update();});
      fields.append(wrap("sp-form sp-duo",field("通道名称",channel),field(saved?.account_id?"已绑定本地账号":"接管已有账号",account)),binding,accountHint,addressRow,paste,
        wrap("sp-form sp-duo",field("并发上限",limit),field("检测策略",policy)),cost,plan,
        e("b","本地分组 · 多选"),groupBox,prunedNote,models.box,e("b","账号选项 · 与原版编辑账号一致"),options);
      choices();loadSettings();
      return box;
    }
    name.addEventListener("input",refreshCost);
    dialog.addEventListener("close",()=>{for(const secret of secrets.values())secret.value="";secrets.clear();},{once:true});
    function askRemoval(rows){
      return new Promise(resolve=>{
        const panel=pop("解除通道绑定","已不存在的账号仅解除绑定。其余账号将停止调度，删除账号无法撤销，上游 Key 保留。","sp-detail");
        const actions=new Map();
        for(const c of rows){
          const a=accountOf(c.account_id);
          const missing=drafts.get(c.key_id)?.missing;
          const choice=missing?select([["unlink","账号已不存在，仅解除绑定"]],"unlink"):select([["stop","保留账号并停止调度"],["delete","删除账号"]],"stop");
          choice.disabled=!!missing;
          actions.set(c.key_id,choice);
          panel.body.append(wrap("sp-section",e("b",c.name+" · "+(a?.name||"原版账号")+" #"+c.account_id),hint("本地分组 · "+(a?.group_ids||c.groups||[]).map(groupName).join("、")),field("解绑方式",choice)));
        }
        panel.foot.append(wrap("",button("取消",()=>panel.dialog.close()),button("确认解绑",()=>{
          resolve(new Map([...actions].map(([id,el])=>[id,el.value])));panel.dialog.close();
        },"primary")));
        panel.dialog.addEventListener("close",()=>resolve(null));panel.dialog.showModal();
      });
    }
    async function submit(removing){
      if(!hasAdmin&&!admin.value.trim())throw Error("请先填写本地管理员 Key。");
      await Promise.all([...drafts.values()].filter(d=>d.loading).map(d=>d.loadPromise));
      const draft={id:auth.id,session:auth.session,origin:auth.origin,name:name.value.trim(),interval:Number(interval.value),paused,...(archived?{archived:true}:{}),
        up_rate:Number(upRate.value),local_rate:Number(localRate.value),error_limit:errorLimit.valueAsNumber,recover:recoverRounds.valueAsNumber,channels:[]};
      if(cacheFloor.value)draft.cache_floor=cacheFloor.valueAsNumber;
      const used=new Set();
      if(!removing){
        if(!draft.name||draft.name.length>60)throw Error("请填写 1–60 字的供应商名称。");
        if(!Number.isInteger(draft.interval)||draft.interval<5||draft.interval>1440)throw Error("同步间隔须为 5–1440 分钟的整数。");
        if(!(draft.error_limit>=1&&draft.error_limit<=100)||cacheFloor.value&&!(draft.cache_floor>=0&&draft.cache_floor<=100)||!Number.isInteger(draft.recover)||draft.recover<1||draft.recover>20)throw Error("请核对熔断设置：报错率 1–100%，缓存率 0–100% 或留空，恢复轮数 1–20。");
        for(const el of [localRate,upRate])if(el.validity.badInput||el.value&&!(el.valueAsNumber>0))throw Error("充值倍率须大于 0，或留空自动读取。");
        for(const d of drafts.values()){
          if(!d.selected)continue;
          if(d.missing){
            editor.querySelector('[data-key="'+d.key_id+'"] .sp-binding')?.scrollIntoView?.({block:"center"});
            throw Error(d.name+" 的本地账号 #"+d.account_id+" 已不存在，请点「解绑并重建」或取消勾选通道。");
          }
          const k=options.find(v=>v.key_id===d.key_id);
          if(!d.name||!d.group_id||k?.group_id!==d.group_id||k?.status==="missing"){
            const cardEl=editor.querySelector('[data-key="'+d.key_id+'"]');
            const bodyEl=cardEl?.querySelector(".sp-channel-body");
            if(bodyEl)bodyEl.hidden=false;
            cardEl?.querySelector(".sp-group-drift")?.scrollIntoView?.({block:"center"});
            throw Error(d.name+" 请先点击通道顶部「确认新分组」或解除失效通道。");
          }
          if(!d.groups.length)throw Error(d.name+" 未选本地分组，请至少勾选一个可用分组。");
          if(d.account_id&&used.has(d.account_id))throw Error("本地账号 #"+d.account_id+" 被重复绑定。");
          used.add(d.account_id);
          if(!Number.isInteger(d.limit)||d.limit<1||d.limit>10000)throw Error(d.name+" 并发上限须为 1–10000。");
          const choice=channelPolicy(cfg,d);
          if(d.policy_id&&d.policy_id!=="off"&&!choice.policy)throw Error(d.name+" 检测策略已删除，请重新选择。");
          const mapping={};
          if(d.mode==="mapping")for(const [from,to] of d.rows){
            if(!from&&!to)continue;
            if(!from||!to)throw Error(d.name+" 的模型映射请同时填写请求模型和实际模型。");
            if(Object.hasOwn(mapping,from))throw Error(d.name+" 的请求模型 "+from+" 重复。");
            if(/\s/.test(from+to)||/\*./.test(from)||from==="*"||to.includes("*"))throw Error(d.name+" 的模型 ID 无效，* 只能放在请求模型末尾。");
            mapping[from]=to;
          }
          const models=d.mode==="mapping"?[]:d.models;
          const match=(p,m)=>p.endsWith("*")?m.startsWith(p.slice(0,-1)):p===m;
          const accepts=m=>d.mode==="mapping"?!Object.keys(mapping).length||Object.keys(mapping).some(p=>match(p,m)):!models.length||models.some(p=>match(p,m));
          const outside=choice.models?.filter(m=>!accepts(m));
          if(outside?.length)throw Error(d.name+" 的检测模型 "+outside.join("、")+" 不在模型设置内，请核对。");
          const o=d.options;
          if(o&&!o.rate_sync&&!(Number.isFinite(o.rate)&&o.rate>=0&&o.rate<=1000))throw Error(d.name+" 的账号倍率须为 0–1000。");
          if(!d.account_id&&k?.needs_key&&!secrets.get(d.key_id)?.value.trim())throw Error(d.name+" 请粘贴通道密钥。");
          const {name,key_id,group_id,account_id,groups,limit,policy_id}=d;
          const ch={name,key_id,group_id,account_id,groups,models,limit,policy_id};
          let base;
          try{base=apiBase(d.address);}catch(err){throw Error(d.name+" · "+err.message);}
          if(base!==auth.origin)ch.base_url=base;
          if(Object.keys(mapping).length)ch.mapping=mapping;
          if(o)ch.options={...o};
          draft.channels.push(ch);
        }
        if(draft.channels.length>100)throw Error("最多支持 100 个通道。");
        if(!draft.channels.length)throw Error("请至少勾选一个通道，全部解除请用「移除供应商」。");
        if(!await confirmEndpoints(draft.channels))return;
      }
      const removed=(previous?.channels||[]).filter(c=>c.account_id&&!draft.channels.some(d=>d.key_id===c.key_id));
      const actions=removed.length?await askRemoval(removed):new Map();
      if(!actions)return;
      if(removing&&!removed.length&&!window.confirm("移除供应商「"+previous.name+"」及所有监控记录关联？"))return;
      const messages=[];
      const commit=async()=>{
        let failed=false;
        const change=async(ch,action)=>{
          const d=drafts.get(ch.key_id), detach=!!action, type=detach?"suppliers.detach":"suppliers.apply";
          const fingerprint=()=>JSON.stringify([ch,draft.name,draft.session,action]);
          const before=known(ch.key_id);
          // Breaker and rate settings only live in the plugin configuration;
          // account settings are compared with what was read from the account.
          const same=key=>!!before&&JSON.stringify(before[key]??(key==="models"?[]:""))===JSON.stringify(ch[key]??(key==="models"?[]:""));
          const settled=d.base?d.base===settingsKey({models:ch.models,mapping:ch.mapping,options:ch.options}):same("models")&&same("mapping")&&!ch.options;
          const target=ch.base_url||draft.origin;
          const original=before?.base_url||draft.origin;
          const addressMatches=(!d.view?.base_url||d.view.base_url===target)&&
            (same("base_url")||!d.addressEdited&&target===original+"/v1");
          if(!detach && before && !before.legacy && before.account_id && !(d.prunedGroups?.length) && previous.name===draft.name && previous.session===draft.session && addressMatches && ["name","group_id","account_id","groups","limit","policy_id"].every(same) && settled)return;
          if(done.get(ch.key_id)===fingerprint()){messages.push(ch.name+" · 已处理 #"+ch.account_id);return;}
          save.textContent="正在保存…";
          try{
            const result=await ctx.bridge.request(type,{supplier:{...draft,channels:[ch]},admin_key:admin.value.trim(),action:action||"",secret:!detach&&!ch.account_id?secrets.get(ch.key_id)?.value.trim()||"":"",
              ...(!detach&&d.replace?{replace_account_id:d.replace}:{}),
              ...(!detach&&d.view?.base_url?{expected_base_url:d.view.base_url}:{})});
            if(result.account_id&&!detach){
              ch.account_id=d.account_id=result.account_id;d.loaded=true;
              secrets.get(ch.key_id).value="";
              d.written=true;d.refreshBinding();
              if(d.replace||!before?.account_id)editor.querySelector('[data-key="'+ch.key_id+'"] input[type="checkbox"]').disabled=true;
            }
            if(result.error||!result.account_id)throw Error((result.action||"")+(result.error||"原版未确认账号"));
            if(!detach){d.view={...d.view,base_url:target};d.refreshBinding();}
            done.set(ch.key_id,fingerprint());
            messages.push(ch.name+" · "+result.action+" #"+result.account_id);
          }catch(err){failed=true;messages.push(ch.name+" · 失败 · "+err.message);}
          fail(messages.join("\n"));
        };
        for(const ch of draft.channels)await change(ch);
        if(!failed)for(const ch of removed)await change(ch,actions.get(ch.key_id));
        if(failed)throw Error("配置尚未提交。已完成的原版操作会保留，请修正后重试。");
      };
      try{await ctx.save(previous,removing?null:draft,admin.value.trim(),commit);dialog.close();}
      catch(err){throw Error([...messages,err.message].join("\n"));}
      finally{save.textContent="保存并完成";}
    }
    const kindBar=!previous?(()=>{
      const subBtn=button("登录 sub2api 站点",()=>{});
      const soloBtn=button("独立 API / 自营号池（免登录）",()=>{dialog.close();openStandalone(ctx,null,()=>open(ctx,null));});
      subBtn.setAttribute("aria-pressed","true");
      soloBtn.setAttribute("aria-pressed","false");
      const bar=wrap("model-mode sp-kind-switch",subBtn,soloBtn);
      bar.setAttribute("role","group");bar.setAttribute("aria-label","供应商接入类型");
      return bar;
    })():null;
    const cancelled=button("取消",()=>dialog.close());
    const save=button("保存并完成",()=>run(()=>submit(false)),"primary");
    const remove=button("移除供应商",()=>run(()=>submit(true)),"sp-remove");
    const security=hint("请核对网站地址。会话加密保存，可自动续期。");
    const effects=hint("取消会丢弃本次草稿。保存会逐条写入原版账号，已完成的操作无法通过取消撤回。");
    foot.append(security,remove,wrap("",cancelled,connect,save));
    body.append(...(kindBar?[kindBar]:[]),title,login,config,channels,effects);
    if(previous){connected();updateKeys(verified?.keys||previous.channels);}else showLogin();
    dialog.showModal();
    if(ctx.focusKey)editor.querySelector('[data-key="'+ctx.focusKey+'"]')?.scrollIntoView?.({block:'start'});
  }
  function siteKey(ctx,previous) {
    const {bridge,getConfig,apply,cells,paint}=ctx;
    const {dialog,body,foot,fail,busy}=pop(previous?"本站 Key 设置":"添加本站 Key","只使用本站 API Key，按 Key 当前绑定的通道路由。测试可能消耗额度。","sp-detail sp-site-editor");
    const name=input(previous?.name,"例如：标准通道"), key=input("",previous?"留空保留原 Key，填写新 Key 后单独记录历史":"填写本站用户 API Key","password");
    const policy=e("select"), note=hint(""),config=getConfig();
    name.maxLength=50;key.maxLength=1024;
    policy.append(new Option("仅手动检测","off"),...(config.policies||[]).map(p=>new Option(p.name+(p.scheduled?" · 定时":" · 手动"),p.id)));
    policy.value=previous?.policy_id||"off";
    function explain(){
      const p=window.monitorModel.policy(config,policy.value==="off"?config.default_policy_id:policy.value);
      const models=new Set(window.monitorModel.policyQuestions(config,p,p?.question_ids||[]).filter(q=>q.enabled).map(q=>q.model||"未设置模型"));
      note.textContent=(policy.value==="off"?"手动默认使用「"+(p?.name||"默认策略")+"」":p?.scheduled?"每 "+p.interval_minutes+" 分钟定时检测":"策略未开启定时")+" · "+([...models].join("、")||p?.model||"未设置模型");
    }
    policy.addEventListener("change",explain);explain();
    body.append(field("通道名称",name),field("本站 API Key",key),field("检测策略",policy),note);
    let pending=false;
    dialog.addEventListener("cancel",ev=>{if(pending)ev.preventDefault();});
    dialog.addEventListener("close",()=>{key.value="";});
    async function save(remove){
      if(pending)return;
      if(!remove&&(!name.value.trim()||(!previous&&!key.value.trim())))return fail("请填写通道名称和本站 API Key。");
      if(!remove&&key.value.trim()&&name.value.includes(key.value.trim()))return fail("请勿将 API Key 填入通道名称。");
      pending=true;busy(true);fail("");
      const action=remove?confirm:submit;
      const text=action.textContent;action.textContent=key.value.trim()&&!remove?"正在校验…":"正在保存…";
      try{
        const token=!remove&&key.value.trim()?await bridge.request("suppliers.site-key",{key:key.value.trim()}):previous;
        const fresh=(await bridge.request("config.load")).config;
        const channels=[...(fresh.site_channels||[])];
        const i=channels.findIndex(ch=>ch.id===previous?.id);
        if(previous&&(i<0||["name","sealed","policy_id"].some(k=>channels[i][k]!==previous[k])))throw Error("此通道已在其他页面修改，请刷新后重试。");
        if(remove)channels.splice(i,1);
        else {
          if(channels.some((ch,k)=>k!==i&&ch.id===token.id))throw Error("此 Key 已添加，请编辑原通道。");
          if(channels.some((ch,k)=>k!==i&&ch.name===name.value.trim()))throw Error("通道名称重复，请换一个名称。");
          channels[i<0?channels.length:i]={id:token.id,name:name.value.trim(),sealed:token.sealed,policy_id:policy.value};
        }
        const next=fresh.policies?fresh:window.monitorModel.toPolicies(fresh,ctx.ownAccounts?.()||[]);
        next.site_channels=channels;
        action.textContent="正在保存…";
        const saved=(await bridge.request("config.save",{config:next})).config;
        const row=saved.site_channels?.find(ch=>ch.id===token.id);
        if(remove?!!row:!row||row.sealed!==token.sealed||row.name!==name.value.trim()||row.policy_id!==policy.value)throw Error("未确认保存结果，请刷新核对。");
        apply(saved);dialog.close();paint();cells.refresh?.();
      }catch(error){fail(error.message||"保存失败，请重试。");}
      finally{action.textContent=text;busy(false);pending=false;}
    }
    const cancel=button("取消",()=>dialog.close()), submit=button("保存并完成",()=>save(false),"primary");
    const confirm=button("确认移除",()=>save(true),"danger-text");
    const actions=wrap("sp-line",cancel,submit);
    if(previous){
      const remove=button("移除通道",()=>{
        const question=wrap("sp-warning",e("b","确认移除「"+previous.name+"」？"),hint("该通道将停止后续检测并从列表移除。原版 Key 和账号保持不变。"));
        body.hidden=true;body.after(question);remove.hidden=true;fail("");
        actions.replaceChildren(button("取消",()=>{question.remove();remove.hidden=body.hidden=false;actions.replaceChildren(cancel,submit);fail("");}),confirm);
      },"sp-remove");
      foot.append(remove);
    }
    foot.append(actions);dialog.showModal();
  }
  window.monitorSupplierEditor={open,siteKey};
})();
