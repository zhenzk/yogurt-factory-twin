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
      if(!dev.id.startsWith('AGV'))TwinScene.label(ctx.scene,dev.id,dev.x,p.size.y+0.9,dev.z,2.1); // AGV移动中不挂静态标签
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

  // ---- 产线连通（按区域物料形态）：液体走管道、杯子走输送、箱体码垛、AGV 托盘转运、动力走管廊 ----
  const movers=[]; // {mesh,x1,x2,y,z,off,from,load?}
  let agvCtl=null;
  (function buildLine(){
    const steel=new THREE.MeshStandardMaterial({color:0xb9c2c6,roughness:0.34,metalness:0.92,envMapIntensity:0.95});
    const dark=new THREE.MeshStandardMaterial({color:0x59666f,roughness:0.6,metalness:0.5});
    const beltMat=new THREE.MeshStandardMaterial({color:0x3c454c,roughness:0.9,metalness:0.1});
    const cartonMat=new THREE.MeshStandardMaterial({color:0xb99a6b,roughness:0.85});
    const cupMat=new THREE.MeshStandardMaterial({color:0xe8e2d4,roughness:0.6});
    const byId={}; placed.forEach(p=>byId[p.id]=p);
    TwinScene.band(ctx.scene,0,1.9,32,0.22,0xc39a2e); // 产线地面引导线
    function seg(x1,y1,z1,x2,y2,z2,r=0.09,mat=steel){
      const a=new THREE.Vector3(x1,y1,z1),b=new THREE.Vector3(x2,y2,z2),d=b.clone().sub(a);
      const m=new THREE.Mesh(new THREE.CylinderGeometry(r,r,d.length(),12),mat);
      m.position.copy(a).addScaledVector(d,0.5);
      m.quaternion.setFromUnitVectors(new THREE.Vector3(0,1,0),d.normalize());
      m.castShadow=true; ctx.scene.add(m); return m;}
    function elbow(x,y,z,r=0.11){const m=new THREE.Mesh(new THREE.SphereGeometry(r,12,10),steel);
      m.position.set(x,y,z); m.castShadow=true; ctx.scene.add(m);}
    function valve(x,y,z){seg(x,y,z,x,y+0.28,z,0.035,dark);
      const w=new THREE.Mesh(new THREE.TorusGeometry(0.16,0.03,8,20),
        new THREE.MeshStandardMaterial({color:0xa83226,roughness:0.5,metalness:0.3}));
      w.rotation.x=Math.PI/2; w.position.set(x,y+0.32,z); w.castShadow=true; ctx.scene.add(w);}
    function post(x,z,h){const m=new THREE.Mesh(new THREE.BoxGeometry(0.14,h,0.14),dark);
      m.position.set(x,h/2,z); m.castShadow=true; ctx.scene.add(m);
      const arm=new THREE.Mesh(new THREE.BoxGeometry(0.12,0.1,0.9),dark);
      arm.position.set(x,h,z); ctx.scene.add(arm);}
    function ringFlow(x1,x2,y,z,from,color=0x7fb3d5,r=0.13){
      for(let k=0;k<6;k++){const m=new THREE.Mesh(new THREE.TorusGeometry(r,0.028,8,20),
        new THREE.MeshStandardMaterial({color,roughness:0.4,emissive:color,emissiveIntensity:0.35}));
        m.rotation.y=Math.PI/2; ctx.scene.add(m);
        movers.push({mesh:m,x1,x2,y,z,off:k/6,from});}}
    function cupFlow(x1,x2,y,z,from,n=6){
      for(let k=0;k<n;k++){const m=new THREE.Mesh(new THREE.CylinderGeometry(0.16,0.12,0.3,12),cupMat);
        m.castShadow=true; ctx.scene.add(m); movers.push({mesh:m,x1,x2,y,z,off:k/n,from});}}
    function cartonFlow(x1,x2,y,z,from,n=4){
      for(let k=0;k<n;k++){const g=new THREE.Group();
        const b=new THREE.Mesh(new THREE.BoxGeometry(0.62,0.42,0.5),cartonMat);
        b.castShadow=true; g.add(b);
        const tape=new THREE.Mesh(new THREE.BoxGeometry(0.64,0.05,0.14),
          new THREE.MeshStandardMaterial({color:0x8a6f45,roughness:0.8})); tape.position.y=0.22; g.add(tape);
        ctx.scene.add(g); movers.push({mesh:g,x1,x2,y,z,off:k/n,from});}}
    function belt(x1,x2,z,y=0.95){ // 输送桥：桥面+护栏+细腿（不用整块侧板遮挡）
      const len=x2-x1,mid=(x1+x2)/2;
      const b=new THREE.Mesh(new THREE.BoxGeometry(len,0.09,0.95),beltMat);
      b.position.set(mid,y,z); b.castShadow=true; b.receiveShadow=true; ctx.scene.add(b);
      for(const dz of[-0.52,0.52])seg(x1,y+0.36,z+dz,x2,y+0.36,z+dz,0.035);
      for(const sx of[x1+0.4,mid,x2-0.4])for(const dz of[-0.4,0.4]){
        const leg=new THREE.Mesh(new THREE.BoxGeometry(0.1,y,0.1),dark);
        leg.position.set(sx,y/2,z+dz); leg.castShadow=true; ctx.scene.add(leg);}}
    function palletStack(x,z,baseY=0.14,layers=2){ // 托盘+箱体堆垛
      const g=new THREE.Group();
      for(let i=0;i<5;i++){const s=new THREE.Mesh(new THREE.BoxGeometry(1.25,0.05,0.16),
        new THREE.MeshStandardMaterial({color:0x9a7b52,roughness:0.9}));
        s.position.set(0,0.1,-0.52+i*0.26); g.add(s);}
      for(const dx of[-0.55,0,0.55])for(const dz of[-0.5,0,0.5]){
        const s=new THREE.Mesh(new THREE.BoxGeometry(0.14,0.1,0.14),dark);
        s.position.set(dx,0.03,dz); g.add(s);}
      for(let l=0;l<layers;l++)for(const dx of[-0.32,0.32])for(const dz of[-0.27,0.27]){
        const b=new THREE.Mesh(new THREE.BoxGeometry(0.6,0.42,0.5),cartonMat);
        b.position.set(dx,0.34+l*0.44,dz); b.castShadow=true; g.add(b);}
      g.position.set(x,baseY,z); ctx.scene.add(g); return g;}

    if(ws.id==='raw'){ // 液体：后侧低位工艺管道 + 支管到各设备接口 + 输送泵
      const z=-4.8,y=1.0;
      seg(-9,y,z,9.3,y,z,0.11); seg(-9,y,z,-9,0.45,z,0.11); seg(-9,0.45,z,-9,0.45,-3.1,0.11); // 奶仓底出口
      seg(0.18,y,z,0.18,0.65,z,0.09); seg(0.18,0.65,z,0.18,0.65,-3.85,0.09);                 // 巴杀出口
      seg(-2.28,y,z,-2.28,0.65,z,0.09); seg(-2.28,0.65,z,-2.28,0.65,-3.85,0.09);             // 巴杀入口
      seg(9.3,y,z,9.3,0.65,z,0.09); seg(9.3,0.65,z,9.3,0.65,-2.15,0.09); seg(9.3,0.65,-2.15,8.45,0.65,-2.15,0.09); // 绕端进均质入口
      seg(8.25,1.6,-3.85,8.25,1.6,-5.6,0.09);                                                // 均质出口去发酵
      [[-9,y,z],[0.18,y,z],[-2.28,y,z],[9.3,y,z],[9.3,0.65,-2.15]].forEach(p=>elbow(...p,0.13));
      for(const px of[-7,-4,2.5,5.5])post(px,z,y-0.05);
      valve(-6.5,y,z); valve(3.5,y,z);
      // 输送泵机组（主管道上）
      const pump=new THREE.Group();
      const vol=new THREE.Mesh(new THREE.CylinderGeometry(0.34,0.34,0.36,20),
        new THREE.MeshStandardMaterial({color:0x2f5d8a,roughness:0.45,metalness:0.4}));
      vol.rotation.x=Math.PI/2; vol.position.y=0.55; vol.castShadow=true; pump.add(vol);
      const mot=new THREE.Mesh(new THREE.CylinderGeometry(0.26,0.26,0.7,16),dark);
      mot.rotation.x=Math.PI/2; mot.position.set(0,0.55,0.55); mot.castShadow=true; pump.add(mot);
      const skid=new THREE.Mesh(new THREE.BoxGeometry(0.9,0.14,1.5),dark); skid.position.y=0.08; pump.add(skid);
      pump.position.set(-5,0,z); ctx.scene.add(pump);
      ringFlow(-8.6,9.0,y,z,'SIL01',0xdfe9ee,0.14);
      TwinScene.label(ctx.scene,'原料输送管道（液体）',0,2.1,z,2.6);
    }
    if(ws.id==='fermentation'){ // 发酵液主管 + CIP 供/回双管，支管接每台罐底
      const z=-4.9;
      seg(-10,0.9,z,7.5,0.9,z,0.11);            // 发酵液主管
      seg(-10,1.4,z,7.5,1.4,z,0.08);            // CIP 供液
      seg(-10,1.75,z,7.5,1.75,z,0.08);          // CIP 回液
      for(const fx of[-10,-5,0]){
        seg(fx,0.9,z,fx,0.55,z,0.09); seg(fx,0.55,z,fx,0.55,-3.6,0.09); valve(fx+0.7,0.9,z);
        seg(fx,1.4,z,fx,1.4,-4.15,0.06); seg(fx,1.75,z,fx,1.75,-4.15,0.06);}
      seg(7.5,0.9,z,7.5,0.9,-4.0,0.09); seg(7.5,1.4,z,7.5,1.4,-4.0,0.08); seg(7.5,1.75,z,7.5,1.75,-4.0,0.08);
      for(const px of[-8,-2.5,2.5,6])post(px,z,1.7);
      ringFlow(-9.6,7.2,0.9,z,'FER01',0xf0e6d2,0.14);
      ringFlow(7.2,-9.6,1.4,z,'CIP01',0x7fb3d5,0.11);
      TwinScene.label(ctx.scene,'发酵液主管 · CIP供/回管',3.6,2.7,z,2.8);
    }
    if(ws.id==='filling'){ // 杯子输送 → 装箱 → 箱体输送 → 码垛
      belt(-7.2,-2.0,-3); cupFlow(-7.0,1.9,1.14,-3,'FIL01',9);       // 灌装出口经桥到输送带全程
      belt(2.0,6.1,-3); cartonFlow(2.2,5.9,1.21,-3,'CON01',4);       // 装箱后箱体去码垛
      palletStack(10.45,-2.56,0.02,2);                                // 码垛托盘成品
      TwinScene.label(ctx.scene,'装箱',3.2,2.0,-3,1.5);
      TwinScene.label(ctx.scene,'杯子输送 → 装箱 → 码垛',-1,3.1,-4.4,2.8);
    }
    if(ws.id==='coldstore'){ // 箱体输送 → 码垛托盘站 → AGV 托盘转运 → 冷库门（无架空桥）
      cartonFlow(-10.9,-7.1,1.21,-3,'CON01',4);
      belt(-7.0,-5.95,-3); cartonFlow(-6.9,-6.05,1.21,-3,'CON01',2);
      const plat=new THREE.Mesh(new THREE.BoxGeometry(1.7,0.16,2.2),dark);
      plat.position.set(-5.2,0.08,-2.1); plat.castShadow=true; plat.receiveShadow=true; ctx.scene.add(plat);
      palletStack(-5.2,-2.9,0.16,2);
      TwinScene.label(ctx.scene,'码垛托盘站',-5.2,1.9,-2.9,1.8);
      // AGV 车道地贴（前侧车道，不穿设备）
      TwinScene.band(ctx.scene,0.9,-0.6,13.4,1.15,0x46545e);
      TwinScene.band(ctx.scene,0.9,-1.22,13.4,0.09,0xd8c95a);
      TwinScene.band(ctx.scene,0.9,0.02,13.4,0.09,0xd8c95a);
      TwinScene.label(ctx.scene,'AGV转运车道',0.9,0.6,0.75,1.9);
      const load=palletStack(0,0,0,2); load.visible=false;            // AGV 载荷（托盘+箱）
      agvCtl={obj:byId.AGV01.obj,load,phase:0,lastT:0,heading:0,
        A:new THREE.Vector2(-5.2,-0.6),B:new THREE.Vector2(7,-0.6),C:new THREE.Vector2(7,-0.28)};
      TwinScene.label(ctx.scene,'箱体输送 → AGV托盘转运 → 冷库',-1,3.1,-4.6,2.8);
    }
    if(ws.id==='utility'){ // 公用工程管廊：架空四管 + 支管下接各设备（无杯子线）
      const rackZ=-5.6;
      const pipes=[ // [y,z,color,label,labelX]
        [3.85,-5.9,0xc96a2e,'蒸汽',-9],[3.85,-5.3,0x3d7ab5,'压缩空气',-2],
        [3.42,-5.9,0x3f8f6f,'冷水',4],[3.42,-5.3,0xb9c2c6,'CIP供回',9.5]];
      for(const[y,z,c]of pipes)seg(-13,y,z,12.5,y,z,0.1,
        new THREE.MeshStandardMaterial({color:c,roughness:0.45,metalness:0.55}));
      for(const px of[-12,-6,0,6,12]){post(px,rackZ,3.3);
        const beam=new THREE.Mesh(new THREE.BoxGeometry(0.14,0.14,1.3),dark);
        beam.position.set(px,3.32,rackZ); ctx.scene.add(beam);}
      seg(-11,3.42,-5.3,-11,2.95,-5.3,0.08); seg(-11,2.95,-5.3,-11,2.95,-3.45,0.08); elbow(-11,2.95,-5.3,0.1); // CIP
      seg(-3.9,3.65,-3,-3.9,3.85,-5.9,0.11,new THREE.MeshStandardMaterial({color:0xc96a2e,roughness:0.45,metalness:0.55})); // 锅炉蒸汽出口上管廊
      seg(5.85,2.25,-3,5.85,3.85,-3,0.08); seg(5.85,3.85,-3,5.85,3.85,-5.3,0.08); elbow(5.85,3.85,-3,0.1);          // 空压储气罐上管廊
      seg(10,2.68,-3.45,10,3.42,-3.45,0.08); seg(10,3.42,-3.45,10,3.42,-5.9,0.08); elbow(10,3.42,-3.45,0.1);        // 冷水机上管廊
      valve(-3.9,3.85,-4.6); valve(5.85,3.85,-4.4);
      ringFlow(-12.5,12,3.85,-5.9,'BOI01',0xf2c49b,0.13);
      ringFlow(5.6,12,3.85,-5.3,'AIR01',0xa9cbe8,0.13);
      for(const[,,,label,lx]of pipes)TwinScene.label(ctx.scene,label,lx,4.45,rackZ,1.45);
      TwinScene.label(ctx.scene,'公用工程管廊',0,5.35,rackZ,2.6);
    }
  })();
  ctx.onFrame(t=>{
    for(const d of movers){
      const st=PointRegistry.deviceState(d.from);
      const speed=st==='running'?0.13:st==='standby'?0.025:0;
      const f=((t*speed+d.off)%1+1)%1;
      d.mesh.position.set(d.x1+(d.x2-d.x1)*f,d.y,d.z);
      d.mesh.visible=st!=='stopped'&&st!=='maintenance';
    }
    if(agvCtl){ // AGV 固定路线：托盘站取货 → 车道 → 冷库门前卸货 → 空车返回，朝向跟随行进方向
      const st=PointRegistry.deviceState('AGV01');
      const dt=Math.min(0.1,Math.max(0,t-agvCtl.lastT)); agvCtl.lastT=t;
      const rate=st==='running'?1:st==='standby'?0.15:0;
      agvCtl.phase=(agvCtl.phase+dt*rate/30)%1; // 30s 一循环
      const{A,B,C}=agvCtl,p=agvCtl.phase;
      let pos,heading,loaded;
      const lerp=(u,v,f)=>new THREE.Vector2(u.x+(v.x-u.x)*f,u.y+(v.y-u.y)*f);
      if(p<0.08){pos=A;heading=0;loaded=false;}                                   // 取货停靠
      else if(p<0.42){pos=lerp(A,B,(p-0.08)/0.34);heading=0;loaded=true;}         // 载货去冷库
      else if(p<0.48){pos=lerp(B,C,(p-0.42)/0.06);heading=-Math.PI/2;loaded=true;}// 靠近库门
      else if(p<0.58){pos=C;heading=-Math.PI/2;loaded=false;}                     // 卸货停靠
      else if(p<0.64){pos=lerp(C,B,(p-0.58)/0.06);heading=Math.PI/2;loaded=false;}
      else if(p<0.96){pos=lerp(B,A,(p-0.64)/0.32);heading=Math.PI;loaded=false;}  // 空车返回
      else{pos=A;heading=Math.PI;loaded=false;}
      let dh=heading-agvCtl.heading;
      while(dh>Math.PI)dh-=Math.PI*2; while(dh<-Math.PI)dh+=Math.PI*2;
      agvCtl.heading+=dh*Math.min(1,dt*3);
      agvCtl.obj.position.x=pos.x; agvCtl.obj.position.z=pos.y;
      agvCtl.obj.rotation.y=-agvCtl.heading;
      agvCtl.load.visible=loaded&&st!=='stopped'&&st!=='maintenance';
      agvCtl.load.position.set(pos.x,0.58,pos.y);
      agvCtl.load.rotation.y=-agvCtl.heading;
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
     '_PumpSet','_Evaporator','_SlidingDoor','_Motor','_Fan','_Fan2','_Pump','_AgitatorMotor','_Burner'].forEach(suf=>{
      const n=findNode(p.obj,suf); if(n)parts[suf]={n,y:n.position.y,ry:n.rotation.y,rz:n.rotation.z};});
    // 冷库蒸发器加风机扇叶（原模型无扇叶节点，程序化补，贴蒸发器正面）
    let fan=null;
    if(parts._Evaporator&&p.id.startsWith('CLD')){ // 仅冷库蒸发器补风机，冷水机蒸发器不加
      fan=new THREE.Group();
      for(let i=0;i<3;i++){const blade=new THREE.Mesh(new THREE.BoxGeometry(0.16,0.85,0.05),
        new THREE.MeshStandardMaterial({color:0x8d979d,roughness:0.5,metalness:0.6}));
        blade.position.y=0.42; const holder=new THREE.Group(); holder.rotation.z=i*Math.PI*2/3;
        holder.add(blade); fan.add(holder);}
      const eb=new THREE.Box3().setFromObject(parts._Evaporator.n);
      fan.position.set((eb.min.x+eb.max.x)/2,(eb.min.y+eb.max.y)/2,eb.max.z+0.12);
      ctx.scene.add(fan);
    }
    anims.push({id:p.id,obj:p.obj,parts,lampMat,origCols,fan,lamp,pole,lampHome:lamp.position.clone(),poleHome:pole.position.clone(),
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
      // 辊筒/驱动电机为整排合并节点，旋转会整排翻滚，不转，靠杯子/箱体流动示意运行
      if(P._LowerArm)P._LowerArm.n.rotation.y=Math.sin(tt*0.9)*0.55;       // 码垛机械臂摆动
      if(P._UpperArm)P._UpperArm.n.rotation.z=P._UpperArm.rz+Math.sin(tt*0.9+0.7)*0.22;
      if(P._Wrist)P._Wrist.n.rotation.y=Math.sin(tt*1.8)*0.5;
      if(P._Gripper)P._Gripper.n.position.y=P._Gripper.y+Math.sin(tt*0.9+1.4)*0.12;
      if(P._PumpSet)P._PumpSet.n.position.y=P._PumpSet.y+Math.sin(tt*26)*0.012; // 泵组微振
      if(a.fan)a.fan.rotation.z=-tt*9;
      if(P._Motor)P._Motor.n.rotation.x=tt*8;                              // 电机轴向X，枢轴在电机中心
      if(P._Fan)P._Fan.n.rotation[a.id==='CHL01'?'y':'x']=tt*9;            // 冷水顶风机轴Y / 空压侧风机轴X
      if(P._Fan2)P._Fan2.n.rotation.y=tt*9;
      if(P._Pump)P._Pump.n.position.y=P._Pump.y+Math.sin(tt*24)*0.01;
      if(P._AgitatorMotor)P._AgitatorMotor.n.rotation.y=tt*3;                                     // 冷库风机
      if(a.id.startsWith('AGV')){ // 状态灯跟随 AGV（路线动画在产线段）
        const dx=a.obj.position.x-a.home.x,dz=a.obj.position.z-a.home.z;
        a.lamp.position.set(a.lampHome.x+dx,a.lampHome.y,a.lampHome.z+dz);
        a.pole.position.set(a.poleHome.x+dx,a.poleHome.y,a.poleHome.z+dz);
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

  PerfPanel.mount(ctx); const sw=document.getElementById('simWrap'); sw.hidden=false; window.GearPanel?.add(sw);
  TwinScene.onPick(ctx,'deviceId',openDevice);
  PointRegistry.onUpdate(()=>{renderPoints();});
  // 支持 ?device=FIL01 直达打开面板（联调/截图用）
  const pre=new URLSearchParams(location.search).get('device');
  if(pre&&PointRegistry.getDevice(pre))openDevice(pre);
  window.__TEST__={page:'workshop',workshop:ws.id,devices:placed.map(p=>p.id),overlaps,anims:anims.map(a=>({id:a.id,parts:Object.keys(a.parts)})),states:()=>anims.map(a=>a.id+':'+a.state),
    points:PointRegistry.allPoints().length,failed};
})();
