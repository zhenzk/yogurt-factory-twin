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
  DataLayer.start(PointRegistry,s=>{badge.textContent=s.label;badge.className='badge'+(s.warn?' warn':'');}); // 数据先行，不等模型
  const placed=[]; const failed=[];
  await Promise.all(ws.devices.map(async dev=>{ // 并行加载 GLB，避免逐台等待
    try{
      const p=await TwinScene.placeDevice(ctx.scene,dev); placed.push(p);
      TwinScene.label(ctx.scene,dev.id,dev.x,p.size.y+0.9,dev.z,2.1);
    }catch(e){ failed.push(dev.id+'('+dev.glb+')'); console.error(e); }
  }));
  placed.sort((a,b)=>ws.devices.findIndex(d=>d.id===a.id)-ws.devices.findIndex(d=>d.id===b.id));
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

  // ---- 产线连通：设备按工艺顺序用管道/输送桥连成规范产线，物料流动按上游状态 ----
  const flowDots=[];
  (function buildLine(){
    const steel=new THREE.MeshStandardMaterial({color:0xb9c2c6,roughness:0.34,metalness:0.92,envMapIntensity:0.95});
    const dark=new THREE.MeshStandardMaterial({color:0x59666f,roughness:0.6,metalness:0.5});
    const beltMat=new THREE.MeshStandardMaterial({color:0x3c454c,roughness:0.9,metalness:0.1});
    TwinScene.band(ctx.scene,0,1.9,32,0.22,0xc39a2e); // 产线地面引导线
    const segNames={raw:'奶仓→巴杀→均质',fermentation:'发酵液输送',filling:'灌装→输送→码垛',coldstore:'输送→AGV→冷库',utility:'公用工程管廊'};
    for(let i=0;i<placed.length-1;i++){
      const a=placed[i],b=placed[i+1];
      const x1=a.box.max.x-0.2,x2=b.box.min.x+0.2,z=(a.obj.position.z+b.obj.position.z)/2;
      if(x2-x1<0.4)continue;
      const mid=(x1+x2)/2,len=x2-x1;
      // 不锈钢工艺管道（发酵/冷库）或输送桥（灌装段）
      const pipe=new THREE.Mesh(new THREE.CylinderGeometry(0.09,0.09,len,12),steel);
      pipe.rotation.z=Math.PI/2; pipe.position.set(mid,1.55,z-0.9); pipe.castShadow=true; ctx.scene.add(pipe);
      const pipe2=pipe.clone(); pipe2.position.y=1.25; pipe2.scale.set(1,1,1); ctx.scene.add(pipe2);
      for(const sx of [x1+0.4,mid,x2-0.4]){ // 管道支架
        const leg=new THREE.Mesh(new THREE.BoxGeometry(0.12,1.55,0.12),dark);
        leg.position.set(sx,0.78,z-0.9); leg.castShadow=true; ctx.scene.add(leg);}
      if(ws.id==='filling'||ws.id==='coldstore'){ // 输送桥：桥面+护栏，把前后设备 physically 连起来
        const bridge=new THREE.Mesh(new THREE.BoxGeometry(len,0.09,0.95),beltMat);
        bridge.position.set(mid,1.02,z); bridge.castShadow=true; bridge.receiveShadow=true; ctx.scene.add(bridge);
        for(const dz of [-0.52,0.52]){
          const rail=new THREE.Mesh(new THREE.CylinderGeometry(0.035,0.035,len,8),steel);
          rail.rotation.z=Math.PI/2; rail.position.set(mid,1.38,z+dz); ctx.scene.add(rail);}
        for(const sx of [x1+0.5,x2-0.5]){
          const leg=new THREE.Mesh(new THREE.BoxGeometry(0.12,1.0,0.9),dark);
          leg.position.set(sx,0.5,z); ctx.scene.add(leg);}
      }
      TwinScene.label(ctx.scene,'→',mid,2.35,z-0.9,1.5);
      // 物料流动点（酸奶杯/料流），上游运行才流
      for(let k=0;k<5;k++){
        const cup=new THREE.Mesh(new THREE.CylinderGeometry(0.16,0.12,0.3,12),
          new THREE.MeshStandardMaterial({color:0xe8e2d4,roughness:0.6}));
        cup.castShadow=true; ctx.scene.add(cup);
        flowDots.push({mesh:cup,x1:x1+0.3,x2:x2-0.3,z:(ws.id==='filling'||ws.id==='coldstore')?z:z-0.9,
          y:(ws.id==='filling'||ws.id==='coldstore')?1.25:1.55,off:k/5,from:a.id});
      }
    }
    if(ws.id==='coldstore'){ // AGV 固定路线地贴（输送出口→冷库门）
      TwinScene.band(ctx.scene,-1,-0.4,16,0.16,0x4d7d99);
      TwinScene.band(ctx.scene,-8.8,-1.7,0.16,2.8,0x4d7d99);
      TwinScene.band(ctx.scene,6.8,-1.7,0.16,2.8,0x4d7d99);
    }
    TwinScene.label(ctx.scene,segNames[ws.id]||'产线',0,6.2,4.6,3.4);
  })();
  ctx.onFrame(t=>{
    for(const d of flowDots){
      const st=PointRegistry.deviceState(d.from);
      const speed=st==='running'?0.14:st==='standby'?0.03:0;
      const f=((t*speed+d.off)%1+1)%1;
      d.mesh.position.set(d.x1+(d.x2-d.x1)*f,d.y,d.z);
      d.mesh.visible=st!=='stopped'&&st!=='maintenance';
    }
  });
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
    panel.classList.add('open'); renderPoints(); renderStateBar();
  }
  document.getElementById('devExplode').onclick=()=>{if(current)location.href='device.html?ws='+ws.id+'&id='+current;};
  document.getElementById('devClose').onclick=()=>{panel.classList.remove('open');current=null;};

  // ---- 设备状态动画：运行才动，待机慢动，报警闪烁，停机/维护静止变灰 ----
  // 部件按 GLB 节点名后缀匹配；轨迹均为原地小幅运动/固定路线，不穿模。
  const anims=[];
  function findNode(obj,suffix){let hit=null;obj.traverse(o=>{if(o.name&&o.name.endsWith(suffix))hit=o;});return hit;}
  for(const p of placed){
    // 克隆材质，避免变灰影响同型号其他设备（GLB 克隆共享材质）
    p.obj.traverse(o=>{if(o.isMesh)o.material=Array.isArray(o.material)?o.material.map(m=>m.clone()):o.material.clone();});
    const origCols=[];
    p.obj.traverse(o=>{if(o.isMesh)(Array.isArray(o.material)?o.material:[o.material]).forEach(m=>{
      if(m.color)origCols.push([m,m.color.clone(),m.emissive?m.emissive.clone():null]);});});
    // 状态灯：设备旁立杆 + 灯球
    const lampMat=new THREE.MeshStandardMaterial({color:0x52c41a,emissive:0x52c41a,emissiveIntensity:0.9,roughness:0.4});
    const pole=new THREE.Mesh(new THREE.CylinderGeometry(0.035,0.035,1.7,8),
      new THREE.MeshStandardMaterial({color:0x59666f,roughness:0.6,metalness:0.5}));
    pole.position.set(p.box.max.x+0.35,0.85,p.box.max.z-0.2); pole.castShadow=true; ctx.scene.add(pole);
    const lamp=new THREE.Mesh(new THREE.SphereGeometry(0.17,16,12),lampMat);
    lamp.position.set(p.box.max.x+0.35,1.85,p.box.max.z-0.2); ctx.scene.add(lamp);
    const parts={};
    ['_Agitator','_FillingHead','_Sealer','_CupDropper','_Rollers','_Belt','_DriveMotor',
     '_LowerArm','_UpperArm','_Wrist','_Gripper','_DriveWheels','_CasterWheels','_Beacon',
     '_PumpSet','_Evaporator','_SlidingDoor','_Motor','_Fan','_Pump','_AgitatorMotor','_Burner'].forEach(suf=>{
      const n=findNode(p.obj,suf); if(n)parts[suf]={n,y:n.position.y,ry:n.rotation.y,rz:n.rotation.z};});
    // 冷库蒸发器加风机扇叶（原模型无扇叶节点，程序化补，贴蒸发器正面）
    let fan=null;
    if(parts._Evaporator){
      fan=new THREE.Group();
      for(let i=0;i<3;i++){const blade=new THREE.Mesh(new THREE.BoxGeometry(0.16,0.85,0.05),
        new THREE.MeshStandardMaterial({color:0x8d979d,roughness:0.5,metalness:0.6}));
        blade.position.y=0.42; const holder=new THREE.Group(); holder.rotation.z=i*Math.PI*2/3;
        holder.add(blade); fan.add(holder);}
      const eb=new THREE.Box3().setFromObject(parts._Evaporator.n);
      fan.position.set((eb.min.x+eb.max.x)/2,(eb.min.y+eb.max.y)/2,eb.max.z+0.12);
      ctx.scene.add(fan);
    }
    anims.push({id:p.id,obj:p.obj,parts,lampMat,origCols,fan,
      home:p.obj.position.clone(),phase:Math.random()*6.28,state:'standby',grey:0});
  }
  const GREY=new THREE.Color(0x8a9296);
  ctx.onFrame(t=>{
    for(const a of anims){
      const st=PointRegistry.deviceState(a.id); a.state=st;
      const meta=PointRegistry.STATES[st];
      const speed=st==='running'?1:st==='standby'?0.18:0;
      const tt=t*speed+a.phase;
      const P=a.parts;
      if(P._Agitator)P._Agitator.n.rotation.y=tt*2.4;                       // 搅拌
      if(P._FillingHead)P._FillingHead.n.position.y=P._FillingHead.y+Math.abs(Math.sin(tt*3.2))*0.14; // 灌装头上下
      if(P._Sealer)P._Sealer.n.position.y=P._Sealer.y+Math.abs(Math.sin(tt*3.2+1.2))*0.1;
      if(P._CupDropper)P._CupDropper.n.position.y=P._CupDropper.y+Math.abs(Math.sin(tt*3.2+0.6))*0.08;
      if(P._Rollers)P._Rollers.n.rotation.x=tt*5;                          // 输送辊筒
      if(P._DriveMotor)P._DriveMotor.n.rotation.x=tt*7;
      if(P._LowerArm)P._LowerArm.n.rotation.y=Math.sin(tt*0.9)*0.55;       // 码垛机械臂摆动
      if(P._UpperArm)P._UpperArm.n.rotation.z=P._UpperArm.rz+Math.sin(tt*0.9+0.7)*0.22;
      if(P._Wrist)P._Wrist.n.rotation.y=Math.sin(tt*1.8)*0.5;
      if(P._Gripper)P._Gripper.n.position.y=P._Gripper.y+Math.sin(tt*0.9+1.4)*0.12;
      if(P._PumpSet)P._PumpSet.n.position.y=P._PumpSet.y+Math.sin(tt*26)*0.012; // 泵组微振
      if(a.fan)a.fan.rotation.z=-tt*9;
      if(P._Motor)P._Motor.n.rotation.x=tt*8;
      if(P._Fan)P._Fan.n.rotation.y=tt*9;
      if(P._Pump)P._Pump.n.position.y=P._Pump.y+Math.sin(tt*24)*0.01;
      if(P._AgitatorMotor)P._AgitatorMotor.n.rotation.y=tt*3;                                     // 冷库风机
      if(a.id.startsWith('AGV')){                                          // AGV 固定小环线
        const r=st==='running'?1.35:0, ang=t*0.45+a.phase;
        a.obj.position.x=a.home.x+Math.cos(ang)*r;
        a.obj.position.z=a.home.z+Math.sin(ang)*r*0.7;
        if(st==='running')a.obj.rotation.y=-ang;
        if(P._DriveWheels)P._DriveWheels.n.rotation.x=tt*6;
        if(P._CasterWheels)P._CasterWheels.n.rotation.x=tt*6;
      }
      // 状态灯 + 报警闪烁
      const blink=st==='alarm'?(Math.sin(t*7)>0?1.6:0.15):0.9;
      a.lampMat.color.set(meta.color); a.lampMat.emissive.set(meta.color);
      a.lampMat.emissiveIntensity=blink;
      // 停机/维护变灰（平滑过渡，避免跳变）
      const target=(st==='stopped'||st==='maintenance')?0.72:0;
      a.grey+=(target-a.grey)*0.08;
      if(Math.abs(target-a.grey)>0.003||a.grey>0.003){
        for(const [m,c,e] of a.origCols){
          m.color.copy(c).lerp(GREY,a.grey);
          if(e&&m.emissive)m.emissive.copy(e).lerp(new THREE.Color(st==='alarm'?0x5a0d0d:0x000000),st==='alarm'?0.6:0);
        }
      }
    }
  });
  // 状态汇总条 + 手动模拟切换（验收用，标注模拟，不写数据库）
  function renderStateBar(){
    const sum=PointRegistry.workshopSummary(ws.id);
    document.getElementById('stateBar').innerHTML=Object.entries(PointRegistry.STATES)
      .map(([k,m])=>`<span style="display:inline-block;margin-right:10px"><span style="display:inline-block;width:9px;height:9px;border-radius:50%;background:${m.color};margin-right:4px"></span>${m.label} ${sum[k]}</span>`).join('');
    if(current){
      const st=PointRegistry.deviceState(current),m=PointRegistry.STATES[st];
      document.getElementById('devState').innerHTML=
        `设备状态：<b style="color:${m.color}">${m.label}</b>（状态点推导/模拟覆盖）`;
    }
  }
  const simBtns=document.getElementById('simBtns');
  Object.entries(PointRegistry.STATES).forEach(([k,m])=>{
    const b=document.createElement('button'); b.textContent=m.label;
    b.style.cssText='margin:2px;padding:1px 8px;border:1px solid #4d7d99;background:transparent;color:#cfe2ee;border-radius:3px;cursor:pointer;font-size:12px';
    b.onclick=()=>{ if(!current){status.textContent='先点击一台设备，再切换其模拟状态';return;}
      PointRegistry.setStateOverride(current,k); renderStateBar(); };
    simBtns.appendChild(b);
  });
  const clearBtn=document.createElement('button'); clearBtn.textContent='恢复自动';
  clearBtn.style.cssText='margin:2px;padding:1px 8px;border:1px solid #4d7d99;background:transparent;color:#cfe2ee;border-radius:3px;cursor:pointer;font-size:12px';
  clearBtn.onclick=()=>{if(current)PointRegistry.setStateOverride(current,null);renderStateBar();};
  simBtns.appendChild(clearBtn);
  setInterval(renderStateBar,1000); renderStateBar();

  PerfPanel.mount(ctx);
  TwinScene.onPick(ctx,'deviceId',openDevice);
  PointRegistry.onUpdate(()=>{renderPoints();});
  // 支持 ?device=FIL01 直达打开面板（联调/截图用）
  const pre=new URLSearchParams(location.search).get('device');
  if(pre&&PointRegistry.getDevice(pre))openDevice(pre);
  window.__TEST__={page:'workshop',workshop:ws.id,devices:placed.map(p=>p.id),overlaps,anims:anims.map(a=>({id:a.id,parts:Object.keys(a.parts)})),states:()=>anims.map(a=>a.id+':'+a.state),
    points:PointRegistry.allPoints().length,failed};
})();
