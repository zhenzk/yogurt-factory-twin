import React,{useEffect,useMemo,useRef,useState} from 'react';
import {Alert,Button,Empty,Input,Modal,Pagination,Slider,Space,Tag,Typography} from 'antd';
import {Scene} from './spatial-scene.jsx';
import {headers} from './api.js';
import {partLabel} from './model-parts.js';

const PAGE=15;
const validName=n=>typeof n==='string'&&n.trim()&&Array.from(n).length<=120&&!/[\u0000-\u001f\u007f-\u009f\ufffd]/u.test(n);
const friendly=n=>{const label=partLabel(n);return label.endsWith(' · '+n)?label.slice(0,-(' · '+n).length):label};
export function PartManager({open,tile,assets=[],demo=false,publicDemo=false,onClose,onManagePoints,onPreviewPart}){
 const sceneRef=useRef(null),[names,setNames]=useState([]),[info,setInfo]=useState(null),[part,setPart]=useState(''),[query,setQuery]=useState(''),[page,setPage]=useState(1),[explosion,setExplosion]=useState(0);
 useEffect(()=>{setNames([]);setInfo(null);setPart('');setQuery('');setPage(1);setExplosion(0)},[open,tile?.ID,tile?.Model]);
 const counts=useMemo(()=>{const m=new Map();for(const p of tile?.Points||[]){const n=p.Node||'';m.set(n,(m.get(n)||0)+1)}return m},[tile?.Points]);
 const options=useMemo(()=>open&&tile?.Model?{page:'workshop',tiles:[{...tile,X:-tile.W/2,Z:-tile.D/2,Rotation:0,CenterOffsetX:0,CenterOffsetZ:0,PositionOffsetX:0,PositionOffsetZ:0,Elevation:0,Devices:[],Points:[]}],unit:1,connections:[],priorityIds:[tile.ID],detail:true,appearance:'asset',demo:false,dairyContext:false,assets,headers}:null,[open,tile,assets]);
 function receive(ns,details){const xs=[...new Set((Array.isArray(ns)?ns:[]).filter(validName))];setNames(xs);setInfo(details||{});if(part&&!xs.includes(part)){setPart('');sceneRef.current?.selectPart?.('')}}
 function select(n){if(n&&!names.includes(n))return;setPart(n);sceneRef.current?.selectPart?.(n);onPreviewPart?.(n)}
 function manage(n){onManagePoints?.(n)}
 function reset(){setExplosion(0);sceneRef.current?.explode?.(0);select('');sceneRef.current?.fit?.()}
 const filtered=names.filter(n=>!query||partLabel(n).toLocaleLowerCase().includes(query.toLocaleLowerCase())),actualPage=Math.min(page,Math.max(1,Math.ceil(filtered.length/PAGE))),pageNames=filtered.slice((actualPage-1)*PAGE,actualPage*PAGE);
 const missing=[...counts].filter(([n])=>n&&!names.includes(n)),missingTotal=missing.reduce((v,[,n])=>v+n,0);
 const canExplode=!!info?.canExplode;
 return <Modal open={open} onCancel={onClose} title={'设备部件管理'+(tile?.Name?' · '+tile.Name:'')} width={920} style={{top:20}} styles={{body:{maxHeight:'calc(100dvh - 150px)',overflowY:'auto'}}} destroyOnHidden footer={<Space wrap><Button id="partManageAllPoints" onClick={()=>manage(null)}>全部点位</Button><Button type="primary" id="partManagerClose" onClick={onClose}>完成</Button></Space>}>
 <Alert type="info" message="点击三维模型或部件名称即可定位；可以为该部件配置点位。整台设备与部件绑定相互独立，不改变原始模型。" style={{marginBottom:12}}/>
 <div style={{display:'grid',gridTemplateColumns:'repeat(auto-fit,minmax(min(100%,300px),1fr))',gap:16}}>
 <section style={{minWidth:0}}>
 {open&&options?<div style={{height:340,display:'flex',overflow:'hidden',borderRadius:8}}><Scene id="partManagerScene" options={options} version={tile.ID+'|'+tile.Model} sceneRef={sceneRef} onParts={receive} onPartSelect={select}/></div>:<Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当前没有可预览的 GLB 模型"/>}
 <Space wrap style={{marginTop:8}}>{canExplode&&<Button type="primary" id="partManagerExplodeButton" onClick={()=>{setExplosion(100);sceneRef.current?.explode?.(1)}}>爆炸拆解</Button>}<Button id="partManagerReset" disabled={!options} onClick={reset}>复原 / 恢复视角</Button><Tag color="blue">{part?friendly(part):'整台设备'}</Tag></Space>
 {canExplode?<><Typography.Text type="secondary" style={{display:'block',marginTop:12}}>拆解程度（仅当前预览）</Typography.Text><Slider id="partManagerExplode" min={0} max={100} value={explosion} onChange={v=>{setExplosion(v);sceneRef.current?.explode?.(v/100)}}/></>:<Typography.Paragraph type="secondary" style={{marginTop:8}}>{info?.status==='ready'?'该模型无法真实拆解；请在 Blender 分开建模并设置唯一部件名称。':info?.status==='failed'||!options?'无可用模型预览。上传独立命名部件的 GLB 后可拆解。':'正在读取模型结构…'}</Typography.Paragraph>}
 </section>
 <section style={{minWidth:0}}>
 <Space wrap style={{marginBottom:8}}><Tag color="blue">{names.length} 个可定位部件</Tag><Tag>{tile?.Points?.length||0} 个已配置点位</Tag></Space>
 <div style={{display:'flex',alignItems:'center',gap:8,marginBottom:8}}><Button id="partManagerWhole" type={!part?'primary':'default'} style={{flex:1,textAlign:'left'}} onClick={()=>select('')}>整台设备 · {counts.get('')||0} 点</Button><Button id="partManagerWholePoints" onClick={()=>manage('')}>配置点位</Button></div>
 <Input.Search id="partManagerSearch" placeholder="搜索模型部件" allowClear value={query} onChange={e=>{setQuery(e.target.value);setPage(1)}}/>
 {filtered.length>PAGE&&<div id="partManagerPagination" style={{margin:'8px 0'}}><Pagination size="small" current={actualPage} total={filtered.length} pageSize={PAGE} showSizeChanger={false} onChange={setPage}/></div>}
 <div id="partManagerList" style={{maxHeight:290,overflowY:'auto',marginTop:8}}>
 {pageNames.map(n=><div key={n} style={{display:'flex',alignItems:'center',gap:8,marginBottom:6}}><Button data-part={n} title={n} type={n===part?'primary':'default'} style={{flex:1,minWidth:0,overflow:'hidden',textOverflow:'ellipsis',textAlign:'left'}} onClick={()=>select(n)}>{friendly(n)} · {counts.get(n)||0} 点</Button><Button data-points-part={n} size="small" onClick={()=>manage(n)}>配置点位</Button></div>)}
 {!pageNames.length&&<Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={query?'未找到部件':!info&&options?'正在读取实际模型部件，若无法显示请保留整台设备绑定':'当前未发现可定位的唯一命名部件'}/>}
 </div>
 {!!part&&<Typography.Text type="secondary" title={part} style={{overflowWrap:'anywhere'}}>当前部件原名：{part}</Typography.Text>}
 {!!info?.ambiguous?.length&&<Alert type="warning" message={'模型存在 '+info.ambiguous.length+' 个重复原名，不能新绑定。请在 Blender 中设置唯一名称后重新导出。'} style={{marginTop:8}}/>}
 {!!missingTotal&&info&&<Alert type="warning" message={'有 '+missingTotal+' 个历史点位未匹配到当前唯一可定位部件。原绑定保留，可在全部点位中查看或重新关联。'} action={<Button size="small" onClick={()=>manage(null)}>查看</Button>} style={{marginTop:8}}/>}
 </section>
 </div>
 </Modal>
}
