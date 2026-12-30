import {usableReading} from './runtime-quality.js';
import {mergeDashboardZone} from './dashboard-plan.js';

export const pointKey=(tile,point)=>String(tile||'')+'\u0000'+String(point||'');
export const pointID=r=>pointKey(r?.TileID,r?.PointID);
export const refsOfLayout=layout=>(layout?.Widgets||[]).flatMap(w=>w.Refs||[]).slice(0,24);
export const finite=v=>typeof v==='number'&&Number.isFinite(v);

export function thresholdAlarm(row,mode){
 if(!row?.Alarm||!usableReading(row,mode==='demo'))return null;
 const {Low,High}=row.Limits||{},v=row.Value;
 if(!finite(Low)||!finite(High)||Low>High||v>=Low&&v<=High)return {side:'',label:'告警'};
 const high=v>High,limit=high?High:Low;
 const delta=Math.abs(v-limit);
 // Do not round small but nonzero differences away or invent a physical range.
 const min=Math.min(0,v,Low),max=Math.max(0,v,High,row.Unit==='%'?100:0);
 const span=max-min,bar=span>0&&finite(span)?{min,max,value:(v-min)*100/span,limit:(limit-min)*100/span}:null;
 return {side:high?'高限':'低限',label:high?'过高':'过低',limit,
  diff:finite(delta)?Number(delta.toPrecision(12)):null,deltaUnit:row.Unit==='%'?'个百分点':row.Unit||'',bar}
}

// A preview may borrow only already-published values from this exact saved
// revision. New bindings are left blank, even if another tile has the same ID.
export function previewProjection(factory,layout,byRef,publication,version,dirty){
 const current=!dirty&&version>0&&publication?.Version===version&&publication.DraftRevision===factory.Revision&&
   ['production','demo'].includes(publication.Mode)&&Array.isArray(publication.Readings)&&publication.Summary;
 const lookup=new Map((current?publication.Readings:[]).map(r=>[pointID(r),r]));
 const readings=refsOfLayout(layout).map(ref=>{
  const p=byRef.get(JSON.stringify([ref.TileID,ref.PointID]))?.point;
  const row=lookup.get(pointID(ref));
  if(p&&row&&row.Name===p.Name&&row.Unit===(p.Unit||'')&&(row.Node||'')===(p.Node||''))return row;
  return {...ref,Name:p?.Name||'点位待重新选择',Unit:p?.Unit||'',Node:p?.Node||'',Value:null,Quality:'preview',Alarm:false}
 });
 return {matched:!!current,Readings:readings,Summary:current?publication.Summary:null,Alarms:current?publication.Alarms:[],Mode:current?publication.Mode:''}
}

// Deliberately narrow local shortcuts. This is not an LLM. Unknown or
// ambiguous language never falls back to replacing the entire dashboard.
const templates={
 alarms:{Type:'alarms',Title:'当前告警'},
 distribution:{Type:'distribution',Title:'设备概况'},
 summary:{Type:'summary',Title:'采样质量'}
};
export function localDashboardPlan(layout,prompt){
 const text=prompt.replace(/\s+/g,'').replace(/[。！!]+$/,'');
 const match=/^(?:请)?(?:只)?(?:把|将)?(左|右)(?:边|栏|侧)(?:的(?:当前告警|设备概况|采样质量|告警|报警))?(?:换成|改成|替换为|显示|改为|放|添加)?(?:为)?(当前告警|当前报警|告警|报警|设备概况|状态分布|采样质量|采集质量)(?:[，,](?:保留左侧点位和三维视角|保留左侧点位|其他不动|其他不变|其余不变|保留右侧点位))?$/.exec(text);
 if(!match||text.includes('添加')||text.includes('保留'+match[1]+'侧'))throw Error('本地只识别替换左栏或右栏的单项指令。复杂需求请用 AI 排版。');
 const zone=match[1]==='左'?'left':'right',type=/警/.test(match[2])?'alarms':/质量/.test(match[2])?'summary':'distribution';
 const widget={...templates[type],Zone:zone,Refs:[],Text:'',ID:zone+'_preset'};
 const proposal=mergeDashboardZone(layout,{Widgets:[widget]},zone);
 return {zone,proposal}
}
