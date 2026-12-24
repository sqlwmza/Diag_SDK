import type { StudioStoreOptions, StudioField, StudioDraft, StudioDefinition } from '@mbse/studio-vue'
import type { FlowNode, FlowPort } from '@mbse/flow-canvas-vue'

export type Process = StudioDraft['processes'][number]
export type Issue = {code:string; message:string; processId:string; nodeId?:string}
export type NodeType = {key:string; name:string; fields:StudioField[]; ports:FlowPort[]; multiple:boolean}
export type Catalog = {
  profile:{types:NodeType[];policy:StudioStoreOptions['policy']}
  sources:{name:string;module:string;exports:string[];found:string[];healthy:boolean}[]
}
export type Row = {owner?:string;id:string;name:string;folder:string;stamp:string;working:boolean;shared?:boolean;updated:string;published?:string;trashed:boolean;trashedAt?:string;size:number;count:number}
export type Release = {ID:string;Number:number;Process:Process;Created:string;Note:string;Digest:string;Probe:{required?:string[];defaults?:Record<string,unknown>}}
export type Flow = {Mine?:boolean;Owner?:string;ID:string;Head:Process;Shared?:Process;Working:Process|null;Stamp:string;Folder:string;Releases:Release[];Trashed:boolean}
export type Parameter = {name:string;label:string;type:string;default?:unknown;required?:boolean;min?:number;max?:number}
export type Binding = {managed?:{id:string;version:string};useCache?:boolean;project?:string;module?:string;interface?:string;arguments?:Record<string,unknown>;object?:string;view?:string;human?:boolean}
export type Config = {parked?:Record<string,string>;detail?:string;inputs?:Parameter[];runtimeInputs?:Parameter[];slots?:{constructs?:Binding[];fetch?:Binding;process?:Binding;present?:Binding;decide?:Binding};attachments?:{hash:string;name:string}[]}
export type Visit = {
  Ended?:string
  ID:string;Node:string;Parent:string;Title:string;Kind:string;Mode:string;Status:string;Task:string;Reason:string;Route:string;Started:string;Generation:number;Current:boolean
  Result?:{view?:{type:string;value:unknown};calls?:{slot:string;interface:string;cached?:boolean;project?:string;durationMs?:number;arguments?:Record<string,string>}[];result?:unknown;reason?:string;parameters?:Record<string,unknown>}
}
export type RunSummary = {ID:string;Flow:string;Name:string;Status:string;Release:string;Digest:string;Mode:string;Started:string;Ended?:string;Initiator?:string;ReleaseNumber?:number;VisitCount?:number|null}
export type Trace = RunSummary & {Updated?:string;Note:string;Generation:number;Limit:number;Peak:number;Inputs:Record<string,unknown>;Visits:Visit[];Actions?:{At:string;Visit:string;Mode:string;Action:string;Choice:string}[]}
export const modes:Record<string,string> = {manual:'手动诊断',serial:'自动串行',parallel:'自动并行'}
export const stages:Record<string,string> = {
  done:'已完成',waiting:'待处理',running:'运行中',success:'已解决',terminated:'已终止',failed:'失败',escalated:'已上升',
  choice:'选择方向',decision:'人工判断',action:'待确认',failure:'执行异常',parameters:'现场参数',after_success:'已解决 · 尚有候选分支',rollback:'回退',cancelled:'已取消'
}
export const caption = (s:string) => stages[s] || s
export const clone = <T>(x:T):T => JSON.parse(JSON.stringify(x))
export const config = (n?:FlowNode):Config => (n?.meta?.diag as Config) || {}
export const rootOf = (p:Process) => config(p.graph.nodes.find(n => n.kind === 'start'))
export const decl = (t:NodeType):StudioDefinition => {
  const id = 'diag.'+t.key
  return {id,name:t.name,category:'诊断',version:'1',operation:t.key,fields:t.fields,
    node:{id,kind:t.key,title:t.name,ports:t.ports,position:{x:0,y:0},meta:{category:'诊断',operation:t.key,definitionId:id,version:'1'}}}
}
// 编辑身份由宿主解析，管理和审核凭据仍按标签页隔离。
export type Role='admin'|'review'
export const token=(role:Role)=>sessionStorage.getItem('diag.'+role)||''
export async function api<T>(path:string,body?:unknown,role?:Role,method=body===undefined?'GET':'POST'):Promise<T>{
  const headers:Record<string,string>={}
  if(role&&token(role))headers.Authorization='Bearer '+token(role)
  if(body!==undefined && !(body instanceof Blob))headers['Content-Type']='application/json'
  const response=await fetch('/api/'+path,{method,headers,body:body instanceof Blob?body:JSON.stringify(body)})
  const data = await response.json().catch(()=>({error:'服务返回错误 '+response.status}))
  if(!response.ok) throw Error(data.error || '请求失败')
  return data
}
export function download(name:string,data:unknown){
  const url = URL.createObjectURL(new Blob([JSON.stringify(data,null,2)],{type:'application/json'}))
  const a=document.createElement('a')
  a.href=url
  a.download=name+'.json'
  a.click()
  setTimeout(()=>URL.revokeObjectURL(url),2000)
}
export const fail = (e:unknown) => e instanceof Error ? e.message : String(e)
export const assetURL=(file:{hash:string;name:string})=>'/api/files/'+encodeURIComponent(file.hash)+'?name='+encodeURIComponent(file.name)
export const previewable=(name:string)=>/\.(png|jpe?g|gif|webp|pdf|txt|csv)$/i.test(name)
export async function savePackage(kind:'flow'|'code',id:string){
  const response=await fetch('/api/packages/'+kind+'/'+id)
  if(!response.ok)throw Error((await response.json()).error)
  const url=URL.createObjectURL(await response.blob())
  const a=document.createElement('a')
  a.href=url
  a.download='diag-'+kind+'-'+id+'.zip'
  a.click()
  setTimeout(()=>URL.revokeObjectURL(url),3000)
}
