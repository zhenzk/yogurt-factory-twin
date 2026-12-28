(()=>{'use strict';const $=id=>document.getElementById(id),token=()=>sessionStorage.getItem('studioToken')||'',headers=()=>token()?{'X-Twin-Token':token()}:{};
const make=(tag,txt,cls)=>{const el=document.createElement(tag);if(txt!=null)el.textContent=txt;if(cls)el.className=cls;return el};
function notify(t,bad=false){const e=$('message');if(!e)return;e.textContent=t;e.classList.toggle('error',bad);e.hidden=false;clearTimeout(notify.timer);notify.timer=setTimeout(()=>e.hidden=true,5000)}
async function request(path,opts={}){const ctl=new AbortController(),timer=setTimeout(()=>ctl.abort(),12000);try{const r=await fetch(path,{...opts,headers:{...headers(),...(opts.headers||{})},signal:opts.signal||ctl.signal,cache:'no-store'});const data=await r.json().catch(()=>({}));if(!r.ok){const e=new Error(data.error||'请求失败（HTTP '+r.status+'）');e.status=r.status;e.code=data.code;throw e}return data}finally{clearTimeout(timer)}}
const json=(path,method,data)=>request(path,{method,headers:{'Content-Type':'application/json'},body:JSON.stringify(data)});
const editorURL=(id,wid)=>wid?'/workshops/'+encodeURIComponent(id)+'/'+encodeURIComponent(wid)+'.html?edit=1':'/factory.html?id='+encodeURIComponent(id)+'&edit=1';
const runtimeURL=(id,wid)=>wid?'/runtime/workshops/'+encodeURIComponent(id)+'/'+encodeURIComponent(wid)+'.html':'/runtime/'+encodeURIComponent(id)+'.html';
function bindToken(){const b=$('token'),d=$('tokenDialog');if(!b||!d)return;b.onclick=()=>{$('tokenValue').value=token();d.showModal();$('tokenValue').focus()};$('tokenForm').onsubmit=e=>{e.preventDefault();const value=$('tokenValue').value.trim();if(value)sessionStorage.setItem('studioToken',value);else sessionStorage.removeItem('studioToken');d.close();location.reload()};$('cancelToken').onclick=()=>d.close()}
async function copy(str){if(navigator.clipboard&&isSecureContext){try{await navigator.clipboard.writeText(str);return true}catch{}}const t=make('textarea');t.value=str;t.style.position='fixed';t.style.opacity='0';document.body.append(t);t.select();const ok=document.execCommand('copy');t.remove();return ok}
function share(url){const d=$('shareDialog');if(!d)return;const u=new URL(url,location.origin);u.searchParams.set('screen','1');$('shareHost').value=u.hostname;$('sharePath').value=u.href;$('shareError').textContent='';const update=()=>{const host=$('shareHost').value.trim();if(!/^[A-Za-z0-9.-]+$/.test(host)&&host!=='[::1]'){$('shareError').textContent='请输入主机名或内网 IP，不含端口与路径';return false}$('shareError').textContent='';u.hostname=host;$('sharePath').value=u.href;return true};$('shareHost').oninput=update;$('shareForm').onsubmit=async e=>{e.preventDefault();if(!update())return;if(await copy(u.href)){d.close();notify('已复制运行链接')}else{$('sharePath').focus();$('sharePath').select();$('shareError').textContent='请选择并手动复制链接'}};$('cancelShare').onclick=()=>d.close();d.showModal()}
async function health(onMode){const el=$('health');if(!el)return;try{const h=await request('/api/health');el.textContent=h.ok?'服务在线':'服务异常';el.classList.toggle('bad',!h.ok);onMode?.(h.studioMode==='demo'?'demo':'production')}catch{el.textContent='服务待确认';el.classList.add('bad');onMode?.('unavailable')}}
function startHealth(onMode){health(onMode);const i=setInterval(()=>{if(!document.hidden)health(onMode)},30000);addEventListener('pagehide',()=>clearInterval(i),{once:true})}
// Exact reviewed built-in asset keys. User-uploaded asset IDs/names never become
// synthetic public paths, and model identifiers remain unchanged in saved data.
const assetCatalog=new Map(Object.entries({
 agv:['AGV 自动搬运车','仓储物流','搬运 小车 无人搬运'],
 aircompressor:['空气压缩机','公用工程','空压机 压缩空气'],
 boiler:['锅炉','公用工程','蒸汽 热源'],
 car:['厂区车辆','厂区环境','汽车 轿车'],
 chiller:['冷水机组','公用工程','冷却机组 制冷 冷机'],
 cip:['CIP 清洗站','生产设备','清洗 CIP'],
 coldstore:['冷库','厂房建筑','冷仓 冷藏库'],
 conveyor:['带式输送机','仓储物流','传送带 输送带'],
 fermenter:['不锈钢发酵罐','生产设备','发酵 罐体'],
 filler:['自动灌装机','生产设备','包装 灌装'],
 homogenizer:['均质机','生产设备','乳化 均质'],
 palletizer:['机器人码垛站','仓储物流','码垛机 机械臂'],
 pasteurizer:['板式巴氏杀菌机','生产设备','杀菌 巴氏 热交换'],
 silo:['原料奶仓','生产设备','料仓 储罐 牛奶'],
 truck:['物流货车','仓储物流','运输 卡车'],
 factorybuilding:['通用生产厂房','厂房建筑','生产车间 建筑'],
 energybuilding:['能源动力房','厂房建筑','能源车间 公用工程'],
 warehousebuilding:['仓储物流建筑','厂房建筑','仓库'],
 officebuilding:['三层行政楼（示意）','厂房建筑','办公楼 办公 行政'],
 'site-sign':['厂区指示牌（示意）','厂区环境','厂区标识牌 导视牌 路牌'],
 firehydrant:['室外消火栓（示意）','厂区环境','消防栓 消防设施'],
 landscapetree:['厂区绿化树（示意）','厂区环境','景观树 绿化 植物'],
 sanitaryskid:['通用卫生泵阀工艺撬','生产设备','卫生泵 阀组 流体输送'],
 cipdualskid:['通用双罐 CIP 清洗模块','生产设备','清洗 双罐'],
 platecoolerskid:['通用板式换热循环模块','生产设备','板换 热交换 冷却'],
 palletrack:['通用三层托盘货架','仓储物流','货架 仓储 托盘'],
 'concrete048-color':['工业混凝土地坪（ambientCG CC0）','工业地坪','水泥 混凝土','texture'],
 'epoxy-gray':['灰色环氧地坪','工业地坪','环氧 灰地面','texture'],
 'epoxy-green':['绿色环氧地坪','工业地坪','环氧 绿地面','texture'],
 'asphalt-industrial':['工业沥青道路','工业地坪','道路 柏油','texture'],
 'concrete-fine':['细纹混凝土','工业地坪','水泥 灰地坪','texture'],
 'diamond-steel':['花纹防滑钢板','金属表面','防滑钢板 菱形 花纹板','texture'],
 'brushed-steel':['拉丝不锈钢','金属表面','不锈钢 银色 拉丝','texture'],
 'ribbed-metal':['压型金属板','墙面材质','彩钢板 金属墙 波纹板','texture'],
 'industrial-brick':['工业砖墙','墙面材质','工业砖 红砖 砌墙','texture']
}).map(([stem,item])=>['builtin:'+stem,item]));
function assetLabel(a){const v=assetCatalog.get(a?.ID);return v?.[0]||String(a?.Name||'未命名资产')}
function assetCategory(a){const v=assetCatalog.get(a?.ID);return v?.[1]||(a?.Kind==='texture'?'自定义贴图':'自定义模型')}
function assetSearch(a){const v=assetCatalog.get(a?.ID);return [assetLabel(a),assetCategory(a),v?.[2],a?.Name,a?.ID].filter(Boolean).join(' ').toLowerCase()}
function thumb(model){const v=assetCatalog.get(model);if(!v)return null;const stem=model.slice(8);return v[3]==='texture'?'/assets/textures/'+stem+'.jpg':'/assets/thumbnails/'+stem+'.png'}
function imageFor(model,label){const src=thumb(model),box=make('div',null,'asset-thumb'),glyph=assetCatalog.get(model)?.[3]==='texture'||/贴图|材质/.test(label||'')?'贴图':'GLB';if(src){const img=make('img');img.src=src;img.alt=label;img.loading='lazy';img.decoding='async';img.onerror=()=>{img.remove();box.append(make('span',glyph,'asset-glyph'))};box.append(img)}else box.append(make('span',glyph,'asset-glyph'));return box}
window.StudioUI={$,token,headers,make,notify,request,json,editorURL,runtimeURL,bindToken,share,startHealth,copy,thumb,imageFor,assetLabel,assetCategory,assetSearch};
})();
/* Consistent application confirmation; never replaces the browser's global confirm.
 * A call owns one modal at a time. Dismissal, unavailable UI, or overlap fails closed. */
;(()=>{'use strict';
 let pending=false;
 window.StudioUI.confirmAction=function(options){
  if(pending||!document.body)return Promise.resolve(false);
  const {title='请确认操作',message='',confirmLabel='确认',danger=false}=typeof options==='string'?{message:options}:(options||{});
  const previous=document.activeElement,make=StudioUI.make;
  pending=true;
  return new Promise(resolve=>{
   const d=make('dialog',null,'studio-confirm-dialog');d.id='studioConfirmDialog';d.setAttribute('aria-labelledby','studioConfirmTitle');d.setAttribute('aria-describedby','studioConfirmMessage');
   const heading=make('header',null,'studio-confirm-head'),mark=make('span',danger?'!':'?','studio-confirm-mark'),h=make('h2',String(title));h.id='studioConfirmTitle';mark.setAttribute('aria-hidden','true');heading.append(mark,h);
   const msg=make('p',String(message),'studio-confirm-copy');msg.id='studioConfirmMessage';
   const footer=make('footer',null,'studio-confirm-actions'),cancel=make('button','取消','studio-confirm-cancel'),ok=make('button',String(confirmLabel),'studio-confirm-accept');
   cancel.id='studioConfirmCancel';ok.id='studioConfirmAccept';cancel.type=ok.type='button';cancel.autofocus=true;
   if(danger)d.classList.add('studio-confirm-danger');footer.append(cancel,ok);d.append(heading,msg,footer);
   let settled=false;
   const finish=result=>{
    if(settled)return;settled=true;cancel.disabled=ok.disabled=true;
    try{if(d.open)d.close()}catch{}
    d.remove();pending=false;
    if(previous?.isConnected&&typeof previous.focus==='function'){try{previous.focus({preventScroll:true})}catch{}}
    resolve(result===true);
   };
   cancel.addEventListener('click',()=>finish(false));ok.addEventListener('click',()=>finish(true));
   d.addEventListener('cancel',e=>{e.preventDefault();finish(false)});
   d.addEventListener('close',()=>finish(false));
   d.addEventListener('keydown',e=>{if(e.key==='Tab'){e.preventDefault();(document.activeElement===cancel?ok:cancel).focus()}});
   document.body.append(d);
   try{d.showModal();cancel.focus({preventScroll:true})}catch{finish(false)}
  })
 };
})();
