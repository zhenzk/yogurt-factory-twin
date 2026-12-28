(()=>{'use strict';
const {$,make,notify,request,json,editorURL,runtimeURL,copy}=StudioUI;
let cfg={},admin=false,mode='blank',guided=true,creating=false,epoch=0,fid='',keyFallback='',busy=false;
const keyName='studio-onboarding-pending-',idRE=/^[a-f0-9]{32}$/;
const modes=['blank','sample','dairy'],validID=id=>/^[a-zA-Z0-9_-]{1,64}$/.test(String(id));
const pending=m=>{try{const v=sessionStorage.getItem(keyName+m);return idRE.test(v||'')?v:''}catch{return keyFallback&&mode===m?keyFallback:''}};
function newKey(m){if(pending(m))return pending(m);const v=Array.from(crypto.getRandomValues(new Uint8Array(16)),n=>n.toString(16).padStart(2,'0')).join('');try{sessionStorage.setItem(keyName+m,v);if(sessionStorage.getItem(keyName+m)!==v)throw Error()}catch{throw Error('当前浏览器无法保存重试标识，请允许本标签页会话存储后创建，避免刷新后重复建厂。')}return v}
function clearKey(m){try{sessionStorage.removeItem(keyName+m)}catch{}keyFallback=''}
function showPending(){const m=modes.find(x=>pending(x));$('onboardPending').hidden=!admin||!m;$('onboardPendingText').textContent=m?'尚有未确认的'+(m==='dairy'?'乳品教学样板':m==='sample'?'示意样板':'真实空白项目')+'创建请求。可查询并继续，不会创建第二个。':''}
function setAdmin(v){admin=!!v;$('onboardingStart').hidden=!admin;showPending()}
const CHECKLIST=[
 '实际厂区平面图（CAD / PDF / 纸质测绘）、统一坐标原点与网格尺寸（米）。',
 '拟展示的车间名称、位置、长宽高和相邻关系；核对真实道路、出入口与安全区域。',
 '关键设备清单、用途、尺寸、当前位置和所属车间；首厂优先 3 个可讲解区域。',
 '获得授权的现场照片、讲解文案、公开名称；标明哪些内容可公开、哪些必须遮蔽。',
 'Blender 导出的 GLB（单位米、底部中心原点、内嵌 PNG/JPEG、合理三角面）；逐项记录来源、授权范围和来源日期。原模型几何仅是文件包络；通用模型必须标示示意。',
 '区分设计占地、GLB 原始几何与现场实测宽深高；没有测绘证据时写未核实，不按比例猜测。请现场人员核实位置、尺寸、比例及关键设备可见性。',
 '业务全景独立发布并验证查看口令；访客须不同管理员/业务查看口令、独立批准资产与文案、预览三站路线。',
 '厂方与 IT 批准后，在实际第二台设备验证内网链接、权限、现场 GPU、实体触屏、72 小时持续运行和备份恢复。'
];
const checklistText=()=>['数字孪生工厂｜首厂真实资料准备清单','说明：此为准备清单，不表示实际资料已提交、验收或获批。请勿向未授权渠道传输工厂敏感资料。',...CHECKLIST.map((s,i)=>'□ '+(i+1)+'. '+s)].join('\n');
async function copyText(s,msg){let ok=false;try{if(isSecureContext&&navigator.clipboard){await navigator.clipboard.writeText(s);ok=true}}catch{}if(!ok){const t=document.createElement('textarea');t.value=s;t.setAttribute('readonly','');t.style.cssText='position:fixed;left:0;top:0;width:1px;height:1px;opacity:0';(document.querySelector('dialog[open]')||document.body).append(t);t.focus();t.select();try{ok=document.execCommand('copy')}catch{}t.remove()}if(ok)notify(msg);else notify('复制失败，请使用下载清单或手动复制链接。',true)}
function downloadFile(text,type,name){const u=URL.createObjectURL(new Blob(['\uFEFF'+text],{type})),a=document.createElement('a');a.href=u;a.download=name;a.click();setTimeout(()=>URL.revokeObjectURL(u),1000)}
function downloadChecklist(){downloadFile(checklistText(),'text/plain;charset=utf-8','数字孪生工厂-首厂资料清单.txt')}
function assetEvidenceCSV(){const fields=['设备或车间名称（自行填写）','GLB或贴图文件名','来源与授权文件编号／URL','许可证及允许使用范围','来源日期','文件SHA256（独立校验）','GLB原始几何宽×深×高（米）','设计占地宽×深（米）','现场实测宽×深×高（米）','实测依据／核验人／日期','状态（未核实／已人工核对）'];return fields.map(x=>'"'+x.replaceAll('"','""')+'"').join(',')+'\r\n'+fields.map((x,i)=>i===10?'"未核实"':'""').join(',')+'\r\n'}
function downloadAssetEvidence(){downloadFile(assetEvidenceCSV(),'text/csv;charset=utf-8','数字孪生工厂-素材尺寸授权空白核对表.csv')}
function openForm(m,guide,resume=false){mode=m;guided=guide;const f=$('create');f.reset();$('newCell').value=10;$('newName').value=m==='dairy'?'乳品教学示意工厂':m==='sample'?'示意样板工厂':'';$('onboardCreateTitle').textContent=m==='dairy'?'创建乳品教学样板（非实际工厂）':m==='sample'?'创建示意样板（非实际工厂）':'新建空白真实工厂';$('onboardCreateHelp').textContent=m==='dairy'?'建立生产、公共工程、冷链仓储 3 个区域、16 台通用教学设备和三站未审批讲解。全部尺寸与位置均为示意，不代表实际工厂或工程/安全方案，不会自动发布。':m==='sample'?'建立生产、动力、仓储三个通用示意区域及三站未审批讲解。不会真实还原工厂，也不会自动发布。':'只需要一个工厂名称。底图可以稍后添加，车间和设备也由您自行布置。创建后不会自动发布。';$('onboardDescLabel').hidden=m!=='blank';$('onboardCreateSubmit').textContent=m==='dairy'?'确认创建乳品教学样板':m==='sample'?'确认创建示意样板':'创建，开始搭建';$('onboardCreatePending').hidden=!resume;$('onboardCreatePending').textContent=resume?'已保留原请求标识。未查到已完成项目，可重新填写并点击创建，使用同一请求重试。':'';if(!$('createDialog').open)$('createDialog').showModal();$('newName').focus()}
async function finish(m,d,guide){if(!validID(d?.Factory?.ID))throw Error('服务端返回的项目标识无效，请查询创建结果。');clearKey(m);showPending();if($('createDialog').open)$('createDialog').close();if(!guide){location.href=editorURL(d.Factory.ID);return}await cfg.refresh?.();cfg.created?.();open(d.Factory.ID,d.Progress)}
async function recover(m,guide=true){if(creating)return;const v=pending(m);if(!v){openForm(m,guide);return}creating=true;$('onboardRecover').disabled=true;try{const d=await request('/api/studio/onboarding/request/'+v);await finish(m,d,guide)}catch(e){if(e.status===404){if(m==='blank')openForm(m,guide,true);else{clearKey(m);showPending();notify('未发现已创建的旧样板。本版只提供一个系统示例工厂，不再创建额外样板。')}}else notify('尚无法确认创建结果：'+e.message+'。请稍后再次查询，不要重建。',true)}finally{creating=false;$('onboardRecover').disabled=false;showPending()}}
function create(m='blank',guide=true){if(!admin||creating||m!=='blank')return;const other=modes.find(x=>pending(x));if(other){recover(other,guide);return}openForm(m,guide)}
function makeDialog(){const dlg=document.createElement('dialog');dlg.id='onboardGuide';dlg.className='dialog onboard-guide';dlg.setAttribute('aria-labelledby','onboardGuideTitle');dlg.innerHTML=`
<header class="dialog-head"><div><span class="eyebrow">工厂搭建</span><h2 id="onboardGuideTitle">建厂引导</h2><p id="onboardGuideMeta" class="tiny">读取服务端实际进度…</p></div><button type="button" class="icon-button" id="onboardGuideClose" aria-label="退出引导">×</button></header>
<p id="onboardGuideSample" class="notice" hidden>示意样板，非实际工厂。布局、模型和讲解仅为示意，不计入真实工厂；未发布前任何运行链接均不可访问。</p>
<div id="onboardGuideStatus" role="status" aria-live="polite" class="onboard-guide-status">正在读取进度…</div>
<ol id="onboardTimeline" class="onboard-timeline" aria-label="建厂进度"></ol>
<div id="onboardNext" class="onboard-next" hidden><div><span class="eyebrow">接下来</span><h3 id="onboardNextTitle"></h3><p id="onboardNextDetail"></p></div><div class="onboard-next-actions"><a id="onboardMapLink" class="button" hidden>设置底图</a><a id="onboardNextLink" class="button primary">继续操作</a></div></div>
<div id="onboardSteps" class="onboard-steps"></div>
<section class="onboard-prep"><h3>实际工厂资料（按需准备）</h3><p class="tiny">本清单仅帮助准备资料，不代表资料已提交、获批或已验证。示意样板不会自动填入真实项目。</p><details><summary>查看 8 项准备资料</summary><ol id="onboardChecklistItems"></ol></details><div class="onboard-actions"><button type="button" id="onboardCopyChecklist">复制清单</button><button type="button" id="onboardDownloadChecklist">下载 TXT 清单</button></div></section>
<section class="onboard-asset-evidence"><div><h3>自有模型与尺寸（选填）</h3><p>可使用已授权的 GLB 和贴图；上传或预览不代表实物尺寸、版权和安全间距已核验。核对表仅用于离线准备。</p></div><div class="onboard-actions"><button type="button" id="onboardAssetQuick" class="primary">打开素材库上传</button><button type="button" id="onboardAssetEvidence">下载素材尺寸授权核对表（CSV）</button></div><p class="tiny">上传后从「继续建厂」返回同一草稿。</p></section>
<section id="onboardLinks" class="onboard-links" hidden><h3>已发布的独立链接</h3><label>访问主机名 / 内网 IP<input id="onboardHost" autocomplete="off"></label><p class="tiny">仅在该主机名实际可达且 IT 批准后分享。127.0.0.1 / localhost 仅用于本机；不自动开放内网。</p><div id="onboardLinkList"></div></section>
<footer class="dialog-row"><button id="onboardGuideExit" type="button">退出（保留已保存进度）</button><button id="onboardGuideRefresh" type="button" class="primary">刷新服务端进度</button></footer>`;document.body.append(dlg);for(const t of CHECKLIST)$('onboardChecklistItems').append(make('li',t));return dlg}
const guide=()=> $('onboardGuide')||makeDialog();
function step(title,description,state,href,label){const row=make('article',null,'onboard-step'),head=make('div',null,'onboard-step-head');head.append(make('strong',title),make('span',state==='done'?'已满足':state==='next'?'下一步':state==='optional'?'选填':'未完成','pill '+(state==='done'?'runtime':state==='next'?'draft':'neutral')));row.append(head,make('p',description,'muted'));if(href){const a=make('a',label||'打开组态编辑','button');a.href=href;row.append(a)}return row}
let progress=null;const nextInfo={
 layout:['先选底图，再开始布置','如果有平面图、航拍图，可以先设置；没有也可以直接布置区域、车间、设备和楼层。','跳过底图，进入布局'],
 models:['检查模型和三维效果','现在有了布局，可以预览三维效果；发现缺失或不合适的模型时仍可回到布局修改。','打开三维预览'],
 publish:['预览并发布草稿','确认三维效果，保存草稿后在发布面板手动发布。当前草稿不会自动改变运行快照。','打开发布面板'],
 visit:['业务全景已发布','可打开业务全景查看效果。如需给访客参观，再配置独立审批的讲解路线与公开范围。','设置参观导览（选填）'],
 done:['业务全景与访客已开放','已保存的公开范围按版本发布，链接可独立访问；更新版本后仍须重新审查。','查看参观配置']
};
function urlFor(path){const h=$('onboardHost').value.trim();if(!/^[a-zA-Z0-9.-]+$/.test(h)&&!/^\[[a-fA-F0-9:]+\]$/.test(h))return '';try{const origin=new URL(location.protocol+'//'+h+(location.port?':'+location.port:''));return new URL(path,origin).href}catch{return ''}}
function renderLinks(){const p=progress,host=$('onboardLinkList');host.replaceChildren();$('onboardLinks').hidden=!p||!p.ActiveVersion;if(!p?.ActiveVersion)return;const add=(title,path,explanation)=>{const row=make('div',null,'onboard-link-row'),label=make('label',title),input=document.createElement('input');input.readOnly=true;input.value=urlFor(path);label.append(input);const b=make('button','复制链接');b.type='button';b.disabled=!input.value;b.onclick=()=>copyText(input.value,'链接已复制（无访问口令）');const go=make('a','打开','button');go.href=new URL(path,location.origin).href;go.target='_blank';go.rel='noopener';row.append(label,b,go,make('small',explanation,'tiny'));host.append(row)};add('内部业务全景',runtimeURL(fid),'仅业务查看者；访问口令配置后必须使用，不是访客链接。');if(p.VisitState==='open'&&p.VisitAccessReady)add('已批准访客参观','/visit/'+encodeURIComponent(fid)+'.html','无需口令；仅展示批准内容。');else host.append(make('p','访客尚未开放，完成独立审批后才会提供链接。','notice'))}
function render(p){
 if(!p||p.ID!==fid)throw Error('进度返回无效，请重新读取。');progress=p;
 const sample=p.Mode==='sample'||p.Mode==='dairy'||fid.startsWith('sample-');
 $('onboardGuideTitle').textContent=p.Name||'建厂引导';$('onboardGuideSample').hidden=!sample;
 $('onboardGuideMeta').textContent=(sample?'示意样板 · 非实际工厂':p.Mode==='blank'?'新建工厂':'已有工厂项目')+' · 草稿 R'+(p.Revision||0);
 $('onboardGuideStatus').textContent='继续同一项目 · 以实际保存进度为准';
 const edit=editorURL(fid),visit=edit+'&visit=1',host=$('onboardSteps'),line=$('onboardTimeline');
 host.replaceChildren();line.replaceChildren();
 const published=!!(p.ReleaseCurrent&&p.ActiveVersion);
 const state=(name,done,next=false)=>{const li=make('li',null,done?'completed':next?'current':'');li.append(make('span',done?'✓':String(line.children.length+1),'onboard-numeral'),make('strong',name));line.append(li)};
 state('工厂已创建',true);state('底图（选填）',false,p.Next==='layout');state('区域 / 楼层 / 设备',!!p.LayoutReady,p.Next==='layout');state('预览 / 发布',published,p.Next==='models'||p.Next==='publish');
 const next=nextInfo[p.Next]||nextInfo.layout,requiresVisit=p.Next==='visit'||p.Next==='done';
 $('onboardNext').hidden=false;$('onboardNextTitle').textContent=next[0];$('onboardNextDetail').textContent=next[1];$('onboardNextLink').textContent=next[2];
 $('onboardMapLink').hidden=p.Next!=='layout';$('onboardMapLink').href=edit+'&guide=base';
 $('onboardNextLink').href=requiresVisit&&p.ActiveVersion?visit:p.Next==='models'?edit+'&guide=preview':p.Next==='publish'?edit+'&guide=publish':edit;
 host.append(
 step('底图（可跳过）','有图片可上传平面图或航拍图，校准方向和米制尺度。不影响无底图的正常布局。','optional',edit+'&guide=base','设置或调整底图'),
 step('区域、楼层和设备',(p.WorkshopCount||0)+' 个车间 · '+(p.DeviceCount||0)+' 个设计设备或功能区；实际位置与尺寸待现场核对。',p.LayoutReady?'done':p.Next==='layout'?'next':'pending',edit,'布置区域 / 楼层 / 设备'),
 step('检查三维效果',(p.ModelReadyCount||0)+' / '+(p.ObjectCount||0)+' 个对象具有可用模型。真实尺寸与授权仍需人工确认。',p.ModelsReady===true?'done':p.Next==='models'?'next':'pending',edit+'&guide=preview','查看三维预览'),
 step('保存与发布全景',p.ActiveVersion?'运行 V'+p.ActiveVersion+'（草稿 R'+p.PublishedRevision+'）'+(p.ReleaseCurrent?' · 当前一致':' · 新草稿尚未发布'):'尚未发布；手动发布后才能使用运行链接。',published?'done':p.Next==='publish'?'next':'pending',edit+'&guide=publish','打开发布面板')
 );
 if(p.ActiveVersion)host.append(step('访客导览（选填）',p.VisitState==='open'&&p.VisitAccessReady?'参观已独立批准。业务版本改变后须重新审查。':!p.VisitAccessReady?'尚未开放。需要不同的管理员与业务查看口令，再独立审查与发布。':'独立选择批准的对象、讲解和路线；不会随业务全景自动公开。',p.VisitState==='open'&&p.VisitAccessReady?'done':'optional',visit,'设置参观导览'));
 $('onboardNext').after($('onboardLinks'));renderLinks()
}
async function read(){const e=++epoch,id=fid,route='/api/studio/onboarding/'+encodeURIComponent(id);busy=true;$('onboardGuideRefresh').disabled=true;$('onboardGuideStatus').textContent='正在读取实际服务端进度…';$('onboardNext').hidden=true;$('onboardLinks').hidden=true;$('onboardSteps').replaceChildren();$('onboardTimeline').replaceChildren();try{let p;try{p=await request(route)}catch(err){if(err.status!==404||e!==epoch||fid!==id)throw err;$('onboardGuideStatus').textContent='正在复核同一已选项目的进度…';await new Promise(resolve=>setTimeout(resolve,250));if(e!==epoch||fid!==id)return;p=await request(route)}if(e===epoch&&fid===id)render(p)}catch(err){if(e===epoch&&fid===id){progress=null;$('onboardGuideStatus').textContent='进度读取失败：'+err.message+'。请刷新重试，不会创建新项目。';$('onboardGuideStatus').classList.add('error-inline')}}finally{if(e===epoch){busy=false;$('onboardGuideRefresh').disabled=false}}}
function open(id,initial){if(!admin||!validID(id))return;const d=guide();fid=id;progress=null;$('onboardGuideStatus').classList.remove('error-inline');$('onboardGuideTitle').textContent='建厂引导';$('onboardGuideMeta').textContent='读取服务端实际进度…';$('onboardGuideSample').hidden=!fid.startsWith('sample-');$('onboardHost').value=location.hostname;$('onboardNext').hidden=true;$('onboardLinks').hidden=true;$('onboardSteps').replaceChildren();$('onboardTimeline').replaceChildren();if(!d.open)d.showModal();if(initial){try{render(initial)}catch{read()}}else read()}
function install(options){cfg=options||{};const d=guide();$('onboardBlank').onclick=()=>create('blank',true);$('onboardChecklist').onclick=$('onboardCopyChecklist').onclick=()=>copyText(checklistText(),'真实资料准备清单已复制');$('onboardDownloadChecklist').onclick=downloadChecklist;$('onboardRecover').onclick=()=>{const m=modes.find(x=>pending(x));if(m)recover(m,true)};
const cancel=()=>{if(!creating)$('createDialog').close()};$('cancelCreate').onclick=$('cancelCreate2').onclick=cancel;$('createDialog').addEventListener('cancel',e=>{if(creating)e.preventDefault()});
$('create').onsubmit=async e=>{e.preventDefault();if(!admin||creating)return;creating=true;const b=$('onboardCreateSubmit'),m=mode,guideFlag=guided;b.disabled=true;b.textContent='正在创建…';$('cancelCreate').disabled=$('cancelCreate2').disabled=true;try{const RequestID=newKey(m);const data={Mode:m,Name:$('newName').value.trim(),CellSize:Number($('newCell').value),Description:m==='blank'?$('newDesc').value:'',RequestID};const r=await json('/api/studio/onboarding','POST',data);await finish(m,r,guideFlag)}catch(err){$('onboardCreatePending').hidden=false;$('onboardCreatePending').textContent=err.message+'。请求标识已保留（若已创建）；可重新查询或再次以同一请求重试。';notify(err.message,true)}finally{creating=false;b.disabled=false;b.textContent=m==='dairy'?'确认创建乳品教学样板':m==='sample'?'确认创建示意样板':'创建，开始搭建';$('cancelCreate').disabled=$('cancelCreate2').disabled=false;showPending()}};
const exit=()=>{epoch++;busy=false;d.close();progress=null;cfg.refresh?.()};$('onboardAssetEvidence').onclick=downloadAssetEvidence;$('onboardAssetQuick').onclick=()=>{const nav=$('navAssets');if(!admin||!nav||nav.disabled){notify('素材库暂不可访问，请核对管理员口令。',true);return}exit();nav.click();notify('素材库已打开。上传后请回工厂项目继续同一草稿，上传不等于现场核验。')};$('onboardGuideExit').onclick=$('onboardGuideClose').onclick=exit;d.addEventListener('cancel',e=>{e.preventDefault();exit()});$('onboardGuideRefresh').onclick=()=>{if(!busy){$('onboardGuideStatus').classList.remove('error-inline');read()}};$('onboardHost').oninput=renderLinks;showPending()}
window.StudioOnboarding={install,setAdmin,create,open};
})();