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
function disableDemo(){if(!demo)return;demo=false;$('propRules').hidden=true;$('demoPointOption').hidden=true;$('demoPointOption').disabled=true;$('pointForm').hidden=true;if(factory&&grid){$('modeBadge').textContent='草稿编辑';if(selected&&propTab==='rules')setPropTab('base');refresh();startPointPoll(true);startSummary()}}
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
function options(el,kind,current){el.replaceChildren();const empty=make('option',kind==='model'?(selected?.Flat?'无模型（平面区域）':page==='factory'&&selected?.Kind!=='equipment'?'默认通用工业厂房':'默认工业占位模型'):'未设置贴图');empty.value='';el.append(empty);for(const a of assets.filter(x=>x.Kind===kind)){const o=make('option',a.Name);o.value=a.ID;el.append(o)}el.value=current||''}
const tiles=()=>page==='workshop'?(workshop.Devices??=[]):(factory.Workshops??=[]);
const workshopBounds=()=>page==='workshop'&&workshop?{w:Math.max(1,Math.floor(workshop.W*(factory.CellSize||1))),d:Math.max(1,Math.floor(workshop.D*(factory.CellSize||1)))}:null;
const outOfWorkshop=t=>{const b=workshopBounds();return !!b&&(t.X<0||t.Z<0||t.X+t.W>b.w||t.Z+t.D>b.d)};
// Pending fields are draft edits too. Reject replacement/navigation until applied or saved.
function hasPendingPoint(){return !!($('pointForm')&&!$('pointForm').hidden)}
function pendingFields(){return unappliedObject||unappliedFactory||hasPendingPoint()}
function markPending(which){if(!editing||saveBusy)return;if(which==='object')unappliedObject=true;else unappliedFactory=true;$('sync').textContent='属性未保存 · 可直接保存草稿';$('sync').classList.add('dirty');$('saveLabel').textContent='保存草稿 *'}
function focusPending(){if(hasPendingPoint()&&selected){setPropTab('data');$('ptName')?.focus()}else if(unappliedObject&&selected){setPropTab('base');$('objName')?.focus()}else if(unappliedFactory)$('factoryName')?.focus()}
function ensureNoPending(){if(saveBusy){message('正在保存草稿，请稍候');return false}if(!pendingFields())return true;message(hasPendingPoint()?'请先应用或取消正在编辑的点位。':'有尚未保存的属性，请先点击顶部保存草稿，或应用当前属性。',true);focusPending();return false}
function validFields(form){for(const e of form.querySelectorAll('input,select,textarea')){if(e.disabled||(!demo&&e.closest('[data-prop-panel="rules"]')))continue;if(e.validity&&!e.validity.valid){const tab=e.closest('[data-prop-panel]')?.dataset.propPanel;if(tab)setPropTab(tab);e.focus();message('请检查输入：'+(e.closest('label')?.textContent.trim()||e.id),true);e.reportValidity?.();return false}}return true}
function readObjectProps(){if(!selected||!validFields($('objectForm')))return null;const t={...selected};t.Kind=page==='factory'?$('objKind').value:'equipment';if(t.Kind==='equipment'&&t.Devices?.length){message('此车间已有设备，需先处理车间内设备才能改为独立设备',true);return null}for(const k of ['Name','Color','Model','Texture'])t[k]=$('obj'+k).value.trim();if(t.Model)t.Flat=false;for(const k of ['X','Z','W','D','Rotation','ModelScale','ModelY','Roughness','Metalness'])t[k]=Number($('obj'+k).value);t.CustomMaterial=$('objCustomMaterial').checked;if(demo){t.SimMode=$('objSimMode').value;t.SimCycleSec=Number($('objSimCycleSec').value);t.SimSeed=Number($('objSimSeed').value)}if(!t.Name||!['X','Z','W','D','Rotation'].every(k=>Number.isInteger(t[k]))){message('请输入名称',true);return null}if(outOfWorkshop(t)){const b=workshopBounds();setPropTab('transform');$('objX').focus();message('超出车间范围（横 0–'+b.w+' m × 纵 0–'+b.d+' m），请在画布上拖回框内。未保存。',true);return null}if(overlap(t,t.ID)){setPropTab('transform');$('objX').focus();message('与其他对象占地重叠，请在画布上拖开。未保存。',true);return null}return t}
function readFactoryProps(){if(!validFields($('factorySettings')))return null;const name=$('factoryName').value.trim(),size=Number($('factoryCell').value);if(!name||!Number.isFinite(size)||size<1||size>100){message('工厂名称或网格边长无效',true);return null}return {Name:name,Description:$('factoryDesc').value,CellSize:size,GroundColor:$('groundColor').value,GroundTexture:$('groundTexture').value}}
function applyProperties(object=unappliedObject,space=unappliedFactory){if(hasPendingPoint()){message('请先应用或取消正在编辑的点位。',true);focusPending();return false}const t=object?readObjectProps():null,f=space?readFactoryProps():null;if(object&&!t||space&&!f)return false;if(!object&&!space)return true;remember();if(t){Object.assign(selected,t);cell={x:t.X,z:t.Z};unappliedObject=false}if(f){Object.assign(factory,f);unappliedFactory=false}setDirty();if(f)initFlags();refresh();return true}
function setDirty(){dirty=true;$('sync').textContent='未保存修改';$('sync').classList.add('dirty');$('saveLabel').textContent='保存草稿 *';if(view3d){view3d.dispose();view3d=null;showMap()}if(editing&&grid)startSummary()}
function syncLabel(){dirty=false;if(editing&&factory)loadCreation();$('sync').textContent=editing?'已保存 · 草稿 R'+factory.Revision:'运行 V'+runtimeRelease.Version+' · 发布快照';$('sync').classList.remove('dirty');$('saveLabel').textContent='保存草稿'}
const expandedWorkshops=new Set();
function listUI(){const ts=tiles();const oc=$('objectCount');if(oc)oc.textContent=ts.length;const cs=$('cellSize');if(cs)cs.textContent=page==='workshop'?1:factory.CellSize;const c=$('objectList');c.replaceChildren();if(!ts.length)c.append(make('p',page==='factory'?'还没有车间/区域，从区域库拖进来。':'还没有设备，从设备库拖进来。','tiny'));for(const t of ts){const row=make('div',null,'object-row');const b=make('button',null,'object-item'+(t.ID===selected?.ID?' selected':''));b.style.borderLeft='3px solid '+stateColor(stateMap.get(t.ID)?.State);b.title=stateName(stateMap.get(t.ID)?.State);b.type='button';b.append(make('span',(page==='factory'&&t.Kind==='equipment'?'设备 · ':'')+t.Name),make('small',page==='factory'&&t.Kind!=='equipment'?(t.Devices?.length||0)+'台':'','tiny'));b.onclick=()=>{if(!ensureNoPending())return;cell={x:t.X,z:t.Z};selected=t;grid.center(t.X+t.W/2,t.Z+t.D/2);refresh()};row.append(b);const canExpand=page==='factory'&&t.Kind!=='equipment'&&t.Devices?.length;if(canExpand){const tg=make('button',expandedWorkshops.has(t.ID)?'▾':'▸','tree-toggle');tg.type='button';tg.title=expandedWorkshops.has(t.ID)?'收起设备':'展开设备';tg.onclick=()=>{expandedWorkshops.has(t.ID)?expandedWorkshops.delete(t.ID):expandedWorkshops.add(t.ID);listUI()};row.append(tg)}c.append(row);if(canExpand&&expandedWorkshops.has(t.ID)){const group=make('div',null,'tree-children');for(const d of t.Devices){const a=make('a',d.Name,'tree-child');a.href=workshopURL(factory.ID,t.ID,true)+'&device='+encodeURIComponent(d.ID);group.append(a)}c.append(group)}}}
let creationRecords={},creationEpoch=0; function renderCreation(){if(!editing)return;let item=$("objectCreator");if(!item){item=make("small",null,"tiny creator-info");item.id="objectCreator";$("inspectorMeta").insertAdjacentElement("afterend",item)}item.hidden=!selected;if(selected)item.textContent=StudioAccounts.label(creationRecords[selected.ID])} async function loadCreation(){const n=++creationEpoch;try{const d=await req("/api/studio/creation/"+encodeURIComponent(factory.ID));if(n!==creationEpoch)return;creationRecords=d.Records||{};renderCreation()}catch{if(n===creationEpoch){creationRecords={};renderCreation()}}} function refresh(){updatePlaceHint();listUI();$('selectedCell').textContent=cell?'所选网格：'+cell.x+', '+cell.z:'所选网格：未选择';$('objectForm').hidden=!selected;$('emptyInspector').hidden=!!selected;
 if(selected&&!unappliedObject){const t=selected;$('kindLabel').hidden=page==='workshop';$('objKind').value=t.Kind||(page==='factory'?'workshop':'equipment');for(const k of ['Name','X','Z','W','D','Color','Rotation'])$('obj'+k).value=t[k];$('objModelScale').value=t.ModelScale||1;$('objModelY').value=t.ModelY||0;$('objCustomMaterial').checked=!!t.CustomMaterial;$('objRoughness').value=t.CustomMaterial?t.Roughness:.72;$('objMetalness').value=t.CustomMaterial?t.Metalness:.12;$('objSimMode').value=t.SimMode||'normal';$('objSimCycleSec').value=t.SimCycleSec||40;$('objSimSeed').value=t.SimSeed||0;options($('objModel'),'model',t.Model);options($('objTexture'),'texture',t.Texture);for(const e of $('objectForm').querySelectorAll('input,select'))e.disabled=!editing;$('applyObject').hidden=$('removeObject').hidden=!editing;const a=$('enterWorkshop');a.hidden=page==='workshop'||t.Kind==='equipment';a.href=page==='factory'?workshopURL(factory.ID,t.ID,editing):'#'}
 grid?.draw();emptyGuide();renderConnectionEditor();refreshPointPanel();historyUI();updateInspector();updateDesignGeometry();renderCreation()
}
const LINEAR_KINDS=new Set(['fence','wall','road','piperack','trestle','gate']);
const isLinear=t=>!!t&&LINEAR_KINDS.has(t.AreaKind);
const DECOR_KINDS=new Set(['vehicle','fence','wall','gate','lamp','tree','charger','windturbine','solarcarport']);
const isVehicle=t=>t.AreaKind==='vehicle'||t.Model==='builtin:car'||t.Model==='builtin:truck';
const isDecor=t=>DECOR_KINDS.has(t.AreaKind)||isVehicle(t);
const overlapAllowed=(a,b)=>(isDecor(a)&&b.Flat)||(isDecor(b)&&a.Flat);
function overlap(t,skip){return tiles().some(u=>u.ID!==skip&&t.X<u.X+u.W&&u.X<t.X+t.W&&t.Z<u.Z+u.D&&u.Z<t.Z+t.D&&!overlapAllowed(t,u))}
const pickTile=(x,z)=>tiles().filter(t=>x>=t.X&&x<t.X+t.W&&z>=t.Z&&z<t.Z+t.D).sort((a,b)=>(a.Flat-b.Flat)||(a.W*a.D-b.W*b.D))[0]||null;
function pick(x,z){if(!ensureNoPending())return false;cell={x,z};selected=pickTile(x,z);refresh()}
function addObject(){if(!editing||!ensureNoPending())return;if(!cell){message('请先选择一个空白格子',true);return}if(page==='workshop'&&outOfWorkshop({X:cell.x,Z:cell.z,W:1,D:1})){const b=workshopBounds();message('这里在车间范围外（'+b.w+'×'+b.d+' m），请点框内空格',true);grid?.draw();return}const t={ID:id(),Kind:page==='factory'?'workshop':'equipment',Name:page==='factory'?'新车间 '+(tiles().length+1):'新设备 '+(tiles().length+1),X:cell.x,Z:cell.z,W:1,D:1,Color:page==='factory'?'#8c9a9a':'#718992',Model:page==='factory'?'builtin:factorybuilding':'',Texture:'',Rotation:0,Devices:[]};if(overlap(t)){message('所选格子已被占用',true);return}remember();tiles().push(t);selected=t;setDirty();refresh();$('objName').focus();$('objName').select()}
function fillSettings(){if(page!=='factory'||unappliedFactory)return;$('factoryName').value=factory.Name;$('factoryDesc').value=factory.Description;$('factoryCell').value=factory.CellSize;$('groundColor').value=factory.GroundColor;options($('groundTexture'),'texture',factory.GroundTexture)}
function initFlags(){const sample=factory.ID.startsWith('sample-');const systemExample=factory.ID==='sample-legacy-yogurt'||factory.ID==='sample-dairy-20261227000000000000000000000001';const homeSection=systemExample?'example':'projects';for(const a of document.querySelectorAll('.editor-brand-group .back-link,.editor-brand-group .brand-mini')){a.href='/platform.html#'+homeSection;a.title=systemExample?'返回示例工厂':'返回工厂列表';a.setAttribute('aria-label',a.title)}if($('sampleProvenance'))$('sampleProvenance').hidden=!sample;for(const i of ['addObject','save'])$(i).hidden=!editing;$('editMode').hidden=editing;$('factorySettings').hidden=!editing||page!=='factory';$('modeBadge').textContent=editing?(demo?'演示模式 · 草稿编辑':'草稿编辑'):'独立运行 V'+runtimeRelease.Version;if(sample)$('modeBadge').textContent+=' · 示意样板，非实际工厂';$('modeBadge').className='pill '+(editing?'draft':'runtime');$('releasePanel').hidden=!editing;for(const k of ['undoEdit','redoEdit','duplicateObject'])$(k).hidden=!editing;$('reloadAssets').hidden=!editing;$('scopeTitle').textContent=page==='factory'?'全厂':'车间';$('listTitle').textContent=page==='factory'?'车间':'已放置设备';$('currentName').textContent=page==='factory'?factory.Name:factory.Name+' · '+workshop.Name;if(page==='workshop'){$('backFactory').hidden=false;$('backFactory').href=factoryURL(factory.ID,editing)}fillSettings()}
async function initEditor(){
 try{demo=(await req('/api/health')).studioMode==='demo'}catch{demo=false}
 $('propRules').hidden=!demo;$('demoPointOption').hidden=!demo;$('demoPointOption').disabled=!demo;
 $('editMode').onclick=()=>{const u=new URL(location.href);u.searchParams.set('edit','1');location.href=u};
 try{
 const path=location.pathname.match(/^\/workshops\/([a-zA-Z0-9_-]+)\/([a-zA-Z0-9_-]+)\.html$/);
 const fid=page==='factory'?q.get('id'):path?.[1]||q.get('factory');
 const wid=path?.[2]||q.get('workshop');if(!fid)throw new Error('缺少工厂 ID');
 runtimeID=fid;runtimeClient=StudioRuntime.client(headers);if(editing){[factory]=await Promise.all([req('/api/studio/factories/'+encodeURIComponent(fid)),loadAssets()]);await loadReleaseInfo()}else{const run=await runtimeClient.load(fid);factory=run.Factory;assets=run.Assets;runtimeHead=run.Head;runtimeRelease=run.Release;monitorRuntime(fid)}if(page==='workshop'){workshop=factory.Workshops.find(t=>t.ID===wid&&t.Kind!=='equipment');if(!workshop)throw new Error('车间不存在')}
 initFlags();if(page==='factory'&&window.StudioVisitAdmin){StudioVisitAdmin.install({editing, factory:()=>factory,dirty:()=>dirty||pendingFields(),assets:()=>assets,ready:()=>!!factory&&!saveBusy,request:req,message,release:()=>releaseInfo,onState:d=>{if(d.Head?.Generation===releaseInfo.Head?.Generation){releaseInfo.VisitEnabled=d.Published?.Enabled===true;renderReleaseInfo()}else loadReleaseInfo().catch(fail)}})}installPointUI();installHistory();installEditorUI();installTemplates();grid=createGrid($('map'));grid.fit();updatePlaceHint();document.addEventListener('pointerdown',e=>{if(canvasMenu&&!canvasMenu.contains(e.target))closeCanvasMenu()},true);document.addEventListener('keydown',e=>{if(e.key==='Escape'){closeCanvasMenu();disarmTemplate()}});addEventListener('resize',closeCanvasMenu);const appliedScene=async next=>{const wid=workshop?.ID,sid=selected?.ID;remember();factory=next;if(page==='workshop'){workshop=factory.Workshops.find(t=>t.ID===wid&&t.Kind!=='equipment');if(!workshop){syncLabel();location.href=factoryURL(factory.ID,true);return}}selected=tiles().find(t=>t.ID===sid)||null;cell=selected?{x:selected.X,z:selected.Z}:null;showMap();syncLabel();initFlags();refresh();grid.fit();startPointPoll(true);startSummary();loadReleaseInfo().catch(fail)};const sceneCtx={editing,ready:()=>!!factory&&!saveBusy&&!releaseBusy,dirty:()=>dirty||unappliedObject||unappliedFactory||($('pointForm')&&!$('pointForm').hidden),factory:()=>factory,scope:()=>page==='workshop'?workshop?.ID||'':'',selected:()=>selected,assets:()=>assets,request:req,message,applied:appliedScene};StudioCommandUI.install(sceneCtx);if(window.StudioSceneAI)StudioSceneAI.install(sceneCtx);$('objectForm')?.addEventListener('input',()=>markPending('object'));$('objectForm')?.addEventListener('change',()=>markPending('object'));$('objModel')?.addEventListener('change',()=>updateDesignGeometry());$('factorySettings')?.addEventListener('input',()=>markPending('factory'));$('factorySettings')?.addEventListener('change',()=>markPending('factory'));if(q.get('device')){selected=tiles().find(x=>x.ID===q.get('device'))||null;if(selected)cell={x:selected.X,z:selected.Z}}refresh();if(selected&&q.get('tab')==='data')setPropTab('data');syncLabel();startSummary();$('publish').onclick=()=>releaseAction('publish');$('rollback').onclick=()=>releaseAction('rollback');$('stopRelease').onclick=()=>releaseAction('stop');$('refreshRelease').onclick=()=>loadReleaseInfo().catch(fail);
 $('addObject').onclick=addObject;$('editMode').onclick=()=>{const u=new URL(location.href);u.searchParams.set('edit','1');location.href=u};
 $('copyLink').onclick=async()=>{if(editing&&!releaseInfo.Head.ActiveVersion){message('发布草稿后才有可访问的独立运行链接',true);return}if(editing){try{const run=await runtimeClient.load(factory.ID);if(page==='workshop'&&!run.Factory.Workshops.some(t=>t.ID===workshop.ID&&t.Kind!=='equipment')){message('当前发布版本中没有此车间，请发布草稿再分享',true);return}}catch(e){fail(e);return}}StudioUI.share(page==='factory'?factoryURL(factory.ID):workshopURL(factory.ID,workshop.ID));};
 $('save').onclick=async()=>{if(!editing||saveBusy||!applyProperties())return;saveBusy=true;$('save').disabled=true;const workspace=document.querySelector('.editor-workspace');workspace.inert=true;try{factory=await json('/api/studio/factories/'+factory.ID,'PUT',factory);if(page==='workshop')workshop=factory.Workshops.find(t=>t.ID===wid);if(selected)selected=tiles().find(t=>t.ID===selected.ID)||null;syncLabel();initFlags();refresh();await loadReleaseInfo();message('草稿已原子保存，已发布运行页面不受影响')}catch(e){fail(e)}finally{saveBusy=false;$('save').disabled=false;workspace.inert=false}};
 $('objectForm').onsubmit=e=>{e.preventDefault();if(editing&&selected&&!saveBusy)applyProperties(true,false)};
 $('removeObject').onclick=()=>{if(!editing||!selected||!ensureNoPending())return;if(!confirm('从当前布局移除 '+selected.Name+'？此操作保存后生效。'))return;const ts=tiles();remember();const owner=connectionOwner();owner.Connections=(owner.Connections||[]).filter(l=>l.From!==selected.ID&&l.To!==selected.ID);ts.splice(ts.findIndex(t=>t.ID===selected.ID),1);selected=null;setDirty();refresh()};
 $('applyFactory').onclick=()=>{if(editing&&page==='factory'&&!saveBusy)applyProperties(false,true)};
 $('reloadAssets').onclick=async()=>{if(!editing)return;if(dirty||!ensureNoPending()){message('请先保存属性与布局，避免刷新未应用的字段',true);return}try{await loadAssets();fillSettings();refresh();message('资产已刷新')}catch(e){fail(e)}};
 $('zoomIn').onclick=()=>{if(view3d)view3d.zoom(.8);else grid.zoom(1.25)};$('zoomOut').onclick=()=>{if(view3d)view3d.zoom(1.25);else grid.zoom(.8)};$('fit').onclick=()=>{if(view3d)view3d.fit();else grid.fit()};
 $('tabMap').onclick=showMap;$('tab3D').onclick=show3D;
 addEventListener('beforeunload',e=>{if(editing&&(dirty||pendingFields())){e.preventDefault();e.returnValue=''}});
 if(!editing)show3D();
 }catch(e){const needLogin=editing&&(e.status===401||e.status===403);if(needLogin){message('请先登录维护账号，登录后自动载入工厂',true);$('currentName').textContent='请先登录';setTimeout(()=>window.StudioAccounts?.open(),300)}else fail(e);$('currentName').textContent=needLogin?'请先登录':e.code==='not_published'?'尚未发布 / 已停用':'无法载入工厂';$('copyLink').disabled=true;$('modeBadge').textContent='没有可读取的运行快照';if(editing)$('editMode').disabled=true;else if(e.code==='not_published'&&runtimeID){try{runtimeHead=await runtimeClient.status(runtimeID);monitorRuntime(runtimeID)}catch{}}}
}
const connectionOwner=()=>page==='workshop'?workshop:factory;
const linkKinds={pipe:'工艺管线',conveyor:'输送线',agv:'AGV路径',utility:'公用工程'};
let linkMode=false,linkFrom=null,linkCursor=null,selectedLink=-1;
let baseEdit=false,basePanelOpen=false,baseImg=null,baseImgKey='';

function baseMapAsset(){const bm=factory?.BaseMap;return bm?assets.find(a=>a.ID===bm.Asset):null}
function renderBaseMapUI(){
 if(page!=='factory'||!editing||!factory){$('baseMapBtn')?.remove();$('baseMapPanel')?.remove();return}
 const corner=$('mapWrap')?.querySelector('.canvas-corner');if(!corner)return;
 let b=$('baseMapBtn');
 if(!b){b=make('button','底图','pill');b.id='baseMapBtn';b.type='button';b.title='上传平面图/航拍图垫底描布局';b.style.cssText='cursor:pointer;border:1px solid #9db8c0;background:#fff;position:relative;z-index:6;pointer-events:auto';b.onclick=()=>{basePanelOpen=!basePanelOpen;if(basePanelOpen)baseEdit=true;renderBaseMapUI();updatePlaceHint();grid?.draw()};corner.append(b)}
 const bm=factory.BaseMap;
 b.textContent=bm?'底图'+(bm.Locked?'（已锁定）':''):'底图';
 b.style.background=baseEdit?'#165dff':'#fff';b.style.color=baseEdit?'#fff':'';
 let panel=$('baseMapPanel');
 if(!basePanelOpen){panel?.remove();return}
 if(!panel){panel=make('div');panel.id='baseMapPanel';panel.style.cssText='position:absolute;top:48px;left:12px;z-index:7;background:#fff;border:1px solid #d9dee3;border-radius:6px;padding:10px;width:230px;display:grid;gap:8px;font-size:12px;color:#1d2129;box-shadow:0 6px 20px rgba(0,0,0,.18)';$('mapWrap').append(panel)}
 panel.replaceChildren(make('strong','底图描布局'));
 const file=make('input');file.type='file';file.accept='image/png,image/jpeg';file.style.cssText='width:100%';
 const up=make('label',bm?'换一张图（平面图/航拍图）':'上传平面图/航拍图');up.append(file);panel.append(up);
 file.onchange=async()=>{const f=file.files[0];if(!f)return;if(f.size>8*1048576){message('底图不能超过 8MB',true);return}
  try{const bmp=await createImageBitmap(f).catch(()=>null);const aspect=bmp?bmp.width/Math.max(bmp.height,1):1.5;
   const a=await req('/api/studio/assets?kind=texture&name='+encodeURIComponent(f.name),{method:'POST',body:f,headers:{'Content-Type':'application/octet-stream'}});
   await loadAssets();remember();
   const ts=tiles();let cx=0,cz=0,w=60;
   if(ts.length){const minX=Math.min(...ts.map(t=>t.X)),maxX=Math.max(...ts.map(t=>t.X+t.W)),minZ=Math.min(...ts.map(t=>t.Z)),maxZ=Math.max(...ts.map(t=>t.Z+t.D));cx=(minX+maxX)/2;cz=(minZ+maxZ)/2;w=Math.max(20,(maxX-minX)*1.25)}
   const d=w/aspect;factory.BaseMap={Asset:a.ID,X:Math.round((cx-w/2)*10)/10,Z:Math.round((cz-d/2)*10)/10,W:Math.round(w*10)/10,D:Math.round(d*10)/10,Opacity:.55,Locked:false,ShowOnScreen:false};
   baseEdit=true;setDirty();renderBaseMapUI();updatePlaceHint();grid?.fit();message('底图已垫上：拖动对齐，拖右下角缩放，对好后锁定再描车间');
  }catch(e){fail(e)}};
 if(bm){
  const opRow=make('label','透明度 ');const op=make('input');op.type='range';op.min=5;op.max=100;op.value=Math.round((bm.Opacity||.55)*100);op.style.cssText='width:130px;vertical-align:middle';
  op.oninput=()=>{bm.Opacity=op.value/100;grid?.draw()};op.onchange=()=>setDirty();opRow.append(op);panel.append(opRow);
  const lockRow=make('label',null,'check');const lock=make('input');lock.type='checkbox';lock.checked=!!bm.Locked;
  lock.onchange=()=>{remember();bm.Locked=lock.checked;setDirty();renderBaseMapUI();grid?.draw();message(bm.Locked?'底图已锁定，照着描车间吧':'底图已解锁，可拖动缩放')};
  lockRow.append(lock,make('span','锁定底图（描图时防误拖）'));panel.append(lockRow);
  const showRow=make('label',null,'check');const show=make('input');show.type='checkbox';show.checked=!!bm.ShowOnScreen;
  show.onchange=()=>{remember();bm.ShowOnScreen=show.checked;setDirty();message(bm.ShowOnScreen?'发布后大屏地面会显示底图':'大屏不显示底图，只作描图参考')};
  showRow.append(show,make('span','大屏也显示底图'));panel.append(showRow);
  panel.append(make('p',bm.Locked?'已锁定。点底图按钮可解锁。':'拖底图移动，拖右下角手柄缩放对齐。','tiny'));
  const row=make('div');row.style.cssText='display:flex;gap:6px';
  const fit=make('button','适配底图');fit.type='button';fit.onclick=()=>grid?.fit();
  const del=make('button','删除底图','danger');del.type='button';del.onclick=()=>{if(!confirm('删除底图？保存草稿后生效。'))return;remember();delete factory.BaseMap;baseEdit=false;setDirty();renderBaseMapUI();grid?.draw()};
  const done=make('button','完成','primary');done.type='button';done.onclick=()=>{basePanelOpen=false;baseEdit=false;renderBaseMapUI();updatePlaceHint();grid?.draw()};
  row.append(fit,del,done);panel.append(row);
 }
}

function renderConnectionEditor(){$('connectionEditor')?.remove();if(!editing||!factory)return;let b=$('linkModeBtn');if(!b){const corner=$('mapWrap')?.querySelector('.canvas-corner');if(!corner)return;b=make('button','连线','pill');b.id='linkModeBtn';b.type='button';b.title='连线：点起点，再点终点';b.style.cssText='cursor:pointer;border:1px solid #9db8c0;background:#fff;position:relative;z-index:6;pointer-events:auto';b.onclick=()=>setLinkMode(!linkMode);corner.append(b)}b.textContent=linkMode?(linkFrom?'连线：点终点':'连线：点起点'):'连线';b.style.background=linkMode?'#165dff':'#fff';b.style.color=linkMode?'#fff':'';renderBaseMapUI()}
function setLinkMode(on){linkMode=on;linkFrom=null;selectedLink=-1;updatePlaceHint();renderConnectionEditor();grid?.draw();if(on)message('连线模式：点起点，再点终点；Esc 退出')}
function addLink(a,b){const owner=connectionOwner(),links=owner.Connections||[];if(a.ID===b.ID)return;if(links.some(l=>l.From===a.ID&&l.To===b.ID)){message('这条线已经有了',true);return}if(links.length>=128){message('已达连接数量上限',true);return}remember();owner.Connections=[...links,{From:a.ID,To:b.ID,Kind:'pipe'}];setDirty();message('已连线：'+a.Name+' → '+b.Name);refresh()}
function deleteLink(i){const owner=connectionOwner(),links=owner.Connections||[];if(i<0||i>=links.length)return;remember();owner.Connections=links.filter((_,j)=>j!==i);selectedLink=-1;setDirty();message('连接已删除，保存草稿后生效');refresh()}
function openLinkMenu(i,px,py){closeCanvasMenu();selectedLink=i;grid?.draw();const owner=connectionOwner(),l=(owner.Connections||[])[i];if(!l)return;const byID=new Map(tiles().map(t=>[t.ID,t]));const menu=make('div',null,'canvas-context-menu');menu.id='canvasContextMenu';menu.append(make('strong',(byID.get(l.From)?.Name||'')+' → '+(byID.get(l.To)?.Name||'')));const b=make('button','删除连接','danger');b.type='button';b.onclick=()=>{closeCanvasMenu();deleteLink(i)};menu.append(b);document.body.append(menu);canvasMenu=menu;const r=menu.getBoundingClientRect();menu.style.left=Math.max(6,Math.min(px,innerWidth-r.width-6))+'px';menu.style.top=Math.max(6,Math.min(py,innerHeight-r.height-6))+'px'}
let canvasMenu=null,templateArmed=false;
function closeCanvasMenu(){canvasMenu?.remove();canvasMenu=null}
function openCanvasMenu(t,px,py,point=null){if(!editing||!ensureNoPending())return;closeCanvasMenu();templateArmed=false;updatePlaceHint();if(t){selected=t;cell={x:t.X,z:t.Z};refresh();view3d?.selectTile?.(t.ID)}else if(point){selected=null;cell=point;refresh()}const menu=make('div',null,'canvas-context-menu');menu.id='canvasContextMenu';menu.setAttribute('role','group');menu.setAttribute('aria-label','画布快捷操作');menu.append(make('strong',t?t.Name:point?'空白网格':'三维视图'));const action=(name,fn,danger=false)=>{const b=make('button',name,danger?'danger':'');b.type='button';b.onclick=()=>{closeCanvasMenu();fn()};menu.append(b)};if(t){action('聚焦对象',()=>view3d?view3d.focusTile(t.ID):grid.center(t.X+t.W/2,t.Z+t.D/2));action('编辑属性',()=>{setPropTab('base');$('objName').focus()});if(page==='factory'&&t.Kind!=='equipment')action('进入车间',()=>location.href=workshopURL(factory.ID,t.ID,true));action('复制对象',duplicateObject);action('删除对象',()=>$('removeObject').click(),true)}else if(point){action(page==='factory'?'新增车间':'新增设备',addObject);action(page==='factory'?'从区域库放置':'从设备库放置',()=>setLibraryTab('templates'));action('AI 布局',()=>$('sceneAI')?.click())}else{action('切换 2D 布局',showMap);action('AI 布局',()=>$('sceneAI')?.click())}action('全景复位',()=>view3d?view3d.fit():grid.fit());document.body.append(menu);canvasMenu=menu;const r=menu.getBoundingClientRect();menu.style.left=Math.max(6,Math.min(px,innerWidth-r.width-6))+'px';menu.style.top=Math.max(6,Math.min(py,innerHeight-r.height-6))+'px';menu.querySelector('button')?.focus({preventScroll:true})}
function updatePlaceHint(){const h=$('mapWrap')?.querySelector('.map-hint');if(h)h.textContent=baseEdit&&factory?.BaseMap&&!factory.BaseMap.Locked?'拖底图移动 · 拖右下角缩放对齐 · 对好后在底图面板锁定':linkMode?(linkFrom?'连线：点终点完成，点空白取消起点，Esc 退出':'连线：点起点')+' · 点线选中，右键或 Delete 删除':templateArmed?(page==='factory'?'点画布放下车间/区域；Esc 取消':'点画布放下设备，点车间就进车间；Esc 取消'):isLinear(selected)?'拖端点改长度 · 拖圆柄改方向 · 拖中间移动':'拖动移动 · 滚轮缩放 · 右键菜单';if($('map'))$('map').classList.toggle('placing-template',templateArmed)}
function disarmTemplate(){templateArmed=false;updatePlaceHint()}
function emptyGuide(){const wrap=$('mapWrap');if(!wrap||!editing)return;let box=$('firstObjectGuide');if(tiles().length){box?.remove();return}if(box)return;box=make('section',null,'editor-first-object');box.id='firstObjectGuide';box.append(make('strong',page==='factory'?'开始布置你的工厂':'开始布置这个车间'),make('p',page==='factory'?'让 AI 拟出厂区方案，或从区域库拖车间/区域进来。':'用 AI 创建布局，或先从设备库选择一个模型。','tiny'));const b=make('button','AI 布局','primary'),manual=make('button',page==='factory'?'打开区域库':'打开设备库');b.type=manual.type='button';b.onclick=()=>$('sceneAI')?.click();manual.onclick=()=>{if(!ensureNoPending())return;setLibraryTab('templates');box.remove()};const row=make('div',null,'first-object-actions');row.append(b,manual);box.append(row);wrap.append(box)}
function createGrid(canvas){const g=canvas.getContext('2d');let x=0,z=0,scale=48,drag=null,width=1,height=1;let raf=0;
 const linearGeom=t=>{const cx=t.X+t.W/2,cz=t.Z+t.D/2,len=Math.max(t.W,t.D),wid=Math.min(t.W,t.D),r=(t.Rotation||0)*Math.PI/180,dir=t.W>=t.D?[Math.cos(r),-Math.sin(r)]:[Math.sin(r),Math.cos(r)];let perp=[-dir[1],dir[0]];if(perp[1]>0||(perp[1]===0&&perp[0]<0))perp=[-perp[0],-perp[1]];return{cx,cz,len,wid,dir,perp,ang:Math.atan2(dir[1],dir[0])}};
 const linearHandles=t=>{const q=linearGeom(t),off=q.wid/2+30/scale;return{...q,ends:[[q.cx-q.dir[0]*q.len/2,q.cz-q.dir[1]*q.len/2],[q.cx+q.dir[0]*q.len/2,q.cz+q.dir[1]*q.len/2]],rot:[q.cx+q.perp[0]*off,q.cz+q.perp[1]*off]}};
 const thumbCache=new Map();
 function tileThumb(model){const src=window.StudioUI?.thumb?.(model);if(!src)return null;let img=thumbCache.get(src);if(img===false)return null;if(!img){img=new Image();img.onload=()=>draw();img.onerror=()=>thumbCache.set(src,false);img.src=src;thumbCache.set(src,img)}return img.complete&&img.naturalWidth?img:null}
 function draw(){if(raf)return;raf=requestAnimationFrame(()=>{raf=0;const dpr=Math.min(devicePixelRatio||1,2),r=canvas.getBoundingClientRect();width=r.width||1;height=r.height||1;const bw=Math.round(width*dpr),bh=Math.round(height*dpr);if(canvas.width!==bw||canvas.height!==bh){canvas.width=bw;canvas.height=bh}g.setTransform(dpr,0,0,dpr,0,0);g.fillStyle='#13212a';g.fillRect(0,0,width,height);canvas.dataset.centerX=x;canvas.dataset.centerZ=z;canvas.dataset.scale=scale;const left=x-width/scale/2,top=z-height/scale/2;const right=x+width/scale/2,bottom=z+height/scale/2;
 const px=a=>(a-left)*scale,pz=a=>(a-top)*scale;const step=scale<14?5:1;const x0=Math.floor(left/step)*step,z0=Math.floor(top/step)*step;
 g.lineWidth=1;for(let a=x0;a<=right;a+=step){g.strokeStyle=a===0?'#60858b':a%5===0?'#3b535c':'#263a44';g.beginPath();g.moveTo(px(a),0);g.lineTo(px(a),height);g.stroke();if(a%5===0||scale>64){g.fillStyle='#81969f';g.font='11px monospace';g.fillText(a,px(a)+3,14)}}for(let a=z0;a<=bottom;a+=step){g.strokeStyle=a===0?'#60858b':a%5===0?'#3b535c':'#263a44';g.beginPath();g.moveTo(0,pz(a));g.lineTo(width,pz(a));g.stroke();if(a%5===0){g.fillStyle='#81969f';g.font='11px monospace';g.fillText(a,3,pz(a)+13)}}

 if(page==='factory'&&factory?.BaseMap){const bm=factory.BaseMap,a=assets.find(x=>x.ID===bm.Asset);
  if(a&&baseImgKey!==a.ID){baseImgKey=a.ID;baseImg=null;fetch(a.URL,{headers:headers()}).then(r=>r.ok?r.blob():Promise.reject(new Error('底图加载失败'))).then(b=>{const img=new Image();img.onload=()=>{baseImg=img;draw()};img.src=URL.createObjectURL(b)}).catch(e=>message(e.message,true))}
  if(baseImg&&baseImg.complete&&baseImg.naturalWidth){g.save();g.globalAlpha=bm.Opacity||.55;g.drawImage(baseImg,px(bm.X),pz(bm.Z),bm.W*scale,bm.D*scale);g.restore();
   if(baseEdit){g.save();g.strokeStyle=bm.Locked?'#8a9ba3':'#ffb020';g.lineWidth=2;g.setLineDash([7,4]);g.strokeRect(px(bm.X),pz(bm.Z),bm.W*scale,bm.D*scale);g.setLineDash([]);
    if(!bm.Locked){g.fillStyle='#ffb020';g.fillRect(px(bm.X+bm.W)-8,pz(bm.Z+bm.D)-8,16,16);g.strokeStyle='#5a3c00';g.strokeRect(px(bm.X+bm.W)-8,pz(bm.Z+bm.D)-8,16,16)}
    g.font='600 12px Microsoft YaHei,sans-serif';g.fillStyle='rgba(20,30,36,.9)';const bl='底图'+(bm.Locked?' · 已锁定':' · 拖动/缩放对齐');const btw=g.measureText(bl).width+14;g.fillRect(px(bm.X),pz(bm.Z)-24,btw,20);g.fillStyle='#fff';g.fillText(bl,px(bm.X)+7,pz(bm.Z)-10);g.restore()}}}
 const wb=workshopBounds();if(wb){const alarm=tiles().some(outOfWorkshop)||!!(drag?.candidate&&outOfWorkshop(drag.candidate));const bx=px(0),bz=pz(0),bw=wb.w*scale,bh=wb.d*scale;g.fillStyle=alarm?'rgba(255,90,70,.07)':'rgba(64,160,175,.10)';g.fillRect(bx,bz,bw,bh);g.save();g.strokeStyle=alarm?'#ff7667':'#57c7d4';g.lineWidth=alarm?3:2;g.setLineDash(alarm?[]:[9,5]);g.strokeRect(bx,bz,bw,bh);g.setLineDash([]);g.lineWidth=3;const cl=Math.min(18,bw/4,bh/4);for(const [cx,cz,sx,sz] of [[bx,bz,1,1],[bx+bw,bz,-1,1],[bx,bz+bh,1,-1],[bx+bw,bz+bh,-1,-1]]){g.beginPath();g.moveTo(cx+sx*cl,cz);g.lineTo(cx,cz);g.lineTo(cx,cz+sz*cl);g.stroke()}const label=workshop.Name+' · 车间范围 '+wb.w+'×'+wb.d+' m'+(alarm?' · 有设备超出范围，请拖回框内':'');g.font='600 13px Microsoft YaHei,sans-serif';const tw=Math.min(g.measureText(label).width+16,Math.max(80,width-16));const lx=Math.max(8,Math.min(bx+6,width-tw-8)),ly=Math.max(8,bz+6);g.fillStyle=alarm?'rgba(120,28,20,.92)':'rgba(10,42,52,.92)';g.fillRect(lx,ly,tw,24);g.strokeStyle=alarm?'#ff7667':'#57c7d4';g.lineWidth=1;g.strokeRect(lx,ly,tw,24);g.fillStyle='#fff';g.fillText(label,lx+8,ly+16,tw-16);g.restore()}
 if(cell){g.fillStyle='#4c8b9b66';g.fillRect(px(cell.x),pz(cell.z),scale,scale);g.strokeStyle='#83d0d8';g.strokeRect(px(cell.x)+1,pz(cell.z)+1,scale-2,scale-2)}
 for(const t of [...tiles()].sort((a,b)=>(b.Flat-a.Flat))){if(t.X+t.W<left||t.X>right||t.Z+t.D<top||t.Z>bottom)continue;const dx=px(t.X)+2,dz=pz(t.Z)+2,dw=t.W*scale-4,dh=t.D*scale-4;if(dw<1||dh<1)continue;const sel=t.ID===selected?.ID,st=stateColor(stateMap.get(t.ID)?.State);
  if(isLinear(t)&&(drag?.candidate?.ID!==t.ID||!drag.moved)){const q=linearGeom(t);g.save();g.translate(px(q.cx),pz(q.cz));g.rotate(q.ang);g.fillStyle=t.Color;g.globalAlpha=.85;g.fillRect(-q.len*scale/2+2,-q.wid*scale/2+2,q.len*scale-4,Math.max(4,q.wid*scale-4));g.globalAlpha=1;g.strokeStyle=sel?'#c3f2f0':st;g.lineWidth=sel?2:1;g.strokeRect(-q.len*scale/2+2,-q.wid*scale/2+2,q.len*scale-4,Math.max(4,q.wid*scale-4));g.restore();
   if(q.len*scale>70){g.save();g.font='600 12px Microsoft YaHei,sans-serif';const label=t.Name+' '+q.len+'m';const tw=g.measureText(label).width+14;g.fillStyle='rgba(240,244,245,.9)';g.fillRect(px(q.cx)-tw/2,pz(q.cz)-11,tw,22);g.fillStyle='#10242a';g.textAlign='center';g.fillText(label,px(q.cx),pz(q.cz)+4);g.restore()}continue}
  if(page==='workshop'){g.fillStyle=t.Color;g.globalAlpha=.35;g.fillRect(dx,dz,dw,dh);g.globalAlpha=1;const img=dw>30&&dh>24?tileThumb(t.Model):null;if(img){g.save();g.beginPath();g.rect(dx,dz,dw,dh);g.clip();const cs=Math.max(dw/img.naturalWidth,dh/img.naturalHeight),sw=dw/cs,sh=dh/cs;g.drawImage(img,(img.naturalWidth-sw)/2,(img.naturalHeight-sh)/2,sw,sh,dx,dz,dw,dh);g.restore()}g.strokeStyle=sel?'#c3f2f0':st;g.lineWidth=sel?3:2;g.strokeRect(dx,dz,dw,dh);if(dw>38&&dh>28){g.save();g.beginPath();g.rect(dx,dz,dw,dh);g.clip();g.fillStyle='rgba(10,24,30,.85)';g.fillRect(dx,dz+dh-19,dw,19);g.fillStyle='#fff';g.font='600 12px Microsoft YaHei,sans-serif';g.fillText(t.Name,dx+6,dz+dh-6,dw-12);g.restore()}}
  else{g.fillStyle=t.Color;g.globalAlpha=.77;g.fillRect(dx,dz,dw,dh);g.globalAlpha=1;const devs=t.Devices||[];if(devs.length&&dw>70&&dh>54){const bx=Math.min(...devs.map(d=>d.X)),bz=Math.min(...devs.map(d=>d.Z)),ex=Math.max(...devs.map(d=>d.X+d.W)),ez=Math.max(...devs.map(d=>d.Z+d.D)),iw=dw-16,ih=dh-48,ms=Math.min(iw/Math.max(ex-bx,1),ih/Math.max(ez-bz,1)),ox=dx+8+(iw-(ex-bx)*ms)/2,oz=dz+42+(ih-(ez-bz)*ms)/2;for(const d of devs){g.fillStyle=d.Color||'#9fb4ba';g.globalAlpha=.95;g.fillRect(ox+(d.X-bx)*ms,oz+(d.Z-bz)*ms,Math.max(3,d.W*ms-1),Math.max(3,d.D*ms-1))}g.globalAlpha=1}g.strokeStyle=sel?'#c3f2f0':st;g.lineWidth=sel?2:1;g.strokeRect(dx,dz,dw,dh);if(dw>38&&dh>20){g.save();g.beginPath();g.rect(dx+3,dz+2,dw-6,dh-4);g.clip();g.fillStyle='rgba(240,244,245,.88)';g.fillRect(dx+3,dz+3,Math.min(dw-6,150),dh>36?36:20);g.fillStyle='#10242a';g.font='600 13px Microsoft YaHei,sans-serif';g.fillText(t.Name,dx+6,dz+17,dw-12);if(dh>36){g.font='11px monospace';g.fillText(t.W+'×'+t.D+(devs.length?' · '+devs.length+'台':'')+' · '+stateName(stateMap.get(t.ID)?.State),dx+6,dz+32)}g.restore()}}}
 g.save();for(const [li,l] of (connectionOwner().Connections||[]).slice(0,256).entries()){const a=tiles().find(t=>t.ID===l.From),b=tiles().find(t=>t.ID===l.To);if(!a||!b)continue;const cx=t=>px(t.X+t.W/2+(t.CenterOffsetX||0)),cz=t=>pz(t.Z+t.D/2+(t.CenterOffsetZ||0));g.lineWidth=li===selectedLink?4:2;g.strokeStyle=li===selectedLink?'#ffb020':l.Kind==='agv'?'#e4bd62':l.Kind==='utility'?'#df9967':'#d0ecf2';g.setLineDash(l.Kind==='agv'?[5,4]:[]);g.beginPath();g.moveTo(cx(a),cz(a));g.lineTo(cx(b),cz(a));g.lineTo(cx(b),cz(b));g.stroke()}g.restore();if(page!=='workshop'){for(const t of tiles()){const dx=px(t.X)+2,dz=pz(t.Z)+2,dw=t.W*scale-4,dh=t.D*scale-4;if(dw<=38||dh<=20)continue;const devs=t.Devices||[];g.save();g.beginPath();g.rect(dx+3,dz+2,dw-6,dh-4);g.clip();g.fillStyle='rgba(240,244,245,.92)';g.fillRect(dx+3,dz+3,Math.min(dw-6,150),dh>36?36:20);g.fillStyle='#10242a';g.font='600 13px Microsoft YaHei,sans-serif';g.fillText(t.Name,dx+6,dz+17,dw-12);if(dh>36){g.font='11px monospace';g.fillText(t.W+'×'+t.D+(devs.length?' · '+devs.length+'台':'')+' · '+stateName(stateMap.get(t.ID)?.State),dx+6,dz+32)}g.restore()}}if(linkMode&&linkFrom&&linkCursor){g.save();g.strokeStyle='#ffb020';g.lineWidth=2;g.setLineDash([6,4]);g.beginPath();const ax=px(linkFrom.X+linkFrom.W/2),az=pz(linkFrom.Z+linkFrom.D/2);g.moveTo(ax,az);g.lineTo(px(linkCursor.x),az);g.lineTo(px(linkCursor.x),pz(linkCursor.z));g.stroke();g.restore()}
  if(editing&&selected&&isLinear(selected)){const h=linearHandles(selected);g.save();g.strokeStyle='#83d0d8';g.lineWidth=1.5;g.setLineDash([4,3]);g.beginPath();g.moveTo(px(h.cx),pz(h.cz));g.lineTo(px(h.rot[0]),pz(h.rot[1]));g.stroke();g.setLineDash([]);
   for(const [ex,ez] of h.ends){g.beginPath();g.arc(px(ex),pz(ez),8,0,7);g.fillStyle='#b5f4ee';g.fill();g.strokeStyle='#0e3a42';g.lineWidth=2;g.stroke()}
   g.beginPath();g.arc(px(h.rot[0]),pz(h.rot[1]),10,0,7);g.fillStyle='#ffb020';g.fill();g.strokeStyle='#5a3c00';g.stroke();g.fillStyle='#5a3c00';g.font='700 13px sans-serif';g.textAlign='center';g.fillText('↻',px(h.rot[0]),pz(h.rot[1])+4.5);g.restore()}
  else if(editing&&selected){const dx=px(selected.X+selected.W),dz=pz(selected.Z+selected.D);g.fillStyle='#b5f4ee';g.fillRect(dx-7,dz-7,8,8)}
 if(drag?.candidate&&drag.moved){const a=drag.candidate;g.fillStyle=drag.valid?'#61c7b44a':'#f177684a';g.strokeStyle=drag.valid?'#a6f1e5':'#ff7667';g.lineWidth=2;
  if(isLinear(a)){const q=linearGeom(a);g.save();g.translate(px(q.cx),pz(q.cz));g.rotate(q.ang);g.fillRect(-q.len*scale/2,-q.wid*scale/2,q.len*scale,Math.max(4,q.wid*scale));g.strokeRect(-q.len*scale/2,-q.wid*scale/2,q.len*scale,Math.max(4,q.wid*scale));g.restore()}
  else{g.fillRect(px(a.X),pz(a.Z),a.W*scale,a.D*scale);g.strokeRect(px(a.X)+1,pz(a.Z)+1,a.W*scale-2,a.D*scale-2)}}
 })}function world(clientX,clientY){const r=canvas.getBoundingClientRect();return{x:x+(clientX-r.left-r.width/2)/scale,z:z+(clientY-r.top-r.height/2)/scale}}
 function zoom(f,cx,cy){const old= cx!==undefined?world(cx,cy):null;scale=Math.max(8,Math.min(150,scale*f));if(old){const n=world(cx,cy);x+=old.x-n.x;z+=old.z-n.z}draw()}
 const constrain=()=>{x=Math.min(100000,Math.max(-100000,x));z=Math.min(100000,Math.max(-100000,z))};
 function linkAt(p){const links=(connectionOwner().Connections||[]).slice(0,256);const seg=(px1,pz1,px2,pz2)=>{const dx=px2-px1,dz=pz2-pz1,len=dx*dx+dz*dz||1;let t=((p.x-px1)*dx+(p.z-pz1)*dz)/len;t=Math.max(0,Math.min(1,t));return Math.hypot(p.x-(px1+t*dx),p.z-(pz1+t*dz))*scale};for(let i=links.length-1;i>=0;i--){const a=tiles().find(t=>t.ID===links[i].From),b=tiles().find(t=>t.ID===links[i].To);if(!a||!b)continue;const ax=a.X+a.W/2+(a.CenterOffsetX||0),az=a.Z+a.D/2+(a.CenterOffsetZ||0),bx=b.X+b.W/2+(b.CenterOffsetX||0),bz=b.Z+b.D/2+(b.CenterOffsetZ||0);if(seg(ax,az,bx,az)<8||seg(bx,az,bx,bz)<8)return i}return -1}
 canvas.addEventListener('dragover',e=>{if(editing&&e.dataTransfer.types.includes('application/x-studio-template')){e.preventDefault();e.dataTransfer.dropEffect='copy';$('mapWrap').classList.add('drop-target')}});canvas.addEventListener('dragleave',()=>$('mapWrap').classList.remove('drop-target'));canvas.addEventListener('drop',e=>{const tid=e.dataTransfer.getData('application/x-studio-template');if(!editing||!tid)return;e.preventDefault();if(!ensureNoPending())return;$('mapWrap').classList.remove('drop-target');const t=templates.find(x=>x.ID===tid&&x.Available);if(!t)return;const p=world(e.clientX,e.clientY);cell={x:Math.floor(p.x),z:Math.floor(p.z)};if([...$('templateSelect').options].some(o=>o.value===tid)){$('templateSelect').value=tid;placeTemplate()}});canvas.addEventListener('contextmenu',e=>{if(editing)e.preventDefault()});canvas.addEventListener('pointerdown',e=>{if(e.button!==0&&(!editing||e.button!==2))return;if(drag)return;closeCanvasMenu();const right=e.button===2;const p=world(e.clientX,e.clientY);const inside=editing?pickTile(p.x,p.z):null;let handleMode=null;if(!right&&editing&&isLinear(selected)){const h=linearHandles(selected);if(Math.hypot(p.x-h.rot[0],p.z-h.rot[1])*scale<16)handleMode='rotate';else if(h.ends.some(([ex,ez])=>Math.hypot(p.x-ex,p.z-ez)*scale<16))handleMode='length'}
 const corner=!right&&editing&&selected&&!isLinear(selected)&&Math.abs(p.x-(selected.X+selected.W))*scale<12&&Math.abs(p.z-(selected.Z+selected.D))*scale<12;const bm0=page==='factory'?factory?.BaseMap:null;
 const baseMode=!right&&editing&&baseEdit&&bm0&&!bm0.Locked?(Math.abs(p.x-(bm0.X+bm0.W))*scale<18&&Math.abs(p.z-(bm0.Z+bm0.D))*scale<18?'base-scale':(p.x>=bm0.X&&p.x<=bm0.X+bm0.W&&p.z>=bm0.Z&&p.z<=bm0.Z+bm0.D)?'base-move':null):null;
 if(baseMode)remember();
 const tile=right||linkMode||baseMode?null:(corner||handleMode)?selected:inside;drag={id:e.pointerId,right,sx:e.clientX,sy:e.clientY,x,z,moved:false,tile,resize:!!corner,mode:handleMode,base:baseMode,baseStart:bm0?{...bm0}:null,basePX:p.x,basePZ:p.z,offsetX:tile?p.x-tile.X:0,offsetZ:tile?p.z-tile.Z:0,candidate:null,valid:true};canvas.setPointerCapture(e.pointerId)});
 canvas.addEventListener('pointermove',e=>{const p=world(e.clientX,e.clientY);linkCursor=p;if(linkMode&&linkFrom)draw();$('gridInfo').textContent='光标坐标 ('+Math.floor(p.x)+', '+Math.floor(p.z)+')';if(!drag||drag.id!==e.pointerId)return;const dx=e.clientX-drag.sx,dy=e.clientY-drag.sy;if(Math.hypot(dx,dy)>4)drag.moved=true;if(drag.moved){if(drag.base&&factory?.BaseMap){const bm=factory.BaseMap,st=drag.baseStart;
   if(drag.base==='base-move'){bm.X=Math.round((st.X+p.x-drag.basePX)*10)/10;bm.Z=Math.round((st.Z+p.z-drag.basePZ)*10)/10}
   else{const aspect=st.W/Math.max(st.D,.1);bm.W=Math.max(2,Math.min(400,Math.round((p.x-st.X)*10)/10));bm.D=Math.round(bm.W/aspect*10)/10}
   $('gridInfo').textContent='底图 '+bm.W+'×'+bm.D+' 格 · 位置 '+bm.X+', '+bm.Z;}
  else if(drag.tile){const t=drag.tile,a={...t};
   if(drag.mode==='length'){const q=linearGeom(t),len=Math.max(2,Math.min(64,Math.round(2*Math.hypot(p.x-q.cx,p.z-q.cz))));if(t.W>=t.D){a.W=len;a.X=Math.round(q.cx-len/2)}else{a.D=len;a.Z=Math.round(q.cz-len/2)}}
   else if(drag.mode==='rotate'){const q=linearGeom(t),screen=Math.atan2(p.z-q.cz,p.x-q.cx)*180/Math.PI;let rot=t.W>=t.D?-screen:90-screen;rot=Math.round(rot/15)*15;a.Rotation=((rot%360)+360)%360}
   else if(drag.resize){a.W=Math.max(1,Math.min(64,Math.round(p.x-t.X)));a.D=Math.max(1,Math.min(64,Math.round(p.z-t.Z)))}else{a.X=Math.max(-100000,Math.min(100000,Math.round(p.x-drag.offsetX)));a.Z=Math.max(-100000,Math.min(100000,Math.round(p.z-drag.offsetZ)))}
   drag.candidate=a;const ov=drag.mode==='rotate'?false:overlap(a,t.ID),out=outOfWorkshop(a);drag.valid=!ov&&!out;
   $('gridInfo').textContent=drag.mode==='length'?'长度 '+Math.max(a.W,a.D)*(page==='factory'?factory.CellSize||1:1)+' m':drag.mode==='rotate'?'方向 '+a.Rotation+'°':(drag.resize?'吸附尺寸 '+a.W+'×'+a.D:'吸附坐标 '+a.X+', '+a.Z)+(out?' · 超出车间范围，请拖回框内':ov?' · 与对象重叠':'');}else{x=drag.x-dx/scale;z=drag.z-dy/scale;constrain()}draw()}});
 canvas.addEventListener('pointerup',e=>{if(!drag||drag.id!==e.pointerId)return;const d=drag,p=world(e.clientX,e.clientY);drag=null;if(!d.moved){const at={x:Math.floor(p.x),z:Math.floor(p.z)},t=pickTile(at.x,at.z);if(d.right){const li=editing?linkAt(p):-1;if(li>=0){openLinkMenu(li,e.clientX,e.clientY);return}openCanvasMenu(t,e.clientX,e.clientY,at);return}if(linkMode&&editing){if(!t){linkFrom=null;renderConnectionEditor();updatePlaceHint();draw();return}if(!linkFrom){linkFrom=t;selected=t;cell={x:t.X,z:t.Z};message('起点：'+t.Name+'，再点终点');refresh()}else{const a=linkFrom;linkFrom=null;addLink(a,t)}return}if(editing&&!t){const li=linkAt(p);if(li>=0){selectedLink=li;selected=null;cell=at;message('已选中连接，右键或 Delete 删除');refresh();return}}selectedLink=-1;if(templateArmed&&editing&&(!t||page==='factory'&&t.Kind!=='equipment')){if(!ensureNoPending())return;cell=at;placeTemplate();return}pick(at.x,at.z);return}if(d.base&&d.moved){setDirty();message('底图位置已调整，保存草稿后生效')}else if(d.tile&&d.candidate){if(!ensureNoPending()){draw();return}if(d.valid){const c=d.candidate;if(c.X!==d.tile.X||c.Z!==d.tile.Z||c.W!==d.tile.W||c.D!==d.tile.D||(c.Rotation||0)!==(d.tile.Rotation||0)){remember();Object.assign(d.tile,{X:c.X,Z:c.Z,W:c.W,D:c.D,Rotation:c.Rotation||0});selected=d.tile;cell={x:c.X,z:c.Z};setDirty();refresh()}}else message(outOfWorkshop(d.candidate)?'超出车间范围，拖拽未应用，请拖回框内':'占地重叠，拖拽未应用',true)}draw()});canvas.addEventListener('pointercancel',()=>{drag=null;draw()});
 canvas.addEventListener('wheel',e=>{e.preventDefault();zoom(Math.exp(-e.deltaY*.001),e.clientX,e.clientY)},{passive:false});canvas.addEventListener('keydown',e=>{if(e.key==='Escape'&&(linkMode||selectedLink>=0)){setLinkMode(false);return}if((e.key==='Delete'||e.key==='Backspace')&&editing&&selectedLink>=0){e.preventDefault();deleteLink(selectedLink);return}if(!['ArrowUp','ArrowDown','ArrowLeft','ArrowRight','+','-'].includes(e.key))return;e.preventDefault();if(e.key==='+')zoom(1.25);else if(e.key==='-')zoom(.8);else{x+=(e.key==='ArrowRight'?2:e.key==='ArrowLeft'?-2:0);z+=(e.key==='ArrowDown'?2:e.key==='ArrowUp'?-2:0);constrain();draw()}});
 const ro=new ResizeObserver(draw);ro.observe(canvas);addEventListener('pagehide',()=>{ro.disconnect();cancelAnimationFrame(raf)},{once:true});
 return {draw,zoom,center(a,b){x=a;z=b;draw()},fit(){const ts=tiles(),wb=workshopBounds(),bm=page==='factory'?factory?.BaseMap:null;if(!ts.length&&!wb&&!bm){x=z=0;scale=48}else{let minX=wb?0:ts.length?Math.min(...ts.map(t=>t.X)):bm.X,maxX=wb?wb.w:ts.length?Math.max(...ts.map(t=>t.X+t.W)):bm.X+bm.W,minZ=wb?0:ts.length?Math.min(...ts.map(t=>t.Z)):bm.Z,maxZ=wb?wb.d:ts.length?Math.max(...ts.map(t=>t.Z+t.D)):bm.Z+bm.D;if(bm){minX=Math.min(minX,bm.X);maxX=Math.max(maxX,bm.X+bm.W);minZ=Math.min(minZ,bm.Z);maxZ=Math.max(maxZ,bm.Z+bm.D)}if(wb&&ts.length){minX=Math.min(minX,...ts.map(t=>t.X));maxX=Math.max(maxX,...ts.map(t=>t.X+t.W));minZ=Math.min(minZ,...ts.map(t=>t.Z));maxZ=Math.max(maxZ,...ts.map(t=>t.Z+t.D))}x=(minX+maxX)/2;z=(minZ+maxZ)/2;const r=canvas.getBoundingClientRect();scale=Math.max(8,Math.min(100,(r.width||800)/(maxX-minX+3),(r.height||600)/(maxZ-minZ+3)))}draw()}}
}
function updateDesignGeometry(dim){if(!selected)return;const design=$('objDesignFootprint'),geometry=$('objGeometry'),unit=page==='factory'?Number(factory.CellSize)||1:1;if(design)design.textContent='已应用设计占地（未实测）：'+(selected.W*unit).toFixed(2)+' × '+(selected.D*unit).toFixed(2)+' m';if(!geometry)return;if($('objModel')?.value!==(selected.Model||'')){geometry.textContent='原模型几何：新模型未应用，请应用后重新加载 3D。';return}const raw=dim||view3d?.dimensions?.(selected.ID);geometry.textContent=Array.isArray(raw)&&raw.length===3&&raw.every(Number.isFinite)?'原模型几何（宽×深×高，GLB包围盒）：'+raw.map(x=>x.toFixed(2)).join(' × ')+' m；非实物规格、未实测。':'原模型几何：暂无已加载GLB包围盒；可进入3D预览查看，不代表实际尺寸。'}
function showMap(){closeCanvasMenu();if(view3d){view3d.dispose();view3d=null}$('previewWrap').hidden=true;$('mapWrap').hidden=false;$('tabMap').classList.add('active');$('tab3D').classList.remove('active');grid?.draw();updateDesignGeometry()}
function show3D(){closeCanvasMenu();if(view3d)return;$('mapWrap').hidden=true;$('previewWrap').hidden=false;$('tabMap').classList.remove('active');$('tab3D').classList.add('active');try{view3d=StudioRenderer.createPreview($('scene'),{status:$('sceneStatus'),page,tiles:tiles(),connections:connectionOwner().Connections||[],unit:page==='factory'?factory.CellSize:1,groundColor:factory.GroundColor,groundTexture:factory.GroundTexture,baseMap:page==='factory'?factory.BaseMap||null:null,assets,headers,onGeometry:(id,dim)=>{if(selected?.ID===id)updateDesignGeometry(dim)},onContextLost:()=>message('三维资源异常，请返回2D布局再重新打开3D预览；草稿未改动。',true),onContextMenu:editing?(t,x,y)=>openCanvasMenu(t,x,y):null,onSelect(t,open){if(editing&&!ensureNoPending())return;if(open&&page==='factory'&&t.Kind!=='equipment'){location.href=workshopURL(factory.ID,t.ID,editing);return}selected=t;cell={x:t.X,z:t.Z};refresh()}});view3d.setStates?.(stateMap);}catch(e){view3d=null;showMap();fail(new Error('3D 渲染器不可用：'+e.message))}}

let releaseInfo={Head:{ActiveVersion:0,Generation:0},Releases:[]}, runtimeHead=null, runtimeRelease=null, runtimeClient=null, runtimeID=null, runtimeTimer=0,runtimeBusy=false,runtimeAbort=null,pointTimer=0,pointAbort=null,pointEpoch=0,pointTarget=null,pointEdit=null,releaseBusy=false;
async function loadReleaseInfo(){if(!editing||!factory)return;releaseInfo=await req('/api/studio/releases/'+factory.ID);renderReleaseInfo()}
function renderReleaseInfo(){
 const h=releaseInfo.Head||{ActiveVersion:0,Generation:0},rel=releaseInfo.Releases?.find(x=>x.Version===h.ActiveVersion);
 $('releaseBadge').textContent=h.ActiveVersion?'运行 V'+h.ActiveVersion:'未发布/已停用';$('releaseBadge').className='pill '+(h.ActiveVersion?'runtime':'draft');
 $('releaseMeta').textContent='草稿 R'+factory.Revision+(rel?' · 大屏使用发布 V'+rel.Version+'（草稿 R'+rel.DraftRevision+'）':' · 当前无可访问运行页');$('releaseHistory').replaceChildren();const visit=$('releaseVisitImpact');if(visit){visit.hidden=!releaseInfo.VisitEnabled;visit.textContent='当前访客参观已开放。发布新版本、切换历史版本或停用运行均会使当前参观审批失效；须重新审查并发布参观后才能恢复。'}
 for(const x of releaseInfo.Releases){const o=make('option','V'+x.Version+' · R'+x.DraftRevision+' · '+(x.Note||new Date(x.PublishedAt).toLocaleString()));o.value=x.Version;$('releaseHistory').append(o)}
 $('rollback').disabled=!releaseInfo.Releases.length||releaseBusy;$('stopRelease').disabled=!h.ActiveVersion||releaseBusy;$('publish').disabled=releaseBusy;$('publishFromVersions').disabled=releaseBusy;$('copyLink').disabled=!h.ActiveVersion;
}
async function releaseAction(action){
 if(!editing||releaseBusy||saveBusy)return;
 if(action==='publish'&&(dirty||pendingFields())){message('请先应用所有属性并保存草稿，发布只使用已保存的布局。',true);return}
 const h=releaseInfo.Head||{Generation:0};const Version=Number($('releaseHistory').value||0);
 const nextVersion=Math.max(0,...(releaseInfo.Releases||[]).map(x=>x.Version||0))+1;
 const actionLabel=action==='publish'?'发布草稿 R'+factory.Revision+' 为运行 V'+nextVersion+'，大屏将切换到新版本':action==='rollback'?'切换工厂全景到历史发布 V'+Version+'（草稿保持不变）':'停用当前工厂运行链接（历史与草稿均保留）';
 let confirmed=false;
 if(releaseInfo.VisitEnabled){confirmed=confirm(actionLabel+'？当前访客已开放，此操作将关闭访客入口；必须重新审批并发布参观才能恢复。确认继续？');if(!confirmed)return}
 else if(!confirm(actionLabel+'？'))return;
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
 const h=$('pointReadings');if(editing){drawPointConfig(readings,note);h.replaceChildren();h.hidden=true;return}h.hidden=false;h.replaceChildren();if(!readings?.length)h.append(make('p','没有配置点位。','tiny'));
 for(const x of readings||[]){const box=make('article',null,'reading');box.append(make('span',x.Name+' · '+(demo?x.Source:(x.Source==='unconnected'?'待接入':x.Source)),'tiny'),make('strong',x.Value==null?'—':String(x.Value)+' '+x.Unit,x.Value==null?'unconnected':''),make('span',x.Quality+(x.Alarm?' · 告警':'')+(note?' · '+note:'')+(x.At?' · '+new Date(x.At).toLocaleTimeString():''),'tiny'));h.append(box)}
}
function drawPointConfig(readings=[],note=''){const host=$('pointConfigList');host.replaceChildren();if(!editing)return;for(const p of currentPoints()){const row=make('div',null,'point-config-row point-compact-row'),r=readings.find(x=>(x.ID||x.PointID)===p.ID)||readings.find(x=>x.Name===p.Name),meta=make('div',null,'point-compact-info');meta.append(make('strong',p.Name+(p.Unit?' · '+p.Unit:'')),make('small',(p.Node?'部件 '+p.Node+' · ':'')+(p.LegacyPointID?'原点号 '+p.LegacyPointID+' · ':'')+(demo&&p.Source==='simulate'?'模拟':'未接入'),'tiny'));row.append(meta,make('span',r?.Value==null?'— · '+(r?.Quality||'未接入'):String(r.Value)+' '+(r.Unit||'')+' · '+(r.Quality||'模拟'),'point-compact-value'));const edit=make('button','编辑');edit.type='button';edit.onclick=()=>{if(!hasPendingPoint())pointFields(p);else message('请先应用或取消当前点位。',true)};const del=make('button','移除','danger');del.type='button';del.onclick=()=>{if(!ensureNoPending())return;if(!confirm('移除点位 '+p.Name+'？保存草稿后生效。'))return;remember();selected.Points=selected.Points.filter(x=>x.ID!==p.ID);$('pointForm').hidden=true;setDirty();refresh();startPointPoll(true)};row.append(edit,del);host.append(row)}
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

function renderDataTagUI(){
 let host=$('dataTagPanel');
 if(page!=='factory'||!selected||selected.Kind==='equipment'||!editing){host?.remove();return}
 if(!host){host=make('section',null,'data-tag-panel');host.id='dataTagPanel';$('pointPanel').append(host)}
 const tag=selected.DataTag||{Label:'',Unit:'',Formula:'avg',PointIDs:[]};
 const chosen=new Set(tag.PointIDs||[]);
 const pts=[];
 for(const p of selected.Points||[])pts.push({id:p.ID,label:selected.Name+' · '+p.Name+(p.Unit?' ('+p.Unit+')':'')});
 for(const d of selected.Devices||[])for(const p of d.Points||[])pts.push({id:p.ID,label:d.Name+' · '+p.Name+(p.Unit?' ('+p.Unit+')':'')});
 host.replaceChildren(make('h3','厂房数据标签（大屏上方）'),make('p','勾选点位，多个点按计算方式实时算一个数，挂在厂房上方。','tiny'));
 const labelIn=make('input');labelIn.placeholder='标签名，如 平均温度';labelIn.maxLength=40;labelIn.value=tag.Label||'';
 const unitIn=make('input');unitIn.placeholder='单位，如 ℃';unitIn.maxLength=16;unitIn.value=tag.Unit||'';
 const formula=make('select');for(const [v,n] of [['avg','平均'],['sum','求和'],['max','最大'],['min','最小'],['first','第一个']]){const o=make('option',n);o.value=v;formula.append(o)}formula.value=tag.Formula||'avg';
 const row=make('div',null,'field-grid');row.append(labelIn,unitIn,formula);host.append(row);
 const list=make('div',null,'data-tag-points');
 if(!pts.length)list.append(make('p','这个厂房和设备还没有点位，先在设备里加数据点位。','tiny'));
 for(const pt of pts.slice(0,200)){const lab=make('label',null,'check');const cb=make('input');cb.type='checkbox';cb.value=pt.id;cb.checked=chosen.has(pt.id);lab.append(cb,make('span',pt.label));list.append(lab)}
 host.append(list);
 const apply=make('button','应用数据标签','primary');apply.type='button';
 apply.onclick=()=>{if(!ensureNoPending())return;const ids=[...list.querySelectorAll('input:checked')].map(x=>x.value).slice(0,16);
  remember();
  if(!ids.length&&!labelIn.value.trim()){delete selected.DataTag;message('数据标签已清除，保存草稿后生效')}
  else{selected.DataTag={Label:labelIn.value.trim(),Unit:unitIn.value.trim(),Formula:formula.value,PointIDs:ids};message('数据标签已应用（'+ids.length+' 个点），保存并发布后大屏显示')}
  setDirty();refresh();startSummary()};
 const clear=make('button','清除标签');clear.type='button';
 clear.onclick=()=>{if(!ensureNoPending())return;remember();delete selected.DataTag;setDirty();refresh();startSummary();message('数据标签已清除，保存草稿后生效')};
 const actions=make('div',null,'ai-action-row');actions.append(apply,clear);host.append(actions);
}
function refreshPointPanel(){const panel=$('pointPanel');if(!selected){panel.hidden=true;startPointPoll();return}panel.hidden=false;$('newPoint').hidden=!editing;$('pointConfigList').hidden=!editing;$('pointHint').textContent=demo?'组态草稿 · 模拟读数仅预览；真实接口仅保存连接配置。':'真实数据暂未接入。可配置来源和标识；没有现场读数。';
 if(pointTarget!==selected.ID){pointEdit=null;$('pointForm').hidden=true}if(editing){const rs=demo?StudioRuntime.preview(selected.Points,Date.now(),selected):StudioRuntime.pending(selected).Readings;drawReadings(rs,'未发布')}renderDataTagUI();startPointPoll();
}
function installPointUI(){
 $('newPoint').onclick=()=>{if(editing&&selected&&ensureNoPending())pointFields()};$('ptSource').onchange=pointSource;$('cancelPoint').onclick=()=>{$('pointForm').hidden=true;pointEdit=null};
 $('pointForm').onsubmit=e=>{e.preventDefault();if(!editing||!selected||saveBusy)return;const old=currentPoints().find(p=>p.ID===pointEdit);const p={...(old||{}),ID:pointEdit||id(),Name:$('ptName').value.trim(),Unit:$('ptUnit').value.trim(),Source:$('ptSource').value,Address:$('ptAddress').value.trim(),Node:$('ptNode').value.trim()};for(const k of ['Min','Max','Base','PeriodSec','AlarmLow','AlarmHigh'])p[k]=Number($('pt'+k).value);p.AlarmEnabled=demo&&$('ptAlarmEnabled').checked;if(!demo){if(p.Source==='simulate'){message('仅演示模式允许该来源',true);return}for(const k of ['Min','Max','Base','PeriodSec','AlarmLow','AlarmHigh'])p[k]=0;}if(!p.Name){message('点位名称不能为空',true);return}if(p.Source==='simulate'&&(!(p.Min<p.Max)||p.Base<p.Min||p.Base>p.Max||p.PeriodSec<2||p.PeriodSec>3600||!['Min','Max','Base','PeriodSec'].every(k=>Number.isFinite(p[k])))){message('请检查模拟上下限、基准和周期',true);return}if(p.Source==='simulate'&&p.AlarmEnabled&&!(p.AlarmLow>=p.Min&&p.AlarmHigh<=p.Max&&p.AlarmLow<p.AlarmHigh)){message('告警高低限应在模拟范围内且低限小于高限',true);return}if(p.Source!=='simulate'&&!p.Address){message('请填写主题、路径或标识',true);return}const ps=currentPoints(),ix=ps.findIndex(x=>x.ID===p.ID);if(ix<0&&ps.length>=32){message('每个对象最多32个点位',true);return}remember();if(ix<0)ps.push(p);else ps[ix]=p;$('pointForm').hidden=true;pointEdit=null;setDirty();refresh();startPointPoll(true);message('点位配置已应用到草稿，请保存')};
 addEventListener('pagehide',()=>{pointEpoch++;clearTimeout(pointTimer);pointAbort?.abort()},{once:true})
}


// Bounded draft-only undo/redo. Publication and server revision are never undone here.
const undoStack=[],redoStack=[];const historyCap=20,historyChars=6*1024*1024;
function historyTrim(stack){while(stack.length>historyCap||stack.reduce((n,x)=>n+x.length,0)>historyChars)stack.shift()}
function remember(){if(!editing||!factory)return;undoStack.push(JSON.stringify(factory));historyTrim(undoStack);redoStack.length=0;historyUI()}
function historyUI(){if(!$('undoEdit'))return;$('undoEdit').disabled=!editing||!undoStack.length;$('redoEdit').disabled=!editing||!redoStack.length;$('duplicateObject').disabled=!editing||!selected}
function restoreHistory(from,to){
 if(!editing||!from.length||!ensureNoPending())return;
 const current=JSON.stringify(factory),rev=factory.Revision,wid=workshop?.ID,sid=selected?.ID;
 const raw=from.pop();to.push(current);historyTrim(to);factory=JSON.parse(raw);factory.Revision=rev;
 if(page==='workshop')workshop=factory.Workshops.find(w=>w.ID===wid);
 selected=tiles().find(x=>x.ID===sid)||null;cell=selected?{x:selected.X,z:selected.Z}:null;
 setDirty();initFlags();refresh();startPointPoll(true);historyUI();message('草稿已恢复，保存后生效；当前发布不变')
}
function cloneTile(t){
 const c=JSON.parse(JSON.stringify(t));c.ID=id();c.Points=(c.Points||[]).map(p=>({...p,ID:id()}));const old=c.Devices||[];c.Devices=old.map(cloneTile);const refs=new Map(old.map((d,i)=>[d.ID,c.Devices[i].ID]));c.Connections=(c.Connections||[]).filter(l=>refs.has(l.From)&&refs.has(l.To)).map(l=>({...l,From:refs.get(l.From),To:refs.get(l.To)}));return c
}
function duplicateObject(){
 if(!editing||!selected||!ensureNoPending())return;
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
const AREA_TEMPLATES=[
 ['生产车间','车间','builtin:factorybuilding',24,14,'#728888','workshop',false,'workshop'],
 ['供能车间','车间','builtin:energybuilding',18,10,'#8a7f6a','workshop',false,'energy'],
 ['仓库','建筑','builtin:warehousebuilding',20,12,'#7a8699','workshop',false,'warehouse'],
 ['冷库','建筑','builtin:coldstore',18,12,'#6f8fa3','workshop',false,'coldstore'],
 ['办公楼','建筑','builtin:factorybuilding',16,10,'#93a1ad','workshop',false,'office'],
 ['停车场','室外','',20,12,'#4c565e','workshop',true,'parking'],
 ['道路','室外','',24,4,'#3d444b','workshop',true,'road'],
 ['绿化','室外','',12,8,'#5d7d5a','workshop',true,'green'],
 ['栅栏','室外','',16,1,'#7d8a8f','workshop',false,'fence'],
 ['围墙','室外','',16,1,'#9a948a','workshop',false,'wall'],
 ['大门','室外','',8,2,'#6b7a85','workshop',false,'gate'],
 ['路灯','室外','',1,1,'#c9b458','equipment',false,'lamp'],
 ['树','室外','',2,2,'#4e7a4a','equipment',false,'tree'],
 ['水池','室外','',10,6,'#4a7d96','workshop',true,'pool'],
 ['烟囱','建筑','',3,3,'#8a7a72','equipment',false,'chimney'],
 ['储罐区','建筑','builtin:silo',16,10,'#7a8a92','workshop',false,'tankyard'],
 ['光伏板','能源','',20,10,'#2e5f8a','workshop',false,'solar'],
 ['光伏车棚','能源','',20,12,'#2e5f8a','workshop',false,'solarcarport'],
 ['风机','能源','',4,4,'#c8d2d6','equipment',false,'windturbine'],
 ['冷却塔','建筑','',8,8,'#9fb2b8','workshop',false,'coolingtower'],
 ['锅炉房','建筑','builtin:energybuilding',16,10,'#8a7a6a','workshop',false,'boilerhouse'],
 ['污水处理','环保','',24,14,'#5d8577','workshop',true,'wastewater'],
 ['变电站','能源','',16,10,'#7a8288','workshop',false,'substation'],
 ['消防水池','环保','',12,8,'#7d9db0','workshop',true,'firepool'],
 ['管廊','设施','',24,3,'#8a94a0','workshop',false,'piperack'],
 ['栈桥','设施','',20,3,'#7d8a94','workshop',false,'trestle'],
 ['料仓群','建筑','',18,10,'#a8b2b8','workshop',false,'silos'],
 ['充电桩','能源','',2,1,'#3f9e8f','equipment',false,'charger'],
 ['厂区车辆','车辆','builtin:car',5,2,'#84959b','equipment',false,'vehicle'],
 ['物流货车','车辆','builtin:truck',9,3,'#84959b','equipment',false,'vehicle'],
].map(([Name,Category,Model,WidthMeters,DepthMeters,Color,Kind,Flat,AreaKind])=>({ID:'area:'+Name,Name,Category,ModelName:'区域模板',WidthMeters,DepthMeters,Available:true,Area:true,Tile:{Kind,Model,Color,Flat,AreaKind,Points:[]}}));
async function loadTemplates(){
 if(!editing)return;if(page==='factory'){templates=AREA_TEMPLATES}else{const data=await req('/api/studio/templates');templates=data.templates||[]}
 const sel=$('templateCategory'),old=sel.value;sel.replaceChildren();const all=make('option','全部分类');all.value='';sel.append(all);
 for(const cat of [...new Set(templates.map(t=>t.Category))]){const o=make('option',cat);o.value=cat;sel.append(o)}sel.value=old;renderTemplates()
}
function renderTemplates(){
 const sel=$('templateSelect'),old=sel.value,cat=$('templateCategory').value,query=$('templateSearch').value.trim().toLowerCase();sel.replaceChildren();
 for(const t of templates.filter(t=>(!cat||t.Category===cat)&&(!query||[t.Name,t.ModelName,t.Tile.Model].some(x=>String(x||'').toLowerCase().includes(query))))){const o=make('option',t.Name+' · '+t.ModelName+(t.Available?'':' [资产缺失]'));o.value=t.ID;o.disabled=!t.Available;sel.append(o)}if([...sel.options].some(o=>o.value===old&&!o.disabled))sel.value=old;else if(sel.selectedIndex<0||sel.options[sel.selectedIndex]?.disabled){const i=[...sel.options].findIndex(o=>!o.disabled);sel.selectedIndex=i}
 renderTemplateCards();templateMeta()
}
function templateMeta(){const t=templates.find(t=>t.ID===$('templateSelect').value);for(const b of $('templateCards')?.querySelectorAll('[data-template-id]')||[])b.classList.toggle('selected',b.dataset.templateId===selValue());}
function placeTemplate(){
 if(!editing||!ensureNoPending())return;if(!cell){message('请先在地图中选择空白格子',true);return}
 const t=templates.find(x=>x.ID===$('templateSelect').value);if(!t?.Available){message('请选择资产齐全的模板',true);return}
 if(t.Area){const unit=factory.CellSize||1;const c={ID:id(),Kind:t.Tile.Kind,Name:t.Name,X:cell.x,Z:cell.z,W:Math.max(1,Math.ceil(t.WidthMeters/unit)),D:Math.max(1,Math.ceil(t.DepthMeters/unit)),Color:t.Tile.Color,Model:t.Tile.Model,Texture:'',Rotation:0,ModelScale:1,Flat:!!t.Tile.Flat,AreaKind:t.Tile.AreaKind||'',Devices:[],Points:[]};if(c.W>64||c.D>64){message('当前网格边长下区域占地超过64格，请调整网格',true);return}if(overlap(c)){message(isVehicle(c)?'车辆与建筑/其他车辆重叠，停到停车场或道路上':isDecor(c)?'与建筑重叠，可放在停车场/道路/绿化上':'区域占地与现有车间/区域重叠，请选择其他空格',true);return}const same=tiles().filter(u=>u.Name===c.Name||u.Name.startsWith(c.Name+' ')).length;if(same)c.Name=c.Name+' '+(same+1);remember();tiles().push(c);selected=c;cell={x:c.X,z:c.Z};disarmTemplate();setDirty();refresh();message(c.Name+' 已放置'+(isVehicle(c)&&tiles().some(u=>u!==c&&u.Flat&&c.X<u.X+u.W&&u.X<c.X+c.W&&c.Z<u.Z+u.D&&u.Z<c.Z+c.D)?'（在平面区域上）':'')+'，保存草稿后生效');return}
 const ws=page==='factory'?tiles().find(u=>u.Kind!=='equipment'&&cell.x>=u.X&&cell.x<u.X+u.W&&cell.z>=u.Z&&cell.z<u.Z+u.D):null;
 if(ws){const c=cloneTile(t.Tile);c.Kind='equipment';c.Name=t.Name;c.Devices=[];c.W=Math.max(1,Math.ceil(t.WidthMeters));c.D=Math.max(1,Math.ceil(t.DepthMeters));
  const unit=factory.CellSize||1,maxX=Math.max(0,Math.floor(ws.W*unit-c.W)),maxZ=Math.max(0,Math.floor(ws.D*unit-c.D));
  let px=Math.min(maxX,Math.max(0,Math.round((cell.x-ws.X)*unit-c.W/2))),pz=Math.min(maxZ,Math.max(0,Math.round((cell.z-ws.Z)*unit-c.D/2)));
  const hits=(x,z)=>(ws.Devices||[]).some(d=>x<d.X+d.W&&d.X<x+c.W&&z<d.Z+d.D&&d.Z<z+c.D);
  if(hits(px,pz)){let found=false;for(let z=0;z<=maxZ&&!found;z++)for(let x=0;x<=maxX;x++)if(!hits(x,z)){px=x;pz=z;found=true;break}if(!found){message('「'+ws.Name+'」里放不下了，换个车间或先挪开设备',true);return}}
  c.X=px;c.Z=pz;remember();ws.Devices=ws.Devices||[];ws.Devices.push(c);expandedWorkshops.add(ws.ID);selected=ws;cell={x:ws.X,z:ws.Z};disarmTemplate();setDirty();refresh();message(t.Name+' 已放进「'+ws.Name+'」，保存草稿后生效');return}
 const c=cloneTile(t.Tile),unit=page==='factory'?factory.CellSize:1;c.Kind='equipment';c.Name=t.Name;c.X=cell.x;c.Z=cell.z;c.W=Math.max(1,Math.ceil(t.WidthMeters/unit));c.D=Math.max(1,Math.ceil(t.DepthMeters/unit));c.Devices=[];
 if(c.W>64||c.D>64){message('当前网格边长下模板占地超过64格，请调整网格或先自定义尺寸',true);return}
 if(outOfWorkshop(c)){const b=workshopBounds();message('放不下：超出车间范围（'+b.w+'×'+b.d+' m），请点框内空格',true);grid?.draw();return}if(overlap(c)){message('模板占地与现有对象重叠，请选择其他空格',true);return}
 remember();tiles().push(c);selected=c;cell={x:c.X,z:c.Z};disarmTemplate();setDirty();refresh();message(t.Name+' 已放置，保存草稿后生效')
}
async function saveCustomTemplate(){
 if(!ensureNoPending())return;if(!editing||!selected||page==='factory'&&selected.Kind!=='equipment'){message('请选择一个设备，而不是车间',true);return}
 const unit=page==='factory'?factory.CellSize:1;const Name=$('customTplName').value.trim()||selected.Name,Category=$('customTplCategory').value.trim(),ModelName=$('customTplModel').value.trim();
 if(!Category){message('请输入模板分类',true);return}if(!selected.Model){message('请选择已有 GLB 模型后保存模板',true);return}
 const button=$('saveTemplate');button.disabled=true;try{await json('/api/studio/templates','POST',{Name,Category,ModelName,Description:demo?'从选中设计设备保存的可复用模板，点位仅模拟或未连接。':'从选中设计设备保存的可复用模板，点位待接入。',WidthMeters:selected.W*unit,DepthMeters:selected.D*unit,Tile:{...selected,Devices:[]}});await loadTemplates();message('自定义设备模板已保存，所有本实例工厂可复用')}catch(e){fail(e)}finally{button.disabled=false}
}
function installTemplates(){if(!editing)return;if(page==='factory'){const tab=$('leftTemplates');for(const n of tab.childNodes)if(n.nodeType===3)n.textContent=' 区域库';const hint=document.querySelector('.drag-hint');if(hint)hint.textContent='把车间/区域拖到画布上放下，布置全厂布局；设备进车间里添加。';$('templateSearch').placeholder='搜索车间或区域';const ta=document.querySelector('.template-actions');if(ta)ta.hidden=true}$('templateCategory').onchange=renderTemplates;$('templateSearch').oninput=renderTemplates;$('templateSelect').onchange=templateMeta;$('saveTemplate').onclick=saveCustomTemplate;loadTemplates().catch(fail)}


let stateMap=new Map(),summaryTimer=0,summaryAbort=null,summaryEpoch=0;
function stateName(v){return demo?(StudioRuntime.names[v]||'未组态'):'未接入'}
function stateColor(v){return StudioRuntime.colors[v]||'#637781'}
function applySummary(states,failed=false){
 const next=new Map(states.map(s=>[s.TileID,s]));const signature=m=>[...m].map(([k,v])=>k+':'+v.State+':'+v.AlarmCount).join('|');const changed=signature(stateMap)!==signature(next);stateMap=next;
 const counts={normal:0,alarm:0,stale:0,offline:0,unconnected:0,unconfigured:0};for(const s of states)counts[s.State]=(counts[s.State]||0)+1;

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
function setLibraryTab(tab){if(tab!=='templates')disarmTemplate();libraryTab=tab;const tpl=tab==='templates';$('scenePane').hidden=tpl;$('templatePanel').hidden=!tpl;$('leftScene').classList.toggle('active',!tpl);$('leftTemplates').classList.toggle('active',tpl);$('leftScene').setAttribute('aria-selected',String(!tpl));$('leftTemplates').setAttribute('aria-selected',String(tpl))}
function installEditorUI(){
 $('leftScene').onclick=()=>setLibraryTab('scene');$('leftTemplates').onclick=()=>setLibraryTab('templates');$('selectScope').onclick=()=>{if(!ensureNoPending())return;selected=null;cell=null;refresh()};setLibraryTab(editing?'templates':'scene');
 for(const b of document.querySelectorAll('[data-prop-tab]'))b.onclick=()=>setPropTab(b.dataset.propTab);
 $('toolMove').onclick=()=>message(selected?(isLinear(selected)?'线状区域：拖端点改长度，拖橙色圆柄改方向，拖中间移动':'拖动对象移动，拖右下角改大小'):'请先选择一个对象',!selected);for(const [id,field] of [['toolRotate','objRotation'],['toolScale','objModelScale']])$(id).onclick=()=>{if(!selected){message('请先选择一个对象',true);return}if(isLinear(selected)){message('线状区域：拖端点改长度，拖橙色圆柄改方向，拖中间移动');return}setPropTab('transform');const d=document.querySelector('[data-prop-panel="transform"] details');if(d)d.open=true;$(field).focus();$(field).select()};
 $('versions').onclick=async()=>{try{await loadReleaseInfo();$('releaseDialog').showModal()}catch(e){fail(e)}};$('closeRelease').onclick=()=>$('releaseDialog').close();$('publishFromVersions').onclick=()=>releaseAction('publish');
}
function areaThumb(kind,color){
 const c=/^#[0-9a-f]{6}$/i.test(color||'')?color:'#7d8a8f';
 const G='<rect width="320" height="176" fill="#232f36"/><polygon points="0,150 320,118 320,176 0,176" fill="#39464d"/>';
 const S={
 parking:'<polygon points="30,150 290,128 300,160 40,168" fill="#4c565e"/>'+[0,1,2,3,4].map(i=>`<line x1="${70+i*48}" y1="146" x2="${76+i*48}" y2="162" stroke="#d8dee2" stroke-width="3"/>`).join('')+'<rect x="128" y="118" width="64" height="20" rx="7" fill="#84959b"/><rect x="142" y="106" width="36" height="16" rx="6" fill="#aebfc6"/>',
 road:'<polygon points="0,138 320,112 320,150 0,168" fill="#3d444b"/>'+[0,1,2,3,4].map(i=>`<line x1="${18+i*64}" y1="${148-i*4}" x2="${50+i*64}" y2="${144-i*4}" stroke="#e8d98a" stroke-width="5"/>`).join(''),
 green:'<polygon points="20,150 300,126 308,162 30,168" fill="#4e7a4a"/>'+[[80,118],[150,104],[225,116]].map(([x,y])=>`<rect x="${x-3}" y="${y+18}" width="6" height="24" fill="#6b5540"/><circle cx="${x}" cy="${y}" r="24" fill="#5d8a55"/><circle cx="${x+16}" cy="${y-12}" r="16" fill="#6f9a63"/>`).join(''),
 fence:[0,1,2,3,4,5,6].map(i=>`<rect x="${34+i*42}" y="66" width="7" height="84" fill="#8b979d"/>`).join('')+'<rect x="28" y="84" width="268" height="7" fill="#aeb9be"/><rect x="28" y="122" width="268" height="7" fill="#aeb9be"/>',
 wall:'<rect x="28" y="72" width="264" height="80" fill="#9a948a"/>'+[0,1,2].map(i=>`<line x1="28" y1="${92+i*20}" x2="292" y2="${92+i*20}" stroke="#7d776c" stroke-width="3"/>`).join('')+[0,1,2,3,4,5].map(i=>`<line x1="${72+i*44}" y1="72" x2="${72+i*44}" y2="152" stroke="#7d776c" stroke-width="3"/>`).join('')+'<rect x="22" y="62" width="276" height="12" fill="#b5afa4"/>',
 gate:'<rect x="52" y="58" width="26" height="96" fill="#7d8a91"/><rect x="242" y="58" width="26" height="96" fill="#7d8a91"/><rect x="44" y="44" width="232" height="20" fill="#5d6d75"/><rect x="82" y="112" width="156" height="34" fill="#93a3ab"/>'+[0,1,2,3,4].map(i=>`<line x1="${104+i*30}" y1="112" x2="${104+i*30}" y2="146" stroke="#5d6d75" stroke-width="4"/>`).join(''),
 lamp:'<rect x="152" y="44" width="8" height="110" fill="#5d6d75"/><rect x="152" y="40" width="74" height="8" fill="#5d6d75"/><rect x="204" y="48" width="34" height="13" rx="4" fill="#e8d98a"/><circle cx="221" cy="78" r="20" fill="#e8d98a" opacity=".28"/>',
 tree:'<rect x="154" y="108" width="11" height="46" fill="#6b5540"/><circle cx="160" cy="82" r="44" fill="#4e7a4a"/><circle cx="192" cy="62" r="30" fill="#5d8a55"/><circle cx="126" cy="64" r="26" fill="#67945e"/>',
 pool:'<polygon points="36,118 284,100 300,150 52,162" fill="#9aa4a8"/><polygon points="52,120 272,106 284,144 66,154" fill="#4a7d96"/><path d="M80 128 q30 -10 60 0 t60 0 t60 0" stroke="#bfe0ee" stroke-width="4" fill="none"/>',
 firepool:'<polygon points="36,118 284,100 300,150 52,162" fill="#b05548"/><polygon points="52,120 272,106 284,144 66,154" fill="#4a7d96"/><rect x="248" y="76" width="12" height="34" fill="#c23b2e"/><circle cx="254" cy="72" r="9" fill="#e05a4a"/>',
 chimney:'<polygon points="138,154 150,36 174,36 186,154" fill="#9a8d84"/><rect x="148" y="28" width="28" height="16" fill="#b05548"/><circle cx="176" cy="20" r="10" fill="#c9d2d6" opacity=".8"/><circle cx="196" cy="12" r="13" fill="#c9d2d6" opacity=".55"/>',
 solar:[0,1].map(r=>[0,1,2].map(i=>`<g transform="translate(${44+i*82},${86+r*42}) skewX(-18)"><rect width="72" height="34" fill="#2e5f8a" stroke="#9fc6e8" stroke-width="2"/><line x1="24" y1="0" x2="24" y2="34" stroke="#9fc6e8"/><line x1="48" y1="0" x2="48" y2="34" stroke="#9fc6e8"/><line x1="0" y1="17" x2="72" y2="17" stroke="#9fc6e8"/></g>`).join('')).join(''),
 solarcarport:'<g transform="translate(36,52) skewX(-16)"><rect width="252" height="46" fill="#2e5f8a" stroke="#9fc6e8" stroke-width="2"/>'+[1,2,3,4,5].map(i=>`<line x1="${i*42}" y1="0" x2="${i*42}" y2="46" stroke="#9fc6e8"/>`).join('')+'</g><rect x="66" y="98" width="8" height="56" fill="#7d8a91"/><rect x="246" y="98" width="8" height="56" fill="#7d8a91"/><rect x="112" y="126" width="84" height="24" rx="8" fill="#84959b"/><rect x="130" y="112" width="46" height="18" rx="6" fill="#aebfc6"/>',
 windturbine:'<polygon points="156,156 160,66 166,66 170,156" fill="#d5dde0"/><circle cx="163" cy="60" r="8" fill="#eef3f5"/>'+[0,120,240].map(a=>`<path d="M163 60 L${163+52*Math.sin(a*Math.PI/180)} ${60-52*Math.cos(a*Math.PI/180)} L${163+10*Math.sin((a+18)*Math.PI/180)} ${60-10*Math.cos((a+18)*Math.PI/180)} Z" fill="#eef3f5"/>`).join(''),
 coolingtower:'<path d="M104 156 L122 62 Q160 48 198 62 L216 156 Z" fill="#b9c6cb"/><ellipse cx="160" cy="60" rx="39" ry="10" fill="#7d929b"/><ellipse cx="160" cy="60" rx="24" ry="6" fill="#5d737d"/>'+[0,1,2].map(i=>`<path d="M${112+i*6} ${118-i*22} Q160 ${106-i*22} ${208-i*6} ${118-i*22}" stroke="#93a8b0" stroke-width="4" fill="none"/>`).join('')+'<circle cx="196" cy="34" r="11" fill="#dfe8eb" opacity=".8"/><circle cx="220" cy="24" r="14" fill="#dfe8eb" opacity=".5"/>',
 wastewater:'<polygon points="24,124 296,106 306,156 34,164" fill="#8a9a92"/><circle cx="104" cy="132" r="30" fill="#5d8577" stroke="#c9d6cf" stroke-width="5"/><circle cx="104" cy="132" r="7" fill="#c9d6cf"/><line x1="104" y1="132" x2="130" y2="116" stroke="#e6eeea" stroke-width="5"/><circle cx="196" cy="126" r="24" fill="#5d8577" stroke="#c9d6cf" stroke-width="5"/><rect x="238" y="112" width="44" height="34" fill="#6f9a8a" stroke="#c9d6cf" stroke-width="4"/>',
 substation:'<polygon points="28,146 292,128 300,160 36,166" fill="#6d767c"/>'+[70,160].map(x=>`<rect x="${x}" y="104" width="52" height="44" fill="#5d6d75"/>`+[0,1,2,3].map(i=>`<line x1="${x+8+i*12}" y1="104" x2="${x+8+i*12}" y2="148" stroke="#46545c" stroke-width="4"/>`).join('')+[0,1,2].map(i=>`<rect x="${x+8+i*16}" y="82" width="6" height="22" fill="#c9d2d6"/><circle cx="${x+11+i*16}" cy="80" r="5" fill="#e8d98a"/>`).join('')).join('')+'<rect x="238" y="66" width="7" height="82" fill="#8b979d"/><rect x="282" y="66" width="7" height="82" fill="#8b979d"/><rect x="232" y="60" width="64" height="7" fill="#8b979d"/>',
 piperack:[0,1,2,3].map(i=>`<rect x="${44+i*72}" y="92" width="8" height="62" fill="#7d8a91"/><rect x="${44+i*72}" y="92" width="34" height="7" fill="#7d8a91"/>`).join('')+[0,1,2].map(i=>`<rect x="30" y="${66+i*13}" width="262" height="9" rx="4" fill="${['#b8c4ca','#8fb6c4','#c4a488'][i]}"/>`).join(''),
 trestle:'<rect x="24" y="84" width="272" height="12" fill="#7d8a94"/><rect x="24" y="66" width="272" height="5" fill="#aeb9be"/>'+[0,1,2,3,4,5,6].map(i=>`<rect x="${36+i*42}" y="66" width="5" height="18" fill="#aeb9be"/>`).join('')+[0,1,2].map(i=>`<polygon points="${62+i*88},154 ${82+i*88},96 ${102+i*88},154" fill="none" stroke="#5d6d75" stroke-width="8"/>`).join(''),
 silos:[0,1,2].map(i=>`<rect x="${62+i*72}" y="62" width="56" height="92" fill="#b4bfc5"/><polygon points="${62+i*72},62 ${90+i*72},38 ${118+i*72},62" fill="#8a979e"/><rect x="${62+i*72}" y="92" width="56" height="6" fill="#93a3ab"/><rect x="${62+i*72}" y="122" width="56" height="6" fill="#93a3ab"/>`).join(''),
 charger:'<rect x="138" y="58" width="44" height="96" rx="8" fill="#3f9e8f"/><rect x="148" y="72" width="24" height="30" rx="3" fill="#dff5ef"/><circle cx="160" cy="120" r="8" fill="#dff5ef"/><path d="M182 92 q34 10 26 44" stroke="#2c3a40" stroke-width="7" fill="none"/><rect x="198" y="130" width="16" height="22" rx="4" fill="#2c3a40"/>',
 };
 const d=make('div',null,'asset-thumb');
 d.innerHTML='<svg viewBox="0 0 320 176" width="100%" height="100%" preserveAspectRatio="xMidYMid slice" aria-hidden="true">'+G+(S[kind]||`<rect x="70" y="70" width="180" height="70" fill="${c}"/>`)+'</svg>';
 return d;
}
function renderTemplateCards(){
 const sel=$('templateSelect'),host=$('templateCards');if(!host)return;host.replaceChildren();for(const o of sel.options){const t=templates.find(x=>x.ID===o.value);if(!t)continue;const b=make('button',null,'editor-template-card'+(t.ID===sel.value?' selected':''));b.type='button';b.dataset.templateId=t.ID;b.disabled=!t.Available;b.draggable=!!t.Available;b.title=t.Available?'拖到画布上放下':'资产缺失';const thumb=t.Area&&!t.Tile.Model?areaThumb(t.Tile.AreaKind,t.Tile.Color):StudioUI.imageFor(t.Tile.Model,t.Name);b.append(thumb,make('strong',t.Name),make('small',t.WidthMeters+'×'+t.DepthMeters+'m'+(t.Area?'':' · '+(t.Tile.Points||[]).length+'点'),'tiny'));b.onclick=()=>{if(!ensureNoPending())return;sel.value=t.ID;templateMeta();templateArmed=true;updatePlaceHint();if(view3d)showMap();$('firstObjectGuide')?.remove();message('已选择 '+t.Name+'，点画布放下，或直接拖过去。')};b.addEventListener('dragstart',e=>{sel.value=t.ID;templateMeta();e.dataTransfer.setData('application/x-studio-template',t.ID);e.dataTransfer.effectAllowed='copy'});host.append(b)}
 if(!host.children.length)host.append(make('p',page==='factory'?'未匹配区域模板。':'未匹配设备模板。','empty-state'))
}

const selValue=()=>$('templateSelect').value;
initEditor();
})();
