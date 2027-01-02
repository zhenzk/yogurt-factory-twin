// Design standard rules — single source for medium/port/process validation.
// Mirrors docs/DESIGN_STANDARD.md; keep both in sync when changing values.
// Cold storage is 2-6 °C (chilled, never freezer temperatures).

export const COLD_STORE_RANGE = { low: 2, high: 6, unit: '℃' };

// Medium catalogue: label, line colour (2D canvas + legend), legacy Kind.
export const MEDIA = {
  material: { label: '物料', color: '#e8b13c', kind: 'pipe' },
  steam: { label: '蒸汽', color: '#e05252', kind: 'utility' },
  'chilled-water': { label: '冷水', color: '#3d9bd6', kind: 'utility' },
  'compressed-air': { label: '压缩空气', color: '#9b7ede', kind: 'utility' },
  cip: { label: 'CIP清洗', color: '#3fbf8f', kind: 'pipe' },
  logistics: { label: '物流', color: '#8a9ba5', kind: 'agv' },
};
export const MEDIUM_KEYS = Object.keys(MEDIA);
export const mediumLabel = (m) => MEDIA[m]?.label || '未标注介质';
export const mediumColor = (m, kind) =>
  MEDIA[m]?.color || (kind === 'agv' || kind === 'conveyor' ? MEDIA.logistics.color : '#ebc872');

// ISA-101 style status colours for the runtime screen: grey normal state,
// colour reserved for abnormal. Backend/antd pages keep their own tokens.
export const STATUS_COLORS = {
  normal: '#8a9ba5',
  alarm: '#d9363e',
  warning: '#e8a13c',
  offline: '#5b6b76',
  stale: '#c9a227',
  unconfigured: '#46545e',
};

// Port table by builtin model stem. `in`/`out` list the media a device can
// receive / supply. Unknown models return null = no port knowledge, the
// editor must not block connections it cannot judge.
const PORTS = {
  silo: { in: ['material', 'cip'], out: ['material'] },
  pasteurizer: { in: ['material', 'steam', 'chilled-water', 'cip'], out: ['material', 'cip'] },
  homogenizer: { in: ['material', 'cip'], out: ['material', 'cip'] },
  fermenter: { in: ['material', 'chilled-water', 'cip'], out: ['material', 'cip'] },
  filler: { in: ['material', 'compressed-air', 'cip'], out: ['logistics'] },
  conveyor: { in: ['logistics'], out: ['logistics'] },
  palletizer: { in: ['logistics', 'compressed-air'], out: ['logistics'] },
  agv: { in: ['logistics'], out: ['logistics'] },
  coldstore: { in: ['chilled-water', 'logistics'], out: ['logistics'] },
  palletrack: { in: ['logistics'], out: ['logistics'] },
  boiler: { in: [], out: ['steam'] },
  chiller: { in: [], out: ['chilled-water'] },
  aircompressor: { in: [], out: ['compressed-air'] },
  cip: { in: ['steam', 'chilled-water', 'cip'], out: ['cip'] },
  'cip-realistic': { in: ['steam', 'chilled-water', 'cip'], out: ['cip'] },
  cipdualskid: { in: ['steam', 'chilled-water', 'cip'], out: ['cip'] },
  sanitaryskid: { in: ['material', 'cip', 'compressed-air'], out: ['material', 'cip'] },
  platecoolerskid: { in: ['material', 'chilled-water', 'steam'], out: ['material', 'chilled-water'] },
  truck: { in: ['logistics'], out: ['logistics'] },
  car: { in: [], out: [] },
};

export function modelStem(tile) {
  const m = String(tile?.Model || '');
  return m.startsWith('builtin:') ? m.slice(8) : '';
}
export function portsOf(tile) {
  return PORTS[modelStem(tile)] || null;
}

// Validate one directed connection for a medium. Returns {ok} or
// {ok:false, reason} with a user-facing Chinese explanation. Tiles without
// port knowledge (custom models, areas) are allowed — never block blindly.
export function checkMedium(fromTile, toTile, medium) {
  if (!MEDIA[medium]) return { ok: true };
  const fp = portsOf(fromTile), tp = portsOf(toTile);
  if (fp && !fp.out.includes(medium)) {
    return {
      ok: false,
      reason: `「${fromTile.Name}」没有${MEDIA[medium].label}出口（可输出：${fp.out.map(mediumLabel).join('、') || '无'}），已拦截`,
    };
  }
  if (tp && !tp.in.includes(medium)) {
    return {
      ok: false,
      reason: `「${toTile.Name}」没有${MEDIA[medium].label}入口（可接收：${tp.in.map(mediumLabel).join('、') || '无'}），已拦截`,
    };
  }
  return { ok: true };
}
// Is `tile` a legal target for medium coming from `fromTile`? (highlighting)
export function legalTarget(fromTile, tile, medium) {
  if (!tile || tile.ID === fromTile?.ID) return false;
  return checkMedium(fromTile, tile, medium).ok;
}

// --- process order QC (warn only, never block saving) ----------------------
// Dairy line stages. Pasteurizer/homogenizer share a stage: both orders
// exist in real lines, so neither direction warns.
const STAGES = {
  silo: [10, '原料储存'],
  pasteurizer: [20, '杀菌'],
  homogenizer: [20, '均质'],
  fermenter: [30, '发酵'],
  filler: [40, '灌装'],
  conveyor: [50, '输送'],
  palletizer: [60, '码垛'],
  agv: [65, '搬运'],
  coldstore: [70, '冷藏'],
  palletrack: [70, '仓储'],
};
export function stageOf(tile) {
  const s = STAGES[modelStem(tile)];
  return s ? { order: s[0], label: s[1] } : null;
}

// Warnings for a connection set within one scope (workshop devices or
// factory areas). Only material/logistics flow is order-checked; utility
// and CIP lines legitimately run any direction.
export function processWarnings(tiles, connections) {
  const byId = new Map((tiles || []).map((t) => [t.ID, t]));
  const warnings = [];
  const flow = (connections || []).filter((l) => {
    const m = l.Medium || (l.Kind === 'agv' || l.Kind === 'conveyor' ? 'logistics' : l.Kind === 'pipe' ? 'material' : '');
    return m === 'material' || m === 'logistics';
  });
  for (const l of flow) {
    const a = byId.get(l.From), b = byId.get(l.To);
    const sa = a && stageOf(a), sb = b && stageOf(b);
    if (sa && sb && sb.order < sa.order) {
      warnings.push({
        key: `order:${l.From}>${l.To}`,
        text: `工序顺序提醒：「${a.Name}」（${sa.label}）→「${b.Name}」（${sb.label}）逆序，${sb.label}应在${sa.label}之前。仅提醒，不拦保存。`,
      });
    }
  }
  // Filler must have pasteurizing or fermenting upstream on the material path.
  const upstream = new Map();
  for (const l of flow) {
    if (!upstream.has(l.To)) upstream.set(l.To, []);
    upstream.get(l.To).push(l.From);
  }
  const reaches = (start, stems) => {
    const seen = new Set(), queue = [...(upstream.get(start) || [])];
    while (queue.length) {
      const id = queue.pop();
      if (seen.has(id)) continue;
      seen.add(id);
      if (stems.includes(modelStem(byId.get(id)))) return true;
      queue.push(...(upstream.get(id) || []));
    }
    return false;
  };
  for (const t of tiles || []) {
    if (modelStem(t) !== 'filler') continue;
    if (!(upstream.get(t.ID) || []).length) continue; // unconnected: not a QC call
    if (!reaches(t.ID, ['pasteurizer', 'fermenter'])) {
      warnings.push({
        key: `filler-upstream:${t.ID}`,
        text: `工序质检提醒：「${t.Name}」（灌装）上游未连到杀菌或发酵设备，灌装前须先杀菌/发酵。仅提醒，不拦保存。`,
      });
    }
  }
  return warnings;
}
