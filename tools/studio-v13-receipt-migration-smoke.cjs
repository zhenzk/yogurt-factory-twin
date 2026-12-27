'use strict';
const fs=require('node:fs'),path=require('node:path'),os=require('node:os'),cp=require('node:child_process'),net=require('node:net'),http=require('node:http'),crypto=require('node:crypto'),assert=require('node:assert/strict');
const root=path.resolve(__dirname,'..'),old=path.resolve(process.env.STUDIO_RECEIPT_OLD_ROOT||path.resolve(root,'..','3D-platform-v12-backup')),exe=process.env.STUDIO_V13_EXE||path.join(root,'twin-platform.exe'),maint=process.env.STUDIO_V13_MAINT||path.join(root,'studio-maint.exe');
const fixture=fs.mkdtempSync(path.join(os.tmpdir(),'studio13-receipt-migration-')),ports=[19152,19153],base=ports.map(p=>'http://127.0.0.1:'+p),children=new Set(),checks=[];
const admin='receipt-fixture-admin-'+crypto.randomBytes(12).toString('hex'),viewer='receipt-fixture-view-'+crypto.randomBytes(12).toString('hex'),key='receipt-fixture-provider-key-'+crypto.randomBytes(8).toString('hex'),auth={'X-Twin-Token':admin},view={'X-Twin-Token':viewer},promptMarker='SYNTHETIC_PRIVATE_PROMPT_NOT_STORED',assumptionMarker='SYNTHETIC_PROVIDER_OUTPUT_NOT_STORED';
const sha=b=>crypto.createHash('sha256').update(b).digest('hex'),pause=ms=>new Promise(r=>setTimeout(r,ms)),pass=s=>{checks.push(s);console.log('PASS '+s)},fileHash=p=>sha(fs.readFileSync(p));
let calls=0,mockError=[],rotation=45;
const mock=http.createServer(async(req,res)=>{try{let text='';for await(const b of req){text+=b;assert(text.length<180000)}const v=JSON.parse(text);assert.equal(req.headers.authorization,'Bearer '+key);assert.equal(req.url,'/v1/chat/completions');let content='OK';if(v.max_tokens!==16){calls++;assert(v.messages[1].content.includes(promptMarker));assert(!v.messages[1].content.includes(admin));content=JSON.stringify({commands:[{op:'setTransform',id:'o1',rotation}],assumptions:[assumptionMarker]})}res.setHeader('Content-Type','application/json');res.end(JSON.stringify({choices:[{message:{content},finish_reason:'stop'}]}))}catch(e){mockError.push(e.message);res.writeHead(400);res.end('fixture rejected')}});
async function raw(host,route,method='GET',data,headers=auth){
 const r=await fetch(host+route,{method,headers:{...headers,...(data===undefined?{}:{'Content-Type':Buffer.isBuffer(data)?'application/octet-stream':'application/json'})},...(data===undefined?{}:{body:Buffer.isBuffer(data)?data:JSON.stringify(data)}),redirect:'error',signal:AbortSignal.timeout(20000)});return r
}
async function api(host,route,method='GET',data,headers=auth,want=200){const r=await raw(host,route,method,data,headers);assert.equal(r.status,want,route+' '+(await r.clone().text()).slice(0,700));return r.json()}
async function start(bin,dir,port,db,version,schema,ai=false){
 const sock=net.createServer();await new Promise((y,n)=>{sock.once('error',n);sock.listen(port,'127.0.0.1',y)});await new Promise(y=>sock.close(y));
 const fd=fs.openSync(path.join(fixture,'server-'+version+'-'+Date.now()+'.log'),'w'),p=cp.spawn(bin,['--host','127.0.0.1','--port',String(port),'--db',db,'--root',dir],{cwd:dir,windowsHide:true,env:{...process.env,TWIN_STUDIO_MODE:'production',TWIN_ADMIN_TOKEN:admin,TWIN_VIEW_TOKEN:viewer,TWIN_AI_ALLOW_LOOPBACK:ai?'1':'0',TWIN_AI_ALLOWED_ORIGINS:'',RENDER:''},stdio:['ignore',fd,fd]});children.add(p);fs.closeSync(fd);
 for(let i=0;i<80;i++){if(p.exitCode!==null||p.signalCode!==null)throw Error('fixture exited');try{const h=await api('http://127.0.0.1:'+port,'/api/health','GET',undefined,{});assert.equal(h.studioVersion,version);assert.equal(h.studioSchemaVersion,schema);assert(h.databaseReady);await api('http://127.0.0.1:'+port,'/api/studio/factories');return p}catch(e){if(e.name==='AssertionError')throw e;await pause(100)}}throw Error('fixture startup timeout')
}
async function stop(p){if(!p||!children.has(p))return;children.delete(p);if(p.exitCode===null&&p.signalCode===null){p.kill();await new Promise(r=>{p.once('exit',r);setTimeout(r,5000).unref()})}}
function maintenance(bin,verb,src,out){const r=cp.spawnSync(bin,[verb,'--src',src,'--out',out],{windowsHide:true,encoding:'utf8'});assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout)}
(async()=>{
 try{
  await new Promise((y,n)=>{mock.once('error',n);mock.listen(0,'127.0.0.1',y)});
  const oldBin=path.join(old,'twin-platform.exe'),oldMaint=path.join(old,'studio-maint.exe'),oldBinSHA=fileHash(oldBin),oldDB=path.join(fixture,'v12.db'),snapshot=path.join(fixture,'v12-snapshot.db'),db4=path.join(fixture,'schema5.db'),a=base[0],b=base[1];
  let previous=await start(oldBin,old,ports[0],oldDB,'1.2.0',3);
  let f=(await api(a,'/api/studio/onboarding','POST',{Mode:'sample',Name:'SYNTHETIC-v12-migration-only',CellSize:10,RequestID:crypto.randomBytes(16).toString('hex')},auth,201)).Factory,id=f.ID;
  const glb=fs.readFileSync(path.join(old,'assets','glb','agv.glb')),asset=await api(a,'/api/studio/assets?kind=model&name=synthetic-agv.glb','POST',glb,auth,201);
  f.Workshops[2].Devices[0].Model=asset.ID;f=await api(a,'/api/studio/factories/'+id,'PUT',f);
  const rr='/api/studio/runtime/'+id,vr='/api/studio/visit/'+id,vp='/api/studio/visit-config/'+id,pp='/api/studio/portable';
  await api(a,'/api/studio/releases/'+id,'POST',{Action:'publish',ExpectedRevision:f.Revision,ExpectedGeneration:0});
  let vc=await api(a,vp);vc=await api(a,vp,'PUT',{...vc.Config,ReleaseVersion:1,ReleaseGeneration:1});await api(a,vp+'/publish','POST',{Revision:vc.Config.Revision,ReleaseVersion:1,ReleaseGeneration:1,ApproveAssets:true});
  const oldRuntime=await api(a,rr,'GET',undefined,view),oldVisit=await api(a,vr,'GET',undefined,{}),oldAsset=oldRuntime.Assets.find(x=>x.ID===asset.ID);assert(oldAsset);
  const summary=await api(a,pp+'/'+id+'/preview'),zr=await raw(a,pp+'/'+id+'/export?revision='+summary.Revision+'&visitRevision='+summary.VisitRevision);assert(zr.ok);const zip=Buffer.from(await zr.arrayBuffer()),digest=sha(zip),requestID=crypto.randomBytes(16).toString('hex');
  const pre=await api(a,pp+'/preflight','POST',zip);assert.equal(pre.SHA256,digest);const imported=await api(a,pp+'/import','POST',zip,{...auth,'X-Studio-Package-SHA256':digest,'X-Studio-Import-Request-ID':requestID},201);
  const oldReceipt=await api(a,pp+'/request/'+requestID);assert.equal(oldReceipt.FactoryID,imported.FactoryID);
  const oldReport=maintenance(oldMaint,'backup',oldDB,snapshot);assert.equal(oldReport.StudioSchemaVersion,3);assert.equal(oldReport.Counts.studio_portable_imports,1);await stop(previous);previous=null;
  const sourceSHA=fileHash(oldDB),snapshotSHA=fileHash(snapshot);const restored=maintenance(maint,'restore',snapshot,db4);assert.equal(restored.StudioSchemaVersion,3);
  let now=await start(exe,root,ports[1],db4,'1.4.0',5,true);
  assert.deepEqual(await api(b,rr,'GET',undefined,view),oldRuntime);assert.deepEqual(await api(b,vr,'GET',undefined,{}),oldVisit);
  const ar=await raw(b,oldAsset.URL,'GET',undefined,view);assert.equal(ar.status,200);assert.equal(sha(Buffer.from(await ar.arrayBuffer())),sha(glb));
  assert.deepEqual(await api(b,pp+'/request/'+requestID),oldReceipt);assert.equal(fileHash(oldDB),sourceSHA);assert.equal(fileHash(snapshot),snapshotSHA);pass('actual V1.2 schema3 offline snapshot migrates to schema5 with old business release, visitor, stored GLB and portable receipt unchanged');
  const ai='/api/studio/scene-ai/'+id;
  await api(b,'/api/studio/ai/config','POST',{baseURL:'http://127.0.0.1:'+mock.address().port+'/v1',apiKey:key,model:'mock-migration'});await api(b,'/api/studio/ai/test','POST');
  const plan=async revision=>{const req={revision,scope:'workshop',workshopID:f.Workshops[0].ID,selectedID:f.Workshops[0].Devices[0].ID};const ctx=await api(b,ai+'/context','POST',req);return api(b,ai+'/propose','POST',{...req,contextHash:ctx.contextHash,prompt:promptMarker,confirmSend:true})};
  const pathOf=p=>ai+'/receipt/'+p.planID;
  const first=await plan(f.Revision),pending=await api(b,pathOf(first));assert.equal(pending.state,'pending');assert.equal(pending.durable,false);
  const applied=await api(b,ai+'/apply','POST',{planID:first.planID,revision:f.Revision,previewHash:first.previewHash});let receipt=await api(b,pathOf(first));
  assert(receipt.durable&&receipt.canUndo&&receipt.state==='applied');assert.equal(receipt.appliedRevision,applied.revision);assert(receipt.undoExpiresAt&&receipt.receiptExpiresAt);
  const undone=await api(b,ai+'/undo','POST',{planID:first.planID,revision:applied.revision});receipt=await api(b,pathOf(first));assert(receipt.durable&&!receipt.canUndo&&receipt.state==='undone');assert.equal(receipt.undoneRevision,undone.revision);
  rotation=90;const second=await plan(undone.revision),secondResult=await api(b,ai+'/apply','POST',{planID:second.planID,revision:undone.revision,previewHash:second.previewHash});assert.equal(calls,2);assert.deepEqual(await api(b,rr,'GET',undefined,view),oldRuntime);assert.deepEqual(await api(b,vr,'GET',undefined,{}),oldVisit);assert.deepEqual(mockError,[]);
  await stop(now);now=await start(exe,root,ports[1],db4,'1.4.0',5,false);
  const r1=await api(b,pathOf(first)),r2=await api(b,pathOf(second));assert.equal(r1.state,'undone');assert.equal(r2.state,'applied');assert(r1.durable&&r2.durable&&!r1.canUndo&&!r2.canUndo);assert.equal(r2.currentRevision,secondResult.revision);assert.equal(r1.currentRevision,secondResult.revision);
  await api(b,ai+'/apply','POST',{planID:second.planID,revision:undone.revision,previewHash:second.previewHash},auth,409);await api(b,ai+'/undo','POST',{planID:second.planID,revision:secondResult.revision},auth,409);assert.equal((await api(b,'/api/studio/factories/'+id)).Revision,secondResult.revision);assert.equal(calls,2);pass('actual local-only mock plans apply/undo, child restart preserves both receipts, no provider recall, no undo snapshot/replay or publication mutation');
  const newsnap=path.join(fixture,'schema5-snapshot.db'),newrestore=path.join(fixture,'schema5-restored.db'),report=maintenance(maint,'backup',db4,newsnap);
  assert.equal(report.StudioSchemaVersion,5);assert.equal(report.Counts.studio_scene_ai_receipts,2);assert.equal(report.Counts.studio_portable_imports,1);await stop(now);now=null;
  for(const file of [db4,newsnap]){const bytes=fs.readFileSync(file);for(const secret of [key,promptMarker,assumptionMarker,'http://127.0.0.1:'+mock.address().port+'/v1'])assert(!bytes.includes(Buffer.from(secret)),'private AI text unexpectedly stored')}
  maintenance(maint,'restore',newsnap,newrestore);now=await start(exe,root,ports[1],newrestore,'1.4.0',5,false);
  assert.deepEqual(await api(b,pathOf(first)),r1);assert.deepEqual(await api(b,pathOf(second)),r2);assert.deepEqual(await api(b,pp+'/request/'+requestID),oldReceipt);assert.deepEqual(await api(b,vr,'GET',undefined,{}),oldVisit);await stop(now);now=null;pass('actual online schema5 backup/restore preserves minimal AI and portable receipts, excludes prompt/key/provider output, prior public projection stable');
  const futureHash=fileHash(newrestore),p=cp.spawnSync(oldBin,['--host','127.0.0.1','--port',String(ports[0]),'--db',newrestore,'--root',old],{cwd:old,windowsHide:true,encoding:'utf8',timeout:10000});assert(p.status!==0&&p.status!==null);assert.equal(fileHash(newrestore),futureHash);assert.equal(fileHash(oldBin),oldBinSHA);assert.equal(fileHash(oldDB),sourceSHA);assert.equal(fileHash(snapshot),snapshotSHA);pass('fixed V1.2 executable refuses schema5 before write; old source and restored database byte hashes unchanged');
  console.log(JSON.stringify({checks,fixture,report,oldBinSHA,sourceSHA,snapshotSHA,futureHash,mockCalls:calls},null,2))
 }finally{for(const p of [...children])await stop(p);await new Promise(r=>mock.close(r))}
})().catch(e=>{console.error('fixture',fixture,e);process.exitCode=1});
