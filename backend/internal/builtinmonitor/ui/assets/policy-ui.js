"use strict";
// Policy editors only mutate the owning dialog's draft; one footer commits it.
window.monitorPolicies = {
 create({model,bridge,getAccounts,groupName = id => `通道 #${id}`,onChange}) {
  const el=(tag,text,cls)=>{const e=document.createElement(tag);if(text!==undefined)e.textContent=text;if(cls)e.className=cls;return e;};
  const btn=(text,fn,cls)=>{const b=el('button',text,cls);b.type='button';b.addEventListener('click',fn);return b;};
  const field=(label,value,type='text')=>{const l=el('label',label),i=el('input');i.type=type;i.value=value;i.setAttribute('aria-label',label);l.append(i);return {l,i};};
  function options(select,c,selected,{follow=false,off=false}={}) {
   select.replaceChildren();if(follow)select.append(new Option('跟随通道',''));if(off)select.append(new Option('不分配策略','off'));
   for(const p of c.policies)select.append(new Option(p.name,p.id));select.value=selected;
  }
  function validate(c) {
   if(!c.policies.length || !model.policy(c,c.default_policy_id))throw Error('请保留一个默认策略。');
   for(const p of c.policies) {
    if(!p.name.trim())throw Error('请填写策略名称。');
    if(!Number.isInteger(p.interval_minutes)||p.interval_minutes<1||p.interval_minutes>10080)throw Error(p.name+'：间隔须为 1–10080 分钟。');
    const jitter = p.jitter_minutes ?? 0;
    if(!Number.isInteger(jitter) || jitter < 0 || jitter >= p.interval_minutes) throw Error(p.name+'：随机抖动须为非负整数且小于检测间隔。');
    if(!Number.isInteger(p.timeout_seconds)||p.timeout_seconds<10||p.timeout_seconds>600)throw Error(p.name+'：超时须为 10–600 秒。');
    if(p.question_ids.length>8 || new Set(p.question_ids).size!==p.question_ids.length || model.questions(c,p.question_ids).length!==p.question_ids.length)throw Error(p.name+'：请选择最多 8 道有效题目。');
    if(p.auto_question_ids.some(id=>!p.question_ids.includes(id)))throw Error(p.name+'：自动题目必须先选入策略。');
   }
   const on=new Set();if(c.all_accounts && model.policy(c,c.default_policy_id)?.scheduled)on.add(c.default_policy_id);
   for(const b of Object.values(c.group_policies||{}))if(b.policy_id!=='off' && (b.schedule==='on'||b.schedule!=='off' && model.policy(c,b.policy_id)?.scheduled))on.add(b.policy_id);
   for(const id of Object.values(c.account_policies||{}))if(model.policy(c,id)?.scheduled)on.add(id);
   for(const id of Object.values(c.status_policies||{}))if(model.policy(c,id)?.scheduled)on.add(id);
   for(const ch of c.site_channels||[])if(model.policy(c,ch.policy_id)?.scheduled)on.add(ch.policy_id);
   for(const id of on) {const p=model.policy(c,id);const ts=model.policyQuestions(c,p,p.auto_question_ids).filter(t=>t.enabled);if(!ts.length)throw Error(p.name+'：开启定时需选择至少一道自动题目。');if(ts.some(t=>!t.model.trim()))throw Error(p.name+'：请填写模型后开启定时。');}
   for(const b of Object.values(c.group_policies||{}))if(b.policy_id!=='off' && !model.policy(c,b.policy_id))throw Error('通道引用的策略已删除。');
   for(const id of Object.values(c.account_policies||{}))if(id!=='off' && !model.policy(c,id))throw Error('账号引用的策略已删除。');
   for(const id of Object.values(c.status_policies||{}))if(id!=='off' && !model.policy(c,id))throw Error('账号状态引用的策略已删除。');
  }
  function deletionControls(c, policy, afterDelete) {
   const section = el('div');
   const remove = btn('删除策略', preview, 'text-button danger-text');
   section.append(remove);
   function preview() {
    const accounts = getAccounts();
    const names = new Map(accounts.map(a => [String(a.id), a.name]));
    const accountLabel = id => names.get(String(id)) ? `${names.get(String(id))} · #${id}` : `账号 #${id}`;
    const groups = Object.entries(c.group_policies || {}).filter(([, binding]) => binding.policy_id === policy.id);
    const direct = Object.entries(c.account_policies || {}).filter(([, id]) => id === policy.id);
    const statuses = Object.entries(c.status_policies || {}).filter(([, id]) => id === policy.id);
    const inherited = accounts.filter(a => {
     const choice = model.policyChoice(c, a.id, model.owners(a));
     return choice.selected && choice.kind !== 'account' && choice.policy?.id === policy.id;
    });
    const isDefault = c.default_policy_id === policy.id;
    const replacement = c.policies.find(p => p.id !== policy.id);
    const channels=(c.suppliers||[]).flatMap(p=>p.channels.filter(ch=>ch.policy_id===policy.id).map(ch=>({ch,label:p.name+' / '+ch.name})));
    for(const ch of c.site_channels||[])if(ch.policy_id===policy.id)channels.push({ch,label:'本站 Key / '+ch.name});
    const bound = channels.length || groups.length || direct.length || statuses.length || (isDefault && c.all_accounts);
    const panel = el('div', undefined, 'policy-delete-panel');
    panel.setAttribute('role', 'group');
    panel.setAttribute('aria-label', '删除策略确认');
    panel.append(el('strong', `删除「${policy.name}」`));
    if (isDefault && c.all_accounts) panel.append(el('p', '已绑定为全局默认策略。'));
    function list(title, items) {
     if (!items.length) return;
     const details = el('details');
     details.open = items.length <= 5;
     const itemsList = el('ul');
     for (const text of items) itemsList.append(el('li', text));
     details.append(el('summary', `${title}（${items.length}）`), itemsList);
     panel.append(details);
    }
    list('直接绑定的通道', groups.map(([id]) => {
     const name = groupName(Number(id));
     return name.endsWith(`#${id}`) ? name : `${name} · #${id}`;
    }));
    list('直接绑定的账号状态', statuses.map(([code]) => ({0:'正常', 1:'微降智', 2:'降智'})[code]));
    list('供应商通道',channels.map(v=>v.label));
    list('直接绑定的账号', direct.map(([id]) => accountLabel(id)));
    list('继承此策略的可见账号', inherited.map(a => accountLabel(a.id)));
    if (!bound) panel.append(el('p', '没有通道、账号状态或账号绑定此策略。'));
    if (!replacement) panel.append(el('p', '这是最后一个策略。请先新增一个策略，供手动测试使用。'));
    else {
     if (bound) panel.append(el('p', '解绑后，以上绑定位置将设为未分配，仍可手动检测。'));
     if (isDefault) panel.append(el('p', `未分配账号的手动测试将使用「${replacement.name}」的默认模型。`));
    }
    const actions = el('div', undefined, 'profile-add');
    const cancel = btn('取消', () => { section.replaceChildren(remove); remove.focus(); });
    actions.append(cancel);
    if (replacement) actions.append(btn(bound ? '解绑并删除' : '确认删除', () => {
     for (const {ch} of channels) ch.policy_id='off';
     if (isDefault) { c.all_accounts = false; c.default_policy_id = replacement.id; }
     for (const [, binding] of groups) { binding.policy_id = 'off'; binding.schedule = 'inherit'; }
     for (const [id] of direct) c.account_policies[id] = 'off';
     for (const [code] of statuses) c.status_policies[code] = 'off';
     c.policies = c.policies.filter(p => p.id !== policy.id);
     afterDelete();
    }, 'danger-text'));
    panel.append(actions);
    section.replaceChildren(panel);
    cancel.focus();
   }
   return section;
  }
  function render(container,c,openID) {
   container.replaceChildren();
   for(const p of c.policies) {
    const card=el('details',undefined,'profile-card policy-card');card.open=p.id===openID;
    const summary=el('summary');const update=()=>{summary.textContent=`${p.name||'未命名策略'} · ${p.scheduled?p.auto_question_ids.length+' 题 · 每 '+p.interval_minutes+' 分钟':'未开定时'}`;onChange();};
    const body=el('div',undefined,'test-card-body'), grid=el('div',undefined,'form-grid');
    const name=field('策略名称',p.name),modelField=field('策略模型',p.model);modelField.i.placeholder='输入或获取模型 ID';modelField.i.maxLength=128;
    const modelPicker=el('select');modelPicker.hidden=true;modelPicker.setAttribute('aria-label','策略可用模型（完整列表）');modelPicker.addEventListener('change',()=>{if(modelPicker.value){p.model=modelPicker.value;modelField.i.value=p.model;update();}});
    name.i.maxLength=60;grid.append(name.l,modelField.l);modelField.l.append(modelPicker);body.append(grid);
    for(const [f,k] of [[name,'name'],[modelField,'model']])f.i.addEventListener('input',()=>{p[k]=f.i.value;update();});
    if(bridge.accounts) {const row=el('div',undefined,'profile-add'),source=el('select'),hint=el('span','','field-hint');source.setAttribute('aria-label','模型来源账号');for(const a of getAccounts())source.append(new Option(a.name,String(a.id)));const load=btn('获取模型列表',async()=>{load.disabled=true;try{const r=await bridge.request('account.models',{account_id:Number(source.value)});modelPicker.replaceChildren(new Option('选择可用模型（全部）',''),...r.models.map(m=>new Option(m.id,m.id)));modelPicker.hidden=!r.models.length;modelPicker.value='';hint.textContent='已获取 '+r.models.length+' 个模型';}catch(e){hint.textContent=e.message;}finally{load.disabled=false;}});load.disabled=!source.options.length;row.append(source,load,hint);body.append(row);}
    const schedule=el('label',undefined,'check policy-schedule'),toggle=el('input');toggle.type='checkbox';toggle.checked=p.scheduled;toggle.setAttribute('role','switch');toggle.setAttribute('aria-label','策略定时检测');schedule.append(toggle,el('strong','定时检测'));
    const timing = el('div',undefined,'policy-timing');
    const interval = field('检测间隔（分钟）',p.interval_minutes,'number');
    interval.i.min=1; interval.i.max=10080;
    const jitter = field('随机抖动（±分钟）',p.jitter_minutes ?? 0,'number');
    jitter.i.min=0;
    const range = el('p','','field-hint');
    const automatic = el('div');
    function updateTiming() {
      automatic.hidden = !p.scheduled;
      jitter.i.max = p.interval_minutes - 1;
      const spread = p.jitter_minutes || 0;
      range.textContent = spread > 0 && spread < p.interval_minutes
        ? `每轮间隔随机取 ${p.interval_minutes-spread}–${p.interval_minutes+spread} 分钟。`
        : '抖动设为 0 时按固定间隔运行。';
      range.textContent += " 各账号自动错峰，账号较多时会缩短间隔。";
      update();
    }
    toggle.addEventListener('change',()=>{p.scheduled=toggle.checked;updateTiming();});
    interval.i.addEventListener('input',()=>{p.interval_minutes=Number(interval.i.value);updateTiming();});
    jitter.i.addEventListener('input',()=>{p.jitter_minutes=Number(jitter.i.value);updateTiming();});
    timing.append(interval.l,jitter.l);
    const heading=el('div',undefined,'section-heading');heading.append(el('h3','定时检测题目'));
    const list=el('div',undefined,'policy-questions'),error=el('p','','danger-text');
    for(const q of c.question_bank) {
      const label=el('label',undefined,'check policy-question'),check=el('input');
      check.type='checkbox';check.checked=p.auto_question_ids.includes(q.id);check.disabled=!q.enabled && !check.checked;
      check.setAttribute('aria-label','定时检测：'+q.name);
      check.addEventListener('change',()=>{
        error.textContent='';
        if(check.checked && p.auto_question_ids.length>=8){check.checked=false;error.textContent='每个策略最多定时检测 8 道题。';return;}
        p.auto_question_ids=p.auto_question_ids.filter(id=>id!==q.id);
        if(check.checked)p.auto_question_ids.push(q.id);
        p.question_ids=[...p.auto_question_ids];
        update();
      });
      label.append(check,el('span',q.name+(!q.enabled?'（停用）':'')));list.append(label);
    }
    automatic.append(timing,range,heading,list);body.append(schedule,automatic,error);updateTiming();
    const advanced=el('details',undefined,'advanced');advanced.append(el('summary','更多设置'));const lower=el('div',undefined,'form-grid'),timeout=field('每题超时（秒）',p.timeout_seconds,'number');timeout.i.min=10;timeout.i.max=600;timeout.i.addEventListener('input',()=>{p.timeout_seconds=Number(timeout.i.value);update();});const reasonLabel=el('label','推理强度'),reason=el('select');reason.setAttribute('aria-label','策略推理强度');for(const v of ['low','medium','high','xhigh'])reason.append(new Option(v,v));reason.value=p.reasoning;reason.addEventListener('change',()=>{p.reasoning=reason.value;update();});reasonLabel.append(reason);lower.append(timeout.l,reasonLabel);advanced.append(lower);body.append(advanced);
    body.append(deletionControls(c, p, () => { render(container, c); onChange(); }));
    card.append(summary, body); container.append(card); update();
   }
   container.append(btn('新增策略',()=>{const id='policy_'+crypto.getRandomValues(new Uint32Array(2)).join('_');c.policies.push({id,name:'新策略',model:'',reasoning:'medium',scheduled:false,interval_minutes:60,timeout_seconds:120,question_ids:[],auto_question_ids:[]});render(container,c,id);onChange();},'primary'));
  }
  return {options,render,validate};
 }
};
