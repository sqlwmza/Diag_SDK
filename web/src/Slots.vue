<script setup lang="ts">
import {computed,ref} from 'vue'
import {DsButton,DsInput} from '@mbse/studio-vue'
import type {Config,Binding,Parameter} from './domain'
import {types,emptyValue,type Directory} from './ui'
import ValueTree from './ValueTree.vue'
import SlotCard from './SlotCard.vue'
const props=defineProps<{focusSlot?:string;kind:string;cfg:Config;root:Config;directory:Directory[]}>()
const emit=defineEmits<{change:[Config]}>()
const start=computed(()=>props.kind==='start')
const field=computed(()=>start.value?'inputs':'runtimeInputs')
const rows=computed(()=>props.cfg[field.value]||[])
const slots=computed(()=>props.cfg.slots||{})
const constructors=computed(()=>props.root.slots?.constructs||[])
const expanded=ref(false)
const roles={fetch:'拉取',process:'处理',present:'展示',decide:'判定'} as const
type Role=keyof typeof roles
const order=computed<Role[]>(()=>start.value?['fetch','process']:['fetch','process','present','decide'])
function setRows(v:Parameter[]){emit('change',{...props.cfg,[field.value]:v})}
function patch(i:number,v:Partial<Parameter>){setRows(rows.value.map((r,j)=>i===j?{...r,...v}:r))}
function setSlots(value:Config['slots']){emit('change',{...props.cfg,slots:value&&Object.keys(value).length?value:undefined})}
function set(role:Role,b?:Binding){
  const next={...slots.value}
  if(!b)delete next[role]
  else next[role]=b
  setSlots(next)
}
function ctors(v:Binding[]){
  const next={...slots.value}
  if(v.length)next.constructs=v
  else delete next.constructs
  setSlots(next)
}
function setCtor(i:number,b?:Binding){
  const copy=[...constructors.value]
  if(b)copy[i]=b
  else copy.splice(i,1)
  ctors(copy);expanded.value=false
}
</script>
<template>
  <div v-if="start||kind==='investigation'" class="slot-editor stack">
    <div class="line section-name"><b class="grow">{{start?'启动参数':'现场参数'}} · {{rows.length}}</b>
      <DsButton size="sm" @click="setRows([...rows,{name:'',label:'',type:'text'}])">新增参数</DsButton>
    </div>
    <small v-if="!rows.length">未定义{{start?'启动':'现场'}}参数</small>
    <div v-for="(p,i) in rows" :key="i" class="param">
      <div class="pair">
        <DsInput :model-value="p.name" aria-label="参数名" placeholder="参数名" @update:model-value="patch(i,{name:$event})"/>
        <DsInput :model-value="p.label" aria-label="中文显示名" placeholder="中文显示名" @update:model-value="patch(i,{label:$event})"/>
      </div>
      <div class="line">
        <select :value="p.type" class="grow" aria-label="参数类型" @change="patch(i,{type:($event.target as HTMLSelectElement).value,default:undefined})">
          <option v-if="!types[p.type]" :value="p.type">{{p.type}}</option>
          <option v-for="(label,k) in types" :key="k" :value="k">{{label}}</option>
        </select>
        <label class="line"><input type="checkbox" :checked="p.required" @change="patch(i,{required:!p.required})">必填</label>
        <label class="line"><input type="checkbox" :checked="p.default!==undefined" @change="patch(i,{default:p.default===undefined?emptyValue(p.type):undefined})">默认值</label>
        <DsButton size="sm" variant="ghost" @click="setRows(rows.filter((_,j)=>i!==j))">删除</DsButton>
      </div>
      <ValueTree v-if="p.default!==undefined" label="默认值" :type="p.type" :model-value="p.default" @update:model-value="patch(i,{default:$event})"/>
      <small class="bad" v-if="!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(p.name)||['constructor','prototype','__proto__'].includes(p.name)||rows.some((r,j)=>i!==j&&r.name===p.name)">名称需唯一且不使用保留字，以字母或下划线开头，仅含字母、数字、下划线。</small>
    </div>
    <div class="line section-name">
      <b class="grow">槽位编排</b>
      <DsButton v-if="start" size="sm" :disabled="expanded" @click="expanded=true">新增构造槽</DsButton>
    </div>
    <template v-if="start">
      <SlotCard v-for="(item,i) in [...constructors,...(expanded?[undefined]:[])]" :key="'c'+i" role="constructs" :title="'构造 '+(i+1)" :initial="!item||(focusSlot?focusSlot==='constructs:'+i:i===0)" :binding="item" :directory="directory" :inputs="rows" :params="[]" :constructs="constructors" @update="setCtor(i,$event)" @remove="setCtor(i)"/>
    </template>
    <SlotCard v-for="r in order" :key="r" :role="r" :title="roles[r]" :initial="focusSlot?focusSlot===r:!start&&r==='fetch'" :binding="slots[r]" :directory="directory" :inputs="root.inputs||[]" :params="start?[]:rows" :constructs="constructors" :previous="r==='fetch'?undefined:r==='process'?slots.fetch:slots.process||slots.fetch" :presentation="r==='decide'?slots.present:undefined" @update="set(r,$event)"/>
  </div>
  <p v-else>开始节点可配置构造与采集。排查节点可配置拉取、处理、展示和判定。</p>
</template>
