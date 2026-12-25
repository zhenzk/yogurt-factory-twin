// 数据层：统一接口 start(config, registry, onStatus)。
// 三种驱动：mock（模拟，页眉明示）/ mqtt（WebSocket，内置最小 MQTT 3.1.1 客户端）/ iotdb（REST 轮询 last）。
// 真实源连不上或断连 → 自动回退 mock 并通过 onStatus 明示，绝不把 mock 冒充真实值。
window.DataLayer = (function(){
  let timer=null, ws=null, stopped=false, lastMsgAt=0, curKind='mock', watchdog=null;
  window.__DATA_STALE__=false;
  function paintBadge(){
    const badge=document.getElementById('dataBadge'); if(!badge)return;
    const age=lastMsgAt?Math.floor((Date.now()-lastMsgAt)/1000):null;
    const stale=age!=null&&age>10;
    window.__DATA_STALE__=stale;
    const labels={'sim-mqtt':'模拟MQTT持续发布（非真实数据）','real-mqtt':'实时数据（真实MQTT）',
      'mock':'模拟数据（mock）','iotdb':'实时数据（IoTDB）','interrupted':'数据中断'};
    badge.textContent=(labels[curKind]||curKind)+(age==null?'':' · '+(age<2?'刚刚':age+'s前'));
    badge.className='badge'+(stale||curKind!=='real-mqtt'&&curKind!=='iotdb'?' warn':'')+(stale?' stale':'');
    let bar=document.getElementById('interruptBar');
    if(stale&&!bar){bar=document.createElement('div');bar.id='interruptBar';bar.className='interrupt-bar';
      bar.textContent='数据中断：已冻结最后值，动画暂停';document.getElementById('app')?.appendChild(bar);}
    if(!stale&&bar)bar.remove();
  }
  function noteMsg(){lastMsgAt=Date.now();paintBadge();}
  function setKind(k){curKind=k;paintBadge();
    if(!watchdog)watchdog=setInterval(()=>{ if(curKind!=='interrupted'&&lastMsgAt&&Date.now()-lastMsgAt>10000){const prev=curKind;curKind='interrupted';paintBadge();curKind=prev;} else paintBadge(); },1000);}
  function mockTick(registry){
    for (const p of registry.allPoints()){
      // 状态/报警类点位单独模拟：以运行为主、偶发待机/停机，报警默认 0，避免每秒乱跳
      if(p.behavior==='status'||/(RUN|M01_RUN|FAN01)/.test(p.pointId)){
        if(p.value==null||Math.random()<0.02){
          const r=Math.random(); p.value=r<0.82?1:r<0.93?2:0;
        }
        registry.setValue(p.id,p.value,'mock'); continue;
      }
      if(/(ALARM|ESTOP)/.test(p.pointId)){ registry.setValue(p.id,0,'mock'); continue; }
      const lo = p.min==null?0:p.min, hi = p.max==null?100:p.max;
      if (p.value==null) p.value = lo + (hi-lo)*(0.35+Math.random()*0.3);
      else p.value += (Math.random()-0.5)*(hi-lo)*0.02;
      p.value = Math.max(lo, Math.min(hi, p.value));
      registry.setValue(p.id, Math.round(p.value*100)/100, 'mock');
    }
  }
  function startMock(cfg, registry, onStatus, reason){
    stop(); stopped=false;
    setKind('mock'); onStatus({mode:'mock', label: reason?('模拟数据（'+reason+'，已回退 mock）'):'模拟数据（mock）', warn:!!reason});
    mockTick(registry); noteMsg();
    timer=setInterval(()=>{mockTick(registry);noteMsg();}, (cfg.mock&&cfg.mock.intervalMs)||1000);
  }
  // ---- 最小 MQTT 3.1.1 over WebSocket：CONNECT/SUBSCRIBE/PUBLISH(QoS0)/PING ----
  function encStr(s){const b=new TextEncoder().encode(s);return [b.length>>8,b.length&255,...b];}
  function encLen(n){const o=[];do{let d=n%128;n=(n/128)|0;if(n>0)d|=0x80;o.push(d);}while(n>0);return o;}
  function packet(type, body){return new Uint8Array([type,...encLen(body.length),...body]);}

  // ---- 多点位消息截取 ----
  // 支持：{pointId:value} / [{id,value,ts}] / {data:{...}} / {data:[...]} /
  //       单点 {value} / 纯数字；每点位 field 可填字段路径（value、data.temp、$.data[0].v）；
  //       alias 别名映射（消息里用 PLC 原始名）；异常字段跳过不崩；批量更新经注册表 250ms 合并刷新。
  function getPath(obj,path){
    if(!path||path==='value'&&obj&&typeof obj==='object'&&'value' in obj)return obj.value;
    const parts=String(path).replace(/^\$\.?/,'').split(/\.|\[(\d+)\]/).filter(x=>x!==''&&x!=null);
    let cur=obj;
    for(const k of parts){ if(cur==null)return undefined; cur=cur[k]; }
    return cur;
  }
  function extractPoints(topic,payload,registry){
    let msg; try{msg=JSON.parse(payload);}catch(e){msg=parseFloat(payload);}
    const pts=registry.allPoints();
    // 与本 topic 相关的绑定：精确相等，或绑定 topic 在消息 topic 之下（设备级 topic 发多点）
    const related=pts.filter(p=>p.topic===topic||(p.topic&&p.topic.startsWith(topic+'/')));
    const pool=related.length?related:pts;
    let updated=0; const done=new Set();
    const apply=(point,v)=>{ try{
      if(v!=null&&v!==''&&!isNaN(Number(v))){registry.setValue(point.pointId,Number(v),String(payload).includes('"sim":true')?'mock':'live');updated++;done.add(point.pointId);}
    }catch(e){/* 异常字段跳过 */} };
    // 1) 每点位按 field 路径从整条消息截取（字段路径配置优先）
    for(const p of pool){
      if(p.field&&p.field!=='value'){ apply(p,getPath(msg,p.field)); continue; }
      if(related.length===1&&msg&&typeof msg==='object'&&!Array.isArray(msg)&&'value' in msg)apply(p,msg.value);
    }
    if(pool.every(p=>done.has(p.pointId)))return updated;
    // 2) 结构化多点：对象映射 / 数组 / 嵌套 data
    let data=(msg&&typeof msg==='object'&&!Array.isArray(msg)&&'data' in msg)?msg.data:msg;
    const byKey=new Map();
    for(const p of pool){ byKey.set(p.pointId,p); byKey.set(p.pointId.split('.')[1],p);
      if(p.alias)byKey.set(p.alias,p); }
    if(Array.isArray(data)){
      for(const item of data){ try{
        if(!item||typeof item!=='object')continue;
        const p=byKey.get(item.id||item.pointId||item.name);
        if(p&&!done.has(p.pointId))apply(p,item.value);
      }catch(e){} }
    }else if(data&&typeof data==='object'){
      for(const [k,v] of Object.entries(data)){ try{
        const p=byKey.get(k); if(!p||done.has(p.pointId))continue;
        apply(p,(v&&typeof v==='object')?v.value:v);
      }catch(e){} }
    }else if(typeof data==='number'&&related.length===1){
      apply(related[0],data);
    }
    return updated;
  }
  function startMqtt(cfg, registry, onStatus){
    const m=cfg.mqtt||{}; stopped=false;
    const url=(m.url||'').startsWith('/')?((location.protocol==='https:'?'wss://':'ws://')+location.host+m.url):m.url;
    try{ ws=new WebSocket(url,'mqtt'); }catch(e){ return startMock(cfg,registry,onStatus,'MQTT 地址无效'); }
    ws.binaryType='arraybuffer';
    let buf=new Uint8Array(0), ping=null, opened=false;
    const fail=why=>{ if(!stopped){ try{ws.close()}catch(e){} startMock(cfg,registry,onStatus,why);} };
    const timeout=setTimeout(()=>{ if(!opened) fail('MQTT 连接超时'); }, 6000);
    ws.onopen=()=>{
      const flags=0x02|(m.username?0x80:0)|(m.password?0x40:0);
      let body=[...encStr('MQTT'),4,flags,0,m.keepAliveSec||30,...encStr(m.clientId||'twin-web')];
      if(m.username)body.push(...encStr(m.username));
      if(m.password)body.push(...encStr(m.password));
      ws.send(packet(0x10,body));
    };
    ws.onerror=()=>fail('MQTT 连接失败');
    ws.onclose=()=>{ clearTimeout(timeout); clearInterval(ping); if(opened&&!stopped) fail('MQTT 已断连'); };
    ws.onmessage=ev=>{
      const chunk=new Uint8Array(ev.data);
      buf=new Uint8Array([...buf,...chunk]);
      while(buf.length>=2){
        let len=0,mult=1,i=1;
        while(i<buf.length){const d=buf[i++];len+=(d&127)*mult;mult*=128;if(!(d&128))break;}
        if(buf.length<i+len)break;
        const type=buf[0]>>4, body=buf.slice(i,i+len); buf=buf.slice(i+len);
        if(type===2){ // CONNACK
          if(body[1]!==0){ fail('MQTT 被拒绝 rc='+body[1]); return; }
          opened=true; clearTimeout(timeout);
          setKind(m.simulated?'sim-mqtt':'real-mqtt'); onStatus({mode:'mqtt', label:m.simulated?'模拟MQTT持续发布（服务端模拟broker，非真实数据）':'实时数据（真实MQTT）', warn:!!m.simulated});
          const topic=(m.topicPrefix||'yogurt/factory')+'/#';
          ws.send(packet(0x82,[0,1,...encStr(topic),0]));
          ping=setInterval(()=>{try{ws.send(packet(0xC0,[]))}catch(e){}}, ((m.keepAliveSec||30)-5)*1000);
        }else if(type===3){ // PUBLISH QoS0：一条 PLC 消息可含多点位，按绑定截取
          const tl=(body[0]<<8)|body[1];
          const topic=new TextDecoder().decode(body.slice(2,2+tl));
          const payload=new TextDecoder().decode(body.slice(2+tl));
          if(extractPoints(topic,payload,registry)>0)noteMsg();
        }
      }
    };
  }
  // ---- IoTDB REST 轮询：last 查询，测点路径 {pathPrefix}.{deviceId}.{code} ----
  function startIoTDB(cfg, registry, onStatus){
    const c=cfg.iotdb||{}; stopped=false; let fails=0;
    const poll=async()=>{
      if(stopped)return;
      const pts=registry.allPoints();
      const paths=pts.map(p=>p.iotdbPath||(c.pathPrefix+'.'+p.id)).join(',');
      try{
        const r=await fetch(c.baseUrl+c.queryPath,{method:'POST',
          headers:{'Content-Type':'application/json',...(c.auth?{Authorization:'Basic '+c.auth}:{})},
          body:JSON.stringify({sql:'select last '+paths+' from '+c.pathPrefix})});
        if(!r.ok)throw new Error('HTTP '+r.status);
        const j=await r.json(); fails=0;
        setKind('iotdb'); noteMsg(); onStatus({mode:'iotdb', label:'实时数据（IoTDB）', warn:false});
        // 兼容两种返回：{expressions:[...],values:[[...]]} 或 {data:{...}}
        const exprs=j.expressions||(j.data&&j.data.expressions)||[];
        const vals=(j.values||(j.data&&j.data.values)||[])[0]||[];
        exprs.forEach((e,i)=>{const b=pts.find(p=>(p.iotdbPath||'')===e);const id=b?b.pointId:e.replace(c.pathPrefix+'.',''); if(vals[i]!=null)registry.setValue(id,Number(vals[i]),'live');});
      }catch(e){
        if(++fails>=2){ startMock(cfg,registry,onStatus,'IoTDB 查询失败'); return; }
      }
      timer=setTimeout(poll, c.pollMs||5000);
    };
    poll();
  }
  function stop(){ stopped=true; clearInterval(timer); clearTimeout(timer); if(ws){try{ws.close()}catch(e){} ws=null;} }
  async function start(registry, onStatus){
    let cfg={mode:'mock'};
    try{ const r=await fetch('api/datasource');
      if(r.ok)cfg=await r.json(); else throw new Error('no api');
    }catch(e){ try{ cfg=await (await fetch('config/datasource.json')).json(); }catch(e2){} }
    if(cfg.mode==='mqtt') startMqtt(cfg,registry,onStatus);
    else if(cfg.mode==='iotdb') startIoTDB(cfg,registry,onStatus);
    else startMock(cfg,registry,onStatus);
    return cfg;
  }
  addEventListener('pagehide',stop,{once:true});
  return {start, stop, extractPoints, getPath};
})();
