(()=>{'use strict';
const {$,make,headers}=StudioUI;
let cfg=null,configDirty=false,plan=null,planID='',job=null,busy=false,active=false,pollTimer=0,view=null,previewEpoch=0,previewOK=false,previewObserver=null,libraryLoad=null,onImported=()=>{};
const API='/api/studio/ai/';
const labelState=(el,t,bad=false)=>{el.textContent=t;el.classList.toggle('ai-status-error',bad)};
const badge=(el,text,type='neutral')=>{el.textContent=text;el.className='pill '+type};
const safeSession=(key,value)=>{try{if(value)sessionStorage.setItem('studioAi'+key,value);else sessionStorage.removeItem('studioAi'+key)}catch{}};
const readSession=key=>{try{return sessionStorage.getItem('studioAi'+key)||''}catch{return ''}};
// Public demo convenience only. Store exactly two explicitly approved non-secret fields;
// do not copy credentials, test state, plans, session IDs or whole server responses.
const REMEMBER_KEY='studioAiPublicInterfaceV1';
function rememberable(baseURL,model,key=''){
 if(typeof baseURL!=='string'||typeof model!=='string'||baseURL.length>512||model.length>180||/[\u0000-\u001f\u007f]/.test(baseURL+model)||/[?#\\]/.test(baseURL))return false;
 let u;try{u=new URL(baseURL)}catch{return false}
 if(u.protocol!=='https:'||!u.hostname||u.username||u.password||u.search||u.hash||/^https:\/\/[^/?#]*@/i.test(baseURL))return false;
 if(key&&(baseURL.includes(key)||model.includes(key)))return false;
 // A pasted token-looking path/model is not safe to remember. This affects the
 // browser convenience only, not the existing server/provider validation.
 return !/(?:\bsk-[a-z0-9_-]{12,}|(?:api[_-]?key|access[_-]?token|password|secret|bearer)[=:/][^/\s]+)/i.test(baseURL+':'+model);
}
function readRemembered(){try{const raw=localStorage.getItem(REMEMBER_KEY);if(!raw)return null;let v=null;try{if(raw.length<=2048)v=JSON.parse(raw)}catch{}if(v?.v===1&&Object.keys(v).sort().join(',')==='baseURL,model,v'&&rememberable(v.baseURL,v.model))return {baseURL:v.baseURL,model:v.model};localStorage.removeItem(REMEMBER_KEY)}catch{}return null}
function forgetRemembered(){try{localStorage.removeItem(REMEMBER_KEY);return true}catch{return false}}
function refreshRememberControls(cloud){
 $('aiRememberControls').hidden=!cloud;if(!cloud)return null;
 const remembered=readRemembered();$('aiRememberOptIn').checked=!!remembered;$('aiForgetRemembered').disabled=!remembered;
 labelState($('aiRememberStatus'),remembered?'此浏览器已记住接口和模型；不含 API Key。':'仅保存公开接口地址和模型 ID，请勿在这些字段夹带凭据。');return remembered;
}
function rememberAfterSave(d,approved,key){
 if(!d.sessionScoped||!d.layoutOnly)return '';
 if(!approved){const ok=forgetRemembered();refreshRememberControls(true);return ok?'':'；此浏览器记录无法清除，请检查浏览器存储权限'}
 if(!rememberable(d.baseURL||'',d.model||'',key)){refreshRememberControls(true);labelState($('aiRememberStatus'),'当前地址或模型不适合存入浏览器；只保存了当前服务端会话设置，原浏览器记录不变。',true);return '；未将接口/模型写入浏览器'}
 try{localStorage.setItem(REMEMBER_KEY,JSON.stringify({v:1,baseURL:d.baseURL,model:d.model||''}));refreshRememberControls(true);return '；此浏览器已记住接口和模型（无密钥）'}catch{refreshRememberControls(true);labelState($('aiRememberStatus'),'浏览器存储不可用，服务端设置仍已保存。',true);return '；浏览器未能记住接口和模型'}
}

async function api(path,method='GET',data,timeout=20000){
 const ctl=new AbortController(),timer=setTimeout(()=>ctl.abort(),timeout);
 try{const options={method,headers:{...headers()},cache:'no-store',signal:ctl.signal};if(data!==undefined){options.headers['Content-Type']='application/json';options.body=JSON.stringify(data)}
 const r=await fetch(API+path,options),d=await r.json().catch(()=>({}));if(!r.ok){const e=new Error(d.error||'请求失败（HTTP '+r.status+'）');e.status=r.status;throw e}return d
 }catch(e){if(e.name==='AbortError')throw Error('请求超时。请稍后重试或查看当前任务状态。');throw e}finally{clearTimeout(timer)}
}
function isRunning(){return job&&['queued','running','cancelling'].includes(job.state)}
function progress(){
 const steps=[['aiStepConfig',!!cfg?.providerTested&&!configDirty],['aiStepPlan',!!plan],['aiStepBuild',job?.state==='ready'||job?.state==='imported'],['aiStepImport',job?.state==='imported']];let first=true;
 for(const [id,done] of steps){const e=$(id);e.classList.toggle('done',done);e.classList.toggle('active',!done&&first);if(!done)first=false}
}
function controls(){
 const tested=!!cfg?.providerTested&&!configDirty,allowed=!!cfg,canBuild=allowed&&!!planID&&cfg.workerAvailable&&cfg.blenderAvailable&&!isRunning();
 for(const id of ['aiSaveConfig','aiListModels','aiTestModel','aiBaseURL','aiAPIKey','aiModel','aiClearKey','aiModelList'])$(id).disabled=busy||!allowed||isRunning();
 $('aiPlanNew').disabled=busy||!tested||isRunning()||!!cfg?.layoutOnly;$('aiPlanRevise').disabled=busy||!tested||!planID||isRunning()||!!cfg?.layoutOnly;
 $('aiBuild').disabled=busy||!canBuild;$('aiCancelJob').disabled=busy||!isRunning();$('aiFit').disabled=!view;
 $('aiRememberOptIn').disabled=busy||!allowed||isRunning();$('aiForgetRemembered').disabled=busy||!allowed||!cfg?.sessionScoped||!cfg?.layoutOnly||!readRemembered();$('aiImport').disabled=busy||job?.state!=='ready'||!previewOK;$('aiAssetName').disabled=job?.state!=='ready';progress()
}
function applyCfg(d,fill=true){
 cfg=d;configDirty=false;const cloud=!!d.layoutOnly;const grid=document.querySelector('.ai-generation-grid'),steps=document.querySelector('.ai-steps');if(grid)grid.hidden=cloud;if(steps)steps.hidden=cloud;const head=document.querySelector('#sectionAI .page-heading p');if(cloud){const title=document.querySelector('#sectionAI h1');if(title)title.textContent='AI 服务配置';if(head)head.textContent='公网教学仅支持当前登录会话的 AI 服务配置、连通测试和编辑器内模板场景布局；本地 Blender MCP 才能生成GLB。';let n=$('aiSessionNotice');if(!n){n=make('p','当前登录会话独立保存API Key，其他试用者即使同账号也无法读取或使用；退出、会话到期或重启即清除。可主动选择在此浏览器记住接口与模型，但不会记住 Key。场景为公共共享演示，发送前请核对最小几何与提示，禁止输入真实资料，建议使用独立限额的试用Key而非生产凭据。','notice');n.id='aiSessionNotice';document.querySelector('.ai-config-card').prepend(n)}n.hidden=false}let remembered=refreshRememberControls(cloud&&!!d.sessionScoped);if(fill){$('aiBaseURL').value=d.baseURL||'';$('aiModel').value=d.model||'';if(remembered&&!d.baseURL&&!d.model&&!d.keyConfigured){$('aiBaseURL').value=remembered.baseURL;$('aiModel').value=remembered.model;configDirty=true;labelState($('aiRememberStatus'),'已从此浏览器预填接口与模型；请重新填写 API Key、保存并实际测试。')}}$('aiAPIKey').value='';$('aiClearKey').checked=false;
 const local=d.persistence==='local-encrypted';
 labelState($('aiKeyState'),d.persistenceError?d.persistenceError+' 请先排查本机存储；仅在确认丢弃无法恢复的旧记录后，勾选清除服务端密钥并使用合法地址保存。':d.keyConfigured?(local?'密钥已在本机服务端加密保存；留空保留，勾选可清除（不回显）':d.sessionScoped?'本次登录会话已配置密钥（不回显，不与他人共享）':'密钥已保存在服务端内存（不回显）'):'未配置密钥；请填写自己的兼容服务凭据',!!d.persistenceError);
 $('aiPersistenceNote').textContent=(local?'正式本地实例：配置和密钥在服务端加密保存，重启可恢复；模型仍需重新测试。':d.sessionScoped?'公共演示：密钥仅在当前登录会话内，退出、到期或服务重启即清除；可主动在此浏览器记住接口和模型。':'演示模式：配置与密钥仅在服务端进程内，重启重新配置。')+' 密钥不回显、不写浏览器存储。默认仅接受 HTTPS 公网域名；管理员批准的本地与工厂内部服务须通过部署白名单启用。';

 badge($('aiTestBadge'),d.providerTested?'模型测试已通过':'未测试',d.providerTested?'runtime':'neutral');
 badge($('aiWorkerBadge'),d.layoutOnly?'云端模板组态 · Blender仅本地':d.workerAvailable&&d.blenderAvailable?'Blender / MCP 就绪':!d.blenderAvailable?'Blender 未找到':'MCP worker 未找到',d.workerAvailable&&d.blenderAvailable?'runtime':'draft');controls()
}
function accessFailure(e){cfg=null;$('aiAccessError').hidden=false;$('aiWorkspace').hidden=true;$('aiAccessError').textContent='AI 建模仅维护账号或恢复口令管理员可用。请先配置 TWIN_ADMIN_TOKEN（本机可用 start-platform.ps1 -AI），然后登录维护账号或输入恢复口令。'+(e?.status===403?'':' '+(e?.message||''));controls()}
async function refreshCfg(){cfg=null;controls();try{const d=await api('config');$('aiAccessError').hidden=true;$('aiWorkspace').hidden=false;applyCfg(d);return true}catch(e){accessFailure(e);return false}}
async function saveCfg(){
 const model=$('aiModel').value.trim(),baseURL=$('aiBaseURL').value.trim(),apiKey=$('aiAPIKey').value,clearKey=$('aiClearKey').checked,approved=$('aiRememberOptIn').checked;
 if(!baseURL)throw Error('请填写 Base URL');try{const d=await api('config','POST',{baseURL,model,apiKey,clearKey});applyCfg(d);const rememberedMessage=rememberAfterSave(d,approved,apiKey.trim());return {...d,rememberedMessage}}finally{$('aiAPIKey').value=''}
}
async function perform(fn,status){if(busy)return;busy=true;controls();try{await fn()}catch(e){labelState(status,e.message,true)}finally{busy=false;controls()}}
function showModelList(list){
 const sel=$('aiModelList'),dl=$('aiModelsData');sel.replaceChildren();dl.replaceChildren();let o=make('option','从目录选择以填充上方模型 ID');o.value='';sel.append(o);
 for(const id of list||[]){const a=make('option',id);a.value=id;sel.append(a);const v=make('option');v.value=id;dl.append(v)}sel.hidden=!(list||[]).length;sel.value=''
}
function renderPlan(d){
 plan=d.plan;planID=d.planID;safeSession('PlanID',planID);$('aiPlanDetails').hidden=false;$('aiPlanName').textContent=plan.name||'未命名方案';$('aiPlanDescription').textContent=plan.description||'参数化设计方案';
 const bounds=d.bounds||[0,0,0];plan.bounds=bounds;$('aiPlanBounds').textContent=bounds.map(x=>Number(x).toFixed(2)).join(' × ');$('aiPartCount').textContent=(plan.components||[]).length;
 const list=$('aiParts');list.replaceChildren();const shapeNames={box:'长方体',cylinder:'圆柱',cone:'圆锥',sphere:'球体'};
 for(const c of plan.components||[]){const part=make('div',null,'ai-part'),sw=make('i');if(/^#[0-9a-f]{6}$/i.test(c.color))sw.style.background=c.color;part.append(sw,make('span',c.name+' · '+(shapeNames[c.shape]||c.shape)),make('small',(c.size||[]).join('×')+' m'));list.append(part)}
 const copyPlan={...plan};delete copyPlan.bounds;$('aiPlanJSON').textContent=JSON.stringify(copyPlan,null,2);badge($('aiPlanBadge'),'方案已验证','runtime');
 if(!isRunning()&&job?.state!=='imported')clearPreview();labelState($('aiPlanStatus'),'结构化方案已通过校验。请核对米制尺寸、模型部件与材质，再确认生成。');controls()
}
function clearPreview(){previewEpoch++;previewOK=false;previewObserver?.disconnect();previewObserver=null;view?.dispose();view=null;$('aiPreview').replaceChildren();const e=make('div',null,'empty-state');e.append(make('strong','等待模型生成'),make('span','验证方案后，通过本地 MCP worker 生成 GLB。','tiny'));$('aiPreview').append(e);$('aiFit').disabled=true}
function loadScript(src){return new Promise((resolve,reject)=>{const script=document.createElement('script');script.src=src;script.onload=resolve;script.onerror=()=>reject(Error('本地三维组件加载失败'));document.head.append(script)})}
async function libs(){if(!libraryLoad)libraryLoad=(async()=>{if(!window.THREE)await loadScript('/js/vendor/three.bundle.js');if(!window.StudioRenderer)await loadScript('/js/studio-renderer.js')})().catch(e=>{libraryLoad=null;throw e});return libraryLoad}
async function preview(d){
 if(!active||!d.previewURL||d.state!=='ready')return;
 const epoch=++previewEpoch;try{const url=new URL(d.previewURL,location.origin);if(url.origin!==location.origin||!url.pathname.startsWith(API+'jobs/')||!url.pathname.endsWith('/preview'))throw Error('预览地址无效');
 await libs();if(epoch!==previewEpoch||!active)return;previewOK=false;previewObserver?.disconnect();view?.dispose();view=null;const bounds=d.bounds||plan?.bounds||[3,3,3],w=Math.min(100,Math.max(.1,Number(bounds[0])||3)),z=Math.min(100,Math.max(.1,Number(bounds[1])||3));
 previewObserver=new MutationObserver(()=>{const t=$('aiPreviewStatus').textContent;previewOK=t.includes('1 个 GLB')&&!t.includes('使用占位');controls()});previewObserver.observe($('aiPreviewStatus'),{childList:true,subtree:true,characterData:true});view=StudioRenderer.createPreview($('aiPreview'),{status:$('aiPreviewStatus'),page:'workshop',unit:1,tiles:[{ID:'ai-preview',Name:plan?.name||'生成模型',Kind:'equipment',X:0,Z:0,W:w/.92,D:z/.92,Color:'#82959b',Model:'ai-glb',Rotation:0,ModelScale:1}],assets:[{ID:'ai-glb',Name:'临时生成模型',Kind:'model',Size:d.bytes||1,URL:url.pathname}],groundColor:'#536970',groundTexture:'',headers,appearance:'asset',onSelect:()=>{}});controls()
 }catch(e){view?.dispose();view=null;$('aiPreview').replaceChildren(make('div',e.message,'empty-state error'));labelState($('aiPreviewStatus'),'模型预览失败，暂不要确认入库。',true)}
}
function renderJob(d){
 const prevId=job?.id,prevState=job?.state;job=d;safeSession('JobID',d.id);const map={queued:'等待生成',running:'Blender 处理中',cancelling:'正在取消',ready:'可预览',failed:'生成失败',cancelled:'已取消',imported:'已入库'},state=map[d.state]||d.state;
 badge($('aiJobBadge'),state,d.state==='ready'||d.state==='imported'?'runtime':d.state==='failed'?'bad':isRunning()?'draft':'neutral');
 labelState($('aiJobStatus'),(d.message||state)+(d.state==='ready'?' · '+Math.ceil((d.bytes||0)/1024)+' KiB · '+(d.triangles||0)+' 三角面':''),d.state==='failed');
 if(d.state==='ready'){if(prevId!==d.id||prevState!=='ready'||!view){$('aiAssetName').value=$('aiAssetName').value||((plan?.name||'AI 生成模型').slice(0,100)+'.glb');preview(d)}labelState($('aiImportStatus'),'请检查实际三维模型。确认入库后才能用于工厂组态，发布流程不变。')}
 if(d.state==='imported'){clearPreview();labelState($('aiImportStatus'),'已入库：'+(d.asset?.Name||d.asset?.name||'模型资产')+'。请到模型资产库选择。');onImported()}
 if(d.state==='failed'||d.state==='cancelled'){clearPreview();labelState($('aiImportStatus'),'未入库；可重新生成或修改方案。')}
 controls()
}
function poll(){clearTimeout(pollTimer);if(!active||!job?.id||!isRunning())return;pollTimer=setTimeout(async()=>{try{renderJob(await api('jobs/'+encodeURIComponent(job.id)));poll()}catch(e){labelState($('aiJobStatus'),'任务状态暂不可读 · '+e.message,true);if(e.status===404){safeSession('JobID','');job=null;controls()}else poll()}},1100)}
async function restore(){const pid=readSession('PlanID'),jid=readSession('JobID');if(pid&&!planID){try{renderPlan(await api('plans/'+encodeURIComponent(pid)))}catch{safeSession('PlanID','')}}if(jid&&!job){try{renderJob(await api('jobs/'+encodeURIComponent(jid)))}catch{safeSession('JobID','')}}if(job?.state==='ready')preview(job);poll()}
$('aiConfigForm').onsubmit=e=>{e.preventDefault();perform(async()=>{const d=await saveCfg();labelState($('aiConfigStatus'),(d.persistence==='local-encrypted'?'设置已在本机服务端加密保存，重启可恢复；不会自动调用模型。':'当前服务端会话设置已保存，重启需重新输入密钥。')+(d.providerTested?' 模型本次测试已通过。':' 模型尚未测试。')+d.rememberedMessage)},$('aiConfigStatus'))};
$('aiRememberOptIn').onchange=()=>{if(!$('aiRememberOptIn').checked){const ok=forgetRemembered();refreshRememberControls(!!cfg?.sessionScoped&&!!cfg?.layoutOnly);labelState($('aiRememberStatus'),ok?'已清除本机记录，当前服务端设置不变。':'无法清除此浏览器记录，请检查浏览器存储权限。',!ok)}else labelState($('aiRememberStatus'),'下次保存设置时记住接口与模型，不存 API Key。');controls()};
$('aiForgetRemembered').onclick=()=>{const ok=forgetRemembered();refreshRememberControls(!!cfg?.sessionScoped&&!!cfg?.layoutOnly);labelState($('aiRememberStatus'),ok?'已清除本机记录，当前服务端设置不变。':'无法清除此浏览器记录，请检查浏览器存储权限。',!ok);controls()};
for(const id of ['aiBaseURL','aiAPIKey','aiModel','aiClearKey'])$(id).addEventListener('input',()=>{configDirty=true;badge($('aiTestBadge'),'设置有修改','draft');controls()});
$('aiModelList').onchange=()=>{if($('aiModelList').value){$('aiModel').value=$('aiModelList').value;$('aiModelList').value='';configDirty=true;badge($('aiTestBadge'),'选择后请测试','draft');controls()}};
$('aiListModels').onclick=()=>perform(async()=>{await saveCfg();labelState($('aiConfigStatus'),'正在读取服务商模型列表…');const d=await api('models','POST',{},30000);showModelList(d.models);labelState($('aiConfigStatus'),'发现 '+(d.models||[]).length+' 个模型 ID；列表不代表生成兼容，仍需实际测试。')},$('aiConfigStatus'));
$('aiTestModel').onclick=()=>perform(async()=>{await saveCfg();if(!$('aiModel').value.trim())throw Error('请先填写模型 ID');labelState($('aiConfigStatus'),'正在发送小型测试请求…');await api('test','POST',{},45000);const d=await api('config');applyCfg(d);labelState($('aiConfigStatus'),'实际 chat/completions 请求成功。结构化建模能力仍需生成方案验证。')},$('aiConfigStatus'));
function planRequest(revise){perform(async()=>{const prompt=$('aiPrompt').value.trim();if(!prompt)throw Error(revise?'请填写修改要求':'请填写设备或建筑需求');labelState($('aiPlanStatus'),'正在生成并校验结构化方案…');const d=await api('plan','POST',{prompt,previousPlanID:revise?planID:''},75000);if(job?.state==='ready')await api('jobs/'+encodeURIComponent(job.id)+'/cancel','POST',{}).catch(()=>{});job=null;safeSession('JobID','');clearPreview();renderPlan(d);$('aiAssetName').value='';badge($('aiJobBadge'),'未开始');labelState($('aiJobStatus'),'新方案待确认生成');labelState($('aiImportStatus'),'当前方案尚未生成，不会覆盖已入库模型。')},$('aiPlanStatus'))}
$('aiPlanNew').onclick=()=>planRequest(false);$('aiPlanRevise').onclick=()=>planRequest(true);
$('aiBuild').onclick=()=>perform(async()=>{if(!planID)throw Error('请先生成有效方案');clearPreview();$('aiAssetName').value='';const d=await api('jobs','POST',{planID},20000);renderJob(d);poll()},$('aiJobStatus'));
$('aiCancelJob').onclick=()=>perform(async()=>{if(!job?.id)return;renderJob(await api('jobs/'+encodeURIComponent(job.id)+'/cancel','POST',{},20000));poll()},$('aiJobStatus'));
$('aiFit').onclick=()=>view?.fit();$('aiImport').onclick=()=>perform(async()=>{if(job?.state!=='ready')return;const name=$('aiAssetName').value.trim();if(!name)throw Error('请输入资产名称');const d=await api('jobs/'+encodeURIComponent(job.id)+'/import','POST',{name},30000);renderJob(d)},$('aiImportStatus'));
window.StudioAIUI={enter:async cb=>{active=true;onImported=cb||(()=>{});if(await refreshCfg()&&!cfg.layoutOnly){await restore()}},leave:()=>{active=false;clearTimeout(pollTimer);previewEpoch++;previewOK=false;previewObserver?.disconnect();previewObserver=null;view?.dispose();view=null;$('aiFit').disabled=true}};
addEventListener('pagehide',()=>window.StudioAIUI.leave(),{once:true});controls();
})();
