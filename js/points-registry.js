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
    const devList=[...ws.devices];
    for(const b of bindings) if(b.workshop===ws.id&&!devList.some(d=>d.id===b.deviceId))
      devList.push({id:b.deviceId}); // 注册表承载新增实例（FER04-06/FIL02-05等），无3D模型也不丢点位
    for(const dev of devList){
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
  // 设备状态模型：运行/待机/报警/停机/维护。
  // 优先行为=status 的状态点（后台可配置，值 0停机 1运行 2待机 3报警 4维护）；
  // 未配置时按 RUN 运行点推导；报警点越限/急停/报警状态=1 强制报警；手动模拟覆盖优先。
  const STATES={running:{label:'运行',color:'#52c41a'},standby:{label:'待机',color:'#faad14'},
    alarm:{label:'报警',color:'#ff4d4f'},stopped:{label:'停机',color:'#8c8c8c'},
    maintenance:{label:'维护',color:'#1677ff'}};
  const overrides=new Map();
  function deviceState(devId){
    if(overrides.has(devId))return overrides.get(devId);
    const dev=devices.get(devId); if(!dev)return 'stopped';
    const pts=[...dev.points.values()];
    const alarmHit=pts.some(p=>p.value!=null&&(
      (/(ALARM|ESTOP)/.test(p.pointId)&&Number(p.value)>0&&p.pointId!=='PAL01.ALARM')||
      (p.behavior==='alarm'&&p.min!=null&&p.max!=null&&(p.value<p.min||p.value>p.max))));
    if(alarmHit)return 'alarm';
    const sp=pts.find(p=>p.behavior==='status')||pts.find(p=>/(^|\.)(RUN|M01_RUN|FAN01)/.test(p.pointId));
    if(!sp||sp.value==null)return 'standby';
    return {0:'stopped',1:'running',2:'standby',3:'alarm',4:'maintenance'}[Math.round(Number(sp.value))]||'standby';
  }
  function workshopSummary(wsId){
    const out={running:0,standby:0,alarm:0,stopped:0,maintenance:0};
    for(const d of devices.values())if(d.workshopId===wsId)out[deviceState(d.id)]++;
    return out;
  }
  return {loadWorkshop,loadBindings,setValue,STATES,deviceState,workshopSummary,
    setStateOverride:(id,st)=>{st?overrides.set(id,st):overrides.delete(id);},
    getDevice:id=>devices.get(id),
    allDevices:()=>[...devices.values()],
    allPoints:()=>[...devices.values()].flatMap(d=>[...d.points.values()]),
    onUpdate:fn=>listeners.add(fn)};
})();
