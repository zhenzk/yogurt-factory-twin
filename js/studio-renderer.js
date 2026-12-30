(()=>{'use strict';const budgets=Object.freeze({models:60,distinctModels:20,labels:96,connections:256,sourceBytes:48*1048576,modelBytes:24*1048576,textureBytes:8*1048576,sourceAccessors:3000000,decodedPixels:48*1024*1024,sceneMeshes:1200,sceneTriangles:2000000,externalTextures:12});
function modelImagePixels(bytes){if(bytes.length>=24&&bytes[0]===137&&bytes[1]===80&&bytes[2]===78&&bytes[3]===71){const dv=new DataView(bytes.buffer,bytes.byteOffset,bytes.byteLength),w=dv.getUint32(16),h=dv.getUint32(20);if(w>0&&h>0&&w<=4096&&h<=4096)return w*h}
 if(bytes.length>4&&bytes[0]===255&&bytes[1]===216){let i=2;while(i+4<bytes.length){if(bytes[i++]!==255)break;while(bytes[i]===255)i++;const mark=bytes[i++];if(mark===217||mark===218)break;if(mark===1||(mark>=208&&mark<=215))continue;const n=bytes[i]*256+bytes[i+1];if(n<2||i+n>bytes.length)break;if([192,193,194,195,197,198,199,201,202,203,205,206,207].includes(mark)&&n>=7){const h=bytes[i+3]*256+bytes[i+4],w=bytes[i+5]*256+bytes[i+6];if(w>0&&h>0&&w<=4096&&h<=4096)return w*h}i+=n}}
 throw Error('贴图尺寸或格式超出预览预算')}
// Bind only the original, reachable glTF node names; GLTFLoader's display
// name may be sanitized, suffixed, or generated from a mesh primitive.
function stampPartNames(gltf){const json=gltf.parser?.json,associations=gltf.parser?.associations;gltf.scene.traverse(o=>{const index=associations?.get(o)?.nodes,name=Number.isInteger(index)?json?.nodes?.[index]?.name:null;o.userData.studioOriginalPartName=typeof name==='string'&&name.length?name:null})}
function analyseParts(T,root){root.updateMatrixWorld(true);const nodes=[];root.traverse(n=>nodes.push(n));const counts=new Map(),meshCounts=new Map(),raw=n=>n.userData?.studioOriginalPartName;
 for(const n of nodes){const name=raw(n);if(name)counts.set(name,(counts.get(name)||0)+1)}
 for(let i=nodes.length-1;i>=0;i--){const n=nodes[i],own=n.isMesh&&n.geometry?.attributes?.position?.count>0?1:0;meshCounts.set(n,own+n.children.reduce((sum,c)=>sum+(meshCounts.get(c)||0),0))}
 const validName=n=>typeof n==='string'&&!!n.trim()&&Array.from(n).length<=120&&!/[\u0000-\u001f\u007f-\u009f\ufffd]/u.test(n);
 const usable=n=>n!==root&&validName(raw(n))&&counts.get(raw(n))===1&&(meshCounts.get(n)||0)>0;
 const ambiguous=[...counts].filter(([,k])=>k>1).map(([name])=>name);
 const parts=nodes.filter(usable).map(n=>({name:raw(n),node:n,box:new T.Box3().setFromObject(n)})).filter(p=>!p.box.isEmpty());
 const byNode=new Map(parts.map(p=>[p.node,p])),totalMeshes=meshCounts.get(root)||0;
 // Skip whole-assembly shells before choosing the highest real named branches.
 // Each chosen branch owns its descendants; it can never also move a child.
 const partitions=[];const split=n=>{const children=n.children.filter(c=>(meshCounts.get(c)||0)>0);
  if(n!==root&&byNode.has(n)&&meshCounts.get(n)<totalMeshes){partitions.push(byNode.get(n));return}
  for(const c of children)split(c)
 };
 if(totalMeshes>1)split(root);
 const allBox=new T.Box3().setFromObject(root),allCenter=allBox.getCenter(new T.Vector3()),span=Math.max(...allBox.getSize(new T.Vector3()).toArray());
 const moves=partitions.map((p,i)=>{const c=p.box.getCenter(new T.Vector3()),parent=p.node.parent||root,dir=c.clone().sub(allCenter);dir.y*=.45;if(dir.lengthSq()<1e-8)dir.set(Math.cos(i*2.399963),.12,Math.sin(i*2.399963));dir.normalize().multiplyScalar(span*.24);const delta=parent.worldToLocal(c.clone().add(dir)).sub(parent.worldToLocal(c.clone()));return{...p,origin:p.node.position.clone(),delta}}).filter(p=>[p.delta.x,p.delta.y,p.delta.z].every(Number.isFinite)&&p.delta.lengthSq()>1e-12);
 const canExplode=moves.length>=2&&Number.isFinite(span)&&span>0;
 return{parts,byNode,moves:canExplode?moves:[],info:{status:'ready',canExplode,explodableCount:canExplode?moves.length:0,ambiguous,mode:canExplode?'separable':parts.length?'named-only':'unavailable'}}}
function modelMeta(ab){const u=new Uint8Array(ab),v=new DataView(ab);if(u.length<20||v.getUint32(0,true)!==0x46546c67||v.getUint32(4,true)!==2||v.getUint32(8,true)!==u.length)throw Error('GLB无效');const n=v.getUint32(12,true);if(n<2||n>4*1048576||20+n>u.length||v.getUint32(16,true)!==0x4e4f534a)throw Error('GLB元数据超限');const d=JSON.parse(new TextDecoder().decode(u.subarray(20,20+n)));let accessors=0,pixels=0;for(const a of d.accessors||[]){const c=a.count;if(!Number.isSafeInteger(c)||c<0)throw Error('访问器无效');accessors+=c}
 if((d.images||[]).length){const off=20+n;if(off+8>u.length||v.getUint32(off+4,true)!==0x004e4942)throw Error('GLB贴图区块无效');for(const img of d.images){const bv=d.bufferViews?.[img.bufferView];if(!bv||img.uri)throw Error('GLB外链贴图不可用');const start=off+8+(bv.byteOffset||0),end=start+bv.byteLength;if(!Number.isSafeInteger(start)||!Number.isSafeInteger(end)||start<off+8||end>u.length||end<=start)throw Error('贴图引用越界');pixels+=modelImagePixels(u.subarray(start,end))}}
 return{accessors,pixels}}
async function boundedBuffer(res,limit){const len=Number(res.headers.get('content-length'));if(Number.isFinite(len)&&len>limit){await res.body?.cancel();throw Error('资源字节预算不足')}if(!res.body?.getReader){const a=await res.arrayBuffer();if(a.byteLength>limit)throw Error('资源字节超限');return a}const reader=res.body.getReader(),parts=[];let bytes=0;try{for(;;){const {done,value}=await reader.read();if(done)break;bytes+=value.byteLength;if(bytes>limit){await reader.cancel();throw Error('资源字节超限')}parts.push(value)}const all=new Uint8Array(bytes);let pos=0;for(const p of parts){all.set(p,pos);pos+=p.byteLength}return all.buffer}finally{reader.releaseLock()}}
function geometryCost(obj){let meshes=0,triangles=0;obj.traverse(x=>{if(x.isMesh&&x.geometry){meshes++;const g=x.geometry;triangles+=Math.ceil((g.index?.count||g.attributes?.position?.count||0)/3)*(x.isInstancedMesh?Math.max(1,x.count||1):1)}});return{meshes,triangles}}
function panoramaFrame(T,camera,spanX,spanZ,cx,cz,height,isFactory,minY=0){
 const vf=camera.fov*Math.PI/180,hf=2*Math.atan(Math.tan(vf/2)*camera.aspect),radius=Math.hypot(spanX*.5,spanZ*.5,height*.5),dir=new T.Vector3(.82,isFactory?1.05:.8,1.03).normalize(),target=new T.Vector3(cx,minY+height*.35,cz);
 let dist=Math.max(4,radius/Math.sin(Math.min(vf,hf)/2)*1.03);const corners=[];
 for(const x of [cx-spanX/2,cx+spanX/2])for(const z of [cz-spanZ/2,cz+spanZ/2])for(const y of [minY,minY+height])corners.push(new T.Vector3(x,y,z));
 for(let i=0;i<3;i++){
  camera.position.copy(target).addScaledVector(dir,dist);camera.lookAt(target);camera.updateMatrixWorld();
  const pts=corners.map(v=>v.clone().project(camera)),left=Math.min(...pts.map(v=>v.x)),right=Math.max(...pts.map(v=>v.x)),bottom=Math.min(...pts.map(v=>v.y)),top=Math.max(...pts.map(v=>v.y));
  const factor=Math.max((right-left)/1.68,(top-bottom)/1.68);if(!Number.isFinite(factor)||factor<=0)break;
  const mx=(left+right)/2,my=(top+bottom)/2,rx=new T.Vector3(1,0,0).applyQuaternion(camera.quaternion),uy=new T.Vector3(0,1,0).applyQuaternion(camera.quaternion);
  target.addScaledVector(rx,mx*dist*Math.tan(hf/2));target.addScaledVector(uy,my*dist*Math.tan(vf/2));dist=Math.max(3,dist*Math.max(.6,Math.min(1.5,factor)));
 }
 camera.position.copy(target).addScaledVector(dir,dist);camera.lookAt(target);camera.near=Math.max(.05,dist/20000);camera.far=Math.max(1000,dist*5);camera.updateProjectionMatrix();camera.updateMatrixWorld();return target;
}
// Dashboard framing uses the real projected geometry and billboard labels,
 // while the renderer still occupies the full viewport. Insets are only the
 // measured overlay occlusion, never a CSS crop or an artificial model scale.
function dashboardInsets(value,w,h){const active=value?.active===true,n=(v,max)=>Number.isFinite(v)?Math.max(0,Math.min(max*.82,v)):0;let left=active?n(value.left,w):0,right=active?n(value.right,w):0,top=active?n(value.top,h):0,bottom=active?n(value.bottom,h):0;
 if(left+right>w*.76){const f=w*.76/(left+right);left*=f;right*=f}if(top+bottom>h*.78){const f=h*.78/(top+bottom);top*=f;bottom*=f}
 const pad=Math.min(22,Math.max(6,Math.min(w-left-right,h-top-bottom)*.045)),view=value?.view==='full'?'full':'subject',obstacles=Array.isArray(value?.obstacles)?value.obstacles.slice(0,32).filter(a=>Array.isArray(a)&&a.length===4&&a.every(Number.isFinite)).map(a=>[Math.max(0,Math.min(w,a[0])),Math.max(0,Math.min(h,a[1])),Math.max(0,Math.min(w,a[2])),Math.max(0,Math.min(h,a[3]))]).filter(a=>a[2]-a[0]>1&&a[3]-a[1]>1):[];obstacles.sort((a,b)=>a[0]-b[0]||a[1]-b[1]||a[2]-b[2]||a[3]-b[3]);return{active,left,right,top,bottom,view,obstacles,rect:[left+pad,top+pad,w-right-pad,h-bottom-pad]}}
 // Candidate free rectangles: an obstacle crossing an X interval excludes its
 // Y span. Enumerate bounded obstacle edges, merge occupied spans, then score
 // the remaining rectangles by the actual model/label viewing aspect ratio.
 // This finds usable shorter-card corners/under-card space without cropping
 // the canvas or assuming all left/right columns extend to the bottom.
 function dashboardFreeRect(T,points,billboards,insets,w,h,isFactory){
  const obs=insets.obstacles;if(insets.view!=='subject'||!obs.length)return insets.rect;
  const dir=new T.Vector3(.82,isFactory?1.05:.8,1.03).normalize(),rx=new T.Vector3(dir.z,0,-dir.x).normalize(),uy=new T.Vector3().crossVectors(dir,rx).normalize();
  let mnX=Infinity,mxX=-Infinity,mnY=Infinity,mxY=-Infinity;
  const bound=(p,sx=0,sy=0)=>{const x=p.dot(rx),y=p.dot(uy);mnX=Math.min(mnX,x-sx);mxX=Math.max(mxX,x+sx);mnY=Math.min(mnY,y-sy);mxY=Math.max(mxY,y+sy)};
  for(const p of points)bound(p);for(const b of billboards)if(b.visible)bound(b.position,b.scale.x*.5,b.scale.y*.5);
  const ratio=Math.max(.18,Math.min(5,Math.max(.01,mxX-mnX)/Math.max(.01,mxY-mnY))),edge=Math.min(20,Math.max(6,Math.min(w,h)*.023)),xs=[...new Set([edge,w-edge,...obs.flatMap(o=>[Math.max(edge,Math.min(w-edge,o[0])),Math.max(edge,Math.min(w-edge,o[2]))])])].sort((a,b)=>a-b);
  let best=null,bestScore=0;
  const candidate=(l,t,r,b)=>{const inset=Math.min(12,Math.max(4,Math.min(r-l,b-t)*.025)),a=[l+inset,t+inset,r-inset,b-inset],ww=a[2]-a[0],hh=a[3]-a[1];if(ww<48||hh<40)return;const modelWidth=Math.min(ww,hh*ratio),modelHeight=modelWidth/ratio,cx=(a[0]+a[2])/2/w,cy=(a[1]+a[3])/2/h;
   // Prefer useful coverage first; near-equal choices favor centered,
   // slightly elevated composition, leaving some foreground road context.
   const score=modelWidth*modelHeight*(1-.075*Math.abs(cx-.5)-.055*Math.abs(cy-.43));if(score>bestScore){bestScore=score;best=a}};
  for(let i=0;i<xs.length-1;i++)for(let j=i+1;j<xs.length;j++){const l=xs[i],r=xs[j];if(r-l<64)continue;const ys=obs.filter(o=>o[0]<r&&o[2]>l).map(o=>[Math.max(edge,o[1]),Math.min(h-edge,o[3])]).filter(a=>a[1]>a[0]).sort((a,b)=>a[0]-b[0]);let end=edge;for(const [t,b] of ys){if(t>end)candidate(l,end,r,t);end=Math.max(end,b)}if(end<h-edge)candidate(l,end,r,h-edge)}
  return best||insets.rect
 }
function dashboardCameraFrame(T,camera,points,billboards,insets,w,h,isFactory,scenic=[]){
 const usable=points.filter(v=>[v.x,v.y,v.z].every(Number.isFinite));if(!usable.length)return null;const b=new T.Box3().setFromPoints(usable),center=b.getCenter(new T.Vector3()),size=b.getSize(new T.Vector3()),radius=Math.max(1,size.length()/2),dir=new T.Vector3(.82,isFactory?1.05:.8,1.03).normalize(),target=center.clone();
 const [x0,y0,x1,y1]=insets.rect,L=2*x0/w-1,R=2*x1/w-1,B=1-2*y1/h,U=1-2*y0/h,sw=Math.max(.08,R-L),sh=Math.max(.08,U-B),wantedX=(L+R)/2,wantedY=(B+U)/2;
 const tanV=Math.tan(camera.fov*Math.PI/360),tanH=tanV*camera.aspect,effTan=Math.max(.001,Math.min(tanH*sw/2,tanV*sh/2));let dist=Math.max(3,radius/effTan*1.18);
 function apply(){camera.position.copy(target).addScaledVector(dir,dist);camera.lookAt(target);camera.near=Math.max(.02,dist/100);camera.far=Math.max(1000,dist*6);camera.updateProjectionMatrix();camera.updateMatrixWorld()}
 function bounds(){const rx=new T.Vector3(1,0,0).applyQuaternion(camera.quaternion),uy=new T.Vector3(0,1,0).applyQuaternion(camera.quaternion),tmp=usable.slice();
  for(const s of billboards){if(!s.visible)continue;for(const sx of[-1,1])for(const sy of[-1,1])tmp.push(s.position.clone().addScaledVector(rx,s.scale.x*.5*sx).addScaledVector(uy,s.scale.y*.5*sy))}
  let l=Infinity,r=-Infinity,d=Infinity,u=-Infinity;for(const p of tmp){const v=p.clone().project(camera);if(!Number.isFinite(v.x+v.y+v.z))continue;l=Math.min(l,v.x);r=Math.max(r,v.x);d=Math.min(d,v.y);u=Math.max(u,v.y)}
  return{l,r,d,u,rx,uy}
 }
 for(let i=0;i<9;i++){apply();const {l,r,d,u,rx,uy}=bounds(),factor=Math.max((r-l)/sw,(u-d)/sh),dx=(l+r)/2-wantedX,dy=(d+u)/2-wantedY;if(!Number.isFinite(factor+dx+dy)||factor<=0)break;target.addScaledVector(rx,dx*dist*tanH);target.addScaledVector(uy,dy*dist*tanV);dist=Math.max(3,dist*Math.max(.62,Math.min(2.1,factor*1.012)));if(i>3&&Math.abs(dx)+Math.abs(dy)<.002&&Math.abs(factor-1)<.015)break}
 // A final conservative expansion handles perspective shift at asymmetric edges.
 for(let i=0;i<3;i++){apply();const {l,r,d,u,rx,uy}=bounds(),factor=Math.max((r-l)/sw,(u-d)/sh),dx=(l+r)/2-wantedX,dy=(d+u)/2-wantedY;if(!Number.isFinite(factor+dx+dy))break;if(Math.abs(dx)+Math.abs(dy)<.001&&factor<=1.001)break;target.addScaledVector(rx,dx*dist*tanH);target.addScaledVector(uy,dy*dist*tanV);if(factor>1)dist*=factor*1.02}
 // Scenic slab may extend under the translucent panels, but its visible edge
 // should remain inside the whole canvas. Do not include it in the central
 // key-object safe box or refit it during intentional object focus.
 const sceneBounds=()=>{let l=Infinity,r=-Infinity,d=Infinity,u=-Infinity;for(const p of scenic){const v=p.clone().project(camera);if(!Number.isFinite(v.x+v.y+v.z))continue;l=Math.min(l,v.x);r=Math.max(r,v.x);d=Math.min(d,v.y);u=Math.max(u,v.y)}return{l,r,d,u}};
 if(scenic.length&&insets.view!=='subject'){const mx=1-12/w,my=1-12/h;for(let i=0;i<8;i++){apply();const a=sceneBounds(),p=bounds(),factor=Math.max(Math.abs(a.l)/mx,Math.abs(a.r)/mx,Math.abs(a.d)/my,Math.abs(a.u)/my);if(!Number.isFinite(factor)||factor<=1.005)break;dist*=Math.min(1.6,Math.max(1.025,factor*1.02));
  // Keep the key objects centered in their safe rectangle as we expand.
  apply();const q=bounds(),dx=(q.l+q.r)/2-wantedX,dy=(q.d+q.u)/2-wantedY;if(Number.isFinite(dx+dy))target.addScaledVector(q.rx,dx*dist*tanH).addScaledVector(q.uy,dy*dist*tanV);
 }}
 apply();const p=bounds(),a=scenic.length?sceneBounds():null,toPixels=q=>[(q.l+1)*w/2,(1-q.u)*h/2,(q.r+1)*w/2,(1-q.d)*h/2];return{target,projected:toPixels(p),scenic:a?toPixels(a):null}
}
const dashboardPalettes=Object.freeze({
 industrial:{base:'#081b27',halo:'#214958',edge:'#0a202b',grid:'#70b9c70b',shadow:'#001018'},
 dark:{base:'#10172c',halo:'#263e62',edge:'#111c33',grid:'#7aa3dc0a',shadow:'#050b18'},
 light:{base:'#dce8ef',halo:'#f2f8fa',edge:'#c9dae4',grid:'#57839711',shadow:'#345b70'}
});
// Shared procedural geometry. Normal previews supply scene join/elevation data;
// thumbnail previews use the same actual geometry for one standalone template.
function buildAreaDecor(T,t,w,d,{outdoor=false,boundaryJoints=new Map(),linearJoints=new Map(),occupation=()=>0,elevation=()=>0,supportOnRoad=()=>false}={}){
  const g=new T.Group(),mat=c=>new T.MeshStandardMaterial({color:c,roughness:.8,metalness:.15});
  const box=(bw,bh,bd,c,x=0,y=0,z=0)=>{const m=new T.Mesh(new T.BoxGeometry(bw,bh,bd),mat(c));m.position.set(x,y,z);g.add(m);return m};
  const cyl=(rt,rb,h,c,x=0,y=0,z=0,seg=14)=>{const m=new T.Mesh(new T.CylinderGeometry(rt,rb,h,seg),mat(c));m.position.set(x,y,z);g.add(m);return m};
  const kind=t.AreaKind;
  // High-value detail uses flat strips and bounded instancing rather than
  // hundreds of independent meshes. Only explicit new environment presets.
  if(outdoor&&t.Flat&&!t.Texture&&!t.CustomMaterial&&['road','parking','green'].includes(kind)){
   box(w,.045,d,t.Color||(kind==='green'?'#739177':kind==='road'?'#596366':'#6b7475'),0,.0225,0);
   if(kind!=='green'){
    const alongX=w>=d,long=Math.max(w,d),short=Math.min(w,d),positions=[];
    if(kind==='road'&&short>=2&&long>=4){const n=Math.min(48,Math.floor(long/4));for(let i=0;i<n;i++){const a=-long/2+long*(i+.5)/n;positions.push([alongX?a:0,.05,alongX?0:a])}}
    if(kind==='parking'&&short>=4&&long>=6){const n=Math.min(32,Math.floor(long/2.7));for(let i=1;i<n;i++){const a=-long/2+long*i/n;positions.push([alongX?a:short*.24,.05,alongX?-short*.24:a])}}
    if(positions.length){const dash=kind==='road'?Math.min(2,long/positions.length*.55):Math.min(4.6,short*.45),width=.105;
     const markGeometry=new T.BoxGeometry(alongX?(kind==='road'?dash:width):(kind==='road'?width:dash),.009,alongX?(kind==='road'?width:dash):(kind==='road'?dash:width)),
     marks=new T.InstancedMesh(markGeometry,mat('#e1e0ce'),positions.length),tmp=new T.Matrix4();positions.forEach(([x,y,z],i)=>marks.setMatrixAt(i,tmp.makeTranslation(x,y,z)));marks.instanceMatrix.needsUpdate=true;marks.computeBoundingBox();marks.computeBoundingSphere();g.add(marks)}
   }
  }else if(kind==='fence'||kind==='wall'){const h=kind==='wall'?2.2:1.6,long=Math.max(w,d),short=Math.min(w,d),alongX=w>=d,joint=boundaryJoints.get(String(t.ID));
    if(kind==='wall'){const thick=Math.min(short,.35);box(alongX?w:thick,h,alongX?thick:d,t.Color,0,h/2,0).userData.studioTextureSurface=true;
      for(const sign of [-1,1]){const cap=joint?.get(sign)?.cap;if(cap){const a=sign*long/2,capHeight=h+.025;cyl(cap,cap,capHeight,t.Color,alongX?a:0,capHeight/2,alongX?0:a,16).userData.studioTextureSurface=true}}}
    else{const n=Math.min(256,Math.max(2,Math.round(long/2))),post=Math.min(short,.12),rail=Math.min(short,.06),points=[];
      for(let i=0;i<=n;i++){const sign=i===0?-1:i===n?1:0;if(sign&&joint?.get(sign)?.omit)continue;const a=-long/2+long*i/n;points.push([alongX?a:0,h/2,alongX?0:a])}
      if(points.length){const posts=new T.InstancedMesh(new T.BoxGeometry(post,h,post),mat('#6d7a80'),points.length),tmp=new T.Matrix4();points.forEach(([x,y,z],i)=>posts.setMatrixAt(i,tmp.makeTranslation(x,y,z)));posts.instanceMatrix.needsUpdate=true;posts.computeBoundingBox();posts.computeBoundingSphere();g.add(posts)}
      for(const ry of [h*.45,h*.9])box(alongX?w:rail,.07,alongX?rail:d,'#8b979d',0,ry,0)}}
  else if(kind==='gate'){const alongX=w>=d,span=(alongX?w:d)/2-.4;
    for(const sgn of [-1,1])box(.5,3.4,.5,'#7d8a91',alongX?sgn*span:0,1.7,alongX?0:sgn*span);
    box(alongX?w:.4,.5,alongX?.4:d,'#5d6d75',0,3.5,0);
    box(alongX?w*.92:.12,1.1,alongX?.12:d*.92,'#93a3ab',0,.75,0)}
  else if(kind==='lamp'){cyl(.07,.09,5,'#5d6d75',0,2.5,0,8);box(1.1,.12,.12,'#5d6d75',.5,5,0);box(.55,.16,.3,outdoor?'#d6ddd9':'#e8d98a',1,4.92,0);if(outdoor){cyl(.22,.28,.13,'#8d9692',0,.065,0,10);box(.42,.035,.22,'#ece7d5',1,4.825,0)}}
  else if(kind==='tree'){cyl(.14,.2,1.8,'#6b5540',0,.9,0,8);const c1=new T.Mesh(new T.SphereGeometry(Math.max(.9,Math.min(w,d)*.42),12,10),mat('#4e7a4a'));c1.position.y=2.9;g.add(c1);const c2=new T.Mesh(new T.SphereGeometry(Math.max(.6,Math.min(w,d)*.3),12,10),mat('#5d8a55'));c2.position.set(.5,3.7,.3);g.add(c2)}
  else if(kind==='pool'){box(w,.25,d,'#9aa4a8',0,.12,0).userData.studioTextureSurface=true;box(w*.92,.3,d*.92,'#4a7d96',0,.16,0)}
  else if(kind==='chimney'){const h=Math.max(10,Math.min(w,d)*4);cyl(Math.min(w,d)*.22,Math.min(w,d)*.34,h,'#9a8d84',0,h/2,0,18);cyl(Math.min(w,d)*.26,Math.min(w,d)*.26,.8,'#b05548',0,h-.4,0,18)}
else if(kind==='solar'||kind==='solarcarport'){const rows=kind==='solar'?Math.max(1,Math.round(d/4)):1,cols=Math.max(1,Math.round(w/5)),ph=kind==='solar'?1.1:3.2;
    for(let rI=0;rI<rows;rI++)for(let cI=0;cI<cols;cI++){const px=-w/2+w*(cI+.5)/cols,pz=rows===1?0:-d/2+d*(rI+.5)/rows,pw=w/cols*.92,pd=kind==='solar'?Math.min(3.4,d/rows*.9):d*.92;
      const panel=box(pw,.08,pd,'#2e5f8a',px,ph,pz);panel.rotation.x=-.32;
      const grid=box(pw*.98,.02,pd*.06,'#9fc6e8',px,ph+pd*.16,pz-pd*.42);grid.rotation.x=-.32;
      box(.12,ph,.12,'#7d8a91',px-pw*.4,ph/2,pz+pd*.3);box(.12,ph,.12,'#7d8a91',px+pw*.4,ph/2,pz+pd*.3)}}
  else if(kind==='windturbine'){const h=16;cyl(.35,.7,h,'#d5dde0',0,h/2,0,12);box(.8,.8,2.2,'#e5ecee',0,h,-.4);
    for(let i=0;i<3;i++){const blade=box(.28,6.4,.08,'#eef3f5',0,h+3.2,.85);const holder=new T.Group();holder.position.set(0,h,.85);blade.position.set(0,3.2,0);g.remove(blade);holder.add(blade);holder.rotation.z=i*Math.PI*2/3;g.add(holder)}
    cyl(.45,.45,.7,'#c8d2d6',0,h,.85,12).rotation.x=Math.PI/2}
  else if(kind==='coolingtower'){const r=Math.min(w,d)/2;cyl(r*.72,r,7,'#b9c6cb',0,3.5,0,22);cyl(r*.78,r*.74,.7,'#8a9aa1',0,7.2,0,22);cyl(r*.55,r*.55,.25,'#5d737d',0,7.1,0,22);
    for(let i=0;i<4;i++){const a=i*Math.PI/2;box(.5,1.6,.5,'#7d8a91',Math.cos(a)*r*.8,.8,Math.sin(a)*r*.8)}}
  else if(kind==='wastewater'){box(w,.3,d,'#8a9a92',0,.15,0);const n=Math.max(2,Math.round(w/9));
    for(let i=0;i<n;i++){const px=-w/2+w*(i+.5)/n,r=Math.min(d*.36,w/n*.4);cyl(r,r,.9,'#c9d6cf',px,.45,0,24);cyl(r*.92,r*.92,.2,'#5d8577',px,.95,0,24);cyl(.3,.3,1.3,'#e6eeea',px,.65,0,10);const br=box(r*1.9,.14,.5,'#e6eeea',px,1.15,0);br.rotation.y=i*.7}}
  else if(kind==='substation'){box(w,.18,d,'#6d767c',0,.09,0);const n=Math.max(1,Math.round(w/8));
    for(let i=0;i<n;i++){const px=-w/2+w*(i+.5)/n;box(3.6,2.6,2.4,'#5d6d75',px,1.45,-d*.18);
      for(let f=0;f<5;f++)box(.14,2.2,2.6,'#46545c',px-1.6+f*.8,1.45,-d*.18);
      for(let bI=0;bI<3;bI++){cyl(.09,.13,1.1,'#c9d2d6',px-1.1+bI*1.1,3.3,-d*.18,8);const s=new T.Mesh(new T.SphereGeometry(.17,10,8),mat('#e8d98a'));s.position.set(px-1.1+bI*1.1,3.95,-d*.18);g.add(s)}}
    for(const gx of[-w*.42,w*.42]){box(.22,5.5,.22,'#8b979d',gx,2.75,d*.32)}box(w*.88,.22,.22,'#8b979d',0,5.5,d*.32)}
  else if(kind==='firepool'){box(w,.35,d,'#b05548',0,.17,0).userData.studioTextureSurface=true;box(w*.92,.4,d*.92,'#4a7d96',0,.22,0);cyl(.22,.28,1,'#c23b2e',w*.4,.5,-d*.32,10)}
  else if(kind==='piperack'||kind==='trestle'){
    const alongX=w>=d,long=Math.max(w,d),short=Math.min(w,d),raised=occupation(t)>0&&elevation(t)>0,h=kind==='piperack'?4.2:5,n=Math.min(86,Math.max(2,Math.ceil(long/6))),post=Math.min(.28,short*.15,long*.15),cross=short*.8;
    // Instance repeated members: bounded draw calls, exact ends, and no overshoot from post thickness.
    const members=(bw,bh,bd,c,points)=>{const m=new T.InstancedMesh(new T.BoxGeometry(bw,bh,bd),mat(c),points.length),tmp=new T.Matrix4();points.forEach(([x,y,z],i)=>m.setMatrixAt(i,tmp.makeTranslation(x,y,z)));m.instanceMatrix.needsUpdate=true;m.computeBoundingBox();m.computeBoundingSphere();g.add(m);return m};
    const supports=[],crossbars=[],joint=linearJoints.get(String(t.ID)),endMember=(i,n,thickness)=>{const sign=i===0?-1:i===n?1:0,mode=sign&&joint?.get(sign);return mode==='omit'?null:mode==='owner'?sign*long/2:-long/2+thickness/2+(long-thickness)*i/n};
    const underside=raised?elevation(t):h,upper=raised?occupation(t):0,beamH=raised?Math.min(.24,upper*.25):.24,beamY=raised?underside+beamH/2:h;
    // Do not claim safe engineering support placement: these are schematic legs
    // at the planned span, with the upper envelope separated from the roadway.
    for(let i=0;i<=n;i++){const a=endMember(i,n,post);if(a===null)continue;for(const sgn of[-1,1])supports.push([alongX?a:sgn*short*.32,underside/2,alongX?sgn*short*.32:a]);crossbars.push([alongX?a:0,beamY,alongX?0:a])}
    if(supports.length)members(post,underside,post,'#7d8a91',supports);if(crossbars.length)members(alongX?post:cross,beamH,alongX?cross:post,'#7d8a91',crossbars);
    if(raised){g.userData.raisedSupports=supports.length;g.userData.raisedSupportRoadConflicts=supports.filter(([x,y,z])=>supportOnRoad(t,x,z,post*.71)).length;
     if(kind==='piperack'){
      const pr=Math.min(.26,short*.09,Math.max(.001,(upper-beamH)*.42)),step=Math.min(.75,short*.3),cols=['#b8c4ca','#8fb6c4','#c4a488'];
      const pipeY=underside+beamH+(upper-beamH)/2;
      for(let i=0;i<3;i++){const pipe=cyl(pr,pr,long,cols[i],alongX?0:(i-1)*step,pipeY,alongX?(i-1)*step:0,12);pipe.rotation[alongX?'z':'x']=Math.PI/2}
     }else{
      const deckH=Math.min(.32,upper*.36),deckY=underside+deckH/2,rails=[],railPosts=[],rail=Math.max(.001,Math.min(.08,short*.08,long*.08,(upper-deckH)*.5)),m=Math.min(172,Math.max(2,Math.ceil(long/3))),railY=underside+upper-rail/2,postH=Math.max(.001,upper-deckH-rail);
      box(w,deckH,d,'#93a3ab',0,deckY,0);
      for(const sgn of[-1,1]){rails.push([alongX?0:sgn*(short/2-rail/2),railY,alongX?sgn*(short/2-rail/2):0]);for(let i=0;i<=m;i++){const a=endMember(i,m,rail);if(a===null)continue;railPosts.push([alongX?a:sgn*(short/2-rail/2),underside+deckH+postH/2,alongX?sgn*(short/2-rail/2):a])}}
      members(alongX?w:rail,rail,alongX?rail:d,'#c3ced3',rails);if(railPosts.length)members(rail,postH,rail,'#c3ced3',railPosts);
     }
    }else if(kind==='piperack'){const cols=['#b8c4ca','#8fb6c4','#c4a488'],pr=Math.min(.26,short*.09),step=Math.min(.75,short*.3);for(let i=0;i<3;i++){const pipe=cyl(pr,pr,long,cols[i],alongX?0:(i-1)*step,h+.45,alongX?(i-1)*step:0,12);pipe.rotation[alongX?'z':'x']=Math.PI/2}}
    else{box(alongX?w:short,.22,alongX?short:d,'#93a3ab',0,h+.15,0);
      const rails=[],railPosts=[],rail=Math.min(.08,short*.08,long*.08),m=Math.min(172,Math.max(2,Math.ceil(long/3)));
      for(const sgn of[-1,1]){rails.push([alongX?0:sgn*(short/2-rail/2),h+1.15,alongX?sgn*(short/2-rail/2):0]);for(let i=0;i<=m;i++){const a=endMember(i,m,rail);if(a===null)continue;railPosts.push([alongX?a:sgn*(short/2-rail/2),h+.65,alongX?sgn*(short/2-rail/2):a])}}
      members(alongX?w:rail,rail,alongX?rail:d,'#c3ced3',rails);members(rail,1,rail,'#c3ced3',railPosts)}
  }
  else if(kind==='silos'){const n=Math.max(2,Math.round(w/5)),r=Math.min(d*.34,w/n*.4);
    for(let i=0;i<n;i++){const px=-w/2+w*(i+.5)/n;cyl(r,r,9,'#b4bfc5',px,4.5,0,20);
      const roof=new T.Mesh(new T.ConeGeometry(r*1.04,1.6,20),mat('#8a979e'));roof.position.set(px,9.8,0);g.add(roof);
      cyl(r*1.01,r*1.01,.18,'#93a3ab',px,3,0,20);cyl(r*1.01,r*1.01,.18,'#93a3ab',px,6.4,0,20)}}
  else if(kind==='charger'){box(.7,1.5,.45,'#3f9e8f',0,.75,0);box(.45,.55,.06,'#dff5ef',0,1.05,.26);box(.8,.14,.6,'#2c3a40',0,.07,0)}
  else return null;
 return g;
}
function createPreview(host,options){
 const T=window.THREE;if(!T)throw new Error('Three.js 加载失败');let dead=false,lost=false,raf=0,status=options.status,motionEnabled=options.simulationMotion===true,motionSpeed=Math.max(.25,Math.min(2.5,Number(options.motionSpeed)||1)),motionRigs=[];const page=options.page,detailView=!!options.detail,assetPreview=options.appearance==='asset',visit=options.appearance==='visit',panorama=visit||options.appearance==='panorama'||assetPreview,isFactory=page==='factory',screenLabelOptIn=detailView&&assetPreview&&!visit&&options.allowScreenLabels===true,dashboardMode=!visit&&(options.dashboardFrame!=null||options.dashboardTheme!=null);let dashboardRaw=options.dashboardFrame||{active:false},dashboardTheme=dashboardPalettes[options.dashboardTheme]?options.dashboardTheme:'industrial',dashboardFrameSeen=false,dashboardLastSize=[0,0],dashboardRefits=0,dashboardShadow=null,screenMode=screenLabelOptIn&&options.screenMode===true,interacted=false,maxModelHeight=2,visitShadowCasters=0;
 const ac=new AbortController(),scene=new T.Scene(),preset=['neutral','daylight','overcast'].includes(options.environment?.Preset)?options.environment.Preset:'legacy',
 outdoor=isFactory&&!assetPreview&&preset!=='legacy',lightPreset=outdoor?{
 neutral:{sky:'#d8e0e0',hemi:0xf1f5fa,soil:0x7e8d80,ambient:1.8,sun:0xfff5e6,direct:2.25,exposure:1.02},
 daylight:{sky:'#cfdee6',hemi:0xf0f7ff,soil:0x9aab94,ambient:1.65,sun:0xfff0da,direct:3.25,exposure:1.08},
 overcast:{sky:'#dce0e2',hemi:0xf0f5fa,soil:0x87918a,ambient:2.55,sun:0xf5f8ff,direct:.7,exposure:1.10}
 }[preset]:null;
 scene.background=new T.Color(lightPreset?.sky||(visit?'#dce5e6':panorama?'#1c303b':options.appearance==='runtime'?'#18252d':'#25333b'));host.dataset.renderEnvironment=lightPreset?preset:'legacy';
 const r=new T.WebGLRenderer({antialias:true,...(dashboardMode?{alpha:true}:{})});r.setPixelRatio(Math.min(devicePixelRatio||1,1.5));r.toneMapping=T.ACESFilmicToneMapping;r.toneMappingExposure=lightPreset?.exposure??(visit?1.15:.95);host.replaceChildren(r.domElement);if(dashboardMode){scene.background=null;r.setClearColor(0x000000,0);applyDashboardTheme()}
 const camera=new T.PerspectiveCamera(42,1,.1,10000000),ctrl=new T.OrbitControls(camera,r.domElement);ctrl.enableDamping=false;ctrl.maxPolarAngle=Math.PI*.49;
 scene.add(new T.HemisphereLight(lightPreset?.hemi??(visit?0xf5f8fd:0xe0e7eb),lightPreset?.soil??(visit?0x9aab94:0x3c4a51),lightPreset?.ambient??(visit?2.2:2.0)));const sun=new T.DirectionalLight(lightPreset?.sun??(visit?0xfff4e3:0xffecdf),lightPreset?.direct??(visit?3.1:2.6));sun.position.set(10,30,15);scene.add(sun);
 function applyDashboardTheme(){if(!dashboardMode)return;const p=dashboardPalettes[dashboardTheme];host.dataset.renderDashboardTheme=dashboardTheme;host.style.backgroundColor=p.base;host.style.backgroundImage='linear-gradient('+p.grid+' 1px,transparent 1px),linear-gradient(90deg,'+p.grid+' 1px,transparent 1px),radial-gradient(ellipse at 50% 44%,'+p.halo+' 0%,'+p.edge+' 55%,'+p.base+' 100%)';host.style.backgroundSize='56px 56px,56px 56px,100% 100%';if(dashboardShadow){dashboardShadow.material.color.set(p.shadow);dashboardShadow.material.opacity=dashboardTheme==='light'?.40:.60}}
 function setDashboardTheme(value){if(!dashboardMode||dead||lost||!dashboardPalettes[value])return false;if(value!==dashboardTheme){dashboardTheme=value;applyDashboardTheme();schedule()}return true}
 const ts=options.tiles,unit=options.unit;
 // Elevation is a real design datum in metres; ModelY remains a visual-only offset.
 // A scoped floor is relative to its workshop; never stack all device floors in
 // one scene by coincidence or stretch an existing GLB to imply surveyed storeys.
 const metre=(v,limit=300)=>Number.isFinite(Number(v))?Math.max(0,Math.min(limit,Number(v))):0;
 const floorLevel=!isFactory&&options.floor&&typeof options.floor==='object'?options.floor:null,
  floorDatum=isFactory?0:metre(options.workshop?.Elevation)+metre(floorLevel?.Elevation),
  elevation=t=>metre(t.Elevation),occupation=t=>metre(t.OccupancyHeight),baseY=t=>floorDatum+elevation(t),visualY=t=>baseY(t)+(Number(t.ModelY)||0),
  floorSpecs=t=>Array.isArray(t.Floors)?t.Floors.filter(f=>f&&Number.isFinite(f.Elevation)&&Number.isFinite(f.Height)&&f.Height>0).slice(0,12):[],
  storeyTop=t=>floorSpecs(t).reduce((n,f)=>Math.max(n,metre(f.Elevation)+metre(f.Height)),0),
  explicitSpatial=!!floorLevel||floorDatum!==0||ts.some(t=>elevation(t)>0||occupation(t)>0||floorSpecs(t).length>0);
 let raisedSupports=0,raisedSupportRoadConflicts=0,schematicStoreys=0;const spatialBounds=new Map();
 maxModelHeight=floorDatum+2;
 host.dataset.renderFloorID=String(floorLevel?.ID||'');host.dataset.renderFloorElevation=String(floorDatum);
 host.dataset.renderFloorRelativeElevation=String(metre(floorLevel?.Elevation));host.dataset.renderFloorHeight=String(metre(floorLevel?.Height));
 host.dataset.renderRaisedSupports='0';host.dataset.renderRaisedSupportRoadConflicts='0';host.dataset.renderStoreys='0';host.dataset.renderSpatialBounds='[]';
 function noteSpatial(t,obj){if(!explicitSpatial)return;obj.updateMatrixWorld(true);const b=new T.Box3().setFromObject(obj);if(!b.isEmpty()&&Number.isFinite(b.min.y+b.max.y))spatialBounds.set(t.ID,{id:t.ID,minY:b.min.y,maxY:b.max.y,plannedBase:baseY(t),plannedTop:occupation(t)>0?baseY(t)+occupation(t):null});}
 function spatialCounters(){host.dataset.renderRaisedSupports=String(raisedSupports);host.dataset.renderRaisedSupportRoadConflicts=String(raisedSupportRoadConflicts);host.dataset.renderStoreys=String(schematicStoreys);host.dataset.renderSpatialBounds=JSON.stringify([...spatialBounds.values()].slice(0,300))}
 const noSceneLabel=t=>['lamp','tree','fence','wall','gate','chimney','pool','vehicle','charger','windturbine','solar','solarcarport'].includes(t.AreaKind)||['builtin:site-sign','builtin:firehydrant','builtin:landscapetree'].includes(t.Model),labelTargets=ts.filter(t=>screenLabelOptIn||!noSceneLabel(t)||dashboardMode&&t.DataTag).length;
 const longArea=t=>t.AreaKind==='piperack'||t.AreaKind==='trestle',boundaryArea=t=>t.Kind!=='equipment'&&(t.AreaKind==='fence'||t.AreaKind==='wall'),stripArea=t=>longArea(t)||boundaryArea(t),linearArea=t=>['piperack','trestle','fence','wall','road','gate'].includes(t.AreaKind);
 const offsetX=t=>(t.CenterOffsetX||0)+(t.PositionOffsetX||0),offsetZ=t=>(t.CenterOffsetZ||0)+(t.PositionOffsetZ||0);
 // A seam is a display-only match between two opposite, exactly coincident ends.
 // Neighbour buckets tolerate rounding at a boundary; crowded/ambiguous buckets
 // deliberately retain separate supports rather than welding overlapping objects.
 const jointTol=1e-6,endpointBuckets=new Map(),endpoints=[],linearJoints=new Map();
 const bucketKey=(prefix,x,z)=>prefix+'|'+x+'|'+z;
 for(const t of ts){if(!longArea(t)||t.Model||endpoints.length>=6000)continue;
  const alongX=t.W>=t.D,len=Math.max(t.W,t.D),short=Math.min(t.W,t.D),a=(t.Rotation||0)*Math.PI/180,
   ux=alongX?Math.cos(a):Math.sin(a),uz=alongX?-Math.sin(a):Math.cos(a),cx=t.X+t.W/2+offsetX(t),cz=t.Z+t.D/2+offsetZ(t),
   prefix=[t.AreaKind,short,t.ModelY||0,t.ModelScale||1,elevation(t),occupation(t)].join('|');
  if(![len,short,ux,uz,cx,cz].every(Number.isFinite)||len<=0||short<=0)continue;
  for(const sign of [-1,1]){const x=cx+sign*ux*len/2,z=cz+sign*uz*len/2,ix=Math.floor(x/jointTol),iz=Math.floor(z/jointTol);
   if(!Number.isSafeInteger(ix)||!Number.isSafeInteger(iz))continue;
   const end={id:String(t.ID),sign,x,z,dx:sign*ux,dz:sign*uz,ix,iz,prefix};endpoints.push(end);
   const key=bucketKey(prefix,ix,iz),bucket=endpointBuckets.get(key);
   if(bucket){if(bucket.length<3)bucket.push(end)}else endpointBuckets.set(key,[end]);
  }
 }
 function oppositeEnd(end){let other=null;
  for(let x=-1;x<=1;x++)for(let z=-1;z<=1;z++){const bucket=endpointBuckets.get(bucketKey(end.prefix,end.ix+x,end.iz+z));if(!bucket)continue;
   if(bucket.length>=3)return null; // bounded work even for thousands of coincident endpoints
   for(const e of bucket){if(e.id===end.id||Math.hypot(e.x-end.x,e.z-end.z)>jointTol||e.dx*end.dx+e.dz*end.dz>=-.99999999)continue;if(other)return null;other=e}
  }
  return other;
 }
 let jointCount=0;
 function setJoint(end,owned){let j=linearJoints.get(end.id);if(!j){j=new Map();linearJoints.set(end.id,j)}j.set(end.sign,owned?'owner':'omit')}
 for(const end of endpoints){const other=oppositeEnd(end);if(!other||end.id>=other.id||oppositeEnd(other)!==end)continue;setJoint(end,true);setJoint(other,false);jointCount++}
 host.dataset.renderLinearJoints=String(jointCount);
 // Boundary connections are design endpoints, not Boolean welding of geometry.
 // Exact cell-space port coincidence, a >=45° included angle and unique pair
 // match the planner validation. Match all wall/fence classes by category, even
 // custom GLBs; unlike pipe racks, width/height may independently differ.
 const boundaryBuckets=new Map(),boundaryEnds=[],boundaryJoints=new Map(),boundaryPairs=[];
 for(const t of ts){if(!boundaryArea(t)||boundaryEnds.length>=6000)continue;
  const alongX=t.W>=t.D,len=Math.max(t.W,t.D),short=Math.min(t.W,t.D),a=(t.Rotation||0)*Math.PI/180,
   ux=alongX?Math.cos(a):Math.sin(a),uz=alongX?-Math.sin(a):Math.cos(a),cx=t.X+t.W/2+offsetX(t),cz=t.Z+t.D/2+offsetZ(t);
  if(![len,short,ux,uz,cx,cz].every(Number.isFinite)||len<=0||short<=0)continue;
  for(const sign of [-1,1]){const x=cx+sign*ux*len/2,z=cz+sign*uz*len/2,ix=Math.floor(x/jointTol),iz=Math.floor(z/jointTol);
   if(!Number.isSafeInteger(ix)||!Number.isSafeInteger(iz))continue;
   const e={id:String(t.ID),tile:t,sign,x,z,dx:sign*ux,dz:sign*uz,ix,iz,len,short};boundaryEnds.push(e);
   const key=elevation(t)+'|'+ix+'|'+iz,bucket=boundaryBuckets.get(key);if(bucket){if(bucket.length<3)bucket.push(e)}else boundaryBuckets.set(key,[e]);
  }
 }
 function uniqueBoundaryEnd(end){let other=null;
  for(let x=-1;x<=1;x++)for(let z=-1;z<=1;z++){const bucket=boundaryBuckets.get(elevation(end.tile)+'|'+(end.ix+x)+'|'+(end.iz+z));if(!bucket)continue;
   if(bucket.length>=3)return null;
   for(const e of bucket){if(e.id===end.id||Math.hypot(e.x-end.x,e.z-end.z)>jointTol)continue;if(other)return null;other=e}
  }
  if(!other||end.dx*other.dx+end.dz*other.dz>Math.SQRT1_2+1e-8||Math.min(end.len,other.len)+jointTol<2*Math.max(end.short,other.short))return null;
  return other;
 }
 function setBoundaryJoint(e,spec){let j=boundaryJoints.get(e.id);if(!j){j=new Map();boundaryJoints.set(e.id,j)}j.set(e.sign,spec)}
 const boundaryTop=e=>visualY(e.tile)+(occupation(e.tile)||((e.tile.AreaKind==='wall'?2.2:1.6)*(e.tile.ModelScale||1)));
 function coversBoundaryHeight(owner,other){return visualY(owner.tile)<=visualY(other.tile)+jointTol&&boundaryTop(owner)+jointTol>=boundaryTop(other)}
 function boundaryThickness(e){return Math.min(e.short*unit,e.tile.AreaKind==='wall'?.35:.12)}
 let boundaryCustomCount=0,boundaryOmittedCount=0,boundaryCapCount=0,boundaryCustomLoaded=0,boundaryFitMaxError=0;
 for(const end of boundaryEnds){const other=uniqueBoundaryEnd(end);if(!other||end.id>=other.id||uniqueBoundaryEnd(other)!==end)continue;
  boundaryPairs.push([end,other]);
  // Uploaded geometry is untouched; its bounding box fits the planned strip.
  // A decorative end piece need not be physically centered, so no geometry is
  // removed or a fictitious connector added on a custom model's behalf.
  if(end.tile.Model||other.tile.Model){boundaryCustomCount++;continue}
  const bothFences=end.tile.AreaKind==='fence'&&other.tile.AreaKind==='fence';
  if(bothFences){const owner=coversBoundaryHeight(end,other)?end:coversBoundaryHeight(other,end)?other:null;
   if(owner){const omitted=owner===end?other:end;setBoundaryJoint(omitted,{omit:true});boundaryOmittedCount++}
  }else{
   const walls=[end,other].filter(e=>e.tile.AreaKind==='wall');walls.sort((a,b)=>boundaryTop(b)-boundaryTop(a)||a.id.localeCompare(b.id));
   const owner=walls[0],partner=owner===end?other:end,angle=end.dx*other.dx+end.dz*other.dz;
   // A small round cap closes the outside notch at a wall corner. Straight
   // wall-wall joins already touch; the mixed wall/fence endpoint gets a cap.
   if(angle>-.99999999||partner.tile.AreaKind==='fence'){
    const radius=Math.max(boundaryThickness(owner),boundaryThickness(partner))*.5;
    setBoundaryJoint(owner,{cap:radius});boundaryCapCount++;
    if(partner.tile.AreaKind==='fence'&&coversBoundaryHeight(owner,partner)){setBoundaryJoint(partner,{omit:true});boundaryOmittedCount++}
   }
  }
 }
 function publishBoundaryCounts(){host.dataset.renderBoundaryJoints=String(boundaryPairs.length);host.dataset.renderBoundaryCustomJoints=String(boundaryCustomCount);host.dataset.renderBoundaryOmittedPosts=String(boundaryOmittedCount);host.dataset.renderBoundaryCornerCaps=String(boundaryCapCount);host.dataset.renderBoundaryCustomLoaded=String(boundaryCustomLoaded);host.dataset.renderBoundaryModelFitMaxError=String(boundaryFitMaxError)}
 publishBoundaryCounts();

 // Long strips retain local W/D and the offset centre; world extents must include rotation.
 function footprint(t){if(!linearArea(t)){const x=t.X+offsetX(t),z=t.Z+offsetZ(t);return [x,z,x+t.W,z+t.D]}
  const a=(t.Rotation||0)*Math.PI/180,c=Math.abs(Math.cos(a)),s=Math.abs(Math.sin(a)),x=t.X+t.W/2+offsetX(t),z=t.Z+t.D/2+offsetZ(t),hx=(t.W*c+t.D*s)/2,hz=(t.W*s+t.D*c)/2;
  return [x-hx,z-hz,x+hx,z+hz]}
 const roadTiles=isFactory?ts.filter(t=>t.AreaKind==='road'&&elevation(t)===0):[];
 function supportOnRoad(tile,x,z,radius){if(!roadTiles.length)return false;
  const a=(tile.Rotation||0)*Math.PI/180,wx=(tile.X+tile.W/2+offsetX(tile))*unit+x*Math.cos(a)+z*Math.sin(a),wz=(tile.Z+tile.D/2+offsetZ(tile))*unit-x*Math.sin(a)+z*Math.cos(a);
  return roadTiles.some(road=>{const b=(road.Rotation||0)*Math.PI/180,dx=wx-(road.X+road.W/2+offsetX(road))*unit,dz=wz-(road.Z+road.D/2+offsetZ(road))*unit;
   return Math.abs(dx*Math.cos(b)-dz*Math.sin(b))<=road.W*unit/2+radius&&Math.abs(dx*Math.sin(b)+dz*Math.cos(b))<=road.D*unit/2+radius})}
 // BaseMap X/Z describe its unrotated upper-left corner. +rotation in
 // the layout rotates +X toward +Z. Bounds include the true rotated corners.
 const candidateBM=isFactory&&options.baseMap;
 const bm=candidateBM&&candidateBM.Asset&&!candidateBM.Hidden&&[candidateBM.X,candidateBM.Z,candidateBM.W,candidateBM.D].every(Number.isFinite)&&candidateBM.W>0&&candidateBM.D>0?candidateBM:null;
 const bmAngle=bm?Math.max(-180,Math.min(180,Number(bm.Rotation)||0))*Math.PI/180:0;
 const bmCenter=bm?[bm.X+bm.W/2,bm.Z+bm.D/2]:null;
 const bmCorners=bm?[[ -bm.W/2,-bm.D/2],[bm.W/2,-bm.D/2],[bm.W/2,bm.D/2],[-bm.W/2,bm.D/2]].map(([x,z])=>[bmCenter[0]+x*Math.cos(bmAngle)-z*Math.sin(bmAngle),bmCenter[1]+x*Math.sin(bmAngle)+z*Math.cos(bmAngle)]):[];
 host.dataset.renderBaseMap=bm?'loading':candidateBM?.Hidden?'hidden':'none';host.dataset.renderBaseMapCorners='[]';host.dataset.renderBaseMapOpacity='';host.dataset.renderBaseMapRotation=bm?String(bmAngle*180/Math.PI):'';
 const footprints=ts.map(footprint);let minX=-2,minZ=-2,maxX=2,maxZ=2;if(ts.length){const pad=assetPreview?.45:panorama?1.35:options.appearance==="runtime"?1.1:2;minX=Math.min(...footprints.map(b=>b[0]))-pad;maxX=Math.max(...footprints.map(b=>b[2]))+pad;minZ=Math.min(...footprints.map(b=>b[1]))-pad;maxZ=Math.max(...footprints.map(b=>b[3]))+pad}
  if(bm){const xs=bmCorners.map(p=>p[0]),zs=bmCorners.map(p=>p[1]),pad=panorama?1.35:2;minX=Math.min(minX,Math.min(...xs)-pad);maxX=Math.max(maxX,Math.max(...xs)+pad);minZ=Math.min(minZ,Math.min(...zs)-pad);maxZ=Math.max(maxZ,Math.max(...zs)+pad)}
  const fw=Number(options.floorWidth),fd=Number(options.floorDepth),knownFloor=!!floorLevel&&Number.isFinite(fw)&&Number.isFinite(fd)&&fw>0&&fd>0;
 if(knownFloor){minX=Math.min(minX,0);maxX=Math.max(maxX,fw/unit);minZ=Math.min(minZ,0);maxZ=Math.max(maxZ,fd/unit)}
 const cx=(minX+maxX)*unit/2,cz=(minZ+maxZ)*unit/2,extent=Math.max((maxX-minX)*unit,(maxZ-minZ)*unit,5);
 const floorW=knownFloor?fw:(maxX-minX)*unit,floorD=knownFloor?fd:(maxZ-minZ)*unit,floorX=knownFloor?fw/2:cx,floorZ=knownFloor?fd/2:cz;
 host.dataset.renderFloorSpan=JSON.stringify([floorW,floorD]);
 const floor=new T.Mesh(new T.PlaneGeometry(floorW,floorD),new T.MeshStandardMaterial({color:options.groundColor||'#a6aea2',roughness:.9}));floor.rotation.x=-Math.PI/2;floor.position.set(floorX,floorDatum-.03,floorZ);scene.add(floor);
 if(dashboardMode){const c=document.createElement('canvas');c.width=c.height=128;const g=c.getContext('2d'),gradient=g.createRadialGradient(64,64,18,64,64,64);gradient.addColorStop(0,'rgba(255,255,255,0.70)');gradient.addColorStop(.58,'rgba(255,255,255,0.46)');gradient.addColorStop(1,'rgba(255,255,255,0)');g.fillStyle=gradient;g.fillRect(0,0,128,128);const tex=new T.CanvasTexture(c);dashboardShadow=new T.Mesh(new T.PlaneGeometry(floorW*1.22,floorD*1.22),new T.MeshBasicMaterial({map:tex,color:dashboardPalettes[dashboardTheme].shadow,transparent:true,depthWrite:false,opacity:dashboardTheme==='light'?.40:.60}));dashboardShadow.rotation.x=-Math.PI/2;dashboardShadow.position.set(floorX,floorDatum-.07,floorZ);scene.add(dashboardShadow);host.dataset.renderDashboardContact='static'}

 const centerX=t=>(t.X+t.W/2+offsetX(t))*unit,centerZ=t=>(t.Z+t.D/2+offsetZ(t))*unit;const visualContext=new T.Group(),shell=new T.Group(),floorMats=new Map();scene.add(visualContext,shell);
 const motionClass=t=>{const text=[t.ID,t.Name,t.Model,t.AreaKind].filter(Boolean).join(' ').toLowerCase();if(/conveyor|输送|传送|belt|filler|灌装/.test(text))return'conveyor';if(/palletizer|码垛|robot|机器人|pal\d/.test(text))return'robot';return''};
 function addMotionRig(t,renderedHeight){if(t.Kind!=='equipment')return;const kind=motionClass(t);if(!kind)return;const base=visualY(t),height=Math.max(.5,renderedHeight-base),alongX=t.W>=t.D,length=Math.max(.8,Math.max(t.W,t.D)*unit*.62),width=Math.max(.16,Math.min(t.W,t.D)*unit*.18),rig=new T.Group(),metal=new T.MeshStandardMaterial({color:'#e3a43b',emissive:'#5a3608',emissiveIntensity:.55,roughness:.48,metalness:.28}),dark=new T.MeshStandardMaterial({color:'#24323a',roughness:.6,metalness:.5});rig.position.set(centerX(t),base+.03,centerZ(t));rig.rotation.y=(t.Rotation||0)*Math.PI/180;rig.visible=motionEnabled;rig.userData.motion={kind,phase:Math.random(),length,width,height,alongX,items:[]};if(kind==='conveyor'){for(let i=0;i<3;i++){const size=Math.max(.12,width*.18),box=new T.Mesh(new T.BoxGeometry(alongX?size:width*.24,Math.max(.08,Math.min(.22,height*.08)),alongX?width*.24:size),metal);rig.add(box);rig.userData.motion.items.push(box)}}else{const baseMesh=new T.Mesh(new T.CylinderGeometry(Math.max(.12,width*.22),Math.max(.15,width*.28),Math.max(.12,height*.08),12),dark);baseMesh.position.y=Math.max(.08,height*.04);rig.add(baseMesh);const pivot=new T.Group();pivot.position.y=Math.max(.28,height*.45);const armLength=Math.max(.35,Math.min(length*.62,height*.7));const arm=new T.Mesh(new T.BoxGeometry(armLength,.12,.12),metal);arm.position.x=armLength*.5;pivot.add(arm);const gripper=new T.Mesh(new T.BoxGeometry(.18,.18,.18),metal);gripper.position.x=armLength;pivot.add(gripper);rig.add(pivot);rig.userData.motion.pivot=pivot}scene.add(rig);motionRigs.push(rig)}
 function animateMotion(now){const seconds=now*.001;for(const rig of motionRigs){const m=rig.userData.motion;if(!m)continue;const phase=(seconds*motionSpeed*.42+m.phase)%1;if(m.kind==='conveyor'){m.items.forEach((item,i)=>{const p=(phase+i/m.items.length)%1,d=(p-.5)*m.length;item.position.set(m.alongX?d:0,m.height*.42,m.alongX?0:d)})}else if(m.pivot){m.pivot.rotation.y=Math.sin(seconds*motionSpeed*.9+m.phase)*.72;m.pivot.rotation.z=Math.sin(seconds*motionSpeed*1.6+m.phase)*.24}}}
 function setMotion(enabled,speed=motionSpeed){motionEnabled=enabled===true;motionRigs.forEach(rig=>{rig.visible=motionEnabled});motionSpeed=Math.max(.25,Math.min(2.5,Number(speed)||1));if(motionEnabled)schedule();return motionEnabled}
 if(floorLevel&&!visit){const slabDepth=Math.min(.30,Math.max(.08,metre(floorLevel.Height||3)*.04)),section=new T.Mesh(new T.BoxGeometry(floorW,slabDepth,floorD),new T.MeshStandardMaterial({color:'#69777b',roughness:.94}));section.position.set(floorX,floorDatum-slabDepth/2-.04,floorZ);visualContext.add(section)}
 // The visit layer changes lighting and framing only. Its platform edge is illustrative, never a surveyed boundary.
 if(visit){const base=new T.Mesh(new T.BoxGeometry(floorW,Math.min(.65,Math.max(.12,extent*.025)),floorD),new T.MeshStandardMaterial({color:isFactory?'#78857d':'#a4aaa5',roughness:.94}));base.position.set(floorX,floorDatum-base.geometry.parameters.height/2-.08,floorZ);visualContext.add(base);
  r.shadowMap.enabled=true;r.shadowMap.type=T.PCFSoftShadowMap;r.shadowMap.autoUpdate=false;r.shadowMap.needsUpdate=true;floor.receiveShadow=true;sun.castShadow=true;sun.shadow.mapSize.set(1024,1024);sun.target.position.set(cx,floorDatum,cz);scene.add(sun.target);sun.position.set(cx-extent*.65,floorDatum+extent*1.3,cz+extent*.48);const sb=extent*.77;Object.assign(sun.shadow.camera,{left:-sb,right:sb,top:sb,bottom:-sb,near:.1,far:extent*4});sun.shadow.bias=-.00015;sun.shadow.normalBias=unit*.003;sun.shadow.camera.updateProjectionMatrix();}
 function slab(x,z,w,d,color,y=.005,angle=0){if(w<=0||d<=0)return;if(!floorMats.has(color))floorMats.set(color,new T.MeshStandardMaterial({color,roughness:.92}));const m=new T.Mesh(new T.PlaneGeometry(w,d),floorMats.get(color));m.rotation.set(-Math.PI/2,0,angle);m.position.set(x,floorDatum+y,z);if(visit)m.receiveShadow=true;visualContext.add(m)}
 function stripe(x,z,w,d){slab(x,z,w,d,'#dce1c8',.026)}
 function freeGaps(axis){const n=axis==='X'?0:1,intervals=footprints.map(b=>[b[n],b[n+2]]).sort((a,b)=>a[0]-b[0]);let end=intervals[0]?.[1],g=[];for(const [a,b] of intervals.slice(1)){if(a>end+.35)g.push([end,a]);end=Math.max(end,b)}return g}
 if(!panorama){const gg=new T.GridHelper(extent,Math.min(128,Math.max(4,Math.ceil(extent/unit))),0x506469,0x758389);gg.position.set(cx,floorDatum+.01,cz);scene.add(gg)}
 else if(isFactory&&!bm&&(!options.groundTexture||options.groundTexture==='builtin:concrete048-color')){
  // Derived from free grid corridors, illustrative only; a real ground image supersedes this.
  for(const t of ts.slice(0,400)){if(elevation(t)>0)continue;const x=centerX(t),z=centerZ(t);slab(x,z,t.W*unit*.98,t.D*unit*.98,visit?'#a7afa8':'#879397',.006,linearArea(t)?(t.Rotation||0)*Math.PI/180:0)}
  let marks=0;
  for(const [a,b] of freeGaps('X').slice(0,16)){const w=Math.min(8,(b-a)*unit*.66),x=(a+b)*unit/2;slab(x,cz,w,(maxZ-minZ-.5)*unit,visit?'#697775':'#465761',.013);for(let z=(minZ+.6)*unit;z<(maxZ-.6)*unit&&marks<160;z+=Math.max(3,unit*.3),marks++)stripe(x,z,.12,Math.max(1.4,unit*.14))}
  for(const [a,b] of freeGaps('Z').slice(0,16)){const d=Math.min(8,(b-a)*unit*.66),z=(a+b)*unit/2;slab(cx,z,(maxX-minX-.5)*unit,d,visit?'#697775':'#465761',.016);for(let x=(minX+.6)*unit;x<(maxX-.6)*unit&&marks<320;x+=Math.max(3,unit*.3),marks++)stripe(x,z,Math.max(1.4,unit*.14),.12)}
 }else if(!isFactory&&!assetPreview){
  // Open-roof context walls are not surveyed boundaries.
  const wallMat=new T.MeshStandardMaterial({color:visit?'#d7d7ca':'#a4b3b7',roughness:.9}),wallHeight=floorLevel?Math.min(metre(floorLevel.Height)||2.1,2.1):Math.min(2.1,Math.max(.65,extent*.09));
  const rear=new T.Mesh(new T.BoxGeometry(floorW,wallHeight,.12),wallMat);rear.position.set(floorX,floorDatum+wallHeight/2,floorZ-floorD/2);shell.add(rear);
  const left=new T.Mesh(new T.BoxGeometry(.12,wallHeight,floorD),wallMat);left.position.set(floorX-floorW/2,floorDatum+wallHeight/2,floorZ);shell.add(left);
  for(const t of ts.slice(0,400)){if(elevation(t)>0)continue;const x=centerX(t),z=centerZ(t);slab(x,z,t.W*unit*.98,t.D*unit*.98,visit?'#b7c1bd':'#778c91',.006,linearArea(t)?(t.Rotation||0)*Math.PI/180:0)}
  for(const [a,b] of freeGaps('X').slice(0,12)){const w=Math.min(.12,(b-a)*unit*.2),x=(a+b)*unit/2;slab(x,cz,w,(maxZ-minZ)*unit,'#b8b18b',.02)}
  shell.visible=true;
 }
 // Derived display context only. No added approved object or surveyed boundary.
 const dairyContext=options.dairyContext&&!bm&&isFactory&&panorama&&ts.length===3&&['builtin:factorybuilding','builtin:energybuilding','builtin:warehousebuilding'].every(m=>ts.some(t=>t.Model===m&&t.Kind!=='equipment'))&&(!options.groundTexture||options.groundTexture==='builtin:concrete048-color');
 const preLinkCost=geometryCost(visualContext),tileMap=new Map(ts.map(t=>[t.ID,t]));
 const relevantLinks=Array.isArray(options.connections)&&!visit&&!detailView?options.connections.filter(l=>tileMap.has(l.From)&&tileMap.has(l.To)):[];
 const focusLinks=new Set(options.priorityIds||[]);
 const linkRank=l=>(focusLinks.has(l.From)||focusLinks.has(l.To)?0:2)+(l.Kind==='utility'?1:0);
 const links=relevantLinks.length>budgets.connections?relevantLinks.slice().sort((a,b)=>linkRank(a)-linkRank(b)):relevantLinks;
 const drawnLinks=new Set();let linkCount=0;
 for(const link of links){if(linkCount>=budgets.connections)break;const a=tileMap.get(link.From),b=tileMap.get(link.To);if(!a||!b||a===b)continue;const ax=centerX(a),az=centerZ(a),bx=centerX(b),bz=centerZ(b),dx=bx-ax,dz=bz-az;if(Math.hypot(dx,dz)<.02)continue;const kind=link.Kind,color=kind==='agv'?0xcb9d40:kind==='conveyor'?0x456c82:kind==='utility'?0xc07c45:0x94bbc8;
 const height=kind==='agv'?.035:kind==='conveyor'?.45:isFactory?Math.max(1.1,unit*.6):.8;const ay=baseY(a)+height,by=baseY(b)+height,pts=[new T.Vector3(ax,ay,az),new T.Vector3(bx,ay,az),new T.Vector3(bx,by,bz)];
 const geom=new T.BufferGeometry().setFromPoints(pts);const route=new T.Line(geom,kind==='agv'?new T.LineDashedMaterial({color,dashSize:.45,gapSize:.22}):new T.LineBasicMaterial({color}));route.computeLineDistances();visualContext.add(route);
 if(kind!=='agv')for(let i=1;i<pts.length;i++){const v=pts[i].clone().sub(pts[i-1]),l=v.length();if(l<.025)continue;const m=new T.Mesh(new T.CylinderGeometry(kind==='conveyor'?.12:.055,kind==='conveyor'?.12:.055,l,6),new T.MeshStandardMaterial({color,roughness:.5,metalness:.5}));m.position.copy(pts[i-1]).addScaledVector(v,.5);m.quaternion.setFromUnitVectors(new T.Vector3(0,1,0),v.normalize());visualContext.add(m)}drawnLinks.add(link);linkCount++}
 host.dataset.renderConnections=String(linkCount);
 host.dataset.renderConnectionsTotal=String(relevantLinks.length);
 const partialLinks=linkCount<relevantLinks.length;
 if(partialLinks)host.dataset.renderOmittedConnections=JSON.stringify(links.filter(l=>!drawnLinks.has(l)).map(l=>[l.From,l.To,l.Kind]));
 const contextBefore=geometryCost(visualContext),decor=new T.Group();visualContext.add(decor);
 if(dairyContext){
  const X=minX*unit,Z=minZ*unit,X2=maxX*unit,Z2=maxZ*unit,W=X2-X,D=Z2-Z,m=Math.min(unit,8),border=Math.min(m*.45,3);
  const mat=new Map();function material(c){if(!mat.has(c))mat.set(c,new T.MeshStandardMaterial({color:c,roughness:.92}));return mat.get(c)}
  function box(x,z,w,d,h,color){const o=new T.Mesh(new T.BoxGeometry(w,h,d),material(color));o.position.set(x,h/2+.02,z);o.receiveShadow=visit;decor.add(o)}
  function tree(x,z){const trunk=new T.Mesh(new T.CylinderGeometry(.13,.16,1.35,6),material('#786b59'));trunk.position.set(x,.67,z);decor.add(trunk);const top=new T.Mesh(new T.IcosahedronGeometry(1.1,0),material('#698b74'));top.scale.set(1,1.2,1);top.position.set(x,2.2,z);decor.add(top)}
  slab(X+border/2,cz,border,D,'#7c9985',.018);slab(X2-border/2,cz,border,D,'#7c9985',.018);slab(cx,Z+border/2,W,border,'#7c9985',.018);
  const gap=freeGaps('X')[0],entry=gap?(gap[0]+gap[1])*unit/2:cx,apron=Math.min(6,m*.8);
  slab(cx,Z2-m*.63,W-border*2,Math.min(6,m*.7),'#657b7d',.02);slab(entry,Z2-m*.31,apron,Math.min(6,m*.64),'#657b7d',.02);
  for(let i=0;i<5;i++)slab(entry+(i-2)*apron/5,Z2-m*.62,apron/8,Math.min(1.9,m*.25),'#e0e6da',.03);
  box(entry-apron*.64,Z2-m*.19,.55,.65,2.2,'#e8ebe5');box(entry+apron*.64,Z2-m*.19,.55,.65,2.2,'#e8ebe5');
  box(entry+apron*.64+1.1,Z2-m*.26,1.4,1.6,1.2,'#899b9c');
  const wh=ts.find(t=>t.Model==='builtin:warehousebuilding'),wx=centerX(wh),wz=(wh.Z+wh.D+offsetZ(wh))*unit+Math.min(m*.35,2.5);
  if(wz<Z2-m*.9){const ww=Math.min(wh.W*unit*.74,22),wd=Math.min(m*.48,3.2);slab(wx,wz,ww,wd,'#94a5a3',.025);for(let i=0;i<4;i++)slab(wx+(i-1.5)*ww/4,wz,.13,wd*.8,'#e9dfb4',.035)}
  for(let i=0;i<3;i++){const zz=Z+D*(.18+i*.31);tree(X+border/2,zz);tree(X2-border/2,zz)}
  // The L-shaped sample often has a spare forecourt. Fill it only when the
  // derived area is outside every published building and road corridor.
  const zg=freeGaps('Z')[0],px0=gap?gap[1]*unit+1:0,pz0=zg?zg[1]*unit+1:0,px1=X2-unit*1.1,pz1=Z2-unit*1.1;
  if(gap&&zg&&px1-px0>=10&&pz1-pz0>=9&&footprints.every(b=>b[0]*unit>=px1||b[2]*unit<=px0||b[1]*unit>=pz1||b[3]*unit<=pz0)){
   const pw=px1-px0,pd=pz1-pz0,pcx=(px0+px1)/2,pcz=(pz0+pz1)/2;
   slab(pcx,pcz,pw,pd,'#8da79a',.019);
   slab(pcx,pcz-pd*.17,pw*.85,pd*.52,'#859797',.026);
   for(let i=0;i<7;i++)slab(pcx+(i-3)*pw*.115,pcz-pd*.23,.1,pd*.34,'#e8e3ca',.035);
   slab(pcx,pcz+pd*.23,pw*.72,pd*.12,'#beccc2',.025);
   for(let i=0;i<3;i++)tree(pcx+(i-1)*pw*.26,pcz+pd*.35);
  }
  host.dataset.visualContext='乳品示意环境';
 }else delete host.dataset.visualContext;
 const contextAfter=geometryCost(visualContext),decorCost={meshes:contextAfter.meshes-contextBefore.meshes,triangles:contextAfter.triangles-contextBefore.triangles};
 function renderingFailure(reason){if(dead||lost)return;lost=true;host.dataset.renderMode='unavailable';ac.abort();cancelAnimationFrame(raf);raf=0;status.textContent=reason+' · 目录仍可查看，请重新加载三维画面';options.onContextLost?.(reason)}
 function render(){raf=0;if(dead||lost||document.hidden)return;try{if(motionEnabled)animateMotion(performance.now());if(alarmMesh?.visible)placeAlarmMarkers();r.render(scene,camera);if(motionEnabled)schedule()}catch{renderingFailure('三维渲染异常')}}
 function schedule(){if(!dead&&!lost&&!document.hidden&&!raf)raf=requestAnimationFrame(render)}
 function dashboardFit(id){if(!dashboardMode||dead||lost)return false;const w=host.clientWidth||1,h=host.clientHeight||1;if(w<40||h<40)return false;const points=[],global=new T.Box3(),box=new T.Box3(),corner=(b,out)=>{for(const x of [b.min.x,b.max.x])for(const y of [b.min.y,b.max.y])for(const z of [b.min.z,b.max.z])out.push(new T.Vector3(x,y,z))},append=obj=>{obj.updateMatrixWorld(true);box.setFromObject(obj);if(box.isEmpty()||!Number.isFinite(box.min.x+box.min.y+box.min.z+box.max.x+box.max.y+box.max.z))return;global.union(box);if(points.length<=6000)corner(box,points)};
  const candidates=clickable.filter(o=>!o.isSprite&&(!id||o.userData.studioTile===id)),tileByID=new Map(ts.map(t=>[t.ID,t])),keyBodies=id?candidates:candidates.filter(o=>{const t=tileByID.get(o.userData.studioTile);return t&&(!t.Flat&&!noSceneLabel(t)||!!t.DataTag)}),bodies=keyBodies.length?keyBodies:candidates,keyIDs=new Set(bodies.map(o=>o.userData.studioTile));for(const o of bodies)append(o);if(!points.length)append(floor);
  if(points.length>6000){points.length=0;corner(global,points)}if(!points.length)return false;
  const billboards=[...labels.entries()].filter(([key,s])=>keyIDs.has(key)&&s.visible).map(([,s])=>s);
  // Reserve the real billboard tops (and a little space for a future alarm arrow),
  // independent of whether a telemetry tick currently marks an alarm.
  for(const sprite of billboards)points.push(sprite.position.clone().add(new T.Vector3(0,sprite.scale.x*.36,0)));
  const scenic=[];if(isFactory&&!id){for(const x of[floorX-floorW/2,floorX+floorW/2])for(const z of[floorZ-floorD/2,floorZ+floorD/2])scenic.push(new T.Vector3(x,floorDatum,z))}const insets=dashboardInsets(dashboardRaw,w,h);if(isFactory&&!id&&!keyBodies.length)insets.view='full';insets.rect=dashboardFreeRect(T,points,billboards,insets,w,h,isFactory);const result=dashboardCameraFrame(T,camera,points,billboards,insets,w,h,isFactory,scenic);if(!result)return false;ctrl.target.copy(result.target);ctrl.update();host.dataset.renderDashboardSafeRect=JSON.stringify(insets.rect.map(v=>+v.toFixed(2)));host.dataset.renderDashboardProjectedBounds=JSON.stringify(result.projected.map(v=>+v.toFixed(2)));host.dataset.dashboardFrameApplied=JSON.stringify({active:insets.active,left:+insets.left.toFixed(2),right:+insets.right.toFixed(2),top:+insets.top.toFixed(2),bottom:+insets.bottom.toFixed(2),view:insets.view,obstacles:insets.obstacles.length});host.dataset.renderDashboardObstacles=JSON.stringify(insets.obstacles);host.dataset.dashboardBoundsScreen=host.dataset.renderDashboardProjectedBounds;host.dataset.renderDashboardScenicBounds=JSON.stringify(result.scenic?.map(v=>+v.toFixed(2))||[]);host.dataset.renderDashboardNear=String(camera.near);host.dataset.renderDashboardKeyModels=String(bodies.length);
  // Bounded diagnostics for local viewport/click acceptance; each coordinate is
  // the actual projection of a visible label or world-space model bounds.
  const screen=p=>{const q=p.clone().project(camera);return [+((q.x+1)*w/2).toFixed(2),+((1-q.y)*h/2).toFixed(2)]},diag=[];
  for(const body of bodies.slice(0,96)){const tileID=body.userData.studioTile;if(!tileID)continue;box.setFromObject(body);if(box.isEmpty())continue;const cc=box.getCenter(new T.Vector3()),ps=[];corner(box,ps);const pp=ps.map(screen),sprite=labels.get(tileID),labelPoint=!detailView&&sprite?.visible?screen(sprite.position):null,centerPoint=screen(cc),roofPoint=screen(new T.Vector3(cc.x,box.max.y,cc.z));diag.push({id:tileID,center:centerPoint,roof:roofPoint,label:labelPoint,point:labelPoint||roofPoint,rect:[Math.min(...pp.map(v=>v[0])),Math.min(...pp.map(v=>v[1])),Math.max(...pp.map(v=>v[0])),Math.max(...pp.map(v=>v[1]))]})}host.dataset.renderDashboardTileBounds=JSON.stringify(diag);
  host.dataset.renderDashboardRefits=String(++dashboardRefits);schedule();return true
 }
 function setDashboardFrame(value){if(!dashboardMode||dead||lost)return false;const next=value||{active:false},w=host.clientWidth||1,h=host.clientHeight||1,old=dashboardInsets(dashboardRaw,w,h),now=dashboardInsets(next,w,h),explicit=old.active!==now.active||old.view!==now.view,changed=['left','right','top','bottom'].some(k=>Math.abs(now[k]-old[k])>=8)||old.obstacles.length!==now.obstacles.length||now.obstacles.some((a,i)=>a.some((v,j)=>Math.abs(v-old.obstacles[i]?.[j])>=8)),first=!dashboardFrameSeen;dashboardFrameSeen=true;dashboardRaw={active:next.active===true,left:next.left,right:next.right,top:next.top,bottom:next.bottom,view:next.view,obstacles:next.obstacles};if(explicit||first||changed&&(!interacted||focusedID)){const id=focusedID;dashboardFit(id||undefined)}return true}
 function fit(){focusedID=null;interacted=false;if(dashboardMode&&dashboardFit())return;if(panorama||explicitSpatial){const spanX=(maxX-minX)*unit,spanZ=(maxZ-minZ)*unit;const top=screenLabelOptIn&&screenMode?Math.max(maxModelHeight,...Array.from(labels.values(),o=>o.position.y+o.scale.y*.55)):maxModelHeight;const h=Math.max(top-floorDatum+(isFactory?unit*.7:1),isFactory?Math.min(extent*.16,15):2);ctrl.target.copy(panoramaFrame(T,camera,spanX,spanZ,cx,cz,h,isFactory,floorDatum));if(visit){camera.near=Math.max(.1,camera.position.distanceTo(ctrl.target)/70);camera.updateProjectionMatrix()}}else{ctrl.target.set(cx,0,cz);const v=extent*.95;camera.position.set(cx+v*.8,v*.72+3,cz+v*.95);camera.far=Math.max(1000,extent*12)}camera.updateProjectionMatrix();ctrl.update();schedule()}
 function resize(){if(dead||lost)return;const w=host.clientWidth||1,h=host.clientHeight||1;camera.aspect=w/h;camera.updateProjectionMatrix();r.setSize(w,h);if(dashboardMode){const changed=dashboardLastSize[0]!==w||dashboardLastSize[1]!==h;dashboardLastSize=[w,h];if(changed&&(!interacted||focusedID))dashboardFit(focusedID||undefined);else schedule();return}if(screenLabelOptIn&&focusedID)focusTile(focusedID);else if(panorama&&!interacted)fit();else schedule()}
 const ro=new ResizeObserver(resize);ro.observe(host);ctrl.addEventListener('change',()=>{if(dashboardMode){const dist=camera.position.distanceTo(ctrl.target),near=Math.max(.02,dist/100),far=Math.max(1000,dist*6,extent*4);if(Number.isFinite(near+far)&&(Math.abs(camera.near-near)>near*.02||Math.abs(camera.far-far)>far*.02)){camera.near=near;camera.far=far;camera.updateProjectionMatrix()}host.dataset.renderDashboardNear=String(camera.near)}queueDirty=true;schedule()});ctrl.addEventListener('start',()=>{focusedID=null;interacted=true});document.addEventListener('visibilitychange',schedule);
 const contextLost=e=>{e.preventDefault();renderingFailure('WebGL 上下文丢失')},contextRestored=()=>{if(!dead&&lost){status.textContent='WebGL 上下文恢复，请重新加载三维画面以重建资源；目录仍可查看'}};r.domElement.addEventListener('webglcontextlost',contextLost);r.domElement.addEventListener('webglcontextrestored',contextRestored);host.dataset.renderMode='loading';
 const clickable=[],map=new Map(options.assets.map(a=>[a.ID,a])),textureCache=new Map(),modelCache=new Map(),materials=new Set(),textureViews=new Map(),objectTextures=new Map(),objectTextureRepeats=new Map(),objectTextureUnsupported=new Set();
 host.dataset.renderGroundTexture='';host.dataset.renderGroundTextureRepeat='[]';host.dataset.renderGroundTextureStatus=options.groundTexture?'loading':'none';host.dataset.renderObjectTextures='{}';host.dataset.renderObjectTextureRepeats='{}';host.dataset.renderObjectTextureUnsupported='[]';
 // Reuse one decoded image. A UV view is a separate texture instance so
 // floor repeat/flipY never modifies an object map or a reference image.
 function uvTexture(key,source,usage){const viewKey=key+'|'+usage;if(textureViews.has(viewKey))return textureViews.get(viewKey);
  const v=source.clone();if(usage==='floor'){const kind=String(key).replace(/^builtin:/,'').replace(/-color$/,''),period=({concrete048:3,'epoxy-gray':2,'epoxy-green':2,'asphalt-industrial':3,'concrete-fine':3,'diamond-steel':1,'brushed-steel':1,'ribbed-metal':1,'industrial-brick':2})[kind];
   if(String(key).startsWith('builtin:')&&period){v.wrapS=v.wrapT=T.RepeatWrapping;v.repeat.set(Math.max(kind==='concrete048'?1:.1,Math.min(128,floorW/period)),Math.max(kind==='concrete048'?1:.1,Math.min(128,floorD/period)))}
  }else if(usage==='gltf'){v.flipY=false}
  v.needsUpdate=true;textureViews.set(viewKey,v);return v}
 function textureTargets(root,model){const target=[];root.traverse(o=>{if(o.isMesh&&o.geometry?.attributes?.uv&&(model||o===root||o.userData.studioTextureSurface))target.push(o)});return target}
 function applyTexture(root,t,tex,model=false){let count=0;const targets=new Set(textureTargets(root,model));
  root.traverse(o=>{if(!o.isMesh)return;const canTexture=!!tex&&targets.has(o),custom=!!t.CustomMaterial&&model;
   if(!canTexture&&!custom)return;
   const change=m=>{if(!m)return m;const supportsMap=canTexture&&'map' in m;if(!supportsMap&&!custom)return m;
    const c=model?m.clone():m;if(supportsMap){c.map=tex;c.color?.set('#ffffff');count++}if(custom){if('roughness' in c)c.roughness=t.Roughness;if('metalness' in c)c.metalness=t.Metalness}c.needsUpdate=true;if(model)materials.add(c);return c};
   o.material=Array.isArray(o.material)?o.material.map(change):change(o.material)
  });return count}
 function recordObjectTexture(t,tex,count){if(!t.Texture)return;if(count>0){objectTextures.set(t.ID,t.Texture);objectTextureRepeats.set(t.ID,[tex.repeat.x,tex.repeat.y]);objectTextureUnsupported.delete(t.ID)}else{objectTextures.delete(t.ID);objectTextureRepeats.delete(t.ID);objectTextureUnsupported.add(t.ID)}}
 function publishTextureCounters(){host.dataset.renderObjectTextures=JSON.stringify(Object.fromEntries(objectTextures));host.dataset.renderObjectTextureRepeats=JSON.stringify(Object.fromEntries(objectTextureRepeats));host.dataset.renderObjectTextureUnsupported=JSON.stringify([...objectTextureUnsupported])}
 function disposeObject(o){const geos=new Set(),mats=new Set(),texs=new Set();o.traverse(n=>{if(n.geometry)geos.add(n.geometry);for(const m of (Array.isArray(n.material)?n.material:[n.material]))if(m){mats.add(m);for(const k in m)if(m[k]?.isTexture)texs.add(m[k])}});geos.forEach(a=>a.dispose());mats.forEach(a=>a.dispose());texs.forEach(a=>{a.dispose();a.image?.close?.()})}
 async function data(a){let dynamic=false;try{const u=new URL(a.URL,location.origin);dynamic=u.origin===location.origin&&/^\/api\/studio\/(?:assets\/[a-zA-Z0-9_-]+|(?:runtime|visit)\/[a-zA-Z0-9_-]+\/assets\/[a-zA-Z0-9_-]+)$/.test(u.pathname)}catch{}
  for(let attempt=0;;attempt++){const res=await fetch(a.URL,{headers:options.headers(),signal:ac.signal});if(res.ok)return res;
   if(res.status!==429||!dynamic||attempt>=2)throw new Error('资产读取失败');await res.body?.cancel();
   await new Promise((resolve,reject)=>{if(ac.signal.aborted){reject(new DOMException('Aborted','AbortError'));return}const cancel=()=>{clearTimeout(timer);reject(new DOMException('Aborted','AbortError'))},timer=setTimeout(()=>{ac.signal.removeEventListener('abort',cancel);resolve()},Math.min(1100,Math.max(750,(Number(res.headers.get('Retry-After'))||1)*1000)));ac.signal.addEventListener('abort',cancel,{once:true})})
  }
 }
 let byteBudget=budgets.sourceBytes,accessorBudget=budgets.sourceAccessors,pixelBudget=budgets.decodedPixels,meshBudget=budgets.sceneMeshes-decorCost.meshes-(contextBefore.meshes-preLinkCost.meshes)-(floorLevel&&!visit?1:0)-(bm?1:0),triangleBudget=budgets.sceneTriangles-decorCost.triangles-(contextBefore.triangles-preLinkCost.triangles)-(floorLevel&&!visit?12:0)-(bm?2:0);const dimensions=new Map();
 async function texture(key){if(!key)return null;if(!textureCache.has(key)){if(textureCache.size>=budgets.externalTextures)throw new Error('预览贴图数量超限');textureCache.set(key,(async()=>{const a=map.get(key);if(!a)return null;const ab=await boundedBuffer(await data(a),Math.min(byteBudget,budgets.textureBytes));byteBudget-=ab.byteLength;const px=modelImagePixels(new Uint8Array(ab));if(px>pixelBudget)throw Error('场景贴图像素预算不足');pixelBudget-=px;const b=new Blob([ab]);if(dead||lost)return null;const url=URL.createObjectURL(b);try{const t=await new Promise((resolve,reject)=>new T.TextureLoader().load(url,resolve,undefined,reject));if(dead||lost){t.dispose();return null}t.colorSpace=T.SRGBColorSpace;return t}finally{URL.revokeObjectURL(url)}})())}return textureCache.get(key)}
 async function model(key){if(!modelCache.has(key)){const a=map.get(key);if(!a||a.Size>byteBudget||modelCache.size>=budgets.distinctModels)throw new Error('已到模型预览预算');modelCache.set(key,(async()=>{const ab=await boundedBuffer(await data(a),Math.min(byteBudget,budgets.modelBytes));byteBudget-=ab.byteLength;const m=modelMeta(ab);if(m.accessors>accessorBudget||m.pixels>pixelBudget)throw Error('场景解码顶点或贴图预算不足');accessorBudget-=m.accessors;pixelBudget-=m.pixels;if(dead||lost)throw new Error('预览已关闭');const gltf=await new Promise((resolve,reject)=>new T.GLTFLoader().parse(ab,'',resolve,reject));stampPartNames(gltf);const o=gltf.scene;if(dead||lost){disposeObject(o);throw new Error('预览已关闭')}return o})())}return modelCache.get(key)}
 function mark(o,t){o.userData.studioTile=t.ID;clickable.push(o)}
 // The authored three-storey office exterior is a real GLB, not the generic massing placeholder.
 const officeExterior=t=>isFactory&&t.Model==='builtin:officebuilding';
 const schematicBuilding=t=>isFactory&&floorSpecs(t).length>0&&!officeExterior(t)&&(!t.Model||String(t.Model).startsWith('builtin:'));
 function massing(t,w,d){
  const fs=floorSpecs(t),g=new T.Group(),bodyMat=new T.MeshStandardMaterial({color:t.Color||'#a5ada8',roughness:.9}),slabMat=new T.MeshStandardMaterial({color:'#687a7d',roughness:.88}),top=storeyTop(t);
  // Simple untextured stacked volumes are explicitly schematic. An uploaded
  // exterior GLB is not replaced and never vertically stretched to match them.
  for(const f of fs){const h=metre(f.Height),y=metre(f.Elevation);if(!h)continue;
   const lip=Math.min(.24,h*.14), s=new T.Mesh(new T.BoxGeometry(w,lip,d),slabMat),b=new T.Mesh(new T.BoxGeometry(w*.94,Math.max(.01,h-lip),d*.94),bodyMat);
   s.position.set(0,y+lip/2,0);b.position.set(0,y+lip+(h-lip)/2,0);b.userData.studioTextureSurface=true;g.add(s,b)}
  const cost=geometryCost(g);if(!cost.meshes||cost.meshes>meshBudget||cost.triangles>triangleBudget){disposeObject(g);return null}
  meshBudget-=cost.meshes;triangleBudget-=cost.triangles;g.rotation.y=(t.Rotation||0)*Math.PI/180;g.position.set(centerX(t),baseY(t),centerZ(t));scene.add(g);mark(g,t);noteSpatial(t,g);
  schematicStoreys+=fs.length;maxModelHeight=Math.max(maxModelHeight,baseY(t)+top);return g;
 }
 function areaDecor(t,w,d){
  const g=buildAreaDecor(T,t,w,d,{outdoor,boundaryJoints,linearJoints,occupation,elevation,supportOnRoad});if(!g)return null;const kind=t.AreaKind;
  const raised=longArea(t)&&occupation(t)>0&&elevation(t)>0;
  g.rotation.y=(t.Rotation||0)*Math.PI/180;
  if(raised){g.scale.setScalar(1);g.position.set(centerX(t),floorDatum,centerZ(t))}
  else{if(stripArea(t))g.scale.set(1,t.ModelScale||1,1);else g.scale.setScalar(t.ModelScale||1);
   if(occupation(t)>0){g.updateMatrixWorld(true);const h=new T.Box3().setFromObject(g).getSize(new T.Vector3()).y;if(Number.isFinite(h)&&h>0)g.scale.y*=occupation(t)/h}
   g.position.set(centerX(t),visualY(t),centerZ(t))}
  if(visit)g.traverse(o=>{if(o.isMesh){o.receiveShadow=true;if(visitShadowCasters<80){o.castShadow=true;visitShadowCasters++}}});
  if((outdoor&&['road','parking','green','lamp'].includes(kind))||stripArea(t)||elevation(t)>0||occupation(t)>0){const cost=geometryCost(g);if(cost.meshes>meshBudget||cost.triangles>triangleBudget){disposeObject(g);return null}meshBudget-=cost.meshes;triangleBudget-=cost.triangles;g.updateMatrixWorld(true);maxModelHeight=Math.max(maxModelHeight,new T.Box3().setFromObject(g).max.y)}scene.add(g);mark(g,t);if(raised){raisedSupports+=g.userData.raisedSupports||0;raisedSupportRoadConflicts+=g.userData.raisedSupportRoadConflicts||0}noteSpatial(t,g);return g;
 }
 function placeholder(t){const shrink=stripArea(t)?1:.92,w=t.W*unit*shrink,d=t.D*unit*shrink;
  if(schematicBuilding(t)){const mass=massing(t,w,d);if(mass)return mass}
  if(!t.Model){const dec=areaDecor(t,w,d);if(dec)return dec}
  const plannedH=occupation(t)||(schematicBuilding(t)?storeyTop(t):0),h=plannedH||(t.Flat?.18:page==='factory'?Math.max(2,Math.min(12,Math.min(w,d)*.45)):Math.max(.6,Math.min(3,Math.min(w,d)*.75)));const mat=new T.MeshStandardMaterial({color:t.Color,roughness:t.CustomMaterial?t.Roughness:.72,metalness:t.CustomMaterial?t.Metalness:.12});const m=new T.Mesh(new T.BoxGeometry(w,h,d),mat);m.rotation.y=(t.Rotation||0)*Math.PI/180;if(plannedH)m.scale.set(1,1,1);else if(stripArea(t))m.scale.set(1,t.ModelScale||1,1);else m.scale.setScalar(t.ModelScale||1);m.position.set(centerX(t),h/2*(plannedH?1:(t.ModelScale||1))+(plannedH?baseY(t):visualY(t)),centerZ(t));if(visit){m.castShadow=visitShadowCasters++<80;m.receiveShadow=true;r.shadowMap.needsUpdate=true}scene.add(m);mark(m,t);if(explicitSpatial){noteSpatial(t,m);maxModelHeight=Math.max(maxModelHeight,new T.Box3().setFromObject(m).max.y)}return m}
 const labels=new Map(),lastStates=new Map(),alarmTops=new Map();
 // The scene is bounded at 120 top-level or 250 child objects. One shared
 // instance buffer keeps alarms visible independently of the 96 text labels.
 let alarmMesh=null;
 const alarmTiles=[];
 // A fixed screen-space arrow stays legible on distant placeholders as well
 // as loaded models. Its actual geometry handles both display and picking.
 function alarmGeometry(){
  const positions=[],colors=[];
  function arrow(hex,k,offset){
   const c=new T.Color(hex);
   const points=[[0,0],[.47,.54],[.19,.54],[.19,1],[-.19,1],[-.19,.54],[-.47,.54]];
   for(const i of [0,1,6,2,3,4,2,4,5]){
    const [x,y]=points[i];positions.push(x*k,y*k+offset,0);colors.push(c.r,c.g,c.b)
   }
  }
  arrow(0xffffff,1,0);arrow(0xe02e2e,.80,.09);
  const g=new T.BufferGeometry();
  g.setAttribute('position',new T.Float32BufferAttribute(positions,3));
  g.setAttribute('color',new T.Float32BufferAttribute(colors,3));
  return g
 }
 function refreshAlarms(){
  alarmTiles.length=0;
  if(!screenLabelOptIn||screenMode)for(const t of ts)if(lastStates.get(t.ID)?.startsWith('alarm|'))alarmTiles.push(t);
  host.dataset.alarmIndicators=String(alarmTiles.length);
  if(!alarmTiles.length){if(alarmMesh){alarmMesh.visible=false;alarmMesh.count=0}return}
  if(!alarmMesh){
   alarmMesh=new T.InstancedMesh(alarmGeometry(),new T.MeshBasicMaterial({vertexColors:true,transparent:true,fog:false,toneMapped:false,depthTest:false,depthWrite:false}),ts.length);
   alarmMesh.renderOrder=10;alarmMesh.frustumCulled=false;scene.add(alarmMesh)
  }
  alarmMesh.visible=true;alarmMesh.count=alarmTiles.length;
  for(const t of alarmTiles){
   if(labels.has(t.ID)||alarmTops.has(t.ID))continue;
   const body=objects.find(([o])=>o.ID===t.ID)?.[1];
   const top=body&&new T.Box3().setFromObject(body).max.y;
   alarmTops.set(t.ID,Number.isFinite(top)?top:baseY(t)+Math.max(1,occupation(t)))
  }
 }
 const arrowTransform=new T.Matrix4(),arrowScale=new T.Vector3(),arrowPosition=new T.Vector3();
 function placeAlarmMarkers(){
  camera.updateMatrixWorld();
  const height=Math.max(1,host.clientHeight),pixels=alarmTiles.length>48?15:22;
  // Local camera coordinates keep the tip on its target as the user orbits.
  for(let i=0;i<alarmTiles.length;i++){
   const t=alarmTiles[i],sprite=labels.get(t.ID);
   const v=arrowPosition.set(centerX(t),sprite?sprite.position.y:alarmTops.get(t.ID),centerZ(t)).applyMatrix4(camera.matrixWorldInverse);
   const perPixel=Math.max(camera.near,-v.z)*2/(height*camera.projectionMatrix.elements[5]);
   v.y+=(sprite?.visible?sprite.scale.y*.5:0)+perPixel*2;
   v.applyMatrix4(camera.matrixWorld);
   arrowTransform.compose(v,camera.quaternion,arrowScale.setScalar(perPixel*pixels));
   alarmMesh.setMatrixAt(i,arrowTransform)
  }
  alarmMesh.instanceMatrix.needsUpdate=true;alarmMesh.boundingSphere=null
 }
const stateColors={normal:'#8ac9ae',alarm:'#f47364',offline:'#82919a',stale:'#edbe73',unconnected:'#9aa6ab',unconfigured:'#637781',unconfirmed:'#82919a'};
const stateTexts={normal:'模拟在线',alarm:'模拟告警',offline:'模拟离线',stale:'模拟陈旧',unconnected:'未接入',unconfigured:'未组态',unconfirmed:'数据待确认'};
function tagText(tag){
 if(!tag)return '';
 const name=tag.Label?tag.Label+' ':'';
 if(tag.Quality==='invalid')return name+'待校验';
 if(tag.Value==null)return name+(tag.Expected?'缺数 '+tag.Count+'/'+tag.Expected:'—');
 return name+tag.Value+(tag.Unit?' '+tag.Unit:'')
}
function paintLabel(c,name,state,tag){const g=c.getContext('2d');g.clearRect(0,0,256,96);const tt=tagText(tag);
 if(visit){g.fillStyle='#f8faf5f5';g.beginPath();g.roundRect(2,3,252,58,9);g.fill();g.strokeStyle='#788a7c';g.lineWidth=2;g.stroke();g.fillStyle='#263c32';g.font='600 33px Microsoft YaHei,sans-serif';g.textAlign='center';g.textBaseline='middle';g.fillText(name,128,32,232);return}const bh=tt?84:48,by=tt?6:24;g.fillStyle='#14232be6';g.beginPath();g.roundRect(18,by,220,bh,8);g.fill();g.strokeStyle=tt?'#57c7d488':'#ffffff33';g.lineWidth=1;g.stroke();g.fillStyle=stateColors[state]||'#637781';g.beginPath();g.arc(40,by+24,7,0,7);g.fill();g.fillStyle='#f0f4f5';g.font='600 24px Microsoft YaHei,sans-serif';g.textAlign='center';g.textBaseline='middle';g.fillText(name,140,by+25,180);if(tt){g.fillStyle='#8fe3ee';g.font='600 23px Microsoft YaHei,sans-serif';g.fillText(tt,128,by+62,216)}}
function setStates(map){
 if(dead||lost||visit)return;
 let changed=false;
 for(const t of ts){
  const row=map.get(t.ID),state=row?.State||'unconfigured',tag=row?.Tag,sig=state+'|'+tagText(tag);
  if(lastStates.get(t.ID)===sig)continue;
  lastStates.set(t.ID,sig);changed=true;
  const sprite=labels.get(t.ID);
  if(sprite){paintLabel(sprite.material.map.image,t.Name,state,tag);sprite.material.map.needsUpdate=true}
 }
 if(changed||!host.dataset.alarmIndicators){refreshAlarms();schedule()}
}
function publishScreenLabels(){host.dataset.renderVisibleLabels=String([...labels.values()].filter(o=>o.visible).length);if(screenLabelOptIn)host.dataset.renderScreenMode=String(screenMode)}
function setScreenMode(value){if(dead||lost||!screenLabelOptIn)return false;const next=value===true;if(next===screenMode){publishScreenLabels();return true}screenMode=next;for(const sprite of labels.values())sprite.visible=screenMode;refreshAlarms();publishScreenLabels();resize();const target=ts[0]?.ID;if(target)focusTile(target);else schedule();return true}
function label(t,h){
 const c=document.createElement('canvas');c.width=256;c.height=96;paintLabel(c,t.Name,'unconfigured',t.DataTag?{Label:t.DataTag.Label,Unit:t.DataTag.Unit,Value:null}:null);
 const texture=new T.CanvasTexture(c);texture.colorSpace=T.SRGBColorSpace;const sprite=new T.Sprite(new T.SpriteMaterial({map:texture,depthTest:false}));const width=panorama?Math.max(unit*.6,Math.min(t.W*unit*.68,Math.max(unit*1.6,t.Flat?9:13))):Math.max(unit*.6,Math.min(t.W*unit*.8,unit*2.1));const tagWidth=visit?width*1.18:width;sprite.scale.set(tagWidth,tagWidth*96/256,1);sprite.position.set(centerX(t),h+width/6,centerZ(t));sprite.renderOrder=9;sprite.visible=!screenLabelOptIn||screenMode;scene.add(sprite);if(!detailView)mark(sprite,t);labels.set(t.ID,sprite)
}
 // Budget conservatively for all procedural strips before omitting a shared
 // support of either category. A fallback placeholder may not remove its
 // neighbour's shared post. The same rack/bridge limits apply as before.
 delete host.dataset.renderLinearJointsBudget;delete host.dataset.renderBoundaryJointsBudget;
 if(jointCount||boundaryOmittedCount||boundaryCapCount){let meshes=0,triangles=0;
  for(const t of ts){if(!stripArea(t)||t.Model)continue;const l=Math.max(t.W,t.D)*unit;
   if(boundaryArea(t)){meshes+=3;triangles+=t.AreaKind==='fence'?12*(Math.min(256,Math.max(2,Math.round(l/2)))+1)+24:12+128}
   else{const n=Math.min(86,Math.max(2,Math.ceil(l/6)));meshes+=5;triangles+=36*(n+1);if(t.AreaKind==='trestle'){const m=Math.min(172,Math.max(2,Math.ceil(l/3)));triangles+=36+24*(m+1)}else triangles+=144}}
  if(meshes>meshBudget||triangles>triangleBudget){if(jointCount){linearJoints.clear();jointCount=0;host.dataset.renderLinearJoints='0';host.dataset.renderLinearJointsBudget='limited'}
   if(boundaryOmittedCount||boundaryCapCount){boundaryJoints.clear();boundaryOmittedCount=boundaryCapCount=0;host.dataset.renderBoundaryJointsBudget='limited';publishBoundaryCounts()}}}
const objects=ts.map(t=>[t,placeholder(t)]),objectIDs=new Set(ts.map(t=>t.ID)),modelStates=new Map(ts.map(t=>[t.ID,'pending']));
const initialPriorities=[...new Set(Array.isArray(options.priorityIds)?options.priorityIds.filter(id=>objectIDs.has(id)):[])];
let prioritySelected=null,queueDirty=true,loaded=0,failed=0,skipped=0,processed=0;const queue=objects.slice(),loadedOrder=[];
function priorityList(){return [...new Set([prioritySelected,...initialPriorities].filter(id=>objectIDs.has(id)))]}
function publishPriority(){
 const ids=priorityList(),states=ids.map(id=>modelStates.get(id));host.dataset.renderPriorityIds=JSON.stringify(ids);
 host.dataset.renderPriorityLoaded=String(states.filter(s=>s==='loaded').length);host.dataset.renderPriorityPending=String(states.filter(s=>s==='pending'||s==='loading').length);
 host.dataset.renderPrioritySkipped=String(states.filter(s=>s!=='loaded'&&s!=='pending'&&s!=='loading').length);
 host.dataset.renderPriorityReason=prioritySelected?(modelStates.get(prioritySelected)||'missing'):(states.find(s=>s!=='loaded'&&s!=='pending'&&s!=='loading')|| (states.includes('loading')||states.includes('pending')?'pending':states.length?'loaded':'none'));
}
function prioritize(id){
 if(dead||lost||!objectIDs.has(id))return 'missing';
 if(prioritySelected!==id){prioritySelected=id;queueDirty=true;publishPriority()}
 const state=modelStates.get(id);
 return state==='loaded'?'loaded':state==='pending'||state==='loading'?'pending':'placeholder';
}
function sortPending(items){
 const priority=new Map(priorityList().map((id,i)=>[id,i]));
 camera.updateMatrixWorld();const frustum=new T.Frustum().setFromProjectionMatrix(new T.Matrix4().multiplyMatrices(camera.projectionMatrix,camera.matrixWorldInverse));
 const rank=items.map(pair=>{const [t,p]=pair;p.updateMatrixWorld(true);const box=new T.Box3().setFromObject(p);return{pair,priority:priority.get(t.ID)??Infinity,visible:frustum.intersectsBox(box)?0:1,target:p.position.distanceToSquared(ctrl.target),camera:p.position.distanceToSquared(camera.position)}});
 rank.sort((a,b)=>{if(a.priority!==b.priority)return a.priority<b.priority?-1:1;return a.visible-b.visible||a.target-b.target||a.camera-b.camera||(a.pair[0].ID<b.pair[0].ID?-1:a.pair[0].ID>b.pair[0].ID?1:0)});
 return rank.map(a=>a.pair);
}
function setModelState(id,state){modelStates.set(id,state);if(priorityList().includes(id))publishPriority()}
function publishLoadCounters(){host.dataset.renderModels=String(loaded);host.dataset.renderPlaceholders=String(ts.length-loaded);host.dataset.renderLabels=String(labels.size);publishScreenLabels();host.dataset.renderTriangles=String(budgets.sceneTriangles-triangleBudget);host.dataset.renderPixels=String(budgets.decodedPixels-pixelBudget);host.dataset.renderLoadedIds=JSON.stringify(loadedOrder);spatialCounters();publishTextureCounters()}
publishPriority();
 function preparePriorityLabels(){const initial=sortPending(queue);queue.splice(0,queue.length,...initial);queueDirty=false;if(!assetPreview||screenLabelOptIn){for(const [t,p] of initial.filter(([t])=>screenLabelOptIn||!noSceneLabel(t)||dashboardMode&&t.DataTag).slice(0,budgets.labels))label(t,(stripArea(t)||explicitSpatial)?new T.Box3().setFromObject(p).max.y:p.position.y*2)}publishLoadCounters();schedule()} (async()=>{await Promise.resolve();if(dead||lost)return;try{const source=await texture(options.groundTexture);if(source&&!dead){const ftex=uvTexture(options.groundTexture,source,'floor');floor.material.map=ftex;floor.material.color.set('#ffffff');floor.material.needsUpdate=true;host.dataset.renderGroundTexture=options.groundTexture;host.dataset.renderGroundTextureRepeat=JSON.stringify(ftex.repeat.toArray());host.dataset.renderGroundTextureStatus='ready';schedule()}else if(options.groundTexture&&!dead)host.dataset.renderGroundTextureStatus='unavailable'}catch{if(!dead)host.dataset.renderGroundTextureStatus='unavailable'}
 try{if(bm&&!dead){const btex=await texture(bm.Asset);if(btex&&!dead){const opacity=Math.max(0,Math.min(1,Number.isFinite(bm.Opacity)?bm.Opacity:.55)),m=new T.Mesh(new T.PlaneGeometry(bm.W*unit,bm.D*unit),new T.MeshBasicMaterial({map:btex,transparent:true,opacity,depthWrite:false,...(dashboardMode?{polygonOffset:true,polygonOffsetFactor:-1,polygonOffsetUnits:-1}:{})}));
  // Plane top-left local (-W/2,+D/2) maps to world X/Z top-left.
  // Compose world Y yaw before X tilt; no image-specific axis scaling.
  m.rotation.set(-Math.PI/2,-bmAngle,0,'YXZ');m.position.set(bmCenter[0]*unit,floorDatum+.02,bmCenter[1]*unit);m.renderOrder=1;scene.add(m);m.updateMatrixWorld(true);
  host.dataset.renderBaseMap='ready';host.dataset.renderBaseMapOpacity=String(opacity);host.dataset.renderBaseMapCorners=JSON.stringify([[-bm.W*unit/2,bm.D*unit/2],[bm.W*unit/2,bm.D*unit/2],[bm.W*unit/2,-bm.D*unit/2],[-bm.W*unit/2,-bm.D*unit/2]].map(([x,y])=>{const p=m.localToWorld(new T.Vector3(x,y,0));return [p.x,p.z]}));schedule()
 }else if(!dead)host.dataset.renderBaseMap='unavailable'}}catch{if(!dead)host.dataset.renderBaseMap='unavailable'}
 while(queue.length){if(processed++%4===0)await new Promise(resolve=>setTimeout(resolve,0));if(dead||lost)return;if(queueDirty){const ordered=sortPending(queue);queue.splice(0,queue.length,...ordered);queueDirty=false}const [t,p]=queue.shift();setModelState(t.ID,'loading');
  let selectedTexture=null;if(t.Texture){try{if(t.Model||textureTargets(p,false).length){selectedTexture=await texture(t.Texture);if(dead||lost)return}recordObjectTexture(t,selectedTexture,selectedTexture?applyTexture(p,t,selectedTexture):0)}catch{failed++;recordObjectTexture(t,null,0)}}
  const key=schematicBuilding(t)?'':t.Model||(t.Flat||['fence','wall','gate','lamp','tree','pool','chimney','solar','solarcarport','windturbine','coolingtower','wastewater','substation','firepool','piperack','trestle','silos','charger'].includes(t.AreaKind)?'':(!visit&&isFactory&&t.Kind!=='equipment'?'builtin:factorybuilding':''));if(key){if(loaded>=budgets.models){skipped++;setModelState(t.ID,'model_budget');continue}try{const base=await model(key);if(dead||lost)return;const cost=geometryCost(base);if(cost.meshes>meshBudget||cost.triangles>triangleBudget){skipped++;setModelState(t.ID,'geometry_budget');continue}meshBudget-=cost.meshes;triangleBudget-=cost.triangles;const original=new T.Box3().setFromObject(base).getSize(new T.Vector3());if(Number.isFinite(original.x+original.y+original.z)&&original.x>=0&&original.y>=0&&original.z>=0&&Math.max(original.x,original.y,original.z)>0){dimensions.set(t.ID,[original.x,original.z,original.y]);options.onGeometry?.(t.ID,dimensions.get(t.ID))}
    let group=base.clone(true),renderedHeight,boundaryFitError=null;
    if(stripArea(t)){
      // Design-display fit only: align the model's longer local horizontal axis with the strip,
      // scale local X/Z independently, then rotate the whole result about the configured centre.
      // Width controls vertical proportions, not stretch along the bridge; original GLB metres stay in dimensions().
      const aligned=new T.Group();aligned.add(group);
      if((original.x>=original.z)!==(t.W>=t.D))aligned.rotation.y=Math.PI/2;
      aligned.updateMatrixWorld(true);const b=new T.Box3().setFromObject(aligned),sz=b.getSize(new T.Vector3()),ct=b.getCenter(new T.Vector3());
      const alongX=t.W>=t.D,short=Math.min(t.W,t.D)*unit;
      if(!Number.isFinite(sz.x+sz.y+sz.z)||(boundaryArea(t)?(alongX?sz.x:sz.z)<.0001:sz.x<.0001||sz.z<.0001))throw Error('Invalid strip model bounds');
      // A modeled fence may be a mesh sheet with zero depth. Its real long
      // axis still reaches both endpoints; a zero short axis cannot be stretched.
      const sx=sz.x>=.0001?t.W*unit/sz.x:1,szFactor=sz.z>=.0001?t.D*unit/sz.z:1;
      const widthFactor=alongX?szFactor:sx,rawSy=Math.min(boundaryArea(t)?1:widthFactor,Math.max(3,Math.min(30,short*2))/Math.max(.001,sz.y))*(t.ModelScale||1),sy=occupation(t)>0?Math.min(rawSy,occupation(t)/Math.max(.001,sz.y)):rawSy;
      const fitted=new T.Group();fitted.add(aligned);aligned.position.set(-ct.x,-b.min.y,-ct.z);fitted.scale.set(sx,sy,szFactor);
      // Measure the actual fitted local model bounds BEFORE applying the user
      // world rotation (a world AABB would overestimate a diagonal span).
      if(boundaryArea(t)){fitted.updateMatrixWorld(true);const fb=new T.Box3().setFromObject(fitted),half=Math.max(t.W,t.D)*unit/2,lo=alongX?fb.min.x:fb.min.z,hi=alongX?fb.max.x:fb.max.z;
       boundaryFitError=Math.max(Math.abs(lo+half),Math.abs(hi-half));if(!Number.isFinite(boundaryFitError))throw Error('Invalid fitted boundary model')}

      group=new T.Group();group.add(fitted);group.rotation.y=(t.Rotation||0)*Math.PI/180;group.position.set(centerX(t),visualY(t),centerZ(t));renderedHeight=sz.y*sy+visualY(t);
    }else{
      group.rotation.y=(t.Rotation||0)*Math.PI/180;group.updateMatrixWorld(true);const box=new T.Box3().setFromObject(group);const sz=box.getSize(new T.Vector3()),ct=box.getCenter(new T.Vector3());if(!Number.isFinite(sz.x+sz.y+sz.z)||Math.max(sz.x,sz.y,sz.z)<=0)throw Error('Invalid model bounds');
      const k=Math.min(t.W*unit*.92/Math.max(sz.x,.001),t.D*unit*.92/Math.max(sz.z,.001),(page==='factory'?Math.max(3,Math.min(t.W,t.D)*unit*1.2):Math.max(2,Math.min(t.W,t.D)*unit*1.6))/Math.max(sz.y,.001));const rawFactor=(t.NativeModel?1:t.Model==='builtin:officebuilding'?Math.min(1,t.W*unit/Math.max(sz.x,.001),t.D*unit/Math.max(sz.z,.001)):k)*(t.ModelScale||1),factor=occupation(t)>0?Math.min(rawFactor,occupation(t)/Math.max(.001,sz.y)):rawFactor;group.scale.setScalar(factor);group.position.set(centerX(t)-ct.x*factor,-box.min.y*factor+visualY(t),centerZ(t)-ct.z*factor);renderedHeight=sz.y*factor+visualY(t);
    }
    if(selectedTexture||t.CustomMaterial){const modelTexture=selectedTexture?uvTexture(t.Texture,selectedTexture,'gltf'):null;recordObjectTexture(t,modelTexture,applyTexture(group,t,modelTexture,true))}
    if(visit){let shadowMeshes=0;group.traverse(o=>{if(o.isMesh){o.receiveShadow=true;if(loaded<12&&shadowMeshes++<80)o.castShadow=true}});r.shadowMap.needsUpdate=true}scene.add(group);addMotionRig(t,renderedHeight);scene.remove(p);p.geometry?.dispose();p.material?.dispose();const ix=clickable.indexOf(p);if(ix>=0)clickable.splice(ix,1);mark(group,t);noteSpatial(t,group);if(detailView)setupParts(group);if(labels.has(t.ID))labels.get(t.ID).position.y=Math.max(labels.get(t.ID).position.y,renderedHeight+labels.get(t.ID).scale.x/5);alarmTops.set(t.ID,renderedHeight);if(alarmMesh&&lastStates.get(t.ID)?.startsWith('alarm|'))refreshAlarms();loaded++;if(boundaryFitError!==null){boundaryCustomLoaded++;boundaryFitMaxError=Math.max(boundaryFitMaxError,boundaryFitError);publishBoundaryCounts()}loadedOrder.push(t.ID);setModelState(t.ID,'loaded');publishLoadCounters();maxModelHeight=Math.max(maxModelHeight,renderedHeight);if(selectedID===t.ID)selectTile(t.ID);if(focusedID===t.ID)focusTile(t.ID);schedule()
  }catch{failed++;setModelState(t.ID,'asset_budget_or_invalid')}}else{setModelState(t.ID,'no_model')}
 }if(!dead&&!lost){queueMicrotask(()=>{if(!dead&&!lost)finishPartUnavailable()});publishLoadCounters();publishPriority();host.dataset.renderMode=(partialLinks||skipped||failed||(!assetPreview&&labels.size<labelTargets))?'degraded':'ready';status.textContent='空间模型 · '+ts.length+' 个对象 / '+loaded+' 个 GLB'+(partialLinks?' · 连线 '+linkCount+'/'+relevantLinks.length+'（部分未绘制）':'')+(failed?' · '+failed+' 项使用占位或默认材质':'')+(skipped?' · '+skipped+' 个模型超预览预算（显示占位）':'')+(!assetPreview&&labels.size<labelTargets?' · 标签 '+labels.size+'/'+labelTargets+'（可用目录选择）':'')+(assetPreview?' · 已生成模型预览 / 拖动旋转':panorama?(isFactory?' · 单击建筑进入车间'+(!options.groundTexture||options.groundTexture==='builtin:concrete048-color'?' · 道路为布局示意':''):' · 单击设备查看详情 / 开放屋顶示意'):' · 拖动旋转 / 单击选择 / 双击对象'+(page==='factory'?'进入车间':'查看属性'));if(visit)status.textContent=host.dataset.renderMode==='degraded'?'部分模型以示意形状展示，仍可查看导览。':isFactory?'点击建筑，探索车间':'点击设备，查看用途';if(floorLevel)status.textContent+=' · '+floorLevel.Name+' · 标高 '+floorDatum+' m · 楼板/剖面示意';if(schematicStoreys)status.textContent+=' · 多楼层体块示意';if(ts.some(t=>officeExterior(t)&&floorSpecs(t).length))status.textContent+=' · 行政楼外观保留三层模型，设计楼层与模型高度可能不一致';if(bm&&host.dataset.renderBaseMap==='unavailable')status.textContent+=' · 底图暂不可显示，请核对资产或预览预算';if(host.dataset.renderGroundTextureStatus==='unavailable')status.textContent+=' · 地坪贴图暂不可显示';if(objectTextureUnsupported.size)status.textContent+=' · '+objectTextureUnsupported.size+' 项选定贴图未应用（专用部件、缺少UV或资源不可用）';if(raisedSupports)status.textContent+=' · 架空支腿示意，未进行结构校核'+(raisedSupportRoadConflicts?'（'+raisedSupportRoadConflicts+' 个设计支腿可能占道，请核对）':'');if((panorama||explicitSpatial)&&!interacted)fit();schedule()}})().catch(()=>{if(!dead&&!lost){queueMicrotask(()=>{if(!dead&&!lost)finishPartUnavailable()});host.dataset.renderMode='degraded';status.textContent='部分资产加载失败，目录仍可查看'}});
 let partRows=[],partByName=new Map(),partByNode=new Map(),partMoves=[],partMoveByNode=new Map(),partInfo={status:detailView?'loading':'ready',canExplode:false,explodableCount:0,ambiguous:[],mode:'unavailable'},partHelper=null,alarmHelpers=[],partSelected='',partAlarmNames=[],alarmSignature=null;
 function publishPartInfo(){host.dataset.renderPartCount=String(partRows.length);host.dataset.renderExplodableCount=String(partInfo.explodableCount);host.dataset.renderPartMode=partInfo.mode;host.dataset.renderPartStatus=partInfo.status;host.dataset.renderAmbiguousPartCount=String(partInfo.ambiguous.length);options.onParts?.(partRows.map(p=>p.name),{...partInfo,ambiguous:[...partInfo.ambiguous]})}
 function finishPartUnavailable(){if(detailView&&partInfo.status==='loading'){partInfo={...partInfo,status:'failed'};publishPartInfo()}}
 if(detailView)publishPartInfo();
 function setupParts(root){const result=analyseParts(T,root);partRows=result.parts;partByName=new Map(partRows.map(p=>[p.name,p]));partByNode=result.byNode;partMoves=result.moves;partMoveByNode=new Map(partMoves.map(p=>[p.node,p]));partInfo=result.info;alarmSignature=null;host.dataset.explode='0';publishPartInfo();selectPart(partSelected);setPartAlarms(partAlarmNames)}
 function removeHelper(h){if(h){scene.remove(h);h.geometry.dispose();h.material.dispose()}}
 function selectPart(name){partSelected=typeof name==='string'?name:'';removeHelper(partHelper);partHelper=null;const p=partByName.get(partSelected);if(p){partHelper=new T.BoxHelper(p.node,0x56d2c5);scene.add(partHelper)}host.dataset.selectedPart=p?.name||'';schedule();return !!p}
 function setPartAlarms(names){partAlarmNames=Array.isArray(names)?[...new Set(names.filter(n=>typeof n==='string'))]:[];const visible=partAlarmNames.filter(n=>partByName.has(n)).sort().slice(0,64),signature=JSON.stringify(visible);if(signature===alarmSignature)return;alarmSignature=signature;alarmHelpers.forEach(removeHelper);alarmHelpers=[];if(detailView&&!visit){for(const name of visible){const p=partByName.get(name);const h=new T.BoxHelper(p.node,0xf45145);scene.add(h);alarmHelpers.push(h)}}host.dataset.partAlarmIndicators=String(alarmHelpers.length);schedule()}
 function explode(value){if(!detailView||!partInfo.canExplode)return false;const v=Math.max(0,Math.min(1,Number(value)||0));for(const p of partMoves)p.node.position.copy(p.origin).addScaledVector(p.delta,v);scene.updateMatrixWorld(true);partHelper?.update();alarmHelpers.forEach(h=>h.update());host.dataset.explode=String(v);schedule();return true}
 let start=null,rightStart=null,highlight=null,selectedID=null,focusedID=null;const pointers=new Set();
 function selectTile(id){selectedID=id;if(id)prioritize(id);if(highlight){scene.remove(highlight);highlight.geometry.dispose();highlight.material.dispose();highlight=null}const body=clickable.find(a=>a.userData.studioTile===id&&!a.isSprite);if(body&&!visit&&!detailView){highlight=new T.BoxHelper(body,0x83d8ce);scene.add(highlight)}schedule()}
 function focusTile(id){if(dead||lost)return false;const body=clickable.find(a=>a.userData.studioTile===id&&!a.isSprite);if(!body)return false;selectTile(id);focusedID=id;interacted=true;if(dashboardMode&&dashboardFit(id))return true;body.updateMatrixWorld(true);const box=new T.Box3().setFromObject(body),size=box.getSize(new T.Vector3()),center=box.getCenter(new T.Vector3());if(!Number.isFinite(size.x+size.y+size.z))return false;const sprite=screenLabelOptIn&&screenMode?labels.get(id):null,minY=explicitSpatial?box.min.y:0,spanX=Math.max(size.x*1.20,1,sprite?sprite.scale.x+2*Math.abs(sprite.position.x-center.x):0),spanZ=Math.max(size.z*1.20,1,sprite?sprite.scale.x+2*Math.abs(sprite.position.z-center.z):0),h=Math.max(explicitSpatial?Math.max(size.y*1.25,1):Math.max(box.max.y*1.10,size.y*1.25,1),sprite?(sprite.position.y+sprite.scale.y*.65-minY)*1.08:0);ctrl.target.copy(panoramaFrame(T,camera,spanX,spanZ,center.x,center.z,h,false,minY));if(visit){camera.near=Math.max(.08,camera.position.distanceTo(ctrl.target)/70);camera.updateProjectionMatrix()}ctrl.update();schedule();return true}
 function hitTest(e){if(dead||lost)return {};const b=r.domElement.getBoundingClientRect(),p=new T.Vector2((e.clientX-b.left)/b.width*2-1,-(e.clientY-b.top)/b.height*2+1),ray=new T.Raycaster();ray.setFromCamera(p,camera);
 if(!detailView&&alarmMesh?.visible){
  const hit=ray.intersectObject(alarmMesh,false)[0];
  if(hit&&alarmTiles[hit.instanceId])return {t:alarmTiles[hit.instanceId],hit}
 }
 const hit=ray.intersectObjects(detailView?clickable.filter(o=>!o.isSprite):clickable,true)[0];let o=hit?.object;while(o&&!o.userData.studioTile)o=o.parent;const t=ts.find(t=>t.ID===o?.userData.studioTile);return {t,hit}}function pick(e,open){const {t,hit}=hitTest(e);if(!t)return;if(detailView){let n=hit.object,nearest=null,branch=null;while(n){if(!nearest)nearest=partByNode.get(n)||null;if(!branch)branch=partMoveByNode.get(n)||null;n=n.parent}const part=branch||nearest;selectPart(part?.name||'');options.onPartSelect?.(part?.name||'');return}selectTile(t.ID);options.onSelect(t,open);schedule()}
 r.domElement.style.cursor='grab';r.domElement.addEventListener('pointerdown',e=>{pointers.add(e.pointerId);if(pointers.size>1&&start)start.moved=true;else if(e.button===0)start={x:e.clientX,y:e.clientY,id:e.pointerId,moved:false};if(options.onContextMenu&&e.button===2)rightStart={x:e.clientX,y:e.clientY,id:e.pointerId,moved:false};r.domElement.style.cursor='grabbing'});
 r.domElement.addEventListener('pointermove',e=>{if(start&&Math.hypot(e.clientX-start.x,e.clientY-start.y)>6)start.moved=true;if(rightStart&&Math.hypot(e.clientX-rightStart.x,e.clientY-rightStart.y)>6)rightStart.moved=true});r.domElement.addEventListener('pointercancel',e=>{pointers.delete(e.pointerId);start=null;rightStart=null;r.domElement.style.cursor='grab'});r.domElement.addEventListener('pointerup',e=>{pointers.delete(e.pointerId);r.domElement.style.cursor='grab';if(rightStart?.id===e.pointerId){const q=rightStart;rightStart=null;if(!q.moved&&Math.hypot(e.clientX-q.x,e.clientY-q.y)<=6)options.onContextMenu(hitTest(e).t||null,e.clientX,e.clientY)}});r.domElement.addEventListener('contextmenu',e=>e.preventDefault(),{capture:true});
 r.domElement.addEventListener('click',e=>{if(start&&!start.moved&&Math.hypot(e.clientX-start.x,e.clientY-start.y)<6){pick(e,false)}start=null});if(!panorama)r.domElement.addEventListener('dblclick',e=>pick(e,true));
 resize();fit();preparePriorityLabels();status.textContent=visit?'正在准备空间模型…':'模型按序加载 · 设计数据，不代表真实运行状态';
 return{fit,setStates,setScreenMode,setDashboardFrame,setDashboardTheme,setMotion,motionState(){return{enabled:motionEnabled,speed:motionSpeed,rigs:motionRigs.length}},selectTile,focusTile,prioritize,explode,selectPart,setPartAlarms,parts(){return partRows.map(p=>p.name)},partInfo(){return{...partInfo,ambiguous:[...partInfo.ambiguous]}},dimensions(id){return dimensions.get(id)?.slice()||null},toggleShell(){shell.visible=!shell.visible;schedule();return shell.visible},zoom(f){focusedID=null;interacted=true;camera.position.sub(ctrl.target).multiplyScalar(f).add(ctrl.target);ctrl.update();schedule()},dispose(){if(dead)return;dead=true;ac.abort();cancelAnimationFrame(raf);ro.disconnect();document.removeEventListener('visibilitychange',schedule);ctrl.dispose();r.domElement.removeEventListener('webglcontextlost',contextLost);r.domElement.removeEventListener('webglcontextrestored',contextRestored);alarmMesh?.dispose?.();disposeObject(scene);for(const p of modelCache.values())p.then(o=>{disposeObject(o)}).catch(()=>{});for(const p of textureCache.values())p.then(t=>t?.dispose()).catch(()=>{});materials.forEach(m=>m.dispose());r.dispose();r.forceContextLoss?.();host.replaceChildren();if(dashboardMode){host.style.backgroundColor='';host.style.backgroundImage='';host.style.backgroundSize=''}modelCache.clear();textureCache.clear();textureViews.forEach(t=>t.dispose());textureViews.clear()}}
}
// Independent thumbnails never create a map preview, animation loop, or multiple
// WebGL contexts. A bounded serial queue shares one short-lived offscreen canvas.
const thumbQueue=[];let thumbBusy=false,thumbRenderer=null,thumbRetire=0;
const thumbLimit=Object.freeze({queue:32,bytes:24*1048576,accessors:1500000,pixels:16*1024*1024,meshes:512,triangles:500000,timeout:12000});
function retireThumbnailRenderer(){clearTimeout(thumbRetire);if(!thumbRenderer)return;const r=thumbRenderer;thumbRenderer=null;try{r.dispose();r.forceContextLoss?.()}catch{}}
function disposeThumbnailObject(obj){if(!obj)return;const gs=new Set(),ms=new Set(),ts=new Set();obj.traverse(n=>{if(n.geometry)gs.add(n.geometry);for(const m of (Array.isArray(n.material)?n.material:[n.material]))if(m){ms.add(m);for(const k in m)if(m[k]?.isTexture)ts.add(m[k])}});gs.forEach(g=>g.dispose());ms.forEach(m=>m.dispose());ts.forEach(t=>{t.dispose();t.image?.close?.()})}
function thumbnailAssetURL(a){if(!a||typeof a.URL!=='string')return null;try{const u=new URL(a.URL,location.origin);if(u.origin!==location.origin||u.username||u.password||u.hash||u.search)return null;return /^(?:\/assets\/glb\/[a-zA-Z0-9_-]+\.glb|\/api\/studio\/(?:assets\/[a-zA-Z0-9_-]+|(?:runtime|visit)\/[a-zA-Z0-9_-]+\/assets\/[a-zA-Z0-9_-]+))$/.test(u.pathname)?u.href:null}catch{return null}}
function thumbnailGLBMetadata(ab){const m=modelMeta(ab);if(m.accessors>thumbLimit.accessors||m.pixels>thumbLimit.pixels)throw Error('thumbnail decoded budget');const v=new DataView(ab),n=v.getUint32(12,true),d=JSON.parse(new TextDecoder().decode(new Uint8Array(ab,20,n)));
 // A GLB thumbnail is self-contained. External/data URIs and extensions
 // that might cause an external decoder/fetch are rejected before parsing.
 if((d.buffers||[]).some(b=>b.uri!=null)||(d.images||[]).some(i=>i.uri!=null))throw Error('thumbnail external GLB');
 const used=d.extensionsUsed||[];if(!Array.isArray(used)||used.some(e=>['KHR_draco_mesh_compression','EXT_meshopt_compression','KHR_texture_basisu'].includes(e)))throw Error('thumbnail decoder unavailable');
 return m;
}
async function renderThumbnailNow(opts){const T=window.THREE;if(!T||opts.signal?.aborted)return null;const width=Math.max(96,Math.min(320,Math.round(Number(opts.width)||240))),height=Math.max(80,Math.min(240,Math.round(Number(opts.height)||150))),t=opts.tile;let obj=null,scene=null;
 const ac=new AbortController(),stop=()=>ac.abort(),timeout=setTimeout(stop,thumbLimit.timeout);opts.signal?.addEventListener('abort',stop,{once:true});
 try{if(!t||typeof t!=='object')return null;
  if(t.Model){const asset=Array.isArray(opts.assets)?opts.assets.find(a=>a?.ID===t.Model):null,url=thumbnailAssetURL(asset);if(!url||Number(asset.Size)>thumbLimit.bytes)return null;
   const response=await fetch(url,{method:'GET',headers:typeof opts.headers==='function'?opts.headers():{},credentials:'same-origin',redirect:'error',signal:ac.signal});if(!response.ok)return null;
   const ab=await boundedBuffer(response,thumbLimit.bytes);thumbnailGLBMetadata(ab);if(ac.signal.aborted)return null;
   const manager=new T.LoadingManager();manager.setURLModifier(url=>{if(typeof url==='string'&&url.startsWith('blob:'))return url;throw Error('thumbnail external resource denied')});
   obj=await new Promise((resolve,reject)=>{let done=false;const stop=()=>{if(done)return;done=true;reject(Error('thumbnail canceled'))};ac.signal.addEventListener('abort',stop,{once:true});const complete=(value,error)=>{ac.signal.removeEventListener('abort',stop);if(done){disposeThumbnailObject(value);return}done=true;if(error)reject(error);else resolve(value)};if(ac.signal.aborted){stop();return}try{new T.GLTFLoader(manager).parse(ab,'',g=>complete(g.scene),e=>complete(null,e))}catch(e){complete(null,e)}});
  }else{
   const unit=Number(opts.unit)||1,w=Number(t.W)*unit,d=Number(t.D)*unit;if(!Number.isFinite(w+d)||w<=0||d<=0)return null;
   // Use representative capped dimensions; never allocate an unbounded scene
   // from a user-supplied procedural template. Static built-ins pass original W/D.
   if(Math.max(w,d)>512||Math.min(w,d)>64)return null;const tile={...t};tile.Flat=!!tile.Flat||['road','parking','green'].includes(tile.AreaKind);
   obj=buildAreaDecor(T,tile,w,d,{outdoor:true});
  }
  if(!obj||ac.signal.aborted)return null;const cost=geometryCost(obj);if(!cost.meshes||cost.meshes>thumbLimit.meshes||cost.triangles>thumbLimit.triangles)return null;
  obj.updateMatrixWorld(true);const b=new T.Box3().setFromObject(obj),sz=b.getSize(new T.Vector3()),center=b.getCenter(new T.Vector3());if(b.isEmpty()||!Number.isFinite(sz.x+sz.y+sz.z)||Math.max(sz.x,sz.y,sz.z)<=1e-6)return null;
  // Normalize only overall scene size to avoid extreme uploaded units. Keep
  // original shape, materials and orientation; no placeholder or text glyphs.
  const span=Math.max(sz.x,sz.y,sz.z),wrap=new T.Group();wrap.add(obj);obj.position.sub(center);wrap.scale.setScalar(1/span);scene=new T.Scene();scene.background=new T.Color(!t.Model&&t.AreaKind==='windturbine'?'#a8b6c0':'#e5e9ec');scene.add(wrap);
  scene.add(new T.HemisphereLight(0xf5f8ff,0x74838f,2.05));const light=new T.DirectionalLight(0xfffbef,3.0);light.position.set(3,5,4);scene.add(light);const fill=new T.DirectionalLight(0xd6e7ff,.55);fill.position.set(-3,2,-4);scene.add(fill);
  const camera=new T.OrthographicCamera(-1,1,1,-1,.01,20);camera.position.set(2.8,2.35,3.25);camera.lookAt(0,0,0);camera.updateMatrixWorld(true);wrap.updateMatrixWorld(true);
  const bbox=new T.Box3().setFromObject(wrap),pts=[];for(const x of [bbox.min.x,bbox.max.x])for(const y of [bbox.min.y,bbox.max.y])for(const z of [bbox.min.z,bbox.max.z])pts.push(new T.Vector3(x,y,z).applyMatrix4(camera.matrixWorldInverse));
  const minX=Math.min(...pts.map(p=>p.x)),maxX=Math.max(...pts.map(p=>p.x)),minY=Math.min(...pts.map(p=>p.y)),maxY=Math.max(...pts.map(p=>p.y)),asp=width/height,w=Math.max(maxX-minX,(maxY-minY)*asp,.04)*1.18,h=w/asp,cx=(minX+maxX)/2,cy=(minY+maxY)/2;
  Object.assign(camera,{left:cx-w/2,right:cx+w/2,bottom:cy-h/2,top:cy+h/2});camera.updateProjectionMatrix();if(ac.signal.aborted)return null;
  if(!thumbRenderer||thumbRenderer.getContext().isContextLost()){retireThumbnailRenderer();thumbRenderer=new T.WebGLRenderer({antialias:true,alpha:false,preserveDrawingBuffer:true});thumbRenderer.setPixelRatio(1);thumbRenderer.toneMapping=T.ACESFilmicToneMapping;thumbRenderer.toneMappingExposure=1.0}
  thumbRenderer.setSize(width,height,false);thumbRenderer.render(scene,camera);return await new Promise(resolve=>{let done=false;const finish=b=>{if(done)return;done=true;ac.signal.removeEventListener('abort',cancel);resolve(b)};const cancel=()=>finish(null);ac.signal.addEventListener('abort',cancel,{once:true});if(ac.signal.aborted){cancel();return}thumbRenderer.domElement.toBlob(b=>finish(ac.signal.aborted?null:b),'image/png')});
 }catch{return null}finally{clearTimeout(timeout);opts.signal?.removeEventListener('abort',stop);if(scene)scene.remove(...scene.children);disposeThumbnailObject(obj);thumbRenderer?.renderLists?.dispose()}
}
async function drainThumbnails(){if(thumbBusy)return;thumbBusy=true;clearTimeout(thumbRetire);try{while(thumbQueue.length){const {opts,resolve}=thumbQueue.shift();resolve(opts.signal?.aborted?null:await renderThumbnailNow(opts))}}finally{thumbBusy=false;thumbRetire=setTimeout(retireThumbnailRenderer,1500)}}
function renderThumbnail(opts={}){if(!opts||typeof opts!=='object'||opts.signal?.aborted||thumbQueue.length>=thumbLimit.queue)return Promise.resolve(null);return new Promise(resolve=>{thumbQueue.push({opts,resolve});drainThumbnails()})}
window.StudioRenderer={createPreview,panoramaFrame,budgets,renderThumbnail,analyseParts,stampPartNames,dashboardCameraFrame,dashboardInsets,dashboardFreeRect};})();