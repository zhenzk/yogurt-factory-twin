import React,{useEffect,useMemo,useRef,useState} from 'react';
import {Alert,App,Button,Card,Checkbox,Collapse,Empty,Input,InputNumber,Modal,Select,Space,Tag,Typography} from 'antd';
import {Scene} from './spatial-scene.jsx';
import {DashboardLayout} from './dashboard-view.jsx';
import {headers,json,runtimeURL,copy} from './api.js';
import {anonymousStructure,mergeDashboardZone,dashboardChanges} from './dashboard-plan.js';
import {uid} from './editor-geometry.js';
import {useConfirm} from './shared.jsx';
import './dashboard.css';
import PromptPresets from './ai-presets.jsx';

const TYPES=[['point','单点数值'],['points','多点表格'],['compare','同量纲实时值对比'],['distribution','设备状态分布'],['summary','设备与点位概况'],['alarms','当前报警'],['text','文字说明']].map(([value,label])=>({value,label}));
const ZONES=[['left','左侧'],['right','右侧'],['top','顶部'],['bottom','底部']].map(([value,label])=>({value,label}));
const THEMES=[['industrial','深蓝工业驾驶舱'],['dark','沉浸深色'],['light','浅色玻璃工业']].map(([value,label])=>({value,label}));
const refKey=r=>JSON.stringify([r.TileID,r.PointID]),clone=x=>JSON.parse(JSON.stringify(x));
const titleOf=t=>TYPES.find(x=>x.value===t)?.label||'数据组件';
const starter=f=>({Title:String(f?.Name||'工厂运行大屏').slice(0,80),Theme:'light',LeftWidth:24,RightWidth:24,Widgets:[]});
const newWidget=(t='point',z='left')=>({ID:uid(),Title:titleOf(t),Zone:z,Type:t,Text:'',Refs:[]});
const refsOf=w=>Array.isArray(w?.Refs)?w.Refs:[];
const needRefs=t=>t==='point'||t==='points'||t==='compare';
function allTiles(f){return (f?.Workshops||[]).flatMap(w=>[{tile:w,label:w.Name},...(w.Devices||[]).map(d=>({tile:d,label:w.Name+' / '+d.Name}))])}
function validLayout(layout,known){
 if(!layout||typeof layout.Title!=='string'||!layout.Title.trim()||Array.from(layout.Title).length>80)return '请填写大屏标题（最多80字）。';
 if(!THEMES.some(x=>x.value===layout.Theme)||![layout.LeftWidth,layout.RightWidth].every(x=>Number.isInteger(x)&&x>=20&&x<=36))return '主题或面板宽度无效。';
 if(!Array.isArray(layout.Widgets)||layout.Widgets.length>12)return '最多12个数据组件。';
 const all=new Set(),ids=new Set(),zones=new Map();
 for(const w of layout.Widgets){if(!/^[a-zA-Z0-9_-]{1,64}$/.test(w.ID)||ids.has(w.ID)||!TYPES.some(x=>x.value===w.Type)||!ZONES.some(x=>x.value===w.Zone)||typeof w.Title!=='string'||!w.Title.trim()||Array.from(w.Title).length>80)return '组件名称、类型或标识不完整。';ids.add(w.ID);zones.set(w.Zone,(zones.get(w.Zone)||0)+1);if(zones.get(w.Zone)>6)return '每个区域最多6个组件。';
  const rs=refsOf(w);if(w.Type==='point'&&rs.length!==1||w.Type==='points'&&(rs.length<1||rs.length>8)||w.Type==='compare'&&(rs.length<2||rs.length>8)||!needRefs(w.Type)&&rs.length)return w.Title+'：请选择规定数量的真实点位。';
  if(w.Type==='text'&&(!w.Text?.trim()||Array.from(w.Text).length>240))return w.Title+'：请输入说明（最多240字）。';
  for(const r of rs){const k=refKey(r);if(all.has(k))return '同一个点位不可重复绑定多个组件。';if(!known.has(k))return w.Title+'：存在失效点位，请删除或重新选择。';all.add(k)}
  if(w.Type==='compare'){const units=rs.map(r=>known.get(refKey(r))?.point?.Unit);if(units.some(u=>typeof u!=='string'||!u.trim())||new Set(units).size!==1)return w.Title+'：需要2–8个完全相同且非空单位的真实点位（不自动换算）。'}
 }if(all.size>24)return '整个大屏最多24个数据点位。';return '';
}
function RefPicker({id,tiles,refs,known,onChange,limit,disabled=false,excluded=new Set(),showAlias=false,sameUnit=false}){
 const [object,setObject]=useState(''),[point,setPoint]=useState('');const chosen=tiles.find(t=>t.tile.ID===object),unit=refs.length?known.get(refKey(refs[0]))?.point?.Unit:undefined,allowed=p=>!sameUnit||(typeof p?.Unit==='string'&&!!p.Unit.trim()&&(unit===undefined||p.Unit===unit)),options=(chosen?.tile.Points||[]).map(p=>({value:p.ID,label:p.Name+(p.Unit?' · '+p.Unit:'')+(p.Node?' · '+p.Node:''),search:[p.Name,p.Unit,p.Node,p.Key,p.Group].join(' '),unitAllowed:allowed(p)}));
 function add(){if(!object||!point||refs.length>=limit)return;const next={TileID:object,PointID:point};if(!allowed(known.get(refKey(next))?.point))return;if(excluded.has(refKey(next))||refs.some(x=>refKey(x)===refKey(next)))return;onChange([...refs,next]);setPoint('')}
 return <section className="dashboard-ref-picker"><div className="dashboard-ref-row"><Select id={id+'Object'} aria-label="选择对象" placeholder="选择车间 / 设备" value={object||undefined} showSearch optionFilterProp="label" disabled={disabled||refs.length>=limit} options={tiles.filter(t=>t.tile.Points?.length).map(t=>({value:t.tile.ID,label:t.label+'（'+t.tile.Points.length+'点）'}))} onChange={v=>{setObject(v);setPoint('')}}/><Select id={id+'Point'} aria-label="选择点位" placeholder="搜索该对象的点位" value={point||undefined} showSearch optionFilterProp="search" disabled={disabled||!object||refs.length>=limit} options={options.map(o=>({...o,disabled:!o.unitAllowed||excluded.has(refKey({TileID:object,PointID:o.value}))||refs.some(r=>r.TileID===object&&r.PointID===o.value)}))} onChange={setPoint}/><Button id={id+'Add'} disabled={disabled||!object||!point||refs.length>=limit||!allowed(known.get(refKey({TileID:object,PointID:point}))?.point)} onClick={add}>加入</Button></div><div className="dashboard-ref-list">{refs.map((r,index)=>{const k=refKey(r),item=known.get(k);return <div key={k} className="dashboard-ref-item"><span>{showAlias&&<Tag color="blue">p{index+1}</Tag>}{item?item.object+' · '+item.point.Name+(item.point.Unit?' · '+item.point.Unit:''):'已失效的原点位，请重新选择'}</span><Button size="small" disabled={disabled} onClick={()=>onChange(refs.filter(x=>refKey(x)!==k))}>移除</Button></div>})}</div><Typography.Text type="secondary">{refs.length} / {limit} 个点位；只选已配置的点位，不建立虚假采集。{sameUnit?' 比较只使用2–8个相同非空单位的当前值'+(unit?'（'+unit+'）':'')+'，不换算单位、不展示历史趋势。':''}</Typography.Text></section>
}
const checkQuality={online:'有效',unbound:'未绑定可用来源',unconnected:'无当前采样',offline:'离线',stale:'陈旧',teaching:'教学配置'};
const checkSource={'mqtt-stopped':'采集已停止','mqtt-connected':'采集已连接','mqtt-disconnected':'采集已断开','synthetic-local':'教学配置','synthetic-http-mock':'教学 HTTP 配置'};
const checkTime=at=>Number.isFinite(Date.parse(at))?new Date(at).toLocaleString('zh-CN',{hour12:false}):'无时间';
function PointCheck({factory,refs,disabled}){
 const [result,setResult]=useState(null),[loading,setLoading]=useState(false),[error,setError]=useState(''),ctl=useRef(null);
 useEffect(()=>()=>{ctl.current?.abort();ctl.current=null},[]);
 async function inspect(){
  if(loading||disabled||!refs.length)return;
  const c=new AbortController();ctl.current=c;setLoading(true);setError('');setResult(null);
  try{
   const d=await json('/api/studio/dashboard-check/'+encodeURIComponent(factory.ID),'POST',{Revision:factory.Revision,Refs:refs},{signal:c.signal});
   if(ctl.current!==c)return;
   if(d.Revision!==factory.Revision||!Array.isArray(d.Rows)||d.Rows.length!==refs.length||d.Rows.some((r,i)=>r.Alias!=='p'+(i+1)))throw Error('点位检查结果不完整，请重试');
   setResult(d)
  }catch(e){if(ctl.current===c)setError(e.message)}
  finally{if(ctl.current===c){ctl.current=null;setLoading(false)}}
 }
 const rows=result?.Rows||[],mixed=rows.length>1&&(!rows[0].Unit||rows.some(r=>r.Unit!==rows[0].Unit));
 return <section className="dashboard-local-check">
  <Button id="dashboardPointCheck" size="small" loading={loading} disabled={disabled||!refs.length} onClick={inspect}>本地检查所选点位</Button>
  <p>仅检查已保存的绑定与本机采集缓存。检查结果不会发给 AI，也不会启动采集。</p>
  {error&&<Alert type="warning" message={error}/>}
  {result&&<div id="dashboardPointReport" role="status">
   <b>{checkSource[result.Acquisition]||'采集状态待确认'} · 有效采样 {result.ValidCount}/{rows.length}</b>
   <p>检查于 {checkTime(result.CheckedAt)}，仅代表检查时刻</p>
   {rows.map(r=><div key={r.Alias}><strong>{r.Alias} · {checkQuality[r.Quality]||'待确认'}</strong> · {r.Unit?'可发送单位 '+r.Unit:'无可发送单位'}
   {(r.At||r.CollectedAt)&&<p>{r.At?'采样 '+checkTime(r.At):''}{r.CollectedAt?' 接收 '+checkTime(r.CollectedAt):''}</p>}</div>)}
   {mixed&&<p>有不同或未识别的单位，请分组对比，并核对物理量。</p>}
   {result.ValidCount<rows.length&&<p>缺数不计作零。请先核对来源与更新时间。</p>}
  </div>}
 </section>
}
export default function DashboardDesigner({open,factory,assets=[],dirty=false,publishedVersion=0,onApply,onCancel,onOpenLayout}){
 const {message}=App.useApp(),confirm=useConfirm(),[layout,setLayout]=useState(null),[active,setActive]=useState(''),[addType,setAddType]=useState('point'),[prompt,setPrompt]=useState(''),[consent,setConsent]=useState(false),[aiRefs,setAIRefs]=useState([]),[candidate,setCandidate]=useState(null),[aiBusy,setAIBusy]=useState(false),[error,setError]=useState(''),[showAI,setShowAI]=useState(false),sceneRef=useRef(null),ctl=useRef(null);
 const [scope,setScope]=useState(''),[undoLayout,setUndoLayout]=useState(null),[selectedDeviceID,setSelectedDeviceID]=useState(''),[chatMessages,setChatMessages]=useState([]);
 const tiles=useMemo(()=>allTiles(factory),[factory]),known=useMemo(()=>{const m=new Map();for(const a of tiles)for(const p of a.tile.Points||[])m.set(refKey({TileID:a.tile.ID,PointID:p.ID}),{object:a.label,point:p});return m},[tiles]);
 useEffect(()=>{if(open){const v=factory?.Dashboard?clone(factory.Dashboard):starter(factory);v.Widgets=Array.isArray(v.Widgets)?v.Widgets:[];v.LeftWidth=v.LeftWidth||24;v.RightWidth=v.RightWidth||24;setLayout(v);setActive(v.Widgets[0]?.ID||'');setAddType('point');setPrompt('');setConsent(false);setAIRefs([]);setCandidate(null);setAIBusy(false);setError('');setShowAI(false);setScope('');setUndoLayout(null);setChatMessages([]);setSelectedDeviceID((factory?.Workshops||[]).flatMap(w=>w.Devices||[]).find(d=>d.Model)?.ID||'')}return()=>{ctl.current?.abort();ctl.current=null}},[open,factory?.ID,factory?.Revision]);
 const selectedDevice=useMemo(()=>allTiles(factory).find(x=>x.tile.ID===selectedDeviceID)?.tile||allTiles(factory).find(x=>x.tile.Kind==='equipment'&&x.tile.Model)?.tile||null,[factory,selectedDeviceID]);
 const options=useMemo(()=>open&&factory&&selectedDevice?{page:'workshop',tiles:[{...selectedDevice,X:-selectedDevice.W/2,Z:-selectedDevice.D/2,CenterOffsetX:0,CenterOffsetZ:0,PositionOffsetX:0,PositionOffsetZ:0}],unit:1,connections:[],appearance:'asset',detail:true,allowScreenLabels:true,screenMode:true,deviceStage:true,demo:false,dairyContext:false,groundColor:factory.GroundColor,groundTexture:null,environment:factory.Environment,assets,headers}:null,[open,factory,assets,selectedDevice]);
 if(!open||!layout)return null;
 const widget=layout.Widgets.find(w=>w.ID===active),totalRefs=layout.Widgets.reduce((n,w)=>n+refsOf(w).length,0),usedOther=new Set(layout.Widgets.filter(w=>w.ID!==active).flatMap(refsOf).map(refKey)),errorNow=validLayout(layout,known),current= candidate||layout;
 const reads=current.Widgets.flatMap(refsOf).map(r=>{const p=known.get(refKey(r))?.point;return {...r,Name:p?.Name||'原点位已失效',Unit:p?.Unit||'',Quality:'unconnected',Value:null,Alarm:false}});
 function invalidate(){
  ctl.current?.abort();ctl.current=null;
  setCandidate(null);setConsent(false);setAIBusy(false);setError('')
 }
 function change(patch){invalidate();setLayout(v=>({...v,...patch}));setUndoLayout(null)}
 function changePrompt(value){invalidate();setPrompt(value)}
 function accept(){
  if(!candidate||aiBusy||dirty)return;
  setUndoLayout(clone(layout));setLayout(clone(candidate));
  setActive(candidate.Widgets.find(w=>!scope||w.Zone===scope)?.ID||'');
  setChatMessages(v=>[...v,{role:'assistant',text:`已采用${scopeName}候选。当前仍是草稿，保存并发布后才会影响运行大屏。`}]);
  invalidate()
 }
 function undoProposal(){
  if(!undoLayout)return;
  invalidate();setLayout(undoLayout);setActive(undoLayout.Widgets[0]?.ID||'');setUndoLayout(null)
 }
 const structure=anonymousStructure(layout);
 const differences=candidate?dashboardChanges(layout,candidate):[];
 const scopeName=ZONES.find(z=>z.value===scope)?.label||'整屏';
 const lockedZones=scope?ZONES.filter(z=>z!==scope).map(z=>ZONES.find(item=>item.value===z)?.label).join('、'):'无（整屏都会参与候选）';
 function editWidget(patch){if(!widget)return;change({Widgets:layout.Widgets.map(w=>w.ID===widget.ID?{...w,...patch}:w)})}
 function addWidget(type='point'){if(layout.Widgets.length>=12)return;const zone=ZONES.find(z=>layout.Widgets.filter(w=>w.Zone===z.value).length<6)?.value||'left';const w=newWidget(type,zone);change({Widgets:[...layout.Widgets,w]});setActive(w.ID)}
 function move(delta){if(!widget)return;const xs=layout.Widgets.slice(),i=xs.findIndex(w=>w.ID===active),j=i+delta;if(j<0||j>=xs.length)return;[xs[i],xs[j]]=[xs[j],xs[i]];change({Widgets:xs})}
 function remove(){const xs=layout.Widgets.filter(w=>w.ID!==active);change({Widgets:xs});setActive(xs[0]?.ID||'')}
 function quick(){
  const available=tiles.flatMap(item=>(item.tile.Points||[]).map(point=>({TileID:item.tile.ID,PointID:point.ID,Unit:point.Unit||''})));
  const used=new Set(),take=count=>available.filter(ref=>!used.has(refKey(ref))).slice(0,count).map(ref=>{used.add(refKey(ref));return {TileID:ref.TileID,PointID:ref.PointID}});
  const keyRefs=take(4),widgets=[
   {...newWidget('summary','left'),Title:'生产总览'},
   {...newWidget('alarms','right'),Title:'实时告警'},
   {...newWidget('distribution','right'),Title:'设备状态'},
  ];
  if(keyRefs.length)widgets.splice(1,0,{...newWidget('points','left'),Title:'关键设备',Refs:keyRefs});
  const byUnit=new Map();
  for(const ref of available){if(used.has(refKey(ref))||!ref.Unit)continue;const rows=byUnit.get(ref.Unit)||[];rows.push(ref);byUnit.set(ref.Unit,rows)}
  const compare=[...byUnit.values()].find(rows=>rows.length>=2)?.slice(0,4);
  if(compare?.length>=2)widgets.push({...newWidget('compare','bottom'),Title:'关键指标对比',Refs:compare.map(ref=>{used.add(refKey(ref));return {TileID:ref.TileID,PointID:ref.PointID}})});
  change({Title:String(factory?.Name||'工厂运行驾驶舱').slice(0,80),Theme:'light',LeftWidth:24,RightWidth:24,Widgets:widgets});
  setActive(widgets[0].ID)
 }
 async function generate(){
  if(aiBusy||dirty||!consent||!prompt.trim()||Array.from(prompt).length>1600)return;
  invalidate();
  const c=new AbortController();ctl.current=c;setAIBusy(true);
  try{
   const body={Revision:factory.Revision,Prompt:prompt.trim(),Consent:true,Refs:aiRefs,Zone:scope,Structure:structure};
   setChatMessages(v=>[...v,{role:'user',text:prompt.trim()}]);
   const r=await json('/api/studio/dashboard-ai/'+encodeURIComponent(factory.ID),'POST',body,{signal:c.signal,timeout:90000});
   if(c.signal.aborted||ctl.current!==c)return;
   if(r.Revision!==factory.Revision)throw Error('草稿修订已变化，请重新打开设计器。');
   const proposed=mergeDashboardZone(layout,r.Dashboard,scope);
   const bad=validLayout(proposed,known);if(bad)throw Error(bad);
   setCandidate(proposed);
   setChatMessages(v=>[...v,{role:'assistant',text:`已生成${scopeName}候选。预览已同步，检测到 ${dashboardChanges(layout,proposed).length} 项变化，确认后才会写入草稿。`}])
  }catch(e){if(!c.signal.aborted&&ctl.current===c){setError('AI 方案未生成。'+e.message);setChatMessages(v=>[...v,{role:'assistant',text:'这轮没有生成可用候选。'+e.message}])}}
  finally{if(ctl.current===c){ctl.current=null;setAIBusy(false)}}
 }
 function stopAI(){invalidate();setError('已取消请求，原设计没有变更。');setChatMessages(v=>[...v,{role:'assistant',text:'已取消本轮调整，原设计保持不变。'}])}
 const apply=()=>{if(candidate)return message.warning('请先确认或放弃 AI 候选。');if(errorNow)return setError(errorNow);onApply(clone(layout))};
 const previewValues={Readings:reads,Summary:{ObjectCount:tiles.length,PointCount:known.size}};
 const releasedURL=runtimeURL(factory.ID)+'?mode=dashboard';
 return <Modal className="dashboard-design-modal" title="AI设计 · 排布局与数据面板" width="min(1320px,calc(100vw - 24px))" open={open} style={{top:12}} styles={{body:{maxHeight:'calc(100dvh - 140px)',overflowY:'auto'}}} destroyOnHidden maskClosable={false} onCancel={()=>{stopAI();onCancel()}} footer={<Space wrap><Button id="dashboardCancel" onClick={()=>{stopAI();onCancel()}}>取消</Button>{publishedVersion>0&&<Button href={releasedURL} target="_blank" rel="noopener">查看运行版本大屏 V{publishedVersion}（未配置时提示）</Button>}<Button type="primary" id="dashboardApplyDraft" disabled={!!candidate||aiBusy} onClick={apply}>应用到草稿</Button></Space>}>
 <Card size="small" title="AI排布局" style={{marginBottom:12}}><Space wrap><Typography.Text>一句话调整车间 / 设备位置，生成候选后核对再应用到当前草稿。</Typography.Text>{onOpenLayout&&<Button id="aiDesignOpenLayout" type="primary" onClick={()=>{stopAI();onOpenLayout()}}>一句话排布局</Button>}</Space></Card>
 <Alert type="info" message="下方为画面样式与数据面板。预览不显示虚构数值，应用仅改变本地草稿；保存、发布后才影响运行画面。" style={{marginBottom:12}}/>
 <div className="dashboard-designer-grid">
 <aside className="dashboard-design-controls">
 <Card size="small" title="1. 画面样式"><label className="dashboard-label">标题<Input id="dashboardTitle" maxLength={80} value={layout.Title} onChange={e=>change({Title:e.target.value})}/></label><label className="dashboard-label">主题<Select id="dashboardTheme" options={THEMES} value={layout.Theme} onChange={v=>change({Theme:v})}/></label><div className="dashboard-widths"><label className="dashboard-label">左栏宽度 %<InputNumber id="dashboardLeftWidth" min={20} max={36} precision={0} value={layout.LeftWidth} onChange={v=>v!==null&&change({LeftWidth:v})}/></label><label className="dashboard-label">右栏宽度 %<InputNumber id="dashboardRightWidth" min={20} max={36} precision={0} value={layout.RightWidth} onChange={v=>v!==null&&change({RightWidth:v})}/></label></div><Typography.Text type="secondary">没有组件的区域自动隐藏。</Typography.Text></Card>
 <Card size="small" title="2. 数据面板" extra={<Tag>{layout.Widgets.length}/12 · {totalRefs}/24点</Tag>}><Space wrap><Select id="dashboardAddType" value={addType} options={TYPES} onChange={setAddType} placeholder="选择组件"/><Button id="dashboardAddWidget" disabled={layout.Widgets.length>=12} onClick={()=>addWidget(addType)}>添加组件</Button></Space>{!layout.Widgets.length&&<><Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="还没有数据组件"/><Button id="dashboardQuick" block onClick={quick}>一键生成工业驾驶舱</Button><Typography.Text type="secondary" style={{display:'block',marginTop:6}}>优先使用当前工厂已绑定点位，预览不填充虚构读数。</Typography.Text></>}<div className="dashboard-widget-list">{layout.Widgets.map(w=><button type="button" key={w.ID} className={w.ID===active?'selected':''} data-widget={w.ID} onClick={()=>{setActive(w.ID);invalidate()}}><span>{w.Title||titleOf(w.Type)}</span><small>{ZONES.find(x=>x.value===w.Zone)?.label} · {titleOf(w.Type)}</small></button>)}</div>
 {widget&&<div className="dashboard-widget-editor"><label className="dashboard-label">组件标题<Input id="dashboardWidgetTitle" value={widget.Title} maxLength={80} onChange={e=>editWidget({Title:e.target.value})}/></label><label className="dashboard-label">组件类型<Select id="dashboardWidgetType" options={TYPES} value={widget.Type} onChange={v=>editWidget({Type:v,Title:titleOf(v),Refs:[],Text:'',AIText:false})}/></label><label className="dashboard-label">布局位置<Select id="dashboardWidgetZone" options={ZONES.map(z=>({...z,disabled:widget.Zone!==z.value&&layout.Widgets.filter(w=>w.Zone===z.value).length>=6}))} value={widget.Zone} onChange={v=>editWidget({Zone:v})}/></label>{widget.Type==='text'&&<label className="dashboard-label">静态说明（非实时，发布前请核对）<Input.TextArea id="dashboardWidgetText" maxLength={240} value={widget.Text||''} rows={3} onChange={e=>editWidget({Text:e.target.value,AIText:false})}/></label>}{widget.Type==='distribution'&&<Typography.Paragraph type="secondary">展示当前设备状态分布，使用实际运行状态；未接入/无法读取如实显示，不生成历史趋势。</Typography.Paragraph>}{needRefs(widget.Type)&&<RefPicker key={widget.ID} id="dashboardWidgetRef" tiles={tiles} known={known} refs={refsOf(widget)} excluded={usedOther} sameUnit={widget.Type==='compare'} limit={Math.max(0,Math.min(widget.Type==='point'?1:8,24-usedOther.size))} onChange={v=>editWidget({Refs:v})}/>}<Space wrap style={{marginTop:10}}><Button id="dashboardWidgetUp" onClick={()=>move(-1)} disabled={layout.Widgets[0]?.ID===active}>上移</Button><Button id="dashboardWidgetDown" onClick={()=>move(1)} disabled={layout.Widgets.at(-1)?.ID===active}>下移</Button><Button danger id="dashboardWidgetRemove" onClick={remove}>移除</Button></Space></div>}</Card>

 {factory.Dashboard&&<Button danger block onClick={async()=>{if(await confirm({title:'关闭自定义大屏？',message:'仅从当前草稿移除排版；已发布大屏不变，直到明确保存和发布。',danger:true,confirmLabel:'从草稿移除'}))onApply(null)}}>从草稿移除AI设计排版</Button>}
 {error&&<Alert type="error" message={error}/>}
 </aside>
 <section className="dashboard-design-preview"><Space wrap className="dashboard-preview-head"><b>4. 实时排版预览</b><Select size="small" aria-label="选择3D设备预览" value={selectedDevice?.ID} placeholder="选择设备预览" options={allTiles(factory).filter(x=>x.tile.Kind==='equipment'&&x.tile.Model).map(x=>({value:x.tile.ID,label:x.label}))} onChange={setSelectedDeviceID}/><Tag color={candidate?'green':'blue'}>{candidate?'AI 候选 · 尚未应用':'草稿预览'}</Tag><Button size="small" onClick={()=>sceneRef.current?.fit?.()}>设备复位</Button></Space><div className="dashboard-preview-frame" data-preview-zone={candidate?scope:'none'}><DashboardLayout layout={current} values={previewValues} preview={true} title={current.Title}>{options&&<Scene id="dashboardDesignerScene" options={options} version={factory.ID+'|'+factory.Revision} sceneRef={sceneRef}/>}</DashboardLayout></div><Typography.Text type="secondary" style={{display:'block',marginTop:8}}>配置预览显示真实布局与点位名称。实时值仅来自已发布运行态，不在此预览造数。</Typography.Text>{errorNow&&!candidate&&<Alert type="warning" message={errorNow} style={{marginTop:8}}/>}</section>
 <aside className="dashboard-ai-controls"> <Card size="small" title="3. AI设计（右侧）"><Button id="dashboardAIShow" block onClick={()=>{invalidate();setShowAI(v=>!v)}}>{showAI?'收起 AI 排版':'开始对话式调整'}</Button>{showAI&&<div className="dashboard-ai-fields"><div className="dashboard-ai-chat" aria-live="polite">{chatMessages.length?chatMessages.map((item,index)=><div key={index} className={'dashboard-ai-message '+item.role}><span>{item.role==='user'?'你':'AI'}</span><p>{item.text}</p></div>):<div className="dashboard-ai-message assistant"><span>AI</span><p>描述你想调整的区域和效果，我会先生成候选并同步到中间 3D 预览。</p></div>}</div>{dirty&&<Alert type="warning" message="先应用并保存当前草稿，再使用AI读取最新已保存点位。"/>}<label className="dashboard-label">本轮修改范围<Select id="dashboardAIScope" aria-label="本轮修改范围" value={scope} options={[{value:'',label:'整屏全部区域'},...ZONES.map(z=>({...z,label:'仅局部'+z.label}))]} onChange={v=>{invalidate();setScope(v)}}/></label>
 <Typography.Text type="secondary">{scope?'只替换'+scopeName+'的组件，其余区域、标题、主题和栏宽保持原样。':'采用后会替换整屏全部区域。如需保留其他面板，请指定局部区域。'}</Typography.Text>
 <PromptPresets id="dashboardAIPreset" kind="dashboard" refCount={aiRefs.length} disabled={aiBusy||dirty} onFill={changePrompt}/><Input.TextArea id="dashboardAIPrompt" value={prompt} maxLength={1600} rows={3} placeholder="例如：右侧改成当前设备详情，保留左侧生产概况，浅色玻璃工业风" onChange={e=>changePrompt(e.target.value)}/><Typography.Text type="secondary">只发送描述、修改范围、组件区域、点位代号和允许的单位。候选会先进入预览，不会自动写入草稿。</Typography.Text><RefPicker id="dashboardAIRef" tiles={tiles} known={known} refs={aiRefs} limit={24} showAlias disabled={aiBusy||dirty} onChange={v=>{invalidate();setAIRefs(v)}}/>
 <PointCheck key={JSON.stringify([factory.ID,factory.Revision,dirty,aiRefs])} factory={factory} refs={aiRefs} disabled={aiBusy||dirty}/>
 <details className="dashboard-scope-details"><summary>核对本轮结构和点位（{scopeName}）</summary>
 <p>发出的布局信息</p><pre>{JSON.stringify({Zone:scope,Structure:structure},null,2)}</pre>
 <p>以下为本地配置。未识别的单位不会发送。</p>
 {aiRefs.map((r,i)=>{const p=known.get(refKey(r))?.point;return <div key={refKey(r)}>p{i+1} · {p?.Source==='simulate'?'教学配置':p?.Source==='mqtt'&&p.SourceID&&p.Key?'已绑定 MQTT，待核对采样':'未接入'} · {p?.Unit||'单位未设置'}</div>})}
 </details>
 <Checkbox id="dashboardAIConsent" checked={consent} disabled={aiBusy||dirty} onChange={e=>setConsent(e.target.checked)}>同意发送上述匿名信息和我的描述，生成排版候选</Checkbox><Space wrap><Button id="dashboardAIGenerate" type="primary" loading={aiBusy} disabled={dirty||!consent||!prompt.trim()} onClick={generate}>同意并生成</Button>{aiBusy&&<Button onClick={stopAI}>取消请求</Button>}</Space> {candidate&&<Alert type="success" message={scopeName+'候选 · 未应用'} description={<div id="dashboardAIChanges"><p className="dashboard-ai-diff-summary">本轮只允许修改：{scope?scopeName:'整屏全部区域'}。保持不变：{lockedZones}。候选不会自动写入草稿。</p><div className="dashboard-ai-diff-list">{differences.length?differences.map((v,i)=><div key={i}>{v}</div>):'布局无变化'}</div></div>} action={<Space wrap><Button id="dashboardAIAccept" type="primary" onClick={accept}>采用方案</Button><Button id="dashboardAIReject" onClick={invalidate}>放弃</Button></Space>}/>}
 {undoLayout&&!candidate&&!aiBusy&&<Button id="dashboardAIUndo" onClick={undoProposal}>撤销上次采用</Button>}
 </div>}</Card>
 </aside>
 </div>
 </Modal>
}
