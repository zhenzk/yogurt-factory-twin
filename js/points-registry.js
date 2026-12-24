// 统一点位注册表：来源是绑定配置（admin.html 可改）。
// 优先级：后端 API /api/bindings（SQLite 持久化）> localStorage 'twin-bindings' > config/bindings.json。
// 绑定字段：workshop/deviceId(业务ID)/modelNode(模型节点ID)/pointId/name/unit/min/max/
//           sourceType(mqtt|iotdb)/topic/field/iotdbPath/behavior(value|status-color|alarm)
window.PointRegistry = (function(){
  const devices=new Map(), listeners=new Set(); let bindingsCache=null;
  const TREND_MAX=120; let notifyTimer=null; const dirty=new Set();
  function notify(p){ dirty.add(p); if(notifyTimer)return;
    notifyTimer=setTimeout(()=>{notifyTimer=null; const ps=[...dirty]; dirty.clear();
      ps.forEach(x=>listeners.forEach(fn=>fn(x)));},250); } // 消息节流合并，不每条重绘
  async function loadBindings(){
    if(bindingsCache)return bindingsCache;
    try{ const r=await fetch('api/bindings');
      if(r.ok){ const j=await r.json();
        if(Array.isArray(j.bindings)){ bindingsCache=j.bindings; window.__bindingsSource='sqlite'; return bindingsCache; } }
    }catch(e){/* 后端不可用，回退本地 */}
    try{ const s=localStorage.getItem('twin-bindings');
      if(s){ bindingsCache=JSON.parse(s).bindings||[]; window.__bindingsSource='localStorage'; return bindingsCache; } }catch(e){}
    const j=await (await fetch('config/bindings.json')).json();
    bindingsCache=j.bindings||[]; window.__bindingsSource='config'; return bindingsCache;
  }
  async function loadWorkshop(ws){
    const bindings=await loadBindings();
    for(const dev of ws.devices){
      if(devices.has(dev.id))continue;
      const rows=bindings.filter(b=>b.deviceId===dev.id&&b.enabled!==0&&b.enabled!==false); // 后台禁用点位不进车间页
      const points=new Map();
      for(const b of rows) points.set(b.pointId,{...b,id:b.pointId,value:null,ts:0,quality:'mock',trend:[]});
      devices.set(dev.id,{id:dev.id,name:rows[0]?.deviceName||dev.id,workshopId:ws.id,points});
    }
  }
  function setValue(pointId,value,quality){
    for(const d of devices.values()){ const p=d.points.get(pointId);
      if(p){p.value=value;p.ts=Date.now();p.quality=quality||'live';
        p.trend.push({t:p.ts,v:value}); if(p.trend.length>TREND_MAX)p.trend.splice(0,p.trend.length-TREND_MAX);
        notify(p); return true;} }
    return false;
  }
  return {loadWorkshop,loadBindings,setValue,
    getDevice:id=>devices.get(id),
    allDevices:()=>[...devices.values()],
    allPoints:()=>[...devices.values()].flatMap(d=>[...d.points.values()]),
    onUpdate:fn=>listeners.add(fn)};
})();
