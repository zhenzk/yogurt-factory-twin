
import React,{useEffect,useMemo,useRef,useState} from 'react';
import {Alert,App,Button,Empty,Select,Space,Spin} from 'antd';
import {AccessDialog} from './shared.jsx';
import {copy,headers,request,runtimeURL} from './api.js';
import {Scene,SceneTools,selectedFloor,scopeTiles,floorOf} from './spatial-scene.jsx';
import './dashboard-view.css';
import {usePublishedSnapshot} from './runtime-snapshot.js';
import {alertLabel,usableReading as currentValue} from './runtime-quality.js';
import {thresholdAlarm} from './device-data.js';

const THEMES=new Set(['dark','light','industrial']),ZONES=['top','left','right','bottom'],TYPES=new Set(['text','point','points','summary','alarms','compare','distribution']);
const pointKey=(tile,point)=>String(tile||'')+'\u0000'+String(point||'');
const finite=v=>typeof v==='number'&&Number.isFinite(v);
const count=v=>Number.isSafeInteger(v)&&v>=0?String(v):'—';
const asArray=v=>Array.isArray(v)?v:[];
const safeWidth=v=>finite(v)?Math.max(20,Math.min(36,v)):24;
const stamp=v=>{const t=Date.parse(v);return Number.isFinite(t)?new Date(t).toLocaleString('zh-CN',{hour12:false}):''};
const qualityName=q=>({online:'在线',stale:'陈旧',offline:'离线',unconnected:'未接入',unconfigured:'未组态','未连接':'未接入','未接入':'未接入','模拟':'模拟','模拟离线':'模拟离线','模拟陈旧':'模拟陈旧','模拟HTTP':'模拟 HTTP','模拟HTTP离线':'模拟 HTTP 离线','模拟HTTP陈旧':'模拟 HTTP 陈旧'})[q]||'待确认';
const usableReading=(r,mode)=>currentValue(r,mode==='demo');
const statusTone=(r,preview)=>preview?'neutral':r?.Alarm?'alarm':r?.Quality==='online'||r?.Quality==='模拟'||r?.Quality==='模拟HTTP'?'online':r?.Quality==='stale'||r?.Quality==='模拟陈旧'||r?.Quality==='模拟HTTP陈旧'?'stale':'neutral';
function DataValue({reading,mode,preview,large=false}){const ok=!preview&&usableReading(reading,mode),label=preview?'待发布':qualityName(reading?.Quality),when=ok?stamp(reading.At):'';return <div className={'dash-reading'+(large?' dash-reading-large':'')}><div className="dash-reading-head"><span>{reading?.Name||'点位信息待获取'}</span><span className={'dash-quality '+statusTone(reading,preview)}>{preview?label:reading?.Alarm&&ok?'告警':label}</span></div><div className="dash-number"><strong>{ok?String(reading.Value):'—'}</strong>{reading?.Unit&&<span>{reading.Unit}</span>}</div><small>{preview?'发布后读取实际点位':when?'采样 '+when:'无当前有效读数'}</small></div>}
const validMonitoring=s=>finite(s?.ValidCount)&&s.ValidCount>0;
const incompleteMonitoring=s=>!s||s.ValidCount<s.PointCount;
const alarmTotal=(s,n)=>!validMonitoring(s)||!finite(n)?'—':alertLabel(s.ValidCount,s.PointCount,n);
function SummaryWidget({summary,preview}){
 const staticEntries=[['布局对象','ObjectCount'],['配置点位','PointCount']],states=[['有效在线','NormalCount','online'],['告警对象','AlarmObjectCount','alarm'],['陈旧','StaleCount','stale'],['离线','OfflineCount','offline'],['未接入','UnconnectedCount','unconnected']];
 const complete=!preview&&Number.isSafeInteger(summary?.ObjectCount)&&summary.ObjectCount>=0&&states.every(([,k])=>Number.isSafeInteger(summary?.[k])&&summary[k]>=0),seen=complete?summary.ValidObjectCount:null,coverage=complete&&summary.ObjectCount>0?Math.min(100,seen/summary.ObjectCount*100):null;
 return <><div className="dash-summary-main">{staticEntries.map(([label,k])=><div key={k}><span>{label}</span><strong>{count(summary?.[k])}<small> 个</small></strong></div>)}</div>
 <div className="dash-coverage"><div><span>有效监测对象</span><b>{coverage===null?'—':coverage.toFixed(1)+'%'}</b></div><div className="dash-coverage-track" aria-label="有效监测对象占布局对象比例">{coverage!==null&&<i style={{width:coverage+'%'}}/>}</div><small>{preview?'发布后计算监测覆盖':complete?seen+' / '+summary.ObjectCount+' 个对象 · 有效采样 '+summary.ValidCount+'/'+summary.PointCount:'状态覆盖待确认'}</small></div>
 <div className="dash-summary-states">{states.map(([label,k,tone])=><div key={k}><span><i className={'dash-dist-'+tone}/>{label}</span><b className={tone==='alarm'&&finite(summary?.[k])&&summary[k]>0&&!preview?'dash-alarm-number':''}>{preview?'—':tone==='alarm'?alarmTotal(summary,summary?.[k]):count(summary?.[k])}</b></div>)}<div className="dash-summary-alarm"><span>当前告警数</span><b className={finite(summary?.AlarmCount)&&summary.AlarmCount>0&&!preview?'dash-alarm-number':''}>{preview?'—':alarmTotal(summary,summary?.AlarmCount)}</b></div></div>{!preview&&summary&&(!validMonitoring(summary)||incompleteMonitoring(summary))&&<small className="dash-muted">{!validMonitoring(summary)?'尚无有效监测，告警状态待确认':'未接入、陈旧或离线对象不代表无告警'}</small>}</>
}
function AlarmWidget({summary,alarms,preview,mode}){
 const [page,setPage]=useState(0);
 const monitored=validMonitoring(summary),n=preview?null:summary?.AlarmCount,items=asArray(alarms);
 const pages=Math.ceil(items.length/10),at=Math.max(0,Math.min(page,Math.max(0,pages-1))),rows=items.slice(at*10,at*10+10);
 const detail=rows.flatMap(r=>asArray(r.Readings)).find(r=>r?.Alarm&&usableReading(r,mode));
 const detailAlarm=detail?thresholdAlarm(detail,mode):null;
 return <div className="dash-alarms">
  <div className={'dash-alarm-total'+(monitored&&n>0?' is-alarm':'')}><span>全厂告警点</span><strong>{preview?'—':alarmTotal(summary,n)}</strong></div>
  {preview?<small>发布后显示实际告警对象</small>:!monitored?<small>尚无有效监测，告警状态待确认</small>:!Number.isSafeInteger(n)?<small>告警状态待确认</small>:n===0?<small>{incompleteMonitoring(summary)?'监测不完整，告警状态待确认':'当前有效监测未发现告警'}</small>:rows.length?<><ul>
   {rows.map(r=><li key={r.TileID}>{r.href?<a href={r.href} title={r.path}>{r.TileName||'对象'}</a>:<span>{r.TileName||'对象'}</span>}<b>{count(r.AlarmCount)} 点</b></li>)}
   </ul><small>共 {count(summary?.AlarmObjectCount)} 个告警对象 · 点击名称定位</small>
   {detail&&<div className="dash-alarm-detail"><div className="dash-alarm-detail-head"><strong>{detail.Name}</strong><span>{detail.Unit||''}</span></div><div className="dash-alarm-detail-value">{String(detail.Value)} <small>{detail.Unit||''}</small></div>{detailAlarm?.limit!==undefined&&<div className="dash-alarm-detail-grid"><span>{detailAlarm.side||'阈值'}</span><b>{String(detailAlarm.limit)} {detail.Unit||''}</b><span>超限量</span><b>{detailAlarm.diff===null?'—':String(detailAlarm.diff)} {detailAlarm.deltaUnit}</b></div>}{detail.Node&&<small>关联部件 · {detail.Node}</small>}</div>}
   {pages>1&&<div className="dash-alarm-pages"><button type="button" disabled={!at} onClick={()=>setPage(at-1)}>上一页</button>{at+1} / {pages}<button type="button" disabled={at+1>=pages} onClick={()=>setPage(at+1)}>下一页</button></div>}
  </>:<small>告警明细暂不可读</small>}
  {!preview&&monitored&&incompleteMonitoring(summary)&&<small>有效采样 {summary.ValidCount}/{summary.PointCount}，缺数点位的告警状态未知</small>}
 </div>
}
function CompareWidget({refs,index,mode,preview}){const rows=refs.map(ref=>index.get(pointKey(ref.TileID,ref.PointID))),values=preview?[]:rows.filter(r=>usableReading(r,mode)).map(r=>r.Value),min=Math.min(0,...values),max=Math.max(0,...values),scale=Math.max(1,Math.abs(min),Math.abs(max)),lo=min/scale,hi=max/scale,span=hi-lo,axis=span?Math.max(0,Math.min(100,-lo/span*100)):50,unit=rows.find(r=>r?.Unit)?.Unit||'';return <div className="dash-compare">{rows.map((r,i)=>{const ok=!preview&&usableReading(r,mode),v=ok?r.Value:0,nv=v/scale,l=ok&&span?Math.max(0,Math.min(100,(Math.min(0,nv)-lo)/span*100)):axis,w=ok&&span?Math.max(0,Math.min(100,Math.abs(nv)/span*100)):0;return <div className="dash-compare-row" key={pointKey(refs[i].TileID,refs[i].PointID)}><div className="dash-compare-label"><span>{r?.Name||'点位信息待获取'}</span><strong>{ok?String(v):'—'}{r?.Unit?' '+r.Unit:''}</strong></div>{ok?<div className="dash-compare-track" aria-label={'当前值 '+v+(r?.Unit?' '+r.Unit:'')}><i className="dash-compare-axis" style={{left:axis+'%'}}/>{v!==0&&<i className={'dash-compare-bar'+(v<0?' dash-compare-negative':'')} style={{left:l+'%',width:w+'%'}}/>}{v===0&&<i className="dash-compare-zero" style={{left:axis+'%'}}/>}</div>:<div className="dash-compare-missing">{preview?'待发布':qualityName(r?.Quality)}</div>}</div>})}{values.length>0?<small>当前采样对比 · 范围 {min} 至 {max}{unit?' '+unit:''} · 零线为共同基准</small>:<small>{preview?'发布后按同单位实际值对比':'暂无有效读数，不将缺失值记为零'}</small>}</div>}
const DIST=[['在线','NormalCount','online'],['告警对象','AlarmObjectCount','alarm'],['陈旧','StaleCount','stale'],['离线','OfflineCount','offline'],['未接入','UnconnectedCount','unconnected']];
function DistributionWidget({summary,preview}){const complete=!preview&&DIST.every(([,k])=>Number.isSafeInteger(summary?.[k])&&summary[k]>=0),rows=DIST.map(([label,k,tone])=>({label,tone,n:complete?summary[k]:null})),total=complete?rows.reduce((a,r)=>a+r.n,0):0;return <div className="dash-distribution">{complete&&total>0?<><div className="dash-distribution-bar" aria-label="运行状态对象分布">{rows.filter(r=>r.n>0).map(r=><span key={r.tone} className={'dash-dist-'+r.tone} style={{width:r.n/total*100+'%'}} title={r.label+' '+r.n}/>)}</div><small>状态对象 {total}{Number.isSafeInteger(summary?.ObjectCount)?' / 布局对象 '+summary.ObjectCount:''}</small></>:<small>{preview?'发布后读取实际对象状态':'状态分布待确认'}</small>}<div className="dash-distribution-legend">{rows.map(r=><div key={r.tone}><span><i className={'dash-dist-'+r.tone}/>{r.label}</span><b>{complete?(r.tone==='alarm'?alarmTotal(summary,r.n):count(r.n)):'—'}{complete&&total>0&&(r.tone!=='alarm'||validMonitoring(summary)&&(!incompleteMonitoring(summary)||r.n>0))?' · '+(r.n/total*100).toFixed(1)+'%':''}</b></div>)}</div>{complete&&incompleteMonitoring(summary)&&<small>未接入、陈旧或离线对象不代表无告警</small>}</div>}
function Widget({w,index,summary,alarms,mode,preview}){const refs=asArray(w.Refs).slice(0,w.Type==='point'?1:8);return <article className={'dash-widget dash-widget-'+w.Type} data-widget-id={w.ID} data-widget-type={w.Type}><header><span className="dash-widget-mark" aria-hidden="true"/><h3>{w.Title||({text:'说明',point:'实时点位',points:'点位列表',summary:'运行概况',alarms:'当前告警',compare:'当前值对比',distribution:'运行状态分布'})[w.Type]}</h3></header>{w.Type==='text'?<div className="dash-text"><div className="dash-static-caption">{w.AIText?'AI 静态说明':'静态说明'} · 非实时读数</div>{w.Text||'暂无说明'}</div>:w.Type==='summary'?<SummaryWidget summary={summary} preview={preview}/>:w.Type==='alarms'?<AlarmWidget summary={summary} alarms={alarms} preview={preview} mode={mode}/>:w.Type==='distribution'?<DistributionWidget summary={summary} preview={preview}/>:w.Type==='compare'?<CompareWidget refs={refs} index={index} mode={mode} preview={preview}/>:refs.length?<div className={w.Type==='point'?'dash-reading-list dash-reading-single':'dash-reading-list'}>{refs.map((r,i)=><DataValue key={pointKey(r.TileID,r.PointID)+':'+i} reading={index.get(pointKey(r.TileID,r.PointID))} mode={mode} preview={preview} large={w.Type==='point'}/>)}</div>:<p className="dash-muted">请选择实际点位</p>}</article>}
// A single responsive layout is shared by the read-only published screen and
// the editor preview. The preview deliberately cannot display telemetry values.
export function DashboardLayout({layout,title,context,version,mode='production',sample=false,values,readings,summary,alarms,preview=false,error,actions,sceneActions,children}){
 const data=values||{},r=readings||data.Readings,s=summary||data.Summary,a=alarms||data.Alarms,theme=THEMES.has(layout?.Theme)?layout.Theme:'industrial';
 const indexed=useMemo(()=>new Map(asArray(r).slice(0,24).map(row=>[pointKey(row.TileID,row.PointID),row])),[r]);
 const widgets=asArray(layout?.Widgets).slice(0,12).filter(w=>w&&ZONES.includes(w.Zone)&&TYPES.has(w.Type)),zones=Object.fromEntries(ZONES.map(z=>[z,widgets.filter(w=>w.Zone===z)]));
 const [panelsOpen,setPanelsOpen]=useState(()=>preview||!window.matchMedia('(max-width:780px)').matches),[menu,setMenu]=useState(''),[helpText,setHelpText]=useState(''),[view,setView]=useState('subject'),[frame,setFrame]=useState({active:true,left:0,right:0,top:0,bottom:0,view:'subject',obstacles:[]});
 const shell=useRef(null);
 useEffect(()=>{if(preview){setPanelsOpen(true);return}const mq=window.matchMedia('(max-width:780px)'),change=()=>{setPanelsOpen(!mq.matches);setMenu('')};mq.addEventListener('change',change);return()=>mq.removeEventListener('change',change)},[preview]);
 // Overlay controls are not part of the renderer's canvas dimensions. Measure
 // actual visible occlusion and refit the same camera into the free band.
 const zoneKey=ZONES.map(z=>zones[z].map(w=>w.ID).join(',')).join('|');
 useEffect(()=>{const el=shell.current;if(!el)return;let raf=0;
  const measure=()=>{cancelAnimationFrame(raf);raf=requestAnimationFrame(()=>{const b=el.getBoundingClientRect();if(b.width<2||b.height<2)return;
   const rect=sel=>{const node=el.querySelector(sel);if(!node||getComputedStyle(node).display==='none')return null;const q=node.getBoundingClientRect();return q.width>1&&q.height>1?q:null},head=rect('.dash-header'),foot=rect('.dash-footer'),top=rect('.dash-zone-top'),bottom=rect('.dash-zone-bottom'),left=rect('.dash-zone-left'),right=rect('.dash-zone-right'),tray=rect('.dash-panels'),narrow=b.width<=780;
   const round=n=>Math.max(0,Math.ceil(n));const next={active:true,left:narrow?0:round(left?left.right-b.left+10:0),right:narrow?0:round(right?b.right-right.left+10:0),top:round(Math.max(head?head.bottom-b.top:0,!narrow&&top?top.bottom-b.top:0)),bottom:round(Math.max(foot?b.bottom-foot.top:0,narrow&&tray?b.bottom-tray.top:!narrow&&bottom?b.bottom-bottom.top:0))};
   // The side zones stretch to the footer for scrolling; only visible cards
   // and real controls occupy the scene. Clip each box by its scroll viewport.
   const obstacles=[],add=(r,clip)=>{if(!r)return;const c=clip||b,x0=Math.max(b.left,c.left,r.left),x1=Math.min(b.right,c.right,r.right),y0=Math.max(b.top,c.top,r.top),y1=Math.min(b.bottom,c.bottom,r.bottom);if(x1-x0>2&&y1-y0>2)obstacles.push([Math.floor(x0-b.left),Math.floor(y0-b.top),Math.ceil(x1-b.left),Math.ceil(y1-b.top)])};
   add(head);add(rect('.dash-dock'));add(rect('.dash-foot-note'));add(rect('.dash-error'));
   if(narrow)add(tray);else for(const card of el.querySelectorAll('.dash-zone .dash-widget'))add(card.getBoundingClientRect(),card.closest('.dash-zone')?.getBoundingClientRect());
   next.view=view;next.obstacles=obstacles;
   setFrame(prev=>JSON.stringify(prev)===JSON.stringify(next)?prev:next);
  })};const ro=new ResizeObserver(measure);ro.observe(el);for(const node of el.querySelectorAll('.dash-header,.dash-footer,.dash-panels,.dash-zone,.dash-widget,.dash-error'))ro.observe(node);el.addEventListener('scroll',measure,true);measure();return()=>{cancelAnimationFrame(raf);ro.disconnect();el.removeEventListener('scroll',measure,true)}},[panelsOpen,zoneKey,layout?.LeftWidth,layout?.RightWidth,theme,preview,view,error]);
 useEffect(()=>{if(!menu)return;const close=e=>{if(e.key==='Escape')setMenu('')};document.addEventListener('keydown',close);return()=>document.removeEventListener('keydown',close)},[menu]);
 const panel=z=>zones[z].length>0?<div className={'dash-zone dash-zone-'+z} data-dashboard-zone={z}>{zones[z].map((w,i)=><Widget key={w.ID||z+i} w={w} index={indexed} summary={s} alarms={a} preview={preview} mode={mode}/>)}</div>:null;
 const scene=React.isValidElement(children)?React.cloneElement(children,{dashboardFrame:frame,dashboardTheme:theme}):children;
 const monitoring=error?'数据待确认':preview?'配置预览':mode==='demo'?'模拟教学':validMonitoring(s)?(incompleteMonitoring(s)?'部分有效 ':'有效采样 ')+s.ValidCount+'/'+s.PointCount:s?.OfflineCount?'采集离线':s?.StaleCount?'数据陈旧':'运行数据待接入';
 function toggle(key){if(key==='help')setHelpText(shell.current?.querySelector('.spatial-status')?.textContent||'三维场景状态待读取');setMenu(v=>v===key?'':key)}
 return <section ref={shell} className={'dash-shell dash-theme-'+theme+(preview?' dash-preview':'')} data-dashboard-preview={preview?'true':'false'} data-dashboard-theme={theme} data-dashboard-background="true" data-dashboard-view={view} data-dashboard-panels-open={panelsOpen?'true':'false'} data-frame-left={frame.left} data-frame-right={frame.right} data-frame-top={frame.top} data-frame-bottom={frame.bottom}>
  <section className="dash-center dash-background" aria-label="三维工厂背景"><div className="dash-scene">{scene||<div className="dash-scene-empty"><strong>3D 场景预览</strong><small>加载当前工厂实际模型后显示</small></div>}</div></section>
  <div className="dash-overlay">
   <header className="dash-header">
    <div className="dash-brand"><span className="dash-brand-icon" aria-hidden="true"><i/><i/><i/></span><div><strong>数字孪生工厂</strong><small>FACTORY DIGITAL TWIN</small></div></div>
    <div className="dash-heading"><span className="dash-kicker">{preview?'大屏配置预览':'工厂运行监控'}</span><h1 title={layout?.Title||title}>{layout?.Title||title||'数字孪生工厂'}</h1>{context&&<div className="dash-context" title={context}>{context}</div>}</div>
    <div className="dash-header-right"><div className="dash-badges">{preview?<span className="dash-badge dash-badge-warn">配置预览 · 尚未发布</span>:<>{version&&<span className="dash-badge">V{version} · 只读</span>}<span className={'dash-badge '+(mode==='demo'?'dash-badge-warn':'')}>{mode==='demo'?'演示 · 模拟数据':'生产 · 只读'}</span>{(mode!=='demo'||!!error)&&<span className={'dash-badge dash-monitor '+(error?'dash-badge-warn':'')}>{monitoring}</span>}{sample&&<span className="dash-badge dash-badge-warn">示意 · 非实际工厂</span>}</>}</div>{actions&&<Button id="dashboardActionsToggle" className="dash-menu-toggle" size="small" aria-expanded={menu==='actions'} onClick={()=>toggle('actions')}>操作 ▾</Button>}</div>
   </header>
   {menu==='actions'&&actions&&<div className="dash-flyout dash-top-menu" role="region" aria-label="运行视图操作"><div className="dash-actions">{actions}</div><Button size="small" onClick={()=>setMenu('')}>关闭</Button></div>}
   {error&&<div className="dash-error" role="alert">{error}</div>}
   {panelsOpen&&widgets.length>0&&<div className="dash-panels" id="dashboardPanels">{panel('top')}<div className={'dash-overlay-main'+(zones.left.length?' has-left':'')+(zones.right.length?' has-right':'')} style={{'--dash-left':safeWidth(layout?.LeftWidth)+'%','--dash-right':safeWidth(layout?.RightWidth)+'%'}}>{panel('left')}<div className="dash-center-gap" aria-hidden="true"/>{panel('right')}</div>{panel('bottom')}</div>}
   <div className="dash-overlay-spacer"/>
   <footer className="dash-footer"><div className="dash-dock"><Button id="dashboardPanelsToggle" size="small" aria-expanded={panelsOpen} aria-controls="dashboardPanels" onClick={()=>{setPanelsOpen(v=>!v);setMenu('')}}>{panelsOpen?'收起面板':'显示面板'}</Button>{sceneActions&&<Button id="dashboardSceneToggle" size="small" aria-expanded={menu==='scene'} onClick={()=>toggle('scene')}>视图操作 ▾</Button>}<Button id="dashboardHelp" size="small" aria-expanded={menu==='help'} onClick={()=>toggle('help')}>说明</Button></div><span className="dash-foot-note">{preview?'配置预览 · 读数待发布':error?'数据待确认':mode==='demo'?'模拟教学数据':'发布绑定 · 只读监控'}</span></footer>
   {menu==='scene'&&sceneActions&&<div className="dash-flyout dash-scene-menu" role="region" aria-label="三维视图工具"><div role="group" aria-label="取景范围"><div className="dash-scene-actions"><Button id="dashboardSubjectView" type={view==='subject'?'primary':'default'} aria-pressed={view==='subject'} onClick={()=>{setView('subject');setMenu('')}}>主体视图</Button><Button id="dashboardFullView" type={view==='full'?'primary':'default'} aria-pressed={view==='full'} onClick={()=>{setView('full');setMenu('')}}>完整地景</Button></div></div><div className="dash-scene-actions">{sceneActions}</div><Button size="small" onClick={()=>setMenu('')}>关闭</Button></div>}
   {menu==='help'&&<div className="dash-flyout dash-help-menu" role="region" aria-label="大屏说明"><h3>查看说明</h3><p>三维画面是工厂布局配置，尺寸为设计示意，未实测，不作为工程安全依据。拖动空白区旋转，点击可进入车间或设备；主体视图优先放大建筑与标签；完整地景保留整张底图。取景不改变布局、尺寸或地图范围。</p><p>点位无有效读数显示 “—”。离线、陈旧、未接入不代表无告警。</p><details><summary>三维技术状态</summary><p>{helpText}</p></details><Button size="small" onClick={()=>setMenu('')}>关闭</Button></div>}
  </div>
 </section>
}

const NON_DRILL_AREAS=new Set(['road','parking','green','pool','firepool','wastewater','fence','wall','gate','trestle','piperack']);
const DECOR_EQUIPMENT=new Set(['lamp','tree','sign','hydrant','vehicle','chimney','windturbine','charger']);
const BUILDING_AREAS=new Set(['','workshop','energy','warehouse','coldstore','office','boilerhouse','tankyard','substation','silos','coolingtower']);
const canDrillRegion=t=>!!t&&t.Kind!=='equipment'&&!t.Flat&&!NON_DRILL_AREAS.has(t.AreaKind)&&(t.LocalBounds||asArray(t.Floors).length>0||asArray(t.Devices).length>0||BUILDING_AREAS.has(t.AreaKind||''));
const canDrillEquipment=t=>!!t&&t.Kind==='equipment'&&(!DECOR_EQUIPMENT.has(t.AreaKind)||(t.PointCount||asArray(t.Points).length)>0);
const canDrill=t=>canDrillRegion(t)||canDrillEquipment(t);
const routeQuery=new URLSearchParams(location.search),routePath=location.pathname,routeF=/^\/runtime\/([\w-]+)\.html$/.exec(routePath),routeW=/^\/(?:runtime\/)?workshops\/([\w-]+)\/([\w-]+)\.html$/.exec(routePath);
const factoryID=routeW?.[1]||routeF?.[1]||routeQuery.get('id')||routeQuery.get('factory'),workshopID=routeW?.[2]||routeQuery.get('workshop')||'',deviceID=routeQuery.get('device')||'';
function dashboardURL(workshop='',floor='',device='',detail=false,mode='dashboard'){const p=new URLSearchParams();if(floor)p.set('floor',floor);if(device)p.set('device',device);if(detail)p.set('detail','1');if(mode==='dashboard')p.set('mode','dashboard');if(mode==='pure')p.set('screen','1');return runtimeURL(factoryID,workshop||undefined)+(p.size?'?'+p:'')}
function RuntimeError({text,access,setAccess,onRetry}){return <main className="dash-load-error"><Alert showIcon type="warning" message={text}/><Space wrap style={{marginTop:12}}><Button href={dashboardURL(workshopID,routeQuery.get('floor')||'',deviceID,routeQuery.get('detail')==='1','normal')}>查看普通全景</Button><Button onClick={()=>setAccess(true)}>访问口令</Button><Button onClick={onRetry}>重试</Button></Space><AccessDialog open={access} onClose={()=>setAccess(false)} onChanged={onRetry}/></main>}
export function DashboardRuntime(){
 const {message}=App.useApp(),client=useMemo(()=>window.StudioRuntime?.client(headers),[]),sceneRef=useRef(null),[access,setAccess]=useState(false),[reload,setReload]=useState(0),[result,setResult]=useState(null),[sceneStates,setSceneStates]=useState(new Map()),[pollError,setPollError]=useState('');
 const {snap,error:snapshotError}=usePublishedSnapshot(factoryID,client,reload),loadError=snapshotError?.message;
 const f=snap?.Factory,layout=f?.Dashboard,ws=asArray(f?.Workshops).find(t=>t.ID===workshopID&&canDrillRegion(t)),floor=selectedFloor(ws,deviceID,routeQuery.get('floor')),scoped=useMemo(()=>scopeTiles(f,ws,floor),[f,ws,floor]),deep=routeQuery.get('detail')==='1'&&!!deviceID,chosen=deep?scoped.find(t=>t.ID===deviceID&&canDrillEquipment(t)):null,mode=snap?.Mode,version=snap?.Release?.Version;
 useEffect(()=>{if([401,403].includes(snapshotError?.status))setAccess(true)},[snapshotError]);
 const alarmRows=useMemo(()=>{
  if(!result||result.Version!==version)return [];
  const entries=asArray(f?.Workshops).flatMap(t=>[{tile:t,area:t.Kind!=='equipment'?t:null},...asArray(t.Devices).map(d=>({tile:d,area:t}))]);
  const index=new Map(entries.map(e=>[e.tile.ID,e]));
  const counts=result.AlarmCounts;
  const alerts=Array.isArray(counts)&&counts.length===entries.length?entries.flatMap(({tile},i)=>counts[i]>0?[{TileID:tile.ID,TileName:tile.Name,AlarmCount:counts[i]}]:[]):asArray(result.Alarms);
  return alerts.map(r=>{
   const e=index.get(r.TileID);if(!e)return r;
   const {tile,area}=e,fl=area&&tile!==area?floorOf(tile,area):null;
   return {...r,Readings:asArray(result.Readings).filter(x=>x.TileID===r.TileID),path:[area!==tile?area?.Name:'',fl?.Name,tile.Name].filter(Boolean).join(' / '),
    href:dashboardURL(area?.ID||'',fl?.ID||'',tile.ID,tile.Kind==='equipment','normal')}
  })
 },[f,result,version]);
 useEffect(()=>{if(!layout||!version||!client||!snap)return;let alive=true,ctl,timer;const scope=new Set(scoped.map(t=>t.ID));const refresh=async()=>{if(!alive)return;if(document.hidden){timer=setTimeout(refresh,3000);return}ctl=new AbortController();try{const [d,s]=await Promise.all([request('/api/studio/runtime/'+encodeURIComponent(factoryID)+'/dashboard?version='+encodeURIComponent(version),{signal:ctl.signal}),client.summary(factoryID,workshopID,version,ctl.signal)]);if(!alive)return;if(d.Version!==version||d.Mode!==mode||!d.Dashboard||!Array.isArray(d.Readings)||!d.Summary||s.Version!==version||s.Mode!==mode||!Array.isArray(s.States))throw Error('大屏响应状态无效');setResult(d);setSceneStates(new Map(s.States.filter(r=>scope.has(r.TileID)).map(r=>[r.TileID,r])));setPollError('')}catch(e){if(alive){setResult(null);setSceneStates(new Map(scoped.map(t=>[t.ID,{TileID:t.ID,State:'unconfirmed',Mode:mode,Tag:null,AlarmCount:0}])));if(e.status===409){location.reload();return}setPollError([401,403].includes(e.status)?'现场数据需业务查看授权 · 不显示旧值':'数据暂不可读 · 不保留旧数值')}}finally{if(alive)timer=setTimeout(refresh,mode==='demo'?2000:3000)}};refresh();return()=>{alive=false;ctl?.abort();clearTimeout(timer)}},[layout,version,client,snap,mode,scoped]);
 useEffect(()=>{if(!snap||!client)return;let alive=true,ctl,timer;const check=async()=>{if(!alive)return;if(!document.hidden){ctl=new AbortController();try{const h=await client.status(factoryID,ctl.signal);if(alive&&(h.ActiveVersion!==snap.Head?.ActiveVersion||h.Generation!==snap.Head?.Generation))location.reload()}catch{}}if(alive)timer=setTimeout(check,15000)};timer=setTimeout(check,15000);return()=>{alive=false;ctl?.abort();clearTimeout(timer)}},[snap,client]);
 const retry=()=>setReload(x=>x+1);
 if(loadError||f&&workshopID&&!ws||deep&&f&&!chosen)return <RuntimeError text={loadError||'当前发布版本中没有该车间或设备'} access={access} setAccess={setAccess} onRetry={retry}/>;
 if(!f)return <main className="dash-load-error"><Spin tip="正在读取已发布监控大屏"><div style={{height:90}}/></Spin></main>;
 if(!layout)return <RuntimeError text="此工厂的当前发布版本尚未配置监控大屏" access={access} setAccess={setAccess} onRetry={retry}/>;
 const renderTiles=chosen?[{...chosen,X:-chosen.W/2,Z:-chosen.D/2,CenterOffsetX:0,CenterOffsetZ:0,PositionOffsetX:0,PositionOffsetZ:0}]:scoped;
 const opts={page:ws?'workshop':'factory',tiles:renderTiles,unit:ws?1:f.CellSize,connections:ws?.Connections||(!ws?f.Connections:[])||[],priorityIds:[deviceID].filter(Boolean),floor:chosen&&floor?{...floor,Elevation:(ws?.Elevation||0)+floor.Elevation}:floor,workshop:chosen?null:ws,floorWidth:ws&&!chosen?ws.W*f.CellSize:undefined,floorDepth:ws&&!chosen?ws.D*f.CellSize:undefined,detail:!!chosen,appearance:chosen?'asset':'panorama',allowScreenLabels:!!chosen,screenMode:!!chosen,deviceStage:!!chosen,demo:mode==='demo',dairyContext:factoryID==='sample-legacy-yogurt'&&!chosen,groundColor:f.GroundColor,groundTexture:f.GroundTexture,environment:f.Environment,baseMap:!ws&&f.BaseMap?.ShowOnScreen&&!f.BaseMap.Hidden?f.BaseMap:null,assets:asArray(snap.Assets),headers};
 const routeTile=t=>{if(!t)return;if(!ws&&canDrillRegion(t)){location.href=dashboardURL(t.ID);return}if(canDrillEquipment(t))location.href=dashboardURL(workshopID,floorOf(t,ws)?.ID||floor?.ID||'',t.ID,true)};
 const actions=<Space wrap>{ws&&<Button size="small" href={chosen?dashboardURL(workshopID,floor?.ID):dashboardURL()}>返回上一级</Button>}<Button size="small" href={dashboardURL(workshopID,floor?.ID,deviceID,deep,'normal')}>普通全景</Button><Button size="small" href={dashboardURL(workshopID,floor?.ID,deviceID,deep,'pure')}>纯场景</Button><Button size="small" onClick={()=>setAccess(true)}>访问口令</Button><Button size="small" onClick={async()=>message[await copy(location.href)?'success':'warning']('复制大屏链接')}>复制链接</Button></Space>;
 const sceneActions=<><SceneTools sceneRef={sceneRef} workshop={!!ws} detail={deep}>{floor&&!deep&&<Select size="small" aria-label="切换楼层" value={floor.ID} options={asArray(ws.Floors).map(fl=>({label:fl.Name,value:fl.ID}))} onChange={v=>location.href=dashboardURL(workshopID,v)}/>}</SceneTools>{!deep&&<Select size="small" aria-label={ws?'进入设备':'进入车间或设备'} placeholder={ws?'选择设备':'选择车间或设备'} showSearch optionFilterProp="label" options={scoped.filter(canDrill).map(t=>({label:t.Name,value:t.ID}))} value={undefined} style={{width:144}} onChange={v=>routeTile(scoped.find(t=>t.ID===v))}/>}</>;
 return <><DashboardLayout layout={layout} title={f.Name} context={[f.Name,ws?.Name,floor?.Name,chosen?.Name].filter(Boolean).join(' / ')} values={result} alarms={alarmRows} version={version} mode={mode} sample={snap.Sample===true||factoryID==='sample-legacy-yogurt'} error={pollError} actions={actions} sceneActions={sceneActions}><Scene options={opts} screenMode={!!chosen} version={['dashboard',factoryID,workshopID,floor?.ID,version,deviceID].join('|')} sceneRef={sceneRef} states={sceneStates} onSelect={routeTile} onReady={v=>deviceID&&v.focusTile(deviceID)}/></DashboardLayout><AccessDialog open={access} onClose={()=>setAccess(false)} onChanged={retry}/></>
}

