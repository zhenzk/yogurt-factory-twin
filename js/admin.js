// 点位绑定后台：单行保存/取消、行状态、批量启停/改数据源、备份恢复。
// 优先后端 SQLite API，失败回退 localStorage 并明示。无框架，Ant Design 风格。
(function(){
  const FIELDS=['workshop','deviceId','modelNode','pointId','name','unit','min','max','sourceType','topic','field','alias','iotdbPath','behavior'];
  const REQUIRED={workshop:'车间',deviceId:'设备ID',modelNode:'模型节点',pointId:'点位ID',name:'名称'};
  let rows=[], backend=true, page=1, pageSize=20, keySeq=0;
  const selected=new Set();
  const $=id=>document.getElementById(id);
  const tbody=$('tbody'), msg=$('msg');
  const esc=s=>String(s??'').replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/"/g,'&quot;');
  const snapshot=r=>JSON.stringify(FIELDS.map(f=>r[f]??null).concat([r.enabled?1:0]));
  const isDirty=r=>r._isNew||snapshot(r)!==r._orig;
  const dirtyRows=()=>rows.filter(isDirty);

  function toast(text,type='ok'){
    const el=document.createElement('div'); el.className='toast '+type;
    el.innerHTML='<span class="dot"></span><span></span>'; el.lastChild.textContent=text;
    $('toasts').appendChild(el); setTimeout(()=>el.remove(),3400);
  }
  let modalResolve=null;
  function confirmBox(title,body,danger){
    $('modalTitle').textContent=title; $('modalBody').textContent=body;
    const ok=$('modalOk'); ok.className=danger?'danger-solid':'primary'; ok.textContent=danger?'确认删除':'确定';
    $('mask').classList.add('open');
    return new Promise(res=>{modalResolve=res;});
  }
  $('modalCancel').onclick=()=>{$('mask').classList.remove('open');modalResolve&&modalResolve(false);};
  $('mask').onclick=e=>{if(e.target===$('mask'))$('modalCancel').onclick();};
  $('modalOk').onclick=()=>{$('mask').classList.remove('open');modalResolve&&modalResolve(true);};

  function filtered(){
    const q=$('filter').value.trim().toLowerCase(), src=$('srcFilter').value,
          ws=$('wsFilter').value, st=$('stateFilter').value;
    return rows.filter(r=>{
      if(src&&r.sourceType!==src)return false;
      if(ws&&r.workshop!==ws)return false;
      if(st==='on'&&!r.enabled)return false;
      if(st==='off'&&r.enabled)return false;
      if(st==='dirty'&&!isDirty(r))return false;
      if(q&&!(r.deviceId+r.pointId+r.name+(r.topic||'')+(r.workshop||'')+(r.modelNode||'')).toLowerCase().includes(q))return false;
      return true;
    });
  }
  function validate(r){
    const errs={};
    for(const f in REQUIRED) if(!String(r[f]??'').trim()) errs[f]=REQUIRED[f]+'不能为空';
    if(r.sourceType==='mqtt'&&!String(r.topic||'').trim()) errs.topic='MQTT 必须填 topic';
    if(r.sourceType==='iotdb'&&!String(r.iotdbPath||'').trim()) errs.iotdbPath='IoTDB 必须填路径';
    if(r.min!==null&&r.min!==''&&r.max!==null&&r.max!==''&&Number(r.min)>Number(r.max)) errs.max='上限不能小于下限';
    // 点位ID防重复：新增或改了ID才查，存量历史重复行不误伤
    const origPid=r._isNew?null:JSON.parse(r._orig)[3];
    if(r.pointId&&r.pointId!==origPid&&rows.some(x=>x!==r&&x.pointId===r.pointId))
      errs.pointId='点位ID已存在：'+r.pointId;
    return errs;
  }
  function render(){
    const list=filtered();
    const pages=Math.max(1,Math.ceil(list.length/pageSize));
    if(page>pages)page=pages;
    const pageRows=list.slice((page-1)*pageSize,page*pageSize);
    tbody.innerHTML=pageRows.map(r=>{
      const dirty=isDirty(r), errs=r._showErrs?validate(r):{};
      const cell=f=>{
        const bad=errs[f]?' class="invalid" title="'+esc(errs[f])+'"':' title="'+esc(r[f]??'')+'"';
        if(f==='sourceType')return `<select data-k="${r._key}" data-f="${f}"><option ${r[f]==='mqtt'?'selected':''}>mqtt</option><option ${r[f]==='iotdb'?'selected':''}>iotdb</option></select>`;
        if(f==='behavior')return `<select data-k="${r._key}" data-f="${f}">${['value','status-color','alarm','status'].map(v=>`<option ${r[f]===v?'selected':''}>${v}</option>`).join('')}</select>`;
        return `<input data-k="${r._key}" data-f="${f}"${bad} value="${esc(r[f]??'')}" placeholder="${REQUIRED[f]?'必填':''}">`;
      };
      const tag=r._isNew?'<span class="tag dirty">新增未保存</span>'
        :dirty?'<span class="tag dirty">未保存</span>'
        :r.enabled?'<span class="tag saved">已保存</span>':'<span class="tag off">已禁用</span>';
      return `<tr class="${dirty?'dirty':''} ${r.enabled?'':'disabled-row'}">
        <td><input type="checkbox" class="row-check" data-check="${r._key}" ${selected.has(r._key)?'checked':''} ${r._isNew?'disabled title="新增行保存后可批量操作"':''}></td>
        <td>${tag}</td>
        <td><label class="switch" title="${r.enabled?'已启用，点击禁用':'已禁用，点击启用'}"><input type="checkbox" data-enable="${r._key}" ${r.enabled?'checked':''}><i></i></label></td>
        ${FIELDS.map(f=>`<td class="${f==='min'||f==='max'?'num':''}">${cell(f)}</td>`).join('')}
        <td><div class="ops">
          <button class="link" data-save="${r._key}" ${dirty?'':'disabled'}>保存</button>
          <button class="link" data-cancel="${r._key}" ${dirty?'':'disabled'}>取消</button>
          <button class="link danger" data-del="${r._key}">删除</button>
        </div></td></tr>`;
    }).join('')||'<tr><td colspan="18" style="text-align:center;color:var(--text3);padding:32px">无符合条件的绑定</td></tr>';
    // stats
    const set=(id,v)=>{const e=$(id);if(e)e.textContent=v;};
    set('statTotal',rows.length); set('statShown',list.length);
    set('statDirty',dirtyRows().length); $('statDirty').className='num'+(dirtyRows().length?' warn':'');
    set('statOff',rows.filter(r=>!r.enabled).length);
    set('statMqtt',rows.filter(r=>r.sourceType==='mqtt').length);
    set('statIotdb',rows.filter(r=>r.sourceType==='iotdb').length);
    set('statDevices',new Set(rows.map(r=>r.deviceId)).size);
    const selSaved=rows.filter(r=>selected.has(r._key)&&!r._isNew).length;
    $('selInfo').textContent='已选 '+selSaved+' 条';
    ['batchOn','batchOff','batchSrc','batchSrcBtn'].forEach(id=>$(id).disabled=!selSaved);
    const d=dirtyRows().length;
    $('saveDirty').disabled=!d; $('saveDirty').textContent=d?`保存全部未保存（${d}）`:'保存全部未保存';
    const pageKeys=pageRows.filter(r=>!r._isNew).map(r=>r._key);
    $('checkAll').checked=pageKeys.length>0&&pageKeys.every(k=>selected.has(k));
    renderPager(list.length,pages);
    bindRowEvents();
  }
  function renderPager(total,pages){
    const nums=[]; const from=Math.max(1,Math.min(page-2,pages-4));
    for(let i=from;i<=Math.min(pages,from+4);i++)nums.push(i);
    $('pager').innerHTML=`<span>共 ${total} 条</span>
      <select id="pageSize">${[10,20,50,100].map(n=>`<option ${n===pageSize?'selected':''}>${n}</option>`).join('')}</select><span>条/页</span>
      <button data-page="prev" ${page<=1?'disabled':''}>‹</button>
      ${nums.map(n=>`<button data-page="${n}" class="${n===page?'cur':''}">${n}</button>`).join('')}
      <button data-page="next" ${page>=pages?'disabled':''}>›</button>`;
    $('pageSize').onchange=e=>{pageSize=+e.target.value;page=1;render();};
    $('pager').querySelectorAll('[data-page]').forEach(b=>b.onclick=()=>{
      const v=b.dataset.page; page=v==='prev'?page-1:v==='next'?page+1:+v; render();
    });
  }
  const byKey=k=>rows.find(r=>r._key===+k);
  function bindRowEvents(){
    tbody.querySelectorAll('input[data-f],select[data-f]').forEach(el=>{
      el.onchange=()=>{ const r=byKey(el.dataset.k); let v=el.value;
        if(el.dataset.f==='min'||el.dataset.f==='max')v=v===''?null:Number(v);
        r[el.dataset.f]=v; render(); };
    });
    tbody.querySelectorAll('[data-check]').forEach(el=>el.onchange=()=>{
      el.checked?selected.add(+el.dataset.check):selected.delete(+el.dataset.check); render();});
    tbody.querySelectorAll('[data-enable]').forEach(el=>el.onchange=async()=>{
      const r=byKey(el.dataset.enable); r.enabled=el.checked?1:0;
      if(r._isNew){render();return;}
      await saveRow(r,true); // 开关即存，不用再点保存
    });
    tbody.querySelectorAll('[data-save]').forEach(b=>b.onclick=()=>saveRow(byKey(b.dataset.save)));
    tbody.querySelectorAll('[data-cancel]').forEach(b=>b.onclick=()=>{
      const r=byKey(b.dataset.cancel);
      if(r._isNew){rows=rows.filter(x=>x!==r);toast('已取消新增行','warn');}
      else{const orig=JSON.parse(r._orig);FIELDS.forEach((f,i)=>r[f]=orig[i]);r.enabled=orig[FIELDS.length];r._showErrs=false;toast('已还原该行修改','warn');}
      render();
    });
    tbody.querySelectorAll('[data-del]').forEach(b=>b.onclick=()=>deleteRow(byKey(b.dataset.del)));
  }
  function payload(r){const o={};FIELDS.forEach(f=>o[f]=r[f]??null);o.enabled=r.enabled?1:0;return o;}
  function persistLocal(){
    localStorage.setItem('twin-bindings',JSON.stringify({version:1,bindings:rows.filter(r=>!r._isNew).map(payload)}));
  }
  async function api(path,opts){
    const r=await fetch(path,opts); const j=await r.json().catch(()=>({}));
    if(!r.ok)throw new Error(j.error||('HTTP '+r.status));
    return j;
  }
  async function saveRow(r,quiet){
    const errs=validate(r);
    if(Object.keys(errs).length){r._showErrs=true;render();
      toast('保存失败：'+Object.values(errs)[0],'err');return false;}
    try{
      if(backend){
        if(r._isNew){const j=await api('api/bindings',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({binding:payload(r)})});r.id=j.id;}
        else await api('api/bindings/'+r.id,{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({binding:payload(r)})});
      }
      r._isNew=false; r._showErrs=false; r._orig=snapshot(r);
      if(!backend)persistLocal();
      if(!quiet)toast(`已保存 ${r.pointId}（${backend?'SQLite':'本地存储'}）`);
      else toast(`${r.pointId} 已${r.enabled?'启用':'禁用'}`);
      render(); return true;
    }catch(e){ toast('保存失败：'+e.message,'err'); render(); return false; }
  }
  async function deleteRow(r){
    if(r._isNew){rows=rows.filter(x=>x!==r);render();toast('已移除未保存的新增行','warn');return;}
    if(!await confirmBox('删除点位绑定',`确认删除「${r.name}」（${r.pointId}）？删除后车间页不再显示该点位，此操作不可撤销。临时停用建议改用禁用。`,true))return;
    try{
      if(backend)await api('api/bindings/'+r.id,{method:'DELETE'});
      rows=rows.filter(x=>x!==r); selected.delete(r._key);
      if(!backend)persistLocal();
      toast('已删除 '+r.pointId); render();
    }catch(e){toast('删除失败：'+e.message,'err');}
  }
  async function batch(action,sourceType,label){
    const targets=rows.filter(r=>selected.has(r._key)&&!r._isNew);
    if(!targets.length)return;
    if(targets.some(isDirty)&&!await confirmBox('批量操作',`所选中有未保存修改，批量${label}会同时保存这些行的当前内容，继续？`))return;
    try{
      if(backend)await api('api/bindings/batch',{method:'POST',headers:{'Content-Type':'application/json'},
        body:JSON.stringify({ids:targets.map(r=>r.id),action,sourceType})});
      targets.forEach(r=>{ if(action==='enable')r.enabled=1; if(action==='disable')r.enabled=0;
        if(action==='source')r.sourceType=sourceType; r._orig=snapshot(r); });
      if(!backend)persistLocal();
      toast(`已批量${label} ${targets.length} 条`); render();
    }catch(e){toast('批量操作失败：'+e.message,'err');}
  }
  function adopt(list){
    rows=list.map(r=>({...r,enabled:r.enabled===0||r.enabled===false?0:1,_key:++keySeq,_isNew:false}));
    rows.forEach(r=>r._orig=snapshot(r));
    const ws=[...new Set(rows.map(r=>r.workshop))];
    $('wsFilter').innerHTML='<option value="">全部车间</option>'+ws.map(w=>`<option>${esc(w)}</option>`).join('');
    page=1; selected.clear(); render();
  }
  async function load(){
    try{const j=await api('api/bindings');
      if(Array.isArray(j.bindings)){backend=true;adopt(j.bindings);
        msg.textContent='已从数据库加载 '+rows.length+' 条（SQLite 持久化）';msg.className='ok';return;}
    }catch(e){/* 回退本地 */}
    backend=false;
    try{const s=localStorage.getItem('twin-bindings');
      if(s){adopt(JSON.parse(s).bindings||[]);msg.textContent='后端不可用，本地存储模式（换电脑/清缓存会丢）';msg.className='err';return;}}catch(e){}
    const j=await (await fetch('config/bindings.json')).json();
    adopt(j.bindings||[]); msg.textContent='后端不可用，已加载默认绑定（本地存储模式）'; msg.className='err';
  }
  ['filter','srcFilter','wsFilter','stateFilter'].forEach(id=>{
    $(id).oninput=()=>{page=1;render();}; $(id).onchange=()=>{page=1;render();};});
  $('checkAll').onchange=e=>{
    const list=filtered().slice((page-1)*pageSize,page*pageSize).filter(r=>!r._isNew);
    list.forEach(r=>e.target.checked?selected.add(r._key):selected.delete(r._key)); render();};
  $('add').onclick=()=>{
    const pending=rows.find(r=>r._isNew);
    if(pending){toast('已有一条新增行未保存，先保存或取消它，避免重复点位','warn');
      page=1;$('filter').value='';$('stateFilter').value='';render();
      const el=tbody.querySelector(`input[data-k="${pending._key}"][data-f="pointId"]`); el&&el.focus(); return;}
    let n=1; while(rows.some(r=>r.pointId==='FIL01.NEW'+String(n).padStart(2,'0')))n++;
    const pid='FIL01.NEW'+String(n).padStart(2,'0');
    const r={workshop:'filling',deviceId:'FIL01',modelNode:'FIL01_FillingHead',pointId:pid,
      name:'新点位',unit:'-',min:0,max:100,sourceType:'mqtt',enabled:1,
      topic:'yogurt/factory/filling/FIL01/'+pid.split('.')[1],field:'value',alias:'',
      iotdbPath:'root.yogurt.factory.'+pid,behavior:'value',_key:++keySeq,_isNew:true};
    rows.unshift(r); page=1; $('filter').value=''; $('srcFilter').value=''; $('wsFilter').value=''; $('stateFilter').value='';
    render();
    const el=tbody.querySelector(`input[data-k="${r._key}"][data-f="name"]`); el&&el.focus(); el&&el.select();
    toast('新增行已置顶，改好点行内「保存」','warn');
  };
  $('saveDirty').onclick=async()=>{
    let ok=0,fail=0;
    for(const r of dirtyRows()){ (await saveRow(r,true))?ok++:fail++; }
    toast(fail?`保存完成：成功 ${ok}，失败 ${fail}（看红色标记）`:`已保存 ${ok} 条`,fail?'err':'ok');
    render();
  };
  $('batchOn').onclick=()=>batch('enable',null,'启用');
  $('batchOff').onclick=()=>batch('disable',null,'禁用');
  $('batchSrcBtn').onclick=()=>batch('source',$('batchSrc').value,'改数据源');
  $('export').onclick=()=>{
    const d=new Date(),pad=n=>String(n).padStart(2,'0');
    const blob=new Blob([JSON.stringify({version:1,exportedAt:d.toISOString(),bindings:rows.filter(r=>!r._isNew).map(payload)},null,1)],{type:'application/json'});
    const a=document.createElement('a');a.href=URL.createObjectURL(blob);
    a.download=`bindings-backup-${d.getFullYear()}${pad(d.getMonth()+1)}${pad(d.getDate())}-${pad(d.getHours())}${pad(d.getMinutes())}.json`;
    a.click();URL.revokeObjectURL(a.href);toast('备份已导出（不含未保存行）');
  };
  $('importBtn').onclick=()=>$('import').click();
  $('import').onchange=async e=>{
    const f=e.target.files[0]; e.target.value=''; if(!f)return;
    let list;
    try{const j=JSON.parse(await f.text()); list=j.bindings||j;
      if(!Array.isArray(list)||!list.length)throw new Error('备份里没有绑定数据');
    }catch(err){toast('备份文件无效：'+err.message,'err');return;}
    if(!await confirmBox('从备份恢复',`将用备份中的 ${list.length} 条整表覆盖当前 ${rows.filter(r=>!r._isNew).length} 条绑定，未保存修改会丢失。建议先导出当前备份。确认恢复？`,true))return;
    try{
      if(backend)await api('api/bindings',{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({version:1,bindings:list})});
      else localStorage.setItem('twin-bindings',JSON.stringify({version:1,bindings:list}));
      await load(); toast('已从备份恢复 '+list.length+' 条');
    }catch(err){toast('恢复失败：'+err.message,'err');}
  };
  window.addEventListener('beforeunload',e=>{
    if(dirtyRows().length){e.preventDefault();e.returnValue='有未保存的点位修改';}});
  window.__admin={get rows(){return rows},saveRow,validate,dirtyRows};
  load();
})();
