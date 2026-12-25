// 场景层：原配方（脏色低饱和、ACES 曝光 0.95、环境 0.45、只抬不锈钢 envMapIntensity 0.95）。
// GLB 从 assets/glb/ 独立文件 fetch→ArrayBuffer→验 magic→GLTFLoader.parse，按需加载不内嵌。
window.TwinScene = (function(){
  function canvasTex(draw,w=512,h=512){const c=document.createElement('canvas');c.width=w;c.height=h;draw(c.getContext('2d'),w,h);
    const t=new THREE.CanvasTexture(c);t.wrapS=t.wrapT=THREE.RepeatWrapping;t.colorSpace=THREE.SRGBColorSpace;return t;}
  function create(container, opts={}){
    const renderer=new THREE.WebGLRenderer({antialias:true});
    renderer.setPixelRatio(Math.min(devicePixelRatio,2));
    renderer.setSize(container.clientWidth,container.clientHeight);
    renderer.shadowMap.enabled=true; renderer.shadowMap.type=THREE.PCFShadowMap;
    renderer.toneMapping=THREE.ACESFilmicToneMapping; renderer.toneMappingExposure=0.95;
    container.appendChild(renderer.domElement);
    const scene=new THREE.Scene(); scene.background=new THREE.Color(opts.outdoor?0xaebfca:0x9fb4c0);
    scene.fog=new THREE.Fog(opts.outdoor?0xaebfca:0x9fb4c0,opts.outdoor?140:90,opts.outdoor?320:240);
    const camera=new THREE.PerspectiveCamera(42,container.clientWidth/container.clientHeight,0.1,500);
    camera.position.set(...(opts.camera||[19,15,27]));
    const controls=new THREE.OrbitControls(camera,renderer.domElement);
    controls.target.set(...(opts.target||[0,2,0])); controls.enableDamping=true; controls.maxPolarAngle=Math.PI*0.49;
    try{const pm=new THREE.PMREMGenerator(renderer);
      scene.environment=pm.fromScene(new THREE.RoomEnvironment(),0.04).texture; pm.dispose();
      if('environmentIntensity' in scene) scene.environmentIntensity=0.45;}catch(e){console.warn(e);}
    scene.add(new THREE.HemisphereLight(0xdfeaf2,0x4a5158,0.55));
    const sun=new THREE.DirectionalLight(0xfff2e0,2.6); sun.position.set(28,38,18); sun.castShadow=true;
    sun.shadow.mapSize.set(2048,2048);
    Object.assign(sun.shadow.camera,{left:-45,right:45,top:45,bottom:-45}); sun.shadow.bias=-0.0004;
    scene.add(sun);
    const fill=new THREE.DirectionalLight(0xcfe0ee,0.5); fill.position.set(-24,16,-20); scene.add(fill);
    // 地面/墙面程序化纹理（原配方）
    const floorTex=canvasTex((g,w,h)=>{g.fillStyle='#6b747a';g.fillRect(0,0,w,h);
      for(let i=0;i<9000;i++){g.fillStyle=`rgba(${40+Math.random()*60|0},${45+Math.random()*60|0},${50+Math.random()*60|0},0.12)`;
        g.fillRect(Math.random()*w,Math.random()*h,2,2);}
      g.strokeStyle='rgba(50,58,64,0.55)';g.lineWidth=3;g.strokeRect(0,0,w,h);});
    floorTex.repeat.set(12,8);
    const W=opts.width||64, D=opts.depth||42;
    const floor=new THREE.Mesh(new THREE.PlaneGeometry(W,D),
      new THREE.MeshStandardMaterial({map:floorTex,roughness:1,metalness:0.04,envMapIntensity:0.35}));
    floor.rotation.x=-Math.PI/2; floor.receiveShadow=true; scene.add(floor);
    const wallTex=canvasTex((g,w,h)=>{g.fillStyle='#aeb8bc';g.fillRect(0,0,w,h);
      for(let x=0;x<w;x+=32){g.fillStyle='rgba(90,102,110,0.35)';g.fillRect(x,0,3,h);
        g.fillStyle='rgba(255,255,255,0.18)';g.fillRect(x+4,0,5,h);}
      g.fillStyle='rgba(70,80,88,0.5)';g.fillRect(0,h-26,w,26);});
    wallTex.repeat.set(12,1.4);
    const wallMat=new THREE.MeshStandardMaterial({map:wallTex,roughness:0.85,metalness:0.1,envMapIntensity:0.4});
    if(!opts.outdoor){ // 总览是室外厂区，不加车间内墙
    const back=new THREE.Mesh(new THREE.PlaneGeometry(W,11),wallMat);
    back.position.set(0,5.5,-D/2+2); back.receiveShadow=true; scene.add(back);
    const left=new THREE.Mesh(new THREE.PlaneGeometry(D,11),wallMat);
    left.rotation.y=Math.PI/2; left.position.set(-W/2+2,5.5,0); left.receiveShadow=true; scene.add(left); }
    const onResize=()=>{camera.aspect=container.clientWidth/container.clientHeight;
      camera.updateProjectionMatrix(); renderer.setSize(container.clientWidth,container.clientHeight);};
    addEventListener('resize',onResize);
    // 长运行防卡：帧率上限 30、页面不可见暂停、持续低帧自动降级、离页释放
    const ctx={renderer,scene,camera,controls,fpsCap:30,fps:null,degraded:false,frameCbs:[]};
    ctx.onFrame=fn=>ctx.frameCbs.push(fn);
    let raf=0,last=0,frames=0,fpsT=performance.now(),lowSince=0;
    ctx.degrade=function(why){
      if(ctx.degraded)return; ctx.degraded=true;
      renderer.shadowMap.enabled=false;
      scene.traverse(o=>{if(o.isMesh)o.castShadow=false;});
      renderer.setPixelRatio(1); onResize();
      console.warn('已降级:',why);
    };
    function loop(t){
      raf=requestAnimationFrame(loop);
      if(document.hidden)return;               // 不可见暂停渲染
      if(t-last<1000/ctx.fpsCap)return;          // 帧率上限
      last=t; controls.update(); if(!window.__DATA_STALE__)ctx.frameCbs.forEach(fn=>{try{fn(t/1000)}catch(e){}}); renderer.render(scene,camera); // 数据中断冻结动画不假动
      frames++;
      if(t-fpsT>=1000){ ctx.fps=frames; frames=0; fpsT=t;
        if(ctx.fps<18){ if(!lowSince)lowSince=t;
          else if(t-lowSince>15000)ctx.degrade('持续低帧 '+ctx.fps+'fps');
        } else lowSince=0;
      }
    }
    raf=requestAnimationFrame(loop);
    ctx.dispose=function(){
      cancelAnimationFrame(raf); removeEventListener('resize',onResize); controls.dispose();
      scene.traverse(o=>{
        if(o.geometry)o.geometry.dispose();
        (Array.isArray(o.material)?o.material:[o.material]).forEach(m=>{
          if(!m)return;
          for(const k in m)if(m[k]&&m[k].isTexture)m[k].dispose();
          m.dispose();
        });
      });
      renderer.dispose(); renderer.forceContextLoss?.();
    };
    addEventListener('pagehide',()=>ctx.dispose(),{once:true});
    return ctx;
  }
  function band(scene,x,z,w,d,color){
    const m=new THREE.Mesh(new THREE.PlaneGeometry(w,d),
      new THREE.MeshStandardMaterial({color,roughness:0.95,metalness:0,envMapIntensity:0.25}));
    m.rotation.x=-Math.PI/2; m.position.set(x,0.02,z); m.receiveShadow=true; scene.add(m); return m;
  }
  function label(scene,text,x,y,z,scale=4.6){
    const c=document.createElement('canvas'); c.width=512; c.height=96;
    const g=c.getContext('2d');
    let fs=44; g.font='600 '+fs+'px sans-serif';
    while(g.measureText(text).width>440&&fs>20){fs-=4; g.font='600 '+fs+'px sans-serif';}
    const tw=Math.min(480,g.measureText(text).width+56);
    g.fillStyle='rgba(17,24,30,0.82)';
    g.beginPath(); g.roundRect((512-tw)/2,10,tw,76,10); g.fill();
    g.fillStyle='#e8eef2'; g.textAlign='center'; g.fillText(text,256,48+fs*0.36);
    const t=new THREE.CanvasTexture(c); t.colorSpace=THREE.SRGBColorSpace;
    const s=new THREE.Sprite(new THREE.SpriteMaterial({map:t,transparent:true,depthTest:false})); s.renderOrder=20;
    s.scale.set(scale,scale*96/512,1); s.position.set(x,y,z); scene.add(s); return s;
  }
  const loader=new THREE.GLTFLoader(); const cache={}; // 同型号克隆共享几何/材质，不重复占 GPU
  async function loadGLB(file){
    if(!cache[file]){
      const buf=await (await fetch('assets/glb/'+file)).arrayBuffer();
      if(String.fromCharCode(...new Uint8Array(buf.slice(0,4)))!=='glTF') throw new Error(file+' magic fail');
      cache[file]=await new Promise((res,rej)=>loader.parse(buf,'',res,rej));
    }
    return cache[file];
  }
  function tuneMaterials(root){
    root.traverse(o=>{ if(o.isMesh){ o.castShadow=true; o.receiveShadow=true;
      (Array.isArray(o.material)?o.material:[o.material]).forEach(m=>{
        if(m&&m.color&&!/lamp|screen|gauge/i.test(m.name||'')){
          const hsl={}; m.color.getHSL(hsl);
          if(hsl.s>0.42)m.color.setHSL(hsl.h,hsl.s*0.52,Math.min(hsl.l,0.62));
        }
        if(m&&'envMapIntensity' in m)
          m.envMapIntensity=(m.name||'').toLowerCase().includes('stainless')?0.95:(m.metalness>0.6?0.65:0.45);
      });}});
  }
  async function placeDevice(scene, dev){
    const gltf=await loadGLB(dev.glb);
    const obj=gltf.scene.clone(true); tuneMaterials(obj);
    obj.rotation.y=dev.rotY||0; obj.position.set(dev.x,0,dev.z); scene.add(obj); obj.updateMatrixWorld(true);
    let box=new THREE.Box3().setFromObject(obj);
    obj.position.y-=box.min.y; obj.updateMatrixWorld(true);
    box=new THREE.Box3().setFromObject(obj);
    obj.traverse(o=>o.userData.deviceId=dev.id);
    return {id:dev.id,obj,box,size:box.getSize(new THREE.Vector3())};
  }
  // 点击拾取：返回命中的 userData[key]
  function onPick(ctx, key, cb){
    const ray=new THREE.Raycaster(), mouse=new THREE.Vector2(); let down=null;
    ctx.renderer.domElement.addEventListener('pointerdown',e=>down=[e.clientX,e.clientY]);
    ctx.renderer.domElement.addEventListener('pointerup',e=>{
      if(!down||Math.hypot(e.clientX-down[0],e.clientY-down[1])>5)return; // 拖动视角不误触
      const r=ctx.renderer.domElement.getBoundingClientRect();
      mouse.set(((e.clientX-r.left)/r.width)*2-1,-((e.clientY-r.top)/r.height)*2+1);
      ray.setFromCamera(mouse,ctx.camera);
      const hit=ray.intersectObjects(ctx.scene.children,true).find(h=>h.object.userData[key]);
      if(hit)cb(hit.object.userData[key]);
    });
  }
  return {create,band,label,placeDevice,onPick};
})();
