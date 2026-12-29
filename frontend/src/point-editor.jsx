import React,{useEffect,useRef,useState} from 'react';
import {Alert,App,Button,Card,Checkbox,Collapse,Empty,Form,Input,InputNumber,Modal,Select,Space,Tag,Typography} from 'antd';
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

export function PointEditor({open,tile,demo,publicDemo,onSave,onCancel}){
 const {message}=App.useApp(),confirm=useConfirm();
 const [points,setPoints]=useState([]),[edit,setEdit]=useState(null),[source,setSource]=useState('none'),[records,setRecords]=useState([]),[recordState,setRecordState]=useState(''),[discovering,setDiscovering]=useState(false),[parts,setParts]=useState([]),[partState,setPartState]=useState(''),[partBusy,setPartBusy]=useState(false),[error,setError]=useState('');
 const discoverCtl=useRef(null),partCtl=useRef(null);
 const canMQTT=!demo&&!publicDemo;
 const stopRequests=()=>{discoverCtl.current?.abort();partCtl.current?.abort();discoverCtl.current=null;partCtl.current=null};
 useEffect(()=>{if(open){stopRequests();setPoints(copyObject(tile.Points||[]));setEdit(null);setError('');setRecords([]);setRecordState('');setParts([]);setPartState('');setDiscovering(false);setPartBusy(false)}return stopRequests},[open,tile.ID]);
 function begin(p){stopRequests();setEdit(copyObject(p||defaultPoint()));setSource(sourceOf(p||defaultPoint()));setError('');setRecords([]);setRecordState('');setParts([]);setPartState('');setDiscovering(false);setPartBusy(false)}
 function patch(k,v){setEdit(p=>({...p,[k]:v}));setError('')}
 function switchSource(v){setSource(v);setEdit(p=>{
   let n=emptyTuple(p);
   if(v==='none'){n.Source='mqtt';if(!n.Address?.trim())n.Address=MISSING}
   if(v==='mqtt'){n.Source='mqtt'}
   if(v==='simulate'){n.Source='simulate';}
   if(v==='iotdb'||v==='http'){n.Source=v}
   return n;
 });setError('')}
 async function discover(){
  if(!canMQTT||discovering)return;discoverCtl.current?.abort();const ctl=new AbortController();discoverCtl.current=ctl;setDiscovering(true);setRecordState('');
  try{
   const d=await request('/api/studio/mqtt/discover?limit=2000',{signal:ctl.signal});
   if(ctl.signal.aborted)return;
   const xs=Array.isArray(d.Points)?d.Points.filter(r=>r.sourceID==='main'&&exactText(r.topic,512)&&!/[+#]/.test(r.topic)&&exactText(r.clientID,256)&&exactText(r.group,256)&&exactText(r.key,256)):[];
   const unique=[...new Map(xs.map(r=>[pointId(r),r])).values()];setRecords(unique);
   setRecordState(unique.length?'已发现 '+unique.length+' 个采集点':'暂未发现点位。请先到「设置 → 数据源」配置并启动只读采集，再刷新。');
  }catch(e){if(!ctl.signal.aborted)setRecordState('无法读取已发现点位：'+e.message)}
  finally{if(!ctl.signal.aborted)setDiscovering(false)}
 }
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
  const result=points.some(p=>p.ID===next.ID)?points.map(p=>p.ID===next.ID?next:p):[...points,next];
  // One explicit action applies the selected point to the in-memory factory draft.
  // Parent owns the separate final "保存草稿"; no API mutation occurs here.
  stopRequests();onSave(result);
 }
 function cancel(){stopRequests();if(edit){setEdit(null);setError('');return}onCancel()}
 async function remove(p){if(await confirm({title:'移除点位绑定',message:'移除 '+p.Name+'？仅更改草稿配置，保存草稿后生效。不会改变已发布运行版本。',danger:true,confirmLabel:'确认移除'}))onSave(points.filter(x=>x.ID!==p.ID))}
 const groupMap=new Map();for(const r of records){let k=groupId(r);if(!groupMap.has(k))groupMap.set(k,r)}
 const groups=[...groupMap.values()];const groupOptions=groups.map(r=>({value:groupId(r),label:r.group+' · '+r.clientID+(groups.some(x=>x!==r&&x.group===r.group&&x.clientID===r.clientID)?' · '+r.topic:'')}));
 if(source==='mqtt'&&edit?.Group&& !groupMap.has(ownGroup(edit)))groupOptions.unshift({value:ownGroup(edit),label:edit.Group+' · '+edit.ClientID+'（原绑定）'});
 const selectedGroup=edit?ownGroup(edit):'',matches=records.filter(r=>groupId(r)===selectedGroup);
 const keyOptions=matches.map(r=>({value:pointId(r),label:JSON.stringify(r.key)}));
 if(source==='mqtt'&&edit?.Key&&!matches.some(r=>pointId(r)===ownPoint(edit)))keyOptions.unshift({value:ownPoint(edit),label:JSON.stringify(edit.Key)+'（原绑定）'});
 const sourceOptions=[{value:'none',label:'未接入（暂不采集）'},...(canMQTT||source==='mqtt'?[{value:'mqtt',label:canMQTT?'MQTT 只读采集':'MQTT（保留原绑定，当前环境禁用采集）',disabled:!canMQTT&&source!=='mqtt'}]:[]),...(source==='simulate'?[{value:'simulate',label:'已有数据配置（保留）'}]:[]),...(source==='iotdb'?[{value:'iotdb',label:'历史 IoTDB 地址（未接入）'}]:[]),...(source==='http'?[{value:'http',label:'历史 HTTP 地址（未接入）'}]:[])];
 const partOptions=[{value:'',label:'整台设备（默认）'},...parts.map(name=>({value:name,label:partLabel(name)}))];if(edit?.Node&&!parts.includes(edit.Node))partOptions.push({value:edit.Node,label:'原绑定：'+partLabel(edit.Node)});
 return <Modal title={edit?(points.some(p=>p.ID===edit.ID)?'编辑点位':'新增点位'):'设备点位与运行信息'} open={open} width={edit?560:620} style={{top:24}} styles={{body:{maxHeight:'calc(100dvh - 160px)',overflowY:'auto'}}} onCancel={cancel} maskClosable={false} destroyOnHidden footer={edit?<Space><Button onClick={cancel}>取消</Button><Button type="primary" onClick={apply}>应用点位</Button></Space>:<Button onClick={onCancel}>关闭</Button>}>
 {!edit?<><div style={{display:'flex',justifyContent:'space-between',alignItems:'center',marginBottom:12}}><Typography.Text type="secondary">{points.length} 个点位 · 配置后另行保存草稿</Typography.Text><Button type="primary" onClick={()=>begin(null)}>＋ 新增点位</Button></div>{!points.length?<Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当前设备尚未配置点位"/>:<Space direction="vertical" size={8} style={{width:'100%'}}>{points.map(p=><Card key={p.ID} size="small" title={p.Name+(p.Unit?' · '+p.Unit:'')} extra={<Space size={4}><Button size="small" onClick={()=>begin(p)}>编辑</Button><Button size="small" danger onClick={()=>remove(p)}>移除</Button></Space>}><Space wrap><Tag color={sourceOf(p)==='mqtt'?'blue':p.Source==='simulate'?'default':'default'}>{initialLabel(p)}</Tag>{p.AlarmEnabled&&<Tag>报警规则</Tag>}<Typography.Text type="secondary">{p.Node?partLabel(p.Node):'整台设备'}</Typography.Text></Space></Card>)}</Space>}</>:<Form layout="vertical" requiredMark={false} onSubmitCapture={e=>e.preventDefault()}>
 <Form.Item label={<span>点位名称 <span style={{color:'#d4380d'}}>*</span></span>}><Input id="pointNameSimple" maxLength={64} placeholder="例如：进口压力" value={edit.Name||''} onChange={e=>patch('Name',e.target.value)} autoFocus/></Form.Item>
 <Form.Item label="单位"><Input id="pointUnitSimple" maxLength={16} placeholder="例如：bar、℃（可不填）" value={edit.Unit||''} onChange={e=>patch('Unit',e.target.value)}/></Form.Item>
 <Form.Item label="数据来源"><Select id="pointSourceSimple" value={source} options={sourceOptions} onChange={switchSource}/></Form.Item>
 {source==='none'&&<Typography.Paragraph type="secondary">暂未绑定采集点位，数据为空。</Typography.Paragraph>}
 {source==='mqtt'&&<><Space wrap style={{marginBottom:8}}><Button loading={discovering} disabled={!canMQTT} onClick={discover}>刷新已发现点位</Button>{edit.Key&&<Tag color="blue">已选点位</Tag>}</Space><Form.Item label="设备 / 分组"><Select id="pointMQTTGroup" showSearch optionFilterProp="label" value={edit.Group?selectedGroup:undefined} placeholder="选择设备或数据分组" options={groupOptions} disabled={!canMQTT} onChange={value=>{const r=groupMap.get(value);if(r)setEdit(p=>({...p,...toTuple({...r,key:''})}))}}/></Form.Item><Form.Item label="采集点位"><Select id="pointMQTTKey" showSearch optionFilterProp="label" value={edit.Key?ownPoint(edit):undefined} placeholder="选择已发现的点位" options={keyOptions} disabled={!canMQTT||!edit.Group} onChange={v=>{const r=matches.find(r=>pointId(r)===v);if(r)setEdit(p=>({...p,...toTuple(r)}))}}/></Form.Item>{recordState&&<Typography.Paragraph type="secondary">{recordState}</Typography.Paragraph>}</>}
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