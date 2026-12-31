// Local rule fallback for the AI chat: direct edits, no preview step.
// The invisible preset (industrial layout/process/point norms) lives in the
// backend system prompt for real AI; these rules mirror the same norms.
// One sentence may carry several actions ("加2台发酵罐并绑点位，再把冷库
// 报警上限改6"): it is split into ordered segments executed sequentially on
// the same draft, so later segments see what earlier ones added. Batch
// numbering, copying a line/workshop, alarm-limit edits (one device or a
// whole class) and class-wide point binding are handled here too.
import {geometry,AREA_TEMPLATES,cloneTile,copyObject,uid} from './editor-geometry.js';

const clone=x=>JSON.parse(JSON.stringify(x));
function point(name,unit,min,max,base,alarmLow,alarmHigh){
  return {ID:uid(),Name:name,Unit:unit,Source:'simulate',Address:'',Node:'',Min:min,Max:max,Base:base,PeriodSec:5,
    AlarmEnabled:alarmLow!==undefined,AlarmLow:alarmLow??0,AlarmHigh:alarmHigh??0};
}
export function pointPresets(tile){
  const n=tile.Name||'';
  const status=point('运行状态','-',0,1,1),alarm=point('报警','-',0,1,0,undefined,1);
  if(/冷库|冷藏|冷链/.test(n))return [point('库温','℃',2,6,4,2,6),point('湿度','%RH',60,95,80),status,alarm];
  if(/发酵/.test(n))return [point('罐温','℃',30,45,37.5,35,40),point('液位','%',0,100,68),point('搅拌转速','rpm',0,60,30),point('pH','-',3.5,5.5,4.4,4.0,4.8),status,alarm];
  if(/灌装|填充/.test(n))return [point('灌装速度','杯/min',0,600,420),point('检重合格率','%',94,99.9,98.6,96,99.9),point('液位','%',0,100,72),status,alarm];
  if(/奶仓|储罐|罐/.test(n))return [point('液位','%',0,100,65),point('温度','℃',0,10,4,2,6),status,alarm];
  if(/杀菌|巴氏/.test(n))return [point('杀菌温度','℃',70,95,85,80,90),point('流量','t/h',0,30,18),status,alarm];
  if(/锅炉|蒸汽/.test(n))return [point('蒸汽压力','bar',0,16,8,5,12),point('水位','%',0,100,60),status,alarm];
  if(/空压/.test(n))return [point('排气压力','MPa',0,1.2,0.75,0.6,0.95),point('排气温度','℃',0,110,82),status,alarm];
  if(/CIP|清洗/.test(n))return [point('清洗温度','℃',20,90,75),point('电导率','mS/cm',0,80,45),status,alarm];
  if(/传送|输送|码垛|AGV|机器人/.test(n))return [point('速度','m/s',0,2,0.8),point('今日产量','件',0,100000,12000),status,alarm];
  return [point('温度','℃',0,80,36),point('压力','MPa',0,1.6,0.6),status,alarm];
}
function bindPoints(tile){
  tile.Points=tile.Points||[];
  const have=new Set(tile.Points.map(p=>p.Name));
  let added=0;
  for(const p of pointPresets(tile))if(!have.has(p.Name)){tile.Points.push(p);added++}
  return added;
}
function freeSpot(factory,workshop,tile){
  const geo=geometry(factory,workshop);
  for(let z=0;z<60;z++)for(let x=0;x<80;x++){
    const t={...tile};geo.preciseAnchor(t,x,z);
    if(!geo.check(t))return t;
  }
  return null;
}
function tileFromTemplate(t,wid,geo){
  let n=t.Area?{ID:uid(),Kind:'workshop',Name:t.Name,X:0,Z:0,W:4,D:3,Rotation:0,Color:'#83969d',Model:'',Texture:'',ModelScale:1,Devices:[],Points:[],...clone(t.Tile||{}),ID:uid(),Name:t.Name,Devices:[],Points:[],Texture:''}
    :cloneTile(t.Tile);
  n.Kind=wid?'equipment':n.Kind;n.Name=t.Name;
  if(geo){n.W=Math.max(1,Math.ceil((t.WidthMeters||4)/geo.sceneUnit()));n.D=Math.max(1,Math.ceil((t.DepthMeters||3)/geo.sceneUnit()))}
  if(wid){delete n.Floors;n.Devices=[]}
  return n;
}
const WORKSHOPS=[['原料预处理',10,7],['发酵车间',12,8],['灌装车间',12,8],['成品冷库',10,7],['动力站',8,6]];
function generateFactory(f,templates,text){
  const areas=[...templates.filter(t=>t.Area),...AREA_TEMPLATES];
  f.Workshops=[];f.Connections=[];
  let x=0;const ids=[];
  for(const [name,w,d] of WORKSHOPS){
    const t=areas.find(a=>name.includes(a.Name)||a.Name.includes(name.slice(0,2)));
    let tile=t?tileFromTemplate(t,'',geometry(f,null)):{ID:uid(),Kind:'workshop',Name:name,X:0,Z:0,W:w,D:d,Rotation:0,Color:'#7d94a6',Model:'builtin:factorybuilding',Texture:'',ModelScale:1,Devices:[],Points:[]};
    tile.Name=name;tile.Kind='workshop';tile.W=w;tile.D=d;tile.LocalBounds=true;tile.Devices=tile.Devices||[];tile.Points=[];
    geometry(f,null).preciseAnchor(tile,x,2);x+=w+2;
    f.Workshops.push(tile);ids.push(tile.ID);
  }
  for(let i=0;i<ids.length-1;i++)f.Connections.push({From:ids[i],To:ids[i+1],Kind:'pipe'});
  if(/停车|车辆/.test(text)){
    const t=areas.find(a=>/停车/.test(a.Name));
    if(t){const tile=tileFromTemplate(t,'',geometry(f,null));tile.Name='停车场';const placed=freeSpot(f,null,tile);if(placed)f.Workshops.push(placed)}
  }
  return '已生成全厂布局：'+WORKSHOPS.map(w=>w[0]).join(' → ')+'，按工艺顺序连线。点车间进去，我再帮你摆设备、绑点位。';
}
function generateDevices(f,workshop,templates){
  const devices=templates.filter(t=>!t.Area);
  const plan=/发酵/.test(workshop.Name)?['发酵罐','发酵罐','发酵罐','发酵罐','CIP']
    :/灌装/.test(workshop.Name)?['灌装机','灌装机','传送带','码垛机器人']
    :/冷库/.test(workshop.Name)?['货架','货架','AGV']
    :/原料/.test(workshop.Name)?['奶仓','杀菌机','均质机']
    :/动力/.test(workshop.Name)?['锅炉','空压机','冷水机组','CIP']
    :['设备','设备','设备'];
  workshop.Devices=workshop.Devices||[];
  let added=0;const ids=[];
  for(const name of plan){
    const t=devices.find(d=>d.Name.includes(name)||name.includes(d.Name));
    let tile=t?tileFromTemplate(t,workshop.ID,geometry(f,workshop))
      :{ID:uid(),Kind:'equipment',Name:name,X:0,Z:0,W:3,D:3,Rotation:0,Color:'#83969d',Model:'',Texture:'',ModelScale:1,Devices:[],Points:[]};
    const count=workshop.Devices.filter(d=>d.Name===tile.Name||d.Name.startsWith(tile.Name+' ')).length;
    if(count)tile.Name=tile.Name+' '+(count+1);
    const placed=freeSpot(f,workshop,tile);
    if(placed){workshop.Devices.push(placed);ids.push(placed.ID);added++}
  }
  workshop.Connections=workshop.Connections||[];
  for(let i=0;i<ids.length-1;i++)workshop.Connections.push({From:ids[i],To:ids[i+1],Kind:'pipe'});
  return added?{reply:`已在${workshop.Name}摆好 ${added} 台设备并按顺序连线。说“绑点位”我给每台配温度/状态/报警。`,ids}
    :{reply:'车间里没找到能放设备的位置，先把车间放大一点。',ids};
}

// ---- shared parsing helpers ---------------------------------------------
const CN_NUM={一:1,二:2,两:2,三:3,四:4,五:5,六:6,七:7,八:8,九:9,十:10};
function parseCount(text){
  const m=/(\d+)\s*(?:个|台|座|条)/.exec(text);
  if(m)return Number(m[1]);
  const c=/([一二两三四五六七八九十])\s*(?:个|台|座|条)/.exec(text);
  return c?CN_NUM[c[1]]:1;
}
// "编号01-06" / "编成1到6" -> {start,end,width} or null.
function parseNumberRange(text){
  const m=/(?:编号|编成|编为|命名|改名)?\s*0*(\d{1,3})\s*(?:-|~|～|到|至)\s*0*(\d{1,3})/.exec(text);
  if(!m||!/编号|编成|编为/.test(text))return null;
  const start=Number(m[1]),end=Number(m[2]);
  if(end<start||end-start>63)return null;
  return {start,end,width:Math.max(2,m[2].length)};
}
const pad=(n,w)=>String(n).padStart(w,'0');
const baseName=name=>(name||'').replace(/\s*\d+$/,'').trim();
// Every tile with its owner workshop (null for top-level workshops).
function allTiles(f){
  const out=[];
  for(const w of f.Workshops||[]){
    out.push({tile:w,workshop:null});
    for(const d of w.Devices||[])out.push({tile:d,workshop:w});
  }
  return out;
}
function findTile(f,id){return allTiles(f).find(x=>x.tile.ID===id)?.tile||null}
// Devices of one class by keyword ("发酵罐" matches 发酵罐01/不锈钢发酵罐).
// Inside a workshop only its devices count; at factory level devices win
// over same-named workshops so "冷库" hits the cold-store equipment first.
function classTargets(f,workshop,keyword){
  if(!keyword||keyword.length<2)return [];
  const hit=t=>{const b=baseName(t.Name);return b.includes(keyword)||keyword.includes(b)};
  if(workshop)return (workshop.Devices||[]).filter(hit);
  const devices=(f.Workshops||[]).flatMap(w=>w.Devices||[]).filter(hit);
  return devices.length?devices:(f.Workshops||[]).filter(hit);
}
function cleanKeyword(s){
  return (s||'').replace(/^(?:请|帮我|把|将|给|为|所有|全部|每个|每一台|各台|的)+/,'')
    .replace(/(?:所有|全部|每个|每一台|各台|都|全|的设备|设备|们)+$/,'').trim();
}

// ---- one segment ---------------------------------------------------------
// state: {f,workshopId,selectedId,templates,lastAdded:[ids]}
// Returns {reply,changed}; mutates state.f only when changed.
function applySegment(state,text){
  const {f,templates}=state;
  const workshop=state.workshopId?(f.Workshops||[]).find(w=>w.ID===state.workshopId)||null:null;
  const tiles=workshop?(workshop.Devices||[]):(f.Workshops||[]);
  const selected=tiles.find(t=>t.ID===state.selectedId)||null;
  const say=reply=>({reply,changed:true});
  const no=reply=>({reply,changed:false});

  // 改报警上下限：单台（选中/带编号）或一类（所有发酵罐/冷库）。
  if(/报警|告警/.test(text)&&/(上限|下限|高限|低限|上下限|范围|改|设|调)/.test(text)){
    const num='(-?\\d+(?:\\.\\d+)?)';
    let low,high;
    const range=new RegExp(`(?:上下限|范围|报警|告警)[^\\d-]*${num}\\s*(?:-|~|～|到|至)\\s*${num}`).exec(text);
    if(range){low=Number(range[1]);high=Number(range[2])}
    const hi=new RegExp(`(?:上限|高限|最高)[^\\d-]*${num}`).exec(text);
    const lo=new RegExp(`(?:下限|低限|最低)[^\\d-]*${num}`).exec(text);
    if(hi)high=Number(hi[1]);
    if(lo)low=Number(lo[1]);
    if(low===undefined&&high===undefined){
      const bare=new RegExp(`(?:改成?|设为?|调到?)\\s*${num}`).exec(text);
      if(bare)high=Number(bare[1]);
    }
    if(low===undefined&&high===undefined)return no('报警限值没听清。可以说：把冷库报警上限改6，或发酵罐报警下限35上限40。');
    if(low!==undefined&&high!==undefined&&low>=high)return no(`报警下限 ${low} 不能大于等于上限 ${high}，没改。`);
    const hint=/库温|罐温|温度|压力|液位|湿度|pH/i.exec(text)?.[0];
    let targets=[];
    const exact=allTiles(f).map(x=>x.tile).find(t=>t.Name.length>2&&text.includes(t.Name));
    const kw=cleanKeyword((/^[^把将]*?(?:把|将)?\s*(.+?)(?:的)?(?:报警|告警)/.exec(text)?.[1]||'')
      .replace(/库温|罐温|温度|压力|液位|湿度|pH/gi,''));
    if(exact&&/\d$/.test(exact.Name))targets=[exact];
    else if(kw)targets=classTargets(f,workshop,kw);
    if(!targets.length&&exact)targets=[exact];
    if(!targets.length&&selected)targets=[selected];
    if(!targets.length&&!kw&&state.lastAdded.length)targets=state.lastAdded.map(id=>findTile(f,id)).filter(Boolean);
    if(!targets.length)return no('没找到要改报警的对象。先点选它，或说清哪一类，如“所有发酵罐报警上限改42”。');
    const done=[];
    for(const t of targets){
      if(!(t.Points||[]).length)bindPoints(t);
      const pts=t.Points||[];
      const p=(hint&&pts.find(x=>x.Name.includes(hint)))
        ||pts.find(x=>x.AlarmEnabled&&/温|压|液位|pH/i.test(x.Name))
        ||pts.find(x=>x.AlarmEnabled)||pts.find(x=>/温/.test(x.Name))||pts[0];
      if(!p)continue;
      const newLow=low!==undefined?low:p.AlarmLow,newHigh=high!==undefined?high:p.AlarmHigh;
      if(newLow>=newHigh)continue; // would invalidate the point; skip this target
      p.AlarmLow=newLow;p.AlarmHigh=newHigh;
      p.AlarmEnabled=true;
      if(p.Source==='simulate'){ // keep thresholds inside the simulated range
        p.Min=Math.min(p.Min,p.AlarmLow);p.Max=Math.max(p.Max,p.AlarmHigh);
        if(p.Min>=p.Max)p.Max=p.Min+1;
        p.Base=Math.min(Math.max(p.Base,p.Min),p.Max);
      }
      done.push(`${t.Name} ${p.Name} ${p.AlarmLow}–${p.AlarmHigh}${p.Unit&&p.Unit!=='-'?p.Unit:''}`);
    }
    return done.length?say(`已改报警限值：${done.join('；')}。`):no('这样改报警下限会大于等于上限，或对象没有可改报警的点位，没改。');
  }

  // 批量编号：发酵罐编号01-06（加设备时带编号交给下面的添加处理）。
  const range=parseNumberRange(text);
  if(range&&!(/加|新增|添加/.test(text)&&parseCount(text)>0&&/台|个|座/.test(text))){
    const prefix=cleanKeyword((/^(.+?)(?:编号|编成|编为)/.exec(text)?.[1]||'').replace(/^(?:把|将|给)/,''));
    let targets=state.lastAdded.map(id=>findTile(f,id)).filter(Boolean);
    if(targets.length!==range.end-range.start+1||(prefix&&!targets.every(t=>baseName(t.Name).includes(prefix)||prefix.includes(baseName(t.Name)))))
      targets=classTargets(f,workshop,prefix||(selected?baseName(selected.Name):''));
    if(!targets.length&&selected)targets=[selected];
    if(!targets.length)return no('没找到要编号的对象。可以说：发酵罐编号01-06。');
    targets=[...targets].sort((a,b)=>a.Z-b.Z||a.X-b.X);
    const base=prefix||baseName(targets[0].Name);
    const n=Math.min(targets.length,range.end-range.start+1);
    for(let i=0;i<n;i++)targets[i].Name=base+pad(range.start+i,range.width);
    const extra=targets.length>n?`，还有 ${targets.length-n} 台超出编号范围没改`
      :n<range.end-range.start+1?`，只有 ${n} 台，编号到 ${pad(range.start+n-1,range.width)}`:'';
    return say(`已编号：${targets[0].Name} … ${targets[n-1].Name}，共 ${n} 台${extra}。`);
  }

  // 复制产线/车间/设备：含设备与内部连线，可改名；真实点位副本转未接入。
  if(/复制|拷贝|克隆/.test(text)){
    const newName=/(?:改名叫|命名为|叫|名为)\s*([^\s，,；;、]+)/.exec(text)?.[1];
    let src=null,srcWorkshop=null; // srcWorkshop: owner when copying a device
    const namedWs=(f.Workshops||[]).find(w=>text.includes(w.Name))
      ||(/(?:车间|产线|生产线)/.test(text)&&(f.Workshops||[]).find(w=>{
        const kw=cleanKeyword((/复制\s*(.+?)(?:车间|产线|生产线)/.exec(text)?.[1]||''));
        return kw&&w.Name.includes(kw)}));
    if(/产线|生产线|这个车间|当前车间|整条线/.test(text)&&(workshop||selected?.Kind!=='equipment')){
      src=workshop||selected;
    }else if(namedWs&&(!workshop||namedWs.ID!==workshop.ID||/车间|产线/.test(text))){
      src=namedWs;
    }else{
      const kw=cleanKeyword((/复制\s*(.+?)(?:一份|一个|一台|，|,|改名|叫|$)/.exec(text)?.[1]||''));
      const hit=classTargets(f,workshop,kw)[0]
        ||tiles.find(t=>text.includes(t.Name))||selected;
      if(hit){src=hit;srcWorkshop=workshop}
    }
    if(!src)return no('没找到要复制的对象。可以说：复制发酵车间，或复制这条产线。');
    const isWorkshop=src.Kind!=='equipment'&&!srcWorkshop;
    const copy=cloneTile(src);
    if(copy.Floors?.length){ // floor ids must not collide with the source
      const remap=new Map(copy.Floors.map(fl=>[fl.ID,uid()]));
      copy.Floors.forEach(fl=>fl.ID=remap.get(fl.ID));
      (copy.Devices||[]).forEach(d=>{if(remap.has(d.FloorID))d.FloorID=remap.get(d.FloorID)});
    }
    const siblings=isWorkshop?(f.Workshops||[]):(srcWorkshop.Devices||[]);
    copy.Name=newName||src.Name+'副本';
    for(let i=2;siblings.some(t=>t.Name===copy.Name);i++)copy.Name=(newName||src.Name+'副本')+i;
    const owner=isWorkshop?null:srcWorkshop;
    const geo=geometry(f,owner);
    let placed=null;
    for(const [dx,dz] of [[src.W+1,0],[0,src.D+1],[-(src.W+1),0],[0,-(src.D+1)]]){
      const t={...copy};geo.preciseAnchor(t,geo.anchorX(src)+dx,geo.anchorZ(src)+dz);
      if(!geo.check(t)){placed=t;break}
    }
    placed=placed||freeSpot(f,owner,copy);
    if(!placed)return no(`「${src.Name}」旁边和空位都放不下副本，先挪出位置再复制。`);
    siblings.push(placed);
    state.lastAdded=[placed.ID];
    const devs=(placed.Devices||[]).length,links=(placed.Connections||[]).length;
    const real=[src,...(src.Devices||[])].some(t=>(t.Points||[]).some(p=>p.Source!=='simulate'));
    return say(`已复制「${src.Name}」为「${placed.Name}」${devs?`，含 ${devs} 台设备、${links} 条内部连线`:''}。${real?'副本的真实点位已转未接入，需重新绑定。':''}${isWorkshop&&workshop?'返回全厂可见。':''}`);
  }

  // 绑点位：选中 / 刚加的 / 一类全绑 / 当前范围全部。
  if(/点位|绑定|监测|采集/.test(text)){
    let targets=[];
    const kw=cleanKeyword((/^(?:给|把|将)?\s*(.+?)(?:全|都)?(?:绑|绑定|加)?(?:点位|监测|采集)/.exec(text)?.[1]||'')
      .replace(/它们|这些|刚加的?|新加的?/g,''));
    if(/它们|这些|刚加|新加/.test(text)&&state.lastAdded.length)
      targets=state.lastAdded.map(id=>findTile(f,id)).filter(Boolean);
    else if(kw&&!/全厂|全部|所有|车间|这里/.test(kw))targets=classTargets(f,workshop,kw);
    if(!targets.length&&state.lastAdded.length&&/^\s*(?:绑|绑定|加)?(?:点位|监测|采集)\s*$/.test(text))
      targets=state.lastAdded.map(id=>findTile(f,id)).filter(Boolean);
    if(!targets.length){
      if(selected&&(workshop||selected.Kind==='equipment')&&!/全厂|全部|所有/.test(text))targets=[selected];
      else if(workshop)targets=workshop.Devices||[];
      else targets=(f.Workshops||[]).flatMap(w=>w.Devices||[]);
    }
    if(!targets.length)return no(workshop?'这个车间还没有设备，先让我摆设备，再绑点位。':'还没有设备。先进车间摆设备，或让我生成全厂。');
    let n=0;for(const t of targets)n+=bindPoints(t);
    return say(n?`已给 ${targets.length} 台设备绑好点位，共新增 ${n} 个（模拟源，冷库 2–6℃）。接入真实 PLC 后在数据里换成 MQTT。`:'点位都已经绑好了，没有重复添加。');
  }
  if(!workshop&&(/生成|创建|新建|建一个|布局|酸奶厂|全厂/.test(text))&&(!tiles.length||/重新|全厂|生成/.test(text))){
    const reply=generateFactory(f,templates,text);
    state.lastAdded=(f.Workshops||[]).map(w=>w.ID);
    return say(reply);
  }
  if(workshop&&/生成|摆|布置|放设备|设备/.test(text)&&!(workshop.Devices||[]).length){
    const r=generateDevices(f,workshop,templates);
    state.lastAdded=r.ids;
    return r.ids.length?say(r.reply):no(r.reply);
  }
  if(/连线|连接|串起来/.test(text)){
    const owner=workshop||f;owner.Connections=owner.Connections||[];
    let n=0;
    for(let i=0;i<tiles.length-1;i++)
      if(!owner.Connections.some(l=>l.From===tiles[i].ID&&l.To===tiles[i+1].ID)){owner.Connections.push({From:tiles[i].ID,To:tiles[i+1].ID,Kind:'pipe'});n++}
    return n?say(`已按顺序连好 ${n} 条线。`):no('已经连好了。');
  }
  const rename=text.match(/改名(?:为|叫)?\s*[:：]?\s*(\S{1,20})/);
  if(rename){
    const target=selected||state.lastAdded.map(id=>findTile(f,id)).filter(Boolean).at(-1);
    if(target){target.Name=rename[1];return say('已改名为「'+rename[1]+'」。')}
  }
  if(/删除|删掉|去掉|移除/.test(text)){
    const target=selected||tiles.find(t=>text.includes(t.Name));
    if(!target)return no('先点选要删的对象，或说出它的名字。');
    const owner=workshop||f,arr=workshop?workshop.Devices:f.Workshops;
    arr.splice(arr.findIndex(t=>t.ID===target.ID),1);
    owner.Connections=(owner.Connections||[]).filter(l=>l.From!==target.ID&&l.To!==target.ID);
    return say('已删除「'+target.Name+'」，点撤销可以恢复。');
  }
  if(selected&&/左移|右移|上移|下移|放大|缩小/.test(text)){
    const geo=geometry(f,workshop),t=clone(selected);
    const step=/(\d+)\s*(?:格|米|m)/.exec(text)?.[1]*1||2;
    if(/左移/.test(text))geo.preciseAnchor(t,geo.anchorX(t)-step,geo.anchorZ(t));
    if(/右移/.test(text))geo.preciseAnchor(t,geo.anchorX(t)+step,geo.anchorZ(t));
    if(/上移/.test(text))geo.preciseAnchor(t,geo.anchorX(t),geo.anchorZ(t)-step);
    if(/下移/.test(text))geo.preciseAnchor(t,geo.anchorX(t),geo.anchorZ(t)+step);
    if(/放大/.test(text)){t.W+=1;t.D+=1}
    if(/缩小/.test(text)){t.W=Math.max(1,t.W-1);t.D=Math.max(1,t.D-1)}
    const err=geo.check(t);
    if(err)return no('这样放不下：'+err);
    Object.assign(selected,t);
    return say('已调整「'+selected.Name+'」。');
  }
  if(/加|新增|添加|放一|来一/.test(text)){
    const pool=workshop?templates.filter(t=>!t.Area):[...templates.filter(t=>t.Area),...AREA_TEMPLATES];
    // Template names are longer than spoken ones (不锈钢发酵罐 vs 发酵罐):
    // pick the template sharing the longest substring with the request.
    let t=null,best=0;
    for(const x of pool){
      if(text.includes(x.Name)){t=x;best=99;break}
      for(let len=Math.min(x.Name.length,6);len>=2&&len>best;len--){
        let hit=false;
        for(let i=0;i+len<=x.Name.length;i++){
          const sub=x.Name.slice(i,i+len);
          if(!/设备|通用|工业|自动|不锈钢/.test(sub)&&text.includes(sub)){hit=true;break}
        }
        if(hit){t=x;best=len;break}
      }
    }
    if(!t)return no('没认出要加什么。可以说：加一个发酵车间 / 加一台发酵罐 / 加停车场。');
    const count=Math.min(24,parseCount(text));
    const arr=workshop?workshop.Devices:f.Workshops;
    // Naming: explicit 编号 range wins; otherwise continue the existing
    // numbering of the same class (加2台发酵罐 -> 发酵罐03、04).
    const short=['发酵罐','灌装机','冷库','奶仓','杀菌机','均质机','空压机','传送带','码垛机器人','货架','锅炉','车间']
      .find(k=>text.includes(k)&&t.Name.includes(k));
    const base=short||t.Name;
    const existing=arr.filter(x=>baseName(x.Name)===base||baseName(x.Name).endsWith(base));
    const maxNo=existing.reduce((m,x)=>Math.max(m,Number(/(\d+)$/.exec(x.Name)?.[1])||0),0);
    const start=range?range.start:(count>1||existing.length?Math.max(maxNo,existing.length)+1:null);
    const width=range?range.width:2;
    let added=0;const ids=[],names=[];
    for(let i=0;i<count;i++){
      const tile=tileFromTemplate(t,state.workshopId,geometry(f,workshop));
      if(start!==null)tile.Name=base+pad(start+i,width);
      const placed=freeSpot(f,workshop,tile);
      if(!placed)break;
      arr.push(placed);ids.push(placed.ID);names.push(placed.Name);added++;
    }
    if(!added)return no('没有空位置了，先挪开一点再加。');
    state.lastAdded=ids;
    let reply=`已加上 ${added} 个「${names.join('、')}」，位置不合适直接拖，或者让我左移右移。`;
    if(/绑|点位/.test(text)){ // unsplit "加2台发酵罐绑点位"
      let n=0;for(const id of ids)n+=bindPoints(findTile(f,id));
      reply+=`已绑好点位，共 ${n} 个（模拟源）。`;
    }
    return say(reply);
  }
  return no('我能直接改左边：生成全厂、加车间/设备、摆设备、连线、绑点位、批量编号、复制车间/产线、改报警上下限、改名、删除、左移右移。试试说一句具体的，也可以一句话多件事。');
}

// Split a composite instruction into ordered segments. Connectives only
// split when an action verb follows, so names containing 并/再 stay intact.
export function splitLocalAICommands(text){
  return String(text||'')
    .split(/(?:，|,|；|;|。|\n|然后|接着|并且|并(?=绑|把|给|加|复制|编号|连接|连线|改|删除|生成)|再(?=把|给|将|加|复制|编号|绑|连接|连线|删除|改)|同时(?=把|给|加|复制|绑))/)
    .map(s=>s.trim().replace(/^(?:请|帮我|再|然后|接着)+/,'').trim())
    .filter(Boolean)
    .slice(0,8);
}

export function applyLocalAI({factory,workshopId,selectedId,templates,text}){
  const f=copyObject(factory);
  const state={f,workshopId,selectedId,templates,lastAdded:[]};
  const segments=splitLocalAICommands(text);
  if(!segments.length)return {factory,reply:'说一句具体的，我直接改左边。',changed:false};
  const replies=[];let changed=false;
  segments.forEach((segment,i)=>{
    const r=applySegment(state,segment);
    if(r.changed)changed=true;
    replies.push(segments.length>1&&!r.changed?`第${i+1}步没成：${r.reply}`:r.reply);
  });
  return {factory:changed?f:factory,reply:replies.join(' '),changed};
}
