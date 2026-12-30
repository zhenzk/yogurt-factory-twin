export const uid=()=>crypto.randomUUID?.()||('o'+Date.now().toString(36)+Math.random().toString(36).slice(2));
export const copyObject=x=>JSON.parse(JSON.stringify(x));
export const floorKey=(t,w)=>w?.Floors?.length?(t.FloorID||w.Floors[0].ID):'';
export function geometry(factory,workshop=null,activeFloor='',snapMeters=0){
const page=workshop?'workshop':'factory',floorList=()=>workshop?.Floors||[],hasFloorScope=()=>floorList().length>0,currentFloor=()=>floorList().find(f=>f.ID===activeFloor)||floorList()[0]||null,allTiles=()=>workshop?.Devices||(!workshop?factory?.Workshops||[]:[]),tiles=()=>hasFloorScope()?allTiles().filter(t=>floorKey(t,workshop)===currentFloor().ID):allTiles(),workshopBounds=()=>workshop&&(workshop.LocalBounds||hasFloorScope())?{w:Math.max(1,Math.floor(workshop.W*(factory.CellSize||1))),d:Math.max(1,Math.floor(workshop.D*(factory.CellSize||1)))}:null,outOfWorkshop=t=>{const b=workshopBounds();if(!b)return false;const q=footprintBounds(t);return q.minX<-1e-7||q.minZ<-1e-7||q.maxX>b.w+1e-7||q.maxZ>b.d+1e-7};
const elevation=t=>Number(t?.Elevation||0);
const declaredHeight=t=>Number(t?.OccupancyHeight||0);
const surface=t=>!!t?.Flat||t?.AreaKind==='road';
const effectiveHeight=t=>declaredHeight(t)||(surface(t)?.2:(t?.Floors||[]).reduce((v,f)=>Math.max(v,Number(f.Elevation)+Number(f.Height)),0));
const sameElevation=(a,b)=>Math.abs(elevation(a)-elevation(b))<=1e-6;
const clearance=t=>Number(t.RoadClearance||4.5);
function spatialCaption(t){const e=elevation(t),h=declaredHeight(t);return [e>0?'离地+'+precis(e)+'m':'',h>0?'高'+precis(h)+'m':''].filter(Boolean).join(' / ')}
function spatialError(t){const e=elevation(t),h=declaredHeight(t),r=Number(t.RoadClearance||0);if(!Number.isFinite(e)||e<0||e>200)return '标高请输入0–200m的有效数值。';if(!Number.isFinite(h)||h<0||h>250)return '占用高度请输入0–250m的有效数值。';if(e>0&&h===0)return '架空构件请同时填写占用高度（至少0.1m，例如标高5m、占用高度1.5m）。';if(h>0&&h<.1)return '占用高度若已指定，必须至少0.1m。';if(e+h>250)return '标高与占用高度之和不能超过250m。';if(!Number.isFinite(r)||r!==0&&(r<.5||r>30)||r&&(page==='workshop'||surface(t)))return '道路净空可留0使用默认4.5m，或填0.5–30m，仅限厂区非地坪构件。';if(surface(t)&&(e!==0||h>1))return '道路和地坪必须在0m，高度最多1m（0使用默认）。';const fs=t.Floors||[];if(fs.length&&(e+Math.max(...fs.map(f=>f.Elevation+f.Height))>250||h&&h<Math.max(...fs.map(f=>f.Elevation+f.Height))))return '占用高度不得小于最高楼层顶部。';if(page==='workshop'&&hasFloorScope()){const f=floorList().find(f=>f.ID===floorKey(t,workshop));if(!f||e+h>f.Height+1e-7||e>=f.Height)return '设备超出楼层设计高度，请调整标高与占用高度。'}return ''}
const LINEAR_KINDS=new Set(['fence','wall','road','piperack','trestle','gate']);
const isLinear=t=>!!t&&LINEAR_KINDS.has(t.AreaKind);
const isBoundary=t=>!!t&&t.Kind!=='equipment'&&['fence','wall'].includes(t.AreaKind);
const BOUNDARY_PORT_EPS=1e-6;
const DECOR_KINDS=new Set(['vehicle','fence','wall','gate','lamp','tree','charger','windturbine','solarcarport']);
const isVehicle=t=>t.AreaKind==='vehicle'||t.Model==='builtin:car'||t.Model==='builtin:truck';
const isDecor=t=>DECOR_KINDS.has(t.AreaKind)||isVehicle(t);
const overlapAllowed=(a,b)=>{const ae=elevation(a),be=elevation(b),ah=effectiveHeight(a),bh=effectiveHeight(b);if(ae===0&&be===0&&((isDecor(a)&&b.Flat)||(isDecor(b)&&a.Flat)))return true;if(surface(a)&&be>0)return bh>0&&be+1e-7>=ae+ah+clearance(b);if(surface(b)&&ae>0)return ah>0&&ae+1e-7>=be+bh+clearance(a);return ah>0&&bh>0&&(ae+ah<=be+1e-7||be+bh<=ae+1e-7)};
const sceneUnit=()=>page==='factory'?(Number(factory?.CellSize)||1):1;
function linearLimit(t,unit=sceneUnit()){return isLinear(t)&&Math.min(t.W,t.D)*unit<=64?Math.max(64,Math.min(512,Math.floor(512/unit))):64}
function tileSizeOK(t,unit=sceneUnit()){return t.W>=1&&t.D>=1&&Math.min(t.W,t.D)<=64&&Math.max(t.W,t.D)<=linearLimit(t,unit)}

function stepCell(){return snapMeters?snapMeters/sceneUnit():1}
function precis(v){return Number(v.toFixed(9))}
function snapCoord(v){return precis(Math.round(v/stepCell())*stepCell())}
function gridCell(p){const q=stepCell();return{x:precis(Math.floor((p.x+1e-9)/q)*q),z:precis(Math.floor((p.z+1e-9)/q)*q)}}
function anchorX(t){return t.X+(t.PositionOffsetX||0)+(isLinear(t)?t.CenterOffsetX||0:0)}
function anchorZ(t){return t.Z+(t.PositionOffsetZ||0)+(isLinear(t)?t.CenterOffsetZ||0:0)}
function preciseAnchor(t,x,z){t.X=Math.round(x);t.Z=Math.round(z);if(isLinear(t)){t.CenterOffsetX=precis(x-t.X);t.CenterOffsetZ=precis(z-t.Z);t.PositionOffsetX=t.PositionOffsetZ=0}else{t.PositionOffsetX=precis(x-t.X);t.PositionOffsetZ=precis(z-t.Z)}return t}
function footprint(t){const r=isLinear(t)?(t.Rotation||0)*Math.PI/180:0,c=Math.cos(r),s=Math.sin(r);return{x:anchorX(t)+t.W/2,z:anchorZ(t)+t.D/2,u:[c,-s],v:[s,c],hw:t.W/2,hd:t.D/2}}
const dot=(x,z,a)=>x*a[0]+z*a[1];
function footprintRadius(q,a){return q.hw*Math.abs(dot(...q.u,a))+q.hd*Math.abs(dot(...q.v,a))}
function footprintBounds(t){const q=footprint(t),rx=footprintRadius(q,[1,0]),rz=footprintRadius(q,[0,1]);return{minX:q.x-rx,maxX:q.x+rx,minZ:q.z-rz,maxZ:q.z+rz}}
function footprintContains(t,x,z){if(!isLinear(t))return x>=anchorX(t)&&x<anchorX(t)+t.W&&z>=anchorZ(t)&&z<anchorZ(t)+t.D;const q=footprint(t);return Math.abs(dot(x-q.x,z-q.z,q.u))<=q.hw+1e-7&&Math.abs(dot(x-q.x,z-q.z,q.v))<=q.hd+1e-7}
function footprintOverlap(a,b){if(boundaryJoint(a,b))return false;if(!isLinear(a)&&!isLinear(b))return anchorX(a)<anchorX(b)+b.W-1e-7&&anchorX(b)<anchorX(a)+a.W-1e-7&&anchorZ(a)<anchorZ(b)+b.D-1e-7&&anchorZ(b)<anchorZ(a)+a.D-1e-7;const q=footprint(a),r=footprint(b);return[q.u,q.v,r.u,r.v].every(axis=>Math.abs(dot(q.x-r.x,q.z-r.z,axis))<footprintRadius(q,axis)+footprintRadius(r,axis)-1e-7)}
function overlap(t,skip){return allTiles().some(u=>u.ID!==skip&&(!hasFloorScope()||floorKey(t,workshop)===floorKey(u,workshop))&&footprintOverlap(t,u)&&!overlapAllowed(t,u))}
const pickTiles=(x,z)=>tiles().filter(t=>footprintContains(t,x,z)).sort((a,b)=>(Number(!!a.Flat)-Number(!!b.Flat))||(elevation(b)-elevation(a))||(a.W*a.D-b.W*b.D));
const pickTile=(x,z)=>pickTiles(x,z)[0]||null;
const canJoinKind=t=>isBoundary(t)||t&&['trestle','piperack'].includes(t.AreaKind);
function linearPorts(t){const q=linearGeometry(t);return [-1,1].map(side=>({side,x:q.cx+q.dir[0]*q.len/2*side,z:q.cz+q.dir[1]*q.len/2*side,out:[q.dir[0]*side,q.dir[1]*side]}))}
function setLinearCenter(t,cx,cz){const a={...t};a.X=Math.round(cx-a.W/2);a.Z=Math.round(cz-a.D/2);a.CenterOffsetX=Number((cx-a.X-a.W/2).toFixed(9));a.CenterOffsetZ=Number((cz-a.Z-a.D/2).toFixed(9));a.PositionOffsetX=a.PositionOffsetZ=0;return a}
// A boundary joint is a design-endpoint intersection, not arbitrary decor overlap.
// This mirrors studio_linear.go: count coincident pairs before angle validation.
function boundaryCompatible(t,o,a,b){const w=Math.max(Math.min(t.W,t.D),Math.min(o.W,o.D));if(!(w>0)||Math.max(t.W,t.D)<2*w||Math.max(o.W,o.D)<2*w)return '构件太短或太宽，不能安全转角吸附';if(dot(...a.out,b.out)>Math.SQRT1_2+1e-8)return '端点朝向过近（转角小于45°），未吸附';return ''}
function boundaryJoint(a,b){if(!isBoundary(a)||!isBoundary(b)||!sameElevation(a,b)||a.ID&&a.ID===b.ID)return false;const hits=[];for(const p of linearPorts(a))for(const q of linearPorts(b))if(Math.hypot(p.x-q.x,p.z-q.z)<=BOUNDARY_PORT_EPS)hits.push([p,q]);return hits.length===1&&!boundaryCompatible(a,b,...hits[0])}
function boundaryAmbiguous(t,all){if(!isBoundary(t))return false;const peers=all.filter(o=>o.ID!==t.ID&&isBoundary(o)&&sameElevation(t,o));return linearPorts(t).some(a=>{let count=0;for(const o of peers)for(const b of linearPorts(o))if(Math.hypot(a.x-b.x,a.z-b.z)<=BOUNDARY_PORT_EPS&&++count>1)return true;return false})}
function joinCompatibility(t,o,a,b){if(!sameElevation(t,o))return '标高不同，未吸附';if(isBoundary(t)&&isBoundary(o))return boundaryCompatible(t,o,a,b);if(t.AreaKind!==o.AreaKind)return'类型不同，未吸附';if(t.Model||o.Model)return'自有GLB端口需人工核对，未自动拼接';if(Math.min(t.W,t.D)!==Math.min(o.W,o.D))return'宽度不同，未吸附';if(Math.abs((t.ModelY||0)-(o.ModelY||0))>1e-7||Math.abs((t.ModelScale||1)-(o.ModelScale||1))>1e-7)return'高度或竖向比例不同，未吸附';if(dot(...a.out,b.out)>-0.99999999)return'端点朝向不共线相向，未吸附';return ''}
function nearestJoin(t,all,tol,side=null){if(!canJoinKind(t))return null;const boundary=isBoundary(t),peers=all.filter(o=>o.ID!==t.ID&&canJoinKind(o)&&isBoundary(o)===boundary&&sameElevation(t,o));let nearest=null,matched=null;for(const a of linearPorts(t)){if(side!==null&&a.side!==side)continue;for(const o of peers){for(const b of linearPorts(o)){const dist=Math.hypot(a.x-b.x,a.z-b.z);if(dist>tol&&(snapCoord(a.x)!==snapCoord(b.x)||snapCoord(a.z)!==snapCoord(b.z)))continue;const reason=joinCompatibility(t,o,a,b),hit={a,b,o,dist,reason};if(!nearest||dist<nearest.dist)nearest=hit;if(!reason&&(!matched||dist<matched.dist))matched=hit}}}
 // Do not snap a third segment to a joint already shared by two others. This
 // also makes a cluster of identical target endpoints intentionally ambiguous.
 if(boundary&&matched&&peers.some(o=>o.ID!==matched.o.ID&&linearPorts(o).some(p=>Math.hypot(p.x-matched.b.x,p.z-matched.b.z)<=BOUNDARY_PORT_EPS)))return {...matched,reason:'此边界端点已有连接或多个候选，请选择另一端'};
 return matched||nearest}
function joinHint(t,o){return isBoundary(t)?(t.Model||o.Model?'厂界设计端点已吸附 · 自有模型请核对实际收口':'厂界端点已吸附 · 围墙/栅栏连续转角'):'端点已吸附 · 两段独立连续拼接'}
function snapMovedLinear(candidate,raw,all,tol){const hit=nearestJoin(raw,all,tol);if(!hit)return {tile:candidate};if(hit.reason)return {tile:candidate,hint:hit.reason,point:hit.b};const q=linearGeometry(raw),tile=setLinearCenter(raw,q.cx+hit.b.x-hit.a.x,q.cz+hit.b.z-hit.a.z);return{tile,joined:true,hint:joinHint(raw,hit.o),point:hit.b,other:hit.o.Name}}
function snapResizedLinear(original,candidate,side,all,tol){const hit=nearestJoin(candidate,all,tol,side);if(!hit)return {tile:candidate};if(hit.reason)return{tile:candidate,hint:hit.reason,point:hit.b};const q=linearGeometry(original),fixed=linearPorts(original).find(x=>x.side===-side),dx=hit.b.x-fixed.x,dz=hit.b.z-fixed.z,projection=dot(dx,dz,q.dir)*side,perpendicular=Math.abs(dot(dx,dz,q.perp)),length=Math.round(projection),minLength=Math.max(2,q.wid+(original.W<original.D?1:0));if(perpendicular>BOUNDARY_PORT_EPS||Math.abs(projection-length)>BOUNDARY_PORT_EPS||length<minLength||length>linearLimit(original))return{tile:candidate,hint:'端点接近，但固定端与目标并非整格共线；可移动整段对齐',point:hit.b};const tile=resizeLinearEnd(original,side,q.dir[0]*side*(length-q.len),q.dir[1]*side*(length-q.len));if(isBoundary(tile)&&!boundaryJoint(tile,hit.o))return{tile:candidate,hint:'尺寸或角度不适合连接，请调整整段',point:hit.b};return{tile,joined:true,hint:joinHint(tile,hit.o)+' · 对端保持固定',point:hit.b,other:hit.o.Name}}
function linearGeometry(t){const f=footprint(t),len=Math.max(t.W,t.D),wid=Math.min(t.W,t.D),dir=t.W>=t.D?f.u:f.v;let perp=[-dir[1],dir[0]];if(perp[1]>0||(perp[1]===0&&perp[0]<0))perp=[-perp[0],-perp[1]];return{cx:f.x,cz:f.z,len,wid,dir,perp,ang:Math.atan2(dir[1],dir[0])}}
function resizeLinearEnd(t,side,dx,dz){const q=linearGeometry(t),len=Math.max(Math.max(2,q.wid+(t.W<t.D?1:0)),Math.min(linearLimit(t),Math.round(q.len+side*dot(dx,dz,q.dir)))),a={...t};if(t.W>=t.D)a.W=len;else a.D=len;const change=side*(len-q.len)/2,cx=q.cx+q.dir[0]*change,cz=q.cz+q.dir[1]*change;a.X=Math.round(cx-a.W/2);a.Z=Math.round(cz-a.D/2);a.CenterOffsetX=Number((cx-a.X-a.W/2).toFixed(9));a.CenterOffsetZ=Number((cz-a.Z-a.D/2).toFixed(9));a.PositionOffsetX=a.PositionOffsetZ=0;return a}

function check(t){if(!t.Name?.trim()||!Number.isFinite(anchorX(t)+anchorZ(t))||Math.abs(anchorX(t))>100000||Math.abs(anchorZ(t))>100000||!Number.isInteger(t.W)||!Number.isInteger(t.D)||!Number.isInteger(t.Rotation||0)||!tileSizeOK(t))return '名称、坐标或设计占地无效';const e=spatialError(t);if(e)return e;if(outOfWorkshop(t))return '超出车间边界';if(boundaryAmbiguous(t,allTiles().filter(u=>!hasFloorScope()||floorKey(t,workshop)===floorKey(u,workshop))))return '厂界端点已有连接';if(overlap(t,t.ID))return '占地重叠或架空净空不足';return ''}
return {tiles,allTiles,currentFloor,hasFloorScope,workshopBounds,outOfWorkshop,sceneUnit,stepCell,precis,snapCoord,gridCell,anchorX,anchorZ,preciseAnchor,footprint,footprintBounds,footprintContains,footprintOverlap,overlap,overlapAllowed,pickTiles,isLinear,isBoundary,canJoinKind,linearGeometry,linearLimit,tileSizeOK,linearPorts,resizeLinearEnd,snapMovedLinear,snapResizedLinear,check,surface,elevation,declaredHeight,effectiveHeight,spatialCaption};
}
export const AREA_TEMPLATES=[
 ['生产车间','车间','builtin:factorybuilding',24,14,'#728888','workshop',false,'workshop'],
 ['供能车间','车间','builtin:energybuilding',18,10,'#8a7f6a','workshop',false,'energy'],
 ['仓库','建筑','builtin:warehousebuilding',20,12,'#7a8699','workshop',false,'warehouse'],
 ['冷库','建筑','builtin:coldstore',18,12,'#6f8fa3','workshop',false,'coldstore'],
 ['办公楼','建筑','builtin:factorybuilding',16,10,'#93a1ad','workshop',false,'office'],
 ['三层行政楼','建筑','builtin:officebuilding',16,10,'#93a1ad','workshop',false,'office'],
 ['停车场','室外','',20,12,'#4c565e','workshop',true,'parking'],
 ['道路','室外','',24,4,'#3d444b','workshop',true,'road'],
 ['绿化','室外','',12,8,'#5d7d5a','workshop',true,'green'],
 ['栅栏','室外','',16,1,'#7d8a8f','workshop',false,'fence'],
 ['围墙','室外','',16,1,'#9a948a','workshop',false,'wall'],
 ['大门','室外','',8,2,'#6b7a85','workshop',false,'gate'],
 ['路灯','室外','',1,1,'#c9b458','equipment',false,'lamp'],
 ['厂区标识牌','室外','builtin:site-sign',2,1,'#7d8a94','equipment',false,'sign'],
 ['消防栓','室外','builtin:firehydrant',1,1,'#b34942','equipment',false,'hydrant'],
 ['景观树','室外','builtin:landscapetree',3,3,'#4e7a4a','equipment',false,'tree'],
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
].map(([Name,Category,Model,WidthMeters,DepthMeters,Color,Kind,Flat,AreaKind])=>({ID:'area:'+Name,Name,Category,ModelName:'区域模板',WidthMeters,DepthMeters,Available:true,Area:true,Tile:{Kind,Model,Color,Flat,AreaKind,Points:[]},OfficeExample:Name==='三层行政楼'}));
export function fillOfficeExample(tile){const levels=['1F 接待大厅','2F 协同办公','3F 培训会议'],areas=['接待功能区（示意）','协同办公区（示意）','培训会议区（示意）'],colors=['#87a5bd','#9aaf9e','#b5a2be'];tile.Elevation=0;tile.OccupancyHeight=12;tile.RoadClearance=0;tile.Floors=levels.map((Name,i)=>({ID:uid(),Name,Elevation:i*4,Height:4}));tile.Devices=tile.Floors.map((f,i)=>({ID:uid(),Kind:'equipment',Name:areas[i],X:2,Z:2,W:10,D:6,Rotation:0,Color:colors[i],Model:'',Texture:'',ModelScale:1,OccupancyHeight:.12,FloorID:f.ID,Devices:[],Points:[]}));return tile}
// Legacy point IDs were local to their owner. Never infer an owner from
// traversal order, even when one of the matching devices is currently offline.
export const tagKey=(tile,id)=>tile+':'+id;
export const tagRef=key=>{const [TileID,PointID]=key.split(':');return {TileID,PointID}};
export function tagSelection(tile,tag=tile?.DataTag){
 if(!tag)return [];
 if(tag.Refs?.length)return tag.Refs.map(r=>tagKey(r.TileID,r.PointID));
 const owners=new Map();
 for(const t of [tile,...(tile?.Devices||[])])for(const p of t?.Points||[]){
  owners.set(p.ID,owners.has(p.ID)?'':t.ID)
 }
 return (tag.PointIDs||[]).map(id=>tagKey(owners.get(id)||'',id))
}
export function cloneTile(t){
 const c=copyObject(t),tiles=new Map(),points=new Map();
 function cloneStructure(old,next){
  next.ID=uid();tiles.set(old.ID,next.ID);
  delete next.LegacyDeviceID;
  next.Points=(old.Points||[]).map(p=>{
   const ID=uid();points.set(tagKey(old.ID,p.ID),{TileID:next.ID,PointID:ID});
   // Explicit demo profiles stay synthetic. Real/legacy channels use the
   // editor's existing unbound representation, with no active alarm rule.
   if(p.Source==='simulate')return {...p,ID};
   return {ID,Name:p.Name,Unit:p.Unit,Node:p.Node,Display:p.Display,Source:'mqtt',
    Address:'待接入（未配置精确源）',Min:0,Max:100,Base:50,PeriodSec:12,
    AlarmEnabled:false,AlarmLow:0,AlarmHigh:100}
  });
  next.Devices=next.Devices||[];
  next.Devices.forEach((child,i)=>cloneStructure(old.Devices[i],child));
  next.Connections=(old.Connections||[]).filter(l=>tiles.has(l.From)&&tiles.has(l.To))
   .map(l=>({...l,From:tiles.get(l.From),To:tiles.get(l.To)}));
  if(old.DataTag){
   const keys=tagSelection(old);
   next.DataTag.Refs=keys.map(k=>points.get(k)||{TileID:'',PointID:tagRef(k).PointID});
   delete next.DataTag.PointIDs
  }
 }
 cloneStructure(t,c);
 return c
}
