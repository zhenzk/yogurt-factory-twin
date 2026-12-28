(()=>{'use strict';
const {$,make,notify,request,json,editorURL,runtimeURL,bindToken,startHealth,imageFor,copy}=StudioUI;
let demo=false,publicSharedDemo=false,acquisitionBlocked=true,projects=[],isAdmin=false,pageNo=0,projectEpoch=0,exampleEpoch=0,assetList=[],templates=[],activeSection='example',sectionLoaded=new Set();
const exampleID='sample-legacy-yogurt',systemExamples=new Set([exampleID,'sample-dairy-20261227000000000000000000000001']);
const sectionNames={example:'示例工厂',projects:'工厂列表',new:'新建工厂',settings:'设置',templates:'设备模板',assets:'模型资产',ai:'AI 建模',sources:'数据源',ops:'平台运维'};
const privateSections=['templates','assets','ai','sources','ops'];
const fmt=n=>n>=1048576?(n/1048576).toFixed(1)+' MiB':Math.ceil((n||0)/1024)+' KiB';
const link=(txt,href,cls='button')=>{const a=make('a',txt,cls);a.href=href;return a};
const badge=(text,type)=>make('span',text,'pill '+type);
function error(host,e){host.replaceChildren(make('div',e.message||String(e),'empty-state error'));notify(e.message||String(e),true)}
function svg(tag,attrs={}){const e=document.createElementNS('http://www.w3.org/2000/svg',tag);for(const [k,v] of Object.entries(attrs))e.setAttribute(k,v);return e}
function miniMap(f){
 const map=svg('svg',{viewBox:'0 0 320 136',role:'img','aria-label':'工厂布局示意'}),ts=f.Workshops||[];map.append(svg('rect',{width:320,height:136,fill:'#F2F3F5'}));
 for(let x=0;x<=320;x+=16)map.append(svg('path',{d:'M'+x+' 0V136',stroke:'#E5E6EB','stroke-width':'.7'}));for(let y=0;y<=136;y+=16)map.append(svg('path',{d:'M0 '+y+'H320',stroke:'#E5E6EB','stroke-width':'.7'}));
 if(!ts.length){const t=svg('text',{x:160,y:70,fill:'#86909C','font-size':12,'text-anchor':'middle'});t.textContent='空白厂区网格';map.append(t);return map}
 const loX=Math.min(...ts.map(t=>t.X)),hiX=Math.max(...ts.map(t=>t.X+t.W)),loZ=Math.min(...ts.map(t=>t.Z)),hiZ=Math.max(...ts.map(t=>t.Z+t.D)),s=Math.min(280/(hiX-loX||1),100/(hiZ-loZ||1),40);
 const ox=160-(hiX+loX)*s/2,oy=68-(hiZ+loZ)*s/2;for(const t of ts){const x=ox+t.X*s,z=oy+t.Z*s,w=Math.max(2,t.W*s-2),h=Math.max(2,t.D*s-2);map.append(svg('rect',{x,y:z,width:w,height:h,rx:2,fill:t.Color||'#60777b',stroke:'#4E5969','stroke-width':'.6'}));if(w>20&&h>12){const label=svg('text',{x:x+w/2,y:z+h/2+2,'font-size':Math.max(5,Math.min(10,(w-4)/Math.min(8,t.Name.length))),fill:'#112328','text-anchor':'middle'});label.textContent=t.Name.slice(0,8);map.append(label)}}return map
}
function statusText(s){const a=s.filter(x=>x.State==='alarm').length,o=s.filter(x=>x.State==='offline').length,t=s.filter(x=>x.State==='stale').length;return a+' 告警 · '+o+' 离线 · '+t+' 陈旧'}
async function hydrate(cards,epoch){
 let index=0;async function worker(){while(index<cards.length&&epoch===projectEpoch){const {item,thumb,detail,status,visit}=cards[index++],v=item.ActiveVersion||item.Version||0;try{
 const data=isAdmin?await request('/api/studio/factories/'+item.ID):(await request('/api/studio/runtime/'+item.ID)).Factory;if(epoch!==projectEpoch)return;
 thumb.replaceChildren(miniMap(data));const ts=data.Workshops||[],wc=ts.filter(t=>t.Kind!=='equipment').length,dc=ts.filter(t=>t.Kind==='equipment').length+ts.reduce((n,t)=>n+(t.Devices?.length||0),0);
 detail.textContent=wc+' 个车间 · '+dc+' 台设计设备';if(v){try{const st=await request('/api/studio/runtime/'+item.ID+'/summary?version='+v),ss=st.States||[];if(epoch===projectEpoch)status.textContent=demo?'模拟状态：'+statusText(ss):ss.some(x=>['normal','alarm','offline','stale'].includes(x.State))?'采集状态：'+statusText(ss):'数据待接入 · 暂无运行数据'}catch(e){if(epoch===projectEpoch)status.textContent='数据状态待确认'}}else status.textContent='尚未发布，无运行状态'
 }catch(e){if(epoch===projectEpoch){detail.textContent='布局暂不可读';status.textContent='状态待确认'}}}}
 await Promise.all(Array.from({length:Math.min(3,cards.length)},worker))
}
function renderProjects(){const epoch=++projectEpoch,host=$('factories'),query=$('projectSearch').value.trim().toLowerCase(),all=projects.filter(x=>x.Name.toLowerCase().includes(query)),max=Math.max(0,Math.ceil(all.length/12)-1);pageNo=Math.min(pageNo,max);const subset=all.slice(pageNo*12,pageNo*12+12);
 host.replaceChildren();$('projectCount').textContent=all.length+' 项';$('projectPager').hidden=all.length<=12;$('projectPrev').disabled=pageNo===0;$('projectNext').disabled=pageNo>=max;$('projectPage').textContent=(pageNo+1)+' / '+(max+1);
 if(!subset.length){const box=make('div',null,'empty-state project-empty');box.append(make('strong',query?'未找到匹配项目':isAdmin?'从第一个工厂项目开始':'暂无已发布工厂'),make('p',query?'请更换搜索词。':isAdmin?'创建厂区、布置车间与设备，再发布为独立运行版本。':'由管理员发布后，已发布项目会出现在这里。','muted'));if(isAdmin&&!query){const b=make('button','＋ 新建工厂','primary');b.onclick=openCreate;box.append(b)}host.append(box);return}
 const queue=[];for(const item of subset){const card=make('article',null,'project-card'),v=item.ActiveVersion||item.Version||0,thumb=make('div',null,'project-thumb skeleton-thumb'),version=make('div',null,'project-title');
 version.append(make('h3',item.Name),badge(v?'运行中':'未发布',v?'runtime':'draft'));if(String(item.ID).startsWith('sample-'))version.append(badge('示意样板 · 非实际工厂','draft'));const detail=make('p','正在读取布局…','muted'),status=make('p',v?(demo?'正在读取模拟状态…':'正在读取数据状态…'):'尚未发布，无运行状态','tiny');
 const info=make('div',null,'project-body'),visit=badge(item.VisitState==='open'?'访客已开放':item.VisitState==='review'?'访客待重新审查':'访客未开放',item.VisitState==='open'?'runtime':item.VisitState==='review'?'draft':'neutral');info.append(version,detail,status);if(isAdmin){info.append(visit);info.append(make("small",StudioAccounts.label(item),"tiny creator-info"))}{const t=Date.parse(item.UpdatedAt||'');if(Number.isFinite(t))info.append(make('small','更新：'+new Date(t).toLocaleString(),'tiny'))};
 const buttons=make('div',null,'card-actions');if(isAdmin){const guide=make('button','继续建厂');guide.type='button';guide.onclick=()=>StudioOnboarding.open(item.ID);const exportBtn=make('button','导出项目包');exportBtn.type='button';exportBtn.className='portable-export-button';exportBtn.onclick=()=>StudioPortable.openExport(item.ID);buttons.append(guide,link('组态编辑',editorURL(item.ID),'button'),exportBtn)}if(v){if(isAdmin)buttons.append(link('参观导览',editorURL(item.ID)+'&visit=1','button'));buttons.append(link('查看工厂全景',runtimeURL(item.ID),'button primary'));}else if(isAdmin){const b=make('button','尚未发布');b.disabled=true;buttons.append(b)}info.append(buttons);card.append(thumb,info);host.append(card);queue.push({item,thumb,detail,status,visit})}
 hydrate(queue,epoch)
}
function setProjectAccess(admin,authorized){
 isAdmin=!!admin;
 $('roleBadge').textContent=isAdmin?'编辑权限':authorized?'只读权限':'需要授权';
 $('roleBadge').classList.toggle('runtime',isAdmin);
 $('newProject').hidden=!isAdmin;$('newProject').disabled=!isAdmin;
 $('createAuth').hidden=isAdmin;$('settingsTools').hidden=!isAdmin;$('settingsReadOnly').hidden=isAdmin;
 for(const k of privateSections){const b=document.querySelector('[data-section="'+k+'"]');if(b)b.disabled=!isAdmin}
 StudioOnboarding.setAdmin(isAdmin);StudioPortable.setAdmin(isAdmin);
}
function renderProjectCounts(){
 const n=projects.filter(x=>x.ActiveVersion||x.Version).length;
 $('projectTotal').textContent=projects.length;$('publishedTotal').textContent=n;$('draftTotal').textContent=isAdmin?projects.length-n:'—';
}
async function projectLoad(){
 const host=$('factories');try{let data,admin;try{data=await request('/api/studio/factories');admin=true}catch(e){if(e.status!==403)throw e;data=await request('/api/studio/published');admin=false}
 // Only reserved server-generated IDs are excluded. Historic user-created
 // teaching projects or imported sample projects remain in the user's list.
 projects=(data.factories||[]).filter(f=>!systemExamples.has(String(f.ID)));
 setProjectAccess(admin,true);renderProjectCounts();renderProjects();return true;
 }catch(e){projectEpoch++;projects=[];setProjectAccess(false,false);renderProjectCounts();$('projectCount').textContent='';$('projectPager').hidden=true;error(host,e);return false}
}
function openAccount(){if(window.StudioAccounts?.open)StudioAccounts.open();else $('accountAccess')?.click()}
function openCreate(){showSection('new')}
const metricValue=n=>Number.isInteger(n)&&n>=0?String(n):'待核对';
async function loadExample(){
 const epoch=++exampleEpoch,host=$('exampleContent'),refresh=$('exampleRefresh');
 refresh.disabled=true;host.replaceChildren(make('div',null,'skeleton-card'));
 try{
   let d;try{d=await request('/api/studio/example')}catch(e){if(!isAdmin||e.status!==404)throw e;d=await request('/api/studio/example?draft=1')}if(epoch!==exampleEpoch)return;
   if(d.FactoryID!==exampleID||d.Sample!==true)throw new Error('示例工厂尚未配置完成，请联系维护人员。');
   const v=Number(d.PublishedVersion)||0,card=make('article',null,'example-factory-card'),map=make('div',null,'example-map'),info=make('div',null,'example-info');
   map.append(make('div',v?'正在打开大屏预览…':'示例尚未发布','example-map-placeholder'));
   const title=make('div',null,'example-title');title.append(make('h2',d.Name||'酸奶教学工厂'),badge('教学示意 · 非实际工厂','draft'),badge(v?'已发布 V'+v:'尚未发布',v?'runtime':'neutral'));info.append(title);
   info.append(make('p','查看完整厂区、车间、设备及数据点位，体验与新建工厂相同的三维运行和组态流程。','muted'));
   const metrics=make('dl',null,'example-metrics');for(const [label,n] of [['车间 / 区域',d.WorkshopCount],['设备 / 功能区',d.DeviceCount],['点位绑定',d.BindingCount],['唯一点位',d.UniquePointCount]]){const row=make('div');row.append(make('dt',label),make('dd',metricValue(n)));metrics.append(row)}info.append(metrics);
   info.append(make('p',demo?'当前为演示模式，运行值与告警均是模拟数据，不代表现场。':'当前为正式模式，示例只展示教学布局和点位配置，不生成模拟值或告警。','example-data-note'));
   const actions=make('div',null,'example-actions');
   if(v){const a=link('查看示例工厂',runtimeURL(d.FactoryID),'button primary');a.id='exampleOpen';actions.append(a)}else {const disabled=make('button','示例尚未发布');disabled.disabled=true;actions.append(disabled)}
   if(isAdmin){const a=link('组态编辑示例',editorURL(d.FactoryID),'button');a.id='exampleEdit';actions.append(a)}
   info.append(actions);card.append(map,info);host.replaceChildren(card);
   if(v&&epoch===exampleEpoch){const a=link('',runtimeURL(d.FactoryID)+'?screen=1','example-screen');a.title='打开示例工厂大屏';const fr=make('iframe',null,'example-screen-frame');fr.src=runtimeURL(d.FactoryID)+'?preview=1';fr.loading='lazy';fr.tabIndex=-1;fr.setAttribute('aria-hidden','true');a.append(fr,make('span','实时大屏 · 点击进入','example-screen-tag'));map.replaceChildren(a)}
 }catch(e){if(epoch!==exampleEpoch)return;const empty=make('div',null,'empty-state example-empty');empty.append(make('strong',e.status===403?'需要查看权限':'示例工厂暂不可访问'),make('p',e.status===403?'请使用维护账号或访问口令登录。':e.message||'请刷新后重试。','muted'));if(e.status===403){const b=make('button','登录 / 账号管理','primary');b.type='button';b.onclick=openAccount;empty.append(b)}host.replaceChildren(empty)}
 finally{if(epoch===exampleEpoch)refresh.disabled=false}
}
async function loadSettings(){
 const box=$('settingsSession'),b=$('settingsAccount');
 try{const ses=await StudioAccounts.check();
   if(ses?.Recovery){box.textContent='已使用实例恢复口令。可创建、停用或重设维护账号。日常操作建议使用个人账号。';b.textContent='账号管理'}
   else if(ses?.Personal){box.textContent='当前维护人：'+(ses.Name||ses.Username||'已登录')+'。个人账号具有相同的日常组态、编辑及发布权限。';b.textContent='当前账号'}
   else {box.textContent=isAdmin?'当前为本机维护模式。如需账号署名，请配置实例恢复口令。':'使用自己的维护账号登录，或使用获得的访问口令。';b.textContent='维护账号登录'}
 }catch(e){box.textContent='账号状态暂不可读，请重试。'}
}
function showSection(name,updateHash=true){
 if(!Object.hasOwn(sectionNames,name))name='example';
 if(!isAdmin&&privateSections.includes(name))name='settings';
 if(activeSection==='ai'&&name!=='ai')StudioAIUI.leave();
 if(activeSection==='sources'&&name!=='sources')window.StudioMQTTUI?.leave();
 activeSection=name;
 if(updateHash&&location.hash!=='#'+name)history.pushState(null,'','#'+name);
 for(const sec of document.querySelectorAll('[data-work-section]'))sec.hidden=sec.dataset.workSection!==name;
 for(const b of document.querySelectorAll('[data-section]')){
   const current=b.dataset.section===name||(b.id==='navSettings'&&privateSections.includes(name));
   b.classList.toggle('active',current);if(current)b.setAttribute('aria-current','page');else b.removeAttribute('aria-current');
 }
 $('activeTitle').textContent=sectionNames[name];
 if(name==='example')loadExample();
 if(name==='templates'&&!sectionLoaded.has(name))loadTemplates();
 if(name==='assets'&&!sectionLoaded.has(name))loadAssets();
 if(name==='ops')loadOps();
 if(name==='settings')loadSettings();
 if(name==='sources'){const host=$('mqttSourceHost');if(acquisitionBlocked){window.StudioMQTTUI?.leave();host.replaceChildren(make('div',publicSharedDemo?'公共共享演示 · 真实 MQTT 采集、连接配置和厂内数据源均禁用。请勿录入真实工厂资料。仅本地独立实例可配置。':'演示模式或服务状态尚未确认 · 真实 MQTT 连接配置禁用。','notice'));}else window.StudioMQTTUI?.enter(host,{request});}
 if(name==='ai')StudioAIUI.enter(()=>{sectionLoaded.delete('assets')});
 document.title='数字孪生工厂 · '+sectionNames[name];
}
function libraryCard(model,title,subtitle,meta,kind='model'){const c=make('article',null,'library-card'),pic=imageFor(model,kind==='texture'?'贴图':title),body=make('div',null,'library-body');body.append(make('h3',title),make('p',subtitle,'tiny'),make('small',meta,'tiny'));c.append(pic,body);return c}
function renderTemplates(){const host=$('homeTemplates'),cat=$('homeTemplateCategory').value,q=$('homeTemplateSearch').value.trim().toLowerCase(),list=templates.filter(t=>(!cat||t.Category===cat)&&(!q||[t.Name,t.ModelName,t.Tile.Model].some(x=>String(x||'').toLowerCase().includes(q))));host.replaceChildren();$('homeTemplateCount').textContent=list.length+' 项';for(const t of list){const c=libraryCard(t.Tile.Model,t.Name,t.Category+' · '+(t.ModelName||'自定义型号'),t.WidthMeters+' × '+t.DepthMeters+' m · '+(t.Tile.Points||[]).length+' 点位');c.querySelector('.library-body').append(badge(t.Available?(t.Origin==='builtin'?'标准模板':'自定义模板'):'资产缺失',t.Available?'runtime':'bad'));host.append(c)}if(!list.length)host.append(make('div','未找到匹配模板。','empty-state'))}
async function loadTemplates(){try{const d=await request('/api/studio/templates');templates=d.templates||[];const sel=$('homeTemplateCategory'),old=sel.value;sel.replaceChildren();const a=make('option','全部分类');a.value='';sel.append(a);for(const c of [...new Set(templates.map(x=>x.Category))]){const o=make('option',c);o.value=c;sel.append(o)}sel.value=old;sectionLoaded.add('templates');renderTemplates()}catch(e){error($('homeTemplates'),e)}}
function renderAssets(){const host=$('assets'),kind=$('assetFilter').value,q=$('assetSearch').value.trim().toLowerCase(),list=assetList.filter(a=>(!kind||a.Kind===kind)&&(!q||a.Name.toLowerCase().includes(q)));host.replaceChildren();$('assetCount').textContent=list.length+' 项';for(const a of list){const c=libraryCard(a.ID,a.Name,a.Kind==='model'?'GLB 模型':'PNG / JPEG 贴图',fmt(a.Size),a.Kind);c.querySelector('.library-body').append(badge(a.ID.startsWith('builtin:')?'内置资产':'本地资产','neutral'));host.append(c)}if(!list.length)host.append(make('div','未找到匹配资产。','empty-state'))}
async function loadAssets(){try{assetList=(await request('/api/studio/assets')).assets;sectionLoaded.add('assets');renderAssets()}catch(e){error($('assets'),e)}}
let capacitySnapshot=null;
const capacityStates={normal:'正常',warning:'接近上限',full:'已达上限',rolling:'滚动留存',critical:'空间紧张',unknown:'未获取'};
const backupStates={verified:'已有核验备份',not_configured:'未发现守护状态',never_verified:'尚无已核验备份',overdue:'备份超过计划周期',failed:'最近备份失败',stopped:'守护已停止',status_stale:'守护状态已过期',unknown:'状态未知'};
const localDate=x=>x&&Number.isFinite(Date.parse(x))?new Date(x).toLocaleString():'未记录';
const fmtDisk=n=>n>=1073741824?(n/1073741824).toFixed(1)+' GiB':fmt(n);
function capacityDisk(name,d){
 const box=make('div',null,'capacity-meta-card');box.append(make('h3',name));
 if(!d?.Known){box.append(make('strong','未获取'),make('p','仅报告可核验本地存储卷，不猜测剩余容量。'));return box}
 box.append(make('strong',fmtDisk(d.FreeBytes)+' 可用'),make('p','总容量 '+fmtDisk(d.TotalBytes)+' · '+(capacityStates[d.Status]||'未确认')));
 if(d.Status==='warning'||d.Status==='critical')box.append(make('p','请先检查存储与备份，禁止自动清理正式库。','capacity-warning'));
 return box;
}
function renderCapacity(c){
 const host=$('capacityLimits'),meta=$('capacityMeta'),warning=$('capacityWarning'),report=$('capacityReport');
 host.replaceChildren();meta.replaceChildren();warning.hidden=true;report.disabled=true;capacitySnapshot=null;
 if(!c){host.append(make('div','容量指标暂不可读，请刷新。','empty-state'));return}
 const alarms=[];
 for(const x of c.Limits||[]){
  const tile=make('article',null,'capacity-tile');const rolling=x.Key==='audit'&&x.Status!=='normal';
  tile.dataset.state=rolling?'rolling':x.Status;
  const top=make('div',null,'capacity-line');top.append(make('span',x.Label),make('span',rolling?'滚动留存':capacityStates[x.Status]||'未知'));
  const units=x.Unit==='bytes'?fmt: v=>String(v);
  const use=make('strong',units(x.Used)+' / '+units(x.Limit));const bar=make('div',null,'capacity-track');
  bar.setAttribute('role','progressbar');bar.setAttribute('aria-label',x.Label);bar.setAttribute('aria-valuemin','0');bar.setAttribute('aria-valuemax',String(x.Limit));bar.setAttribute('aria-valuenow',String(Math.min(x.Used,x.Limit)));
  const fill=make('span');fill.style.width=Math.max(0,Math.min(100,100*x.Used/x.Limit))+'%';bar.append(fill);tile.append(top,use,bar);host.append(tile);
  if(x.Key!=='audit'&&['warning','full'].includes(x.Status))alarms.push(x.Label+(x.Status==='full'?'已达到限制':'达到80%预警'));
 }
 if(c.ReachedWarningFactories>0)alarms.push(c.ReachedWarningFactories+' 个项目已达到每厂历史版本80%');
 if(['warning','critical'].includes(c.DatabaseDisk?.Status))alarms.push('数据库所在卷剩余空间不足预警阈值');
 if(['warning','critical'].includes(c.Backup?.Disk?.Status))alarms.push('备份卷剩余空间不足预警阈值');
 if(c.Backup?.BackupError)alarms.push('最近一次备份失败');
 if(['overdue','status_stale','never_verified','stopped'].includes(c.Backup?.State))alarms.push(backupStates[c.Backup.State]);
 if(alarms.length){warning.textContent=alarms.join('；')+'。先核验备份及归档计划，不自动删除。';warning.hidden=false}
 meta.append(capacityDisk('数据库所在卷',c.DatabaseDisk),capacityDisk('备份所在卷',c.Backup?.Disk));
 const b=c.Backup||{},back=make('div',null,'capacity-meta-card');back.append(make('h3','备份核验'),make('strong',backupStates[b.State]||'未知'),make('p','最近已核验：'+localDate(b.LastVerifiedUTC)),make('p','清单数量 '+(b.VerifiedCount??0)+(b.CountTruncated?'（扫描有界，可能更多）':'')+' · '+fmt(b.VerifiedBytes||0)),make('p','守护状态更新时间：'+localDate(b.LastStatusUTC)),make('p','此处为上次已核验清单的状态，不能替代重新校验及恢复演练。'));meta.append(back);
 const budget=make('div',null,'capacity-meta-card');budget.append(make('h3','动态资产读取预算'),make('strong',String(c.ReadActive??'—')+'/'+String(c.ReadLimit??'—')+' 并发'),make('p','启动以来繁忙拒绝 '+(c.ReadRejected??0)+' 次；客户端有限重试，慢连接超时归还槽。'));meta.append(budget);
 if((c.TopFactories||[]).length){const box=make('div',null,'capacity-meta-card');box.append(make('h3','历史版本较多的项目'));const list=make('div',null,'capacity-releases');for(const f of c.TopFactories){const a=link('', '/factory.html?id='+encodeURIComponent(f.ID)+'&edit=1');a.append(make('span',f.Name),make('span',String(f.Versions)+'/40'));list.append(a)}box.append(list);meta.append(box)}
 capacitySnapshot={checkedAt:new Date().toISOString(),limits:c.Limits||[],databaseDisk:c.DatabaseDisk,backup:c.Backup,readBudget:{active:c.ReadActive,limit:c.ReadLimit,rejected:c.ReadRejected},actions:['在维护机用 studio-maint verify 核验选定的一致性备份SHA/完整性。','把确认过的备份和清单复制到经批准的独立存储；再验证SHA并恢复到独立临时库，核对发布/访客/资产。','历史达到上限时先由管理员审核归档计划；本平台不默认删除任何历史版本或备份，不覆盖在线库。']};
 report.disabled=false;
}
$('capacityReport').onclick=()=>{if(!capacitySnapshot)return;const url=URL.createObjectURL(new Blob([JSON.stringify(capacitySnapshot,null,2)],{type:'application/json'}));const a=document.createElement('a');a.href=url;a.download='数字孪生工厂-存储与备份检查清单.json';a.click();setTimeout(()=>URL.revokeObjectURL(url),3000)};

async function loadOps(){try{const r=await request('/api/studio/ops'),m=r.Metrics,host=$('opsMetrics');renderCapacity(r.Capacity);host.replaceChildren();for(const [k,v] of [['运行模式',r.Mode==='demo'?'演示':'正式'],['平台版本',r.Version||'—'],['数据库版本',r.SchemaVersion??'—'],['服务运行',Math.floor(m.UptimeSec/60)+' 分钟'],['Go 堆内存',fmt(m.HeapBytes)],['Go 系统内存',fmt(m.GoSysBytes)],['协程数',m.Goroutines],['数据库连接',m.DBInUse+'/'+m.DBOpen],['SQLite 主库',fmt(m.DBFileBytes)],['WAL 文件',fmt(m.WALBytes)],['工厂 / 已发布',m.Factories+' / '+m.Active],['发布历史',m.Releases],['资产容量',m.Assets+' / '+fmt(m.AssetBytes)],['自定义模板',m.Templates],['审计记录',m.AuditCount]]){const e=make('div',null,'ops-metric');e.append(make('span',k,'muted'),make('strong',String(v)));host.append(e)}
 const audit=$('opsAudit');audit.replaceChildren();const head=make('div',null,'audit-row audit-head');for(const t of ['时间','操作','维护人 / 对象','修订'])head.append(make('span',t));audit.append(head);for(const a of r.Audit){const row=make('div',null,'audit-row');row.append(make('span',new Date(a.At).toLocaleString()),make('strong',a.Action),make('span',(a.Actor==='administrator'?'恢复口令/历史未署名':a.Actor==='local-editor'?'本机/历史未署名':a.Actor)+' · '+a.Target.slice(0,24)),make('span','R'+a.Revision+' / G'+a.Generation));audit.append(row)}if(!r.Audit.length)audit.append(make('p','暂无操作审计。','empty-state'))}catch(e){renderCapacity(null);error($('opsAudit'),e)}}
bindToken();startHealth(mode=>{if(demo&&mode==='production')location.reload()});
for(const el of document.querySelectorAll('[data-section],[data-go]'))el.onclick=()=>showSection(el.dataset.section||el.dataset.go);
StudioOnboarding.install({refresh:projectLoad,created:()=>showSection('projects')});
StudioPortable.install({refresh:async()=>{await projectLoad();showSection('projects')}});
$('newProject').onclick=openCreate;$('createLogin').onclick=openAccount;$('settingsAccount').onclick=openAccount;$('settingsToken').onclick=()=>$('token').click();$('exampleRefresh').onclick=loadExample;
$('projectSearch').oninput=()=>{pageNo=0;renderProjects()};$('projectPrev').onclick=()=>{pageNo--;renderProjects()};$('projectNext').onclick=()=>{pageNo++;renderProjects()};$('refresh').onclick=projectLoad;
$('homeTemplateCategory').onchange=$('homeTemplateSearch').oninput=renderTemplates;$('homeTemplateRefresh').onclick=loadTemplates;
$('assetFilter').onchange=$('assetSearch').oninput=renderAssets;$('assetRefresh').onclick=loadAssets;$('newAsset').onclick=()=>{if(publicSharedDemo){notify('公共共享演示仅支持内置模型，禁止上传自有资料。',true);return}$('assetDialog').showModal()};$('cancelAsset').onclick=$('cancelAsset2').onclick=()=>$('assetDialog').close();$('assetKind').onchange=()=>{$('assetFile').accept=$('assetKind').value==='model'?'.glb':'.png,.jpg,.jpeg';$('assetFile').value=''};
$('upload').onsubmit=async e=>{e.preventDefault();if(publicSharedDemo){notify('公共共享演示禁止上传厂内资料。',true);return}const b=e.submitter,file=$('assetFile').files[0];if(!file)return;b.disabled=true;b.textContent='正在导入…';try{const k=$('assetKind').value;if(file.size>(k==='model'?24:8)*1048576)throw Error('文件大小超出限制');await request('/api/studio/assets?kind='+k+'&name='+encodeURIComponent(file.name),{method:'POST',body:file,headers:{'Content-Type':'application/octet-stream'}});$('assetFile').value='';$('assetDialog').close();notify('资产已导入');await loadAssets()}catch(e){notify(e.message,true)}finally{b.disabled=false;b.textContent='上传资产'}};
$('makePrompt').onclick=()=>{const desc=$('modelPrompt').value.trim();if(!desc){notify('请先填写设备或建筑描述',true);return}$('promptResult').value='请编写可在 Blender 4.x 运行的独立 bpy 参数化建模脚本：\n'+desc+'\n要求：真实米制、Z 轴朝上、原点在底部中心；写实低饱和工业材质、语义部件命名、旋转轴正确、内嵌 PNG/JPEG 贴图≤4096×4096；建议减面至10万三角面内。不得联网、调用 shell、删除文件或执行外部代码。输出 glTF 2.0 二进制 GLB 导出步骤并检查比例、法线、材质与节点。不要虚构实时点位。'};
$('copyPrompt').onclick=async()=>{if($('promptResult').value&&await copy($('promptResult').value))notify('提示词已复制')};$('refreshOps').onclick=loadOps;
function requested(){const h=location.hash.slice(1);return h==='upload'?'assets':Object.hasOwn(sectionNames,h)?h:'example'}
async function boot(){
 try{const h=await request('/api/health');demo=h.studioMode==='demo';publicSharedDemo=h.authMode==='demo-account'||h.authMode==='readonly-public'||h.PublicDemo===true||h.SharedDemoCredentials===true||h.publicDemo===true;try{const ses=await StudioAccounts.check();publicSharedDemo=publicSharedDemo||!!ses?.PublicDemo||!!ses?.SharedDemoCredentials}catch{}acquisitionBlocked=demo||publicSharedDemo}catch{demo=false;publicSharedDemo=true;acquisitionBlocked=true}
 if(publicSharedDemo){$('newAsset').disabled=true;$('newAsset').title='公共共享演示仅支持内置模型，禁止上传资料。'}
 $('dataModeLabel').textContent=demo?'模拟':'正式模式';
 $('dataModeHint').textContent=acquisitionBlocked?'仅模拟教学 · 真实采集禁用':'MQTT 配置和实时连接状态请查看数据源';
 $('demoSource').hidden=!demo;
 if(acquisitionBlocked)$('sourceIntro').textContent=publicSharedDemo?'公网公共共享演示仅提供模拟教学体验；真实采集与连接配置均禁止。':'演示模式或服务状态尚未确认；真实采集与连接配置禁用。';
 const ok=await projectLoad(),setup=new URLSearchParams(location.search).get('setup');
 const resume=ok&&isAdmin&&setup&&projects.some(p=>p.ID===setup);
 const initial=resume?'projects':requested();
 if(location.hash!=='#'+initial)history.replaceState(null,'','#'+initial);
 showSection(initial,false);if(resume)StudioOnboarding.open(setup);
}
addEventListener('hashchange',()=>{const h=location.hash.slice(1);if(h==='upload'||Object.hasOwn(sectionNames,h))showSection(requested(),false)});
addEventListener('popstate',()=>{const name=requested();if(name!==activeSection)showSection(name,false)});
boot();
})();
