// 车间与设备布局配置：加车间/加设备只改这里。glb 为 assets/glb 下文件名，points 为 config/points 下点位表。
// 多实例（FER04-06/FIL02-05）与绑定表 304 点位一一对应摆出，不再有“有点位无模型”的隐形设备。
// cam/target 为各车间默认视角（贴近产线，设备占比放大）。
window.WORKSHOPS = [
  { id:'raw', name:'原料预处理', desc:'奶仓 → 巴氏杀菌 → 均质（液体管道连通）', color:0x5f7268,
    cam:[10.5,7.5,14.5], target:[-1,1.4,-3],
    devices:[
      {id:'SIL01', glb:'silo.glb', points:'silo-points.json', x:-9, z:-3},
      {id:'PAS01', glb:'pasteurizer.glb', points:'pasteurizer-points.json', x:-1, z:-3},
      {id:'HOM01', glb:'homogenizer.glb', points:'homogenizer-points.json', x:7, z:-3},
    ]},
  { id:'fermentation', name:'发酵车间', desc:'六台发酵罐双排 → 发酵液主管 → CIP 清洗（液体管道连通）', color:0x5f6f68,
    cam:[12.5,9.5,16.5], target:[-1.5,1.4,-1.2],
    devices:[
      {id:'FER01', glb:'fermenter.glb', points:'fermenter-points.json', x:-11, z:-4.4},
      {id:'FER02', glb:'fermenter.glb', points:'fermenter-points.json', x:-6, z:-4.4},
      {id:'FER03', glb:'fermenter.glb', points:'fermenter-points.json', x:-1, z:-4.4},
      {id:'FER04', glb:'fermenter.glb', points:'fermenter-points.json', x:-11, z:1.9},
      {id:'FER05', glb:'fermenter.glb', points:'fermenter-points.json', x:-6, z:1.9},
      {id:'FER06', glb:'fermenter.glb', points:'fermenter-points.json', x:-1, z:1.9},
      {id:'CIP01', glb:'cip.glb', points:'cip-points.json', x:7, z:-4.4},
    ]},
  { id:'filling', name:'灌装车间', desc:'五条灌装线 → 杯子输送汇流 → 装箱 → 智能码垛（输送连通）', color:0x66727e,
    cam:[11.5,10,17.5], target:[-1.5,0.8,0],
    devices:[
      {id:'FIL01', glb:'filler.glb', points:'filler-points.json', x:-9.5, z:-6.2},
      {id:'FIL02', glb:'filler.glb', points:'filler-points.json', x:-9.5, z:-3.1},
      {id:'FIL03', glb:'filler.glb', points:'filler-points.json', x:-9.5, z:0},
      {id:'FIL04', glb:'filler.glb', points:'filler-points.json', x:-9.5, z:3.1},
      {id:'FIL05', glb:'filler.glb', points:'filler-points.json', x:-9.5, z:6.2},
      {id:'CON01', glb:'conveyor.glb', points:'conveyor-points.json', x:0, z:0},
      {id:'PAL01', glb:'palletizer.glb', points:'palletizer-points.json', x:8.5, z:0},
    ]},
  { id:'coldstore', name:'成品冷库', desc:'箱体输送 → 码垛托盘站 → AGV 转运 → 成品冷库 2–6℃', color:0x5e6d78,
    cam:[11,8,15.5], target:[-0.5,1.2,-2],
    devices:[
      {id:'CON01', glb:'conveyor.glb', points:'conveyor-points.json', x:-9.5, z:-3},
      {id:'AGV01', glb:'agv.glb', points:'agv-points.json', x:-5.2, z:1.6}, // 车道取货位，路线动画驱动
      {id:'CLD01', glb:'coldstore.glb', points:'coldstore-points.json', x:6.5, z:-3.5},
    ]},
  { id:'utility', name:'CIP · 动力站', desc:'CIP 清洗 + 锅炉蒸汽 + 空压 + 冷水（公用工程管廊）', color:0x6b6f66,
    cam:[11.5,8,15.5], target:[-0.5,1.6,-3],
    devices:[
      {id:'CIP01', glb:'cip.glb', points:'cip-points.json', x:-11, z:-3},
      {id:'BOI01', glb:'boiler.glb', points:'boiler-points.json', x:-3.5, z:-3},
      {id:'AIR01', glb:'aircompressor.glb', points:'aircompressor-points.json', x:3.5, z:-3},
      {id:'CHL01', glb:'chiller.glb', points:'chiller-points.json', x:10, z:-3},
    ]},
];
