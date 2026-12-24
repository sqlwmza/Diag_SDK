<script setup lang="ts">
import {computed,ref} from 'vue'
import {DsButton,DsInput} from '@mbse/studio-vue'
import {emptyValue,dataType} from './ui'
import type {Parameter} from './domain'
import ValueTree from './ValueTree.vue'
type Arg={source?:string;name?:string;path?:string;file?:boolean;lit?:unknown;items?:Arg[];fields?:Record<string,Arg>}
const props=defineProps<{arg?:Arg;label:string;type:string;inputs:Parameter[];params:Parameter[];previous?:boolean;shown?:boolean;paths?:string[]}>()
const emit=defineEmits<{set:[Arg|undefined]}>()
const src=computed(()=>props.arg?.source||(props.arg?.items?'items':props.arg?.fields?'fields':props.arg&&'lit' in props.arg?'lit':''))
const choices=computed(()=>src.value==='input'?props.inputs:props.params)
const key=ref('')
function select(s:string){
  if(s==='lit')emit('set',{lit:emptyValue(dataType(props.type))})
  else if(s==='items')emit('set',{items:[]})
  else if(s==='fields')emit('set',{fields:{}})
  else if(s==='input'||s==='parameter')emit('set',{source:s,name:(s==='input'?props.inputs:props.params)[0]?.name})
  else emit('set',s?{source:s}:undefined)
}
function nested(k:string,v?:Arg){
  if(src.value==='items'){
    const items=[...props.arg!.items!]
    if(v)items[Number(k)]=v
    else items.splice(Number(k),1)
    emit('set',{items})
  }else{
    const fields={...props.arg?.fields}
    if(v)fields[k]=v
    else delete fields[k]
    emit('set',{fields})
  }
}
const children=computed<[string,Arg][]>(()=>Object.entries(props.arg?.items||props.arg?.fields||{}))
const known=computed(()=>{
  const paths=new Set<string>()
  function find(v:unknown,prefix=''){
    if(v&&typeof v==='object')for(const [k,x] of Object.entries(v)){
      paths.add(prefix+k);find(x,prefix+k+'.')
    }
  }
  if(['input','parameter'].includes(src.value))find(choices.value.find(x=>x.name===props.arg?.name)?.default)
  else for(const k of props.paths||[])paths.add(k)
  return [...paths]
})
</script>
<template>
  <div class="arg-editor">
    <select :aria-label="label+' 来源'" :value="src" @change="select(($event.target as HTMLSelectElement).value)">
      <option value="">未绑定</option><option value="lit">常量</option>
      <option value="input" :disabled="!inputs.length">启动参数</option>
      <option value="parameter" :disabled="!params.length">现场参数</option>
      <option value="previous" :disabled="!previous">本节点上一步</option>
      <option value="presentation" :disabled="!shown">展示结果</option>
      <option value="items">组装数组</option><option value="fields">组装对象</option>
    </select>
    <ValueTree v-if="src==='lit'" :model-value="arg?.lit" :type="type==='unknown'?undefined:type" :label="label+' 常量'" @update:model-value="emit('set',{lit:$event??null})"/>
    <div v-else-if="src==='items'||src==='fields'" class="nested full">
      <div v-for="[k,child] in children" :key="k">
        <div class="line"><span class="grow">{{k}}</span><DsButton size="sm" @click="nested(String(k))">移除</DsButton></div>
        <Argument :arg="child" :label="String(k)" type="unknown" :inputs="inputs" :params="params" :previous="previous" :shown="shown" :paths="paths" @set="nested(String(k),$event)"/>
      </div>
      <div class="line"><DsInput v-if="src==='fields'" v-model="key" placeholder="字段名"/><DsButton size="sm" :disabled="src==='fields'&&(!key.trim()||key.trim() in (arg?.fields||{}))" @click="nested(src==='fields'?key.trim():String(arg?.items?.length),{lit:''});key=''">新增成员</DsButton></div>
    </div>
    <template v-else-if="src">
      <select v-if="src==='input'||src==='parameter'" :value="arg?.name" :aria-label="label+' 参数'" @change="emit('set',{source:src,name:($event.target as HTMLSelectElement).value})">
        <option v-if="!choices.some(p=>p.name===arg?.name)" :value="arg?.name">已失效 · {{arg?.name}}</option>
        <option v-for="p in choices" :key="p.name" :value="p.name">{{p.label||p.name}} · {{p.name}}</option>
      </select>
      <label v-if="(src==='input'||src==='parameter')&&choices.some(p=>p.name===arg?.name&&p.type==='file')" class="line full">
        <input type="checkbox" :checked="arg?.file===false" @change="emit('set',{...arg,file:arg?.file===false?undefined:false})"/>
        传文件引用（默认传本地路径）
      </label>
      <div class="line path-box" :class="{full:src==='input'||src==='parameter'}">
        <DsInput :aria-label="label+' 字段路径'" :model-value="arg?.path" placeholder="字段路径 · 留空取整体" @update:model-value="emit('set',{...arg,path:$event})"/>
        <select v-if="known.length" aria-label="下钻字段" value="" @change="emit('set',{...arg,path:($event.target as HTMLSelectElement).value})"><option value="">下钻</option><option v-for="k in known" :key="k">{{k}}</option></select>
      </div>
    </template>
  </div>
</template>
