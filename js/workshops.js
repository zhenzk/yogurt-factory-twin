// 车间与设备布局配置：加车间/加设备只改这里。glb 为 assets/glb 下文件名，points 为 config/points 下点位表。
window.WORKSHOPS = [
  { id:'raw', name:'原料预处理', desc:'奶仓 → 巴氏杀菌 → 均质（产线连通）', color:0x5f7268,
    devices:[
      {id:'SIL01', glb:'silo.glb', points:'silo-points.json', x:-9, z:-3},
      {id:'PAS01', glb:'pasteurizer.glb', points:'pasteurizer-points.json', x:-1, z:-3},
      {id:'HOM01', glb:'homogenizer.glb', points:'homogenizer-points.json', x:7, z:-3},
    ]},
  { id:'fermentation', name:'发酵车间', desc:'发酵罐群 → 输送管道 → CIP 清洗（产线连通）', color:0x5f6f68,
    devices:[
      {id:'FER01', glb:'fermenter.glb', points:'fermenter-points.json', x:-10, z:-3},
      {id:'FER02', glb:'fermenter.glb', points:'fermenter-points.json', x:-5, z:-3},
      {id:'FER03', glb:'fermenter.glb', points:'fermenter-points.json', x:0, z:-3},
      {id:'CIP01', glb:'cip.glb', points:'cip-points.json', x:7.5, z:-3},
    ]},
  { id:'filling', name:'灌装车间', desc:'超洁净灌装 → 封口检重 → 输送 → 智能码垛（产线连通）', color:0x66727e,
    devices:[
      {id:'FIL01', glb:'filler.glb', points:'filler-points.json', x:-9.5, z:-3},
      {id:'CON01', glb:'conveyor.glb', points:'conveyor-points.json', x:0, z:-3},
      {id:'PAL01', glb:'palletizer.glb', points:'palletizer-points.json', x:8.5, z:-3},
    ]},
  { id:'coldstore', name:'成品冷库', desc:'输送 → AGV 转运 → 成品冷库 2–6℃（产线连通）', color:0x5e6d78,
    devices:[
      {id:'CON01', glb:'conveyor.glb', points:'conveyor-points.json', x:-9, z:-3},
      {id:'AGV01', glb:'agv.glb', points:'agv-points.json', x:-5.2, z:-0.6}, // 车道取货位，路线动画驱动
      {id:'CLD01', glb:'coldstore.glb', points:'coldstore-points.json', x:7, z:-3},
    ]},
  { id:'utility', name:'CIP · 动力站', desc:'CIP 清洗 + 锅炉蒸汽 + 空压 + 冷水（公用工程）', color:0x6b6f66,
    devices:[
      {id:'CIP01', glb:'cip.glb', points:'cip-points.json', x:-11, z:-3},
      {id:'BOI01', glb:'boiler.glb', points:'boiler-points.json', x:-3.5, z:-3},
      {id:'AIR01', glb:'aircompressor.glb', points:'aircompressor-points.json', x:3.5, z:-3},
      {id:'CHL01', glb:'chiller.glb', points:'chiller-points.json', x:10, z:-3},
    ]},
];
