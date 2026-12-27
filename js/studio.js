(()=>{
'use strict';
const $=id=>document.getElementById(id), page=document.body.dataset.page, q=new URLSearchParams(location.search);
const id=()=>globalThis.crypto?.randomUUID?.()||('o'+Date.now().toString(36)+Math.random().toString(36).slice(2));
let demo=false,msgTimer,assets=[],factory=null,workshop=null,selected=null,cell=null,dirty=false,editing=q.get('edit')==='1',view3d=null,grid=null,saveBusy=false,unappliedObject=false,unappliedFactory=false;
const token=()=>sessionStorage.getItem('studioToken')||'';
const headers=()=>token()?{'X-Twin-Token':token()}:{};
const make=(tag,txt,cls)=>{const el=document.createElement(tag);if(txt!=null)el.textContent=txt;if(cls)el.className=cls;return el};
function message(t,bad=false){StudioUI.notify(t,bad)}
function fail(e){message(e.message||String(e),true)}
async function req(path,opts={}){const r=await fetch(path,{...opts,headers:{...headers(),...(opts.headers||{})},cache:'no-store'});if(!r.ok){const x=await r.json().catch(()=>({error:'HTTP '+r.status}));const e=new Error(x.error||'HTTP '+r.status);e.status=r.status;e.code=x.code;throw e}return r.json()}
function json(path,method,data){return req(path,{method,headers:{'Content-Type':'application/json'},body:JSON.stringify(data)})}
function disableDemo(){if(!demo)return;demo=false;$('propRules').hidden=true;$('demoStateKey').hidden=true;$('stateTitle').textContent='数据接入';$('demoPointOption').hidden=true;$('demoPointOption').disabled=true;$('pointForm').hidden=true;if(factory&&grid){$('modeBadge').textContent='草稿编辑';if(selected&&propTab==='rules')setPropTab('base');refresh();startPointPoll(true);startSummary()}}
async function health(){try{const h=await req('/api/health');if(h.studioMode!=='demo')disableDemo();$('health').textContent=h.ok?'服务在线 · 本地':'服务异常';$('health').classList.toggle('bad',!h.ok)}catch(e){disableDemo();$('health').textContent='服务离线';$('health').classList.add('bad')}}
StudioUI.bindToken();
health();let timer=setInterval(()=>{if(!document.hidden)health()},30000);addEventListener('pagehide',()=>{clearInterval(timer);view3d?.dispose()},{once:true});
addEventListener('pageshow',e=>{if(e.persisted)location.reload()});
async function loadAssets(){assets=(await req('/api/studio/assets')).assets;return assets}
const formatSize=n=>n>=1048576?(n/1048576).toFixed(1)+' MiB':Math.ceil(n/1024)+' KiB';
const factoryURL=(fid,edit=false)=>edit?StudioUI.editorURL(fid):StudioUI.runtimeURL(fid);
const workshopURL=(fid,wid,edit=false)=>edit?StudioUI.editorURL(fid,wid):StudioUI.runtimeURL(fid,wid);
function link(txt,href,cls='button'){const a=make('a',txt,cls);a.href=href;return a}
async function copy(txt){if(navigator.clipboard&&isSecureContext){try{await navigator.clipboard.writeText(txt);return}catch{}}const a=make('textarea');a.value=txt;a.style.position='fixed';a.style.opacity='0';document.body.append(a);a.select();const ok=document.execCommand('copy');a.remove();if(!ok)prompt('请复制以下内容',txt)}
function defaultFactory(){return {ID:'',Name:'',Description:'',GroundColor:'#68757a',GroundTexture:'',Revision:0,CellSize:10,Workshops:[]}}
async function showHome(){const host=$('factories');host.replaceChildren();try{let d,admin=true;try{d=await req('/api/studio/factories')}catch(e){if(e.status!==403)throw e;d=await req('/api/studio/published');admin=false}for(const el of document.querySelectorAll('#create input,#create textarea,#create button,#upload input,#upload select,#upload button'))el.disabled=!admin;if(!d.factories.length)host.append(make('p',admin?'尚未创建工厂。先填写名称和网格边长。':'暂无已发布工厂。','tiny'));for(const item of d.factories){const c=make('article',null,'card');const active=item.ActiveVersion||item.Version||0;const status=admin?'草稿 R'+item.Revision+' · '+(active?'运行 V'+active:'未发布'):'运行 V'+active;c.append(make('span','FACTORY / '+item.ID.slice(0,8),'eyebrow'),make('div',item.Name,'name'),make('span',status+' · '+new Date(item.UpdatedAt).toLocaleString(),'tiny'));const buttons=make('div',null,'actions');if(active)buttons.append(link('查看运行',factoryURL(item.ID)));if(admin)buttons.append(link('编辑草稿',factoryURL(item.ID,true),'button primary'));c.append(buttons);host.append(c)}return admin}catch(e){host.append(make('p',e.message,'tiny'));fail(e);return false}}
async function showAssets(){const host=$('assets');try{await loadAssets();host.replaceChildren();for(const a of assets){const e=make('div',null,'asset');e.append(make('span',(a.Kind==='model'?'模型 · ':'贴图 · ')+a.Name),make('span',formatSize(a.Size),'tiny'));host.append(e)}}catch(e){fail(e)}}
function home(){if($("refreshOps"))$("refreshOps").onclick=showOps;
 showHome().then(admin=>{if(admin){showAssets();showOps()}else if($("opsPanel"))$("opsPanel").hidden=true});$('refresh').onclick=()=>showHome().then(admin=>{if(admin){showAssets();showOps()}else if($("opsPanel"))$("opsPanel").hidden=true});
 $('create').onsubmit=async e=>{e.preventDefault();const b=e.submitter;b.disabled=true;try{const data=defaultFactory();data.Name=$('newName').value.trim();data.CellSize=Number($('newCell').value);data.Description=$('newDesc').value;const f=await json('/api/studio/factories','POST',data);location.href=factoryURL(f.ID,true)}catch(e){fail(e);b.disabled=false}};
 $('assetKind').onchange=()=>{$('assetFile').accept=$('assetKind').value==='model'?'.glb':'.png,.jpg,.jpeg';$('assetFile').value=''};
 $('upload').onsubmit=async e=>{e.preventDefault();const b=e.submitter, file=$('assetFile').files[0];if(!file)return;b.disabled=true;try{const kind=$('assetKind').value;if(file.size>(kind==='model'?24:8)*1048576)throw new Error('文件超出上传限制');await req('/api/studio/assets?kind='+kind+'&name='+encodeURIComponent(file.name),{method:'POST',body:file,headers:{'Content-Type':'application/octet-stream'}});$('assetFile').value='';message('资产已保存，可在布局中选择使用');await showAssets()}catch(e){fail(e)}finally{b.disabled=false}};
 $('makePrompt').onclick=()=>{const desc=$('modelPrompt').value.trim();if(!desc){message('请先输入设备或建筑描述',true);return}$('promptResult').value='请编写可在 Blender 4.x 中运行的独立 Python（bpy）参数化建模脚本，仅建立以下工业对象：\n'+desc+'\n要求：真实米制、Z 向上、整体原点在底部中心；写实低饱和工业材质，避免人物或卡通元素；各可维护部件层级命名清楚，轴/旋转件原点正确；贴图内嵌且不超过 4096×4096，优先复用材质；目标三角面不超过 10 万；无网络、无 shell、无文件删除，不执行外部代码。提供可修改尺寸参数、标准 glTF 2.0 二进制 GLB 导出步骤（不使用 Draco/KTX2 等额外解码扩展）。输出前检查真实比例、法线、部件及材质，不要虚构实时点位。'};
 $('copyPrompt').onclick=async()=>{if(!$('promptResult').value)return;await copy($('promptResult').value);message('提示词已复制')};
}
function options(el,kind,current){el.replaceChildren();const empty=make('option',kind==='model'?(page==='factory'&&selected?.Kind!=='equipment'?'默认通用工业厂房':'默认工业占位模型'):'未设置贴图');empty.value='';el.append(empty);for(const a of assets.filter(x=>x.Kind===kind)){const o=make('option',a.Name);o.value=a.ID;el.append(o)}el.value=current||''}
const tiles=()=>page==='workshop'?(workshop.Devices??=[]):(factory.Workshops??=[]);
function setDirty(){dirty=true;$('sync').textContent='未保存修改';$('sync').classList.add('dirty');$('saveLabel').textContent='保存草稿 *';if(view3d){view3d.dispose();view3d=null;showMap()}if(editing&&grid)startSummary()}
function syncLabel(){dirty=false;if(editing&&factory)loadCreation();$('sync').textContent=editing?'已保存 · 草稿 R'+factory.Revision:'运行 V'+runtimeRelease.Version+' · 发布快照';$('sync').classList.remove('dirty');$('saveLabel').textContent='保存草稿'}
function listUI(){const ts=tiles();$('objectCount').textContent=ts.length;$('cellSize').textContent=page==='workshop'?1:factory.CellSize;const c=$('objectList');c.replaceChildren();if(!ts.length)c.append(make('p','选择空白网格后新增。','tiny'));for(const t of ts){const b=make('button',null,'object-item'+(t.ID===selected?.ID?' selected':''));b.style.borderLeft='3px solid '+stateColor(stateMap.get(t.ID)?.State);b.title=stateName(stateMap.get(t.ID)?.State);b.type='button';b.append(make('span',(page==='factory'&&t.Kind==='equipment'?'设备 · ':'')+t.Name),make('small',page==='factory'&&t.Kind!=='equipment'?(t.Devices?.length||0)+'台':t.X+','+t.Z,'tiny'));b.onclick=()=>{cell={x:t.X,z:t.Z};selected=t;grid.center(t.X+t.W/2,t.Z+t.D/2);refresh()};c.append(b);if(page==='factory'&&t.Kind!=='equipment'&&selected?.ID===t.ID&&t.Devices?.length){const group=make('div',null,'tree-children');for(const d of t.Devices){const a=make('a',d.Name,'tree-child');a.href=workshopURL(factory.ID,t.ID,true)+'&device='+encodeURIComponent(d.ID);group.append(a)}c.append(group)}}}
let creationRecords={},creationEpoch=0; function renderCreation(){if(!editing)return;let root=$("factoryCreator");if(!root){root=make("small",null,"tiny creator-info");root.id="factoryCreator";$("scopeDesc").insertAdjacentElement("afterend",root)}root.textContent=StudioAccounts.label(creationRecords["@factory"]);let item=$("objectCreator");if(!item){item=make("small",null,"tiny creator-info");item.id="objectCreator";$("inspectorMeta").insertAdjacentElement("afterend",item)}item.hidden=!selected;if(selected)item.textContent=StudioAccounts.label(creationRecords[selected.ID])} async function loadCreation(){const n=++creationEpoch;try{const d=await req("/api/studio/creation/"+encodeURIComponent(factory.ID));if(n!==creationEpoch)return;creationRecords=d.Records||{};renderCreation()}catch{if(n===creationEpoch){creationRecords={};renderCreation()}}} function refresh(){unappliedObject=false;listUI();$('selectedCell').textContent=cell?'所选网格：'+cell.x+', '+cell.z:'所选网格：未选择';$('objectForm').hidden=!selected;$('emptyInspector').hidden=!!selected;
 if(selected){const t=selected;$('kindLabel').hidden=page==='workshop';$('objKind').value=t.Kind||(page==='factory'?'workshop':'equipment');for(const k of ['Name','X','Z','W','D','Color','Rotation'])$('obj'+k).value=t[k];$('objModelScale').value=t.ModelScale||1;$('objModelY').value=t.ModelY||0;$('objCustomMaterial').checked=!!t.CustomMaterial;$('objRoughness').value=t.CustomMaterial?t.Roughness:.72;$('objMetalness').value=t.CustomMaterial?t.Metalness:.12;$('objSimMode').value=t.SimMode||'normal';$('objSimCycleSec').value=t.SimCycleSec||40;$('objSimSeed').value=t.SimSeed||0;options($('objModel'),'model',t.Model);options($('objTexture'),'texture',t.Texture);for(const e of $('objectForm').querySelectorAll('input,select'))e.disabled=!editing;$('applyObject').hidden=$('removeObject').hidden=!editing;const a=$('enterWorkshop');a.hidden=page==='workshop'||t.Kind==='equipment';a.href=page==='factory'?workshopURL(factory.ID,t.ID,editing):'#'}
 grid?.draw();refreshPointPanel();historyUI();updateInspector();updateDesignGeometry();renderCreation()
}
function overlap(t,skip){return tiles().some(u=>u.ID!==skip&&t.X<u.X+u.W&&u.X<t.X+t.W&&t.Z<u.Z+u.D&&u.Z<t.Z+t.D)}
function pick(x,z){cell={x,z};selected=tiles().find(t=>x>=t.X&&x<t.X+t.W&&z>=t.Z&&z<t.Z+t.D)||null;refresh()}
function addObject(){if(!editing)return;if(!cell){message('请先选择一个空白格子',true);return}const t={ID:id(),Kind:page==='factory'?'workshop':'equipment',Name:page==='factory'?'新车间 '+(tiles().length+1):'新设备 '+(tiles().length+1),X:cell.x,Z:cell.z,W:1,D:1,Color:page==='factory'?'#8c9a9a':'#718992',Model:page==='factory'?'builtin:factorybuilding':'',Texture:'',Rotation:0,Devices:[]};if(overlap(t)){message('所选格子已被占用',true);return}remember();tiles().push(t);selected=t;setDirty();refresh();$('objName').focus();$('objName').select()}
function fillSettings(){unappliedFactory=false;if(page!=='factory')return;$('factoryName').value=factory.Name;$('factoryDesc').value=factory.Description;$('factoryCell').value=factory.CellSize;$('groundColor').value=factory.GroundColor;options($('groundTexture'),'texture',factory.GroundTexture)}
function initFlags(){const sample=factory.ID.startsWith('sample-');if($('sampleProvenance'))$('sampleProvenance').hidden=!sample;if($('setupContinue')){$('setupContinue').hidden=!editing;$('setupContinue').href='/platform.html?setup='+encodeURIComponent(factory.ID)}for(const i of ['addObject','save'])$(i).hidden=!editing;$('editMode').hidden=editing;$('factorySettings').hidden=!editing||page!=='factory';$('modeBadge').textContent=editing?(demo?'演示模式 · 草稿编辑':'草稿编辑'):'独立运行 V'+runtimeRelease.Version;if(sample)$('modeBadge').textContent+=' · 示意样板，非实际工厂';$('modeBadge').className='pill '+(editing?'draft':'runtime');$('releasePanel').hidden=!editing;for(const k of ['undoEdit','redoEdit','duplicateObject'])$(k).hidden=!editing;$('reloadAssets').hidden=!editing;$('scopeTitle').textContent=page==='factory'?'全厂网格':'车间设备网格';$('listTitle').textContent=page==='factory'?'车间 / 区域 / 独立设备':'设备';$('currentName').textContent=page==='factory'?factory.Name:factory.Name+' · '+workshop.Name;$('scopeDesc').textContent=page==='factory'?(factory.Description||'平移、缩放并配置厂区对象'):'设备网格独立于厂区网格，每格为 1 米；此页面可单独分享。';if(page==='workshop'){$('backFactory').hidden=false;$('backFactory').href=factoryURL(factory.ID,editing)}fillSettings()}
async function initEditor(){
 try{demo=(await req('/api/health')).studioMode==='demo'}catch{demo=false}
 $('propRules').hidden=!demo;$('demoStateKey').hidden=!demo;$('stateTitle').textContent=demo?'模拟状态':'数据接入';$('demoPointOption').hidden=!demo;$('demoPointOption').disabled=!demo;
 $('editMode').onclick=()=>{const u=new URL(location.href);u.searchParams.set('edit','1');location.href=u};
 try{
 const path=location.pathname.match(/^\/workshops\/([a-zA-Z0-9_-]+)\/([a-zA-Z0-9_-]+)\.html$/);
 const fid=page==='factory'?q.get('id'):path?.[1]||q.get('factory');
 const wid=path?.[2]||q.get('workshop');if(!fid)throw new Error('缺少工厂 ID');
 runtimeID=fid;runtimeClient=StudioRuntime.client(headers);if(editing){[factory]=await Promise.all([req('/api/studio/factories/'+encodeURIComponent(fid)),loadAssets()]);await loadReleaseInfo()}else{const run=await runtimeClient.load(fid);factory=run.Factory;assets=run.Assets;runtimeHead=run.Head;runtimeRelease=run.Release;monitorRuntime(fid)}if(page==='workshop'){workshop=factory.Workshops.find(t=>t.ID===wid&&t.Kind!=='equipment');if(!workshop)throw new Error('车间不存在')}
 initFlags();if(page==='factory'&&window.StudioVisitAdmin){StudioVisitAdmin.install({editing, factory:()=>factory,dirty:()=>dirty,assets:()=>assets,ready:()=>!!factory&&!saveBusy,request:req,message,release:()=>releaseInfo,onState:d=>{if(d.Head?.Generation===releaseInfo.Head?.Generation){releaseInfo.VisitEnabled=d.Published?.Enabled===true;renderReleaseInfo()}else loadReleaseInfo().catch(fail)}})}installPointUI();installHistory();installEditorUI();installTemplates();grid=createGrid($('map'));grid.fit();const appliedScene=async next=>{const wid=workshop?.ID,sid=selected?.ID;remember();factory=next;if(page==='workshop'){workshop=factory.Workshops.find(t=>t.ID===wid&&t.Kind!=='equipment');if(!workshop){syncLabel();location.href=factoryURL(factory.ID,true);return}}selected=tiles().find(t=>t.ID===sid)||null;cell=selected?{x:selected.X,z:selected.Z}:null;showMap();syncLabel();initFlags();refresh();grid.fit();startPointPoll(true);startSummary();loadReleaseInfo().catch(fail)};const sceneCtx={editing,ready:()=>!!factory&&!saveBusy&&!releaseBusy,dirty:()=>dirty||unappliedObject||unappliedFactory||($('pointForm')&&!$('pointForm').hidden),factory:()=>factory,scope:()=>page==='workshop'?workshop?.ID||'':'',selected:()=>selected,assets:()=>assets,request:req,message,applied:appliedScene};StudioCommandUI.install({...sceneCtx,dirty:()=>dirty});if(window.StudioSceneAI)StudioSceneAI.install(sceneCtx);$('objectForm')?.addEventListener('input',()=>unappliedObject=true);$('objectForm')?.addEventListener('change',()=>unappliedObject=true);$('objModel')?.addEventListener('change',()=>updateDesignGeometry());$('factorySettings')?.addEventListener('input',()=>unappliedFactory=true);$('factorySettings')?.addEventListener('change',()=>unappliedFactory=true);if(q.get('device')){selected=tiles().find(x=>x.ID===q.get('device'))||null;if(selected)cell={x:selected.X,z:selected.Z}}refresh();if(selected&&q.get('tab')==='data')setPropTab('data');syncLabel();startSummary();$('publish').onclick=()=>releaseAction('publish');$('rollback').onclick=()=>releaseAction('rollback');$('stopRelease').onclick=()=>releaseAction('stop');$('refreshRelease').onclick=()=>loadReleaseInfo().catch(fail);
 $('addObject').onclick=addObject;$('editMode').onclick=()=>{const u=new URL(location.href);u.searchParams.set('edit','1');location.href=u};
 $('copyLink').onclick=async()=>{if(editing&&!releaseInfo.Head.ActiveVersion){message('发布草稿后才有可访问的独立运行链接',true);return}if(editing){try{const run=await runtimeClient.load(factory.ID);if(page==='workshop'&&!run.Factory.Workshops.some(t=>t.ID===workshop.ID&&t.Kind!=='equipment')){message('当前发布版本中没有此车间，请发布草稿再分享',true);return}}catch(e){fail(e);return}}StudioUI.share(page==='factory'?factoryURL(factory.ID):workshopURL(factory.ID,workshop.ID));};
 $('save').onclick=async()=>{if(!editing||saveBusy)return;saveBusy=true;$('save').disabled=true;try{factory=await json('/api/studio/factories/'+factory.ID,'PUT',factory);if(page==='workshop')workshop=factory.Workshops.find(t=>t.ID===wid);if(selected)selected=tiles().find(t=>t.ID===selected.ID)||null;syncLabel();initFlags();refresh();await loadReleaseInfo();message('草稿已原子保存，已发布运行页面不受影响')}catch(e){fail(e)}finally{saveBusy=false;$('save').disabled=false}};
 $('objectForm').onsubmit=e=>{e.preventDefault();if(!editing||!selected)return;const t={...selected};t.Kind=page==='factory'?$('objKind').value:'equipment';if(t.Kind==='equipment'&&t.Devices?.length){message('此车间已有设备，需先处理车间内设备才能改为独立设备',true);return}for(const k of ['Name','Color','Model','Texture'])t[k]=$('obj'+k).value.trim();for(const k of ['X','Z','W','D','Rotation','ModelScale','ModelY','Roughness','Metalness'])t[k]=Number($('obj'+k).value);t.CustomMaterial=$('objCustomMaterial').checked;if(demo){t.SimMode=$('objSimMode').value;t.SimCycleSec=Number($('objSimCycleSec').value);t.SimSeed=Number($('objSimSeed').value);}if(!t.Name||!['X','Z','W','D','Rotation'].every(k=>Number.isInteger(t[k]))){message('请输入名称和整数格子坐标',true);return}if(overlap(t,t.ID)){message('与其他对象占地重叠，请调整',true);return}remember();Object.assign(selected,t);cell={x:t.X,z:t.Z};setDirty();refresh()};
 $('removeObject').onclick=()=>{if(!editing||!selected)return;if(!confirm('从当前布局移除 '+selected.Name+'？此操作保存后生效。'))return;const ts=tiles();remember();ts.splice(ts.findIndex(t=>t.ID===selected.ID),1);selected=null;setDirty();refresh()};
 $('applyFactory').onclick=()=>{if(!editing||page!=='factory')return;const name=$('factoryName').value.trim(),size=Number($('factoryCell').value);if(!name||!Number.isFinite(size)||size<1||size>100){message('工厂名称或网格边长无效',true);return}remember();Object.assign(factory,{Name:name,Description:$('factoryDesc').value,CellSize:size,GroundColor:$('groundColor').value,GroundTexture:$('groundTexture').value});setDirty();initFlags();refresh()};
 $('reloadAssets').onclick=async()=>{if(!editing)return;if(dirty){message('请先保存属性与布局，避免刷新未应用的字段',true);return}try{await loadAssets();fillSettings();refresh();message('资产已刷新')}catch(e){fail(e)}};
 $('zoomIn').onclick=()=>{if(view3d)view3d.zoom(.8);else grid.zoom(1.25)};$('zoomOut').onclick=()=>{if(view3d)view3d.zoom(1.25);else grid.zoom(.8)};$('fit').onclick=()=>{if(view3d)view3d.fit();else grid.fit()};
 $('tabMap').onclick=showMap;$('tab3D').onclick=show3D;
 addEventListener('beforeunload',e=>{if(dirty){e.preventDefault();e.returnValue=''}});
 if(!editing)show3D();
 }catch(e){const needLogin=editing&&(e.status===401||e.status===403);if(needLogin){message('请先登录维护账号，登录后自动载入工厂',true);$('currentName').textContent='请先登录';setTimeout(()=>window.StudioAccounts?.open(),300)}else fail(e);$('currentName').textContent=needLogin?'请先登录':e.code==='not_published'?'尚未发布 / 已停用':'无法载入工厂';$('copyLink').disabled=true;$('modeBadge').textContent='没有可读取的运行快照';if(editing)$('editMode').disabled=true;else if(e.code==='not_published'&&runtimeID){try{runtimeHead=await runtimeClient.status(runtimeID);monitorRuntime(runtimeID)}catch{}}}
}
function createGrid(canvas){const g=canvas.getContext('2d');let x=0,z=0,scale=48,drag=null,width=1,height=1;let raf=0;
 function draw(){if(raf)return;raf=requestAnimationFrame(()=>{raf=0;const dpr=Math.min(devicePixelRatio||1,2),r=canvas.getBoundingClientRect();width=r.width||1;height=r.height||1;const bw=Math.round(width*dpr),bh=Math.round(height*dpr);if(canvas.width!==bw||canvas.height!==bh){canvas.width=bw;canvas.height=bh}g.setTransform(dpr,0,0,dpr,0,0);g.fillStyle='#13212a';g.fillRect(0,0,width,height);canvas.dataset.centerX=x;canvas.dataset.centerZ=z;canvas.dataset.scale=scale;const left=x-width/scale/2,top=z-height/scale/2;const right=x+width/scale/2,bottom=z+height/scale/2;
 const px=a=>(a-left)*scale,pz=a=>(a-top)*scale;const step=scale<14?5:1;const x0=Math.floor(left/step)*step,z0=Math.floor(top/step)*step;
 g.lineWidth=1;for(let a=x0;a<=right;a+=step){g.strokeStyle=a===0?'#60858b':a%5===0?'#3b535c':'#263a44';g.beginPath();g.moveTo(px(a),0);g.lineTo(px(a),height);g.stroke();if(a%5===0||scale>64){g.fillStyle='#81969f';g.font='11px monospace';g.fillText(a,px(a)+3,14)}}for(let a=z0;a<=bottom;a+=step){g.strokeStyle=a===0?'#60858b':a%5===0?'#3b535c':'#263a44';g.beginPath();g.moveTo(0,pz(a));g.lineTo(width,pz(a));g.stroke();if(a%5===0){g.fillStyle='#81969f';g.font='11px monospace';g.fillText(a,3,pz(a)+13)}}
 if(cell){g.fillStyle='#4c8b9b66';g.fillRect(px(cell.x),pz(cell.z),scale,scale);g.strokeStyle='#83d0d8';g.strokeRect(px(cell.x)+1,pz(cell.z)+1,scale-2,scale-2)}
 for(const t of tiles()){if(t.X+t.W<left||t.X>right||t.Z+t.D<top||t.Z>bottom)continue;const dx=px(t.X)+2,dz=pz(t.Z)+2,dw=t.W*scale-4,dh=t.D*scale-4;if(dw<1||dh<1)continue;g.fillStyle=t.Color;g.globalAlpha=.77;g.fillRect(dx,dz,dw,dh);g.globalAlpha=1;g.strokeStyle=t.ID===selected?.ID?'#c3f2f0':stateColor(stateMap.get(t.ID)?.State);g.lineWidth=t.ID===selected?.ID?2:1;g.strokeRect(dx,dz,dw,dh);if(dw>38&&dh>20){g.save();g.beginPath();g.rect(dx+3,dz+2,dw-6,dh-4);g.clip();g.fillStyle='#10242a';g.font='600 13px Microsoft YaHei,sans-serif';g.fillText(t.Name,dx+6,dz+17,dw-12);if(dh>36){g.font='11px monospace';g.fillText(t.W+'×'+t.D+' · '+stateName(stateMap.get(t.ID)?.State),dx+6,dz+32)}g.restore()}}
 if(editing&&selected){const dx=px(selected.X+selected.W),dz=pz(selected.Z+selected.D);g.fillStyle='#b5f4ee';g.fillRect(dx-7,dz-7,8,8)}
 if(drag?.candidate&&drag.moved){const a=drag.candidate;g.fillStyle=drag.valid?'#61c7b44a':'#f177684a';g.strokeStyle=drag.valid?'#a6f1e5':'#ff7667';g.lineWidth=2;g.fillRect(px(a.X),pz(a.Z),a.W*scale,a.D*scale);g.strokeRect(px(a.X)+1,pz(a.Z)+1,a.W*scale-2,a.D*scale-2)}
 })}function world(clientX,clientY){const r=canvas.getBoundingClientRect();return{x:x+(clientX-r.left-r.width/2)/scale,z:z+(clientY-r.top-r.height/2)/scale}}
 function zoom(f,cx,cy){const old= cx!==undefined?world(cx,cy):null;scale=Math.max(8,Math.min(150,scale*f));if(old){const n=world(cx,cy);x+=old.x-n.x;z+=old.z-n.z}draw()}
 const constrain=()=>{x=Math.min(100000,Math.max(-100000,x));z=Math.min(100000,Math.max(-100000,z))};
 canvas.addEventListener('dragover',e=>{if(editing&&e.dataTransfer.types.includes('application/x-studio-template')){e.preventDefault();e.dataTransfer.dropEffect='copy';$('mapWrap').classList.add('drop-target')}});canvas.addEventListener('dragleave',()=>$('mapWrap').classList.remove('drop-target'));canvas.addEventListener('drop',e=>{const tid=e.dataTransfer.getData('application/x-studio-template');if(!editing||!tid)return;e.preventDefault();$('mapWrap').classList.remove('drop-target');const t=templates.find(x=>x.ID===tid&&x.Available);if(!t)return;const p=world(e.clientX,e.clientY);cell={x:Math.floor(p.x),z:Math.floor(p.z)};if([...$('templateSelect').options].some(o=>o.value===tid)){$('templateSelect').value=tid;placeTemplate()}});canvas.addEventListener('pointerdown',e=>{if(e.button!==0)return;const p=world(e.clientX,e.clientY);const inside=editing?tiles().find(t=>p.x>=t.X&&p.x<t.X+t.W&&p.z>=t.Z&&p.z<t.Z+t.D):null;const corner=editing&&selected&&Math.abs(p.x-(selected.X+selected.W))*scale<12&&Math.abs(p.z-(selected.Z+selected.D))*scale<12;const tile=corner?selected:inside;drag={id:e.pointerId,sx:e.clientX,sy:e.clientY,x,z,moved:false,tile,resize:!!corner,offsetX:tile?p.x-tile.X:0,offsetZ:tile?p.z-tile.Z:0,candidate:null,valid:true};canvas.setPointerCapture(e.pointerId)});
 canvas.addEventListener('pointermove',e=>{const p=world(e.clientX,e.clientY);$('gridInfo').textContent='光标坐标 ('+Math.floor(p.x)+', '+Math.floor(p.z)+')';if(!drag)return;const dx=e.clientX-drag.sx,dy=e.clientY-drag.sy;if(Math.hypot(dx,dy)>4)drag.moved=true;if(drag.moved){if(drag.tile){const t=drag.tile,a={...t};if(drag.resize){a.W=Math.max(1,Math.min(64,Math.round(p.x-t.X)));a.D=Math.max(1,Math.min(64,Math.round(p.z-t.Z)))}else{a.X=Math.max(-100000,Math.min(100000,Math.round(p.x-drag.offsetX)));a.Z=Math.max(-100000,Math.min(100000,Math.round(p.z-drag.offsetZ)))}drag.candidate=a;drag.valid=!overlap(a,t.ID);$('gridInfo').textContent=(drag.resize?'吸附尺寸 '+a.W+'×'+a.D:'吸附坐标 '+a.X+', '+a.Z)+(drag.valid?'':' · 与对象重叠');}else{x=drag.x-dx/scale;z=drag.z-dy/scale;constrain()}draw()}});
 canvas.addEventListener('pointerup',e=>{if(!drag)return;const d=drag,p=world(e.clientX,e.clientY);drag=null;if(!d.moved){pick(Math.floor(p.x),Math.floor(p.z));return}if(d.tile&&d.candidate){if(d.valid){const c=d.candidate;if(c.X!==d.tile.X||c.Z!==d.tile.Z||c.W!==d.tile.W||c.D!==d.tile.D){remember();Object.assign(d.tile,{X:c.X,Z:c.Z,W:c.W,D:c.D});selected=d.tile;cell={x:c.X,z:c.Z};setDirty();refresh()}}else message('占地重叠，拖拽未应用',true)}draw()});canvas.addEventListener('pointercancel',()=>{drag=null;draw()});
 canvas.addEventListener('wheel',e=>{e.preventDefault();zoom(Math.exp(-e.deltaY*.001),e.clientX,e.clientY)},{passive:false});canvas.addEventListener('keydown',e=>{if(!['ArrowUp','ArrowDown','ArrowLeft','ArrowRight','+','-'].includes(e.key))return;e.preventDefault();if(e.key==='+')zoom(1.25);else if(e.key==='-')zoom(.8);else{x+=(e.key==='ArrowRight'?2:e.key==='ArrowLeft'?-2:0);z+=(e.key==='ArrowDown'?2:e.key==='ArrowUp'?-2:0);constrain();draw()}});
 const ro=new ResizeObserver(draw);ro.observe(canvas);addEventListener('pagehide',()=>{ro.disconnect();cancelAnimationFrame(raf)},{once:true});
 return {draw,zoom,center(a,b){x=a;z=b;draw()},fit(){const ts=tiles();if(!ts.length){x=z=0;scale=48}else{const minX=Math.min(...ts.map(t=>t.X)),maxX=Math.max(...ts.map(t=>t.X+t.W)),minZ=Math.min(...ts.map(t=>t.Z)),maxZ=Math.max(...ts.map(t=>t.Z+t.D));x=(minX+maxX)/2;z=(minZ+maxZ)/2;const r=canvas.getBoundingClientRect();scale=Math.max(8,Math.min(100,(r.width||800)/(maxX-minX+4),(r.height||600)/(maxZ-minZ+4)))}draw()}}
}
function updateDesignGeometry(dim){if(!selected)return;const design=$('objDesignFootprint'),geometry=$('objGeometry'),unit=page==='factory'?Number(factory.CellSize)||1:1;if(design)design.textContent='已应用设计占地（未实测）：'+(selected.W*unit).toFixed(2)+' × '+(selected.D*unit).toFixed(2)+' m';if(!geometry)return;if($('objModel')?.value!==(selected.Model||'')){geometry.textContent='原模型几何：新模型未应用，请应用后重新加载 3D。';return}const raw=dim||view3d?.dimensions?.(selected.ID);geometry.textContent=Array.isArray(raw)&&raw.length===3&&raw.every(Number.isFinite)?'原模型几何（宽×深×高，GLB包围盒）：'+raw.map(x=>x.toFixed(2)).join(' × ')+' m；非实物规格、未实测。':'原模型几何：暂无已加载GLB包围盒；可进入3D预览查看，不代表实际尺寸。'}
function showMap(){if(view3d){view3d.dispose();view3d=null}$('previewWrap').hidden=true;$('mapWrap').hidden=false;$('tabMap').classList.add('active');$('tab3D').classList.remove('active');grid?.draw();updateDesignGeometry()}
function show3D(){if(view3d)return;$('mapWrap').hidden=true;$('previewWrap').hidden=false;$('tabMap').classList.remove('active');$('tab3D').classList.add('active');try{view3d=StudioRenderer.createPreview($('scene'),{status:$('sceneStatus'),page,tiles:tiles(),unit:page==='factory'?factory.CellSize:1,groundColor:factory.GroundColor,groundTexture:factory.GroundTexture,assets,headers,onGeometry:(id,dim)=>{if(selected?.ID===id)updateDesignGeometry(dim)},onContextLost:()=>message('三维资源异常，请返回2D布局再重新打开3D预览；草稿未改动。',true),onSelect(t,open){if(open&&page==='factory'&&t.Kind!=='equipment'){location.href=workshopURL(factory.ID,t.ID,editing);return}selected=t;cell={x:t.X,z:t.Z};refresh()}});view3d.setStates?.(stateMap);}catch(e){view3d=null;showMap();fail(new Error('3D 渲染器不可用：'+e.message))}}

let releaseInfo={Head:{ActiveVersion:0,Generation:0},Releases:[]}, runtimeHead=null, runtimeRelease=null, runtimeClient=null, runtimeID=null, runtimeTimer=0,runtimeBusy=false,runtimeAbort=null,pointTimer=0,pointAbort=null,pointEpoch=0,pointTarget=null,pointEdit=null,releaseBusy=false;
async function loadReleaseInfo(){if(!editing||!factory)return;releaseInfo=await req('/api/studio/releases/'+factory.ID);renderReleaseInfo()}
function renderReleaseInfo(){
 const h=releaseInfo.Head||{ActiveVersion:0,Generation:0},rel=releaseInfo.Releases?.find(x=>x.Version===h.ActiveVersion);
 $('releaseBadge').textContent=h.ActiveVersion?'运行 V'+h.ActiveVersion:'未发布/已停用';$('releaseBadge').className='pill '+(h.ActiveVersion?'runtime':'draft');
 $('releaseMeta').textContent='草稿 R'+factory.Revision+(rel?' · 大屏使用发布 V'+rel.Version+'（草稿 R'+rel.DraftRevision+'）':' · 当前无可访问运行页');$('releaseHistory').replaceChildren();const visit=$('releaseVisitImpact');if(visit){visit.hidden=!releaseInfo.VisitEnabled;visit.textContent='当前访客参观已开放。发布新版本、切换历史版本或停用运行均会使当前参观审批失效；须重新审查并发布参观后才能恢复。'}
 for(const x of releaseInfo.Releases){const o=make('option','V'+x.Version+' · R'+x.DraftRevision+' · '+(x.Note||new Date(x.PublishedAt).toLocaleString()));o.value=x.Version;$('releaseHistory').append(o)}
 $('rollback').disabled=!releaseInfo.Releases.length||releaseBusy;$('stopRelease').disabled=!h.ActiveVersion||releaseBusy;$('publish').disabled=releaseBusy;$('copyLink').disabled=!h.ActiveVersion;
}
async function releaseAction(action){
 if(!editing||releaseBusy)return;
 if(action==='publish'&&dirty){message('请先应用所有属性并保存草稿，发布只使用已保存的布局。',true);return}
 const h=releaseInfo.Head||{Generation:0};const Version=Number($('releaseHistory').value||0);
 const actionLabel=action==='publish'?'发布当前已保存草稿':action==='rollback'?'切换工厂全景到历史发布 V'+Version+'（草稿保持不变）':'停用当前工厂运行链接（历史与草稿均保留）';
 let confirmed=false;
 if(releaseInfo.VisitEnabled){confirmed=confirm(actionLabel+'？当前访客已开放，此操作将关闭访客入口；必须重新审批并发布参观才能恢复。确认继续？');if(!confirmed)return}
 else if(action!=='publish'&&!confirm(actionLabel+'？'))return;
 releaseBusy=true;renderReleaseInfo();try{const payload={Action:action,ExpectedRevision:factory.Revision,ExpectedGeneration:h.Generation,Version,Note:$('releaseNote').value.trim(),ConfirmVisitInvalidation:confirmed};try{await json('/api/studio/releases/'+factory.ID,'POST',payload)}catch(e){if(e.code!=='visit_confirmation_required'||confirmed)throw e;if(!confirm(actionLabel+'？访客参观刚刚开放，此操作将关闭访客入口，须重新审批。确认继续？')){await loadReleaseInfo();return}payload.ConfirmVisitInvalidation=true;await json('/api/studio/releases/'+factory.ID,'POST',payload);confirmed=true}$('releaseNote').value='';await loadReleaseInfo();message(action==='publish'?'草稿快照已发布':action==='rollback'?'已切换运行版本，草稿保持不变':'运行页面已停用，历史保留');if(confirmed)message('业务更新已完成；当前参观审批已关闭，请重新审查并发布参观。')}catch(e){fail(e);try{await loadReleaseInfo()}catch{}}finally{releaseBusy=false;renderReleaseInfo()}
}
function monitorRuntime(fid){
 if(editing)return;clearTimeout(runtimeTimer);
 const run=async()=>{if(runtimeBusy||document.hidden){runtimeTimer=setTimeout(run,15000);return}runtimeBusy=true;runtimeAbort=new AbortController();try{const h=await runtimeClient.status(fid,runtimeAbort.signal);
  if(h.Generation!==runtimeHead?.Generation||h.ActiveVersion!==runtimeHead?.ActiveVersion){location.reload();return}
  if(factory&&runtimeRelease){$('sync').textContent='运行 V'+runtimeRelease.Version+' · 发布快照 · 已连接';$('sync').classList.remove('dirty')}
 }catch(e){$('sync').textContent='运行状态暂不可确认 · 保留最后快照';$('sync').classList.add('dirty')}finally{runtimeBusy=false;runtimeTimer=setTimeout(run,15000)}};
 runtimeTimer=setTimeout(run,15000);
 addEventListener('pagehide',()=>{clearTimeout(runtimeTimer);runtimeAbort?.abort()},{once:true})
}
function currentPoints(){return selected?(selected.Points??=[]):[]}
function pointFields(v={}){pointEdit=v.ID||null;for(const k of ['Name','Unit','Node','Address'])$('pt'+k).value=v[k]||'';$('ptSource').value=demo?(v.Source||'simulate'):(v.Source&&v.Source!=='simulate'?v.Source:'mqtt');$('ptAlarmEnabled').checked=!!v.AlarmEnabled;$('ptAlarmLow').value=v.AlarmLow??v.Min??0;$('ptAlarmHigh').value=v.AlarmHigh??v.Max??100;for(const [k,d] of [['Min',0],['Max',100],['Base',50],['PeriodSec',12]])$('pt'+k).value=v[k]??d;pointSource();$('pointForm').hidden=false;$('ptName').focus()}
function pointSource(){const sim=demo&&$('ptSource').value==='simulate';$('ptSimFields').hidden=!sim;$('ptAlarmFields').hidden=!sim;$('ptAddressRow').hidden=sim;$('ptAddress').required=!sim}
function drawReadings(readings,note){
 const h=$('pointReadings');h.replaceChildren();if(!readings?.length)h.append(make('p','没有配置点位。','tiny'));
 for(const x of readings||[]){const box=make('article',null,'reading');box.append(make('span',x.Name+' · '+(demo?x.Source:(x.Source==='unconnected'?'待接入':x.Source)),'tiny'),make('strong',x.Value==null?'—':String(x.Value)+' '+x.Unit,x.Value==null?'unconnected':''),make('span',x.Quality+(x.Alarm?' · 告警':'')+(note?' · '+note:'')+(x.At?' · '+new Date(x.At).toLocaleTimeString():''),'tiny'));h.append(box)}
}
function drawPointConfig(){
 const host=$('pointConfigList');host.replaceChildren();if(!editing)return;for(const p of currentPoints()){const row=make('div',null,'point-config-row');row.append(make('span',p.Name+' · '+(demo&&p.Source==='simulate'?'模拟':'待接入'),'tiny'));const edit=make('button','编辑');edit.type='button';edit.onclick=()=>pointFields(p);const del=make('button','移除','danger');del.type='button';del.onclick=()=>{if(!confirm('移除点位 '+p.Name+'？保存草稿后生效。'))return;remember();selected.Points=selected.Points.filter(x=>x.ID!==p.ID);$('pointForm').hidden=true;setDirty();refresh();startPointPoll(true)};row.append(edit,del);host.append(row)}
}
function startPointPoll(force=false){
 const target=selected?.ID||null;if(!force&&target===pointTarget)return;pointTarget=target;pointEpoch++;const epoch=pointEpoch;clearTimeout(pointTimer);pointAbort?.abort();pointAbort=null;
 if(!selected){$('pointReadings').replaceChildren();return}
 const selectedTile=selected;
 const run=async()=>{if(epoch!==pointEpoch)return;if(document.hidden){pointTimer=setTimeout(run,2000);return}
  if(editing){drawReadings(demo?StudioRuntime.preview(selectedTile.Points,Date.now(),selectedTile):StudioRuntime.pending(selectedTile).Readings,'未发布')}
  else if(runtimeRelease&&selectedTile.Points?.length){
   const ctl=new AbortController();pointAbort=ctl;try{const data=await runtimeClient.points(factory.ID,selectedTile.ID,runtimeRelease.Version,ctl.signal);if(epoch===pointEpoch)drawReadings(data.Readings,'发布 V'+data.Version)}catch(e){if(epoch===pointEpoch){const p=$('pointReadings');p.replaceChildren(make('p','数据读取失败或运行版本变化；上次值不作为当前数据。','tiny'))}}finally{if(pointAbort===ctl)pointAbort=null}
  }else drawReadings([]);
  if(demo&&epoch===pointEpoch)pointTimer=setTimeout(run,2000)
 };run()
}
function refreshPointPanel(){const panel=$('pointPanel');if(!selected){panel.hidden=true;startPointPoll();return}panel.hidden=false;$('newPoint').hidden=!editing;$('pointConfigList').hidden=!editing;$('pointHint').textContent=demo?'组态草稿 · 模拟读数仅预览；真实接口仅保存连接配置。':'真实数据暂未接入。可配置来源和标识；没有现场读数。';
 if(pointTarget!==selected.ID){pointEdit=null;$('pointForm').hidden=true}drawPointConfig();startPointPoll();
}
function installPointUI(){
 $('newPoint').onclick=()=>{if(editing&&selected)pointFields()};$('ptSource').onchange=pointSource;$('cancelPoint').onclick=()=>{$('pointForm').hidden=true;pointEdit=null};
 $('pointForm').onsubmit=e=>{e.preventDefault();if(!editing||!selected)return;const p={ID:pointEdit||id(),Name:$('ptName').value.trim(),Unit:$('ptUnit').value.trim(),Source:$('ptSource').value,Address:$('ptAddress').value.trim(),Node:$('ptNode').value.trim()};for(const k of ['Min','Max','Base','PeriodSec','AlarmLow','AlarmHigh'])p[k]=Number($('pt'+k).value);p.AlarmEnabled=demo&&$('ptAlarmEnabled').checked;if(!demo){if(p.Source==='simulate'){message('仅演示模式允许该来源',true);return}for(const k of ['Min','Max','Base','PeriodSec','AlarmLow','AlarmHigh'])p[k]=0;}if(!p.Name){message('点位名称不能为空',true);return}if(p.Source==='simulate'&&(!(p.Min<p.Max)||p.Base<p.Min||p.Base>p.Max||p.PeriodSec<2||p.PeriodSec>3600||!['Min','Max','Base','PeriodSec'].every(k=>Number.isFinite(p[k])))){message('请检查模拟上下限、基准和周期',true);return}if(p.Source==='simulate'&&p.AlarmEnabled&&!(p.AlarmLow>=p.Min&&p.AlarmHigh<=p.Max&&p.AlarmLow<p.AlarmHigh)){message('告警高低限应在模拟范围内且低限小于高限',true);return}if(p.Source!=='simulate'&&!p.Address){message('请填写主题、路径或标识',true);return}const ps=currentPoints(),ix=ps.findIndex(x=>x.ID===p.ID);if(ix<0&&ps.length>=32){message('每个对象最多32个点位',true);return}remember();if(ix<0)ps.push(p);else ps[ix]=p;$('pointForm').hidden=true;pointEdit=null;setDirty();refresh();startPointPoll(true);message('点位配置已应用到草稿，请保存')};
 addEventListener('pagehide',()=>{pointEpoch++;clearTimeout(pointTimer);pointAbort?.abort()},{once:true})
}


// Bounded draft-only undo/redo. Publication and server revision are never undone here.
const undoStack=[],redoStack=[];const historyCap=20,historyChars=6*1024*1024;
function historyTrim(stack){while(stack.length>historyCap||stack.reduce((n,x)=>n+x.length,0)>historyChars)stack.shift()}
function remember(){if(!editing||!factory)return;undoStack.push(JSON.stringify(factory));historyTrim(undoStack);redoStack.length=0;historyUI()}
function historyUI(){if(!$('undoEdit'))return;$('undoEdit').disabled=!editing||!undoStack.length;$('redoEdit').disabled=!editing||!redoStack.length;$('duplicateObject').disabled=!editing||!selected}
function restoreHistory(from,to){
 if(!editing||!from.length)return;
 const current=JSON.stringify(factory),rev=factory.Revision,wid=workshop?.ID,sid=selected?.ID;
 const raw=from.pop();to.push(current);historyTrim(to);factory=JSON.parse(raw);factory.Revision=rev;
 if(page==='workshop')workshop=factory.Workshops.find(w=>w.ID===wid);
 selected=tiles().find(x=>x.ID===sid)||null;cell=selected?{x:selected.X,z:selected.Z}:null;
 setDirty();initFlags();refresh();startPointPoll(true);historyUI();message('草稿已恢复，保存后生效；当前发布不变')
}
function cloneTile(t){
 const c=JSON.parse(JSON.stringify(t));c.ID=id();c.Points=(c.Points||[]).map(p=>({...p,ID:id()}));c.Devices=(c.Devices||[]).map(cloneTile);return c
}
function duplicateObject(){
 if(!editing||!selected)return;
 const c=cloneTile(selected);c.Name=(c.Name+' 副本').slice(0,80);
 let found=false;for(let ring=1;ring<=24&&!found;ring++){for(let dz=-ring;dz<=ring&&!found;dz++){for(let dx=-ring;dx<=ring&&!found;dx++){if(Math.max(Math.abs(dx),Math.abs(dz))!==ring)continue;c.X=selected.X+dx;c.Z=selected.Z+dz;if(c.X>=-100000&&c.X<=100000&&c.Z>=-100000&&c.Z<=100000&&!overlap(c))found=true}}}
 if(!found){message('附近没有足够空白格，请手动选择空格',true);return}
 remember();tiles().push(c);selected=c;cell={x:c.X,z:c.Z};setDirty();grid.center(c.X+c.W/2,c.Z+c.D/2);refresh();message('已复制，设备和点位获得独立 ID')
}
function installHistory(){
 $('undoEdit').onclick=()=>restoreHistory(undoStack,redoStack);$('redoEdit').onclick=()=>restoreHistory(redoStack,undoStack);$('duplicateObject').onclick=duplicateObject;
 addEventListener('keydown',e=>{if(!editing||['INPUT','TEXTAREA','SELECT'].includes(e.target?.tagName)||e.target?.isContentEditable)return;if((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='z'){e.preventDefault();e.shiftKey?restoreHistory(redoStack,undoStack):restoreHistory(undoStack,redoStack)}else if((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='y'){e.preventDefault();restoreHistory(redoStack,undoStack)}});
}


let templates=[];
async function loadTemplates(){
 if(!editing)return;const data=await req('/api/studio/templates');templates=data.templates||[];
 const sel=$('templateCategory'),old=sel.value;sel.replaceChildren();const all=make('option','全部分类');all.value='';sel.append(all);
 for(const cat of [...new Set(templates.map(t=>t.Category))]){const o=make('option',cat);o.value=cat;sel.append(o)}sel.value=old;renderTemplates()
}
function renderTemplates(){
 const sel=$('templateSelect'),old=sel.value,cat=$('templateCategory').value,query=$('templateSearch').value.trim().toLowerCase();sel.replaceChildren();
 for(const t of templates.filter(t=>(!cat||t.Category===cat)&&(!query||[t.Name,t.ModelName,t.Tile.Model].some(x=>String(x||'').toLowerCase().includes(query))))){const o=make('option',t.Name+' · '+t.ModelName+(t.Available?'':' [资产缺失]'));o.value=t.ID;o.disabled=!t.Available;sel.append(o)}if([...sel.options].some(o=>o.value===old&&!o.disabled))sel.value=old;else if(sel.selectedIndex<0||sel.options[sel.selectedIndex]?.disabled){const i=[...sel.options].findIndex(o=>!o.disabled);sel.selectedIndex=i}
 renderTemplateCards();templateMeta()
}
function templateMeta(){const t=templates.find(t=>t.ID===$('templateSelect').value);$('templateMeta').textContent=t?t.Category+' · '+t.WidthMeters+'×'+t.DepthMeters+' m · '+(t.Tile.Points||[]).length+' 个点位 · '+(t.Origin==='builtin'?'自建标准模板':'自定义模板')+(demo?'；模拟设计默认值。':'；设计参数，数据待接入。'):'未找到匹配模板';$('placeTemplate').disabled=!t?.Available;for(const b of $('templateCards')?.querySelectorAll('[data-template-id]')||[])b.classList.toggle('selected',b.dataset.templateId===selValue());}
function placeTemplate(){
 if(!editing||!cell){message('请先在地图中选择空白格子',true);return}
 const t=templates.find(x=>x.ID===$('templateSelect').value);if(!t?.Available){message('请选择资产齐全的模板',true);return}
 const c=cloneTile(t.Tile),unit=page==='factory'?factory.CellSize:1;c.Kind='equipment';c.Name=t.Name;c.X=cell.x;c.Z=cell.z;c.W=Math.max(1,Math.ceil(t.WidthMeters/unit));c.D=Math.max(1,Math.ceil(t.DepthMeters/unit));c.Devices=[];
 if(c.W>64||c.D>64){message('当前网格边长下模板占地超过64格，请调整网格或先自定义尺寸',true);return}
 if(overlap(c)){message('模板占地与现有对象重叠，请选择其他空格',true);return}
 remember();tiles().push(c);selected=c;cell={x:c.X,z:c.Z};setDirty();refresh();message('模板已实例化，设备与点位为独立 ID，可继续编辑')
}
async function saveCustomTemplate(){
 if(!editing||!selected||page==='factory'&&selected.Kind!=='equipment'){message('请选择一个设备，而不是车间',true);return}
 const unit=page==='factory'?factory.CellSize:1;const Name=$('customTplName').value.trim()||selected.Name,Category=$('customTplCategory').value.trim(),ModelName=$('customTplModel').value.trim();
 if(!Category){message('请输入模板分类',true);return}if(!selected.Model){message('请选择已有 GLB 模型后保存模板',true);return}
 const button=$('saveTemplate');button.disabled=true;try{await json('/api/studio/templates','POST',{Name,Category,ModelName,Description:demo?'从选中设计设备保存的可复用模板，点位仅模拟或未连接。':'从选中设计设备保存的可复用模板，点位待接入。',WidthMeters:selected.W*unit,DepthMeters:selected.D*unit,Tile:{...selected,Devices:[]}});await loadTemplates();message('自定义设备模板已保存，所有本实例工厂可复用')}catch(e){fail(e)}finally{button.disabled=false}
}
function installTemplates(){if(!editing)return;$('templateCategory').onchange=renderTemplates;$('templateSearch').oninput=renderTemplates;$('templateSelect').onchange=templateMeta;$('refreshTemplates').onclick=()=>loadTemplates().catch(fail);$('placeTemplate').onclick=placeTemplate;$('saveTemplate').onclick=saveCustomTemplate;loadTemplates().catch(fail)}


let stateMap=new Map(),summaryTimer=0,summaryAbort=null,summaryEpoch=0;
function stateName(v){return demo?(StudioRuntime.names[v]||'未组态'):'未接入'}
function stateColor(v){return StudioRuntime.colors[v]||'#637781'}
function applySummary(states,failed=false){
 const next=new Map(states.map(s=>[s.TileID,s]));const signature=m=>[...m].map(([k,v])=>k+':'+v.State+':'+v.AlarmCount).join('|');const changed=signature(stateMap)!==signature(next);stateMap=next;
 const counts={normal:0,alarm:0,stale:0,offline:0,unconnected:0,unconfigured:0};for(const s of states)counts[s.State]=(counts[s.State]||0)+1;
 $('stateCounts').textContent=!demo?'暂无数据 · 待接入':failed?'运行状态读取失败 · 不作为实时状态':['normal','alarm','stale','offline','unconnected','unconfigured'].map(k=>stateName(k)+':'+counts[k]).join(' · ');
 if(changed){listUI();grid?.draw()}view3d?.setStates?.(stateMap)
}
function startSummary(){
 const epoch=++summaryEpoch;clearTimeout(summaryTimer);summaryAbort?.abort();
 const run=async()=>{if(epoch!==summaryEpoch)return;if(document.hidden){summaryTimer=setTimeout(run,3000);return}
  if(editing){applySummary(demo?StudioRuntime.summary(tiles(),page==='factory'):StudioRuntime.pendingSummary(tiles(),page==='factory'))}
  else if(runtimeRelease){const ac=new AbortController();summaryAbort=ac;try{const data=await runtimeClient.summary(factory.ID,page==='workshop'?workshop.ID:'',runtimeRelease.Version,ac.signal);if(epoch===summaryEpoch)applySummary(data.States)}catch{if(epoch===summaryEpoch)applySummary(tiles().map(t=>({TileID:t.ID,State:'stale',AlarmCount:0})),true)}finally{if(summaryAbort===ac)summaryAbort=null}}
  if(demo&&epoch===summaryEpoch)summaryTimer=setTimeout(run,3000)
 };run()
}
addEventListener('pagehide',()=>{summaryEpoch++;clearTimeout(summaryTimer);summaryAbort?.abort()},{once:true});


async function showOps(){const panel=$('opsPanel');if(!panel)return;panel.hidden=false;try{const result=await req('/api/studio/ops');const m=result.Metrics,metrics=$('opsMetrics');metrics.replaceChildren();
 const data=[['运行时间',Math.floor(m.UptimeSec/60)+' 分钟'],['Go 堆内存',formatSize(m.HeapBytes)],['Go 系统内存',formatSize(m.GoSysBytes)],['Goroutine',m.Goroutines],['数据库连接',m.DBInUse+'/'+m.DBOpen],['SQLite 主库',formatSize(m.DBFileBytes)],['WAL 文件',formatSize(m.WALBytes)],['工厂 / 已发布',m.Factories+' / '+m.Active],['发布历史',m.Releases],['资产 / 容量',m.Assets+' / '+formatSize(m.AssetBytes)],['自定义模板',m.Templates],['审计记录',m.AuditCount]];
 for(const [k,v] of data){const item=make('div',null,'ops-metric');item.append(make('span',k,'tiny'),make('strong',String(v)));metrics.append(item)}const audit=$('opsAudit');audit.replaceChildren();if(!result.Audit.length)audit.append(make('p','暂无审计记录。','tiny'));for(const a of result.Audit){const line=make('div',null,'audit-row');line.append(make('span',new Date(a.At).toLocaleString(),'tiny'),make('strong',a.Action),make('span',a.Actor+' · '+a.Target.slice(0,24),'tiny'),make('span','R'+a.Revision+' / G'+a.Generation,'tiny'));audit.append(line)}}catch(e){fail(e)}}


let propTab='base',propSelected=null,libraryTab='scene';
function setPropTab(tab){if(!selected)return;if(!demo&&tab==='rules')tab='base';propTab=tab;for(const el of document.querySelectorAll('[data-prop-tab]')){const yes=el.dataset.propTab===tab;el.classList.toggle('active',yes);el.setAttribute('aria-selected',String(yes))}for(const el of document.querySelectorAll('[data-prop-panel]'))el.hidden=el.dataset.propPanel!==tab;$('pointPanel').hidden=tab!=='data';$('applyObject').hidden=tab==='data';}
function updateInspector(){
 const sid=selected?.ID||null,changed=sid!==propSelected;propSelected=sid;
 $('inspectorTitle').textContent=selected?selected.Name:page==='factory'?'厂区外观':'对象属性';$('inspectorMeta').textContent=selected?(page==='factory'&&selected.Kind!=='equipment'?'车间 / 区域':'设备')+' · '+selected.X+', '+selected.Z:'当前空间属性';
 $('propTabs').hidden=!selected;$('inspectorActions').hidden=!selected;$('factorySettings').hidden=!!selected||page!=='factory';$('emptyInspector').hidden=!!selected||page==='factory';if(selected)setPropTab(changed?'base':propTab);else $('pointPanel').hidden=true
}
function setLibraryTab(tab){libraryTab=tab;const tpl=tab==='templates';$('scenePane').hidden=tpl;$('templatePanel').hidden=!tpl;$('leftScene').classList.toggle('active',!tpl);$('leftTemplates').classList.toggle('active',tpl);$('leftScene').setAttribute('aria-selected',String(!tpl));$('leftTemplates').setAttribute('aria-selected',String(tpl))}
function installEditorUI(){
 $('leftScene').onclick=()=>setLibraryTab('scene');$('leftTemplates').onclick=()=>setLibraryTab('templates');$('selectScope').onclick=()=>{selected=null;cell=null;refresh()};setLibraryTab('scene');
 for(const b of document.querySelectorAll('[data-prop-tab]'))b.onclick=()=>setPropTab(b.dataset.propTab);
 for(const [id,field] of [['toolMove','objX'],['toolRotate','objRotation'],['toolScale','objModelScale']])$(id).onclick=()=>{if(!selected){message('请先选择一个对象',true);return}setPropTab('transform');$(field).focus();$(field).select()};
 $('versions').onclick=async()=>{try{await loadReleaseInfo();$('releaseDialog').showModal()}catch(e){fail(e)}};$('closeRelease').onclick=()=>$('releaseDialog').close();
}
function renderTemplateCards(){
 const sel=$('templateSelect'),host=$('templateCards');if(!host)return;host.replaceChildren();for(const o of sel.options){const t=templates.find(x=>x.ID===o.value);if(!t)continue;const b=make('button',null,'editor-template-card'+(t.ID===sel.value?' selected':''));b.type='button';b.dataset.templateId=t.ID;b.disabled=!t.Available;b.draggable=!!t.Available;b.title=t.Available?'单击选择，或拖入网格画布':'资产缺失';const thumb=StudioUI.imageFor(t.Tile.Model,t.Name);b.append(thumb,make('strong',t.Name),make('small',t.WidthMeters+'×'+t.DepthMeters+'m · '+(t.Tile.Points||[]).length+'点','tiny'));b.onclick=()=>{sel.value=t.ID;templateMeta()};b.addEventListener('dragstart',e=>{sel.value=t.ID;templateMeta();e.dataTransfer.setData('application/x-studio-template',t.ID);e.dataTransfer.effectAllowed='copy'});host.append(b)}
 if(!host.children.length)host.append(make('p','未匹配设备模板。','empty-state'))
}

const selValue=()=>$('templateSelect').value;
initEditor();
})();