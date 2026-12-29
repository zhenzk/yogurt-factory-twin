import React,{useEffect,useRef,useState,useContext,createContext} from 'react';
import {App,ConfigProvider,Modal,Alert,Button,Layout,Space,Tag,Input,Form,Typography,Spin} from 'antd';
import zhCN from 'antd/locale/zh_CN';
import {request,token,setToken} from './api.js';
import './workbench.css';
const ConfirmContext=createContext(null);
function ConfirmProvider({children}){
 const [dialog,setDialog]=useState(null),active=useRef(null);
 const finish=(result)=>{let a=active.current;if(!a)return;active.current=null;setDialog(null);a.resolve(result===true);};
 const confirm=(options={})=>{if(active.current)return Promise.resolve(false);return new Promise(resolve=>{const opts=typeof options==='string'?{message:options}:options;active.current={resolve};setDialog(opts)})};
 useEffect(()=>()=>{if(active.current){active.current.resolve(false);active.current=null}},[]);
 return <ConfirmContext.Provider value={confirm}>{children}<Modal title={dialog?.title||'请确认操作'} open={!!dialog} onCancel={()=>finish(false)} onOk={()=>finish(true)} okText={dialog?.confirmLabel||'确认'} cancelText="取消" focusTriggerAfterClose={true} maskClosable={false} okButtonProps={{danger:!!dialog?.danger}}><Typography.Paragraph style={{whiteSpace:'pre-wrap'}}>{dialog?.message}</Typography.Paragraph></Modal></ConfirmContext.Provider>
}
export function StudioProvider({children}){return <ConfigProvider locale={zhCN} theme={{token:{colorPrimary:'#1677ff',colorBgLayout:'#eef2f6',borderRadius:6,fontFamily:'"Microsoft YaHei","Noto Sans CJK SC",sans-serif',fontSize:14},components:{Layout:{headerBg:'#10283f'},Menu:{darkItemBg:'#10283f',darkSubMenuItemBg:'#172f46'}}}}><App><ConfirmProvider>{children}</ConfirmProvider></App></ConfigProvider>}
export function useConfirm(){return useContext(ConfirmContext)||(()=>Promise.resolve(false))}
export function PanelHeading({title,description,actions,children}){return <div className="studio-heading"><div><Typography.Title level={3} style={{margin:0}}>{title}</Typography.Title>{description&&<Typography.Text type="secondary">{description}</Typography.Text>}</div><Space wrap>{actions}{children}</Space></div>}
export function ErrorNotice({error,onRetry}){return error?<Alert showIcon type="error" message={error.message||String(error)} action={onRetry&&<Button size="small" onClick={onRetry}>重试</Button>}/>:null}
export function PageFrame({children,title,actions,description}){return <main className="studio-page">{title&&<PanelHeading {...{title,actions,description}}/>}{children}</main>}
export function useHealth(){const [health,setHealth]=useState(null);useEffect(()=>{let alive=true,ctl,epoch=0;const read=async()=>{if(document.hidden)return;let e=++epoch;ctl?.abort();ctl=new AbortController();try{let h=await request('/api/health',{signal:ctl.signal});if(alive&&e===epoch)setHealth(h)}catch{if(alive&&e===epoch)setHealth({ok:false})}};read();let i=setInterval(read,30000);document.addEventListener('visibilitychange',read);return()=>{alive=false;ctl?.abort();clearInterval(i);document.removeEventListener('visibilitychange',read)}},[]);return health}
export function AccessDialog({open,onClose,onChanged}){const [form]=Form.useForm();useEffect(()=>{if(open)form.setFieldsValue({access:token()});else form.resetFields()},[open]);return <Modal title="访问口令" open={open} onCancel={onClose} onOk={()=>form.submit()} cancelText="取消" okText="应用" maskClosable={false}><Form form={form} onFinish={({access})=>{setToken((access||'').trim());onClose?.();onChanged?.()}} layout="vertical"><Form.Item name="access" label="维护或业务查看口令"><Input.Password autoComplete="new-password"/></Form.Item><Typography.Text type="secondary">口令仅保存在当前浏览器会话。清空可退出口令访问。</Typography.Text></Form></Modal>}
export const HealthTag=({health})=><Tag color={health?.ok?'green':health===null?'default':'red'}>{health?.ok?'服务在线':health===null?'连接中':'服务待确认'}</Tag>;
