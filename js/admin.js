// 点位绑定后台：表格增删改，优先存后端 SQLite（/api/bindings），失败回退 localStorage 并明示。导出/导入 JSON。无框架。
(function(){
  const FIELDS=['workshop','deviceId','modelNode','pointId','name','unit','min','max','sourceType','topic','field','alias','iotdbPath','behavior'];
  let rows=[];
  const tbody=document.getElementById('tbody'), msg=document.getElementById('msg');
  function esc(s){return String(s??'').replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/"/g,'&quot;');}
  function render(){
    const q=document.getElementById('filter').value.trim().toLowerCase();
    const src=(document.getElementById('srcFilter')||{}).value||'';
    let shown=0;
    tbody.innerHTML=rows.map((r,i)=>{
      if(src&&r.sourceType!==src)return '';
      if(q&&!(r.deviceId+r.pointId+r.name+(r.topic||'')+(r.workshop||'')).toLowerCase().includes(q))return '';
      shown++;
      const cell=f=>{
        if(f==='sourceType')return `<select data-i="${i}" data-f="${f}">
          <option ${r[f]==='mqtt'?'selected':''}>mqtt</option><option ${r[f]==='iotdb'?'selected':''}>iotdb</option></select>`;
        if(f==='behavior')return `<select data-i="${i}" data-f="${f}">
          ${['value','status-color','alarm'].map(v=>`<option ${r[f]===v?'selected':''}>${v}</option>`).join('')}</select>`;
        return `<input data-i="${i}" data-f="${f}" value="${esc(r[f])}">`;
      };
      return '<tr>'+FIELDS.map(f=>`<td class="${f==='min'||f==='max'?'num':''}">${cell(f)}</td>`).join('')+
        `<td><button class="del" data-del="${i}">删除</button></td></tr>`;
    }).join('');
    const set=(id,v)=>{const e=document.getElementById(id);if(e)e.textContent=v;};
    set('statTotal',rows.length);set('statShown',shown);
    set('statMqtt',rows.filter(r=>r.sourceType==='mqtt').length);
    set('statIotdb',rows.filter(r=>r.sourceType==='iotdb').length);
    set('statDevices',new Set(rows.map(r=>r.deviceId)).size);
    tbody.querySelectorAll('input,select').forEach(el=>el.onchange=()=>{
      let v=el.value;
      if(el.dataset.f==='min'||el.dataset.f==='max')v=v===''?null:Number(v);
      rows[+el.dataset.i][el.dataset.f]=v;
    });
    tbody.querySelectorAll('[data-del]').forEach(b=>b.onclick=()=>{rows.splice(+b.dataset.del,1);render();});
  }
  async function load(){
    try{ const r=await fetch('api/bindings');
      if(r.ok){ const j=await r.json();
        if(Array.isArray(j.bindings)){ rows=j.bindings;
          msg.textContent='已从数据库加载绑定 '+rows.length+' 条（SQLite 持久化）';
          msg.className='ok'; render(); return; } }
    }catch(e){/* 后端不可用，回退本地 */}
    try{const s=localStorage.getItem('twin-bindings');
      if(s){rows=JSON.parse(s).bindings||[];msg.textContent='后端不可用，已加载本地保存的绑定 '+rows.length+' 条（localStorage）';render();return;}}catch(e){}
    const j=await (await fetch('config/bindings.json')).json();
    rows=j.bindings||[]; msg.textContent='后端不可用，已加载默认绑定 '+rows.length+' 条'; render();
  }
  document.getElementById('filter').oninput=render;
  const sf=document.getElementById('srcFilter'); if(sf)sf.onchange=render;
  document.getElementById('add').onclick=()=>{
    rows.unshift({workshop:'filling',deviceId:'FIL01',modelNode:'FIL01_FillingHead',pointId:'FIL01.NEW01',
      name:'新点位',unit:'-',min:0,max:100,sourceType:'mqtt',
      topic:'yogurt/factory/filling/FIL01/NEW01',field:'value',
      iotdbPath:'root.yogurt.factory.FIL01.NEW01',behavior:'value'});
    document.getElementById('filter').value=''; render();
  };
  document.getElementById('save').onclick=async()=>{
    localStorage.setItem('twin-bindings',JSON.stringify({version:1,bindings:rows})); // 本地缓存兜底
    try{
      const r=await fetch('api/bindings',{method:'PUT',headers:{'Content-Type':'application/json'},
        body:JSON.stringify({version:1,bindings:rows})});
      if(!r.ok)throw new Error('HTTP '+r.status);
      const j=await r.json();
      msg.textContent='已保存到数据库 '+j.count+' 条（SQLite），刷新车间页生效';
      msg.className='ok';
      window.__TEST__={saved:j.count,source:'sqlite'};
    }catch(e){
      msg.textContent='后端不可用，已保存到本地 '+rows.length+' 条（localStorage，换电脑/清缓存会丢）';
      msg.className='';
      window.__TEST__={saved:rows.length,source:'localStorage'};
    }
  };
  document.getElementById('export').onclick=()=>{
    const blob=new Blob([JSON.stringify({version:1,bindings:rows},null,1)],{type:'application/json'});
    const a=document.createElement('a'); a.href=URL.createObjectURL(blob);
    a.download='bindings.json'; a.click(); URL.revokeObjectURL(a.href);
  };
  document.getElementById('importBtn').onclick=()=>document.getElementById('import').click();
  document.getElementById('import').onchange=async e=>{
    const f=e.target.files[0]; if(!f)return;
    try{const j=JSON.parse(await f.text());
      rows=j.bindings||j; if(!Array.isArray(rows))throw new Error('格式不对');
      render(); msg.textContent='已导入 '+rows.length+' 条，点保存生效';
    }catch(err){msg.textContent='导入失败: '+err.message;}
  };
  document.getElementById('reset').onclick=async()=>{
    localStorage.removeItem('twin-bindings');
    try{
      const r=await fetch('api/reset',{method:'POST'});
      if(!r.ok)throw new Error('HTTP '+r.status);
      await load(); msg.textContent='已恢复默认绑定（数据库已重置）';
    }catch(e){ await load(); msg.textContent='后端不可用，已恢复默认绑定（本地）'; }
  };
  load();
})();
