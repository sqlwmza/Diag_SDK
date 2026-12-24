<script setup lang="ts">
import {computed,provide,ref,watch} from 'vue'
import {uploadCount} from './ui'
import {type Parameter} from './domain'
import ValueTree from './ValueTree.vue'
const props=defineProps<{params:Parameter[];defaults?:Record<string,unknown>;required?:string[]}>()
const uploads=ref(0)
provide(uploadCount,uploads)
const raw=ref<Record<string,unknown>>({})
watch(()=>props.params,ps=>{
  raw.value=Object.fromEntries(ps.map(p=>[p.name,p.default??props.defaults?.[p.name]]))
},{immediate:true})
function values(){return Object.fromEntries(Object.entries(raw.value).filter(([,v])=>v!==undefined&&v!==''))}
const requiredField=(p:Parameter)=>p.required||props.required?.includes(p.name)
const missing=computed(()=>props.params.filter(p=>requiredField(p)&&(raw.value[p.name]==null||raw.value[p.name]==='')).map(p=>p.label||p.name))
const invalid=computed(()=>props.params.filter(p=>{
  const v=raw.value[p.name]
  if(v==null||v==='')return false
  if(p.type==='file')return !(v as {hash?:string}).hash
  if(!['integer','number'].includes(p.type))return false
  return typeof v!=='number'||!Number.isFinite(v)||p.type==='integer'&&!Number.isInteger(v)||
    p.min!=null&&v<p.min||p.max!=null&&v>p.max
}).map(p=>p.label||p.name))
const blocked=computed(()=>!!(uploads.value||missing.value.length||invalid.value.length))
defineExpose({values,blocked})
</script>
<template>
  <div v-for="p in params" :key="p.name" class="labeled">
    {{p.label||p.name}}{{requiredField(p)?' *':''}}
    <ValueTree v-model="raw[p.name]" :type="p.type" :label="p.label||p.name"/>
  </div>
  <small v-if="uploads" role="status">正在上传 {{uploads}} 个文件，请等待上传完成。</small>
  <small v-if="missing.length" role="status">还缺 {{missing.length}} 项 · {{missing.join('、')}}</small>
  <small v-if="invalid.length" class="bad" role="alert">请检查格式或范围 · {{invalid.join('、')}}</small>
</template>
