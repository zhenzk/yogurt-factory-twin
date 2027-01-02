import React,{useEffect,useState} from 'react';
import {Button,Select,Space,Typography} from 'antd';

// Explicitly selected, editable examples only. None of these strings is sent
// automatically: the existing per-feature approval and revision gates apply.
const layoutPresets={
 factory:[
  ['factory-dairy','乳品示意厂 · 生产 / 公用工程 / 仓储','按当前工厂网格与已有标准区域模板，规划通用乳品示意厂：生产区约40×24m、公用工程约22×16m、仓储区约32×20m，可按实际网格与已有对象调整。保留现有对象，不重叠；区域间预留示意通行空间，生产、公用、仓储关系清楚。仅使用当前允许的模板和模型代号；说明哪些尺寸是假设，不虚构现场建筑、产量、真实设备、工艺安全或实时数据。'],
  ['factory-zone','厂区功能分区 · 留通道','将当前可用区域划分为生产、仓储、公用工程和通行区。依据现有网格单位与对象边界，用米描述建议占地；优先保留现有布局和原有模型。必要时减少新增区域数量。不要重叠、越界或自动删除；通道仅示意，尺寸未测量，非工程合规结论。'],
  ['factory-utility','能源及物流区域 · 独立分区','在当前允许布局范围内增加或整理通用公用工程与物流区域，尽量靠边布置，保留既有车间和道路。使用当前允许的区域模板、合法坐标和米制占地，遵守边界与碰撞规则；不新增未授权外部模型、不调整真实设备点位、不声称实际厂区工程尺寸。']
 ],
 workshop:[
  ['workshop-milk','乳品生产 · 连贯设备布局','在当前车间内，以已有模板为准，建议按原料缓存、换热、发酵/储存、清洗与后续处理关系布置。按真实车间边界和现有空位，以米描述设计占地；参考保留约2m示意通行区，空间不足则减少新增对象或缩小候选范围，不强行重叠。保留已有点位绑定和设备，不虚构工艺参数或实际安装规范。连线按介质与端口规则（物料按工序顺序、灌装前须杀菌/发酵，蒸汽/冷水/压缩空气/CIP 只从对应公用设备引出），冷库按 2–6℃ 冷藏口径。'],
  ['workshop-energy','公用工程 · 锅炉 / 空压 / 冷却','在当前车间可用空间中，以已授权的通用锅炉、空压机、冷却设备、泵等模板进行分区，按合法网格组织整齐方向。保留设备检视区域和示意通道，不删除已有对象，不凭空连接真实管线或改变采集。尺寸均用于演示布局，不作安装、消防或承重依据。'],
  ['workshop-warehouse','仓储物流 · 货架与搬运通道','按当前车间实际边界，以允许的货架、托盘、输送或搬运模板安排通用物流布局，货架分列并面向示意通道。保留既有设备、合法坐标和楼层边界；空间不足减少新增，不编造承载能力、真实通道安全标准或实时库存。']
 ],
 selected:[
  ['selected-align','指定对象 · 对齐与整理','只调整当前已选对象代号的位置、朝向和允许的外观：以米为单位在原空间内整齐对齐，保持其他对象不变。保留既有模型、点位、楼层、连接和尺寸；没有合法空位就保持原位并说明，禁止新增、删除或移到其他车间。'],
  ['selected-facade','指定对象 · 统一工业外观','仅在已选对象允许的范围内统一工业外观，优先保留原模型和实际部件语义；可使用克制灰色或不锈钢风格。不要覆盖已有点位、模型结构、材质细节或其他对象，不改变位置、尺寸或真实工艺参数。'],
  ['selected-spacing','指定对象 · 保留边界间距','对已选对象在当前空间内做小范围位置微调，使布局更清晰并保留通行空位。仍使用现有尺寸、合法坐标和楼层，不增加或删除设备；如有碰撞或越界则保留原位。间距为示意设计，不作安装或工程安全依据。']
 ]
};

const modelPresets=[
 ['model-sanitary-tank','卫生级不锈钢储罐 · 分部件','以米为单位生成通用乳品卫生储罐示意模型，整体参考直径2.4m、高3.6m。采用竖直圆柱罐体、可用球体或圆锥近似厚实封头、底部支脚、竖向进出口示意、独立检修盖与控制箱。部件名称唯一且有语义（TankBody、TopHead、SupportLeg01、InletPort 等），浅灰不锈钢材质、合理粗糙度和金属度。只使用当前允许的box/cylinder/cone/sphere与Z轴旋转，底部不低于Z=0，1–32个部件；禁止复杂管线、机械动画、任意代码、厂家标识和实际产品复刻，尺寸未实测。'],
 ['model-cip','CIP 清洗撬 · 双罐与控制模块','生成通用双罐CIP清洗撬装设备，参考整体6.0×3.0×3.4m示意。独立分件：底架SkidFrame、竖直AcidTank/AlkaliTank、搁架与支腿、立式PumpA/PumpB、控制箱ControlCabinet及竖向接口Port等；罐体不锈钢银灰，控制箱低饱和灰蓝，分件有可识别层次。只用允许的box/cylinder/cone/sphere、米制Z-up及Z轴旋转，部件原名唯一，不超过32件，不穿越地面；不虚构精确管路、压力容器安全或真实厂家参数。'],
 ['model-pump-skid','卫生泵撬 · 电机 / 泵体 / 底架','生成通用卫生泵撬教学模型，参考外包尺寸2.6×1.4×1.6m。底架、立式简化电机外壳MotorBody、泵壳PumpHousing、联接罩CouplingGuard、独立底座和竖向进出口示意，部件命名唯一；用银灰金属与深灰底架形成层次。仅当前允许的box/cylinder/cone/sphere及Z轴旋转，米制Z-up，底部Z≥0，1–32个分件，不需要复杂曲管、卧式轴翻转、精密转子或控制逻辑。仅展示形态，非真实设备或安装图。'],
 ['model-plate-hx','板式换热器 · 层叠板片与框架','生成通用乳品板式换热器的简化工业教学模型，参考2.4×1.1×2.1m外包尺寸。采用两端框架、8–12个薄长方体板片、底架、立柱和竖向接口示意；独立命名FrameLeft、FrameRight、Plate01…、BaseFrame、InletPort、OutletPort；浅灰不锈钢PBR与深灰框架。只允许box/cylinder/cone/sphere、米制Z-up及Z轴旋转；最多32个部件、Z不低于地面，不创建任意脚本、复杂横管、真实换热性能或厂商专有结构。']
];

function dashboardPresets(refCount){
 const noFake='只使用当前批准的匿名点位代号，不读取或编造真实名称、地址、历史趋势、单位转换或数值；生产模式未知数据保留空值，报警状态未知不写正常。所有布局是候选预览，需要人工应用、保存、发布。';
 const aliasHint=refCount>=2?'若 p1、p2 的单位相同且非空，可在左侧用同量纲实时值对比；否则改为独立单点或多点表格。':refCount===1?'左侧展示 p1 的实时单点值，不创造 p2。':'没有批准任何点位，只使用概况、状态分布、告警和文字说明，不新造点位。';
 return [
  ['dashboard-overview','全景监控 · 概况与状态','保持中央大幅真实3D工厂背景，工业主题，顶部简洁标题和布局对象/配置点位概况，右侧当前设备状态分布及报警；'+aliasHint+' 面板克制，不遮挡主要3D视图。'+noFake],
  ['dashboard-compare','运行分析 · 同单位实时对比','使用工业深色主题，保留完整3D背景。'+aliasHint+' 右侧用设备状态分布，必要时展示当前报警。不做历史曲线、预测、累计产量或百分比推断；'+noFake],
  ['dashboard-visit','简洁巡览 · 少量监控面板','以清晰3D厂区为主，顶部简洁标题，左右面板尽量窄，仅展示必要的设备概况和当前状态，未接入明确提示。'+(refCount?'仅使用允许的 p1 作为可选单点。':'不放单点或表格。')+noFake]
 ];
}

export default function PromptPresets({id,kind,scope='',selected=false,refCount=0,disabled=false,onFill}){
 const rows=kind==='model'?modelPresets:kind==='dashboard'?dashboardPresets(refCount):layoutPresets[selected?'selected':scope?'workshop':'factory'];
 const key=rows.map(r=>r[0]).join('|'),[chosen,setChosen]=useState('');
 useEffect(()=>{setChosen('')},[key]);
 const match=rows.find(r=>r[0]===chosen);
 return <div style={{display:'grid',gap:5,margin:'8px 0',minWidth:0}} data-ai-presets={kind}>
  <Typography.Text strong style={{fontSize:12}}>常用提示词模板</Typography.Text>
  <Space.Compact block><Select id={id} aria-label="选择常用提示词模板" value={chosen||undefined} placeholder="选择场景或设备示例" options={rows.map(([value,label])=>({value,label}))} disabled={disabled} onChange={setChosen} style={{width:'100%',minWidth:0}}/><Button id={id+'Fill'} disabled={disabled||!match} onClick={()=>onFill?.(match[2])}>填入</Button></Space.Compact>
  <Typography.Text type="secondary" style={{fontSize:12,lineHeight:'17px'}}>仅填入可编辑文本，不自动发送。尺寸、范围和描述均可按需修改。</Typography.Text>
 </div>
}
