import {fetchLocal} from './api.js';
export function partLabel(name){
 if(!name)return '整台设备';
 // Known human-readable aliases only, preserving the exact original GLB node name.
 const names={motor:'电机',pump:'泵',tank:'罐体',valve:'阀门',sensor:'传感器',body:'主体',impeller:'叶轮',fan:'风扇',compressor:'压缩机',pipe:'管路',inlet:'入口',outlet:'出口',shell:'外壳',skidframe:'底座机架',acidtank:'酸液罐',alkalitank:'碱液罐',hotwatertank:'热水罐',plateheatexchanger:'板式换热器',pumpset:'泵组',piping:'管路',valvegroup:'阀组',instruments:'仪表组',burner:'燃烧器',chimney:'烟囱',controlpanel:'控制柜',frame:'机架',platepack:'板片组合',tankbody:'罐体',jacket:'夹套',agitator:'搅拌器',manhole:'人孔',inletvalve:'进料阀',outletvalve:'出料阀',levelgauge:'液位计',tempprobe:'温度探头',pressuregauge:'压力表',legs:'支腿',platform:'平台',ladder:'梯子',panel:'仪表面板'};
 const normalized=name.toLowerCase();const tokens=normalized.split(/[_.-]+/);const match=Object.keys(names).find(k=>normalized===k||tokens.includes(k));
 return match?names[match]+' · '+name:name;
}
export function parseNodes(blob){
 // Parse only the bounded GLB JSON chunk, never execute model data or load external URIs.
 return (async()=>{
  if(blob.size<20||blob.size>32*1048576)throw Error('模型尺寸超出部件预览范围');
  const h=new DataView(await blob.slice(0,20).arrayBuffer());
  if(h.getUint32(0,true)!==0x46546c67||h.getUint32(4,true)!==2||h.getUint32(8,true)!==blob.size||h.getUint32(16,true)!==0x4e4f534a)throw Error('不是可读取的 GLB 2.0 模型');
  const len=h.getUint32(12,true);if(len<2||len>4*1048576||20+len>blob.size)throw Error('模型部件清单过大，无法读取');
  const gltf=JSON.parse(await blob.slice(20,20+len).text());
  const nodes=gltf.nodes||[];if(!Array.isArray(nodes)||nodes.length>20000)throw Error('模型部件数量超出预览范围');
  const scene=gltf.scenes?.[gltf.scene??0],roots=Array.isArray(scene?.nodes)?scene.nodes:[],reachable=new Set(),queue=roots.slice();
  for(let i=0;i<queue.length;i++){const n=queue[i];if(!Number.isInteger(n)||n<0||n>=nodes.length||reachable.has(n))continue;reachable.add(n);for(const child of Array.isArray(nodes[n]?.children)?nodes[n].children:[])queue.push(child)}
  const meshes=new Set(),parents=new Map(),named=new Map();
  for(const i of reachable){const n=nodes[i],name=n?.name;if(Number.isInteger(n?.mesh)&&n.mesh>=0&&n.mesh<(gltf.meshes||[]).length)meshes.add(i);
   if(typeof name==='string'&&name.trim()){named.set(name,(named.get(name)||0)+1)}
   for(const child of Array.isArray(n?.children)?n.children:[]){if(reachable.has(child)){if(!parents.has(child))parents.set(child,[]);parents.get(child).push(i)}}
  }
  const visible=new Set(meshes),pending=[...meshes];for(let i=0;i<pending.length;i++){for(const parent of parents.get(pending[i])||[]){if(!visible.has(parent)){visible.add(parent);pending.push(parent)}}}
  const names=[],ambiguous=new Set();let unavailableCount=0;
  for(const i of visible){const name=nodes[i]?.name;if(typeof name!=='string'||!name.trim()||Array.from(name).length>120||/[\u0000-\u001f\u007f-\u009f\ufffd]/u.test(name)){unavailableCount++;continue}if(named.get(name)>1){ambiguous.add(name);continue}names.push(name)}
  return {names,ambiguous:[...ambiguous],unavailableCount};
 })();
}
export async function modelParts(model,signal){
 if(!model) return {names:[],ambiguous:[],unavailableCount:0};
 const built=/^builtin:([a-z0-9-]+)$/.exec(model);
 let blob;
 if(built){
  const r=await fetch('/assets/glb/'+built[1]+'.glb',{credentials:'same-origin',redirect:'error',signal});
  if(!r.ok)throw Error('内置模型暂不可读取');
  const length=Number(r.headers.get('content-length'))||0;if(length>32*1048576)throw Error('模型太大');
  blob=await r.blob();
 }else{
  if(!/^[a-zA-Z0-9_-]{1,64}$/.test(model))throw Error('模型标识不可读取');
  blob=await fetchLocal('/api/studio/assets/'+encodeURIComponent(model),{blob:true,signal});
 }
 return parseNodes(blob);
}

// Exact node names only. A unique suffix is allowed solely for the packaged
// illustrative factory, using the same rule in preview and runtime.
const suffix=name=>String(name||'').toLowerCase().replace(/^[a-z]+\d+_/i,'');
export function buildPartIndex(names,ambiguousNames=[]){
 const exact=new Set(names),ambiguous=new Set(ambiguousNames),aliases=new Map();
 for(const n of [...exact,...ambiguous]){
  const key=suffix(n);
  aliases.set(key,aliases.has(key)||ambiguous.has(n)?null:n)
 }
 return {exact,ambiguous,aliases}
}
export function resolvePart(index,node,example=false){
 if(!node||index.ambiguous.has(node))return '';
 if(index.exact.has(node))return node;
 return example?index.aliases.get(suffix(node))||'':''
}

// Group by immutable model, retain only bounded warning samples. No node
// changes or raw acquisition keys leave the local editor.
export async function modelWarnings(tiles,example=false,signal){
 const groups=new Map();
 for(const tile of tiles){
  if(!tile.Points?.some(p=>p.Node))continue;
  const key=tile.Model||'';
  if(!groups.has(key))groups.set(key,[]);
  groups.get(key).push(tile)
 }
 if(!groups.size)return [];
 let lost=0,unknown=0;const examples=[],queue=[...groups],ctl=new AbortController();
 const abort=()=>ctl.abort();
 if(signal?.aborted)abort();else signal?.addEventListener('abort',abort,{once:true});
 const timer=setTimeout(abort,15000);
 async function inspect(){
  while(queue.length){
   const [model,objects]=queue.shift();
   try{
    if(ctl.signal.aborted)throw Error();
    const result=await modelParts(model,ctl.signal),index=buildPartIndex(result.names,result.ambiguous);
    for(const t of objects)for(const p of t.Points||[]){
     if(p.Node&&!resolvePart(index,p.Node,example)){
      lost++;
      if(examples.length<3)examples.push(t.Name+' / '+p.Name+' → '+p.Node)
     }
    }
   }catch{unknown+=objects.length}
  }
 }
 try{await Promise.all([inspect(),inspect()])}finally{clearTimeout(timer);signal?.removeEventListener('abort',abort)}
 const warnings=[];
 if(lost)warnings.push(lost+' 个点位的部件未匹配，告警仍保留，无法定位到对应部件。请在部件管理中重新关联。\n'+examples.join('\n'));
 if(unknown)warnings.push(unknown+' 个对象的模型暂无法核对，请检查部件绑定。');
 return warnings
}
export function bindingWarnings(tiles){
 const ids=new Map(),duplicates=new Set(),examples=[];
 for(const tile of tiles)for(const p of tile.Points||[]){
  if(p.Source!=='mqtt'||!p.SourceID||!p.Topic||!p.ClientID||!p.Group||!p.Key)continue;
  const key=JSON.stringify([p.SourceID,p.Topic,p.ClientID,p.Group,p.Key]);
  if(!ids.has(key)){ids.set(key,tile.Name+' / '+p.Name);continue}
  if(!duplicates.has(key)&&examples.length<3)examples.push(ids.get(key)+' ↔ '+tile.Name+' / '+p.Name);
  duplicates.add(key)
 }
 return duplicates.size?[duplicates.size+' 路 MQTT 信号重复绑定，告警将按绑定点位分别计数。请确认确实需要共用。\n'+examples.join('\n')]:[]
}
