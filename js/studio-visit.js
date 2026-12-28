(()=>{'use strict';
const $=id=>document.getElementById(id), el=(tag,text,cls)=>{const n=document.createElement(tag);if(text!=null)n.textContent=text;if(cls)n.className=cls;return n};
const ID=/^[a-zA-Z0-9_-]{1,64}$/;
const svg=(tag)=>document.createElementNS('http://www.w3.org/2000/svg',tag);
const reduced=window.matchMedia('(prefers-reduced-motion: reduce)');
const compact=window.matchMedia('(max-width: 780px)');
const AUTO_MS=15000, IDLE_MS=30000, CHECK_MS=15000;
const parsePath=()=>{const p=location.pathname, a=/^\/visit\/([a-zA-Z0-9_-]{1,64})\.html$/.exec(p), b=/^\/visit\/workshops\/([a-zA-Z0-9_-]{1,64})\/([a-zA-Z0-9_-]{1,64})\.html$/.exec(p);return a?{fid:a[1],wid:''}:b?{fid:b[1],wid:b[2]}:null};
let routePath=parsePath(),fid=routePath?.fid||'',wid='',selected='',root=null,snapshot=null,view=null,sceneEpoch=0,requestEpoch=0,busy=false,dead=false,fetchAbort=null,checkAbort=null,checkTimer=0,toastTimer=0,signature='',route=[],tourIndex=-1,tourComplete=false,introExpanded=false,introKey='' ,autoWanted=false,autoTimer=0,idleTimer=0,idleWaiting=false,showMap=!compact.matches,activeFloor=null;
const localPath=(w,floor)=> (w?'/visit/workshops/'+encodeURIComponent(fid)+'/'+encodeURIComponent(w)+'.html':'/visit/'+encodeURIComponent(fid)+'.html')+(w&&floor?'?floor='+encodeURIComponent(floor):'');
const apiPath=w=>'/api/studio/visit/'+encodeURIComponent(fid)+(w?'/workshops/'+encodeURIComponent(w):'');
const safeString=x=>typeof x==='string'?x:'';
const items=s=>Array.isArray(s?.Factory?.Workshops)?s.Factory.Workshops:[];
const stops=s=>Array.isArray(s?.Visit?.Stops)?s.Visit.Stops:[];
const assets=s=>Array.isArray(s?.Assets)?s.Assets:[];
const hasID=x=>typeof x==='string'&&ID.test(x);
const isSample=()=>fid.startsWith('sample-')||root?.Visit?.Sample===true||root?.Sample===true;
function assetURL(raw){
 if(typeof raw!=='string'||!raw.startsWith('/'))return '';
 try{const u=new URL(raw,location.origin);if(u.origin!==location.origin||u.username||u.password||u.search||u.hash)return '';
 const prefix='/api/studio/visit/'+encodeURIComponent(fid)+'/assets/';
 if(u.pathname.startsWith(prefix)&&ID.test(u.pathname.slice(prefix.length)))return u.pathname;
 if(/^\/assets\/glb\/[a-zA-Z0-9_-]+\.glb$/.test(u.pathname))return u.pathname;
 if(u.pathname==='/assets/textures/concrete048-color.jpg')return u.pathname;
 }catch{}
 return '';
}
function assetBy(id,s=snapshot){const a=assets(s).find(x=>x.ID===id);if(!a)return null;const url=assetURL(a.URL);return url?{...a,URL:url}:null}
function thumb(tile,s=root){const m=/^builtin:([a-zA-Z0-9_-]+)$/.exec(tile?.Model||'');return m&&assetBy(tile.Model,s)?'/assets/thumbnails/'+m[1]+'.png':''}
function rendererAssets(s){return assets(s).map(a=>{const url=assetURL(a.URL);return url?{...a,URL:url}:null}).filter(Boolean)}
const floorOf=(device,ws)=>{const fs=Array.isArray(ws?.Floors)?ws.Floors:[];return fs.find(f=>f.ID===device?.FloorID)||fs[0]||null};
function chooseFloor(w,deviceId,wanted){const fs=Array.isArray(w?.Floors)?w.Floors:[];if(!fs.length)return null;const item=(w.Devices||[]).find(t=>t.ID===deviceId);return item?floorOf(item,w):fs.find(f=>f.ID===wanted)||fs[0]}
function showFloors(){const wrap=$('visitFloorWrap'),select=$('visitFloorSelect');wrap.hidden=!activeFloor;select.replaceChildren();for(const f of currentWorkshop()?.Floors||[]){const o=el('option',f.Name||f.ID);o.value=f.ID;select.append(o)}if(activeFloor)select.value=activeFloor.ID;select.disabled=busy;}
function index(s=root){const map=new Map();for(const tile of items(s)){if(!hasID(tile.ID))continue;const building=tile.Kind!=='equipment';map.set(tile.ID,{tile,wid:building?tile.ID:'',building,subtitle:building?'参观区域':'设备'});if(building)for(const device of Array.isArray(tile.Devices)?tile.Devices:[]){if(hasID(device.ID))map.set(device.ID,{tile:device,wid:tile.ID,building:false,subtitle:[tile.Name,floorOf(device,tile)?.Name].filter(Boolean).join(' / '),floor:floorOf(device,tile)})}}return map}
function currentWorkshop(){return wid?items(snapshot).find(t=>t.ID===wid&&t.Kind!=='equipment'):null}
function currentTiles(){const w=currentWorkshop();return wid?(w?.Devices||[]).filter(t=>!activeFloor||floorOf(t,w)?.ID===activeFloor.ID):items(snapshot)}
function metadata(id){return stops(snapshot).find(s=>s.ID===id)||stops(root).find(s=>s.ID===id)||null}
function tileCaption(tile,building){const m=metadata(tile.ID);return safeString(m?.Purpose)|| (building?'进入参观区域':'了解设备用途')}
function makeIcon(name){const s=svg('svg'),u=svg('use');s.setAttribute('aria-hidden','true');u.setAttribute('href','/assets/studio-icons.svg#'+name);s.append(u);return s}
function notify(text){$('visitToast').textContent=text;$('visitToast').hidden=false;clearTimeout(toastTimer);toastTimer=setTimeout(()=>{$('visitToast').hidden=true},3500)}
function disposeView(){sceneEpoch++;if(view){try{view.dispose()}catch{}view=null};$('visitScene').replaceChildren()}
function clearPhoto(){const i=$('visitPhoto');i.onerror=null;i.removeAttribute('src');i.alt='';$('visitPhotoFigure').hidden=true;$('visitPhotoCaption').textContent=''}
function clearDetails(){
 root=null;snapshot=null;wid='';selected='';activeFloor=null;$('visitFloorWrap').hidden=true;signature='';route=[];tourIndex=-1;tourComplete=false;introExpanded=false;introKey='';stopAuto();
 disposeView();clearPhoto();$('visitDirectory').replaceChildren();$('visitRouteStops').replaceChildren();$('visitMap').replaceChildren();$('visitSearch').value='';
 for(const id of ['visitScopeTitle','visitIntroTitle','visitIntroduction','visitPurpose','visitBackWorkshop','visitCrumbDevice','visitDirectoryCount','visitRouteProgress','visitSceneStatus'])$(id).textContent='';
 $('visitSampleBadge').hidden=true;$('visitSampleNotice').hidden=true;$('visitDimensionHint').hidden=true;$('visitDimensionHint').textContent='';$('visitSearchWrap').hidden=true;$('visitPrioritize').hidden=true;$('visitPriorityHint').hidden=true;document.body.dataset.searchActive='false';$('visitTitle').textContent='工厂参观';document.title='工厂参观导览';$('visitExperience').hidden=true;$('visitBreadcrumb').hidden=true;
}
function gate(kind){
 clearDetails();$('visitGate').hidden=false;$('visitSkeleton').hidden=kind!=='loading';$('visitRetry').hidden=kind==='loading'||kind==='invalid';
 const copy={loading:['正在准备参观内容','请稍候，正在加载开放参观的区域。'],unavailable:['此参观内容暂未开放','参观链接可能已停用或未获得开放批准。请联系参观接待人员确认。'],offline:['暂时无法连接','请检查网络，或稍后重新打开参观链接。'],invalid:['参观链接不完整','请通过参观接待人员提供的链接打开工厂导览。']};
 const t=copy[kind]||copy.offline;$('visitGateTitle').textContent=t[0];$('visitGateText').textContent=t[1];
}
function errorKind(e){return [401,403,404].includes(e?.status)?'unavailable':'offline'}
async function getSnapshot(w,signal){
 const res=await fetch(apiPath(w),{method:'GET',cache:'no-store',credentials:'same-origin',signal,headers:{Accept:'application/json'}});
 if(!res.ok){const e=new Error('unavailable');e.status=res.status;throw e}
 const data=await res.json();if(!data?.Factory||data.Factory.ID!==fid||!data.Visit||!Array.isArray(data.Factory.Workshops)||!Array.isArray(data.Assets)){throw Error('invalid snapshot')}
 return data
}
function snapshotSig(full,scope){const compact=s=>({Factory:s.Factory,Visit:s.Visit,Assets:[...s.Assets].sort((a,b)=>String(a.ID).localeCompare(String(b.ID)))});return JSON.stringify([compact(full),compact(scope)])}
async function navigate(targetWid='',targetId='',opt={}){
 if(dead||!fid||targetWid&&!hasID(targetWid)||targetId&&!hasID(targetId))return false;
 requestEpoch++;const epoch=requestEpoch;fetchAbort?.abort();checkAbort?.abort();const ac=new AbortController();fetchAbort=ac;busy=true;clearTimeout(checkTimer);if(root)renderTour();
 if(!root)gate('loading');
 const timeout=setTimeout(()=>ac.abort(),12000);
 try{
 const full=await getSnapshot('',ac.signal),scope=targetWid?await getSnapshot(targetWid,ac.signal):full;
 if(dead||epoch!==requestEpoch)return false;
 if(targetWid&&!items(scope).some(t=>t.ID===targetWid&&t.Kind!=='equipment')){const e=Error('unavailable');e.status=404;throw e}
 const validIndex=index(full);
 if(targetId){const entry=validIndex.get(targetId);if(!entry||entry.building||entry.wid!==targetWid){const e=Error('unavailable');e.status=404;throw e}}
 const oldFloor=targetWid===wid?activeFloor?.ID:null;root=full;snapshot=scope;wid=targetWid;selected=targetId;activeFloor=chooseFloor(currentWorkshop(),selected,Object.hasOwn(opt,'floor')?opt.floor:oldFloor);showMap=!targetWid&&!targetId&&!compact.matches;signature=snapshotSig(root,snapshot);
 const nextPath=localPath(wid,activeFloor?.ID);if(location.pathname+location.search!==nextPath){if(opt.history!==false)history.pushState(null,'',nextPath);else if(activeFloor)history.replaceState(null,'',nextPath)}
 $('visitSearch').value='';buildRoute();present();buildScene();
 if(opt.focus){document.querySelector('.visit-sidebar').scrollTop=0;$('visitScopeTitle').focus({preventScroll:true});if(compact.matches)$('visitIntroTitle').scrollIntoView({block:'start'})}
 return true
 }catch(e){if(dead||epoch!==requestEpoch)return false;gate(errorKind(e));return false}
 finally{clearTimeout(timeout);if(epoch===requestEpoch){busy=false;fetchAbort=null;if(root){renderTour();showFloors()}scheduleCheck();scheduleAuto()}}
}
function scheduleCheck(){clearTimeout(checkTimer);if(dead||!root||busy)return;checkTimer=setTimeout(checkVisit,CHECK_MS)}
async function checkVisit(){
 if(dead||!root||busy||document.hidden){scheduleCheck();return}
 const epoch=requestEpoch,ac=new AbortController();checkAbort=ac;const timer=setTimeout(()=>ac.abort(),10000);
 try{const full=await getSnapshot('',ac.signal),scope=wid?await getSnapshot(wid,ac.signal):full;if(dead||epoch!==requestEpoch)return;
 const sig=snapshotSig(full,scope);if(sig!==signature){const valid=index(full),next=selected&&valid.get(selected)?.wid===wid?selected:'';root=full;snapshot=scope;selected=next;activeFloor=chooseFloor(currentWorkshop(),selected,activeFloor?.ID);if(activeFloor)history.replaceState(null,'',localPath(wid,activeFloor.ID));signature=sig;buildRoute();present();buildScene()}
 }catch(e){if(!dead&&epoch===requestEpoch){gate(errorKind(e))}}
 finally{clearTimeout(timer);if(checkAbort===ac)checkAbort=null;scheduleCheck()}
}
function showPhoto(id,label,illustrative,tile){
 clearPhoto();const a=id?assetBy(id,snapshot)||assetBy(id,root):null;
 const url=a?.Kind==='texture'?a.URL:(!id&&tile?thumb(tile):'');
 if(!url)return;
 const img=$('visitPhoto');img.onerror=()=>clearPhoto();img.src=url;img.alt=label+(id?'的参观图片':'的通用模型缩略图');
 $('visitPhotoCaption').textContent=id?(illustrative?'参观示意图片':'参观图片'):'通用模型示意';$('visitPhotoFigure').hidden=false
}
function renderGeometry(tile,dim){const hint=$('visitDimensionHint');hint.hidden=!tile;if(!tile){hint.textContent='';return}const u=wid&&tile.ID!==wid?1:snapshot.Factory.CellSize;hint.textContent='设计占地 '+Number((tile.W*u).toFixed(2))+' × '+Number((tile.D*u).toFixed(2))+' m · 未实测'+(dim?'；原模型几何（宽×深×高） '+dim.map(x=>Number(x.toFixed(2))).join(' × ')+' m，展示按占地适配。':tile.Model?'；原模型几何未取得。':'；未加载实际模型。')}
function updateQuickView(){const available=!!snapshot&&currentTiles().length>0,quick=$('visitQuick3D'),back=$('visitReturnIntro');
 quick.hidden=!available;back.hidden=!available;
 const fallback=$('visitSceneWrap').dataset.fallback==='true';
 quick.querySelector('span').textContent=fallback?'查看布局地图':selected?'定位设备三维':wid?'查看车间三维':'查看厂区三维';
}
function showIntroduction(){
 const ws=currentWorkshop(),tile=selected?currentTiles().find(t=>t.ID===selected):null,m=tile?metadata(tile.ID):ws?metadata(ws.ID):null,visit=root.Visit;
 $('visitIntroLabel').textContent=tile?'设备介绍':ws?'车间介绍':'欢迎参观';
 $('visitIntroTitle').textContent=tile?.Name||ws?.Name||safeString(visit.Title)||root.Factory.Name||'开放参观区域';
 const key=wid+'|'+selected;if(key!==introKey){introKey=key;introExpanded=false}syncIntro();
 const purpose=safeString(m?.Purpose);$('visitPurpose').textContent=purpose;$('visitPurpose').hidden=!purpose;
 const description=tile||ws?safeString(m?.Intro):safeString(visit.Intro);
 $('visitIntroduction').textContent=description||(tile?'设备用途介绍尚未提供。可继续浏览其他开放设备。':ws?'此区域的详细介绍尚未提供。可从设备目录继续参观。':'请选择地图中的区域或使用参观目录，了解开放参观内容。');
 renderGeometry(tile||ws,tile?view?.dimensions?.(tile.ID):null);
 showPhoto(tile||ws?m?.Photo:visit.Photo,$('visitIntroTitle').textContent,tile||ws?!!m?.Illustrative:!!visit.Illustrative,tile||ws);
 $('visitReturn').hidden=!wid&&!selected;$('visitReturn').querySelector('span').textContent=selected&&wid?'返回车间':selected?'返回全厂':'返回全厂';
}
function breadcrumbs(){
 $('visitBreadcrumb').hidden=false;
 $('visitBackFactory').setAttribute('aria-current',!wid&&!selected?'page':'false');
 const ws=currentWorkshop(),wb=$('visitBackWorkshop');wb.hidden=!wid;wb.textContent=(ws?.Name||'')+(activeFloor?' / '+activeFloor.Name:'');wb.setAttribute('aria-current',wid&&!selected?'page':'false');
 $('visitWorkshopSep').hidden=!wid;$('visitDeviceSep').hidden=!selected;$('visitCrumbDevice').hidden=!selected;
 $('visitCrumbDevice').textContent=selected?currentTiles().find(t=>t.ID===selected)?.Name||'':'';
}
function present(){
 if(!root||!snapshot)return;
 $('visitGate').hidden=true;$('visitExperience').hidden=false;document.body.dataset.visitScope=selected?'device':wid?'workshop':'factory';
 const title=safeString(root.Visit.Title)||safeString(root.Factory.Name)||'工厂参观';
 $('visitTitle').textContent=title;$('visitTitle').title=title;document.title=title+' · 工厂参观导览';$('visitSampleBadge').hidden=!isSample();$('visitSampleNotice').hidden=!isSample();$('visitSearchWrap').hidden=!index(root).size;
 showFloors();$('visitLevel').textContent=selected?'设备特写':wid?(activeFloor?activeFloor.Name+' · 车间漫游':'车间漫游'):'厂区漫游';
 $('visitScopeTitle').textContent=selected?currentTiles().find(t=>t.ID===selected)?.Name||'设备':currentWorkshop()?.Name||'全厂空间';
 $('visitGuide').textContent=selected?'拖动旋转 · 滚动缩放 · 重置恢复全景':wid?'点击设备查看用途 · 拖动旋转 · 滚动缩放':'点击建筑进入车间 · 拖动旋转 · 滚动缩放';
 $('visitMapTitle').textContent=wid?(activeFloor?activeFloor.Name+'地图':'车间地图'):'厂区地图';$('visitDirectoryTitle').textContent=wid?'开放设备':'开放参观区域';
 breadcrumbs();showIntroduction();renderDirectory();renderMap();renderTour();updateQuickView();syncIntro()
}
function renderDirectory(){
 if(!root||!snapshot)return;
 const text=$('visitSearch').value.trim().toLocaleLowerCase(), all=index(root);let entries;document.body.dataset.searchActive=String(!!text);
 if(text){entries=[...all.values()].filter(e=>[e.tile.Name,e.subtitle,metadata(e.tile.ID)?.Purpose,metadata(e.tile.ID)?.Name].some(v=>safeString(v).toLocaleLowerCase().includes(text)))}else entries=currentTiles().map(t=>all.get(t.ID)).filter(Boolean);
 $('visitDirectoryCount').textContent=entries.length+' 项';
 $('visitDirectoryTitle').textContent=text?'搜索结果':wid?'开放设备':'开放参观区域';
 const host=$('visitDirectory');host.replaceChildren();
 for(const entry of entries){
  const {tile,building}=entry,b=el('button',null,'directory-item');b.type='button';b.dataset.tile=tile.ID;b.dataset.workshop=entry.wid;b.setAttribute('aria-label',(building?'进入':'查看')+tile.Name);
  if(selected===tile.ID)b.setAttribute('aria-current','true');
  const icon=el('span',null,'item-icon'),url=thumb(tile);if(url){const img=el('img');img.src=url;img.alt='';img.loading='lazy';img.decoding='async';img.onerror=()=>icon.replaceChildren(makeIcon(building?'layers':'cube'));icon.append(img)}else icon.append(makeIcon(building?'layers':'cube'));
  const label=el('span',null,'item-label');label.append(el('strong',tile.Name),el('small',text&&entry.wid&&!building?entry.subtitle+' · '+tileCaption(tile,false):tileCaption(tile,building)));
  b.append(icon,label,el('span','›','directory-chevron'));b.onclick=()=>activate(entry);host.append(b)
 }
 if(!entries.length)host.append(el('p',text?'没有匹配的参观对象。试试其他名称。':activeFloor?'当前楼层暂无开放参观对象。':'当前区域暂无开放参观对象。','directory-empty'))
}
function renderMap(){
 const host=$('visitMap');host.replaceChildren();if(!snapshot)return;
 const ts=currentTiles().filter(t=>[t.X,t.Z,t.W,t.D].every(Number.isFinite)&&t.W>0&&t.D>0);
 if(!ts.length){const text=svg('text');text.setAttribute('x','150');text.setAttribute('y','86');text.setAttribute('text-anchor','middle');text.textContent='暂无参观区域';host.append(text);return}
 const minX=Math.min(...ts.map(t=>t.X)),minZ=Math.min(...ts.map(t=>t.Z)),spanX=Math.max(...ts.map(t=>t.X+t.W))-minX,spanZ=Math.max(...ts.map(t=>t.Z+t.D))-minZ,scale=Math.min(268/Math.max(1,spanX),132/Math.max(1,spanZ));
 const offsetX=(300-spanX*scale)/2,offsetY=(164-spanZ*scale)/2,all=index(root);
 for(const tile of ts){const g=svg('g'),r=svg('rect'),entry=all.get(tile.ID);if(!entry)continue;
 const x=offsetX+(tile.X-minX)*scale,y=offsetY+(tile.Z-minZ)*scale,w=Math.max(4,tile.W*scale-1),h=Math.max(4,tile.D*scale-1);
 g.dataset.tile=tile.ID;g.dataset.selected=String(selected===tile.ID);g.setAttribute('tabindex','0');g.setAttribute('role','button');g.setAttribute('aria-label',(entry.building?'进入':'查看')+tile.Name);
 for(const [k,v] of Object.entries({x,y,width:w,height:h,rx:2}))r.setAttribute(k,String(v));g.append(r);
 const title=svg('title');title.textContent=tile.Name;g.append(title);
 if(w>=35&&h>=16){const t=svg('text');t.setAttribute('x',String(x+w/2));t.setAttribute('y',String(y+h/2+4));t.setAttribute('text-anchor','middle');const cap=Math.max(1,Math.floor(w/12));const name=safeString(tile.Name);t.textContent=name.length>cap?name.slice(0,Math.max(1,cap-1))+'…':name;g.append(t)}
 g.onclick=()=>activate(entry);g.onkeydown=e=>{if(e.key==='Enter'||e.key===' '){e.preventDefault();activate(entry)}};host.append(g)
 }
}
function mapVisibility(){
 const fallback=$('visitSceneWrap').dataset.fallback==='true';$('visitMapCard').hidden=!showMap&&!fallback;$('visitMapToggle').setAttribute('aria-expanded',String(showMap||fallback));$('visitMapClose').hidden=fallback;$('visitMapToggle').disabled=fallback
}
function fallback(title,text){
 disposeView();$('visitPrioritize').hidden=true;$('visitPriorityHint').hidden=true;$('visitSceneWrap').dataset.fallback='true';$('visitSceneMessage').hidden=false;$('visitSceneMessageTitle').textContent=title;$('visitSceneMessageText').textContent=text;$('visitRebuild').hidden=false;
 for(const id of ['visitZoomOut','visitZoomIn','visitReset'])$(id).disabled=true;
 mapVisibility();updateQuickView()
}
function priorityIds(){const available=new Set(currentTiles().map(t=>t.ID));const ordered=[selected,...route.map(s=>wid?s.id:(s.entry.wid||s.id))];return [...new Set(ordered.filter(id=>available.has(id)))]}
function priorityButton(){const tile=currentTiles().find(t=>t.ID===selected);const available=!!(tile?.Model&&assetBy(tile.Model,snapshot)&&view?.prioritize);const placeholder=available&&view.prioritize(selected)==='placeholder';$('visitPrioritize').hidden=!placeholder;$('visitPriorityHint').hidden=!placeholder}
function buildScene(){
 disposeView();renderGeometry(currentTiles().find(t=>t.ID===selected)||currentWorkshop(),null);$('visitPrioritize').hidden=true;$('visitPriorityHint').hidden=true;$('visitSceneWrap').dataset.fallback='false';$('visitSceneMessage').hidden=true;$('visitRebuild').hidden=true;
 for(const id of ['visitZoomOut','visitZoomIn','visitReset'])$(id).disabled=false;
 const ts=currentTiles();mapVisibility();updateQuickView();
 if(!ts.length){fallback('暂无开放参观空间',wid?'当前区域尚没有可展示的对象，可返回全厂参观。':'当前暂无开放参观对象，请联系参观接待人员。');$('visitRebuild').hidden=true;return}
 const epoch=sceneEpoch;
 try{
 view=window.StudioRenderer.createPreview($('visitScene'),{appearance:'visit',page:wid?'workshop':'factory',dairyContext:isSample(),onGeometry:(id,dim)=>{const tile=currentTiles().find(t=>t.ID===selected);if(tile?.ID===id)renderGeometry(tile,dim)},tiles:ts,priorityIds:priorityIds(),unit:wid?1:snapshot.Factory.CellSize,environment:snapshot.Factory.Environment,floor:activeFloor,workshop:activeFloor?currentWorkshop():null,floorWidth:activeFloor?currentWorkshop().W*snapshot.Factory.CellSize:undefined,floorDepth:activeFloor?currentWorkshop().D*snapshot.Factory.CellSize:undefined,groundColor:snapshot.Factory.GroundColor||'#bfcac5',groundTexture:assetBy(snapshot.Factory.GroundTexture)?snapshot.Factory.GroundTexture:'',assets:rendererAssets(snapshot),headers:()=>({}),status:$('visitSceneStatus'),
 onSelect:tile=>{if(epoch!==sceneEpoch)return;const entry=index(root).get(tile.ID);if(entry)activate(entry)},
 onContextLost:()=>{if(epoch===sceneEpoch)fallback('三维画面暂时不可用','仍可使用地图、目录和参观路线，查看已开放的介绍内容。')}
 });
 if(selected){view?.prioritize?.(selected);view?.focusTile?.(selected);priorityButton()}
 }catch{fallback('三维画面暂时不可用','当前浏览器可能不支持三维画面，仍可通过地图、目录和参观路线浏览。')}
}
async function activate(entry,opts={}){
 if(!entry||!root||dead)return false;
 const searching=!!$('visitSearch').value.trim();
 if(!opts.tour)pauseForInteraction();
 if(searching)$('visitSearch').value='';
 if(entry.building) {if(entry.wid===wid){selected='';present();priorityButton();view?.fit?.();return true}return navigate(entry.wid,'',{focus:!opts.tour})}
 if(entry.wid!==wid||(activeFloor&&entry.floor?.ID!==activeFloor.ID))return navigate(entry.wid,entry.tile.ID,{focus:!opts.tour});
 selected=entry.tile.ID;showMap=false;present();mapVisibility();view?.prioritize?.(selected);view?.focusTile?.(selected);priorityButton();document.querySelector('.visit-sidebar').scrollTop=0;if(searching&&compact.matches)$('visitIntroTitle').scrollIntoView({block:'start'});return true
}
function back(){
 if(!root)return;pauseForInteraction();
 if(selected){selected='';present();priorityButton();view?.fit?.();return}
 if(wid)navigate('','',{focus:true})
}
function buildRoute(){
 const all=index(root), seen=new Set();route=[];
 for(const id of Array.isArray(root?.Visit?.Route)?root.Visit.Route:[]){const stop=stops(root).find(x=>x.ID===id),entry=all.get(id);if(!stop||!entry||seen.has(id))continue;seen.add(id);route.push({id,name:safeString(stop.Name)||entry.tile.Name,entry})}
 if(!route.length){tourIndex=-1;tourComplete=false;stopAuto()}
 else if(tourIndex>=route.length){tourIndex=-1;tourComplete=false;stopAuto()}
}
function renderTour(){document.body.dataset.tourActive=String(tourIndex>=0);document.body.dataset.tourComplete=String(tourComplete);
 // Place the existing navigation beside the current approved story. Preserve its
 // original nodes/handlers and do not duplicate buttons or transfer focus.
 const active=tourIndex>=0&&!tourComplete&&!!route.length,nav=$('visitNextStop').parentElement,home=$('visitTourControls'),copy=$('visitIntroduction'),purpose=$('visitPurpose'),card=copy.closest('.intro-card');
 purpose.dataset.routeStory=String(active&&route[tourIndex]?.id===(selected||wid)&&!purpose.hidden&&Array.from(purpose.textContent).length<=120);
 if(active){if(nav.parentElement!==card){nav.setAttribute('role','group');nav.setAttribute('aria-label','当前站导航');card.insertBefore(nav,copy)}}else if(nav.parentElement!==home)home.prepend(nav);
 const done=$('visitTourCompletion'),routeCard=$('visitRoute'),quick=$('visitQuick3D'),primary=$('visitPrimaryAction');
 if(tourComplete&&route.length){if(done.parentElement!==card)card.insertBefore(done,copy)}else if(done.parentElement!==routeCard)routeCard.insertBefore(done,home);
 // Keep the spatial shortcut adjacent to the primary action or current story.
 if(active||tourComplete&&route.length){if(quick.nextElementSibling!==copy)card.insertBefore(quick,copy)}else if(primary.nextElementSibling!==quick)primary.after(quick);
 const action=$('visitPrimaryAction');action.hidden=(!route.length&&!currentTiles().length)||tourIndex>=0;action.dataset.route=String(route.length>0);action.textContent=route.length?'开始参观':'探索开放区域';
 $('visitRoute').hidden=route.length===0;
 if(!route.length)return;
 $('visitRouteTitle').textContent=route.length===3?'推荐三站路线':'参观路线';
 $('visitRouteProgress').textContent=tourIndex<0?route.length+' 站':(tourIndex+1)+' / '+route.length; $('visitRouteProgress').setAttribute('aria-label',tourIndex<0?'共 '+route.length+' 站':'第 '+(tourIndex+1)+' 站，共 '+route.length+' 站');
 const list=$('visitRouteStops');list.replaceChildren();
 route.forEach((s,i)=>{const li=el('li'),b=el('button');b.type='button';b.dataset.stop=String(i);b.dataset.tile=s.id;b.setAttribute('aria-label','第 '+(i+1)+' 站 '+s.name);if(i===tourIndex)b.setAttribute('aria-current','step');b.append(el('span',String(i+1),'stop-number'),el('span',s.name));b.onclick=()=>{if(tourComplete)stopAuto();pauseForInteraction();tourComplete=false;gotoStop(i,true)};li.append(b);list.append(li)});
 const current=list.querySelector('[aria-current=step]');if(current&&compact.matches){const top=current.offsetTop-list.offsetTop;list.scrollTop=Math.max(0,top-list.clientHeight+current.offsetHeight)}
 $('visitStartTour').hidden=tourIndex>=0;$('visitTourControls').hidden=tourIndex<0||tourComplete;$('visitTourCompletion').hidden=!tourComplete;
 $('visitPrevStop').disabled=tourIndex<=0||busy;$('visitNextStop').disabled=busy;$('visitNextStop').textContent=tourIndex===route.length-1?'完成参观':'下一站';
 autoUI()
}
// The user explicitly chose a station. Restore the approved introduction only
// if it is outside the visible sidebar/window; never steal keyboard focus,
// animate, or move the viewport when an automatic tour advances.
function revealManualStation(){
 const title=$('visitIntroTitle'),purpose=$('visitPurpose'),copy=$('visitIntroduction'),card=title.closest('.intro-card'),side=document.querySelector('.visit-sidebar');
 if(!card||!side)return;
 const sideRect=side.getBoundingClientRect(),inner=!compact.matches&&sideRect.height>0;
 const top=inner?Math.max(0,sideRect.top):0,bottom=inner?Math.min(innerHeight,sideRect.bottom):innerHeight;
 const titleRect=title.getBoundingClientRect(),story=purpose.hidden?copy:purpose,storyRect=story.getBoundingClientRect();
 const nav=$('visitNextStop').getBoundingClientRect(),shortStory=purpose.dataset.routeStory==='true';if(titleRect.top<top||titleRect.bottom>bottom||storyRect.top<top||storyRect.bottom>bottom||(shortStory&&nav.bottom>bottom)){
  if(inner)side.scrollTo({top:0,behavior:'auto'});
  else card.scrollIntoView({block:'start',inline:'nearest',behavior:'auto'});
 }
}
async function gotoStop(n,manual=false){
 if(!root||!route.length||busy)return;
 if(n>=route.length){completeTour(manual);return}if(n<0)return;
 clearTimeout(autoTimer);const i=n;tourComplete=false;
 tourIndex=i;renderTour();const s=route[i];const ok=await activate(s.entry,{tour:true});
 if(!ok)return;
 tourIndex=i;renderTour();if(manual)revealManualStation();scheduleAuto()
}
function autoUI(){
 const allow=!reduced.matches&&tourIndex>=0&&!tourComplete&&route.length>1;
 $('visitAutoPlay').disabled=!allow;$('visitAutoPlay').setAttribute('aria-pressed',String(autoWanted));$('visitAutoPlay').textContent=autoWanted?'暂停自动参观':'开启自动参观';
 $('visitIdleResume').disabled=!allow||!autoWanted;
 $('visitTourStatus').textContent=busy?'正在切换参观位置，请稍候。':reduced.matches?'已尊重减少动态效果设置，请手动参观。':route.length<2?'当前路线只有一站。':idleWaiting?'已暂停操作，空闲后恢复。':autoWanted?'自动参观已开启，每 15 秒切换一站。':'手动参观，可随时退出。'
}
function completeTour(manual=false){if(tourIndex<0||busy)return;tourComplete=true;stopAuto();$('visitIdleResume').checked=false;renderTour();if(manual){const done=$('visitTourCompletion'),btn=$('visitTourReturn'),side=document.querySelector('.visit-sidebar'),sr=side.getBoundingClientRect(),br=btn.getBoundingClientRect(),top=compact.matches?0:Math.max(0,sr.top),bottom=compact.matches?innerHeight:Math.min(innerHeight,sr.bottom);if(br.top<top||br.bottom>bottom)done.scrollIntoView({block:'nearest',inline:'nearest',behavior:'auto'})}}
function resetTour(){stopAuto();tourIndex=-1;tourComplete=false;$('visitIdleResume').checked=false;renderTour()}
function syncIntro(){const card=$('visitIntroTitle').closest('.intro-card'),button=$('visitIntroExpand');card.dataset.expanded=String(introExpanded);button.setAttribute('aria-expanded',String(introExpanded));button.textContent=introExpanded?'收起介绍':'展开完整介绍';button.hidden=!compact.matches||(!introExpanded&&$('visitPhotoFigure').hidden&&!['visitIntroTitle','visitPurpose','visitIntroduction'].some(id=>{const e=$(id);return !e.hidden&&e.scrollHeight>e.clientHeight+2}))}
function stopAuto(){autoWanted=false;idleWaiting=false;clearTimeout(autoTimer);clearTimeout(idleTimer);if($('visitAutoPlay'))autoUI()}
function scheduleAuto(){
 clearTimeout(autoTimer);if(!autoWanted||idleWaiting||busy||dead||document.hidden||tourIndex<0||tourComplete||reduced.matches||route.length<2)return;
 autoTimer=setTimeout(()=>gotoStop(tourIndex+1),AUTO_MS)
}
function pauseForInteraction(){
 if(!autoWanted)return;
 clearTimeout(autoTimer);clearTimeout(idleTimer);
 if($('visitIdleResume').checked&&!reduced.matches){idleWaiting=true;autoUI();idleTimer=setTimeout(()=>{idleWaiting=false;autoUI();scheduleAuto()},IDLE_MS)}
 else stopAuto()
}
$('visitBackFactory').onclick=()=>{pauseForInteraction();$('visitSearch').value='';renderDirectory();if(wid)navigate('','',{focus:true});else if(selected)back();else view?.fit?.()};
$('visitFloorSelect').onchange=()=>{pauseForInteraction();navigate(wid,'',{floor:$('visitFloorSelect').value})};
$('visitBackWorkshop').onclick=()=>{if(selected)back();else view?.fit?.()};
$('visitReturn').onclick=back;
$('visitQuick3D').onclick=()=>{if(!snapshot||busy||!currentTiles().length)return;pauseForInteraction();if(view){if(selected)view.focusTile?.(selected);else view.fit?.()}$('visitStage').scrollIntoView({block:'start',inline:'nearest',behavior:'auto'})};
$('visitReturnIntro').onclick=()=>{if(!snapshot)return;pauseForInteraction();if(compact.matches)$('visitIntroCard').scrollIntoView({block:'start',inline:'nearest',behavior:'auto'});else document.querySelector('.visit-sidebar')?.scrollTo({top:0,behavior:'auto'})};
$('visitZoomOut').onclick=()=>view?.zoom?.(1.25);$('visitZoomIn').onclick=()=>view?.zoom?.(.8);
$('visitReset').onclick=()=>{selected='';present();priorityButton();view?.fit?.()};
$('visitMapToggle').onclick=()=>{showMap=!showMap;mapVisibility()};$('visitMapClose').onclick=()=>{showMap=false;mapVisibility()};
$('visitRebuild').onclick=()=>{if(snapshot)buildScene()};
$('visitPrioritize').onclick=()=>{if(selected&&snapshot)buildScene()};
const priorityWatch=new MutationObserver(()=>{if(snapshot&&['ready','degraded'].includes($('visitScene').dataset.renderMode))priorityButton()});priorityWatch.observe($('visitScene'),{attributes:true,attributeFilter:['data-render-mode']});
$('visitSearch').oninput=renderDirectory;
$('visitIntroExpand').onclick=()=>{introExpanded=!introExpanded;syncIntro()};
$('visitPrimaryAction').onclick=()=>{if(route.length){resetTour();gotoStop(0,true)}else{$('visitDirectoryTitle').tabIndex=-1;$('visitDirectoryTitle').focus({preventScroll:true});$('visitDirectoryTitle').scrollIntoView({block:'start'})}};
$('visitStartTour').onclick=()=>{resetTour();gotoStop(0,true)};
$('visitTourReturn').onclick=()=>{resetTour();if(wid||selected)navigate('','',{focus:true});else view?.fit?.()};
$('visitPrevStop').onclick=()=>{pauseForInteraction();gotoStop(tourIndex-1,true)};
$('visitNextStop').onclick=()=>{pauseForInteraction();gotoStop(tourIndex+1,true)};
$('visitAutoPlay').onclick=()=>{if(autoWanted){stopAuto();return}if(reduced.matches||tourIndex<0||tourComplete||route.length<2)return;autoWanted=true;idleWaiting=false;autoUI();scheduleAuto()};
$('visitEndTour').onclick=()=>resetTour();
$('visitIdleResume').onchange=()=>{if(!$('visitIdleResume').checked&&idleWaiting)stopAuto()};
$('visitFullscreen').onclick=async()=>{try{if(document.fullscreenElement)await document.exitFullscreen();else if(document.documentElement.requestFullscreen)await document.documentElement.requestFullscreen();else notify('当前浏览器不支持全屏。')}catch{notify('当前浏览器暂不支持全屏。')}};
document.addEventListener('fullscreenchange',()=>{$('visitFullscreen').setAttribute('aria-pressed',String(!!document.fullscreenElement));$('visitFullscreen').querySelector('span').textContent=document.fullscreenElement?'退出全屏':'全屏'});
$('visitRetry').onclick=()=>{const p=parsePath();if(p?.fid===fid)navigate(p.wid,'',{history:false,floor:new URLSearchParams(location.search).get('floor')});else gate('invalid')};
document.addEventListener('pointerdown',e=>{if(!e.target.closest('#visitRoute'))pauseForInteraction()},{passive:true});
document.addEventListener('keydown',e=>{if(!e.target.closest?.('#visitRoute'))pauseForInteraction();if(e.key==='Escape'&&!['INPUT','TEXTAREA'].includes(e.target.tagName)&&root){back()}if(e.target===$('visitScene')){if(e.key==='Home'){e.preventDefault();view?.fit?.()}else if(e.key==='+'||e.key==='='){e.preventDefault();view?.zoom?.(.8)}else if(e.key==='-'){e.preventDefault();view?.zoom?.(1.25)}}});
document.addEventListener('visibilitychange',()=>{if(document.hidden){clearTimeout(autoTimer);clearTimeout(checkTimer)}else if(root){checkVisit();scheduleAuto()}});
window.addEventListener('resize',()=>{if(root)syncIntro()},{passive:true});
window.addEventListener('popstate',()=>{const p=parsePath();stopAuto();if(!p||p.fid!==fid){gate('invalid');return}navigate(p.wid,'',{history:false,floor:new URLSearchParams(location.search).get('floor')})});
reduced.addEventListener?.('change',()=>{if(reduced.matches)stopAuto();else autoUI()});
window.addEventListener('pagehide',()=>{dead=true;fetchAbort?.abort();checkAbort?.abort();clearTimeout(checkTimer);clearTimeout(toastTimer);stopAuto();priorityWatch.disconnect();disposeView()},{once:true});
window.addEventListener('pageshow',e=>{if(e.persisted)location.reload()});
$('visitScopeTitle').tabIndex=-1;
if(routePath)navigate(routePath.wid,'',{history:false,floor:new URLSearchParams(location.search).get('floor')});else gate('invalid');
})();