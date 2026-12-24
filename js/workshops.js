// 车间与设备布局配置：加车间/加设备只改这里。glb 为 assets/glb 下文件名，points 为 config/points 下点位表。
window.WORKSHOPS = [
  { id:'fermentation', name:'发酵车间', desc:'发酵罐群 + CIP 清洗', color:0x5f6f68,
    devices:[
      {id:'FER01', glb:'fermenter.glb', points:'fermenter-points.json', x:-7, z:-3},
      {id:'FER02', glb:'fermenter.glb', points:'fermenter-points.json', x:-2.5, z:-3},
      {id:'FER03', glb:'fermenter.glb', points:'fermenter-points.json', x:2, z:-3},
      {id:'CIP01', glb:'cip.glb', points:'cip-points.json', x:7.5, z:-2},
    ]},
  { id:'filling', name:'灌装车间', desc:'杯装灌装 + 输送 + 码垛', color:0x66727e,
    devices:[
      {id:'FIL01', glb:'filler.glb', points:'filler-points.json', x:-6, z:-3},
      {id:'CON01', glb:'conveyor.glb', points:'conveyor-points.json', x:1.5, z:-3},
      {id:'PAL01', glb:'palletizer.glb', points:'palletizer-points.json', x:7, z:-2},
    ]},
  { id:'coldstore', name:'成品冷库', desc:'冷库 2–6℃ + AGV 转运', color:0x5e6d78,
    devices:[
      {id:'CLD01', glb:'coldstore.glb', points:'coldstore-points.json', x:-4, z:-3},
      {id:'AGV01', glb:'agv.glb', points:'agv-points.json', x:4.5, z:2, rotY:Math.PI/2},
      {id:'CON01', glb:'conveyor.glb', points:'conveyor-points.json', x:5, z:-4},
    ]},
];
