// 工厂总览：车间建筑块（程序化）+ 点击进入车间页；卡片 KPI 读点位注册表。
(async function(){
  const badge=document.getElementById('dataBadge'), status=document.getElementById('status');
  const ctx=TwinScene.create(document.getElementById('app'),{camera:[36,27,44],target:[2,0,0],width:84,depth:52});
  const spots=[[-22,-8],[0,-8],[22,-8]];
  WORKSHOPS.forEach((ws,i)=>{
    const [x,z]=spots[i];
    TwinScene.band(ctx.scene,x,z+4,20,20,ws.color);
    const hall=new THREE.Mesh(new THREE.BoxGeometry(17,6.5,13),
      new THREE.MeshStandardMaterial({color:0x8d9aa2,roughness:0.8,metalness:0.15,envMapIntensity:0.4}));
    hall.position.set(x,3.25,z); hall.castShadow=true; hall.receiveShadow=true;
    hall.userData.workshopId=ws.id; ctx.scene.add(hall);
    const roof=new THREE.Mesh(new THREE.BoxGeometry(17.6,0.5,13.6),
      new THREE.MeshStandardMaterial({color:0x5d6d79,roughness:0.7,metalness:0.3,envMapIntensity:0.45}));
    roof.position.set(x,6.75,z); roof.castShadow=true; roof.userData.workshopId=ws.id; ctx.scene.add(roof);
    // 厂房细节：卷帘门、窗带、屋脊、屋顶风机，避免素盒子玩具感
    const detail=(geo,color,px,py,pz,rough=0.8,metal=0.2)=>{
      const m=new THREE.Mesh(geo,new THREE.MeshStandardMaterial({color,roughness:rough,metalness:metal,envMapIntensity:0.4}));
      m.position.set(px,py,pz); m.castShadow=true; m.receiveShadow=true;
      m.userData.workshopId=ws.id; ctx.scene.add(m); return m; };
    detail(new THREE.BoxGeometry(4.6,3.6,0.18),0x6e7c86,x-3,1.8,z+6.6);            // 卷帘门
    for(let k=0;k<5;k++)detail(new THREE.BoxGeometry(4.6,0.08,0.05),0x59666f,x-3,0.5+k*0.7,z+6.72);
    detail(new THREE.BoxGeometry(6.5,1.1,0.15),0x33424e,x+3.6,4.6,z+6.6,0.35,0.4); // 窗带
    detail(new THREE.BoxGeometry(17.6,0.35,1.2),0x4d5b66,x,7.15,z);                 // 屋脊
    [-5.5,0,5.5].forEach(dx=>{                                                      // 屋顶风机
      detail(new THREE.CylinderGeometry(0.55,0.65,0.8,14),0x7c8a93,x+dx,7.4,z-2.5,0.55,0.5); });
    detail(new THREE.BoxGeometry(17.2,0.5,13.2),0x707d86,x,0.25,z);                  // 勒脚
    TwinScene.label(ctx.scene,ws.name,x,8.8,z,5.4);
  });
  // 厂区道路
  TwinScene.band(ctx.scene,0,10,76,5,0x565e64);
  TwinScene.band(ctx.scene,0,10,76,0.3,0xc39a2e);
  PerfPanel.mount(ctx);
  TwinScene.onPick(ctx,'workshopId',id=>location.href='workshop.html?id='+id);
  // 卡片 + 注册表 + 数据
  const cards=document.getElementById('cards');
  for(const ws of WORKSHOPS){
    await PointRegistry.loadWorkshop(ws);
    const card=document.createElement('div'); card.className='card';
    card.innerHTML=`<h3>${ws.name}</h3><p>${ws.desc}</p><p>设备 ${ws.devices.length} 台 · 点位 ${
      ws.devices.reduce((a,d)=>a+(PointRegistry.getDevice(d.id)?.points.size||0),0)} 个</p>
      <p class="kpi" id="kpi-${ws.id}">--</p><p id="kpil-${ws.id}"></p>`;
    card.onclick=()=>location.href='workshop.html?id='+ws.id;
    cards.appendChild(card);
  }
  const kpiPick={fermentation:'FER01.TT01',filling:'FIL01.QTY01',coldstore:'CLD01.TT01'};
  function refreshKpi(){
    for(const ws of WORKSHOPS){
      const p=PointRegistry.allPoints().find(p=>p.id===kpiPick[ws.id]);
      if(p&&p.value!=null){
        document.getElementById('kpi-'+ws.id).textContent=p.value+' '+p.unit;
        document.getElementById('kpil-'+ws.id).textContent=p.name+'（'+(p.quality==='mock'?'模拟':'实时')+'）';
      }
    }
  }
  PointRegistry.onUpdate(refreshKpi);
  await DataLayer.start(PointRegistry,s=>{
    badge.textContent=s.label; badge.className='badge'+(s.warn?' warn':'');});
  status.textContent='3 个车间可进入 · 点位总数 '+PointRegistry.allPoints().length;
  window.__TEST__={page:'overview',workshops:WORKSHOPS.length,points:PointRegistry.allPoints().length};
})();
