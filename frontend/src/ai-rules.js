// Local rule fallback for the AI chat: direct edits, no preview step.
// The invisible preset (industrial layout/process/point norms) lives in the
// backend system prompt for real AI; these rules mirror the same norms.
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
  return added?`已在${workshop.Name}摆好 ${added} 台设备并按顺序连线。说“绑点位”我给每台配温度/状态/报警。`:'车间里没找到能放设备的位置，先把车间放大一点。';
}

export function applyLocalAI({factory,workshopId,selectedId,templates,text}){
  const f=copyObject(factory);
  const workshop=workshopId?f.Workshops.find(w=>w.ID===workshopId):null;
  const tiles=workshop?(workshop.Devices||[]):(f.Workshops||[]);
  const selected=tiles.find(t=>t.ID===selectedId)||null;
  const say=reply=>({factory:f,reply,changed:true});
  const no=reply=>({factory,reply,changed:false});

  if(/点位|绑定|监测|采集/.test(text)){
    let targets=[];
    if(selected&&(workshop||selected.Kind==='equipment'))targets=[selected];
    else if(workshop)targets=workshop.Devices||[];
    else targets=f.Workshops.flatMap(w=>w.Devices||[]);
    if(!targets.length)return no(workshop?'这个车间还没有设备，先让我摆设备，再绑点位。':'还没有设备。先进车间摆设备，或让我生成全厂。');
    let n=0;for(const t of targets)n+=bindPoints(t);
    return say(n?`已给 ${targets.length} 台设备绑好点位，共新增 ${n} 个（模拟源，冷库 2–6℃）。接入真实 PLC 后在数据里换成 MQTT。`:'点位都已经绑好了，没有重复添加。');
  }
  if(!workshop&&(/生成|创建|新建|建一个|布局|酸奶厂|全厂/.test(text))&&(!tiles.length||/重新|全厂|生成/.test(text)))
    return say(generateFactory(f,templates,text));
  if(workshop&&/生成|摆|布置|放设备|设备/.test(text)&&!(workshop.Devices||[]).length)
    return say(generateDevices(f,workshop,templates));
  if(/连线|连接|串起来/.test(text)){
    const owner=workshop||f;owner.Connections=owner.Connections||[];
    let n=0;
    for(let i=0;i<tiles.length-1;i++)
      if(!owner.Connections.some(l=>l.From===tiles[i].ID&&l.To===tiles[i+1].ID)){owner.Connections.push({From:tiles[i].ID,To:tiles[i+1].ID,Kind:'pipe'});n++}
    return n?say(`已按顺序连好 ${n} 条线。`):no('已经连好了。');
  }
  const rename=text.match(/改名(?:为|叫)?\s*[:：]?\s*(\S{1,20})/);
  if(rename&&selected){selected.Name=rename[1];return say('已改名为「'+rename[1]+'」。')}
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
    const t=pool.find(x=>text.includes(x.Name))||pool.find(x=>x.Name.split(/[ ·]/).some(k=>k.length>1&&text.includes(k)));
    if(!t)return no('没认出要加什么。可以说：加一个发酵车间 / 加一台发酵罐 / 加停车场。');
    const count=Math.min(10,Number(/(\d+)\s*(?:个|台|座)/.exec(text)?.[1])||1);
    let added=0;
    for(let i=0;i<count;i++){
      const tile=tileFromTemplate(t,workshopId,geometry(f,workshop));
      const placed=freeSpot(f,workshop,tile);
      if(!placed)break;
      (workshop?workshop.Devices:f.Workshops).push(placed);added++;
    }
    return added?say(`已加上 ${added} 个「${t.Name}」，位置不合适直接拖，或者让我左移右移。`):no('没有空位置了，先挪开一点再加。');
  }
  return no('我能直接改左边：生成全厂、加车间/设备、摆设备、连线、绑点位、改名、删除、左移右移。试试说一句具体的。');
}
