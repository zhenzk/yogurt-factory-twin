export function qualityTotals(rows){
 const sums={points:0,valid:0,alarms:0,objects:0};
 for(const row of rows||[]){
  sums.points+=row.PointCount||0;
  sums.valid+=row.ValidCount||0;
  sums.alarms+=row.AlarmCount||0;
  if(row.AlarmCount>0)sums.objects++
 }
 return sums
}
export function samplingStatus(rows,source){
 const {points,valid}=qualityTotals(rows);
 if(!points)return '未组态点位';
 const link=source==='mqtt-connected'?'采集已连接 · ':source==='mqtt-disconnected'?'采集已断开 · ':source==='mqtt-stopped'?'采集已停止 · ':'';
 if(valid===points)return link+'有效采样 '+valid+'/'+points;
 if(valid>0)return link+'部分有效 '+valid+'/'+points+' · 缺数待确认';
 if(rows.some(r=>r.State==='unconfirmed'))return '数据待确认';
 if(rows.some(r=>r.State==='offline'))return link+'离线 · 告警未知';
 if(rows.some(r=>r.State==='stale'))return link+'陈旧 · 告警未知';
 return link+'未接入 · 告警未知'
}
export const usableReading=(r,demo)=>Number.isFinite(r?.Value)&&(demo?['模拟','模拟HTTP'].includes(r.Quality):r.Quality==='online');
export const thresholdText=p=>p?.Limits?'低限 '+p.Limits.Low+' / 高限 '+p.Limits.High+(p.Unit?' '+p.Unit:''):'';
export const alertLabel=(valid,total,n)=>!valid?'未知':valid<total&&!n?'待确认':String(n);
