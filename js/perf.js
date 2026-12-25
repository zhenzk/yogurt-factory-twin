// 长运行自检：小齿轮面板显示 FPS/运行时长/GPU 资源计数/JS 堆（Chrome），可手动降级。
window.PerfPanel=(function(){
  function mount(ctx){
    const gear=document.createElement('button'); gear.textContent='⚙';
    gear.title='运行自检'; gear.style.cssText='position:absolute;right:14px;bottom:14px;z-index:20;width:34px;height:34px;border-radius:50%;border:1px solid #b9c7d0;background:#fff;cursor:pointer;font-size:16px';
    const box=document.createElement('div');
    box.style.cssText='position:absolute;right:14px;bottom:56px;z-index:20;background:rgba(23,36,46,.94);color:#dde5ea;border:1px solid #3c4a55;border-radius:4px;padding:10px 12px;font-size:12px;line-height:1.7;display:none;min-width:210px';
    box.innerHTML='<div id="perfInfo"></div><div id="gearExtra" style="border-top:1px solid #3c4a55;margin-top:6px;padding-top:6px"></div>';
    document.getElementById('app').append(gear,box);
    window.GearPanel={add(el){const s=document.getElementById('gearExtra'); if(s)s.appendChild(el);}};
    gear.onclick=()=>box.style.display=box.style.display==='none'?'block':'none';
    const t0=Date.now();
    const timer=setInterval(()=>{
      const info=ctx.renderer.info;
      const heap=performance.memory?(performance.memory.usedJSHeapSize/1048576).toFixed(1)+' MB':'不支持';
      document.getElementById('perfInfo').innerHTML=`FPS: <b>${ctx.fps??'--'}</b>（上限 ${ctx.fpsCap}）<br>运行时长: ${Math.floor((Date.now()-t0)/1000)}s<br>`+
        `几何体: ${info.memory.geometries} · 纹理: ${info.memory.textures} · 程序: ${info.programs?.length??'--'}<br>`+
        `JS 堆: ${heap}<br>降级状态: ${ctx.degraded?'已降级（关阴影/降分辨率）':'正常'}<br>`+
        `<button id="perfDegrade" style="margin-top:4px">手动降级</button>`;
      const b=document.getElementById('perfDegrade');
      if(b)b.onclick=()=>ctx.degrade('手动');
      window.__PERF__={fps:ctx.fps,geometries:info.memory.geometries,textures:info.memory.textures,degraded:!!ctx.degraded};
    },1000);
    addEventListener('pagehide',()=>clearInterval(timer),{once:true});
    return box;
  }
  return {mount};
})();
