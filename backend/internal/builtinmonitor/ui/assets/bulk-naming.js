"use strict";
// Preview uses the full filtered directory, independently of table pagination.
window.setupBulkNaming = function ({bridge, scope, rules, saveRule, onRenamed, onFinish}) {
  const $ = id => document.getElementById(id);
  const dialog = $("bulk-dialog"), list = $("bulk-list"), apply = $("bulk-apply"), status = $("bulk-status");
  const naming = window.monitorNaming;
  let session;
  $("bulk-open").hidden = !bridge.accounts;
  $("query-names").hidden = !bridge.accounts;
  function selected() { return session.rows.filter(row => row.check?.checked && !row.check.disabled); }
  function count() {
    const n = selected().length;
    apply.textContent = `保存规则并应用到 ${n} 个账号`;
    apply.disabled = !n;
    status.textContent = n ? `已选 ${n} 个账号` : "没有待修改的账号";
  }
  function render() {
    const {rule, rows} = session;
    const fragment = document.createDocumentFragment();
    let mismatches = 0, unresolved = 0;
    for (const row of rows) {
      const line = document.createElement("label"), check = document.createElement("input");
      const text = document.createElement("span"), old = document.createElement("small"), next = document.createElement("strong");
      line.className = "bulk-row"; check.type = "checkbox"; row.check = check; row.note = next;
      old.textContent = `#${row.id}　${row.name}`;
      try {
        if (!row.info) throw Error("官方目录未返回此账号");
        const level = naming.channelOf({...session.config, naming:rule}, {id:row.id, group_ids:row.info.group_ids, channel:row.channel});
        row.target = naming.generate(rule,level,row.info,row.name);
        check.checked = row.target !== row.name;
        if (check.checked) mismatches++;
        else if (session.onlyProblems) { check.disabled = true; continue; }
        next.textContent = check.checked ? row.target : "名称已符合规则";
      } catch (error) { unresolved++; next.textContent = error.message; }
      check.disabled = !check.checked; check.addEventListener("change",count);
      text.append(old,next);line.append(check,text);fragment.append(line);
    }
    list.replaceChildren(fragment);
    $("bulk-scope").textContent = `当前筛选 ${rows.length} 个账号 · 名称不匹配 ${mismatches} 个 · 无法判定 ${unresolved} 个`;
    count();
  }
  async function open(onlyProblems) {
    const {rule, prior, config} = rules();
    try { naming.validate(rule); } catch (error) { $("settings-error").textContent=error.message;$("settings-error").hidden=false;return; }
    const accounts = scope();
    const panel = {rule,prior,config,onlyProblems,rows:[],running:false}; session=panel;
    $("bulk-title").textContent = onlyProblems ? "查询不匹配" : "批量改名";
    $("bulk-scope").textContent=`当前筛选范围共 ${accounts.length} 个账号（含所有分页）`;
    apply.disabled=true;apply.textContent="保存规则并应用";status.textContent="正在读取账号…";
    list.replaceChildren();dialog.showModal();
    try {
      const info=await bridge.request("account.directory",{account_ids:accounts.map(a=>a.id)});
      if(session!==panel)return;
      panel.rows=accounts.map(a=>({id:a.id,name:info[a.id]?.name ?? a.name,info:info[a.id],channel:a.channel}));
      render();
    } catch (error) { if(session===panel)status.textContent="读取失败："+error.message; }
  }
  async function commit() {
    if(!session || session.running || apply.disabled)return;
    const panel=session, rows=selected();panel.running=true;
    apply.disabled=true;list.inert=true;$("bulk-close").disabled=true;
    let done=0, failed=0, attempted=0;
    try {
      await saveRule(panel.rule,panel.prior);
      for(const row of rows) {
        if(session!==panel)break;
        status.textContent=`正在修改 ${attempted+1} / ${rows.length}`;
        attempted++;
        try {
          const response=await bridge.request("account.update",{account_id:row.id,original:{name:row.name},changes:{name:row.target},naming:{plan:row.info.plan,email:row.info.email,group_ids:row.info.group_ids}});
          row.note.textContent="已修改 · "+response.account.name;done++;onRenamed(response.account);
        } catch(error) {
          failed++;row.note.textContent="失败 · "+error.message;
          if(error.status===401 || error.status===403 || error.marker || error.cancelled)break;
        }
      }
      status.textContent=`已修改 ${done} 个，失败 ${failed} 个`+(attempted<rows.length?`，未执行 ${rows.length-attempted} 个`:"");
      apply.textContent="完成";panel.finished=true;apply.disabled=false;
      onFinish();
    } catch(error) {status.textContent=error.message;apply.disabled=false;}
    finally {panel.running=false;$("bulk-close").disabled=false;list.inert=!!panel.finished;}
  }
  function close() { if(session?.running)return;session=null;dialog.close();list.inert=false; }
  $("bulk-open").addEventListener("click", () => open(false));
  $("query-names").addEventListener("click", () => open(true));
  apply.addEventListener("click",()=>session?.finished?close():commit());
  $("bulk-close").addEventListener("click",close);
  dialog.addEventListener("cancel",e=>{e.preventDefault();close();});
  addEventListener("monitor.auth-lost",()=>{session=null;});addEventListener("pagehide",()=>{session=null;});
};
