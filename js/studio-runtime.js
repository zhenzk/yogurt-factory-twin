// Independent published runtime gateway and deterministic draft-only simulation.
(()=>{'use strict';
function client(auth){
 async function get(path,signal){const ctl=new AbortController(),timer=setTimeout(()=>ctl.abort(),8000);const onAbort=()=>ctl.abort();signal?.addEventListener('abort',onAbort,{once:true});if(signal?.aborted)ctl.abort();
 try{const r=await fetch(path,{headers:auth(),cache:'no-store',signal:ctl.signal});const data=await r.json().catch(()=>({}));if(!r.ok){const e=new Error(data.error||'HTTP '+r.status);e.status=r.status;e.code=data.code;throw e}return data}finally{clearTimeout(timer);signal?.removeEventListener('abort',onAbort)}}
 const base=id=>'/api/studio/runtime/'+encodeURIComponent(id);
 return{load:(id,signal)=>get(base(id),signal),status:(id,signal)=>get(base(id)+'/status',signal),points:(id,tile,version,signal)=>get(base(id)+'/points?tile='+encodeURIComponent(tile)+'&version='+encodeURIComponent(version),signal),summary:(id,workshop,version,signal)=>get(base(id)+'/summary?workshop='+encodeURIComponent(workshop||'')+'&version='+encodeURIComponent(version),signal)}
}
const names={normal:'模拟在线',alarm:'模拟告警',offline:'模拟离线',stale:'模拟陈旧',unconnected:'未连接',unconfigured:'未组态',unconfirmed:'数据待确认'};
const colors={normal:'#8ac9ae',alarm:'#f47364',offline:'#82919a',stale:'#edbe73',unconnected:'#9aa6ab',unconfigured:'#637781',unconfirmed:'#82919a'};
const priority={alarm:5,offline:4,stale:3,normal:2,unconnected:1,unconfigured:0};
function simulation(tile,now=Date.now()){
 let mode=tile.SimMode||'normal';const seed=tile.SimSeed||0;if(mode==='cycle'){const period=Math.max(8,tile.SimCycleSec||40),phase=((Math.floor(now/1000)+seed)%period+period)%period;mode=['normal','alarm','stale','offline'][Math.floor(phase*4/period)]}
 let alarmCount=0,sims=0,unconnected=0;const Readings=(tile.Points||[]).map(p=>{const d={ID:p.ID,Name:p.Name,Unit:p.Unit,Source:p.Source,Quality:'未连接',Value:null,At:null,Alarm:false};if(p.Source!=='simulate'){unconnected++;return d}sims++;
 if(mode==='offline'){d.Quality='模拟离线';return d}const stamp=mode==='stale'?Math.floor(now/3600000)*3600000-3600000:now,period=Math.max(2,p.PeriodSec),phase=((stamp/1000)%period)/period*Math.PI*2;let hash=seed>>>0;for(const c of p.ID)hash=(Math.imul(hash,31)+c.codePointAt(0))>>>0;const amplitude=Math.min(p.Max-p.Base,p.Base-p.Min)*.8;
 d.Value=mode==='alarm'?p.Max:Math.max(p.Min,Math.min(p.Max,Math.round((p.Base+amplitude*Math.sin(phase+(hash%360)*Math.PI/180))*100)/100));d.Quality=mode==='stale'?'模拟陈旧':'草稿模拟';d.At=new Date(stamp).toISOString();d.Alarm=mode!=='stale'&&(mode==='alarm'||p.AlarmEnabled&&(d.Value<=p.AlarmLow||d.Value>=p.AlarmHigh));if(d.Alarm)alarmCount++;return d});
 const State={TileID:tile.ID,State:sims?(mode==='normal'&&alarmCount?'alarm':mode):unconnected?'unconnected':'unconfigured',Mode:mode,At:new Date(now).toISOString(),PointCount:Readings.length,AlarmCount:alarmCount};return{State,Readings}
}
function summary(tiles,includeChildren){return tiles.map(t=>{const state=simulation(t).State;if(includeChildren)for(const d of t.Devices||[]){const x=simulation(d).State;state.PointCount+=x.PointCount;state.AlarmCount+=x.AlarmCount;if(priority[x.State]>priority[state.State]){state.State=x.State;state.Mode=x.Mode}}return state})}
function pending(tile){const points=tile.Points||[];return {State:{TileID:tile.ID,State:points.length?'unconnected':'unconfigured',Mode:'production',At:'',PointCount:points.length,AlarmCount:0},Readings:points.map(p=>({ID:p.ID,Name:p.Name,Unit:p.Unit,Source:p.Source==='simulate'?'unconnected':p.Source,Quality:'未接入',Value:null,At:'',Alarm:false}))}}
function pendingSummary(tiles,includeChildren){return tiles.map(t=>{const s=pending(t).State;if(includeChildren)for(const d of t.Devices||[])s.PointCount+=(d.Points||[]).length;if(s.PointCount)s.State='unconnected';return s})}
window.StudioRuntime={client,pending,pendingSummary,preview:(points,now,profile)=>simulation({...profile,Points:points},now).Readings,summary,names,colors};})();