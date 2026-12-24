// 车间页：?id=fermentation|filling|coldstore。GLB 直摆 + 原配方，点设备看全部点位。
(async function(){
  const id=new URLSearchParams(location.search).get('id')||'fermentation';
  const ws=WORKSHOPS.find(w=>w.id===id)||WORKSHOPS[0];
  document.title=ws.name+' · 酸奶工厂 3D 数字孪生';
  document.getElementById('wsName').textContent=ws.name;
  document.getElementById('wsTitle').textContent=ws.name;
  document.getElementById('wsDesc').textContent=ws.desc+'。点击设备查看全部点位（值/单位/量程）。';
  const badge=document.getElementById('dataBadge'), status=document.getElementById('status');
  const ctx=TwinScene.create(document.getElementById('app'),{camera:[11.5,8,15],target:[0,1.2,-2.5],width:44,depth:30});
  TwinScene.band(ctx.scene,0,-2,34,15,ws.color);
  TwinScene.label(ctx.scene,ws.name,0,8.6,-12,3.8);
  await PointRegistry.loadWorkshop(ws);
  const placed=[]; const failed=[];
  for(const dev of ws.devices){
    try{
      const p=await TwinScene.placeDevice(ctx.scene,dev); placed.push(p);
      TwinScene.label(ctx.scene,dev.id,dev.x,p.size.y+0.9,dev.z,2.1);
    }catch(e){ failed.push(dev.id+'('+dev.glb+')'); console.error(e); }
  }
  if(failed.length)status.textContent='设备模型加载失败: '+failed.join(', ')+'，请检查 assets/glb 文件';
  // AABB 穿模粗筛
  const overlaps=[];
  for(let i=0;i<placed.length;i++)for(let j=i+1;j<placed.length;j++){
    const a=placed[i].box,b=placed[j].box;
    const ox=Math.min(a.max.x,b.max.x)-Math.max(a.min.x,b.min.x);
    const oy=Math.min(a.max.y,b.max.y)-Math.max(a.min.y,b.min.y);
    const oz=Math.min(a.max.z,b.max.z)-Math.max(a.min.z,b.min.z);
    if(ox>0.01&&oy>0.01&&oz>0.01)overlaps.push(placed[i].id+'x'+placed[j].id);
  }
  if(!failed.length)status.textContent='设备 '+placed.length+' 台（GLB 直摆）· AABB穿模: '+(overlaps.length?overlaps.join('; '):'无');
  // 设备点位面板
  const panel=document.getElementById('devicePanel'), list=document.getElementById('pointList');
  let current=null;
  function renderPoints(){
    if(!current)return;
    const dev=PointRegistry.getDevice(current); if(!dev)return;
    list.innerHTML=[...dev.points.values()].map(p=>{
      const alarm=p.value!=null&&p.min!=null&&(p.value<p.min||p.value>p.max);
      const range=p.min!=null?` <span style="color:#8a9aa5">[${p.min}~${p.max}]</span>`:'';
      return `<div class="pt${alarm?' alarm':''}"><span class="nm">${p.name}${range}</span>
        <span class="vl">${p.value==null?'--':p.value} ${p.unit}</span></div>`;
    }).join('');
  }
  function openDevice(devId){
    current=devId;
    const dev=PointRegistry.getDevice(devId);
    document.getElementById('devName').textContent=devId+' '+(dev?dev.name:'');
    panel.classList.add('open'); renderPoints();
  }
  document.getElementById('devClose').onclick=()=>{panel.classList.remove('open');current=null;};
  PerfPanel.mount(ctx);
  TwinScene.onPick(ctx,'deviceId',openDevice);
  PointRegistry.onUpdate(renderPoints);
  await DataLayer.start(PointRegistry,s=>{
    badge.textContent=s.label; badge.className='badge'+(s.warn?' warn':'');});
  // 支持 ?device=FIL01 直达打开面板（联调/截图用）
  const pre=new URLSearchParams(location.search).get('device');
  if(pre&&PointRegistry.getDevice(pre))openDevice(pre);
  window.__TEST__={page:'workshop',workshop:ws.id,devices:placed.map(p=>p.id),overlaps,
    points:PointRegistry.allPoints().length,failed};
})();
