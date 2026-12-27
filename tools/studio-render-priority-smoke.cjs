const {chromium}=require('playwright'),assert=require('node:assert/strict');
const base=process.env.STUDIO_URL||'http://127.0.0.1:18996';
(async()=>{
 const browser=await chromium.launch({headless:true,executablePath:process.env.STUDIO_CHROMIUM||undefined,args:['--use-angle=swiftshader','--enable-unsafe-swiftshader']});
 const page=await browser.newPage({viewport:{width:1440,height:900}}),errs=[];
 page.on('pageerror',e=>errs.push(e.message));
 try{
  await page.goto(base+'/api/health');await page.setContent('<style>body{margin:0}#scene{width:1200px;height:760px}</style><main id="scene"></main><p id="status"></p>');
  await page.addScriptTag({url:base+'/js/vendor/three.bundle.js'});await page.addScriptTag({url:base+'/js/studio-renderer.js'});
  const init=async(priorityIds)=>page.evaluate((priorityIds)=>{
   window.testPreview?.dispose();
   const host=document.querySelector('#scene'),status=document.querySelector('#status');
   const tiles=Array.from({length:110},(_,i)=>({ID:'d'+i,Name:'Device '+i,X:i%11*2,Z:Math.floor(i/11)*2,W:1,D:1,Kind:'equipment',Color:'#8a9696',Model:'builtin:agv',Rotation:0,ModelScale:1}));
   window.testPreview=StudioRenderer.createPreview(host,{status,page:'workshop',appearance:'panorama',tiles,unit:4,assets:[{ID:'builtin:agv',URL:'/assets/glb/agv.glb',Size:392468}],headers:()=>({}),priorityIds,onSelect:()=>{}});
  },priorityIds);
  const finished=()=>page.waitForFunction(()=>['ready','degraded'].includes(document.querySelector('#scene').dataset.renderMode),{},{timeout:60000});
  const metrics=()=>page.locator('#scene').evaluate(e=>({...e.dataset}));
  const checkBudget=m=>{assert(Number(m.renderModels)>0&&Number(m.renderModels)<=60);assert(Number(m.renderLabels)<=96);assert.equal(Number(m.renderModels)+Number(m.renderPlaceholders),110);assert(Number(m.renderTriangles)<=2000000);assert(Number(m.renderPixels)<=48*1024*1024)};
  await init([]);await finished();const baseline=await metrics();checkBudget(baseline);
  const originalOrder=JSON.parse(baseline.renderLoadedIds);
  assert(!originalOrder.includes('d109'),'far corner should not receive center-first budget');
  assert.equal(await page.evaluate(()=>testPreview.prioritize('d109')),'placeholder');
  assert(['model_budget','geometry_budget'].includes((await metrics()).renderPriorityReason));
  let announce,release;const started=new Promise(r=>announce=r),gate=new Promise(r=>release=r);
  await page.route('**/assets/glb/agv.glb',async route=>{announce();await gate;await route.continue()});
  await init(['d109','d108','not-in-scene']);await started;
  assert.equal(await page.evaluate(()=>testPreview.prioritize('d107')),'pending');
  assert.equal(await page.evaluate(()=>testPreview.focusTile('d107')),true);
  release();await finished();const priority=await metrics();checkBudget(priority);
  const ids=JSON.parse(priority.renderLoadedIds);
  assert.equal(ids[0],'d109','initial last-array route model should load first');
  assert.equal(ids[1],'d107','live selection during network fetch should load next');
  assert(ids.includes('d108'),'second route still prioritized');
  assert.equal(priority.renderPriorityLoaded,'3');assert.equal(priority.renderPriorityPending,'0');assert.equal(priority.renderPrioritySkipped,'0');
  assert.deepEqual(JSON.parse(priority.renderPriorityIds),['d107','d109','d108']);
  assert.equal(await page.evaluate(()=>testPreview.prioritize('d107')),'loaded');
  assert.equal(await page.evaluate(()=>testPreview.prioritize('not-in-scene')),'missing');
  await page.evaluate(()=>testPreview.dispose());assert.equal(await page.locator('#scene canvas').count(),0);
  assert.deepEqual(errs,[]);
  console.log(JSON.stringify({baseline:{...baseline,renderLoadedIds:originalOrder},prioritized:{...priority,renderLoadedIds:ids},pageErrors:errs},null,2));
 }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
