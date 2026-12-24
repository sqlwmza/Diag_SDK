import {shallowRef,type InjectionKey,type Ref} from 'vue'
import type {FlowEdgeRouting} from '@mbse/flow-canvas-vue'

// 设计和回放共用显示偏好，不随流程保存或发布。
const routingKey='diag.edgeRouting'
export const edgeRouting=shallowRef<FlowEdgeRouting>('orthogonal')
try {if(localStorage.getItem(routingKey)==='bezier')edgeRouting.value='bezier'} catch { /* 使用默认折线 */ }
export function setEdgeRouting(mode:FlowEdgeRouting){
  edgeRouting.value=mode
  try {localStorage.setItem(routingKey,mode)} catch { /* 禁用存储时仍可在当前页面切换 */ }
}

export const uploadCount:InjectionKey<Ref<number>>=Symbol('uploadCount')
type Request={title:string;message?:string;label?:string;value?:string;choices?:{value:string;text:string}[];ok?:string;danger?:boolean}
export const dialog=shallowRef<Request & {done:(s:string|null)=>void}>()
export function ask(data:Request){
  dialog.value?.done(null)
  return new Promise<string|null>(resolve=>{
    dialog.value={...data,done:s=>{dialog.value=undefined;resolve(s)}}
  })
}
export const types:Record<string,string>={text:'文本',number:'数值',boolean:'布尔',datetime:'日期时间',file:'文件',array:'数组',object:'对象',json:'复合值'}
export const kinds:Record<string,string>={function:'模块函数',constructor:'构造器',instance_method:'实例方法',class_method:'类方法',static_method:'静态方法'}
export type Param={name:string;type:string;required:boolean;hasDefault?:boolean;keywordSupported?:boolean;label?:string}
export type Entry={name:string;module:string;kind:string;parameters?:Param[];defaults?:Record<string,unknown>;docstring?:string;signatureFingerprint?:string;keywordSupported?:boolean}
export type Port={key:string;label:string;schema:{type:string;required?:boolean};value?:unknown}
export const slots={constructs:'构造',fetch:'拉取',process:'处理',present:'展示',decide:'判定'} as const
export const views={metrics:'指标',table:'表格',line:'曲线',text:'文本',image:'图片'} as const
export type RoleName=keyof typeof slots
export type Public={slotRole:RoleName;defaultView?:keyof typeof views;name:string;id:string;version:string;inputs:Port[];outputs:Port[];kind:string;objectOutput?:string;objectBinding?:string}
export type Directory={id:string;name:string;direct:Entry[];managed:Public[]}
export function dataType(t:string){
  return ({int:'number',integer:'number',float:'number',str:'text',string:'text',bool:'boolean',judgment:'boolean',dict:'object',list:'array',collection:'array','data-group':'object'} as Record<string,string>)[t]||t
}
export const emptyValue=(t:string):unknown=>({number:0,boolean:false,array:[],object:{},json:{}} as Record<string,unknown>)[t]??''
export const valueKind=(v:unknown)=>Array.isArray(v)?'array':v===null?'null':typeof v==='object'?'object':typeof v==='boolean'?'boolean':typeof v==='number'?'number':'text'
