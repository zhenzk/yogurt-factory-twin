import React,{useEffect,useLayoutEffect,useRef,useState} from 'react';
import {Button} from 'antd';
export default function CanvasActionMenu({point,title,items,onClose}){
 const ref=useRef(null),prev=useRef(document.activeElement),close=useRef(onClose),[pos,setPos]=useState({left:point.x+8,top:point.y+8,visibility:'hidden'});
 close.current=onClose;
 useLayoutEffect(()=>{const el=ref.current;if(!el)return;let w=el.offsetWidth,h=el.offsetHeight;setPos({left:Math.max(8,Math.min(point.x+8,window.innerWidth-w-8)),top:Math.max(8,Math.min(point.y+8,window.innerHeight-h-8)),visibility:'visible'});el.querySelector('button')?.focus({preventScroll:true})},[point]);
 useEffect(()=>{const outside=e=>{if(!ref.current?.contains(e.target))close.current()};const key=e=>{if(e.key==='Escape'){e.preventDefault();close.current();prev.current?.focus?.({preventScroll:true})}};const resize=()=>close.current();document.addEventListener('pointerdown',outside,true);document.addEventListener('keydown',key,true);window.addEventListener('resize',resize);return()=>{document.removeEventListener('pointerdown',outside,true);document.removeEventListener('keydown',key,true);window.removeEventListener('resize',resize)}},[]);
 function keyDown(e){if(!['ArrowDown','ArrowUp','Home','End','Tab'].includes(e.key))return;if(e.key==='Tab'){onClose();return}e.preventDefault();const buttons=[...ref.current.querySelectorAll('button')],i=buttons.indexOf(document.activeElement),n=buttons.length;if(n)buttons[e.key==='Home'?0:e.key==='End'?n-1:(i+(e.key==='ArrowUp'?-1:1)+n)%n].focus()}
 return <div ref={ref} id="canvasActionMenu" role="menu" aria-label="画布快捷操作" className="re-context-menu" style={pos} onKeyDown={keyDown} onContextMenu={e=>e.preventDefault()}><div className="re-context-title" title={title}>{title}</div>{items.map(x=><Button key={x.label} block type="text" danger={x.danger} role="menuitem" onClick={()=>{onClose();x.action()}}>{x.label}</Button>)}</div>
}
