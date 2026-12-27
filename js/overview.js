// 工厂总览：按酸奶工厂工艺流向排布的模拟厂区（非真实厂区布局）。
// 原料接收/奶仓 → 发酵 → 灌装 → 成品冷库 → 装卸发货；CIP/动力站就近供发酵灌装，
// 环厂道路、围墙大门、停车与绿化按真实厂区习惯。点击车间悬浮框或建筑进入车间页。
(async function(){
  const badge=document.getElementById('dataBadge'), status=document.getElementById('status');
  const ctx=TwinScene.create(document.getElementById('app'),
    {camera:[50,42,62],target:[-2,0,-3],width:108,depth:70,outdoor:true});
  const S=ctx.scene;
  // ---- 共享材质（原配方脏色低饱和）----
  const MAT={};
  function mat(color,rough=0.85,metal=0.15){
    const k=color+'/'+rough+'/'+metal;
    if(!MAT[k])MAT[k]=new THREE.MeshStandardMaterial({color,roughness:rough,metalness:metal,envMapIntensity:0.4});
    return MAT[k];
  }
  const wallTex=(()=>{const c=document.createElement('canvas');c.width=c.height=256;const g=c.getContext('2d');
    g.fillStyle='#a7b0b4';g.fillRect(0,0,256,256);
    for(let x=0;x<256;x+=21){g.fillStyle='rgba(88,100,108,0.4)';g.fillRect(x,0,2,256);
      g.fillStyle='rgba(255,255,255,0.14)';g.fillRect(x+3,0,4,256);}
    for(let i=0;i<2600;i++){g.fillStyle=`rgba(70,80,86,${Math.random()*0.09})`;
      g.fillRect(Math.random()*256,Math.random()*256,2,2);}
    const gr=g.createLinearGradient(0,200,0,256);gr.addColorStop(0,'rgba(70,78,84,0)');gr.addColorStop(1,'rgba(70,78,84,0.45)');
    g.fillStyle=gr;g.fillRect(0,200,256,56);
    const t=new THREE.CanvasTexture(c);t.wrapS=t.wrapT=THREE.RepeatWrapping;t.colorSpace=THREE.SRGBColorSpace;return t;})();
  function wallMat(repX){const t=wallTex.clone();t.needsUpdate=true;t.repeat.set(repX,1);
    return new THREE.MeshStandardMaterial({map:t,roughness:0.82,metalness:0.18,envMapIntensity:0.4});}
  function box(w,h,d,color,x,y,z,opts={}){
    const m=new THREE.Mesh(new THREE.BoxGeometry(w,h,d),opts.material||mat(color,opts.rough,opts.metal));
    m.position.set(x,y,z); if(opts.ry)m.rotation.y=opts.ry; if(opts.rx)m.rotation.x=opts.rx; if(opts.rz)m.rotation.z=opts.rz;
    m.castShadow=opts.cast!==false; m.receiveShadow=true;
    if(opts.ws)m.userData.workshopId=opts.ws;
    S.add(m); return m;
  }
  function cyl(rt,rb,h,color,x,y,z,opts={}){
    const m=new THREE.Mesh(new THREE.CylinderGeometry(rt,rb,h,opts.seg||20),opts.material||mat(color,opts.rough,opts.metal));
    m.position.set(x,y,z); if(opts.rz)m.rotation.z=opts.rz; if(opts.rx)m.rotation.x=opts.rx;
    m.castShadow=true; m.receiveShadow=true; if(opts.ws)m.userData.workshopId=opts.ws; S.add(m); return m;
  }
  function band(x,z,w,d,color,y=0.02){const m=TwinScene.band(S,x,z,w,d,color);m.position.y=y;return m;}
  function sign(text,x,y,z,w=7,bg='#2e4a5a'){
    const c=document.createElement('canvas');c.width=512;c.height=80;const g=c.getContext('2d');
    g.fillStyle=bg;g.fillRect(0,0,512,80);g.fillStyle='#e8eef2';g.font='600 40px sans-serif';
    g.textAlign='center';g.fillText(text,256,54);
    const t=new THREE.CanvasTexture(c);t.colorSpace=THREE.SRGBColorSpace;
    const m=new THREE.Mesh(new THREE.PlaneGeometry(w,w*80/512),
      new THREE.MeshStandardMaterial({map:t,roughness:0.6,metalness:0.1}));
    m.position.set(x,y,z);S.add(m);return m;
  }

  // ---- 地面分区：混凝土硬化 + 绿化带 ----
  band(0,0,108,70,0x7d858a,0.005);                       // 全厂硬化底
  band(0,-16,104,30,0x848d92,0.01);                      // 生产区混凝土
  band(0,26.5,104,7,0x4a6b45,0.015);                     // 南侧绿化
  band(-50,0,5,62,0x4a6b45,0.015); band(50,0,5,62,0x4a6b45,0.015);
  band(0,-32.5,104,4,0x4a6b45,0.015);                    // 北侧绿化
  for(let x=-48;x<=48;x+=8)band(x,-16,0.14,30,0x6d767c,0.02);   // 伸缩缝
  for(let z=-28;z<=-4;z+=8)band(0,z,104,0.14,0x6d767c,0.02);

  // ---- 环厂道路 + 标线 ----
  function road(x,z,w,d){
    band(x,z,w,d,0x3a4046,0.03);
    const horiz=w>d, len=horiz?w:d;
    for(let t=-len/2+2;t<len/2-1;t+=4)
      band(horiz?x+t:x,horiz?z:z+t,horiz?2:0.22,horiz?0.22:2,0xd8d5c8,0.045);
  }
  road(0,14,100,6);            // 南侧主路（大门进厂）
  road(0,-2,100,5);            // 生产区前道路/装卸坪前
  road(-44,6,5,22); road(44,6,5,22);   // 东西连接路
  road(0,21,14,8);             // 大门引道
  // 斑马线
  for(let i=0;i<5;i++)band(-2.4+i*1.2,17.6,0.7,2.2,0xd8d5c8,0.045);

  // ---- 厂房建筑（带屋面设备/窗带/卷帘门/标识/月台）----
  function hall(x,z,w,d,h,name,ws,opts={}){
    const g={ws};
    box(w+0.6,0.6,d+0.6,0x6e7a81,x,0.3,z,g);                                   // 勒脚
    const body=box(w,h,d,0,x,h/2+0.4,z,{...g,material:wallMat(Math.round(w/3))});
    box(w+0.7,0.45,d+0.7,0x59666f,x,h+0.6,z,{...g,rough:0.7,metal:0.3});       // 屋面压顶
    box(w*0.92,0.3,1.4,0x4d5b66,x,h+0.95,z,{...g,rough:0.7,metal:0.3});        // 屋脊
    for(let i=0;i<Math.max(2,w/6|0);i++){                                      // 采光带
      const lx=x-w/2+3+i*(w-6)/Math.max(1,(w/6|0)-1||1);
      box(2.6,0.16,d*0.55,0x8fa5ae,lx,h+0.86,z,{...g,rough:0.35,metal:0.4});}
    const vents=Math.max(2,w/7|0);
    for(let i=0;i<vents;i++){const vx=x-w/2+3.5+i*(w-7)/Math.max(1,vents-1);   // 屋顶风机
      cyl(0.5,0.62,0.85,0x7c8a93,vx,h+1.2,z-d/4,{...g,rough:0.55,metal:0.5});
      cyl(0.68,0.68,0.14,0x66727b,vx,h+1.68,z-d/4,{...g,rough:0.55,metal:0.5});}
    box(3.2,1.1,2.2,0x8b979e,x+w/4,h+1.35,z+d/5,{...g,rough:0.6,metal:0.4});   // 屋面空调机组
    box(2.2,0.9,1.8,0x7e8a91,x-w/4,h+1.25,z+d/5,{...g,rough:0.6,metal:0.4});
    // 南立面窗带 + 竖框
    box(w*0.62,1.15,0.14,0x2f3f4a,x+w*0.1,h-1.5,z+d/2+0.05,{...g,rough:0.3,metal:0.45});
    for(let i=0;i<=10;i++)box(0.09,1.15,0.06,0x9aa6ac,x+w*0.1-w*0.31+i*w*0.062,h-1.5,z+d/2+0.14,{...g,cast:false});
    // 卷帘门 + 月台
    const doors=opts.doors||2;
    for(let i=0;i<doors;i++){
      const dx=x-w/2+3.2+i*5.4;
      box(3.6,3.4,0.16,0x77838b,dx,2.1,z+d/2+0.06,{...g,rough:0.6,metal:0.45});
      for(let k=0;k<6;k++)box(3.6,0.07,0.05,0x5c686f,dx,0.7+k*0.55,z+d/2+0.16,{...g,cast:false});
      box(4.4,0.9,1.8,0x757f86,dx,0.45,z+d/2+1.0,g);                            // 装卸月台
      box(0.5,0.5,0.25,0x3c454c,dx-1.2,0.95,z+d/2+1.95,g);                     // 防撞垫
      box(0.5,0.5,0.25,0x3c454c,dx+1.2,0.95,z+d/2+1.95,g);
    }
    box(4.6,0.18,2.0,0x5d6d79,x-w/2+3.2+(doors-1)*2.7,4.15,z+d/2+1.0,{...g,rough:0.6,metal:0.4}); // 雨棚
    box(1.1,2.3,0.14,0x46545e,x+w/2-1.6,1.55,z+d/2+0.06,g);                    // 人员门
    box(2.4,0.16,1.2,0x5d6d79,x+w/2-1.6,2.85,z+d/2+0.6,g);
    box(w*0.96,0.55,0.1,0x3d6a8a,x,h-2.45,z+d/2+0.08,{...g,rough:0.5,metal:0.3}); // 蓝白厂房色带（公开工厂风格参考）
    for(let i=0;i<Math.max(2,w/5|0);i++){const sx=x-w/2+3+i*(w-6)/Math.max(1,(w/5|0)-1||1); // 屋顶光伏（绿色工厂公开做法）
      box(3.4,0.1,2.4,0x274b63,sx,h+1.25,z-d/4,{...g,rough:0.3,metal:0.5,rx:-0.32});}
    if(name)sign(name,x,h-0.55,z+d/2+0.12,Math.min(9,w*0.45));
    return body;
  }

  // 工艺流向（西→东）：原料/奶仓 → 发酵 → 灌装 → 冷库 → 装卸
  hall(-15,-17,20,15,7.5,'发酵车间','fermentation',{doors:2});
  hall(8,-17,22,15,7.5,'灌装车间','filling',{doors:3});
  hall(32,-17,18,15,8.5,'成品冷库 2–6℃','coldstore',{doors:3});
  // 车间状态灯（汇总该车间设备状态：有报警红、有停机灰、有维护蓝、待机黄、全运行绿）
  const hallBeacons={};
  [['raw',-27],['fermentation',-6.5],['filling',17.5],['coldstore',40],['utility',-20]].forEach(([id,bx])=>{
    const m=new THREE.MeshStandardMaterial({color:0x52c41a,emissive:0x52c41a,emissiveIntensity:1,roughness:0.4});
    const pole=new THREE.Mesh(new THREE.CylinderGeometry(0.07,0.07,3.4,8),
      new THREE.MeshStandardMaterial({color:0x59666f,roughness:0.6,metalness:0.5}));
    pole.position.set(bx,1.7,id==='utility'?11.2:-8.6); pole.castShadow=true; S.add(pole);
    const lamp=new THREE.Mesh(new THREE.SphereGeometry(0.34,18,14),m);
    lamp.position.set(bx,3.65,id==='utility'?11.2:-8.6); lamp.userData.workshopId=id; S.add(lamp);
    hallBeacons[id]=m;
  });
  ctx.onFrame(t=>{
    for(const ws of WORKSHOPS){
      const sum=PointRegistry.workshopSummary(ws.id);
      const st=sum.alarm?'alarm':sum.running?'running':sum.maintenance?'maintenance':sum.standby?'standby':'stopped';
      const meta=PointRegistry.STATES[st], m=hallBeacons[ws.id];
      m.color.set(meta.color); m.emissive.set(meta.color);
      m.emissiveIntensity=st==='alarm'?(Math.sin(t*7)>0?1.8:0.2):1;
    }
  });


  // ---- 问题指示箭头：报警红/待机黄，上下跳动指向车间 + 屋顶脉冲圈 ----
  const WS_ANCHOR={raw:[-36,12.6,-17],fermentation:[-15,12.9,-17],filling:[8,12.9,-17],
    coldstore:[32,13.9,-17],utility:[-30,10.6,5.5]};
  const wsArrows={};
  for(const ws of WORKSHOPS){
    const [ax,ay,az]=WS_ANCHOR[ws.id];
    const g=new THREE.Group(); g.position.set(ax,ay-1.6,az); g.visible=false;
    const m=new THREE.MeshStandardMaterial({color:0xff4d4f,emissive:0xff4d4f,emissiveIntensity:0.9,roughness:0.4,transparent:true,opacity:0.95});
    const cone=new THREE.Mesh(new THREE.ConeGeometry(1.55,3.4,20),m);
    cone.rotation.z=Math.PI; cone.position.y=0; g.add(cone);           // 锥尖朝下指向车间
    const shaft=new THREE.Mesh(new THREE.CylinderGeometry(0.55,0.55,2.2,14),m);
    shaft.position.y=2.7; g.add(shaft);
    const ring=new THREE.Mesh(new THREE.RingGeometry(2.6,3.3,40),
      new THREE.MeshBasicMaterial({color:0xff4d4f,transparent:true,opacity:0.75,side:THREE.DoubleSide,depthWrite:false}));
    ring.rotation.x=-Math.PI/2; ring.position.set(ax,ay-3.4,az); ring.visible=false; S.add(ring);
    S.add(g); wsArrows[ws.id]={g,m,ring,baseY:ay-1.6,sev:null};
  }
  function wsSeverity(wsId){ // 报警优先；无运行且有待机才算待机问题；数据未连接（无点位值）不亮箭头防误报
    const sum=PointRegistry.workshopSummary(wsId);
    const hasData=PointRegistry.allPoints().some(p=>p.value!=null);
    return {sum,sev:!hasData?null:sum.alarm?'alarm':(!sum.running&&sum.standby)?'standby':null};
  }
  ctx.onFrame(t=>{
    for(const ws of WORKSHOPS){
      const a=wsArrows[ws.id]; if(!a.sev){a.g.visible=false;a.ring.visible=false;continue;}
      a.g.visible=true; a.ring.visible=true;
      a.g.position.y=a.baseY+Math.sin(t*4.2)*0.55;                       // 箭头上下跳动
      const k=(t*0.9)%1; a.ring.scale.setScalar(1+k*1.6); a.ring.material.opacity=0.75*(1-k); // 脉冲扩散
    }
  });

  // ---- 原料接收 + 奶仓群（西侧）----
  band(-38,-17,17,19,0x7a8389,0.025);
  hall(-41,-23,11,7,5,'原料预处理','raw',{doors:1});
  [-34.5,-30.5].forEach((tx,i)=>{ [-19,-13.5].forEach(tz=>{                     // 不锈钢奶仓 x4
    cyl(1.7,1.7,7.5,0xb9c2c6,tx,4.15,tz,{rough:0.34,metal:0.92});
    cyl(0.25,1.7,1.1,0xaab4b9,tx,8.45,tz,{rough:0.34,metal:0.92});
    cyl(1.78,1.78,0.35,0x8d979d,tx,0.55,tz,{rough:0.6,metal:0.6});
    box(0.08,7.2,0.08,0x6e7a81,tx+1.85,3.9,tz,{metal:0.5});                    // 爬梯
    for(let k=0;k<9;k++)box(0.4,0.05,0.05,0x6e7a81,tx+1.85,0.8+k*0.8,tz,{cast:false});
  });});

  // ---- CIP / 动力站（西南，就近供发酵灌装）----
  hall(-30,5.5,17,9,5.5,'CIP · 动力站','utility',{doors:2});
  [-37.5,-34.5].forEach(tx=>{                                                  // 冷却塔
    cyl(1.5,1.8,3.4,0x9aa6ac,tx,1.7,-1.5,{rough:0.7,metal:0.3});
    cyl(1.25,1.25,0.5,0x59666f,tx,3.65,-1.5,{rough:0.7,metal:0.3});});
  cyl(0.55,0.75,11,0x8d979d,-20.5,5.5,3,{rough:0.6,metal:0.5});                // 锅炉烟囱
  cyl(0.58,0.58,0.8,0x9a6a4a,-20.5,10.6,3,{rough:0.6,metal:0.4});
  [-24,-20.8].forEach(tx=>{                                                    // 卧式储罐
    const t=cyl(1.15,1.15,4.6,0xaab4b9,tx,1.5,8.6,{rough:0.4,metal:0.8}); t.rotation.z=Math.PI/2;
    box(0.5,0.7,1.6,0x6e7a81,tx-1.4,0.35,8.6); box(0.5,0.7,1.6,0x6e7a81,tx+1.4,0.35,8.6);});

  // ---- 办公质检楼（东南）+ 停车场 ----
  hall(41.5,7.5,13,7,4.6,'办公 · 质检',null,{doors:1});
  for(let r=0;r<2;r++)for(let i=0;i<8;i++){                                    // 停车位标线
    const px=11+i*3.1,pz=6.5+r*4.6;
    band(px,pz,0.14,4.2,0xd8d5c8,0.045); band(px+2.8,pz,0.14,4.2,0xd8d5c8,0.045);}

  // ---- 装卸区货车（冷库/灌装月台前）----
  
  // 车辆 GLB（Blender 参数化自建，真实比例/色彩）：货车装卸、汽车停车场
  (async()=>{ try{ // 车辆异步并行加载，不阻塞卡片与数据
    await Promise.all([
      ...[[25.5,-4.6],[32.5,-4.6],[2.5,-4.6],[-18,14]].map(([x,z])=>
        TwinScene.placeDevice(S,{id:'TRUCK',glb:'truck.glb',x,z,rotY:Math.PI/2})),
      ...[[12.4,6.5],[15.5,11.1],[12.4,11.1],[27.9,11.1]].map(([x,z])=>
        TwinScene.placeDevice(S,{id:'CAR',glb:'car.glb',x,z,rotY:Math.PI/2})),
    ]);
  }catch(e){console.warn('车辆模型加载失败',e);} })();
  // 托盘堆（装卸坪）
  [[20,-6],[21.4,-6],[20.7,-4.8],[-8,-6]].forEach(([px,pz])=>{
    box(1.3,0.16,1.3,0x9a7f56,px,0.12,pz,{rough:0.95});
    box(1.15,0.85,1.15,0xb9b2a2,px,0.62,pz,{rough:0.95});});

  // ---- 管廊：动力站 → 发酵/灌装，奶仓 → 发酵（横平竖直、支架落地、端部入墙法兰）----
  function pipeSeg(x1,z1,x2,z2,h,r,color){ // 轴对齐管段（钢色为主，色带另加）
    const len=Math.hypot(x2-x1,z2-z1);
    const p=cyl(r,r,len,color,(x1+x2)/2,h,(z1+z2)/2,{rough:0.42,metal:0.75,seg:10});
    if(x1!==x2)p.rotation.z=Math.PI/2; else p.rotation.x=Math.PI/2;
    return p;}
  function pipeRack(pts,h=4.6,cap='both'){ // 折线管廊：三管并行（钢色+两介质色），支架避开道路段由调用方选点
    const offs=[[-0.45,0x9fb0b8,0.16],[0,0x8a6a52,0.13],[0.45,0x6d8a96,0.13]];
    for(let i=0;i<pts.length-1;i++){
      const [x1,z1]=pts[i],[x2,z2]=pts[i+1], horiz=z1===z2;
      for(const[off,c,r]of offs)
        pipeSeg(horiz?x1:x1+off,horiz?z1+off:z1,horiz?x2:x2+off,horiz?z2+off:z2,h+0.35,r,c);
      const len=Math.hypot(x2-x1,z2-z1), n=Math.max(1,Math.round(len/7));
      for(let k=0;k<=n;k++){const px=x1+(x2-x1)*k/n,pz=z1+(z2-z1)*k/n;
        if(k===0&&i>0)continue; // 折点支架只立一次
        box(0.28,h,0.28,0x6e7a81,px,h/2,pz,{metal:0.5});
        box(horiz?0.28:1.5,0.22,horiz?1.5:0.28,0x6e7a81,px,h+0.11,pz,{metal:0.5});
        box(0.7,0.18,0.7,0x5d686f,px,0.09,pz,{metal:0.4});}}
    for(const [ex,ez] of (cap==='start'?[pts[0]]:cap==='end'?[pts[pts.length-1]]:[pts[0],pts[pts.length-1]])) // 端部入墙法兰盘
      for(const[off,,r]of offs){const horiz=(ex===pts[0][0]&&ez===pts[0][1])?pts[0][1]===pts[1][1]:pts[pts.length-1][1]===pts[pts.length-2][1];
        const f=cyl(r+0.09,r+0.09,0.14,0x8d979d,ex+(horiz?0:off),h+0.35,ez+(horiz?off:0),{rough:0.45,metal:0.7,seg:12});
        if(horiz)f.rotation.z=Math.PI/2; else f.rotation.x=Math.PI/2;}
  }
  pipeRack([[-30,1],[-30,-7.3],[8,-7.3]],4.6,'start'); // 动力站北墙出 → 楼前管廊（避月台/状态灯杆）
  pipeSeg(-15,-7.3,-15,-9.5,4.95,0.14,0x9fb0b8);      // 入发酵车间南墙
  pipeSeg(8,-7.3,8,-9.5,4.95,0.14,0x9fb0b8);          // 入灌装车间南墙
  pipeRack([[-30.5,-16.25],[-25,-16.25]],5.2,'end');        // 奶仓群 → 发酵车间西墙
  pipeSeg(-30.5,-17.3,-30.5,-16.25,5.55,0.13,0x9fb0b8); // 东排奶仓支管汇入
  pipeSeg(-30.5,-15.2,-30.5,-16.25,5.55,0.13,0x9fb0b8);

  // ---- 围墙 + 大门 + 门卫 ----
  const fenceMat=new THREE.MeshStandardMaterial({color:0x8d979d,roughness:0.7,metalness:0.5,transparent:true,opacity:0.35,side:THREE.DoubleSide});
  function fence(x,z,len,ry){
    const m=new THREE.Mesh(new THREE.PlaneGeometry(len,2.1),fenceMat);
    m.position.set(x,1.25,z); m.rotation.y=ry; S.add(m);
    const n=Math.round(len/6);
    for(let i=0;i<=n;i++){const t=-len/2+len*i/n;
      box(0.14,2.4,0.14,0x66727b,x+Math.cos(ry)*t,1.2,z-Math.sin(ry)*t,{metal:0.5});}
    box(len,0.1,0.1,0x66727b,x,2.32,z,{metal:0.5,ry});
  }
  fence(0,-30,100,0); fence(-50,0,60,Math.PI/2); fence(50,0,60,Math.PI/2);
  fence(-29,25,42,0); fence(29,25,42,0);                                       // 南墙留大门缺口
  box(7.6,2.0,0.16,0x5d6d79,-4.2,1.15,25,{metal:0.5});                        // 伸缩门（半开）
  for(let i=0;i<9;i++)box(0.09,1.9,0.09,0x9aa6ac,-7.6+i*0.85,1.15,25.12,{cast:false});
  box(3.4,2.9,3,0xa7b0b4,9.5,1.65,23.5);                                       // 门卫室
  box(3.8,0.25,3.4,0x59666f,9.5,3.25,23.5);
  box(2.6,1.0,0.12,0x2f3f4a,9.5,1.95,21.95,{rough:0.3,metal:0.4});
  sign('酸奶工厂',-11,2.6,24.8,6.5);
  sign('绿色智造 · 超洁净灌装 · 智能码垛',14,2.6,24.8,11,'#2f5d46'); // 公开风格参考，模拟布局非真实厂区
  // 路灯
  [[-36,10.6],[-12,10.6],[12,10.6],[36,10.6],[-36,-5.2],[20,-5.2]].forEach(([lx,lz])=>{
    cyl(0.09,0.12,5.6,0x59666f,lx,2.8,lz,{metal:0.6,seg:8});
    box(1.1,0.12,0.3,0x46545e,lx,5.65,lz+(lz>0?-0.4:0.4),{metal:0.5});});
  // 绿化树木/绿篱（低饱和）
  function tree(x,z,s=1){
    cyl(0.13*s,0.22*s,1.7*s,0x55463a,x,0.85*s,z,{rough:1,seg:7});
    const flat=c=>{const m=mat(c,1,0);m.flatShading=true;return m;};
    const c1=new THREE.Mesh(new THREE.IcosahedronGeometry(1.35*s,1),flat(0x46684a));
    c1.position.set(x,2.7*s,z);c1.scale.y=0.82;c1.rotation.y=x*1.7;c1.castShadow=true;S.add(c1);
    const c2=new THREE.Mesh(new THREE.IcosahedronGeometry(0.95*s,1),flat(0x527552));
    c2.position.set(x+0.75*s,3.3*s,z+0.35*s);c2.scale.y=0.8;c2.rotation.y=z*2.3;c2.castShadow=true;S.add(c2);
    const c3=new THREE.Mesh(new THREE.IcosahedronGeometry(0.8*s,1),flat(0x3f6044));
    c3.position.set(x-0.8*s,3.1*s,z-0.3*s);c3.scale.y=0.85;c3.castShadow=true;S.add(c3);
  }
  for(let x=-46;x<=46;x+=9.2){if(Math.abs(x)>8)tree(x,27.5,0.95+((x*7)%3)*0.12);}
  [-46,-46,46,46].forEach((x,i)=>tree(x,-24+i*14,1));
  for(let x=-40;x<=40;x+=10)tree(x,-32.3,0.9);
  box(26,0.75,1.1,0x40663c,-24,0.4,22.8,{rough:1}); box(26,0.75,1.1,0x40663c,26,0.4,22.8,{rough:1});
  // 工艺流向地贴箭头（原料→发酵→灌装→冷库）
  [[-27,-10.5],[-3.5,-10.5],[20,-10.5]].forEach(([ax,az])=>{
    band(ax,az,2.6,0.5,0xc39a2e,0.05);
    const tri=new THREE.Mesh(new THREE.ConeGeometry(0.62,1.3,3),mat(0xc39a2e,0.9,0));
    tri.rotation.set(-Math.PI/2,0,-Math.PI/2); tri.scale.y=0.18; tri.position.set(ax+1.8,0.06,az); S.add(tri);});

  PerfPanel.mount(ctx); const db=document.getElementById('demoAlarm'); db.hidden=false; window.GearPanel?.add(db);
  TwinScene.onPick(ctx,'workshopId',id=>location.href='workshop.html?id='+id+(new URLSearchParams(location.search).get('screen')==='1'?'&screen=1':''));
  // 悬浮框 + 报警条 + 注册表 + 数据（替代右侧卡片栏）
  const floatBox=document.getElementById('floatLabels'), alarmBar=document.getElementById('alarmBar');
  const floatEls={};
  for(const ws of WORKSHOPS){
    await PointRegistry.loadWorkshop(ws);
    const el=document.createElement('div'); el.className='float-label'; el.id='float-'+ws.id;
    el.title='点击进入'+ws.name;
    el.innerHTML=`<span class="dot"></span><span class="nm">${ws.name}</span><span class="alm"></span><br><span class="kpi">--</span><div class="arrow"></div>`;
    el.onclick=()=>location.href='workshop.html?id='+ws.id+(new URLSearchParams(location.search).get('screen')==='1'?'&screen=1':'');
    floatBox.appendChild(el); floatEls[ws.id]=el;
  }
  const kpiPick={raw:['PAS01.TT_OUT','杀菌出口'],fermentation:['FER01.TT01','罐温'],
    filling:['FIL01.QTY01','检重合格率'],coldstore:['CLD01.TT01','库温'],utility:['BOI01.PRESS','蒸汽压力']};
  const almSince=new Map();
  function alarmItems(){
    const out=[],now=Date.now();
    for(const d of PointRegistry.allDevices()){
      if(PointRegistry.deviceState(d.id)!=='alarm')continue;
      let pts=[...d.points.values()].filter(p=>p.value!=null&&(
        (/(ALARM|ESTOP)/.test(p.pointId)&&Number(p.value)>0)||
        (p.behavior==='alarm'&&p.min!=null&&p.max!=null&&(p.value<p.min||p.value>p.max))));
      if(!pts.length)pts=[...d.points.values()].filter(p=>p.behavior==='alarm').slice(0,1);
      if(!pts.length)pts=[{pointId:d.id+'.STATE',name:'设备报警状态',value:'报警',unit:'-',min:0,max:0}];
      for(const p of pts){
        if(!almSince.has(p.pointId))almSince.set(p.pointId,now);
        const sec=Math.floor((now-almSince.get(p.pointId))/1000);
        out.push({ws:d.workshopId,dev:d.id,devName:d.name,name:p.name,value:p.value,unit:p.unit,
          min:p.min,max:p.max,dur:sec<60?sec+'s':Math.floor(sec/60)+'m'+(sec%60)+'s'});
      }
    }
    for(const k of [...almSince.keys()])if(!out.some(a=>a.name&&k.endsWith(a.name)))almSince.delete(k);
    return out;
  }
  function renderKpi(){
    const band=document.getElementById('kpiBand'); if(!band)return;
    let run=0,alm=0,total=0;
    for(const ws of WORKSHOPS){const s=PointRegistry.workshopSummary(ws.id);
      run+=s.running;alm+=s.alarm;total+=Object.values(s).reduce((a,b)=>a+b,0);}
    const cold=PointRegistry.allPoints().find(p=>p.id==='CLD01.TT01');
    const qty=PointRegistry.allPoints().find(p=>p.id==='FIL01.QTY01');
    band.innerHTML=
      `<div class="kpi-card"><div class="t">运行设备</div><div class="v">${run}<small> / ${total} 台</small></div></div>`+
      `<div class="kpi-card${alm?' alarm':''}"><div class="t">报警设备</div><div class="v">${alm}<small> 台</small></div></div>`+
      `<div class="kpi-card"><div class="t">冷库温度（2–6℃）</div><div class="v">${cold&&cold.value!=null?cold.value:'--'}<small> ℃</small></div></div>`+
      `<div class="kpi-card"><div class="t">灌装检重合格率</div><div class="v">${qty&&qty.value!=null?qty.value:'--'}<small> ${qty?qty.unit:''}</small></div></div>`;
  }
  function refreshFloats(){
    const problems=[];
    for(const ws of WORKSHOPS){
      const el=floatEls[ws.id], {sum,sev}=wsSeverity(ws.id);
      const st=sev||(sum.running?'running':sum.maintenance?'maintenance':'stopped');
      el.classList.toggle('alarm',sev==='alarm');
      el.classList.toggle('standby',sev==='standby');
      el.querySelector('.dot').style.background=PointRegistry.STATES[st].color;
      el.querySelector('.alm').textContent=sum.alarm?('报警 '+sum.alarm):'';
      const [pid,short]=kpiPick[ws.id];
      const p=PointRegistry.allPoints().find(p=>p.id===pid);
      el.querySelector('.kpi').textContent=(p&&p.value!=null)
        ? short+' '+p.value+' '+p.unit+' · 运行'+sum.running+'/'+Object.values(sum).reduce((a,b)=>a+b,0)
        : '运行'+sum.running+'/'+Object.values(sum).reduce((a,b)=>a+b,0);
      const a=wsArrows[ws.id]; a.sev=sev;
      if(sev){ const c=sev==='alarm'?0xff4d4f:0xfaad14;
        a.m.color.set(c); a.m.emissive.set(c); a.ring.material.color.set(c); }
      if(sev==='alarm')problems.push(ws);
    }
    renderKpi();
    if(problems.length){
      alarmBar.hidden=false;
      const items=alarmItems();
      alarmBar.innerHTML='<div class="row"><span>'+problems.map(w=>w.name+'报警').join('、')+'（'+items.length+'条）</span>'+
        '<span>'+problems.map(w=>`<button type="button" data-ws="${w.id}">直达${w.name}</button>`).join(' ')+
        ' <button type="button" id="almToggle">报警列表</button></span></div>'+
        '<div class="alarm-list" id="almList">'+items.map(a=>
          `<div class="alarm-item" data-ws="${a.ws}" data-dev="${a.dev}"><span>${a.devName} · ${a.name}</span>`+
          `<span>${a.value} ${a.unit}（限 ${a.min}~${a.max}）· ${a.dur}</span></div>`).join('')+'</div>';
      alarmBar.querySelectorAll('button[data-ws]').forEach(b=>b.onclick=()=>location.href='workshop.html?id='+b.dataset.ws);
      const tg=document.getElementById('almToggle'),ls=document.getElementById('almList');
      if(alarmBar.dataset.open==='1')ls.classList.add('open');
      tg.onclick=()=>{ls.classList.toggle('open');alarmBar.dataset.open=ls.classList.contains('open')?'1':'';};
      ls.querySelectorAll('.alarm-item').forEach(el=>el.onclick=()=>
        location.href='device.html?ws='+el.dataset.ws+'&id='+el.dataset.dev);
    }else{alarmBar.hidden=true;alarmBar.dataset.open='';}
  }
  // 悬浮框跟随3D锚点投影（旋转/缩放时贴住车间上方）
  const appEl=document.getElementById('app'), projV=new THREE.Vector3();
  ctx.onFrame(()=>{
    for(const ws of WORKSHOPS){
      const [ax,ay,az]=WS_ANCHOR[ws.id];
      projV.set(ax,ay,az).project(ctx.camera);
      const el=floatEls[ws.id];
      if(projV.z>1||projV.z<-1){el.style.display='none';continue;}
      el.style.display='';
      el.style.left=((projV.x*0.5+0.5)*appEl.clientWidth)+'px';
      el.style.top=((-projV.y*0.5+0.5)*appEl.clientHeight)+'px';
    }
  });
  // 模拟演示报警：手动覆盖灌装机状态（不写库），再点恢复；?demo=alarm 直达演示
  const demoBtn=document.getElementById('demoAlarm'); let demoOn=false;
  function setDemo(on){ demoOn=on;
    PointRegistry.setStateOverride('FIL01',on?'alarm':null);
    demoBtn.classList.toggle('on',on);
    demoBtn.textContent=on?'取消演示报警':'演示报警（灌装车间）';
    refreshFloats(); }
  demoBtn.onclick=()=>setDemo(!demoOn);
  if(new URLSearchParams(location.search).get('demo')==='alarm')setDemo(true);
  PointRegistry.onUpdate(refreshFloats);
  setInterval(refreshFloats,1000);
  await DataLayer.start(PointRegistry,s=>{
    badge.textContent=s.label; badge.className='badge'+(s.warn?' warn':'');});
  status.textContent='工艺流向：原料预处理 → 发酵 → 灌装包装 → 冷库物流 → 装卸，CIP/动力供全厂 · 5 个区域可点击进入'; refreshFloats();
  window.__TEST__={page:'overview',workshops:WORKSHOPS.length,points:PointRegistry.allPoints().length,
    meshes:(()=>{let n=0;S.traverse(o=>{if(o.isMesh)n++;});return n;})()};
})();
