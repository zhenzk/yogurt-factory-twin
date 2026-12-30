import assert from 'node:assert/strict';
import {test} from 'node:test';
import {cloneTile} from '../src/editor-geometry.js';
globalThis.window = {};
await import('../../js/studio-runtime.js');

const point = (ID, Base) => ({ID, Name:ID, Unit:'bar', Source:'simulate', Base, Min:0, Max:100, PeriodSec:20});
const plant = () => ({ID:'hall', DataTag:{PointIDs:['b','a'],Formula:'first',Unit:'bar'},
  Devices:[{ID:'left',Points:[point('a',100)]},{ID:'right',Points:[point('b',0)]}],
  Connections:[{From:'left',To:'right',Kind:'pipe'}]});
const tag = w => window.StudioRuntime.summary([w],true)[0].Tag;

test('draft label keeps zero, selection order and completeness',()=>{
  const w=plant();
  assert.equal(tag(w).Value,0);
  w.Devices[0].SimMode='stale';
  assert.equal(tag(w).Value,null);
  assert.equal(tag(w).Count,1);
  w.Devices[0].SimMode='normal';
  w.Devices[0].Points[0].Unit='℃';
  assert.equal(tag(w).Value,null);
});
test('copies retain geometry but no sampling credentials, identity or thresholds',()=>{
  const w=plant(),p=w.Devices[0].Points[0];
  Object.assign(p,{Source:'mqtt',SourceID:'main',Topic:'lab/line',ClientID:'demo',Group:'A',Key:'k',Address:'history',AlarmEnabled:true,AlarmHigh:3,Node:'part',Display:false});
  const before=structuredClone(w), c=cloneTile(w), a=c.Devices[0].Points[0];
  assert.deepEqual(w,before);
  assert.notEqual(a.ID,p.ID);
  assert.equal(a.Display,false);
  assert.equal(a.Node,'part');
  for(const key of ['SourceID','Topic','ClientID','Group','Key','AlarmEnabled']) assert.ok(!a[key],key);
  assert.notEqual(a.Address,p.Address);
  assert.notEqual(a.AlarmHigh,p.AlarmHigh);
  assert.equal(c.Connections[0].From,c.Devices[0].ID);
  assert.deepEqual(c.DataTag.Refs,[1,0].map(i=>({TileID:c.Devices[i].ID,PointID:c.Devices[i].Points[0].ID})));
});

import {qualityTotals, samplingStatus, usableReading, alertLabel} from '../src/runtime-quality.js';
test('transport, validity and alarm counts are independent',()=>{
 const bad={State:'stale',PointCount:2,ValidCount:0,AlarmCount:0};
 assert.match(samplingStatus([bad],'mqtt-connected'),/陈旧.*告警未知/);
 assert.equal(alertLabel(0,2,0),'未知');
 assert.equal(alertLabel(1,2,0),'待确认');
 assert.equal(alertLabel(1,1,0),'0');
 const partial={State:'alarm',PointCount:2,ValidCount:1,AlarmCount:1};
 assert.deepEqual(qualityTotals([bad,partial]),{points:4,valid:1,alarms:1,objects:1});
 assert.match(samplingStatus([bad,partial],'mqtt-connected'),/部分有效 1\/4/);
 assert.equal(usableReading({Quality:'online',Value:0},false),true);
 for(const Quality of ['stale','offline','模拟','模拟HTTP'])assert.equal(usableReading({Quality,Value:5},false),false);
});

import {bindingWarnings,buildPartIndex,resolvePart} from '../src/model-parts.js';
test('publication detects exact source reuse without exposing collection keys',()=>{
 const p={Name:'压力',Source:'mqtt',SourceID:'main',Topic:'private-topic',ClientID:'private-id',Group:'private-group',Key:' K'};
 const rows=[{Name:'甲',Points:[p]},{Name:'乙',Points:[{...p,Key:'K'}]}];
 assert.deepEqual(bindingWarnings(rows),[]);
 rows[1].Points.push({...p});
 const warnings=bindingWarnings(rows);
 assert.equal(warnings.length,1);
 assert.ok(!warnings[0].includes('private-'));
});
test('model replacement needs exact part names outside the historical example',()=>{
 const names=buildPartIndex(['CIP01_AcidTank','X01_Motor','X02_Motor'],['CIP01_Pump']);
 assert.equal(resolvePart(names,'CIP01_AcidTank'),'CIP01_AcidTank');
 assert.equal(resolvePart(names,'CIP02_AcidTank'),'');
 assert.equal(resolvePart(names,'CIP02_AcidTank',true),'CIP01_AcidTank');
 assert.equal(resolvePart(names,'X03_Motor',true),'');
 assert.equal(resolvePart(names,'CIP01_Pump',true),'');
});

import {anonymousStructure,mergeDashboardZone,dashboardChanges} from '../src/dashboard-plan.js';
test('local AI patch cannot replace a locked widget, title or data binding',()=>{
 const layout={Title:'不可外发',Theme:'light',Widgets:[{ID:'w1',Type:'point',Zone:'left',Title:'内部名称',Refs:[{TileID:'test',PointID:'p'}]},{ID:'q',Type:'summary',Zone:'right',Title:'概况'}]};
 const reply={Title:'新标题',Theme:'dark',Widgets:[{ID:'w1',Type:'alarms',Zone:'right',Title:'告警'}]};
 const merged=mergeDashboardZone(layout,reply,'right');
 assert.equal(merged.Title,layout.Title);
 assert.equal(merged.Theme,layout.Theme);
 assert.equal(merged.Widgets[1].ID,'q');
 assert.deepEqual(merged.Widgets[0],layout.Widgets[0]);
 assert.deepEqual(anonymousStructure(layout),[{Zone:'left',Type:'point'},{Zone:'right',Type:'summary'}]);
 assert.equal(dashboardChanges(layout,merged).length,1);
 assert.throws(()=>mergeDashboardZone(layout,reply,'left'));
});

test('threshold equality is normal, explicit teaching alarms are retained',()=>{
 for(const v of [0,100]){
  const p={...point('p',v),AlarmEnabled:true,AlarmLow:0,AlarmHigh:100};
  const one=mode=>window.StudioRuntime.preview([p],100000,{SimMode:mode})[0];
  assert.equal(one('normal').Alarm,false);
  assert.equal(one('alarm').Alarm,true);
 }
});
