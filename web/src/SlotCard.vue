<script setup lang="ts">
import {computed,ref,watch} from 'vue'
import {DsButton,DsInput} from '@mbse/studio-vue'
import {api,fail,type Parameter,type Binding} from './domain'
import {kinds,types,dataType,type Directory,type Param,type Entry,type Public} from './ui'
import Argument from './Argument.vue'
const props=defineProps<{role:string;title:string;binding?:Binding;inputs:Parameter[];params:Parameter[];directory:Directory[];constructs:Binding[];previous?:Binding;presentation?:Binding;initial?:boolean}>()
const emit=defineEmits<{update:[Binding|undefined];remove:[]}>()
const managed=ref(!!props.binding?.managed),open=ref(!!props.initial),loading=ref(false),error=ref(''),args=ref<Param[]>([])
const b=computed(()=>props.binding||{})
const ctor=computed(()=>props.role==='constructs')
const project=computed(()=>props.directory.find(p=>p.name===b.value.project))
function exposed(v?:Binding){
  return props.directory.find(p=>p.name===v?.project)?.managed.find(s=>s.id===v?.managed?.id&&s.version===v?.managed?.version)
}
const published=computed(()=>exposed(b.value))
const info=ref<Entry>()
function defaultValue(name:string){
  if(published.value)return published.value.inputs.find(p=>p.key===name)?.value
  return info.value?.defaults?.[name]
}
const current=computed(()=>published.value||project.value?.direct.find(d=>d.name===b.value.interface&&d.module===b.value.module))
const modes:Record<string,string>={metrics:'指标',line:'曲线',image:'图片',table:'表格',text:'文本'}
const tag=computed(()=>!ctor.value&&b.value.human?'人工判断':published.value?.name||b.value.interface||b.value.managed?.id||'未配置')
const factory=ref(false)
function valid(e:Entry|Public,p:Directory){
  if(ctor.value)return e.kind==='constructor'||('module'in e&&e.kind==='function'&&(factory.value||e.name===b.value.interface&&p.name===b.value.project))
  if(e.kind==='instance_method'){
    if('module'in e)return objects(p,e).length>0||e.name===b.value.interface&&p.name===b.value.project
    return props.constructs.some(c=>c.project===p.name&&c.object===e.objectBinding)||e.id===b.value.managed?.id
  }
  return e.kind!=='constructor'
}
function objects(p:Directory,d:Entry){
  return props.constructs.filter(c=>c.project===p.name&&c.object&&(c.managed||c.module===d.module&&
    (d.name.startsWith(c.interface+'.')||p.direct.find(x=>x.name===c.interface&&x.module===c.module)?.kind==='function')))
}
const options=computed(()=>props.directory.map(p=>({p,items:(managed.value?p.managed:p.direct).filter(e=>valid(e,p))})))
function ident(p:Directory,item:Entry|Public){
  return p.id+'/'+('module'in item?item.module+'.'+item.name:item.id+'@'+item.version)
}
const selected=computed(()=>project.value&&current.value?ident(project.value,current.value):'')
function choose(value:string){
  for(const {p,items} of options.value){
    for(const item of items)if(ident(p,item)===value){
      const binding:Binding={project:p.name,arguments:{}}
      if('module'in item){
        binding.module=item.module;binding.interface=item.name
        if(ctor.value)binding.object=b.value.object||item.name.toLowerCase()
        if(item.kind==='instance_method')binding.object=objects(p,item)[0]?.object
      }else{
        binding.managed={id:item.id,version:item.version}
        binding.object=item.objectOutput||item.objectBinding
      }
      if(props.role==='present')binding.view=('defaultView' in item&&item.defaultView)||b.value.view||'metrics'
      if(props.role==='fetch')binding.useCache=b.value.useCache!==false
      emit('update',binding);return
    }
  }
  emit('update',undefined)
}
function update(delta:Partial<Binding>){emit('update',{...b.value,...delta})}
function set(name:string,v:unknown){
  const a={...b.value.arguments}
  if(v===undefined)delete a[name]
  else a[name]=v
  update({arguments:a})
}
function paths(key:string){
 const arg=b.value.arguments?.[key] as {source?:string}|undefined
 return exposed(arg?.source==='presentation'?props.presentation:props.previous)?.outputs.map(o=>o.key)
}
const fields=computed(()=>{
 if(loading.value)return []
 const all=[...args.value]
 for(const k of Object.keys(b.value.arguments||{}))if(!all.some(x=>x.name===k))all.push({name:k,type:'unknown',required:false,label:'原绑定'})
 return all
})
let version=0
watch([selected,open],async()=>{
  const seq=++version
  loading.value=false;error.value='';args.value=[];info.value=undefined
  if(!open.value)return
  if(published.value){
    args.value=published.value.inputs.map(x=>({name:x.key,type:x.schema.type,label:x.label,required:!!x.schema.required,hasDefault:x.value!==undefined}))
    return
  }
  if(!project.value||!b.value.interface||!selected.value)return
  loading.value=true
  try{
    const r=await api<Entry>('directory/'+project.value.id+'?'+new URLSearchParams({module:b.value.module||'',symbol:b.value.interface}))
    if(seq!==version)return
    info.value=r
    args.value=r.parameters||[]
    if(!r.keywordSupported)error.value='接口含不支持的形参，请先封装。'
  }catch(e){if(seq===version)error.value=fail(e)}
  finally{if(seq===version)loading.value=false}
},{immediate:true})
watch(()=>!!props.binding?.managed,v=>{if(props.binding)managed.value=v})
</script>
<template>
  <section class="slot-card" :data-slot="role">
    <div class="slot-title line">
      <button type="button" :aria-label="title" :aria-expanded="open" @click="open=!open">
        <span class="twist">{{open?'−':'+'}}</span><b>{{title}}</b><span class="sub">{{tag}}</span>
      </button>
      <DsButton v-if="ctor" size="sm" variant="ghost" @click="emit('remove')">删除</DsButton>
    </div>
    <div v-if="open" class="slot-body">
      <label v-if="role==='decide'" class="line"><input type="checkbox" :checked="b.human" @change="emit('update',b.human?undefined:{human:true})">人工判断</label>
      <template v-if="!b.human">
        <div class="segmented">
          <button :aria-pressed="managed" @click="managed=true">已发布接口</button>
          <button :aria-pressed="!managed" @click="managed=false">授权直连</button>
        </div>
        <label v-if="ctor&&!managed" class="line"><input v-model="factory" type="checkbox">同时列出可选工厂函数</label>
        <select :aria-label="title+' 接口'" :value="managed===!!b.managed?selected:''" @change="choose(($event.target as HTMLSelectElement).value)">
          <option value="">{{managed?'选择受管业务接口':'选择公开方法'}}</option>
          <optgroup v-for="{p,items} in options" :key="p.id" :label="p.name">
            <option v-for="item in items" :key="ident(p,item)" :value="ident(p,item)">{{'module'in item?item.module+'.'+item.name:item.name+' · v'+item.version}} · {{ctor&&item.kind==='function'?'工厂函数':kinds[item.kind]}}</option>
          </optgroup>
        </select>
        <small v-if="!options.some(x=>x.items.length)">暂无可选接口，请在业务接口页登记或发布。</small>
        <div v-if="binding" class="line wrap">
          <small class="grow" :class="{bad:!selected}">{{b.project}} · {{b.managed?'受管 v'+b.managed.version:'直连'}}{{!selected?' · 未授权或版本失效':''}}</small>
          <DsButton size="sm" variant="ghost" @click="emit('update',undefined)">清除绑定</DsButton>
        </div>
        <template v-if="binding">
          <label v-if="ctor">对象名<DsInput :model-value="b.object" :readonly="!!b.managed" @update:model-value="update({object:$event})"/></label>
          <template v-if="!ctor&&current?.kind==='instance_method'">
            <label v-if="project&&'module'in current">构造对象<select :value="b.object||''" @change="update({object:($event.target as HTMLSelectElement).value})">
              <option value="">请先配置开始节点的构造槽</option>
              <option v-for="c in objects(project,current)" :key="c.object">{{c.object}}</option>
            </select></label>
            <small v-else>绑定对象 · {{b.object}}</small>
            <small v-if="!constructs.some(c=>c.object&&c.object===b.object&&c.project===b.project)" class="bad">未找到对应的构造对象</small>
          </template>
          <label v-if="role==='fetch'" class="line"><input type="checkbox" :checked="b.useCache!==false" @change="update({useCache:b.useCache===false})">使用缓存</label>
          <label v-if="role==='present'">展示类型<select :value="b.view" @change="update({view:($event.target as HTMLSelectElement).value})"><option v-for="(label,key) in modes" :key="key" :value="key">{{label}}</option></select></label>
          <small v-if="loading">正在核对接口签名…</small>
          <details v-if="info?.docstring"><summary>使用说明</summary><pre>{{info.docstring}}</pre></details>
          <small v-if="error" class="bad">{{error}}</small>
          <div v-for="p in fields" :key="p.name" class="argument">
            <div class="line"><b>{{p.label?p.label+' · ':''}}{{p.name}}</b><small>{{types[dataType(p.type)]||'动态类型'}}</small><small class="grow"/><small :class="{required:p.required}">{{p.required?'必填':p.hasDefault?'有默认值':'可选'}}</small></div>
            <small v-if="defaultValue(p.name)!==undefined">默认值 · {{JSON.stringify(defaultValue(p.name))}}</small>
            <Argument :label="p.name" :type="p.type" :arg="b.arguments?.[p.name] as Record<string,unknown>" :inputs="inputs" :params="params" :previous="!!previous" :shown="!!presentation" :paths="paths(p.name)" @set="set(p.name,$event)"/>
          </div>
          <small v-if="!fields.length&&!error&&!loading">无须填写实参</small>
        </template>
      </template>
    </div>
  </section>
</template>
