'use strict';
const fs=require('node:fs'),path=require('node:path'),os=require('node:os'),cp=require('node:child_process'),net=require('node:net'),crypto=require('node:crypto'),assert=require('node:assert/strict');
const root=path.resolve(__dirname,'..'),work=path.join(os.tmpdir(),'studio14-work','archive');fs.mkdirSync(work,{recursive:true});
const fixture=fs.mkdtempSync(path.join(work,'fixture-')),exe=process.env.STUDIO_ARCHIVE_EXE||path.join(root,'twin-platform.exe'),maint=process.env.STUDIO_ARCHIVE_MAINT||path.join(root,'studio-maint.exe'),ports=[19241,19242],bases=ports.map(p=>'http://127.0.0.1:'+p),children=new Set(),checks=[];
const admin='archive-fixture-admin-'+crypto.randomBytes(12).toString('hex'),viewer='archive-fixture-view-'+crypto.randomBytes(12).toString('hex'),auth={'X-Twin-Token':admin},view={'X-Twin-Token':viewer},sha=b=>crypto.createHash('sha256').update(b).digest('hex'),hashFile=p=>sha(fs.readFileSync(p)),delay=ms=>new Promise(r=>setTimeout(r,ms)),pass=s=>{checks.push(s);console.log('PASS '+s)};
function hashDBArtifacts(db){return Object.fromEntries([db,db+'-wal',db+'-shm'].filter(p=>fs.existsSync(p)).map(p=>[path.basename(p),hashFile(p)]))}
async function raw(b,p,m='GET',d,headers=auth){return fetch(b+p,{method:m,headers:{...headers,...(d===undefined?{}:{'Content-Type':Buffer.isBuffer(d)?'application/octet-stream':'application/json'})},...(d===undefined?{}:{body:Buffer.isBuffer(d)?d:JSON.stringify(d)}),redirect:'error',signal:AbortSignal.timeout(120000)})}
async function api(b,p,m='GET',d,headers=auth,want=200){const r=await raw(b,p,m,d,headers);assert.equal(r.status,want,p+' '+(await r.clone().text()).slice(0,600));return r.json()}
async function start(port,db){const sock=net.createServer();await new Promise((y,n)=>{sock.once('error',n);sock.listen(port,'127.0.0.1',y)});await new Promise(y=>sock.close(y));const fd=fs.openSync(path.join(fixture,'server-'+port+'-'+Date.now()+'.log'),'w'),p=cp.spawn(exe,['--host','127.0.0.1','--port',String(port),'--db',db,'--root',root],{cwd:root,windowsHide:true,env:{...process.env,TWIN_ADMIN_TOKEN:admin,TWIN_VIEW_TOKEN:viewer,TWIN_STUDIO_MODE:'production',TWIN_AI_ALLOW_LOOPBACK:'0',RENDER:''},stdio:['ignore',fd,fd]});children.add(p);fs.closeSync(fd);
 const b='http://127.0.0.1:'+port;for(let i=0;i<80;i++){if(p.exitCode!==null||p.signalCode!==null)throw Error('fixture exited');try{const h=await api(b,'/api/health','GET',undefined,{});assert.equal(h.studioVersion,'1.4.0');assert.equal(h.studioSchemaVersion,5);assert(h.databaseReady);await api(b,'/api/studio/factories');return p}catch(e){if(e.name==='AssertionError')throw e;await delay(100)}}throw Error('startup timeout')}
async function stop(p){if(!p||!children.has(p))return;children.delete(p);if(p.exitCode===null&&p.signalCode===null){p.kill();await new Promise(r=>{p.once('exit',r);setTimeout(r,5000).unref()})}}
function maintenance(verb,src,dst){const r=cp.spawnSync(maint,[verb,'--src',src,...(dst?['--out',dst]:[])],{cwd:root,windowsHide:true,encoding:'utf8'});assert.equal(r.status,0,r.stderr);return JSON.parse(r.stdout)}
(async()=>{try{
 const a=bases[0],b=bases[1],db=path.join(fixture,'source.db');let source=await start(ports[0],db);
 let f=(await api(a,'/api/studio/onboarding','POST',{Mode:'sample',Name:'SYNTHETIC ARCHIVE TEST ONLY',CellSize:10,RequestID:crypto.randomBytes(16).toString('hex')},auth,201)).Factory,id=f.ID;
 const glb=fs.readFileSync(path.join(root,'assets','glb','agv.glb')),asset=await api(a,'/api/studio/assets?kind=model&name=archive-fixture.glb','POST',glb,auth,201);
 f.Workshops[2].Devices[0].Model=asset.ID;f=await api(a,'/api/studio/factories/'+id,'PUT',f);
 const rel='/api/studio/releases/'+id,rr='/api/studio/runtime/'+id,vr='/api/studio/visit/'+id,vp='/api/studio/visit-config/'+id,pathA='/api/studio/release-archive/'+id;
 for(let i=0;i<40;i++){const h=await api(a,rel,'POST',{Action:'publish',ExpectedRevision:f.Revision,ExpectedGeneration:i});assert.equal(h.ActiveVersion,i+1)}
 await api(a,rel,'POST',{Action:'publish',ExpectedRevision:f.Revision,ExpectedGeneration:40},auth,409);
 const h=await api(a,rel,'POST',{Action:'rollback',ExpectedGeneration:40,Version:17});
 let cfg=await api(a,vp);cfg=await api(a,vp,'PUT',{...cfg.Config,ReleaseVersion:h.ActiveVersion,ReleaseGeneration:h.Generation});
 await api(a,vp+'/publish','POST',{Revision:cfg.Config.Revision,ReleaseVersion:h.ActiveVersion,ReleaseGeneration:h.Generation,ApproveAssets:true});
 const oldRun=await api(a,rr,'GET',undefined,view),oldVisit=await api(a,vr,'GET',undefined,{});
 await api(a,pathA,'GET',undefined,view,403);
 const st=await api(a,pathA);assert.equal(st.ReleaseCount,40);assert.deepEqual(st.Protected.map(x=>x.Version).sort((a,b)=>a-b),[17,39,40]);
 const req={ExpectedRevision:f.Revision,ExpectedGeneration:h.Generation,Versions:[1]};
 for(const v of [17,39,40])await api(a,pathA+'/preview','POST',{...req,Versions:[v]},auth,409);
 const pv=await api(a,pathA+'/preview','POST',req);assert.equal(pv.FreedVersions,1);assert(pv.FreedBytes>0);assert(!fs.existsSync(path.join(fixture,'release-archives')));pass('actual full 40 history refused publish; recovery-admin-only preview protects active/latest/fallback and performs no filesystem write');
 await api(a,pathA+'/commit','POST',{...req,PreviewHash:pv.PreviewHash},auth,400);
 await api(a,pathA+'/commit','POST',{...req,PreviewHash:pv.PreviewHash,ConfirmBackup:true,Path:'C:/not-a-fixture.db'},auth,400);
 await api(a,pathA+'/commit','POST',{...req,PreviewHash:'0'.repeat(64),ConfirmBackup:true},auth,409);
 const result=await api(a,pathA+'/commit','POST',{...req,PreviewHash:pv.PreviewHash,ConfirmBackup:true}),ar=result.Archive;
 assert.equal(result.State.ReleaseCount,39);assert.equal(ar.RecoveryPath,path.join(fixture,'release-archives',ar.ArchiveID+'.db'));assert.equal(hashFile(ar.RecoveryPath),ar.SHA256);assert.equal(fs.statSync(ar.RecoveryPath).size,ar.Bytes);
 const mf=JSON.parse(fs.readFileSync(ar.ManifestPath,'utf8'));assert(mf.ContainsFullInstanceDatabase&&mf.ContainsPrivateDataAndPasswordHashes);assert.equal(mf.Archive.SHA256,ar.SHA256);assert(mf.Assets.some(x=>x.ID===asset.ID&&x.SHA256===sha(glb)));assert(mf.Assets.some(x=>x.ID.startsWith('builtin:')));
 const report=maintenance('verify',ar.RecoveryPath);assert.equal(report.Integrity,'ok');assert.equal(report.StudioSchemaVersion,5);assert.equal(report.Counts.studio_releases,40);
 assert.deepEqual(await api(a,rr,'GET',undefined,view),oldRun);assert.deepEqual(await api(a,vr,'GET',undefined,{}),oldVisit);assert.equal((await raw(a,'/'+ar.RelativePath,'GET',undefined,{})).status,404);
 await api(a,rel,'POST',{Action:'rollback',ExpectedGeneration:h.Generation,Version:1,ConfirmVisitInvalidation:true},auth,404);
 await api(a,pathA+'/commit','POST',{...req,PreviewHash:pv.PreviewHash,ConfirmBackup:true},auth,409);pass('verified private SQLite backup+manifest, exact asset SHA, archive removes only selected history; active and approved visitor unchanged, archive not publicly served nor active rollback target');
 const next=await api(a,rel,'POST',{Action:'publish',ExpectedRevision:f.Revision,ExpectedGeneration:h.Generation,ConfirmVisitInvalidation:true});assert.equal(next.ActiveVersion,41);assert.equal((await api(a,pathA)).ReleaseCount,40);pass('40→39 archive→V41 publish, no version reuse and normal permission confirmation');
 await stop(source);source=null;const sourceHash=hashFile(db),sourceArtifacts=hashDBArtifacts(db),archiveHash=hashFile(ar.RecoveryPath),manifestHash=hashFile(ar.ManifestPath);
 const restoredDir=path.join(fixture,'recovered');fs.mkdirSync(restoredDir);const restoredDB=path.join(restoredDir,'restored.db');const restored=maintenance('restore',ar.RecoveryPath,restoredDB);assert.equal(restored.Counts.studio_releases,40);
 const recovered=await start(ports[1],restoredDB);
 assert.deepEqual(await api(b,rr,'GET',undefined,view),oldRun);assert.deepEqual(await api(b,vr,'GET',undefined,{}),oldVisit);
 const route=oldRun.Assets.find(x=>x.ID===asset.ID).URL,real=await raw(b,route,'GET',undefined,view);assert.equal(real.status,200);assert.equal(sha(Buffer.from(await real.arrayBuffer())),sha(glb));
 // Recovered old versions still use ordinary rollback and guest reapproval,
 // not automatic exposure of the archived version.
 await api(b,rel,'POST',{Action:'rollback',ExpectedGeneration:h.Generation,Version:1},auth,409);
 const recoveredHead=await api(b,rel,'POST',{Action:'rollback',ExpectedGeneration:h.Generation,Version:1,ConfirmVisitInvalidation:true});assert.equal(recoveredHead.ActiveVersion,1);
 assert.equal((await raw(b,vr,'GET',undefined,{})).status,404);
 await stop(recovered);assert.equal(hashFile(db),sourceHash);assert.deepEqual(hashDBArtifacts(db),sourceArtifacts);assert.equal(hashFile(ar.RecoveryPath),archiveHash);assert.equal(hashFile(ar.ManifestPath),manifestHash);
 pass('actual studio-maint verify/restore to independent new DB after source stopped; old V1 requires explicit normal rollback with guest invalidation; source/archive SHA unchanged');
 fs.writeFileSync(path.join(fixture,'result.json'),JSON.stringify({checks,fixture,archiveID:ar.ArchiveID,archiveHash,manifestHash,report,sourceHash,sourceArtifacts,version41:next.ActiveVersion},null,2));console.log(fs.readFileSync(path.join(fixture,'result.json'),'utf8'))
 }finally{for(const p of [...children])await stop(p)}})().catch(e=>{console.error('fixture',fixture,e);process.exitCode=1});
