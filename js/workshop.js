// 车间页：?id=fermentation|filling|coldstore。GLB 直摆 + 原配方，点设备看全部点位。
(async function(){
  const id=new URLSearchParams(location.search).get('id')||'fermentation';
  const ws=WORKSHOPS.find(w=>w.id===id)||WORKSHOPS[0];
  document.title=ws.name+' · 酸奶工厂 3D 数字孪生';
  document.getElementById('wsName').textContent=ws.name;
  document.getElementById('wsTitle').textContent=ws.name;
  document.getElementById('wsDesc').textContent=ws.desc+'。点击设备查看全部点位（值/单位/量程）。';
  const badge=document.getElementById('dataBadge'), status=document.getElementById('status');
  const _q=new URLSearchParams(location.search),_v=k=>{const a=(_q.get(k)||'').split(',').map(Number);return a.length===3&&a.every(isFinite)?a:null;};
  const ctx=TwinScene.create(document.getElementById('app'),{camera:_v('cam')||ws.cam||[11.5,8,15],target:_v('tgt')||ws.target||[0,1.2,-2.5],width:44,depth:30});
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
    if(ws.id!=='coldstore')TwinScene.band(ctx.scene,0,ws.id==='fermentation'?5.6:1.9,32,0.22,0xc39a2e); // 产线地面引导线（避设备/AGV车道）
    function seg(x1,y1,z1,x2,y2,z2,r=0.09,mat=steel){
      const a=new THREE.Vector3(x1,y1,z1),b=new THREE.Vector3(x2,y2,z2),d=b.clone().sub(a);
      const m=new THREE.Mesh(new THREE.CylinderGeometry(r,r,d.length(),12),mat);
      m.position.copy(a).addScaledVector(d,0.5);
      m.quaternion.setFromUnitVectors(new THREE.Vector3(0,1,0),d.normalize());
      m.castShadow=true; ctx.scene.add(m); return m;}
    function elbow(x,y,z,r=0.11){const m=new THREE.Mesh(new THREE.SphereGeometry(r,12,10),steel);
      m.position.set(x,y,z); m.castShadow=true; ctx.scene.add(m);}
    function valve(x,y,z,axis){ // 水平管阀杆朝上；立管(axis='y')阀杆朝前，手轮不套管
      const w=new THREE.Mesh(new THREE.TorusGeometry(0.16,0.03,8,20),
        new THREE.MeshStandardMaterial({color:0xa83226,roughness:0.5,metalness:0.3}));
      if(axis==='y'){seg(x,y,z,x,y,z+0.3,0.035,dark); w.position.set(x,y,z+0.36);}
      else{seg(x,y,z,x,y+0.28,z,0.035,dark); w.rotation.x=Math.PI/2; w.position.set(x,y+0.32,z);}
      w.castShadow=true; ctx.scene.add(w);}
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
      for(const dz of[-0.52,0.52]){seg(x1,y+0.36,z+dz,x2,y+0.36,z+dz,0.035);
        for(const ex of[x1+0.06,x2-0.06])seg(ex,y+0.05,z+dz,ex,y+0.36,z+dz,0.028,dark);}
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
      for(const dx of[-0.52,0.52]){seg(x+dx,y+0.36,z1,x+dx,y+0.36,z2,0.035);
        for(const ez of[z1+0.06,z2-0.06])seg(x+dx,y+0.05,ez,x+dx,y+0.36,ez,0.028,dark);}
      for(const sz of[z1+0.4,mid,z2-0.4])for(const dx of[-0.4,0.4]){
        const leg=new THREE.Mesh(new THREE.BoxGeometry(0.1,y,0.1),dark);
        leg.position.set(x+dx,y/2,sz); leg.castShadow=true; ctx.scene.add(leg);}}
    function cupFlowZ(x,z1,z2,y,from,n=5){
      for(let k=0;k<n;k++){const m=new THREE.Mesh(new THREE.CylinderGeometry(0.16,0.12,0.3,12),cupMat);
        m.castShadow=true; ctx.scene.add(m); movers.push({mesh:m,x1:x,x2:x,y,z:z1,z2,off:k/n,from,alongZ:true});}}
    // ---- 管道规范层：横平竖直折线 + 弯头球 + 法兰盘 + 介质色带 + 落地支架 ----
    // 所有管段必须轴对齐（x/y/z 只变一个）；进出口坐标按 GLB 接口 AABB 实测对准。
    function flange(x,y,z,axis,r=0.11){ // 法兰盘：短粗圆盘，axis 为管轴向
      const m=new THREE.Mesh(new THREE.CylinderGeometry(r+0.055,r+0.055,0.07,16),
        new THREE.MeshStandardMaterial({color:0x8d979d,roughness:0.45,metalness:0.8}));
      if(axis==='x')m.rotation.z=Math.PI/2; else if(axis==='z')m.rotation.x=Math.PI/2;
      m.position.set(x,y,z); m.castShadow=true; ctx.scene.add(m); return m;}
    function bandSleeve(x,y,z,axis,r,color){ // 介质色带：克制低饱和短套管
      const m=new THREE.Mesh(new THREE.CylinderGeometry(r+0.018,r+0.018,0.34,14),
        new THREE.MeshStandardMaterial({color,roughness:0.55,metalness:0.3}));
      if(axis==='x')m.rotation.z=Math.PI/2; else if(axis==='z')m.rotation.x=Math.PI/2;
      m.position.set(x,y,z); ctx.scene.add(m);}
    // pipe(折点数组[[x,y,z],...], 半径, {band:色带颜色, cap:'start'|'end'|'both' 端部盲法兰})
    function pipe(pts,r=0.09,opts={}){
      for(let i=0;i<pts.length-1;i++){
        const [x1,y1,z1]=pts[i],[x2,y2,z2]=pts[i+1];
        seg(x1,y1,z1,x2,y2,z2,r);
        const axis=x1!==x2?'x':(y1!==y2?'y':'z');
        const len=Math.hypot(x2-x1,y2-y1,z2-z1);
        if(opts.band&&axis!=='y'&&len>2.2) // 长直段每 ~3.6m 一道色带
          for(let d=1.8;d<len-0.6;d+=3.6){const f=d/len;
            bandSleeve(x1+(x2-x1)*f,y1+(y2-y1)*f,z1+(z2-z1)*f,axis,r,opts.band);}
        if(i>0){elbow(x1,y1,z1,r+0.025); // 弯头 + 两侧法兰
          const pa=pts[i-1][0]!==x1?'x':(pts[i-1][1]!==y1?'y':'z');
          const off=(a,s)=>a==='x'?[x1+s*(r+0.09),y1,z1]:a==='y'?[x1,y1+s*(r+0.09),z1]:[x1,y1,z1+s*(r+0.09)];
          const sgn=(v,u)=>v>u?1:-1;
          flange(...off(pa,sgn(pts[i-1][pa==='x'?0:pa==='y'?1:2],pa==='x'?x1:pa==='y'?y1:z1)),pa,r);
          flange(...off(axis,sgn(axis==='x'?x2:axis==='y'?y2:z2,axis==='x'?x1:axis==='y'?y1:z1)),axis,r);}
      }
      const capAt=(p,q)=>{const axis=p[0]!==q[0]?'x':(p[1]!==q[1]?'y':'z');flange(p[0],p[1],p[2],axis,r+0.02);};
      if(opts.cap==='start'||opts.cap==='both')capAt(pts[0],pts[1]);
      if(opts.cap==='end'||opts.cap==='both')capAt(pts[pts.length-1],pts[pts.length-2]);
    }
    // 落地支架：立柱+底板+横担（横担沿 armAxis 托住并排管/单管），柱顶到管底
    function support(x,z,topY,armAxis='z',armLen=0.9){
      const h=Math.max(0.2,topY);
      const col=new THREE.Mesh(new THREE.BoxGeometry(0.13,h,0.13),dark);
      col.position.set(x,h/2,z); col.castShadow=true; ctx.scene.add(col);
      const base=new THREE.Mesh(new THREE.BoxGeometry(0.42,0.06,0.42),dark);
      base.position.set(x,0.03,z); base.receiveShadow=true; ctx.scene.add(base);
      const arm=new THREE.Mesh(new THREE.BoxGeometry(armAxis==='x'?armLen:0.11,0.09,armAxis==='z'?armLen:0.11),dark);
      arm.position.set(x,topY+0.045,z); arm.castShadow=true; ctx.scene.add(arm);
      seg(x,Math.min(0.9,h*0.45),z,
        armAxis==='x'?x+armLen*0.42:x,topY,armAxis==='z'?z+armLen*0.42:z,0.028,dark); // 斜撑
    }
    // 高架管廊支架：双柱+双层横担（utility 管廊/发酵 CIP 高架共用）
    function rackSupport(x,z,tiers,span=1.15){ // tiers=[下层横担y,上层横担y]
      const top=tiers[tiers.length-1];
      for(const dz of[-span/2,span/2]){
        const col=new THREE.Mesh(new THREE.BoxGeometry(0.14,top,0.14),dark);
        col.position.set(x,top/2,z+dz); col.castShadow=true; ctx.scene.add(col);
        const base=new THREE.Mesh(new THREE.BoxGeometry(0.44,0.06,0.44),dark);
        base.position.set(x,0.03,z+dz); ctx.scene.add(base);}
      for(const ty of tiers){const beam=new THREE.Mesh(new THREE.BoxGeometry(0.13,0.11,span+0.35),dark);
        beam.position.set(x,ty,z); beam.castShadow=true; ctx.scene.add(beam);}
      seg(x,0.35,z-span/2,x,top-0.15,z+span/2,0.03,dark); // 柱间斜撑
    }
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

    if(ws.id==='raw'){ // 液体：后侧双主管（供奶/转序）+ 支管对准各设备接口 + 输送泵串在主管上
      // 接口实测：奶仓底出口管中心(-9,0~0.9,-3)；巴杀背侧口 x-2.28/0.18,y0.65,z-4.03..-3.53；
      // 均质入口(8.25,0.65,z-2.5..-1.8)前侧、出口(8.25,1.6,z-4.2..-3.5)后侧。
      const zA=-4.65,zB=-5.2,y=0.95; // A 供奶主管（奶仓→泵→巴杀入） B 转序主管（巴杀出→均质入）
      pipe([[-9,y,zA],[0.18,y,zA]],0.11,{band:0x7d8f96});                    // 供奶主管
      pipe([[0.18,0.65,zB],[9.7,0.65,zB],[9.7,0.65,-1.8],[8.25,0.65,-1.8]],0.1,{band:0x6d8577});
      // 转序主管东端绕均质东侧（x9.7 在柱塞 x8.83 以东）向前接入口，不穿设备
      pipe([[-9,0.45,-3.05],[-9,0.45,zA],[-9,y,zA]],0.11);                   // 奶仓底出口→供奶主管
      flange(-9,0.45,-3.18,'z',0.11); valve(-9,0.45,-4.0);
      pipe([[-2.28,y,zA],[-2.28,0.65,zA],[-2.28,0.65,-3.9]],0.09);           // 巴杀入口（背侧下口）
      flange(-2.28,0.65,-3.95,'z',0.09); valve(-2.28,0.65,-4.3);
      pipe([[0.18,0.65,-3.9],[0.18,0.65,zB]],0.09);                          // 巴杀出口→转序主管（从供奶主管下方穿过，净距 0.1）
      flange(0.18,0.65,-3.95,'z',0.09);
      flange(8.3,0.65,-1.8,'x',0.1); valve(9.7,0.65,-2.6);
      // 均质出口→去发酵：后出、跨双主管上方（y1.6 对主管 y0.95 净距 0.5）后沿后墙东行，端部盲法兰+标识
      pipe([[8.25,1.6,-3.7],[8.25,1.6,-5.85],[13.6,1.6,-5.85]],0.1,{band:0x6d8577,cap:'end'});
      flange(8.25,1.6,-3.95,'z',0.1); valve(10.6,1.6,-5.85);
      TwinScene.label(ctx.scene,'去发酵车间',13.6,2.35,-5.85,1.9);
      for(const px of[-7,-3.4,2.6,5.6])support(px,zA,y-0.2,'z',0.6);        // 供奶主管落地支架
      for(const px of[-1.4,3.6,7.2])support(px,zB,0.46,'z',0.6);            // 转序主管落地支架（错开柱位）
      support(9.7,-3.4,0.45,'x',0.7); support(11.2,-5.85,1.41,'z',0.7); support(13.2,-5.85,1.41,'z',0.7);
      valve(-6.2,y,zA); valve(4.2,0.65,zB);
      // 输送泵机组串在供奶主管上：蜗壳中心与主管同高同轴，电机在前侧，底座落地
      const pump=new THREE.Group();
      const vol=new THREE.Mesh(new THREE.CylinderGeometry(0.34,0.34,0.38,20),
        new THREE.MeshStandardMaterial({color:0x2f5d8a,roughness:0.45,metalness:0.4}));
      vol.rotation.z=Math.PI/2; vol.position.y=y; vol.castShadow=true; pump.add(vol);
      const mot=new THREE.Mesh(new THREE.CylinderGeometry(0.25,0.25,0.72,16),dark);
      mot.rotation.x=Math.PI/2; mot.position.set(0,y,0.58); mot.castShadow=true; pump.add(mot);
      const skid=new THREE.Mesh(new THREE.BoxGeometry(0.95,0.14,1.55),dark); skid.position.set(0,0.07,0.25); pump.add(skid);
      for(const dx of[-0.32,0.32]){const leg=new THREE.Mesh(new THREE.BoxGeometry(0.12,y-0.3,0.12),dark);
        leg.position.set(dx,(y-0.16)/2,0); pump.add(leg);}
      pump.position.set(-5.2,0,zA); ctx.scene.add(pump);
      flange(-5.45,y,zA,'x',0.11); flange(-4.95,y,zA,'x',0.11);
      ringFlow(-8.6,-0.2,y,zA,'SIL01',0xdfe9ee,0.145);
      ringFlow(0.6,9.4,0.65,zB,'PAS01',0xdfe9ee,0.135);
      TwinScene.label(ctx.scene,'原料输送管道（液体）',3.4,2.15,zA,2.6);
    }
    if(ws.id==='fermentation'){ // 六罐双排：产品主管贴罐前低位、CIP 供/回成对高架、冷却器高架跨接
      // 接口实测：罐底出口阀中心(fx,0.62,罐z+0.71)朝前；罐顶进口阀(fx-0.6,4.15,罐z+0.18)；
      // CIP 撬 x4.4..9.6,z-5.29..-3.51；板式冷却器撬 x5.75..8.65,z1.15..2.65,板片组西端 x6.3。
      const fx=[-11,-6,-1];
      // 产品主管：后排 z-3.05 / 前排 z3.55（贴罐前设备带，不占通道、不横穿黄线）
      pipe([[-12.4,0.62,-3.05],[4.6,0.62,-3.05]],0.11,{band:0x8a7f63,cap:'start'});
      pipe([[-12.4,0.62,3.55],[4.6,0.62,3.55]],0.11,{band:0x8a7f63,cap:'start'});
      for(const x of fx){
        pipe([[x,0.62,-3.72],[x,0.62,-3.05]],0.09); flange(x,0.62,-3.66,'z',0.09); valve(x,0.62,-3.3);
        pipe([[x,0.62,2.58],[x,0.62,3.55]],0.09);  flange(x,0.62,2.64,'z',0.09);  valve(x,0.62,3.15);}
      for(const px of[-9.5,-4.5,0.5,3.6]){support(px,-3.05,0.42,'z',0.65);support(px,3.55,0.42,'z',0.65);}
      // 双排汇合 + 高架跨接冷却器：东端立管升至 y3.4 跨过中间通道（净高 3.4，不低空横穿）
      pipe([[4.6,0.62,3.55],[4.6,3.4,3.55],[4.6,3.4,1.9],[5.85,3.4,1.9],[5.85,1.35,1.9],[6.42,1.35,1.9]],0.1,{band:0x8a7f63});
      pipe([[4.6,0.62,-3.05],[4.6,3.4,-3.05],[4.6,3.4,1.9]],0.1);            // 后排主管升管汇入跨接管
      flange(6.36,1.35,1.9,'x',0.1); valve(5.85,2.2,1.9,'y');
      support(4.6,0.4,3.21,'x',0.7); support(5.55,1.9,1.16,'x',0.9);         // 跨接管落地柱 + 冷却器进管支架
      // 板式冷却器撬（密度+工艺：发酵液冷却）进出口法兰对准管线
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
      TwinScene.label(ctx.scene,'板式冷却器',7.2,2.5,1.9,1.8);
      // 冷却器出口→去灌装：东出后沿设备带东行，盲法兰+标识（不悬空断头）
      pipe([[8.12,1.35,1.9],[10.4,1.35,1.9],[10.4,0.62,1.9],[13.2,0.62,1.9]],0.1,{band:0x8a7f63,cap:'end'});
      flange(8.18,1.35,1.9,'x',0.1); valve(9.4,1.35,1.9);
      support(10.4,1.9,0.42,'z',0.65); support(12.4,1.9,0.42,'z',0.65);
      TwinScene.label(ctx.scene,'去灌装车间',13.2,1.5,1.9,1.9);
      // CIP 供/回成对高架：供 y4.15 / 回 y4.5 同 z 并行，后排贴后墙 z-6.9、前排 z4.35，西端绕行连通
      const cipBand=0x4d7d8a;
      for(const yy of [4.15,4.5]){
        pipe([[-14.2,yy,-6.9],[4.25,yy,-6.9]],0.08,{band:cipBand});           // 后排 CIP 主管
        pipe([[-14.2,yy,4.35],[3.4,yy,4.35]],0.08,{band:cipBand,cap:'end'}); // 前排 CIP 主管
        pipe([[-14.2,yy,4.35],[-14.2,yy,-6.9]],0.08,{band:cipBand});}         // 西端绕行（避开罐梯/平台）
      // CIP 撬西侧立管对：底端弯入撬内管路（法兰对撬面），顶端接后排主管东端
      pipe([[4.25,4.15,-6.9],[4.25,4.15,-4.95],[4.25,0.85,-4.95],[4.78,0.85,-4.95]],0.08,{band:cipBand});
      pipe([[4.25,4.5,-6.9],[4.25,4.5,-4.55],[4.25,1.18,-4.55],[4.78,1.18,-4.55]],0.08,{band:cipBand});
      flange(4.55,0.85,-4.95,'x',0.08); flange(4.55,1.18,-4.55,'x',0.08);
      valve(4.25,2.6,-4.95,'y'); valve(4.25,2.6,-4.55,'y');
      // 每罐 CIP 支管对：供→罐顶进口阀，回→罐顶回液口，阀门+法兰齐全
      for(const x of fx){
        pipe([[x-0.6,4.15,-6.9],[x-0.6,4.15,-4.32]],0.06); flange(x-0.6,4.15,-4.38,'z',0.06); valve(x-0.6,4.15,-6.2);
        pipe([[x-0.15,4.5,-6.9],[x-0.15,4.5,-4.4],[x-0.15,4.02,-4.4]],0.06); flange(x-0.15,4.08,-4.4,'y',0.06);
        pipe([[x-0.6,4.15,4.35],[x-0.6,4.15,2.16]],0.06); flange(x-0.6,4.15,2.22,'z',0.06); valve(x-0.6,4.15,3.7);
        pipe([[x-0.15,4.5,4.35],[x-0.15,4.5,1.9],[x-0.15,4.02,1.9]],0.06); flange(x-0.15,4.08,1.9,'y',0.06);}
      for(const px of[-9,-4,1]){rackSupport(px,-6.9,[3.98,4.33],0.55);rackSupport(px,4.35,[3.98,4.33],0.55);}
      rackSupport(-14.2,-1.2,[3.98,4.33],0.55); rackSupport(-14.2,-5.2,[3.98,4.33],0.55);
      ringFlow(-12,4.0,0.62,-3.05,'FER01',0xf0e6d2,0.145);
      ringFlow(-12,4.0,0.62,3.55,'FER04',0xf0e6d2,0.145);
      ringFlow(3.8,-13.6,4.15,-6.9,'CIP01',0x7fb3d5,0.11);
      TwinScene.label(ctx.scene,'发酵液主管 · CIP供/回管（成对高架）',-6,5.35,-6.9,3.1);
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
    if(ws.id==='utility'){ // 公用工程管廊：双层六管（钢色+介质色带）+ 支管下接各设备接口（无杯子线）
      // 接口实测：CIP 热水罐顶(-11,2.88,-3.25)；锅炉蒸汽口(-3.9,3.65,-3)；空压储气罐顶(5.85,2.22,-3)；
      // 冷水机机身后侧(9.3/10.7,1.65,-3.88)；冷却塔(14.8,-6.5)塔体顶 y2.8。
      const tiers=[ // [y,z,bandColor,label,labelX]
        [3.95,-6.1,0x9a5a34,'蒸汽',-9],[3.95,-5.7,0x4a7296,'压缩空气',-1.5],[3.95,-5.3,0x4d7d8a,'CIP供',7],
        [3.5,-6.1,0x7a6a58,'冷凝水回',-9],[3.5,-5.7,0x4d7d68,'冷水供',-1.5],[3.5,-5.3,0x5d7d8a,'CIP回',7]];
      for(const[y,z,c]of tiers)pipe([[-13.8,y,z],[12.5,y,z]],0.1,{band:c,cap:'both'});
      for(const px of[-12.5,-6.5,0,6.5,12.2])rackSupport(px,-5.7,[3.35,3.8],1.15);
      // CIP 供/回成对支管：管廊下弯→并行南行→双落管进热水罐顶（阀门+法兰+落地支架）
      pipe([[-11.0,3.95,-5.3],[-11.0,3.7,-5.3],[-11.0,3.7,-3.25],[-11.0,2.92,-3.25]],0.08,{band:0x4d7d8a});
      pipe([[-10.55,3.5,-5.3],[-10.55,3.7,-5.3],[-10.55,3.7,-3.25],[-10.55,2.92,-3.25]],0.08,{band:0x5d7d8a});
      flange(-11.0,3.0,-3.25,'y',0.08); flange(-10.55,3.0,-3.25,'y',0.08);
      valve(-11.0,3.7,-4.4); valve(-10.55,3.7,-4.4);
      support(-10.78,-4.35,3.53,'x',0.85);
      // 锅炉蒸汽上管廊 + 冷凝水回管成对（回管从炉体后侧下部引出，沿后排升管入回管）
      pipe([[-3.9,3.62,-3],[-3.9,4.35,-3],[-3.9,4.35,-6.1],[-3.9,3.95,-6.1]],0.11,{band:0x9a5a34}); // 高跨空压/CIP管入蒸汽排
      flange(-3.9,3.68,-3,'y',0.11); valve(-3.9,4.35,-4.6);
      pipe([[-3.05,1.2,-4.22],[-3.05,1.2,-6.1],[-3.05,3.5,-6.1]],0.07,{band:0x7a6a58});
      flange(-3.05,1.2,-4.3,'z',0.07); support(-3.05,-5.2,1.03,'x',0.6);
      // 空压储气罐顶上管廊（高跨 CIP 供管）
      pipe([[5.85,2.2,-3],[5.85,4.35,-3],[5.85,4.35,-5.7],[5.85,3.95,-5.7]],0.09,{band:0x4a7296});
      flange(5.85,2.3,-3,'y',0.09); valve(5.85,4.35,-4.4);
      support(5.85,-4.35,4.18,'x',0.6);
      // 冷水机冷水供/回成对：机身后侧双口→北行→升管入管廊下层（供管层间穿行、回管高跨上层）
      pipe([[9.3,1.65,-3.85],[9.3,1.65,-4.85],[9.3,3.72,-4.85],[9.3,3.72,-5.7],[9.3,3.5,-5.7]],0.09,{band:0x4d7d68});
      pipe([[10.7,1.65,-3.85],[10.7,1.65,-4.85],[10.7,4.35,-4.85],[10.7,4.35,-6.1],[10.7,3.5,-6.1]],0.09,{band:0x5d7d68});
      flange(9.3,1.65,-3.92,'z',0.09); flange(10.7,1.65,-3.92,'z',0.09);
      valve(9.3,1.65,-4.4); valve(10.7,1.65,-4.4);
      support(10.0,-4.85,1.48,'x',1.9);
      ringFlow(-12.5,12,3.95,-6.1,'BOI01',0xd8b490,0.135);
      ringFlow(5.6,12,3.95,-5.7,'AIR01',0xa9c4d8,0.125);
      ringFlow(-10.8,12,3.95,-5.3,'CIP01',0x7fb3d5,0.125);
      tiers.forEach(([y,z,c,label,lx],i)=>TwinScene.label(ctx.scene,label,lx+(i>2?3.5:0),i>2?2.92:4.62,i>2?-4.95:-5.7,1.55)); // 下层标签错位下挂不重叠
      TwinScene.label(ctx.scene,'公用工程管廊',0,5.6,-5.7,2.6);
      // 冷却塔（密度：冷水系统配套，后排东侧）冷水管东延→北折→落入塔体顶边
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
      pipe([[12.5,3.5,-5.7],[14.0,3.5,-5.7],[14.0,3.5,-6.5],[14.0,2.86,-6.5]],0.09,{band:0x4d7d68});
      flange(14.0,2.94,-6.5,'y',0.09); support(13.4,-5.7,3.32,'z',0.6);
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
