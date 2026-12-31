import React,{useEffect,useRef,useState} from 'react';
import {Button,Input,Space,Tag,Typography} from 'antd';
import './ai-chat.css';

// Right-side AI conversation. User speaks, left side changes immediately.
// No preview/confirm step. Preset knowledge is server-side, never shown here.
export default function AIChat({contextLabel,examples=[],onSend,onUndo,canUndo,initialPrompt,autoSendKey}){
  const [messages,setMessages]=useState([{role:'assistant',text:'直接跟我说要怎么改，左边马上变。比如：'+(examples[0]||'生成一个酸奶厂')}]);
  const [text,setText]=useState(''),[busy,setBusy]=useState(false);
  const boxRef=useRef(null),sentKey=useRef('');
  useEffect(()=>{boxRef.current?.scrollTo({top:boxRef.current.scrollHeight,behavior:'smooth'})},[messages,busy]);
  async function send(value){
    const prompt=(value??text).trim();
    if(!prompt||busy)return;
    setText('');setBusy(true);
    setMessages(m=>[...m,{role:'user',text:prompt}]);
    try{
      const reply=await onSend(prompt);
      setMessages(m=>[...m,{role:'assistant',text:reply||'改好了。'}]);
    }catch(e){
      setMessages(m=>[...m,{role:'assistant',text:'没改成：'+(e?.message||e)}]);
    }finally{setBusy(false)}
  }
  useEffect(()=>{
    if(initialPrompt&&autoSendKey&&sentKey.current!==autoSendKey){
      sentKey.current=autoSendKey;send(initialPrompt);
    }
  },[initialPrompt,autoSendKey]);
  return <aside className="ai-chat" aria-label="AI设计对话">
    <div className="ai-chat-head"><b>AI设计</b><Tag color="blue">{contextLabel}</Tag>
      <span style={{flex:1}}/>
      {onUndo&&<Button size="small" disabled={!canUndo||busy} onClick={onUndo}>撤销</Button>}
    </div>
    <div className="ai-chat-msgs" ref={boxRef}>
      {messages.map((m,i)=><div key={i} className={'ai-msg '+m.role}><p>{m.text}</p></div>)}
      {busy&&<div className="ai-msg assistant"><p>正在改左边…</p></div>}
    </div>
    {!!examples.length&&<Space wrap className="ai-chat-examples">
      {examples.map(x=><Button key={x} size="small" disabled={busy} onClick={()=>send(x)}>{x}</Button>)}
    </Space>}
    <div className="ai-chat-input">
      <Input.TextArea id="aiChatInput" value={text} rows={2} maxLength={1200}
        placeholder="说一句，左边直接改…如：加2台发酵罐并绑点位，再把冷库报警上限改6"
        onChange={e=>setText(e.target.value)}
        onKeyDown={e=>{if(e.key==='Enter'&&!e.shiftKey){e.preventDefault();send()}}}/>
      <Button type="primary" id="aiChatSend" loading={busy} disabled={!text.trim()} onClick={()=>send()}>发送</Button>
    </div>
    <Typography.Text type="secondary" className="ai-chat-note">改动自动保存到未发布布局，发布仍由你点「发布到大屏」。一句话可以多件事：批量加设备并编号、绑点位、复制车间/产线、改报警上下限。没填 AI Key 时用本地规则改，填了走 AI。</Typography.Text>
  </aside>;
}
