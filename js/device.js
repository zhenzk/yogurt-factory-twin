// 单设备页：?ws=filling&id=FIL01。爆炸图展开部件，点部件看对应点位（值/上下限/状态/趋势）。
(async function(){
  const q=new URLSearchParams(location.search);
  const ws=WORKSHOPS.find(w=>w.id===q.get('ws'))||WORKSHOPS[1];
  const devCfg=ws.devices.find(d=>d.id===q.get('id'))||ws.devices[0];
  document.getElementById('backWs').href='workshop.html?id='+ws.id;
  const badge=document.getElementById('dataBadge'), status=document.getElementById('status');
  const ctx=TwinScene.create(document.getElementById('app'),{camera:[7,5,9],target:[0,1.4,0],width:26,depth:20});
  TwinScene.band(ctx.scene,0,0,13,10,ws.color);
  await PointRegistry.loadWorkshop(ws);
  DataLayer.start(PointRegistry,s=>{badge.textContent=s.label;badge.className='badge'+(s.warn?' warn':'');});
  const dev=PointRegistry.getDevice(devCfg.id);
  const title=devCfg.id+' '+(dev?dev.name:'');
  document.title=title+' · 单设备爆炸图';
  document.getElementById('devTitle').textContent=title;
  document.getElementById('devName').textContent=title+'（'+ws.name+'）';
  let placed;
  try{ placed=await TwinScene.placeDevice(ctx.scene,{...devCfg,x:0,z:0,rotY:devCfg.rotY||0}); }
  catch(e){ status.textContent='设备模型加载失败: '+devCfg.glb; return; }
  TwinScene.label(ctx.scene,devCfg.id,0,placed.size.y+1.0,0,2.4);
  // 部件 = GLB 顶层命名节点；克隆设备节点名前缀可能是模板 ID，归一化到本设备 ID 对应 modelNode
  const norm=name=>name.replace(/^[A-Z]+\d+_/,devCfg.id+'_');
  const parts=[];
  placed.obj.children.forEach(child=>{
    if(!child.name)return;
    const box=new THREE.Box3().setFromObject(child);
    const center=box.getCenter(new THREE.Vector3());
    const dir=center.clone().sub(new THREE.Vector3(0,placed.size.y*0.45,0));
    dir.y=Math.abs(dir.y)*0.7+0.35; // 向上+向外展开，充分拉开不挤
    if(dir.lengthSq()<0.01)dir.set(0,1,0);
    dir.normalize();
    child.traverse(o=>{o.userData.partNode=norm(child.name);});
    parts.push({node:child,modelNode:norm(child.name),home:child.position.clone(),dir,
      label:TwinScene.label(ctx.scene,norm(child.name).replace(devCfg.id+'_',''),center.x,center.y+0.55,center.z,1.7),
      center});
    parts[parts.length-1].label.visible=false;
  });
  let explodeTarget=0, explodeVal=0;
  const slider=document.getElementById('explode');
  function applyExplode(v){
    const dist=Math.max(placed.size.x,placed.size.z,2.2)*0.85;
    for(const p of parts){
      p.node.position.copy(p.home).addScaledVector(p.dir,v*dist);
      p.label.visible=v>0.25;
      p.label.position.copy(p.center).addScaledVector(p.dir,v*dist); p.label.position.y+=0.55;
    }
  }
  slider.oninput=()=>{explodeTarget=slider.value/100;};
  document.getElementById('explodeBtn').onclick=()=>{
    explodeTarget=explodeTarget>0.5?0:1; slider.value=explodeTarget*100;};
  ctx.onFrame(()=>{ // 平滑展开/合拢
    if(Math.abs(explodeTarget-explodeVal)>0.001){
      explodeVal+=(explodeTarget-explodeVal)*0.12; applyExplode(explodeVal);} });
  if(q.get('explode')==='1'){explodeTarget=1;slider.value=100;explodeVal=1;applyExplode(1);}

  // 部件点位面板：值/单位/上下限/状态/趋势小图
  let currentPart=null;
  const list=document.getElementById('pointList');
  function trendSvg(p){
    const t=p.trend.slice(-40); if(t.length<2)return '';
    const vs=t.map(x=>x.v), lo=Math.min(...vs), hi=Math.max(...vs), rg=(hi-lo)||1;
    const pts=t.map((x,i)=>`${(i/(t.length-1)*72).toFixed(1)},${(17-(x.v-lo)/rg*15).toFixed(1)}`).join(' ');
    return `<svg width="74" height="19" style="vertical-align:middle;margin-left:6px"><polyline points="${pts}" fill="none" stroke="#4d7d99" stroke-width="1.5"/></svg>`;
  }
  function renderPoints(){
    const pts=[...(dev?dev.points.values():[])]
      .filter(p=>!currentPart||p.modelNode===currentPart);
    document.getElementById('partName').textContent=currentPart?
      currentPart.replace(devCfg.id+'_','')+' · '+pts.length+' 个点位':'全部部件 · '+pts.length+' 个点位';
    list.innerHTML=pts.length?pts.map(p=>{
      const alarm=p.value!=null&&p.min!=null&&p.max!=null&&(p.value<p.min||p.value>p.max);
      const range=p.min!=null&&p.max!=null?` <span style="color:#8a9aa5">[${p.min}~${p.max}]</span>`:'';
      const st=alarm?'<span style="color:#b3261e">越限</span>':'<span style="color:#389e0d">正常</span>';
      return `<div class="pt${alarm?' alarm':''}"><span class="nm">${p.name}${range}<br>
        <span style="color:#8a9aa5;font-size:11px">${p.modelNode} · ${st} · ${p.quality==='mock'?'模拟':'实时'}</span></span>
        <span class="vl">${p.value==null?'--':p.value} ${p.unit}${trendSvg(p)}</span></div>`;
    }).join(''):'<div class="pt">该部件暂无绑定点位（后台可补绑定）</div>';
    const st=PointRegistry.deviceState(devCfg.id),m=PointRegistry.STATES[st];
    document.getElementById('devState').innerHTML=
      `设备状态：<b style="color:${m.color}">${m.label}</b> · 部件 ${parts.length} 个`;
  }
  const btns=document.getElementById('partBtns');
  for(const p of parts){
    const b=document.createElement('button');
    b.textContent=p.modelNode.replace(devCfg.id+'_','');
    b.style.cssText='margin:2px;padding:2px 8px;border:1px solid #c8d3da;background:#fff;border-radius:3px;cursor:pointer;font-size:12px';
    b.onclick=()=>{currentPart=p.modelNode;renderPoints();};
    btns.appendChild(b);
  }
  document.getElementById('showAll').onclick=()=>{currentPart=null;renderPoints();};
  TwinScene.onPick(ctx,'partNode',node=>{currentPart=node;renderPoints();});
  status.textContent='部件 '+parts.length+' 个 · 点位 '+(dev?dev.points.size:0)+' 个 · 滑杆展开爆炸图';
  PerfPanel.mount(ctx);
  PointRegistry.onUpdate(renderPoints);
  const prePart=q.get('part'); if(prePart){currentPart=prePart;}
  renderPoints();
  window.__TEST__={page:'device',device:devCfg.id,parts:parts.map(p=>p.modelNode),
    points:dev?dev.points.size:0,explode:()=>explodeVal};
})();
