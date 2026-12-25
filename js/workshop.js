// 车间页：?id=fermentation|filling|coldstore。GLB 直摆 + 原配方，点设备看全部点位。
(async function(){
  const id=new URLSearchParams(location.search).get('id')||'fermentation';
  const ws=WORKSHOPS.find(w=>w.id===id)||WORKSHOPS[0];
  document.title=ws.name+' · 酸奶工厂 3D 数字孪生';
  document.getElementById('wsName').textContent=ws.name;
  document.getElementById('wsTitle').textContent=ws.name;
  document.getElementById('wsDesc').textContent=ws.desc+'。点击设备查看全部点位（值/单位/量程）。';
  const badge=document.getElementById('dataBadge'), status=document.getElementById('status');
  const ctx=TwinScene.create(document.getElementById('app'),{camera:ws.cam||[11.5,8,15],target:ws.target||[0,1.2,-2.5],width:44,depth:30});
  TwinScene.band(ctx.scene,0,-1,36,17,ws.color);
  TwinScene.label(ctx.scene,ws.name,0,8.8,-12.6,3.8);
  await PointRegistry.loadWorkshop(ws);
  DataLayer.start(PointRegistry,s=>{badge.textContent=s.label;badge.className='badge'+(s.warn?' warn':'');}); // 数据先行，不等模型
  const placed=[]; const failed=[];
  await Promise.all(ws.devices.map(async dev=>{ // 并行加载 GLB，避免逐台等待
    try{
      const p=await TwinScene.placeDevice(ctx.scene,dev); placed.push(p);
      if(!dev.id.startsWith('AGV'))TwinScene.label(ctx.scene,dev.id,dev.x,p.size.y+0.65,dev.z,1.75); // AGV移动中不挂静态标签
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

    function beltZ(x,z1,z2,y=0.95){ // 纵向汇流输送（灌装五线汇流）
      const len=z2-z1,mid=(z1+z2)/2;
      const b=new THREE.Mesh(new THREE.BoxGeometry(0.95,0.09,len),beltMat);
      b.position.set(x,y,mid); b.castShadow=true; b.receiveShadow=true; ctx.scene.add(b);
      for(const dx of[-0.52,0.52])seg(x+dx,y+0.36,z1,x+dx,y+0.36,z2,0.035);
      for(const sz of[z1+0.4,mid,z2-0.4])for(const dx of[-0.4,0.4]){
        const leg=new THREE.Mesh(new THREE.BoxGeometry(0.1,y,0.1),dark);
        leg.position.set(x+dx,y/2,sz); leg.castShadow=true; ctx.scene.add(leg);}}
    function cupFlowZ(x,z1,z2,y,from,n=5){
      for(let k=0;k<n;k++){const m=new THREE.Mesh(new THREE.CylinderGeometry(0.16,0.12,0.3,12),cupMat);
        m.castShadow=true; ctx.scene.add(m); movers.push({mesh:m,x1:x,x2:x,y,z:z1,z2,off:k/n,from,alongZ:true});}}
    // ---- 车间密度层：吊顶灯带(吊杆)/墙面立柱与色带/地坪分区与步行道/安全围栏/控制柜 ----
    (function density(){
      const colMat=new THREE.MeshStandardMaterial({color:0x707c84,roughness:0.65,metalness:0.35});
      for(let x=-18;x<=18;x+=6){const c=new THREE.Mesh(new THREE.BoxGeometry(0.42,11,0.42),colMat);
        c.position.set(x,5.5,-12.7); c.castShadow=true; ctx.scene.add(c);}              // 后墙立柱
      const stripe=new THREE.Mesh(new THREE.BoxGeometry(43,0.55,0.08),
        new THREE.MeshStandardMaterial({color:0x3d6a8a,roughness:0.6,metalness:0.2}));
      stripe.position.set(0,3.4,-12.92); ctx.scene.add(stripe);                        // 墙面色带
      const lampMat=new THREE.MeshStandardMaterial({color:0xe8ecec,emissive:0xdfe8ea,emissiveIntensity:0.75,roughness:0.4});
      for(const lz of[-7.5,-1,5.5])for(let x=-15;x<=15;x+=6){                          // 灯带+吊杆（不悬浮）
        const bar=new THREE.Mesh(new THREE.BoxGeometry(3.6,0.09,0.32),lampMat);
        bar.position.set(x,7.6,lz); ctx.scene.add(bar);
        for(const dx of[-1.5,1.5]){const rod=new THREE.Mesh(new THREE.CylinderGeometry(0.04,0.04,2.6,6),dark);
          rod.position.set(x+dx,8.95,lz); ctx.scene.add(rod);}}
      for(const lz of[-7.5,-1,5.5]){const tray=new THREE.Mesh(new THREE.BoxGeometry(36,0.07,0.24),dark);
        tray.position.set(0,7.85,lz); ctx.scene.add(tray);}                            // 电缆桥架
      TwinScene.band(ctx.scene,0,8.6,36,1.7,0x4d6258);                                  // 前侧步行道
      TwinScene.band(ctx.scene,0,7.72,36,0.1,0xb8a24a);
      TwinScene.band(ctx.scene,0,9.48,36,0.1,0xb8a24a);
      for(let x=-16;x<=16;x+=4)TwinScene.band(ctx.scene,x,-1,0.09,17,0x55615c); // 地坪伸缩缝
      const fenceMat=new THREE.MeshStandardMaterial({color:0x8d979d,roughness:0.6,metalness:0.5,transparent:true,opacity:0.32,side:THREE.DoubleSide});
      function fence(x,z,len,ry){const m=new THREE.Mesh(new THREE.PlaneGeometry(len,1.15),fenceMat);
        m.position.set(x,0.62,z); m.rotation.y=ry; ctx.scene.add(m);
        const n=Math.max(1,Math.round(len/2.4));
        for(let i=0;i<=n;i++){const t=-len/2+len*i/n;
          const post=new THREE.Mesh(new THREE.BoxGeometry(0.09,1.25,0.09),
            new THREE.MeshStandardMaterial({color:0xa08c3e,roughness:0.6,metalness:0.3}));
          post.position.set(x+Math.cos(ry)*t,0.62,z-Math.sin(ry)*t); post.castShadow=true; ctx.scene.add(post);}
        const rail=new THREE.Mesh(new THREE.BoxGeometry(len,0.07,0.07),
          new THREE.MeshStandardMaterial({color:0xa08c3e,roughness:0.6,metalness:0.3}));
        rail.position.set(x,1.22,z); rail.rotation.y=ry; ctx.scene.add(rail);}
      fence(-15.5,7.4,7,0); fence(15.5,7.4,7,0);                                        // 步行道与产线分隔围栏（留中部通道）
      for(const cx of[-16.5,16.5]){                                                     // 控制柜排
        const cab=new THREE.Mesh(new THREE.BoxGeometry(1.1,2.0,0.55),
          new THREE.MeshStandardMaterial({color:0xb4bcc0,roughness:0.55,metalness:0.3}));
        cab.position.set(cx,1.0,-8.5); cab.castShadow=true; ctx.scene.add(cab);
        const scr=new THREE.Mesh(new THREE.BoxGeometry(0.7,0.55,0.04),
          new THREE.MeshStandardMaterial({color:0x22333e,roughness:0.3,metalness:0.4}));
        scr.position.set(cx,1.45,-8.2); ctx.scene.add(scr);}
      const ext=new THREE.Mesh(new THREE.BoxGeometry(0.55,0.85,0.3),
        new THREE.MeshStandardMaterial({color:0x8a3a30,roughness:0.6,metalness:0.2}));
      ext.position.set(-17.5,0.43,-6); ext.castShadow=true; ctx.scene.add(ext);         // 消防器材箱
    })();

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
      TwinScene.label(ctx.scene,'原料输送管道（液体）',3.8,2.3,z,2.6);
    }
    if(ws.id==='fermentation'){ // 六罐双排：后排主管+前排主管，架空跨接至 CIP，CIP 供/回双管
      const backZ=-6.6,frontZ=4.1;
      seg(-12.5,0.9,backZ,4.4,0.9,backZ,0.11);            // 后排发酵液主管
      seg(-12.5,1.4,backZ,4.4,1.4,backZ,0.08);            // CIP 供液
      seg(-12.5,1.75,backZ,4.4,1.75,backZ,0.08);          // CIP 回液
      seg(-12.5,0.75,frontZ,3.4,0.75,frontZ,0.11);        // 前排发酵液主管
      for(const fx of[-11,-6,-1]){
        seg(fx,0.9,backZ,fx,0.55,backZ,0.09); seg(fx,0.55,backZ,fx,0.55,-5.5,0.09); valve(fx+0.7,0.9,backZ);
        seg(fx,1.4,backZ,fx,1.4,-5.9,0.06); seg(fx,1.75,backZ,fx,1.75,-5.9,0.06);
        seg(fx,0.75,frontZ,fx,0.55,frontZ,0.09); seg(fx,0.55,frontZ,fx,0.55,2.9,0.09); valve(fx+0.7,0.75,frontZ);}
      // 前排主管东端架空跨过通道接 CIP（吊架支撑，不悬浮不穿罐）
      seg(3.4,0.75,frontZ,3.4,3.3,frontZ,0.1); seg(3.4,3.3,frontZ,3.4,3.3,backZ,0.1);
      seg(3.4,3.3,backZ,3.4,0.9,backZ,0.1);
      seg(4.4,0.9,backZ,4.4,0.9,-4.9,0.09); seg(4.4,1.4,backZ,4.4,1.4,-4.9,0.08); seg(4.4,1.75,backZ,4.4,1.75,-4.9,0.08);
      [[3.4,3.3,frontZ],[3.4,3.3,backZ],[3.4,0.9,backZ]].forEach(p=>elbow(...p,0.12));
      for(const px of[-9,-3.5,1.5])post(px,backZ,1.7);
      for(const px of[-9,-3.5,1.5])post(px,frontZ,0.7);
      for(const pz of[2.5,-0.5,-3.5]){const rod=new THREE.Mesh(new THREE.CylinderGeometry(0.03,0.03,4.2,6),dark);
        rod.position.set(3.4,5.4,pz); ctx.scene.add(rod);}   // 跨接管吊杆
      ringFlow(-12,4.0,0.9,backZ,'FER01',0xf0e6d2,0.14);
      ringFlow(-12,3.0,0.75,frontZ,'FER04',0xf0e6d2,0.14);
      ringFlow(4.0,-12,1.4,backZ,'CIP01',0x7fb3d5,0.11);
      TwinScene.label(ctx.scene,'发酵液主管 · CIP供/回管',-6,2.7,backZ,2.8);
      // 后排东侧板式冷却器撬（密度+工艺：发酵液冷却）
      const skid=new THREE.Group();
      const sbase=new THREE.Mesh(new THREE.BoxGeometry(2.9,0.18,1.5),new THREE.MeshStandardMaterial({color:0x707c84,roughness:0.65,metalness:0.35})); sbase.position.y=0.09; skid.add(sbase);
      for(let i=0;i<10;i++){const pl=new THREE.Mesh(new THREE.BoxGeometry(0.08,1.5,1.1),steel);
        pl.position.set(-0.9+i*0.16,1.05,0); pl.castShadow=true; skid.add(pl);}
      const press=new THREE.Mesh(new THREE.BoxGeometry(0.2,1.7,1.3),
        new THREE.MeshStandardMaterial({color:0x3d5a70,roughness:0.5,metalness:0.3}));
      press.position.set(0.85,1.05,0); press.castShadow=true; skid.add(press);
      const pumpC=new THREE.Mesh(new THREE.CylinderGeometry(0.3,0.3,0.55,16),
        new THREE.MeshStandardMaterial({color:0x3d5a70,roughness:0.5,metalness:0.35}));
      pumpC.rotation.z=Math.PI/2; pumpC.position.set(1.35,0.5,0.45); skid.add(pumpC);
      skid.position.set(7.2,0,1.9); ctx.scene.add(skid);
      seg(4.4,0.9,-5.6,5.6,0.9,-5.6,0.08); seg(5.6,0.9,-5.6,5.6,0.9,1.2,0.08);
      TwinScene.label(ctx.scene,'板式冷却器',7.2,2.5,1.9,1.8);
    }
    if(ws.id==='filling'){ // 五条灌装线杯子输送 → 纵向汇流 → 中线装箱 → 箱体输送 → 码垛围栏进料口
      const rows=[['FIL01',-6.2],['FIL02',-3.1],['FIL03',0],['FIL04',3.1],['FIL05',6.2]];
      for(const [fid,rz] of rows){
        belt(-7.2,-2.6,rz); cupFlow(-7.0,-2.8,1.14,rz,fid,6);}
      beltZ(-2.1,-6.2,6.2); cupFlowZ(-2.1,6.0,-0.2,1.14,'FIL05',7);   // 汇流向中线
      cupFlow(-2.1,1.9,1.14,0,'FIL03',5);                              // 中线经 CON01
      belt(2.0,5.45,0); cartonFlow(2.2,5.25,1.21,0,'CON01',4);         // 装箱后箱体到码垛围栏进料口（不穿围栏）
      palletStack(12.6,3.6,0.02,2);                                       // 围栏外成品托盘
      TwinScene.label(ctx.scene,'装箱',3.6,2.1,0,1.5);
      TwinScene.label(ctx.scene,'五线杯子输送 → 汇流 → 装箱 → 码垛',-4.5,3.2,-7.6,3.0);
      TwinScene.label(ctx.scene,'成品托盘',12.6,2.0,3.6,1.7);
    }
    if(ws.id==='coldstore'){ // 箱体输送 → 码垛托盘站 → AGV 托盘转运（车道在库门外）→ 冷库门
      cartonFlow(-11.4,-7.6,1.21,-3,'CON01',4);
      belt(-7.5,-6.0,-3); cartonFlow(-7.4,-6.15,1.21,-3,'CON01',2);
      const plat=new THREE.Mesh(new THREE.BoxGeometry(1.7,0.16,2.2),dark);
      plat.position.set(-5.2,0.08,-2.1); plat.castShadow=true; plat.receiveShadow=true; ctx.scene.add(plat);
      palletStack(-5.2,-2.9,0.16,2);
      TwinScene.label(ctx.scene,'码垛托盘站',-5.2,1.9,-2.9,1.8);
      // AGV 车道地贴（库门外前侧，不伸入库内/地漏区）
      TwinScene.band(ctx.scene,0.65,1.6,13.6,1.15,0x46545e);
      TwinScene.band(ctx.scene,0.65,0.98,13.6,0.09,0xb8a24a);
      TwinScene.band(ctx.scene,0.65,2.22,13.6,0.09,0xb8a24a);
      TwinScene.label(ctx.scene,'AGV转运车道',0.65,0.55,3.0,1.9);
      const load=palletStack(0,0,0,2); load.visible=false;            // AGV 载荷（托盘+箱）
      agvCtl={obj:byId.AGV01.obj,load,phase:0,lastT:0,heading:0,
        A:new THREE.Vector2(-5.2,1.6),B:new THREE.Vector2(6.5,1.6),C:new THREE.Vector2(6.5,0.98)};
      TwinScene.label(ctx.scene,'箱体输送 → AGV托盘转运 → 冷库 2–6℃',-1,3.2,-5.2,3.0);
      // 后墙货架排（密度：成品暂存，箱体上架）
      const rackBlue=new THREE.MeshStandardMaterial({color:0x3d5a70,roughness:0.55,metalness:0.35});
      const beamMat=new THREE.MeshStandardMaterial({color:0x9a6a42,roughness:0.6,metalness:0.3});
      for(let bay=0;bay<4;bay++){const bx=-13.5+bay*3.4;
        for(const dx of[-1.55,1.55])for(const dz of[-0.55,0.55]){
          const up=new THREE.Mesh(new THREE.BoxGeometry(0.14,4.4,0.14),rackBlue);
          up.position.set(bx+dx,2.2,-8.6+dz); up.castShadow=true; ctx.scene.add(up);}
        for(const ly of[0.5,2.0,3.5]){
          for(const dz of[-0.55,0.55]){const beam=new THREE.Mesh(new THREE.BoxGeometry(3.2,0.16,0.1),beamMat);
            beam.position.set(bx,ly,-8.6+dz); ctx.scene.add(beam);}
          for(let k=0;k<3;k++){const bx2=new THREE.Mesh(new THREE.BoxGeometry(0.85,0.62,0.95),cartonMat);
            bx2.position.set(bx-1.05+k*1.05,ly+0.4,-8.6); bx2.castShadow=true; ctx.scene.add(bx2);}}}
      TwinScene.label(ctx.scene,'成品暂存货架',-8.4,5.1,-8.6,2.2);
      palletStack(-12.5,3.8,0.02,3); palletStack(-10.9,3.8,0.02,2);   // 待发托盘
    }
    if(ws.id==='utility'){ // 公用工程管廊：架空四管（钢色管身+介质色带）+ 支管下接各设备（无杯子线）
      const rackZ=-5.6;
      const pipes=[ // [y,z,bandColor,label,labelX]
        [3.85,-5.9,0x9a5a34,'蒸汽',-9],[3.85,-5.3,0x4a7296,'压缩空气',-2],
        [3.42,-5.9,0x4d7d68,'冷水',4],[3.42,-5.3,0x8a949a,'CIP供回',9.5]];
      for(const[y,z,c]of pipes){seg(-13,y,z,12.5,y,z,0.1);
        for(let bx=-12;bx<=12;bx+=4)seg(bx,y,z,bx+0.35,y,z,0.115,
          new THREE.MeshStandardMaterial({color:c,roughness:0.55,metalness:0.35}));}
      for(const px of[-12,-6,0,6,12]){post(px,rackZ,3.3);
        const post2=new THREE.Mesh(new THREE.BoxGeometry(0.14,3.3,0.14),dark);
        post2.position.set(px,1.65,rackZ-0.75); post2.castShadow=true; ctx.scene.add(post2);
        const beam=new THREE.Mesh(new THREE.BoxGeometry(0.14,0.14,1.5),dark);
        beam.position.set(px,3.32,rackZ-0.35); ctx.scene.add(beam);
        seg(px,0.4,rackZ,px,3.2,rackZ-0.75,0.035,dark);}        // 斜撑
      seg(-11,3.42,-5.3,-11,2.95,-5.3,0.08); seg(-11,2.95,-5.3,-11,2.95,-3.45,0.08); elbow(-11,2.95,-5.3,0.1); // CIP
      seg(-3.9,3.65,-3,-3.9,3.85,-3,0.11); seg(-3.9,3.85,-3,-3.9,3.85,-5.9,0.11); elbow(-3.9,3.85,-3,0.13);   // 锅炉蒸汽上管廊（直角）
      seg(5.85,2.25,-3,5.85,3.85,-3,0.08); seg(5.85,3.85,-3,5.85,3.85,-5.3,0.08); elbow(5.85,3.85,-3,0.1);          // 空压储气罐上管廊
      seg(10,2.68,-3.45,10,3.42,-3.45,0.08); seg(10,3.42,-3.45,10,3.42,-5.9,0.08); elbow(10,3.42,-3.45,0.1);        // 冷水机上管廊
      valve(-3.9,3.85,-4.6); valve(5.85,3.85,-4.4);
      ringFlow(-12.5,12,3.85,-5.9,'BOI01',0xd8b490,0.13);
      ringFlow(5.6,12,3.85,-5.3,'AIR01',0xa9c4d8,0.13);
      for(const[,,,label,lx]of pipes)TwinScene.label(ctx.scene,label,lx,4.5,rackZ,1.6);
      TwinScene.label(ctx.scene,'公用工程管廊',0,5.5,rackZ,2.6);
      // 冷却塔（密度：冷水系统配套，后排东侧）
      const tower=new THREE.Group();
      const tbody=new THREE.Mesh(new THREE.CylinderGeometry(1.05,1.3,2.6,20),
        new THREE.MeshStandardMaterial({color:0x9aa4a8,roughness:0.7,metalness:0.25}));
      tbody.position.y=1.5; tbody.castShadow=true; tower.add(tbody);
      const tfan=new THREE.Mesh(new THREE.CylinderGeometry(0.85,0.85,0.35,20),dark);
      tfan.position.y=2.95; tower.add(tfan);
      for(const dx of[-0.85,0.85])for(const dz of[-0.85,0.85]){
        const leg=new THREE.Mesh(new THREE.BoxGeometry(0.14,0.5,0.14),dark);
        leg.position.set(dx,0.25,dz); tower.add(leg);}
      tower.position.set(14.8,0,-6.5); ctx.scene.add(tower);
      seg(12.5,3.42,-5.9,14.8,3.42,-5.9,0.09); seg(14.8,3.42,-5.9,14.8,2.6,-6.5,0.09);
      TwinScene.label(ctx.scene,'冷却塔',14.8,3.9,-6.5,1.6);
    }
  })();
  ctx.onFrame(t=>{
    for(const d of movers){
      const st=PointRegistry.deviceState(d.from);
      const speed=st==='running'?0.13:st==='standby'?0.025:0;
      const f=((t*speed+d.off)%1+1)%1;
      if(d.alongZ)d.mesh.position.set(d.x1,d.y,d.z+(d.z2-d.z)*f);
      else d.mesh.position.set(d.x1+(d.x2-d.x1)*f,d.y,d.z);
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
    const pole=new THREE.Mesh(new THREE.CylinderGeometry(0.03,0.03,1.5,8),
      new THREE.MeshStandardMaterial({color:0x59666f,roughness:0.6,metalness:0.5}));
    pole.position.set(p.box.max.x+0.35,0.75,p.box.max.z-0.2); pole.castShadow=true; ctx.scene.add(pole);
    const lamp=new THREE.Mesh(new THREE.SphereGeometry(0.115,16,12),lampMat);
    lamp.position.set(p.box.max.x+0.35,1.62,p.box.max.z-0.2); ctx.scene.add(lamp);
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
