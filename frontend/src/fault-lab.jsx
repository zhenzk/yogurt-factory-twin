// Fault-diagnosis training cabin （故障诊断实训舱）.
// Injects a labelled simulated fault through the real alarm loop
// (POST /api/studio/telemetry/alarms/demo, source=simulate-demo), lets the
// learner inspect check points, pick a root cause, ack the alarm and get
// scored feedback. Recovery goes through the same endpoint, so alarms
// close exactly like real ones. Check values that are not injected are
// scenario-simulated and labelled as such; nothing here is real plant data.
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Alert, App, Button, Card, Drawer, Empty, Radio, Space, Steps, Tag, Typography } from 'antd';
import { json, request } from './api.js';
import { modelStem } from './design-rules.js';
import './fault-lab.css';

const { Text, Paragraph } = Typography;
const fmt = (v) => (v == null || !Number.isFinite(v) ? '—' : String(Math.round(v * 10) / 10));

function limitsOf(p) {
  if (p?.AlarmEnabled && p.AlarmLow < p.AlarmHigh) return [p.AlarmLow, p.AlarmHigh];
  if (p && p.Max > p.Min) return [p.Min, p.Max];
  return null;
}
function findPoint(tiles, models, pointRe, excludeTileId) {
  for (const t of tiles) {
    if (!models.includes(modelStem(t)) || t.ID === excludeTileId) continue;
    // Prefer the most specific name (e.g. 罐内温度（探头） over 罐内温度).
    const hits = (t.Points || []).filter((x) => pointRe.test(x.Name || '') && limitsOf(x))
      .sort((a, b) => (b.Name || '').length - (a.Name || '').length);
    if (hits[0]) return { tile: t, point: hits[0], low: limitsOf(hits[0])[0], high: limitsOf(hits[0])[1] };
  }
  return null;
}
// Injected value relative to the point's own limits, so the same scenario
// works on the example factory and on template-built factories.
function faultValue(ref, mode) {
  const span = ref.high - ref.low;
  if (mode === 'above') return Math.round((ref.high + Math.max(1.5, span * 0.35)) * 10) / 10;
  if (mode === 'below') return Math.round((ref.low - Math.max(3, span * 0.35)) * 10) / 10;
  return Math.round((ref.low - 50) * 10) / 10; // jump-low: probe drop-out signature
}

const SCENARIOS = [
  {
    id: 'coldstore-warm',
    title: '冷库升温',
    symptom: '成品冷库库温报警，超出 2–6℃ 冷藏范围。先查测点，再判断是制冷问题还是探头问题。',
    primary: { models: ['coldstore'], point: /库温|库内温度/, mode: 'above' },
    corroborate: { models: ['chiller'], point: /冷水出水温度|出水温度/, mode: 'above' },
    checks: (c) => [
      { label: `${c.primary.tile.Name} · ${c.primary.point.Name}`, value: fmt(c.primary.value), unit: c.primary.point.Unit, state: 'alarm', note: `限值 ${fmt(c.primary.low)}–${fmt(c.primary.high)}${c.primary.point.Unit}，已超上限`, injected: true },
      { label: '冷库第二探头温度', value: fmt(c.primary.value - 0.2), unit: '℃', state: 'alarm', note: '两支探头读数一致，不是单探头漂移' },
      ...(c.corr ? [{ label: `${c.corr.tile.Name} · ${c.corr.point.Name}`, value: fmt(c.corr.value), unit: c.corr.point.Unit, state: 'alarm', note: `限值 ${fmt(c.corr.low)}–${fmt(c.corr.high)}${c.corr.point.Unit}，冷水供水偏热`, injected: true }] : []),
      { label: '蒸发器风机运行', value: '运行', unit: '', state: 'normal', note: '风机在转，库内冷风循环正常' },
      { label: '冷库门状态', value: '已关闭', unit: '', state: 'normal', note: '门帘完整，无长时间开门记录' },
    ],
    options: ['制冷系统故障，冷水机组出力不足', '库温探头故障，实际温度正常', '冷库门未关严，冷气外泄', '化霜未结束，属正常升温'],
    answer: 0,
    explain: '两支探头一致升高 + 冷水出水温度同步超限，说明冷源本身供冷不足；风机与库门正常，可排除循环与外泄。处置：确认报警、通知动力站检查冷水机组负荷与冷媒，库温回落到 6℃ 以下前成品暂缓出库。',
  },
  {
    id: 'probe-offline',
    title: '探头断线',
    symptom: '发酵罐温度测点瞬间跳变报警。判断是真实温度异常，还是仪表信号问题。',
    primary: { models: ['fermenter'], point: /罐内温度（探头）|罐内温度/, mode: 'jump-low' },
    corroborate: null,
    checks: (c) => [
      { label: `${c.primary.tile.Name} · ${c.primary.point.Name}`, value: fmt(c.primary.value), unit: c.primary.point.Unit, state: 'alarm', note: '读数瞬间跌到量程外，非渐变过程', injected: true },
      { label: '同罐另一温度测点', value: '37.6', unit: '℃', state: 'normal', note: '在 30–45℃ 发酵范围内' },
      { label: '夹套温度', value: '25.1', unit: '℃', state: 'normal', note: '夹套冷却正常' },
      { label: '罐内压力', value: '0.10', unit: 'MPa', state: 'normal', note: '无异常升压，发酵产气平稳' },
      { label: '相邻发酵罐温度', value: '37.9', unit: '℃', state: 'normal', note: '同批罐温度一致' },
    ],
    options: ['冷却水中断，罐温失控', '温度探头或信号线断线', '发酵产热异常，真实超温', '进料温度过高带入热量'],
    answer: 1,
    explain: '单测点瞬间跳到量程外、同罐另一测点与夹套/压力全部正常，是典型的探头或信号线断线特征，不是真实温度变化。处置：确认报警、切换备用测点监视、通知仪表检修接线，不要按真实超温停罐。',
  },
  {
    id: 'fermenter-hot',
    title: '发酵罐温度异常',
    symptom: '发酵罐罐温持续升高并报警。判断是冷却失效还是仪表误报。',
    primary: { models: ['fermenter'], point: /罐内温度$/, mode: 'above' },
    corroborate: { models: ['fermenter'], point: /夹套温度/, mode: 'above', sameTile: true },
    checks: (c) => [
      { label: `${c.primary.tile.Name} · ${c.primary.point.Name}`, value: fmt(c.primary.value), unit: c.primary.point.Unit, state: 'alarm', note: `限值 ${fmt(c.primary.low)}–${fmt(c.primary.high)}${c.primary.point.Unit}，渐升超限`, injected: true },
      { label: '罐温探头复核值', value: fmt(c.primary.value - 0.3), unit: '℃', state: 'alarm', note: '双探头一致，排除单探头漂移' },
      ...(c.corr ? [{ label: `${c.corr.tile.Name} · ${c.corr.point.Name}`, value: fmt(c.corr.value), unit: c.corr.point.Unit, state: 'alarm', note: '夹套也热，冷却没有把热量带走', injected: true }] : []),
      { label: '冷水机组出水温度', value: '7.1', unit: '℃', state: 'normal', note: '冷源供水正常，问题在本罐支路' },
      { label: '搅拌运行', value: '运行', unit: '', state: 'normal', note: '搅拌正常，罐内温度均匀' },
    ],
    options: ['罐温探头漂移误报', '冷水机组故障，全厂供冷不足', '夹套冷却阀未开或冷却水流量不足', '搅拌停转导致局部过热'],
    answer: 2,
    explain: '罐温双探头一致渐升、夹套同步变热，而冷源供水正常、搅拌正常，说明本罐夹套冷却支路没通（阀门未开/流量不足）。处置：确认报警、现场开大夹套冷却阀并核流量，温度回落后评估本批发酵质量。',
  },
  {
    id: 'pasteurizer-cold',
    title: '杀菌温度不足',
    symptom: '巴氏杀菌机出口温度低于下限报警。判断是供汽问题还是测点问题。',
    primary: { models: ['pasteurizer'], point: /杀菌出口温度|出料温度/, mode: 'below' },
    corroborate: { models: ['pasteurizer'], point: /保温温度/, mode: 'below', sameTile: true },
    checks: (c) => [
      { label: `${c.primary.tile.Name} · ${c.primary.point.Name}`, value: fmt(c.primary.value), unit: c.primary.point.Unit, state: 'alarm', note: `限值 ${fmt(c.primary.low)}–${fmt(c.primary.high)}${c.primary.point.Unit}，低于杀菌下限`, injected: true },
      ...(c.corr ? [{ label: `${c.corr.tile.Name} · ${c.corr.point.Name}`, value: fmt(c.corr.value), unit: c.corr.point.Unit, state: 'alarm', note: '保温段同步偏低，不是单点误报', injected: true }] : []),
      { label: '蒸汽压力', value: '3.2', unit: 'bar', state: 'warn', note: '明显低于日常供汽压力' },
      { label: '进料流量', value: '15.0', unit: 't/h', state: 'normal', note: '流量正常，未超负荷进料' },
      { label: '进料温度', value: '6.1', unit: '℃', state: 'normal', note: '来料温度正常' },
    ],
    options: ['出口温度探头故障误报', '蒸汽压力不足或供汽阀问题', '进料流量过大冲垮温度', '来料温度过低'],
    answer: 1,
    explain: '出口与保温温度同步偏低、蒸汽压力明显不足，而流量与来料温度正常，指向供汽侧。处置：确认报警、杀菌温度未恢复前物料回流或停机待检（不得放行未杀菌物料），通知动力站恢复蒸汽压力。',
  },
];

export function FaultLabEntry({ factoryId, factory, demo, autoOpen, size }) {
  const { message } = App.useApp();
  const [open, setOpen] = useState(!!autoOpen);
  const [scenarioId, setScenarioId] = useState('');
  const [phase, setPhase] = useState('pick'); // pick | injected | judged
  const [ctx, setCtx] = useState(null);
  const [viewed, setViewed] = useState(new Set());
  const [choice, setChoice] = useState(null);
  const [acked, setAcked] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [scores, setScores] = useState({});
  const injectedRef = useRef([]);

  // Runtime page holds the compact snapshot (points stripped); fetch the
  // full published snapshot on open so scenarios match real configured points.
  const [fullFactory, setFullFactory] = useState(null);
  useEffect(() => {
    if (!open || !factoryId) return undefined;
    let alive = true;
    request('/api/studio/runtime/' + encodeURIComponent(factoryId))
      .then((d) => { if (alive && d?.Factory) setFullFactory(d.Factory); })
      .catch(() => {});
    return () => { alive = false; };
  }, [open, factoryId]);
  const tiles = useMemo(() => {
    const out = [];
    for (const w of (fullFactory || factory)?.Workshops || []) { out.push(w); out.push(...(w.Devices || [])); }
    return out;
  }, [factory, fullFactory]);
  const resolved = useMemo(() => SCENARIOS.map((s) => {
    const primary = findPoint(tiles, s.primary.models, s.primary.point);
    let corr = null;
    if (primary && s.corroborate) {
      corr = s.corroborate.sameTile
        ? findPoint([primary.tile], s.corroborate.models, s.corroborate.point)
        : findPoint(tiles, s.corroborate.models, s.corroborate.point, primary.tile.ID);
    }
    return { ...s, primary, corr, ready: !!primary };
  }), [tiles]);
  const scenario = resolved.find((s) => s.id === scenarioId);
  const doneCount = Object.keys(scores).length;
  const totalScore = Object.values(scores).reduce((a, b) => a + b, 0);

  async function inject(s) {
    setBusy(true); setError('');
    try {
      const spec = SCENARIOS.find((x) => x.id === s.id);
      const refs = [{ ...s.primary, value: faultValue(s.primary, spec.primary.mode) }];
      if (s.corr) refs.push({ ...s.corr, value: faultValue(s.corr, spec.corroborate.mode) });
      const alarms = [];
      for (const r of refs) {
        const d = await json('/api/studio/telemetry/alarms/demo', 'POST', {
          FactoryID: factoryId, TileID: r.tile.ID, PointID: r.point.ID, Value: r.value,
        });
        alarms.push(d.alarm);
        injectedRef.current.push({ tileId: r.tile.ID, pointId: r.point.ID });
      }
      setCtx({ primary: refs[0], corr: refs[1] || null, alarms });
      setViewed(new Set()); setChoice(null); setAcked(false); setPhase('injected');
      message.warning('故障已注入（模拟数据）：报警已进入报警闭环');
    } catch (e) {
      setError(e.status === 403
        ? '注入被拒绝：需要维护账号登录后才能走报警闭环注入故障。请先登录维护账号再打开实训舱。'
        : '注入失败：' + e.message);
    } finally { setBusy(false); }
  }

  async function ack() {
    if (!ctx?.alarms?.length) return;
    setBusy(true);
    try {
      for (const a of ctx.alarms) await json(`/api/studio/telemetry/alarms/${a.id}/ack`, 'POST', {});
      setAcked(true);
      message.success('报警已确认（报警闭环）');
    } catch (e) {
      message.error(e.status === 403 ? '确认失败：需要维护权限' : '确认失败：' + e.message);
    } finally { setBusy(false); }
  }

  async function recover() {
    const list = injectedRef.current.splice(0);
    for (const r of list) {
      try {
        await json('/api/studio/telemetry/alarms/demo', 'POST', {
          FactoryID: factoryId, TileID: r.tileId, PointID: r.pointId, Recover: true,
        });
      } catch { /* best effort: sampler also recovers in-band values */ }
    }
  }

  function judge() {
    if (choice == null || !scenario) return;
    const rootScore = choice === scenario.answer ? 60 : 0;
    const checkScore = viewed.size >= 3 ? 20 : viewed.size >= 1 ? 10 : 0;
    const ackScore = acked ? 20 : 0;
    setScores((prev) => ({ ...prev, [scenario.id]: rootScore + checkScore + ackScore }));
    setPhase('judged');
  }

  async function finish(nextId) {
    setBusy(true);
    await recover();
    setBusy(false);
    setCtx(null); setPhase('pick'); setScenarioId(nextId || '');
    if (nextId) {
      const s = resolved.find((x) => x.id === nextId);
      if (s?.ready) inject(s);
    }
  }

  async function close() {
    if (injectedRef.current.length) { setBusy(true); await recover(); setBusy(false); }
    setOpen(false); setCtx(null); setPhase('pick'); setScenarioId('');
  }

  const checks = scenario && ctx ? scenario.checks(ctx) : [];
  const step = phase === 'pick' ? 0 : phase === 'injected' ? (choice == null ? 1 : 2) : 3;

  return (
    <>
      <Button id="faultLabEntry" size={size} type="primary" ghost onClick={() => setOpen(true)}>
        故障实训
      </Button>
      <Drawer
        title={<Space wrap>故障诊断实训舱<Tag color="gold">模拟数据 · 非真实故障</Tag>{doneCount > 0 && <Tag color="blue">已完成 {doneCount}/{SCENARIOS.length} · 总分 {totalScore}</Tag>}</Space>}
        open={open}
        onClose={close}
        width={Math.min(760, typeof window !== 'undefined' ? window.innerWidth : 760)}
        destroyOnHidden
      >
        {!demo && <Alert type="warning" showIcon style={{ marginBottom: 12 }} message="当前不是演示模式" description="实训注入会写入报警闭环（标注 simulate-demo）。正式生产模式请勿在此注入，先切演示模式或用示例工厂练习。" />}
        <Steps size="small" current={step} style={{ marginBottom: 16 }} items={[{ title: '注入故障' }, { title: '查测点' }, { title: '判根因' }, { title: '反馈处置' }]} />
        {error && <Alert type="error" showIcon message={error} style={{ marginBottom: 12 }} />}
        {phase === 'pick' && (
          <div className="fl-grid">
            {resolved.map((s) => (
              <Card key={s.id} size="small" title={s.title} extra={scores[s.id] != null ? <Tag color={scores[s.id] >= 80 ? 'green' : 'orange'}>{scores[s.id]} 分</Tag> : null}>
                <Paragraph type="secondary" style={{ minHeight: 44 }}>{s.symptom}</Paragraph>
                {s.ready
                  ? <Button type="primary" loading={busy} onClick={() => { setScenarioId(s.id); inject(s); }}>注入故障开始实训</Button>
                  : <Text type="secondary">当前工厂缺少该场景的设备点位，换示例工厂可练。</Text>}
              </Card>
            ))}
          </div>
        )}
        {scenario && ctx && phase !== 'pick' && (
          <>
            <Alert type="error" showIcon style={{ marginBottom: 12 }}
              message={`报警（模拟注入）：${ctx.alarms.map((a) => `${a.tileName} ${a.pointName} ${fmt(a.value)}${a.unit || ''}`).join('；')}`}
              description="报警已进入真实报警闭环（source=simulate-demo），可在运行页「报警」列表看到、确认、恢复。下方检查值中，带「报警闭环」的是注入值，其余为场景模拟检查值。"
              action={!acked && phase === 'injected' ? <Button size="small" danger loading={busy} onClick={ack}>确认报警</Button> : acked ? <Tag color="green">已确认</Tag> : null} />
            <Typography.Title level={5}>点测点看值（已查 {viewed.size}/{checks.length}）</Typography.Title>
            <div className="fl-checks">
              {checks.map((row, i) => {
                const seen = viewed.has(i);
                return (
                  <button key={i} type="button" className={'fl-check' + (seen ? ' seen state-' + row.state : '')}
                    onClick={() => setViewed((prev) => new Set(prev).add(i))}>
                    <span className="fl-check-label">{row.label}{row.injected && <Tag color="red" style={{ marginLeft: 6 }}>报警闭环</Tag>}</span>
                    {seen
                      ? <span className="fl-check-value"><strong>{row.value}{row.unit ? ' ' + row.unit : ''}</strong><small>{row.note}</small></span>
                      : <span className="fl-check-hidden">点击查看</span>}
                  </button>
                );
              })}
            </div>
            <Typography.Title level={5} style={{ marginTop: 16 }}>选择根因</Typography.Title>
            <Radio.Group value={choice} disabled={phase === 'judged'} onChange={(e) => setChoice(e.target.value)} className="fl-options">
              {scenario.options.map((o, i) => (
                <Radio key={i} value={i} className={phase === 'judged' && i === scenario.answer ? 'fl-right' : phase === 'judged' && i === choice ? 'fl-wrong' : ''}>{o}</Radio>
              ))}
            </Radio.Group>
            {phase === 'injected' && (
              <Space wrap style={{ marginTop: 16 }}>
                <Button type="primary" disabled={choice == null} onClick={judge}>提交判分</Button>
                {!acked && <Text type="secondary">提示：先点上方「确认报警」走完闭环，判分含处置分。</Text>}
              </Space>
            )}
            {phase === 'judged' && (
              <>
                <Alert style={{ marginTop: 16 }} type={choice === scenario.answer ? 'success' : 'warning'} showIcon
                  message={`${choice === scenario.answer ? '根因判断正确' : '根因判断不对'} · 本题 ${scores[scenario.id]} 分（根因 ${choice === scenario.answer ? 60 : 0} + 查测点 ${viewed.size >= 3 ? 20 : viewed.size >= 1 ? 10 : 0} + 确认报警 ${acked ? 20 : 0}）`}
                  description={scenario.explain} />
                <Space wrap style={{ marginTop: 16 }}>
                  <Button type="primary" loading={busy} onClick={() => finish('')}>恢复故障并返回场景列表</Button>
                  {resolved.filter((s) => s.ready && s.id !== scenario.id && scores[s.id] == null).slice(0, 1).map((s) => (
                    <Button key={s.id} loading={busy} onClick={() => finish(s.id)}>恢复并练下一场景：{s.title}</Button>
                  ))}
                </Space>
              </>
            )}
          </>
        )}
        {phase === 'pick' && !resolved.some((s) => s.ready) && <Empty description="当前工厂没有可实训的设备点位" />}
      </Drawer>
    </>
  );
}
