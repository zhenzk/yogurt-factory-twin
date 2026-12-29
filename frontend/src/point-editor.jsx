import React,{useEffect,useRef,useState} from 'react';
import {Alert,App,Button,Card,Checkbox,Collapse,Empty,Form,Input,InputNumber,Modal,Pagination,Select,Space,Tag,Typography} from 'antd';
import {fetchLocal,request} from './api.js';
import {useConfirm} from './shared.jsx';
import {copyObject,uid} from './editor-geometry.js';

// No new server source type: the existing MQTT-without-exact-tuple representation
// is deliberately a not-connected point. It must never read simulated values.
const MISSING='待接入（未配置精确源）',TUPLE=['SourceID','Topic','ClientID','Group','Key'];
const hasTuple=p=>TUPLE.some(k=>!!p?.[k]);
const sourceOf=p=>p?.Source==='mqtt'?(hasTuple(p)?'mqtt':'none'):p?.Source||'none';
const emptyTuple=p=>({...p,SourceID:'',Topic:'',ClientID:'',Group:'',Key:''});
const defaultPoint=()=>({ID:uid(),Name:'',Unit:'',Node:'',Address:MISSING,Source:'mqtt',Min:0,Max:100,Base:50,PeriodSec:12,AlarmEnabled:false,AlarmLow:0,AlarmHigh:100});
const exactText=(s,max)=>typeof s==='string'&&s.length>0&&new TextEncoder().encode(s).length<=max&&!/[\u0000-\u001f\u007f-\u009f\ufffd]/u.test(s);
const runeLength=s=>Array.from(s||'').length;
const finite=n=>typeof n==='number'&&Number.isFinite(n);
const simValid=p=>[p.Min,p.Max,p.Base,p.PeriodSec].every(v=>finite(v)&&Math.abs(v)<=1e9)&&p.Min<p.Max&&p.Base>=p.Min&&p.Base<=p.Max&&p.PeriodSec>=2&&p.PeriodSec<=3600;
const groupId=r=>JSON.stringify([r.sourceID,r.topic,r.clientID,r.group]);
const pointId=r=>JSON.stringify([r.sourceID,r.topic,r.clientID,r.group,r.key]);
const ownGroup=p=>groupId({sourceID:p?.SourceID,topic:p?.Topic,clientID:p?.ClientID,group:p?.Group});
const ownPoint=p=>pointId({sourceID:p?.SourceID,topic:p?.Topic,clientID:p?.ClientID,group:p?.Group,key:p?.Key});
const toTuple=r=>({SourceID:r.sourceID,Topic:r.topic,ClientID:r.clientID,Group:r.group,Key:r.key});
const POINT_LIMIT=1000,FACTORY_POINT_LIMIT=50000,DISCOVERY_PAGE=200,BOUND_PAGE=25;
const isDisplayed=p=>p.Display!==false;
const validGroup=r=>r?.sourceID==='main'&&exactText(r.topic,512)&&!/[+#]/.test(r.topic)&&exactText(r.clientID,256)&&exactText(r.group,256);
const validRecord=r=>validGroup(r)&&exactText(r.key,256);
const groupFromID=id=>{try{const a=JSON.parse(id);if(!Array.isArray(a)||a.length!==4)return null;const r={sourceID:a[0],topic:a[1],clientID:a[2],group:a[3]};return validGroup(r)?r:null}catch{return null}};
const groupFromPoint=p=>groupFromID(ownGroup(p));
const groupLabel=r=>r.group+' · '+r.clientID+' · '+r.topic+(Number.isSafeInteger(r.pointCount)?' · '+r.pointCount+' 点':'');
const uniqueBy=(xs,key)=>[...new Map(xs.map(x=>[key(x),x])).values()];
const safeTotal=(n,fallback)=>Number.isSafeInteger(n)&&n>=0?n:fallback;
function discoveryURL({groups=false,group=null,offset=0,q=''}){const query=new URLSearchParams({limit:String(DISCOVERY_PAGE),offset:String(offset),q});if(groups)query.set('groups','1');if(group){for(const k of ['sourceID','topic','clientID','group'])query.set(k,group[k])}return '/api/studio/mqtt/discover?'+query.toString()}
const mqttPointName=r=>Array.from(r.key.trim()).slice(0,64).join('')||'MQTT 点位';
const initialLabel=p=>sourceOf(p)==='mqtt'?'MQTT · 已绑定':p?.Source==='simulate'?'已有数据配置':p?.Source==='iotdb'||p?.Source==='http'?'历史地址 · 未接入':'未接入';
function partLabel(name){
 if(!name)return '整台设备';
 // Known human-readable aliases only, preserving the exact original GLB node name.
 const names={motor:'电机',pump:'泵',tank:'罐体',valve:'阀门',sensor:'传感器',body:'主体',impeller:'叶轮',fan:'风扇',compressor:'压缩机',pipe:'管路',inlet:'入口',outlet:'出口',shell:'外壳'};
 const normalized=name.toLowerCase();const match=Object.keys(names).find(k=>normalized===k||normalized.startsWith(k+'_')||normalized.startsWith(k+'.')||normalized.startsWith(k+'-'));
 return match?names[match]+' · '+name:name;
}
function parseNodes(blob){
 // Parse only the bounded GLB JSON chunk, never execute model data or load external URIs.
 return (async()=>{
  if(blob.size<20||blob.size>32*1048576)throw Error('模型尺寸超出部件预览范围');
  const h=new DataView(await blob.slice(0,20).arrayBuffer());
  if(h.getUint32(0,true)!==0x46546c67||h.getUint32(4,true)!==2||h.getUint32(8,true)!==blob.size||h.getUint32(16,true)!==0x4e4f534a)throw Error('不是可读取的 GLB 2.0 模型');
  const len=h.getUint32(12,true);if(len<2||len>4*1048576||20+len>blob.size)throw Error('模型部件清单过大，无法读取');
  const gltf=JSON.parse(await blob.slice(20,20+len).text());
  const nodes=gltf.nodes||[];if(!Array.isArray(nodes)||nodes.length>20000)throw Error('模型部件数量超出预览范围');
  const meshes=new Set(),parents=new Map();
  nodes.forEach((n,i)=>{if(Number.isInteger(n?.mesh)&&n.mesh>=0&&n.mesh<(gltf.meshes||[]).length)meshes.add(i);for(const child of Array.isArray(n?.children)?n.children:[]){if(Number.isInteger(child)&&child>=0&&child<nodes.length){const prev=parents.get(child)||[];prev.push(i);parents.set(child,prev)}}});
  const visible=new Set(meshes),queue=[...meshes];
  for(let i=0;i<queue.length;i++){for(const parent of parents.get(queue[i])||[]){if(!visible.has(parent)){visible.add(parent);queue.push(parent)}}}
  const present=new Set();for(const [i,n] of nodes.entries()){if(present.size>=256)break;let v=n?.name;if(visible.has(i)&&typeof v==='string'&&v.trim()&&runeLength(v)<=120&&!/[\u0000-\u001f\u007f]/u.test(v))present.add(v)}
  return [...present];
 })();
}
async function modelParts(model,signal){
 if(!model) return [];
 const built=/^builtin:([a-z0-9-]+)$/.exec(model);
 let blob;
 if(built){
  const r=await fetch('/assets/glb/'+built[1]+'.glb',{credentials:'same-origin',redirect:'error',signal});
  if(!r.ok)throw Error('内置模型暂不可读取');
  const length=Number(r.headers.get('content-length'))||0;if(length>32*1048576)throw Error('模型太大');
  blob=await r.blob();
 }else{
  if(!/^[a-zA-Z0-9_-]{1,64}$/.test(model))throw Error('模型标识不可读取');
  blob=await fetchLocal('/api/studio/assets/'+encodeURIComponent(model),{blob:true,signal});
 }
 return parseNodes(blob);
}
const number=(label,id,value,onChange,props={})=><Form.Item label={label}><InputNumber id={id} style={{width:'100%'}} value={value} onChange={onChange} {...props}/></Form.Item>;

export function PointEditor({open,tile,demo,publicDemo,factoryOtherPoints=0,onSave,onCancel}){
 const {message}=App.useApp(),confirm=useConfirm();
 const [points,setPoints]=useState([]),[edit,setEdit]=useState(null),[source,setSource]=useState('none'),[records,setRecords]=useState([]),[recordState,setRecordState]=useState(''),[discovering,setDiscovering]=useState(false),[parts,setParts]=useState([]),[partState,setPartState]=useState(''),[partBusy,setPartBusy]=useState(false),[error,setError]=useState('');
 const [groups,setGroups]=useState([]),[groupState,setGroupState]=useState(''),[groupsLoading,setGroupsLoading]=useState(false),[groupInput,setGroupInput]=useState(''),[groupQuery,setGroupQuery]=useState(''),[groupOffset,setGroupOffset]=useState(0),[groupTotal,setGroupTotal]=useState(0),[pointInput,setPointInput]=useState(''),[pointQuery,setPointQuery]=useState(''),[pointOffset,setPointOffset]=useState(0),[pointTotal,setPointTotal]=useState(0);
 const [bulk,setBulk]=useState(false),[bulkGroup,setBulkGroup]=useState(''),[bulkSelection,setBulkSelection]=useState(new Map()),[bulkDisplay,setBulkDisplay]=useState(false),[selectingAll,setSelectingAll]=useState(false);
 const [boundQuery,setBoundQuery]=useState(''),[boundFilter,setBoundFilter]=useState('all'),[boundPage,setBoundPage]=useState(1),[marked,setMarked]=useState(new Set());
 const discoverCtl=useRef(null),groupCtl=useRef(null),bulkAllCtl=useRef(null),partCtl=useRef(null);
 const canMQTT=!demo&&!publicDemo;
 const stopRequests=()=>{discoverCtl.current?.abort();groupCtl.current?.abort();bulkAllCtl.current?.abort();partCtl.current?.abort();discoverCtl.current=groupCtl.current=bulkAllCtl.current=partCtl.current=null};
 function resetDiscovery(){setGroups([]);setGroupState('');setGroupsLoading(false);setGroupInput('');setGroupQuery('');setGroupOffset(0);setGroupTotal(0);setRecords([]);setRecordState('');setDiscovering(false);setPointInput('');setPointQuery('');setPointOffset(0);setPointTotal(0);setSelectingAll(false)}
 useEffect(()=>{if(open){stopRequests();setPoints(copyObject(tile.Points||[]));setEdit(null);setBulk(false);setBulkGroup('');setBulkSelection(new Map());setBulkDisplay(false);setMarked(new Set());setBoundQuery('');setBoundFilter('all');setBoundPage(1);setError('');resetDiscovery();setParts([]);setPartState('');setPartBusy(false)}return stopRequests},[open,tile.ID]);
 function begin(p){if(!p&&remaining<=0)return message.error('每个对象最多1000点、全厂最多50000点，请先移除不再需要的绑定。');stopRequests();setBulk(false);setEdit(copyObject(p||defaultPoint()));setSource(sourceOf(p||defaultPoint()));setError('');resetDiscovery();setParts([]);setPartState('');setPartBusy(false)}
 function beginBulk(){if(!canMQTT||remaining<=0)return;stopRequests();setEdit(null);setBulk(true);setBulkGroup('');setBulkSelection(new Map());setBulkDisplay(false);setError('');resetDiscovery();loadGroups(0,'')}
 function patch(k,v){setEdit(p=>({...p,[k]:v}));setError('')}
 function switchSource(v){setSource(v);if(v!=='mqtt'){discoverCtl.current?.abort();groupCtl.current?.abort();setDiscovering(false);setGroupsLoading(false)}setEdit(p=>{
   let n=emptyTuple(p);
   if(v==='none'){n.Source='mqtt';if(!n.Address?.trim())n.Address=MISSING}
   if(v==='mqtt'){n.Source='mqtt'}
   if(v==='simulate'){n.Source='simulate';}
   if(v==='iotdb'||v==='http'){n.Source=v}
   return n;
 });setError('')}
 async function loadGroups(offset=0,q=''){
  if(!canMQTT)return;groupCtl.current?.abort();const ctl=new AbortController();groupCtl.current=ctl;setGroupOffset(offset);setGroupQuery(q);setGroupsLoading(true);setGroupState('');setGroups([]);setGroupTotal(0);
  try{const d=await request(discoveryURL({groups:true,offset,q}),{signal:ctl.signal});if(ctl.signal.aborted)return;const xs=uniqueBy((Array.isArray(d.Groups)?d.Groups:[]).filter(validGroup),groupId);setGroups(xs);setGroupTotal(safeTotal(d.Total,safeTotal(d.GroupTotal,xs.length)));setGroupState(xs.length?'':'暂未发现分组。请先到「设置 → 数据源」配置并启动只读采集，或修改搜索条件。')}
  catch(e){if(!ctl.signal.aborted)setGroupState('无法读取分组：'+e.message)}finally{if(groupCtl.current===ctl)setGroupsLoading(false)}
 }
 async function loadPoints(group,offset=0,q=''){
  if(!canMQTT||!validGroup(group))return;discoverCtl.current?.abort();const ctl=new AbortController();discoverCtl.current=ctl;setPointOffset(offset);setPointQuery(q);setDiscovering(true);setRecordState('');setRecords([]);setPointTotal(0);
  try{const d=await request(discoveryURL({group,offset,q}),{signal:ctl.signal});if(ctl.signal.aborted)return;const xs=uniqueBy((Array.isArray(d.Points)?d.Points:[]).filter(r=>validRecord(r)&&groupId(r)===groupId(group)),pointId);setRecords(xs);setPointTotal(safeTotal(d.Total,xs.length));setRecordState(xs.length?'':'当前分组暂无匹配采集点。可刷新或修改搜索条件。')}
  catch(e){if(!ctl.signal.aborted)setRecordState('无法读取已发现点位：'+e.message)}finally{if(discoverCtl.current===ctl)setDiscovering(false)}
 }
 function discover(){if(!canMQTT)return;loadGroups(groupOffset,groupQuery);const group=bulk?groupFromID(bulkGroup):groupFromPoint(edit);if(group)loadPoints(group,pointOffset,pointQuery)}
 function chooseGroup(id){const group=groupFromID(id);if(!group)return;if(bulk)setBulkGroup(id);else setEdit(p=>({...p,...toTuple({...group,key:''})}));setPointInput('');loadPoints(group,0,'')}
 function selectedSourceGroup(){return bulk?groupFromID(bulkGroup):groupFromPoint(edit)}
 function searchPoints(q){const group=selectedSourceGroup();if(group)loadPoints(group,0,q)}
 const seenTuples=new Set(points.filter(p=>sourceOf(p)==='mqtt').map(ownPoint));
 const factoryPointCount=factoryOtherPoints+points.length,remaining=Math.max(0,Math.min(POINT_LIMIT-points.length,FACTORY_POINT_LIMIT-factoryPointCount));
 function addSelected(xs){const next=new Map(bulkSelection);for(const r of xs){if(validRecord(r)&&!seenTuples.has(pointId(r)))next.set(pointId(r),r)}if(next.size>remaining){message.error('所选点位超过剩余 '+remaining+' 个名额。请缩小范围；不会自动截断。');return false}setBulkSelection(next);return true}
 function toggleBulk(r,checked){const k=pointId(r);if(checked){addSelected([r])}else{const next=new Map(bulkSelection);next.delete(k);setBulkSelection(next)}}
 function clearPage(){const next=new Map(bulkSelection);for(const r of records)next.delete(pointId(r));setBulkSelection(next)}
 async function selectAllGroup(){
  const group=selectedSourceGroup();if(!canMQTT||!group||selectingAll||discovering||pointTotal>POINT_LIMIT)return;
  bulkAllCtl.current?.abort();const ctl=new AbortController();bulkAllCtl.current=ctl;setSelectingAll(true);
  try{const result=[];const expected=pointTotal;for(let offset=0;offset<expected;offset+=DISCOVERY_PAGE){const d=await request(discoveryURL({group,offset,q:pointQuery}),{signal:ctl.signal});if(ctl.signal.aborted)return;if(safeTotal(d.Total,-1)!==expected)throw Error('采集清单已变化，请刷新后重选');result.push(...(Array.isArray(d.Points)?d.Points:[]).filter(r=>validRecord(r)&&groupId(r)===groupId(group)))}
   if(ctl.signal.aborted)return;const unique=uniqueBy(result,pointId);if(unique.length!==expected)throw Error('采集清单已变化，请刷新后逐页选择');addSelected(unique);
  }catch(e){if(!ctl.signal.aborted)message.error('未应用批量选择：'+e.message)}finally{if(bulkAllCtl.current===ctl)setSelectingAll(false)}
 }
 function applyBulk(){if(!canMQTT||selectingAll||!bulkSelection.size)return;const added=[],existing=new Set(seenTuples);for(const r of bulkSelection.values()){const k=pointId(r);if(!validRecord(r)||existing.has(k))continue;existing.add(k);added.push({...defaultPoint(),...toTuple(r),Name:mqttPointName(r),Address:'',Display:bulkDisplay})}if(!added.length)return message.info('所选采集点已经绑定，无需重复添加。');if(added.length>remaining)return message.error('每个对象最多1000点、全厂最多50000点；此次未应用。');stopRequests();onSave([...points,...added])}
 async function loadParts(){
  if(!tile.Model||partBusy)return;partCtl.current?.abort();const ctl=new AbortController();partCtl.current=ctl;setPartBusy(true);setPartState('');
  const timer=setTimeout(()=>ctl.abort(),12000);
  try{const xs=await modelParts(tile.Model,ctl.signal);if(!ctl.signal.aborted){setParts(xs);setPartState(xs.length?'部件来自当前 GLB，名称保持原始绑定。':'当前模型未发现可命名部件，可使用整台设备。')}}
  catch(e){if(!ctl.signal.aborted)setPartState('部件暂不可读取，可使用整台设备或保留现有绑定。')}
  finally{clearTimeout(timer);if(partCtl.current===ctl){setPartBusy(false);if(ctl.signal.aborted)setPartState('部件读取未完成；可保留现有绑定。')}}
 }
 function fail(t){setError(t);return false}
 function apply(){
  if(!edit)return;
  let next={...edit,Name:String(edit.Name||'').trim(),Unit:String(edit.Unit||'').trim()};
  if(!next.Name||runeLength(next.Name)>64)return fail('请填写点位名称（最多64字）。');
  if(runeLength(next.Unit)>16)return fail('单位最多16字。');
  if(runeLength(next.Node)>120||runeLength(next.Address)>240)return fail('原部件名称或地址超出允许长度，请核对。');
  if(source==='none'){next={...emptyTuple(next),Source:'mqtt',Address:next.Address?.trim()?next.Address:MISSING}}
  else if(source==='mqtt'){
   next.Source='mqtt';
   if(next.SourceID!=='main'||!exactText(next.Topic,512)||/[+#]/.test(next.Topic)||!['ClientID','Group','Key'].every(k=>exactText(next[k],256)))return fail('请选择完整的 MQTT 设备/分组及点位，或在高级中填写既有的精确标识。');
  }else if(source==='simulate'){
   next={...emptyTuple(next),Source:'simulate'};
   if(!simValid(next))return fail('现有数据配置不完整，请保留原配置或选择未接入。');
  }else if(source==='iotdb'||source==='http'){
   next={...emptyTuple(next),Source:source};if(!next.Address?.trim())return fail('历史来源需要保留原地址备注；不会联网。');
  }else return fail('请选择数据来源。');
  if(next.AlarmEnabled&&['mqtt','simulate'].includes(source)){
   if(!finite(next.AlarmLow)||!finite(next.AlarmHigh)||next.AlarmLow>=next.AlarmHigh)return fail('报警下限必须小于上限。');
   if(source==='simulate'&&(next.AlarmLow<next.Min||next.AlarmHigh>next.Max))return fail('报警阈值需符合现有数据配置的范围。');
  }
  const prior=points.find(p=>p.ID===next.ID);if(!prior&&remaining<=0)return fail('每个对象最多1000点、全厂最多50000点。');if(source==='mqtt'&&(!prior||sourceOf(prior)!=='mqtt'||ownPoint(prior)!==ownPoint(next))&&points.some(p=>p.ID!==next.ID&&sourceOf(p)==='mqtt'&&ownPoint(p)===ownPoint(next)))return fail('该采集点已经绑定，请编辑已有点位，避免重复绑定。');
  const result=prior?points.map(p=>p.ID===next.ID?next:p):[...points,next];
  // One explicit action applies the selected point to the in-memory factory draft.
  // Parent owns the separate final "保存草稿"; no API mutation occurs here.
  stopRequests();onSave(result);
 }
 function cancel(){stopRequests();if(edit){setEdit(null);setError('');resetDiscovery();return}if(bulk){setBulk(false);setBulkSelection(new Map());setBulkGroup('');resetDiscovery();return}onCancel()}
 async function remove(p){if(await confirm({title:'移除点位绑定',message:'移除 '+p.Name+'？仅更改草稿配置，保存草稿后生效。不会改变已发布运行版本。',danger:true,confirmLabel:'确认移除'}))onSave(points.filter(x=>x.ID!==p.ID))}
 const currentGroup=selectedSourceGroup(),chosenGroup=bulk?bulkGroup:edit?.Group?ownGroup(edit):'';
 const groupOptions=groups.map(r=>({value:groupId(r),label:groupLabel(r)}));
 if(currentGroup&&!groups.some(r=>groupId(r)===chosenGroup))groupOptions.unshift({value:chosenGroup,label:groupLabel(currentGroup)+'（当前选择）'});
 const matches=currentGroup?records.filter(r=>groupId(r)===groupId(currentGroup)):[];
 const keyOptions=matches.map(r=>({value:pointId(r),label:JSON.stringify(r.key)}));
 if(!bulk&&source==='mqtt'&&edit?.Key&&!matches.some(r=>pointId(r)===ownPoint(edit)))keyOptions.unshift({value:ownPoint(edit),label:JSON.stringify(edit.Key)+'（原绑定）'});
 const boundFiltered=points.filter(p=>(boundFilter==='all'||(boundFilter==='visible')===isDisplayed(p))&&(!boundQuery||[p.Name,p.Unit,p.Key,p.Group,p.ClientID,p.Topic,p.Node].some(v=>String(v||'').toLocaleLowerCase().includes(boundQuery.toLocaleLowerCase()))));
 const boundCurrent=Math.min(boundPage,Math.max(1,Math.ceil(boundFiltered.length/BOUND_PAGE))),boundRows=boundFiltered.slice((boundCurrent-1)*BOUND_PAGE,boundCurrent*BOUND_PAGE);
 function markBound(id,checked){const n=new Set(marked);checked?n.add(id):n.delete(id);setMarked(n)}
 function markFiltered(){const n=new Set(marked);for(const p of boundFiltered)n.add(p.ID);setMarked(n)}
 function displayBulk(show){if(!marked.size)return;stopRequests();onSave(points.map(p=>marked.has(p.ID)?{...p,Display:show}:p))}
 const sourceOptions=[{value:'none',label:'未接入（暂不采集）'},...(canMQTT||source==='mqtt'?[{value:'mqtt',label:canMQTT?'MQTT 只读采集':'MQTT（保留原绑定，当前环境禁用采集）',disabled:!canMQTT&&source!=='mqtt'}]:[]),...(source==='simulate'?[{value:'simulate',label:'已有数据配置（保留）'}]:[]),...(source==='iotdb'?[{value:'iotdb',label:'历史 IoTDB 地址（未接入）'}]:[]),...(source==='http'?[{value:'http',label:'历史 HTTP 地址（未接入）'}]:[])];
 const partOptions=[{value:'',label:'整台设备（默认）'},...parts.map(name=>({value:name,label:partLabel(name)}))];if(edit?.Node&&!parts.includes(edit.Node))partOptions.push({value:edit.Node,label:'原绑定：'+partLabel(edit.Node)});
 const discoveryControls=<>
  <Space wrap style={{marginBottom:8}}><Button id="pointRefreshDiscovery" loading={groupsLoading||discovering} disabled={!canMQTT||selectingAll} onClick={discover}>刷新已发现点位</Button>{!bulk&&edit?.Key&&<Tag color="blue">已选点位</Tag>}</Space>
  <Form.Item label="搜索分组（设备标识、分组或主题）"><Input.Search id="pointGroupSearch" value={groupInput} placeholder="搜索采集分组" allowClear disabled={!canMQTT||selectingAll} onChange={e=>setGroupInput(e.target.value)} onSearch={v=>loadGroups(0,v)}/></Form.Item>
  <Form.Item label="设备 / 分组"><Select id="pointMQTTGroup" showSearch optionFilterProp="label" value={chosenGroup||undefined} placeholder="选择设备或数据分组" options={groupOptions} disabled={!canMQTT||groupsLoading||selectingAll} onChange={chooseGroup}/></Form.Item>
  {groupTotal>0&&<Pagination size="small" current={Math.floor(groupOffset/DISCOVERY_PAGE)+1} total={groupTotal} pageSize={DISCOVERY_PAGE} showSizeChanger={false} disabled={groupsLoading||selectingAll} showTotal={n=>n+' 个分组'} onChange={n=>loadGroups((n-1)*DISCOVERY_PAGE,groupQuery)}/>}
  {groupState&&<Typography.Paragraph type="secondary">{groupState}</Typography.Paragraph>}
  {currentGroup&&<Form.Item label="搜索当前分组的点位"><Input.Search id="pointDiscoverySearch" value={pointInput} placeholder="搜索原始点名" allowClear disabled={!canMQTT||selectingAll} onChange={e=>setPointInput(e.target.value)} onSearch={searchPoints}/></Form.Item>}
  {!bulk&&<Form.Item label="采集点位"><Select id="pointMQTTKey" showSearch optionFilterProp="label" value={edit?.Key?ownPoint(edit):undefined} placeholder="选择已发现的点位" options={keyOptions} disabled={!canMQTT||!currentGroup||discovering} onChange={v=>{const r=matches.find(r=>pointId(r)===v);if(r)setEdit(p=>({...p,...toTuple(r)}))}}/></Form.Item>}
  {bulk&&currentGroup&&<>
   <Space wrap style={{marginBottom:8}}><Button id="pointBulkPageSelect" disabled={!matches.some(r=>!seenTuples.has(pointId(r)))||discovering||selectingAll} onClick={()=>addSelected(matches)}>全选当前页</Button><Button id="pointBulkPageClear" disabled={!matches.some(r=>bulkSelection.has(pointId(r)))||discovering||selectingAll} onClick={clearPage}>取消当前页</Button><Button id="pointBulkGroupSelect" loading={selectingAll} disabled={pointTotal<=0||pointTotal>POINT_LIMIT||discovering} onClick={selectAllGroup}>全选本组匹配（最多1000）</Button></Space>
   {pointTotal>POINT_LIMIT&&<Typography.Paragraph type="secondary">当前分组匹配超过1000点，请缩小搜索范围或按页选择，不会自动截取。</Typography.Paragraph>}
   <div aria-label="发现的采集点位" style={{maxHeight:290,overflowY:'auto',border:'1px solid #e2e8f0',borderRadius:6,padding:8}}>{matches.length?matches.map(r=>{const id=pointId(r),already=seenTuples.has(id),checked=bulkSelection.has(id);return <div key={id} style={{display:'flex',justifyContent:'space-between',gap:8,padding:'6px 2px',borderBottom:'1px solid #edf1f5'}}><Checkbox aria-label={'选择采集点 '+r.key} checked={already||checked} disabled={already||selectingAll||(!checked&&bulkSelection.size>=remaining)} onChange={e=>toggleBulk(r,e.target.checked)}><span style={{overflowWrap:'anywhere',whiteSpace:'pre-wrap'}}>{JSON.stringify(r.key)}</span></Checkbox>{already&&<Tag>已绑定</Tag>}</div>}):<Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={discovering?'正在读取采集点位':'当前页暂无匹配点位'}/>}</div>
  </>}
  {pointTotal>0&&<Pagination size="small" current={Math.floor(pointOffset/DISCOVERY_PAGE)+1} total={pointTotal} pageSize={DISCOVERY_PAGE} showSizeChanger={false} disabled={discovering||selectingAll} showTotal={n=>n+' 个采集点'} onChange={n=>loadPoints(currentGroup,(n-1)*DISCOVERY_PAGE,pointQuery)}/>}
  {recordState&&<Typography.Paragraph type="secondary">{recordState}</Typography.Paragraph>}
 </>;
 return <Modal title={bulk?'批量绑定 MQTT 采集点':edit?(points.some(p=>p.ID===edit.ID)?'编辑点位':'新增点位'):'设备点位与运行信息'} open={open} width={bulk?780:edit?560:740} style={{top:24}} styles={{body:{maxHeight:'calc(100dvh - 160px)',overflowY:'auto'}}} onCancel={cancel} maskClosable={false} destroyOnHidden footer={bulk?<Space><Button onClick={cancel}>取消</Button><Button id="pointBulkApply" type="primary" disabled={!bulkSelection.size||selectingAll} onClick={applyBulk}>应用 {bulkSelection.size} 个绑定</Button></Space>:edit?<Space><Button onClick={cancel}>取消</Button><Button type="primary" onClick={apply}>应用点位</Button></Space>:<Button onClick={cancel}>关闭</Button>}>
 {bulk?<><Alert type="info" message="选择已有 MQTT 采集点；不修改采集源、不覆盖原绑定。配置只应用到本地草稿，仍需单独保存并发布。" style={{marginBottom:12}}/><Space wrap style={{marginBottom:12}}><Tag color="blue">已选择 {bulkSelection.size} / 剩余 {remaining} 个</Tag><Button id="pointBulkClear" size="small" disabled={!bulkSelection.size||selectingAll} onClick={()=>setBulkSelection(new Map())}>清空已选</Button><Checkbox id="pointBulkDisplay" checked={bulkDisplay} disabled={selectingAll} onChange={e=>setBulkDisplay(e.target.checked)}>新增点位默认在运行页显示</Checkbox></Space><Form layout="vertical">{discoveryControls}</Form><Typography.Paragraph type="secondary">批量绑定默认不在运行页展示。绑定后可按需选择关键点位默认显示；所有点位仍能在运行页搜索。跨分组、跨页保留已选项；默认名称来自原始点名。点位原名、消息主题及设备分组保持不变；已有精确绑定不重复添加。</Typography.Paragraph></>:!edit?<>
  <div style={{display:'flex',justifyContent:'space-between',alignItems:'center',gap:8,flexWrap:'wrap',marginBottom:12}}><Typography.Text type="secondary">{points.length} / {POINT_LIMIT} 个点位 · 默认显示 {points.filter(isDisplayed).length} 个 · 全厂 {factoryPointCount} / {FACTORY_POINT_LIMIT} 点</Typography.Text><Space wrap><Button type="primary" id="pointAddSingle" disabled={remaining<=0} onClick={()=>begin(null)}>＋ 新增点位</Button>{canMQTT&&<Button id="pointAddBulk" disabled={remaining<=0} onClick={beginBulk}>批量绑定 MQTT</Button>}</Space></div>
  <Alert type="info" message="绑定决定采集；默认展示只决定运行页优先显示哪些点位。隐藏点仍保留绑定、报警配置和完整检索。" style={{marginBottom:12}}/>
  <Space wrap style={{marginBottom:12}}><Input.Search id="pointBoundSearch" placeholder="搜索点位、原名或分组" value={boundQuery} allowClear onChange={e=>{setBoundQuery(e.target.value);setBoundPage(1)}}/><Select id="pointBoundDisplayFilter" value={boundFilter} style={{minWidth:120}} options={[{value:'all',label:'全部点位'},{value:'visible',label:'默认显示'},{value:'hidden',label:'默认隐藏'}]} onChange={v=>{setBoundFilter(v);setBoundPage(1)}}/></Space>
  {points.length>0&&<Space wrap style={{marginBottom:12}}><Typography.Text type="secondary">已选择 {marked.size} 个</Typography.Text><Button id="pointMarkFiltered" size="small" disabled={!boundFiltered.length} onClick={markFiltered}>全选搜索结果（{boundFiltered.length}）</Button><Button size="small" disabled={!marked.size} onClick={()=>setMarked(new Set())}>清空选择</Button><Button id="pointDisplayShow" size="small" disabled={!marked.size} onClick={()=>displayBulk(true)}>设为默认显示</Button><Button id="pointDisplayHide" size="small" disabled={!marked.size} onClick={()=>displayBulk(false)}>设为默认隐藏</Button></Space>}
  {boundFiltered.length>0&&<div id="pointBoundPagination"><Pagination size="small" current={boundCurrent} total={boundFiltered.length} pageSize={BOUND_PAGE} showSizeChanger={false} showTotal={n=>n+' 个匹配点位'} onChange={setBoundPage} style={{marginBottom:12}}/></div>}
  {!boundRows.length?<Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={points.length?'没有匹配点位':'当前设备尚未配置点位'}/>:<Space direction="vertical" size={8} style={{width:'100%'}}>{boundRows.map(p=><Card key={p.ID} size="small" title={<Checkbox aria-label={'选择点位 '+p.Name} checked={marked.has(p.ID)} onChange={e=>markBound(p.ID,e.target.checked)}>{p.Name+(p.Unit?' · '+p.Unit:'')}</Checkbox>} extra={<Space size={4}><Button size="small" onClick={()=>begin(p)}>编辑</Button><Button size="small" danger onClick={()=>remove(p)}>移除</Button></Space>}><Space wrap><Tag color={sourceOf(p)==='mqtt'?'blue':'default'}>{initialLabel(p)}</Tag><Tag color={isDisplayed(p)?'green':'default'}>{isDisplayed(p)?'默认显示':'默认隐藏'}</Tag>{p.AlarmEnabled&&<Tag>报警规则</Tag>}<Typography.Text type="secondary">{p.Node?partLabel(p.Node):'整台设备'}</Typography.Text>{sourceOf(p)==='mqtt'&&<Typography.Text type="secondary" ellipsis style={{maxWidth:220}} title={p.Key}>{p.Key}</Typography.Text>}</Space></Card>)}</Space>}
 </>:<Form layout="vertical" requiredMark={false} onSubmitCapture={e=>e.preventDefault()}>
 <Form.Item label={<span>点位名称 <span style={{color:'#d4380d'}}>*</span></span>}><Input id="pointNameSimple" maxLength={64} placeholder="例如：进口压力" value={edit.Name||''} onChange={e=>patch('Name',e.target.value)} autoFocus/></Form.Item>
 <Form.Item label="单位"><Input id="pointUnitSimple" maxLength={16} placeholder="例如：bar、℃（可不填）" value={edit.Unit||''} onChange={e=>patch('Unit',e.target.value)}/></Form.Item>
 <Form.Item label="数据来源"><Select id="pointSourceSimple" value={source} options={sourceOptions} onChange={switchSource}/></Form.Item>
 <Checkbox id="pointDefaultDisplay" checked={isDisplayed(edit)} onChange={e=>patch('Display',e.target.checked)}>默认在运行页显示此点位</Checkbox><Typography.Paragraph type="secondary">取消仅影响默认展示，不删除采集绑定。</Typography.Paragraph>
 {source==='none'&&<Typography.Paragraph type="secondary">暂未绑定采集点位，数据为空。</Typography.Paragraph>}
 {source==='mqtt'&&discoveryControls}
 {(source==='iotdb'||source==='http')&&<Form.Item label="原地址备注"><Input id="pointLegacyAddress" value={edit.Address||''} maxLength={240} onChange={e=>patch('Address',e.target.value)}/></Form.Item>}
 <Collapse ghost items={[
 {key:'part',label:'关联模型部件（可选）'+(edit.Node?' · '+partLabel(edit.Node):' · 整台设备'),children:<><Form.Item label="模型部件"><Select id="pointPartSimple" showSearch optionFilterProp="label" options={partOptions} value={edit.Node||''} onChange={v=>patch('Node',v)}/></Form.Item>{tile.Model?<Button size="small" loading={partBusy} onClick={loadParts}>读取当前模型部件</Button>:<Typography.Text type="secondary">当前设备没有 GLB 模型，可关联整台设备。</Typography.Text>}{partState&&<Typography.Paragraph type="secondary">{partState}</Typography.Paragraph>}</>},
 ...(source==='mqtt'&&canMQTT||source==='none'&&edit.Address&&edit.Address!==MISSING?[{key:'advanced',label:'高级 / 历史绑定（可选）',children:<>{source==='mqtt'&&<><Typography.Paragraph type="secondary">仅在已知采集标识且未发现点位时手工填写。保留原始字符，不自动裁剪空格。</Typography.Paragraph>{[['Topic','消息主题'],['ClientID','设备标识'],['Group','分组名称'],['Key','点位原名']].map(([k,label])=><Form.Item key={k} label={label}><Input id={'pointAdvanced'+k} value={edit[k]||''} onChange={e=>setEdit(p=>({...p,[k]:e.target.value,SourceID:'main'}))}/></Form.Item>)}</>}<Form.Item label="历史地址备注"><Input maxLength={240} value={edit.Address||''} onChange={e=>patch('Address',e.target.value)}/></Form.Item></>}]:[])
 ]}/>
 {(source==='mqtt'||source==='simulate'||edit.AlarmEnabled)&&<><Checkbox checked={!!edit.AlarmEnabled} onChange={e=>patch('AlarmEnabled',e.target.checked)}>配置报警（可选）</Checkbox>{edit.AlarmEnabled&&<div className="re-field-grid" style={{marginTop:12}}>{number('低于此值报警','pointAlarmLow',edit.AlarmLow,v=>patch('AlarmLow',v))}{number('高于此值报警','pointAlarmHigh',edit.AlarmHigh,v=>patch('AlarmHigh',v))}</div>}</>}
 {error&&<Alert showIcon type="error" message={error} style={{marginTop:12}}/>}
 <Typography.Paragraph type="secondary" style={{marginTop:12,marginBottom:0}}>应用点位只修改草稿；需另行保存，发布仍由维护人员确认。</Typography.Paragraph>
 </Form>}
 </Modal>
}