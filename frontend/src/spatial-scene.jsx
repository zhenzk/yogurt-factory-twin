import React,{useEffect,useRef,useState} from 'react';
import {Alert,Button,Space} from 'antd';
import './spatial-view.css';
export const floorOf=(t,w)=>w?.Floors?.find(f=>f.ID===t?.FloorID)||w?.Floors?.[0]||null;
export const floorsOf=w=>Array.isArray(w?.Floors)?w.Floors:[];
export const selectedFloor=(w,id,requested)=>{const fs=floorsOf(w),d=w?.Devices?.find(t=>t.ID===id);return d?floorOf(d,w):fs.find(f=>f.ID===requested)||fs[0]||null};
export const scopeTiles=(f,w,fl)=>w?(w.Devices||[]).filter(t=>!fl||floorOf(t,w)?.ID===fl.ID):f?.Workshops||[];
export function scopedEntries(f){return (f?.Workshops||[]).flatMap(t=>[{tile:t,wid:'',building:t.Kind!=='equipment',label:t.Name},...(t.Kind!=='equipment'?(t.Devices||[]).map(d=>({tile:d,wid:t.ID,floor:floorOf(d,t),building:false,label:[t.Name,floorOf(d,t)?.Name,d.Name].filter(Boolean).join(' / ')})):[])])}
export function Scene({options,version,sceneRef,onSelect,onPartSelect,onParts,onGeometry,onReady,id='scene',states,alarmParts,screenMode,dashboardFrame,dashboardTheme}){
 const host=useRef(null),status=useRef(null),cb=useRef({}),[broken,setBroken]=useState(''),[retry,setRetry]=useState(0);
 cb.current={onSelect,onPartSelect,onParts,onGeometry,onReady,states,alarmParts,screenMode:screenMode??options?.screenMode,dashboardFrame:dashboardFrame??options?.dashboardFrame,dashboardTheme:dashboardTheme??options?.dashboardTheme};
 useEffect(()=>{if(!options||!host.current)return;let active=true,v=null;setBroken('');try{
  if(!window.StudioRenderer)throw Error('三维引擎未加载');
  v=window.StudioRenderer.createPreview(host.current,{...options,screenMode:cb.current.screenMode,dashboardFrame:cb.current.dashboardFrame,dashboardTheme:cb.current.dashboardTheme,status:status.current,onSelect:t=>cb.current.onSelect?.(t),onPartSelect:n=>cb.current.onPartSelect?.(n),onParts:(n,info)=>cb.current.onParts?.(n,info),onGeometry:(id,d)=>cb.current.onGeometry?.(id,d),onContextLost:()=>{if(active)setBroken('三维画面暂时不可用，仍可使用目录。')}});
  sceneRef.current=v;if(cb.current.states)v.setStates(cb.current.states);if(cb.current.alarmParts)v.setPartAlarms?.(cb.current.alarmParts);cb.current.onReady?.(v);
 }catch(e){setBroken(e.message||'三维画面不可用')}
 return()=>{active=false;try{v?.dispose()}catch{}if(sceneRef.current===v)sceneRef.current=null};
 },[version,retry,!!options]);
 useEffect(()=>{if(states)sceneRef.current?.setStates?.(states)},[states]);useEffect(()=>{sceneRef.current?.setScreenMode?.(cb.current.screenMode===true)},[screenMode,options?.screenMode]);useEffect(()=>{if(cb.current.dashboardFrame)sceneRef.current?.setDashboardFrame?.(cb.current.dashboardFrame)},[dashboardFrame,options?.dashboardFrame]);useEffect(()=>{if(cb.current.dashboardTheme)sceneRef.current?.setDashboardTheme?.(cb.current.dashboardTheme)},[dashboardTheme,options?.dashboardTheme]);useEffect(()=>{if(alarmParts)sceneRef.current?.setPartAlarms?.(alarmParts)},[alarmParts]);
 return <section className="spatial-scene"><div ref={host} id={id} className="spatial-canvas" aria-label="交互式三维场景" tabIndex={0}/><span className="spatial-status" ref={status}/>{broken&&<div className="spatial-fallback"><Alert type="warning" message={broken} action={<Button onClick={()=>setRetry(r=>r+1)}>恢复三维</Button>}/></div>}</section>
}
export function SceneTools({sceneRef,children,workshop,detail}){return <Space size={6} wrap>{children}<Button onClick={()=>sceneRef.current?.zoom(1.25)}>－</Button><Button onClick={()=>sceneRef.current?.zoom(.8)}>＋</Button><Button onClick={()=>sceneRef.current?.fit()}>恢复视角</Button>{workshop&&!detail&&<Button onClick={()=>sceneRef.current?.toggleShell()}>切换外壳</Button>}</Space>}
export function fullscreen(){if(document.fullscreenElement)document.exitFullscreen?.().catch(()=>{});else document.documentElement.requestFullscreen?.().catch(()=>{})}
export function layoutExtent(factory){const m=Number(factory?.CellSize),boxes=(factory?.Workshops||[]).map(t=>{const x=t.X+(t.CenterOffsetX||0)+(t.PositionOffsetX||0),z=t.Z+(t.CenterOffsetZ||0)+(t.PositionOffsetZ||0);if(['piperack','trestle','fence','wall','road','gate'].includes(t.AreaKind)){const a=(t.Rotation||0)*Math.PI/180,c=Math.abs(Math.cos(a)),s=Math.abs(Math.sin(a)),hx=(t.W*c+t.D*s)/2,hz=(t.W*s+t.D*c)/2;return [x+t.W/2-hx,z+t.D/2-hz,x+t.W/2+hx,z+t.D/2+hz]}return[x,z,x+t.W,z+t.D]}).filter(b=>b.every(Number.isFinite));if(!boxes.length||!Number.isFinite(m)||m<=0)return '';return [Math.max(...boxes.map(b=>b[2]))-Math.min(...boxes.map(b=>b[0])),Math.max(...boxes.map(b=>b[3]))-Math.min(...boxes.map(b=>b[1]))].map(n=>Number((n*m).toFixed(2))).join(' × ')+' m'}
