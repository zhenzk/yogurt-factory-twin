// Telemetry entries: alarm drawer (runtime), point trend mini chart (device
// card) and the PLC data-mapping wizard + ingest status (settings).
// All data comes from /api/studio/telemetry/*; nothing is invented client
// side. Demo alarms are labelled simulate-demo, stale live values stay
// frozen with a growing age, and IoTDB is reported as not integrated.
import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  Alert, App, Badge, Button, Card, Col, Drawer, Empty, Input, InputNumber,
  Row, Segmented, Select, Space, Spin, Statistic, Steps, Table, Tabs, Tag,
  Typography,
} from 'antd';
import { json, request } from './api.js';
import './telemetry.css';

const { Text, Paragraph } = Typography;
const enc = encodeURIComponent;

export const fmtTime = (v) => {
  const t = Date.parse(v || '');
  return Number.isFinite(t) ? new Date(t).toLocaleString('zh-CN', { hour12: false }) : '—';
};
export const fmtClock = (v) => {
  const t = Date.parse(v || '');
  return Number.isFinite(t)
    ? new Date(t).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false })
    : '—';
};
export const fmtAge = (sec) => {
  const s = Math.max(0, Math.floor(Number(sec) || 0));
  if (s < 60) return s + ' 秒前';
  if (s < 3600) return Math.floor(s / 60) + ' 分钟前';
  if (s < 86400) return Math.floor(s / 3600) + ' 小时前';
  return Math.floor(s / 86400) + ' 天前';
};
const fmtNum = (v) => (Number.isFinite(v) ? String(Math.round(v * 1000) / 1000) : '—');

const SOURCE_LABEL = {
  'simulate-demo': '演示触发（模拟）',
  simulate: '模拟数据',
  'http-push': 'HTTP 推送',
  http: 'HTTP 推送',
  mqtt: 'MQTT 采集',
  iotdb: 'IoTDB',
};
const sourceLabel = (s) => SOURCE_LABEL[s] || s || '未知来源';

const STATUS_TAG = {
  active: <Tag color="red">报警中</Tag>,
  acked: <Tag color="orange">已确认</Tag>,
  recovered: <Tag color="green">已恢复</Tag>,
};

// ---------------------------------------------------------------- alarms ---

function AlarmRow({ alarm, onAck, onGoto, acking }) {
  const a = alarm;
  return (
    <div
      className={'tm-alarm-row' + (a.status === 'active' ? ' is-active' : '')}
      onClick={() => onGoto(a)}
      title="点击直达设备"
    >
      <div className="tm-alarm-main">
        <Space wrap size={6}>
          {STATUS_TAG[a.status] || <Tag>{a.status}</Tag>}
          <strong>{a.tileName || a.tileId}</strong>
          <span>{a.pointName || a.pointId}</span>
          {a.workshopName && a.workshopName !== a.tileName && (
            <Text type="secondary">{a.workshopName}</Text>
          )}
        </Space>
        <div className="tm-alarm-meta">
          {fmtTime(a.startedAt)} · {sourceLabel(a.source)}
          {a.ackedAt && <> · {a.ackedBy || '已确认'} 于 {fmtClock(a.ackedAt)} 确认</>}
          {a.recoveredAt && <> · {fmtClock(a.recoveredAt)} 恢复</>}
        </div>
      </div>
      <div className="tm-alarm-value">
        <strong>{fmtNum(a.value)}{a.unit ? ' ' + a.unit : ''}</strong>
        <span>限 {fmtNum(a.alarmLow)} ~ {fmtNum(a.alarmHigh)}{a.unit ? ' ' + a.unit : ''}</span>
        {Number.isFinite(a.peakValue) && a.peakValue !== a.value && (
          <span>峰值 {fmtNum(a.peakValue)}</span>
        )}
      </div>
      <Space direction="vertical" size={4} className="tm-alarm-actions">
        {a.status === 'active' && (
          <Button
            size="small"
            type="primary"
            loading={acking}
            onClick={(e) => { e.stopPropagation(); onAck(a); }}
          >
            确认
          </Button>
        )}
        <Button size="small" type="link" onClick={(e) => { e.stopPropagation(); onGoto(a); }}>
          查看设备
        </Button>
      </Space>
    </div>
  );
}

// Alarm button + list drawer. The single alarm entry on the runtime page:
// current alarms, history tab, ack, click-through to the device, and a small
// demo trigger (demo mode only, records stay labelled simulate-demo).
export function AlarmEntry({ factoryId, demo, onGoto, size }) {
  const { message } = App.useApp();
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState('current');
  const [rows, setRows] = useState({ current: null, history: null });
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [ackingId, setAckingId] = useState(0);
  const [demoBusy, setDemoBusy] = useState(false);
  const [openCount, setOpenCount] = useState(0);
  const seq = useRef(0);

  const loadCount = async () => {
    if (!factoryId || document.hidden) return;
    try {
      const d = await request(`/api/studio/telemetry/alarms?factory=${enc(factoryId)}&limit=1`);
      setOpenCount(d.total || 0);
    } catch { /* count is best-effort; the drawer reports real errors */ }
  };
  useEffect(() => {
    loadCount();
    const t = setInterval(loadCount, 20000);
    return () => clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [factoryId]);

  const load = async (which) => {
    if (!factoryId) return;
    const n = ++seq.current;
    setLoading(true);
    setError('');
    try {
      const path = which === 'history'
        ? `/api/studio/telemetry/alarms/history?factory=${enc(factoryId)}&limit=100`
        : `/api/studio/telemetry/alarms?factory=${enc(factoryId)}&limit=100`;
      const d = await request(path);
      if (n !== seq.current) return;
      setRows((r) => ({ ...r, [which]: d.alarms || [] }));
      if (which === 'current') setOpenCount(d.total ?? (d.alarms || []).length);
    } catch (e) {
      if (n === seq.current) setError(e.message || '报警读取失败');
    } finally {
      if (n === seq.current) setLoading(false);
    }
  };

  useEffect(() => { if (open) load(tab); /* eslint-disable-next-line */ }, [open, tab, factoryId]);
  // Keep the open drawer truthful: sampler may recover/raise alarms meanwhile.
  useEffect(() => {
    if (!open) return undefined;
    const t = setInterval(() => { if (!document.hidden) load(tab); }, 10000);
    return () => clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, tab, factoryId]);

  const ack = async (a) => {
    setAckingId(a.id);
    try {
      await json(`/api/studio/telemetry/alarms/${a.id}/ack`, 'POST', {});
      message.success('已确认报警');
      await load(tab);
      loadCount();
    } catch (e) {
      message.error(e.status === 403 ? '确认失败：需要维护权限' : '确认失败：' + e.message);
      await load(tab);
    } finally {
      setAckingId(0);
    }
  };

  const demoTrigger = async (recover) => {
    setDemoBusy(true);
    try {
      const d = await json('/api/studio/telemetry/alarms/demo', 'POST', {
        FactoryID: factoryId, Recover: !!recover,
      });
      message.success(recover ? '演示报警已恢复（模拟）' : '演示报警已触发（模拟，非真实报警）');
      setTab('current');
      await load('current');
      loadCount();
      return d;
    } catch (e) {
      message.error('演示触发失败：' + e.message);
    } finally {
      setDemoBusy(false);
    }
  };

  const goto = (a) => { setOpen(false); onGoto?.(a); };
  const list = rows[tab];
  const hasDemoOpen = (rows.current || []).some((a) => a.source === 'simulate-demo');

  return (
    <>
      <Badge count={openCount} size="small" offset={[-4, 2]}>
        <Button
          id="runtimeAlarmList"
          size={size}
          danger={openCount > 0}
          onClick={() => setOpen(true)}
        >
          报警{openCount > 0 ? ' ' + openCount : ''}
        </Button>
      </Badge>
      <Drawer
        title="报警列表"
        open={open}
        onClose={() => setOpen(false)}
        width={Math.min(720, typeof window !== 'undefined' ? window.innerWidth : 720)}
        extra={<Button size="small" onClick={() => load(tab)} loading={loading}>刷新</Button>}
        footer={demo ? (
          <Space wrap>
            <Text type="secondary">演示入口（模拟数据，非真实报警）：</Text>
            <Button size="small" loading={demoBusy} onClick={() => demoTrigger(false)}>
              演示触发一条
            </Button>
            {hasDemoOpen && (
              <Button size="small" loading={demoBusy} onClick={() => demoTrigger(true)}>
                演示恢复
              </Button>
            )}
          </Space>
        ) : null}
      >
        <Tabs
          activeKey={tab}
          onChange={setTab}
          items={[
            { key: 'current', label: `当前报警${openCount ? '（' + openCount + '）' : ''}` },
            { key: 'history', label: '历史记录' },
          ]}
        />
        {error && <Alert type="error" showIcon message={error} style={{ marginBottom: 12 }} />}
        <Spin spinning={loading && !list}>
          {list && list.length === 0 && (
            <Empty description={tab === 'current' ? '当前没有报警' : '暂无报警历史'} />
          )}
          <div className="tm-alarm-list">
            {(list || []).map((a) => (
              <AlarmRow
                key={a.id}
                alarm={a}
                acking={ackingId === a.id}
                onAck={ack}
                onGoto={goto}
              />
            ))}
          </div>
        </Spin>
        <Paragraph type="secondary" style={{ marginTop: 12 }}>
          点击一条报警直达对应设备；「确认」只标记已处理，数值回到限内后自动变为已恢复。
        </Paragraph>
      </Drawer>
    </>
  );
}

// ----------------------------------------------------------------- trend ---

const TREND_RANGES = [
  { value: '1h', label: '近1小时' },
  { value: '24h', label: '24小时' },
  { value: '7d', label: '7天' },
];

function TrendChart({ points, low, high, unit }) {
  const W = 320, H = 104, padL = 6, padR = 6, padT = 10, padB = 8;
  const times = points.map((p) => Date.parse(p.at));
  const values = points.map((p) => p.value);
  let min = Math.min(...values), max = Math.max(...values);
  if (Number.isFinite(low)) min = Math.min(min, low);
  if (Number.isFinite(high)) max = Math.max(max, high);
  if (max - min < 1e-9) { max += 0.5; min -= 0.5; }
  const span = max - min;
  min -= span * 0.08; max += span * 0.08;
  const t0 = Math.min(...times), t1 = Math.max(...times);
  const x = (t) => padL + (t1 === t0 ? 0.5 : (t - t0) / (t1 - t0)) * (W - padL - padR);
  const y = (v) => padT + (1 - (v - min) / (max - min)) * (H - padT - padB);
  const line = points.map((p) => x(Date.parse(p.at)).toFixed(1) + ',' + y(p.value).toFixed(1)).join(' ');
  const last = points[points.length - 1];
  return (
    <svg
      className="tm-trend-svg"
      viewBox={`0 0 ${W} ${H}`}
      role="img"
      aria-label={`趋势图，${points.length} 个采样点，最新 ${fmtNum(last.value)}${unit ? ' ' + unit : ''}`}
      preserveAspectRatio="none"
    >
      {[0.25, 0.5, 0.75].map((f) => (
        <line key={f} x1={padL} x2={W - padR} y1={padT + f * (H - padT - padB)} y2={padT + f * (H - padT - padB)} className="tm-trend-grid" />
      ))}
      {Number.isFinite(high) && (
        <line x1={padL} x2={W - padR} y1={y(high)} y2={y(high)} className="tm-trend-limit" />
      )}
      {Number.isFinite(low) && (
        <line x1={padL} x2={W - padR} y1={y(low)} y2={y(low)} className="tm-trend-limit" />
      )}
      {points.length > 1
        ? <polyline points={line} className="tm-trend-line" />
        : <circle cx={x(times[0])} cy={y(values[0])} r="3" className="tm-trend-dot" />}
      <circle cx={x(Date.parse(last.at))} cy={y(last.value)} r="3" className="tm-trend-dot" />
    </svg>
  );
}

// Trend mini chart inside the device card. History is sampled and stored by
// the backend, so a page refresh re-reads the same series from the API; the
// chosen point/range also survive refresh via sessionStorage.
export function PointTrend({ factoryId, tileId, points, alarmPointIds, pointId, onPointChange }) {
  const list = useMemo(() => (points || []).filter((p) => p && p.ID), [points]);
  const [range, setRange] = useState(() => {
    try { return sessionStorage.getItem('tmTrendRange') || '1h'; } catch { return '1h'; }
  });
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const seq = useRef(0);

  const storedPoint = (() => {
    try { return sessionStorage.getItem(`tmTrendPoint:${factoryId}:${tileId}`) || ''; } catch { return ''; }
  })();
  const effective =
    list.find((p) => p.ID === pointId) ||
    list.find((p) => p.ID === storedPoint) ||
    list.find((p) => (alarmPointIds || []).includes(p.ID)) ||
    list.find((p) => p.Display !== false) ||
    list[0];

  const choosePoint = (id) => {
    try { sessionStorage.setItem(`tmTrendPoint:${factoryId}:${tileId}`, id); } catch { /* ignore */ }
    onPointChange?.(id);
  };
  const chooseRange = (v) => {
    setRange(v);
    try { sessionStorage.setItem('tmTrendRange', v); } catch { /* ignore */ }
  };

  useEffect(() => {
    if (!factoryId || !tileId || !effective) { setData(null); return undefined; }
    let alive = true;
    const load = async () => {
      if (document.hidden) return;
      const n = ++seq.current;
      setLoading(true);
      try {
        const d = await request(
          `/api/studio/telemetry/trend?factory=${enc(factoryId)}&tile=${enc(tileId)}&point=${enc(effective.ID)}&range=${range}`,
        );
        if (alive && n === seq.current) { setData(d); setError(''); }
      } catch (e) {
        if (alive && n === seq.current) setError(e.message || '趋势读取失败');
      } finally {
        if (alive && n === seq.current) setLoading(false);
      }
    };
    load();
    const t = setInterval(load, 30000);
    return () => { alive = false; clearInterval(t); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [factoryId, tileId, effective?.ID, range]);

  if (!list.length) return null;
  const series = data?.points || [];
  const unit = data?.unit || effective?.Unit || '';
  const low = effective?.Limits?.Low ?? (effective?.AlarmEnabled ? effective.AlarmLow : undefined);
  const high = effective?.Limits?.High ?? (effective?.AlarmEnabled ? effective.AlarmHigh : undefined);
  const last = series[series.length - 1];
  const values = series.map((p) => p.value);

  return (
    <Card size="small" className="tm-trend-card" title="点位趋势">
      <div className="tm-trend-controls">
        <Select
          aria-label="选择趋势点位"
          showSearch
          optionFilterProp="label"
          value={effective?.ID}
          onChange={choosePoint}
          options={list.map((p) => ({
            value: p.ID,
            label: p.Name + (p.Unit ? '（' + p.Unit + '）' : ''),
          }))}
        />
        <Segmented size="small" value={range} onChange={chooseRange} options={TREND_RANGES} />
      </div>
      {error
        ? <Alert type="warning" showIcon message={'趋势暂不可读：' + error} />
        : series.length === 0
          ? (
            <div className="tm-trend-empty">
              {loading ? '正在读取历史采样…' : '暂无历史采样，采样落盘后自动出现（不补造数据）'}
            </div>
          )
          : (
            <>
              <TrendChart points={series} low={low} high={high} unit={unit} />
              <div className="tm-trend-meta">
                <span>{fmtClock(series[0].at)}</span>
                <span>
                  最新 {fmtNum(last.value)}{unit ? ' ' + unit : ''} · 最高 {fmtNum(Math.max(...values))} · 最低 {fmtNum(Math.min(...values))}
                  {(Number.isFinite(low) || Number.isFinite(high)) && ' · 红虚线为报警限'}
                </span>
                <span>{fmtClock(last.at)}</span>
              </div>
            </>
          )}
    </Card>
  );
}

// ------------------------------------------------------- mapping wizard ---

function factoryPointOptions(doc) {
  const groups = [];
  const flat = [];
  for (const w of doc?.Workshops || []) {
    const tiles = [
      ...(w.Points?.length ? [{ ID: w.ID, Name: w.Name + '（本区域）', Points: w.Points }] : []),
      ...(w.Devices || []),
    ];
    for (const t of tiles) {
      if (!t.Points?.length) continue;
      groups.push({
        label: `${w.Name} / ${t.Name}`,
        options: t.Points.map((p) => ({
          value: t.ID + '|' + p.ID,
          label: `${t.Name} · ${p.Name}${p.Unit ? '（' + p.Unit + '）' : ''}`,
        })),
      });
      for (const p of t.Points) flat.push({ tileId: t.ID, tileName: t.Name, point: p });
    }
  }
  return { groups, flat };
}

// Settings data-source area: paste one PLC JSON packet, preview the fuzzy
// mapping, adjust targets, save (whole-factory replace), then watch pushed
// live values with data age / stale freeze. IoTDB stays explicitly
// "未联调" until a real client is integrated.
export function DataMappingPanel({ warn }) {
  const { message } = App.useApp();
  const [factories, setFactories] = useState([]);
  const [factoryId, setFactoryId] = useState('');
  const [payload, setPayload] = useState('');
  const [preview, setPreview] = useState(null);
  const [rows, setRows] = useState([]);
  const [saved, setSaved] = useState([]);
  const [live, setLive] = useState(null);
  const [status, setStatus] = useState(null);
  const [iotdb, setIotdb] = useState(null);
  const [pointGroups, setPointGroups] = useState([]);
  const [flatPoints, setFlatPoints] = useState([]);
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [step, setStep] = useState(0);

  useEffect(() => {
    (async () => {
      try {
        let list = [];
        try {
          const d = await request('/api/studio/factories');
          list = d.factories || [];
        } catch {
          const d = await request('/api/studio/published').catch(() => ({ factories: [] }));
          list = d.factories || [];
        }
        try {
          const ex = await request('/api/studio/example');
          if (ex?.ID && !list.some((f) => f.ID === ex.ID)) {
            list = [...list, { ID: ex.ID, Name: ex.Name + '（示例）' }];
          }
        } catch { /* example factory is optional */ }
        setFactories(list);
        if (list.length) setFactoryId((cur) => cur || list[0].ID);
      } catch (e) {
        setError('工厂列表读取失败：' + e.message);
      }
    })();
    request('/api/studio/telemetry/iotdb/status').then(setIotdb).catch(() => {});
  }, []);

  const loadStatus = async (fid) => {
    try {
      const [st, lv, mp] = await Promise.all([
        request('/api/studio/telemetry/status'),
        fid ? request(`/api/studio/telemetry/live?factory=${enc(fid)}`) : Promise.resolve(null),
        fid ? request(`/api/studio/telemetry/mapping?factory=${enc(fid)}`) : Promise.resolve(null),
      ]);
      setStatus(st);
      if (lv) setLive(lv);
      if (mp) setSaved(mp.mappings || []);
    } catch { /* status cards keep last values; wizard actions report errors */ }
  };

  useEffect(() => {
    if (!factoryId) return undefined;
    setPreview(null);
    setRows([]);
    setStep(0);
    setNotice('');
    loadStatus(factoryId);
    request(`/api/studio/factories/${enc(factoryId)}`)
      .then((doc) => {
        const { groups, flat } = factoryPointOptions(doc);
        setPointGroups(groups);
        setFlatPoints(flat);
      })
      .catch(() => { setPointGroups([]); setFlatPoints([]); });
    const t = setInterval(() => { if (!document.hidden) loadStatus(factoryId); }, 10000);
    return () => clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [factoryId]);

  const fillSample = () => {
    const byTile = {};
    for (const { tileId, point } of flatPoints.slice(0, 6)) {
      const mid = Number.isFinite(point.Min) && Number.isFinite(point.Max) && point.Max > point.Min
        ? Math.round(((point.Min + point.Max) / 2) * 100) / 100
        : 1;
      byTile[tileId] = { ...(byTile[tileId] || {}), [point.ID]: mid };
    }
    setPayload(JSON.stringify(
      Object.keys(byTile).length ? byTile : { FER01: { temperature: 36.5, pressure: 0.42 } },
      null, 2,
    ));
  };

  const parsePayload = () => {
    try {
      return JSON.parse(payload);
    } catch {
      throw Error('贴入的内容不是有效 JSON，请检查后重试');
    }
  };

  const doPreview = async () => {
    setBusy('preview');
    setError('');
    setNotice('');
    try {
      const packet = parsePayload();
      const d = await json('/api/studio/telemetry/mapping/preview', 'POST', {
        factoryId, payload: packet,
      });
      setPreview(d);
      setRows((d.fields || []).map((f) => ({
        field: f.field,
        value: f.value,
        numeric: f.numericValue,
        suggestion: f.suggestion || null,
        candidates: f.candidates || [],
        target: f.suggestion ? f.suggestion.tileId + '|' + f.suggestion.pointId : '',
        scale: 1,
        offset: 0,
      })));
      setStep(1);
    } catch (e) {
      setError(e.status === 403 ? '预览需要维护权限：' + e.message : e.message);
    } finally {
      setBusy('');
    }
  };

  const chosen = rows.filter((r) => r.target);
  const dupTargets = useMemo(() => {
    const seen = new Map();
    for (const r of chosen) seen.set(r.target, (seen.get(r.target) || 0) + 1);
    return new Set([...seen.entries()].filter(([, n]) => n > 1).map(([k]) => k));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rows]);

  const doSave = async () => {
    if (!chosen.length) { message.warning('还没有选定任何映射'); return; }
    if (dupTargets.size) { message.error('多个字段映射到同一点位，请先改选'); return; }
    setBusy('save');
    setError('');
    try {
      const d = await json('/api/studio/telemetry/mapping', 'PUT', {
        factoryId,
        mappings: chosen.map((r) => {
          const [tileId, pointId] = r.target.split('|');
          return { field: r.field, tileId, pointId, scale: r.scale || 1, offset: r.offset || 0 };
        }),
      });
      setStep(2);
      setNotice(
        `已保存 ${d.count} 条映射（整厂替换）。PLC/网关向 POST /api/studio/telemetry/ingest/${factoryId} 推送同格式 JSON 即可更新实时值。`
        + (d.warnings?.length ? ' 注意：' + d.warnings.join('；') : ''),
      );
      await loadStatus(factoryId);
    } catch (e) {
      setError(e.status === 403 ? '保存需要维护权限：' + e.message : '保存失败：' + e.message);
    } finally {
      setBusy('');
    }
  };

  const doIngest = async () => {
    setBusy('ingest');
    setError('');
    try {
      const packet = parsePayload();
      const d = await json(`/api/studio/telemetry/ingest/${enc(factoryId)}`, 'POST', packet);
      setNotice(
        `试推完成：更新 ${d.accepted} 个点位`
        + (d.unmatchedFields?.length ? `；未映射字段 ${d.unmatchedFields.join('、')}` : '')
        + (d.alarms?.length ? `；触发 ${d.alarms.length} 条报警` : ''),
      );
      await loadStatus(factoryId);
    } catch (e) {
      setError(e.status === 403 ? '试推需要写权限口令：' + e.message : '试推失败：' + e.message);
    } finally {
      setBusy('');
    }
  };

  const patchRow = (field, patch) =>
    setRows((rs) => rs.map((r) => (r.field === field ? { ...r, ...patch } : r)));

  const liveValues = live?.values || [];
  const staleCount = liveValues.filter((v) => v.stale).length;

  return (
    <>
      <Card
        title="数据映射向导（HTTP 推送）"
        extra={(
          <Select
            aria-label="选择工厂"
            value={factoryId || undefined}
            onChange={setFactoryId}
            style={{ minWidth: 200 }}
            placeholder="选择工厂"
            options={factories.map((f) => ({ value: f.ID, label: f.Name || f.ID }))}
          />
        )}
      >
        {warn && (
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 12 }}
            message="当前为演示/受限模式：可预览映射流程，请勿录入真实工厂数据；保存与试推以服务端权限为准。"
          />
        )}
        <Steps
          size="small"
          current={step}
          items={[{ title: '贴 PLC 数据' }, { title: '确认映射' }, { title: '保存并推送' }]}
          style={{ marginBottom: 14 }}
        />
        <Input.TextArea
          id="mappingPayload"
          rows={5}
          value={payload}
          onChange={(e) => setPayload(e.target.value)}
          placeholder={'把 PLC/网关的一包 JSON 贴到这里，例如：\n{"FER01":{"temperature":36.5,"pressure":0.42}}'}
        />
        <Space wrap style={{ margin: '10px 0' }}>
          <Button type="primary" loading={busy === 'preview'} disabled={!factoryId || !payload.trim()} onClick={doPreview}>
            预览映射
          </Button>
          <Button type="link" onClick={fillSample}>填入示例数据</Button>
          {saved.length > 0 && <Tag color="blue">已保存映射 {saved.length} 条</Tag>}
        </Space>
        {error && <Alert type="error" showIcon message={error} style={{ marginBottom: 12 }} />}
        {notice && <Alert type="success" showIcon message={notice} style={{ marginBottom: 12 }} />}
        {preview && (
          <>
            <Paragraph type="secondary">
              共 {preview.fieldCount} 个字段，数值字段 {preview.numericCount} 个，
              自动匹配 {preview.matchedCount} 个，未匹配 {preview.unmatchedCount} 个。
              匹配只是建议，保存前请逐行核对，可改选或清空为不映射。
            </Paragraph>
            {preview.conflicts?.length > 0 && (
              <Alert
                type="warning"
                showIcon
                style={{ marginBottom: 12 }}
                message={'多个字段指向同一点位：' + preview.conflicts.map((c) => c.fields.join('、')).join('；')}
              />
            )}
            <Table
              size="small"
              rowKey="field"
              dataSource={rows}
              pagination={rows.length > 20 ? { pageSize: 20, showSizeChanger: false } : false}
              scroll={{ x: 760 }}
              columns={[
                {
                  title: 'PLC 字段',
                  render: (_, r) => (
                    <div>
                      <Text code>{r.field}</Text>
                      <div><Text type="secondary">{JSON.stringify(r.value)}</Text></div>
                    </div>
                  ),
                },
                {
                  title: '映射到点位',
                  width: 280,
                  render: (_, r) => (r.numeric == null
                    ? <Tag>非数值，不映射</Tag>
                    : (
                      <Select
                        aria-label={'映射目标 ' + r.field}
                        showSearch
                        allowClear
                        optionFilterProp="label"
                        placeholder="不映射"
                        value={r.target || undefined}
                        status={dupTargets.has(r.target) ? 'error' : undefined}
                        style={{ width: '100%' }}
                        options={pointGroups}
                        onChange={(v) => patchRow(r.field, { target: v || '' })}
                      />
                    )),
                },
                {
                  title: '匹配说明',
                  width: 170,
                  render: (_, r) => (r.suggestion
                    ? <Text type="secondary">{(r.suggestion.reasons || []).join('、') || '自动匹配'}</Text>
                    : <Text type="secondary">未自动匹配</Text>),
                },
                {
                  title: '倍率',
                  width: 90,
                  render: (_, r) => (
                    <InputNumber
                      aria-label={'倍率 ' + r.field}
                      value={r.scale}
                      disabled={!r.target}
                      style={{ width: '100%' }}
                      onChange={(v) => patchRow(r.field, { scale: v ?? 1 })}
                    />
                  ),
                },
                {
                  title: '偏移',
                  width: 90,
                  render: (_, r) => (
                    <InputNumber
                      aria-label={'偏移 ' + r.field}
                      value={r.offset}
                      disabled={!r.target}
                      style={{ width: '100%' }}
                      onChange={(v) => patchRow(r.field, { offset: v ?? 0 })}
                    />
                  ),
                },
              ]}
            />
            <Space wrap style={{ marginTop: 12 }}>
              <Button type="primary" loading={busy === 'save'} disabled={!chosen.length} onClick={doSave}>
                保存映射（{chosen.length} 条，整厂替换）
              </Button>
              <Button loading={busy === 'ingest'} disabled={step < 2 && !saved.length} onClick={doIngest}>
                用这包数据试推一次
              </Button>
            </Space>
          </>
        )}
        {!preview && saved.length > 0 && (
          <Paragraph type="secondary">
            当前已保存：{saved.map((m) => `${m.field} → ${m.tileId}/${m.pointId}`).join('；')}
          </Paragraph>
        )}
      </Card>

      <Row gutter={12} style={{ marginTop: 12 }}>
        <Col xs={24} lg={14}>
          <Card
            title="接入状态（HTTP 推送实时值）"
            extra={<Button size="small" onClick={() => loadStatus(factoryId)}>刷新</Button>}
          >
            <Row gutter={12}>
              <Col xs={8}><Statistic title="已保存映射" value={saved.length} /></Col>
              <Col xs={8}><Statistic title="实时值点位" value={liveValues.length} /></Col>
              <Col xs={8}>
                <Statistic
                  title="当前报警"
                  value={status?.openAlarms ?? '—'}
                  valueStyle={status?.openAlarms ? { color: '#cf1322' } : undefined}
                />
              </Col>
            </Row>
            <Paragraph type="secondary" style={{ marginTop: 8 }}>
              历史采样每 {status?.sampleSec ?? '—'} 秒落盘，保留 {status?.retentionDays ?? '—'} 天；
              超过 {live?.staleSec ?? status?.staleSec ?? '—'} 秒未收到推送即标记陈旧。
              MQTT 状态：{status?.mqtt?.connected ? '已连接' : ({ stopped: '已停止', connecting: '正在连接', reconnecting: '正在重连', disabled_demo_or_render: '演示模式禁用' }[status?.mqtt?.state] || status?.mqtt?.state || '—')}。
            </Paragraph>
            {staleCount > 0 && (
              <Alert
                type="warning"
                showIcon
                style={{ marginBottom: 12 }}
                message={`有 ${staleCount} 个点位数据已冻结（陈旧）：显示的是最后收到值，数据年龄持续增长，不代表实时。恢复推送后自动更新。`}
              />
            )}
            {liveValues.length === 0
              ? <Empty description="尚未收到推送数据" image={Empty.PRESENTED_IMAGE_SIMPLE} />
              : (
                <Table
                  size="small"
                  rowKey={(v) => v.tileId + '|' + v.pointId}
                  dataSource={liveValues}
                  pagination={liveValues.length > 10 ? { pageSize: 10, showSizeChanger: false } : false}
                  columns={[
                    { title: '设备 / 点位', render: (_, v) => `${v.tileId} / ${v.pointId}` },
                    { title: '最后值', dataIndex: 'value', render: (v) => fmtNum(v) },
                    {
                      title: '状态',
                      render: (_, v) => (v.stale
                        ? <Tag color="orange">已冻结 · 陈旧</Tag>
                        : <Tag color="green">在线</Tag>),
                    },
                    { title: '数据年龄', render: (_, v) => fmtAge(v.ageSec) },
                    { title: '接收时间', render: (_, v) => fmtClock(v.at) },
                  ]}
                />
              )}
          </Card>
        </Col>
        <Col xs={24} lg={10}>
          <Card title="IoTDB">
            <Space wrap>
              <Tag color="orange">未联调</Tag>
              <Text>{iotdb?.configured ? '已配置地址，尚未验证连接' : '未配置连接'}</Text>
            </Space>
            <Paragraph type="secondary" style={{ marginTop: 8 }}>
              {(iotdb?.note || 'IoTDB 客户端尚未接入，无数据返回（不编数）') + '。'}
              当前趋势图使用本地采样落盘的历史数据；IoTDB 联调完成前不要把这里当作已接入。
            </Paragraph>
          </Card>
        </Col>
      </Row>
    </>
  );
}
