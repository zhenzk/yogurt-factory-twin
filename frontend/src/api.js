// Transport contract remains same-origin. No external API calls, no secrets in logs.
export const token=()=>sessionStorage.getItem('studioToken')||'';
export function setToken(value){if(value)sessionStorage.setItem('studioToken',value);else sessionStorage.removeItem('studioToken')}
export const headers=()=>token()?{'X-Twin-Token':token()}:{};
export async function fetchLocal(path,opts={}){
 const url=new URL(path,location.origin);
 if(url.origin!==location.origin||!url.pathname.startsWith('/api/'))throw Error('请求必须属于本地服务 API');
 const ctl=new AbortController(),abort=()=>ctl.abort(opts.signal?.reason),timer=setTimeout(()=>ctl.abort(),opts.timeout||12000);
 if(opts.signal?.aborted)abort();else opts.signal?.addEventListener('abort',abort,{once:true});
 try{const r=await fetch(url,{...opts,headers:{...headers(),...opts.headers},credentials:'same-origin',signal:ctl.signal,redirect:'error',cache:'no-store'});
 if(!r.ok){const d=await r.json().catch(()=>({})),e=Error(d.error||'请求失败（HTTP '+r.status+'）');e.status=r.status;e.code=d.code;throw e}
 if(opts.blob){if(opts.acceptTypes&&!opts.acceptTypes.some(k=>(r.headers.get('content-type')||'').toLowerCase().includes(k)))throw Error('服务器未返回预期文件类型');const length=Number(r.headers.get('content-length'))||0;if(length>128*1048576)throw Error('文件超过128 MiB');const rd=r.body.getReader(),chunks=[];let size=0;while(true){let {value,done}=await rd.read();if(done)break;size+=value.byteLength;if(size>128*1048576){await rd.cancel();throw Error('文件超过128 MiB')}chunks.push(value)}return new Blob(chunks,{type:r.headers.get('content-type')||'application/octet-stream'})}
 return r.json().catch(()=>({}));
 }finally{clearTimeout(timer);opts.signal?.removeEventListener('abort',abort)}
}
export const request=fetchLocal;
export const json=(path,method,data,opts={})=>request(path,{...opts,method,headers:{'Content-Type':'application/json',...opts.headers},body:JSON.stringify(data)});
export const editorURL=(id,wid)=>wid?'/workshops/'+encodeURIComponent(id)+'/'+encodeURIComponent(wid)+'.html?edit=1':'/factory.html?id='+encodeURIComponent(id)+'&edit=1';
export const runtimeURL=(id,wid)=>wid?'/runtime/workshops/'+encodeURIComponent(id)+'/'+encodeURIComponent(wid)+'.html':'/runtime/'+encodeURIComponent(id)+'.html';
export async function copy(str){try{if(navigator.clipboard&&isSecureContext){await navigator.clipboard.writeText(str);return true}}catch{}const active=document.activeElement,t=document.createElement('textarea');t.value=str;t.style.cssText='position:fixed;opacity:0;left:0;top:0';document.body.append(t);t.select();try{return document.execCommand('copy')}catch{return false}finally{t.remove();active?.focus?.({preventScroll:true})}}
export const assetCatalog=new Map(Object.entries({
 agv:['AGV 自动搬运车','仓储物流','搬运 小车 无人搬运'],
 aircompressor:['空气压缩机','公用工程','空压机 压缩空气'],
 boiler:['锅炉','公用工程','蒸汽 热源'],
 car:['厂区车辆','厂区环境','汽车 轿车'],
 chiller:['冷水机组','公用工程','冷却机组 制冷 冷机'],
 cip:['CIP 清洗站','生产设备','清洗 CIP'],
 'cip-realistic':['CIP 清洗站（工业细节版）','生产设备','清洗 CIP 不锈钢 拉丝 工业 实体细节'],
 coldstore:['冷库','厂房建筑','冷仓 冷藏库'],
 conveyor:['带式输送机','仓储物流','传送带 输送带'],
 fermenter:['不锈钢发酵罐','生产设备','发酵 罐体'],
 filler:['自动灌装机','生产设备','包装 灌装'],
 homogenizer:['均质机','生产设备','乳化 均质'],
 palletizer:['机器人码垛站','仓储物流','码垛机 机械臂'],
 pasteurizer:['板式巴氏杀菌机','生产设备','杀菌 巴氏 热交换'],
 silo:['原料奶仓','生产设备','料仓 储罐 牛奶'],
 truck:['物流货车','仓储物流','运输 卡车'],
 factorybuilding:['通用生产厂房','厂房建筑','生产车间 建筑'],
 energybuilding:['能源动力房','厂房建筑','能源车间 公用工程'],
 warehousebuilding:['仓储物流建筑','厂房建筑','仓库'],
 officebuilding:['三层行政楼（示意）','厂房建筑','办公楼 办公 行政'],
 'site-sign':['厂区指示牌（示意）','厂区环境','厂区标识牌 导视牌 路牌'],
 firehydrant:['室外消火栓（示意）','厂区环境','消防栓 消防设施'],
 landscapetree:['厂区绿化树（示意）','厂区环境','景观树 绿化 植物'],
 sanitaryskid:['通用卫生泵阀工艺撬','生产设备','卫生泵 阀组 流体输送'],
 cipdualskid:['通用双罐 CIP 清洗模块','生产设备','清洗 双罐'],
 platecoolerskid:['通用板式换热循环模块','生产设备','板换 热交换 冷却'],
 palletrack:['通用三层托盘货架','仓储物流','货架 仓储 托盘'],
 'concrete048-color':['工业混凝土地坪（ambientCG CC0）','工业地坪','水泥 混凝土','texture'],
 'epoxy-gray':['灰色环氧地坪','工业地坪','环氧 灰地面','texture'],
 'epoxy-green':['绿色环氧地坪','工业地坪','环氧 绿地面','texture'],
 'asphalt-industrial':['工业沥青道路','工业地坪','道路 柏油','texture'],
 'concrete-fine':['细纹混凝土','工业地坪','水泥 灰地坪','texture'],
 'diamond-steel':['花纹防滑钢板','金属表面','防滑钢板 菱形 花纹板','texture'],
 'brushed-steel':['拉丝不锈钢','金属表面','不锈钢 银色 拉丝','texture'],
 'ribbed-metal':['压型金属板','墙面材质','彩钢板 金属墙 波纹板','texture'],
 'industrial-brick':['工业砖墙','墙面材质','工业砖 红砖 砌墙','texture']
}).map(([stem,item])=>['builtin:'+stem,item]));
export function assetLabel(a){const v=assetCatalog.get(a?.ID);return v?.[0]||String(a?.Name||'未命名资产')}
export function assetCategory(a){const v=assetCatalog.get(a?.ID);return v?.[1]||(a?.Kind==='texture'?'自定义贴图':'自定义模型')}
export function assetSearch(a){const v=assetCatalog.get(a?.ID);return [assetLabel(a),assetCategory(a),v?.[2],a?.Name,a?.ID].filter(Boolean).join(' ').toLowerCase()}
export function thumb(model){const v=assetCatalog.get(model);if(!v)return null;const stem=model.slice(8);return v[3]==='texture'?'/assets/textures/'+stem+'.jpg':'/assets/thumbnails/'+stem+'.png'}
