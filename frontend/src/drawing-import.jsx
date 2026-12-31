import React,{useMemo,useState} from 'react';
import {App,Modal,Button,Upload,Alert,Space,Tag,Checkbox,List,Typography,Spin} from 'antd';
import {request,json,editorURL} from './api.js';

const KIND_LABEL={structure:'结构图',architecture:'建筑图',process:'工艺/设备图',other:'图纸'};
const LAYER_COLOR={wall:'#1f4e79',axis:'#c0392b',column:'#7d3c98',beam:'#b9770e',equipment:'#1e8449',opening:'#2e86c1',dimension:'#95a5a6',text:'#555',other:'#bdc3c7'};

function SheetPreview({sheet,hidden}){
  const segs=(sheet.segments||[]).filter(s=>!hidden.has(s.kind));
  const w=Math.max(sheet.maxX-sheet.minX,1),h=Math.max(sheet.maxY-sheet.minY,1);
  const sx=x=>(x-sheet.minX)/w*760+20, sy=y=>420-(y-sheet.minY)/h*380;
  return <svg viewBox="0 0 800 440" style={{width:'100%',background:'#fbfcfd',border:'1px solid #e5e8eb',borderRadius:6}} role="img" aria-label="图纸平面预览">
    {segs.map((s,i)=><line key={i} x1={sx(s.x1)} y1={sy(s.y1)} x2={sx(s.x2)} y2={sy(s.y2)} stroke={LAYER_COLOR[s.kind]||'#bbb'} strokeWidth={s.kind==='wall'?1.4:.7}/>)}
    {(sheet.texts||[]).filter(t=>t.text.length<=16).slice(0,80).map((t,i)=><text key={'t'+i} x={sx(t.x)} y={sy(t.y)} fontSize="10" fill="#333">{t.text}</text>)}
  </svg>;
}

export default function DrawingImport({open,onClose}){
  const {message}=App.useApp();
  const [busy,setBusy]=useState(false),[result,setResult]=useState(null),[sel,setSel]=useState(0),[hidden,setHidden]=useState(new Set(['dimension'])),[error,setError]=useState('');
  const sheet=result?.sheets?.[sel];
  const kinds=useMemo(()=>[...new Set((sheet?.layers||[]).map(l=>l.kind))],[sheet]);
  async function parse(file){
    setBusy(true);setError('');setResult(null);
    try{
      const fd=new FormData();fd.append('file',file);
      const d=await request('/api/studio/drawing/parse',{method:'POST',body:fd,timeout:90000});
      setResult(d);setSel(0);
      message.success('解析完成：'+d.sheets.length+' 张图');
    }catch(e){setError(e.message)}finally{setBusy(false)}
    return false;
  }
  async function generate(){
    if(!sheet)return;
    setBusy(true);setError('');
    try{
      const {factory,note}=await json('/api/studio/drawing/generate','POST',{sheet,name:''});
      const created=await json('/api/studio/factories','POST',factory);
      message.success('骨架草稿已生成，进编辑器用右边 AI 对话调整');
      onClose();
      location.href=editorURL(created.ID||created.Factory?.ID||factory.ID);
    }catch(e){setError(e.message)}finally{setBusy(false)}
  }
  return <Modal title="上传图纸（DWG / DXF）" open={open} onCancel={onClose} width={920} footer={sheet?<Space><Button onClick={onClose}>取消</Button><Button type="primary" loading={busy} onClick={generate}>用这张图生成骨架草稿</Button></Space>:<Button onClick={onClose}>关闭</Button>}>
    <Alert type="info" showIcon message="图纸只在服务器临时解析，不保存原文件。生成的是骨架草稿，房间/设备对应请在编辑器里确认。" style={{marginBottom:12}}/>
    <Upload accept=".dwg,.dxf" beforeUpload={parse} showUploadList={false} maxCount={1}>
      <Button type="primary" loading={busy}>选择 DWG / DXF 图纸</Button>
    </Upload>
    {busy&&<Spin style={{marginLeft:12}}/>}
    {error&&<Alert type="error" showIcon message={error} style={{marginTop:12}}/>}
    {result&&<div style={{marginTop:16}}>
      <Typography.Text>{result.fileName} · {result.totalEntities} 个图元 · {result.layerCount} 个图层 · 切出 {result.sheets.length} 张图</Typography.Text>
      <List size="small" style={{margin:'10px 0',maxHeight:180,overflow:'auto'}} dataSource={result.sheets} renderItem={(s,i)=>
        <List.Item onClick={()=>setSel(i)} style={{cursor:'pointer',background:i===sel?'#eaf2fb':'transparent',padding:'6px 10px'}}>
          <Space wrap><b>{s.title}</b><Tag>{KIND_LABEL[s.kind]||s.kind}</Tag><span>{s.widthM} × {s.depthM} m</span><span>{s.entityCount} 图元</span><Typography.Text type="secondary">{s.note}</Typography.Text></Space>
        </List.Item>}/>
      {sheet&&<>
        <Space wrap style={{marginBottom:8}}>{kinds.map(k=><Checkbox key={k} checked={!hidden.has(k)} onChange={e=>{const n=new Set(hidden);e.target.checked?n.delete(k):n.add(k);setHidden(n)}}><span style={{color:LAYER_COLOR[k]}}>■</span> {k}</Checkbox>)}</Space>
        <SheetPreview sheet={sheet} hidden={hidden}/>
        <Typography.Paragraph type="secondary" style={{marginTop:8}}>
          图层：{sheet.layers.slice(0,12).map(l=>l.name+'('+l.count+')').join('、')}
          {sheet.texts.length>0&&<><br/>文字标注：{sheet.texts.slice(0,20).map(t=>t.text).join('、')}</>}
        </Typography.Paragraph>
      </>}
    </div>}
  </Modal>;
}
