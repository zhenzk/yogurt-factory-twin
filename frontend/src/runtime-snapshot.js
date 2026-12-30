import {useEffect,useState} from 'react';
import {request} from './api.js';

// Retry the idempotent snapshot read only. A permission or publication decision
// must never be interpreted as a transient outage. Keep one timer and request.
const waits=[2000,4000,8000,16000];
export function usePublishedSnapshot(id,client,reload){
 const [snap,setSnap]=useState(null),[error,setError]=useState(null);
 useEffect(()=>{
  setSnap(null);setError(null);
  if(!id||!client){setError(Error('缺少有效工厂标识或三维服务'));return}
  let active=true,timer,ctl,attempt=0,waiting=false;
  const read=async()=>{
   if(!active||ctl)return;
   clearTimeout(timer);waiting=false;ctl=new AbortController();
   try{
    const d=await request('/api/studio/runtime/'+encodeURIComponent(id)+'?compact=1',{signal:ctl.signal});
    if(!active)return;
    if(!d.Factory||!d.Release?.Version||!['demo','production'].includes(d.Mode))throw Error('发布快照无效');
    setError(null);setSnap(d)
   }catch(e){
    if(!active)return;
    const auth=[401,403].includes(e.status);
    waiting=!e.status||e.status>=500||[408,429].includes(e.status);
    const delay=waiting?waits[attempt++]:0;
    const text=auth?'需输入业务查看口令':e.code==='not_published'||e.status===404?'当前工厂尚未发布或已停用':waiting?'运行服务暂不可读':e.message;
    const hint=delay?'，'+delay/1000+' 秒后自动重试（'+attempt+'/'+waits.length+'）':waiting?'，请在网络恢复后重试':'';
    setError(Object.assign(new Error(text+hint),{status:e.status,code:e.code}));
    if(delay)timer=setTimeout(read,delay)
   }finally{ctl=null}
  };
  const online=()=>{if(waiting){attempt=0;read()}};
  window.addEventListener('online',online);read();
  return()=>{active=false;clearTimeout(timer);ctl?.abort();window.removeEventListener('online',online)}
 },[id,client,reload]);
 return {snap,error}
}
