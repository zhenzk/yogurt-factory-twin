// The provider only sees enumerated component types and slots. Names, text,
// widget IDs, other references and settings remain in the local designer.
export const anonymousStructure=layout=>layout.Widgets.map(({Zone,Type})=>({Zone,Type}));
export function mergeDashboardZone(layout,proposal,zone){
 if(!zone)return proposal;
 if(!proposal?.Widgets?.length||proposal.Widgets.some(w=>w.Zone!==zone))throw Error('候选超出选定区域');
 const locked=layout.Widgets.filter(w=>w.Zone!==zone),used=new Set(locked.map(w=>w.ID));
 const old=layout.Widgets.filter(w=>w.Zone===zone);
 const next=proposal.Widgets.map((w,i)=>{
  // Keep local slot identities when editing. A new provider-local ID cannot
  // replace a locked panel, even if both were originally named w1.
  let ID=old[i]?.ID||w.ID;
  if(used.has(ID)){let n=1;while(used.has(zone+'_'+n))n++;ID=zone+'_'+n}
  used.add(ID);
  return {...w,ID}
 });
 const widgets=[];
 let cursor=0;
 for(const current of layout.Widgets){
  if(current.Zone!==zone)widgets.push(current);
  else if(cursor<next.length)widgets.push(next[cursor++])
 }
 return {...layout,Widgets:[...widgets,...next.slice(cursor)]}
}
export function dashboardChanges(layout,proposal,describe=r=>r.TileID+' / '+r.PointID){
 const types={point:'单点',points:'点位列表',alarms:'告警',summary:'概况',distribution:'状态分布',compare:'对比',text:'文字'};
 const refs=w=>(w?.Refs||[]).map(r=>[r.TileID,r.PointID]);
 const contents=w=>w&&[w.Title,w.Type,w.Text||'',!!w.AIText,refs(w)];
 const bindings=w=>(w?.Refs||[]).map(describe).join('、')||'无';
 const diff=[];
 for(const [field,label] of [['Title','标题'],['Theme','主题'],['LeftWidth','左栏宽度'],['RightWidth','右栏宽度']])
  if(layout[field]!==proposal[field])diff.push(label+' · '+layout[field]+' → '+proposal[field]);
 for(const [zone,label] of [['left','左侧'],['right','右侧'],['top','顶部'],['bottom','底部']]){
  const inZone=base=>base.Widgets.filter(w=>w.Zone===zone);
  const before=inZone(layout),after=inZone(proposal);
  for(let i=0;i<Math.max(before.length,after.length);i++){
   const old=before[i],next=after[i];
   if(JSON.stringify(contents(old))===JSON.stringify(contents(next)))continue;
   const title=w=>w?.Title||'无';
   const kind=!old?'新增':!next?'移除':'修改';
   const details=[];
   if(old&&next&&old.Type!==next.Type)details.push('类型 '+types[old.Type]+' → '+types[next.Type]);
   if(JSON.stringify(refs(old))!==JSON.stringify(refs(next)))details.push('绑定 '+bindings(old)+' → '+bindings(next));
   if((old?.Text||'')!==(next?.Text||''))details.push('内容 '+(old?.Text||'无')+' → '+(next?.Text||'无'));
   if(!!old?.AIText!==!!next?.AIText)details.push(next?.AIText?'标记为 AI 静态说明':'移除 AI 静态说明标记');
   diff.push([label+' '+(i+1)+' · '+kind+' · '+title(old)+' → '+title(next),...details].join(' · '))
  }
 }
 return diff
}
