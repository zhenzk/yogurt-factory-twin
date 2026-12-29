import React,{useEffect,useRef,useState} from 'react';
import {headers,request,thumb} from './api.js';

// Shared across editor, chooser and settings. There is only one active GLB
// render, never a WebGL context per card. Queued work is visible-demand only.
const MAX_WAITING=24, MAX_PREVIEW_BYTES=512*1024;
const jobs=new Map(), waiting=[];let active=null;
const assetID=/^[0-9a-f]{32}$/;
const areaKinds=new Set(['road','parking','green','pool','fence','wall','gate','lamp','tree','charger','windturbine','solar','solarcarport','piperack','trestle','chimney','coolingtower','wastewater','substation','firepool','silos']);
const endpoint=id=>'/api/studio/assets/'+id;
const dynamic=a=>!!a&&assetID.test(a.ID||'')&&['model','texture'].includes(a.Kind)&&a.URL===endpoint(a.ID);
const sameFile=(a,b)=>a?.ID===b?.ID&&a?.Kind===b?.Kind&&a?.URL===b?.URL&&a?.Size===b?.Size;

async function loadPreview(job){
 const {asset,controller}=job,{signal}=controller;
 if(asset.Kind==='texture'){
  const blob=await request(endpoint(asset.ID),{blob:true,acceptTypes:['image/png','image/jpeg'],signal,timeout:15000});
  if(!blob.size||blob.size>8*1024*1024)throw Error('贴图预览不可用');
  return {blob,status:'ready',label:'贴图预览'};
 }
 try{
  const blob=await request(endpoint(asset.ID)+'/thumbnail',{blob:true,acceptTypes:['image/png','image/jpeg'],signal,timeout:12000});
  if(!blob.size||blob.size>MAX_PREVIEW_BYTES)throw Error('缩略图超出预算');
  return {blob,status:'ready',label:'已保存的模型缩略图'};
 }catch(e){if(e?.status!==404||signal.aborted)throw e}
 if(!job.allowGenerate)return {status:'unavailable',label:'尚未生成预览'};
 if(!window.StudioRenderer?.renderThumbnail)return {status:'failed',label:'三维预览引擎未加载'};
 const tile={ID:'thumbnail',Name:'模型预览',Kind:'equipment',Model:asset.ID,Color:'#83969d',X:0,Z:0,W:4,D:3,Rotation:0,ModelScale:1};
 const blob=await window.StudioRenderer.renderThumbnail({tile,assets:[asset],unit:1,headers,width:240,height:150,signal});
 if(signal.aborted)throw new DOMException('取消预览','AbortError');
 if(!(blob instanceof Blob)||blob.type!=='image/png'||!blob.size||blob.size>MAX_PREVIEW_BYTES)return {status:'failed',label:'模型预览不可用'};
 let saved=false;
 if(job.allowGenerate&&!signal.aborted){try{await request(endpoint(asset.ID)+'/thumbnail',{method:'PUT',headers:{'Content-Type':'image/png'},body:blob,signal,timeout:12000});saved=true}catch(e){if(signal.aborted)throw e}}
 return {blob,status:'ready',label:saved?'已生成并保存的模型缩略图':'本次模型预览（未缓存）'};
}
function settle(job,result){
 if(jobs.get(job.key)===job)jobs.delete(job.key);
 for(const subscriber of job.subscribers)try{subscriber.callback(result)}catch{}
 job.subscribers.clear();if(active===job)active=null;pump();
}
function pump(){
 if(active)return;
 while(waiting.length){const job=waiting.shift();if(!job.subscribers.size||job.controller.signal.aborted)continue;active=job;
  loadPreview(job).then(v=>settle(job,v),e=>settle(job,{status:'failed',label:e?.status===403?'暂无预览权限':'预览不可用'}));return}
}
function subscribe(asset,allowGenerate,callback){
 const key=asset.Kind+':'+asset.ID;let job=jobs.get(key);
 if(job&&!sameFile(job.asset,asset)){callback({status:'failed',label:'资产元数据不匹配'});return ()=>{}}
 if(!job){if(waiting.length>=MAX_WAITING){callback({status:'deferred',label:'等待预览队列'});return null}
  job={key,asset:{...asset},allowGenerate:false,controller:new AbortController(),subscribers:new Set()};jobs.set(key,job);waiting.push(job)}
 const subscriber={callback,allowGenerate};job.subscribers.add(subscriber);job.allowGenerate=[...job.subscribers].some(s=>s.allowGenerate);pump();
 return ()=>{job.subscribers.delete(subscriber);job.allowGenerate=[...job.subscribers].some(s=>s.allowGenerate);if(!job.subscribers.size){if(jobs.get(key)===job)jobs.delete(key);const i=waiting.indexOf(job);if(i>=0)waiting.splice(i,1);job.controller.abort()}};
}
function fixedThumb(id,tile){const known=id?thumb(id):null;if(known)return known;if(!id&&areaKinds.has(tile?.AreaKind))return '/assets/thumbnails/region-'+tile.AreaKind+'.png';return ''}

/** Accurate built-in thumbnails or lazy authenticated local assets. The
 * renderer receives only the validated local asset descriptor and never a
 * pasted URL. Every consumer owns and revokes its own Blob URL. */
export function AssetThumbnail({asset,tile,id=asset?.ID||tile?.Model||'',name=asset?.Name||tile?.Name||'资产',allowGenerate=false,variant='template'}){
 const host=useRef(null),[view,setView]=useState({status:'pending',src:'',label:'等待预览'}),source=fixedThumb(id,tile),isDynamic=dynamic(asset)&&asset.ID===id;
 const identity=source||(isDynamic?asset.Kind+':'+asset.ID:'none:'+id);
 useEffect(()=>{
  let alive=true,visible=false,inViewport=false,done=false,observer=null,cancel=null,retry=null,objectURL='';
  const show=v=>{if(alive)setView({...v,identity})};
  if(source){show({status:'ready',src:source,label:'内置素材预览'});return ()=>{alive=false}}
  if(!isDynamic){show({status:'unavailable',src:'',label:id?'资产预览不可用':'默认几何 / 无模型'});return ()=>{alive=false}}
  show({status:'pending',src:'',label:'等待预览'});
  const schedule=()=>{clearTimeout(retry);if(visible&&!done&&alive)retry=setTimeout(start,800+Math.random()*300)};
  const start=()=>{if(!alive||!visible||done||cancel)return;show({status:'pending',src:'',label:'正在加载预览'});cancel=subscribe(asset,!!allowGenerate,result=>{if(!alive)return;if(result.status==='deferred'){show({...result,src:''});schedule();return}done=true;if(result.blob){if(objectURL)URL.revokeObjectURL(objectURL);objectURL=URL.createObjectURL(result.blob);show({status:result.status,label:result.label,src:objectURL})}else show({...result,src:''})});if(!cancel)schedule()};
  const updateVisibility=()=>{visible=inViewport&&!document.hidden;if(visible)start();else if(!done){cancel?.();cancel=null;clearTimeout(retry);show({status:'pending',src:'',label:'等待预览'})}};
  document.addEventListener('visibilitychange',updateVisibility);if(typeof IntersectionObserver!=='undefined'&&host.current){observer=new IntersectionObserver(entries=>{inViewport=entries.some(e=>e.isIntersecting);updateVisibility()},{rootMargin:'80px'});observer.observe(host.current)}else{inViewport=true;updateVisibility()}
  return()=>{alive=false;document.removeEventListener('visibilitychange',updateVisibility);observer?.disconnect();clearTimeout(retry);cancel?.();if(objectURL)URL.revokeObjectURL(objectURL)};
 },[identity,asset?.URL,asset?.Size,allowGenerate]);
 const current=view.identity===identity?view:{status:'pending',src:'',label:'等待预览'},settings=variant==='settings',compact=variant==='compact',chooser=variant==='chooser';
 const className=settings?'rx-setting-thumb':compact?'re-model-placeholder':'re-model-placeholder';
 const style=settings?{position:'relative',overflow:'hidden'}:{display:'flex',alignItems:'center',justifyContent:'center',width:compact?40:'100%',height:compact?36:chooser?82:64,minWidth:compact?40:0,overflow:'hidden',fontSize:compact?9:12,textAlign:'center',position:'relative'};
 return <span ref={host} className={className} style={style} title={current.label} aria-label={name+' · '+current.label} data-thumbnail-state={current.status}>{current.src?<img src={current.src} alt={name+' · '+current.label} loading="lazy" style={{display:'block',width:'100%',height:'100%',maxHeight:'100%',objectFit:'contain'}} onError={()=>setView({status:'failed',src:'',label:'预览图不可用',identity})}/>:<span style={{padding:3,color:current.status==='failed'||current.status==='unavailable'?'#526071':'#66768a'}}>{current.label}</span>}</span>;
}
