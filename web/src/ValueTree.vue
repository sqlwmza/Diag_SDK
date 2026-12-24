<script setup lang="ts">
import {computed,ref} from 'vue'
import {DsButton,DsInput} from '@mbse/studio-vue'
import {dataType,emptyValue,types,valueKind} from './ui'
import FileUpload from './FileUpload.vue'
const props=defineProps<{modelValue?:unknown;type?:string;label?:string}>()
const emit=defineEmits<{'update:modelValue':[unknown]}>()
const key=ref(''),error=ref('')
const dynamic=computed(()=>!props.type||!types[dataType(props.type)]||dataType(props.type)==='json')
const kind=computed(()=>dynamic.value?valueKind(props.modelValue):dataType(props.type!))
const entries=computed(()=>Object.entries((props.modelValue??{}) as Record<string,unknown>))
const file=computed(()=>props.modelValue as {hash:string;name:string}|undefined)
const put=(x:unknown)=>emit('update:modelValue',x)
const offset=computed(()=>String(props.modelValue??'').match(/(Z|[+-]\d\d:\d\d)$/)?.[0]||'')
const localTime=computed(()=>String(props.modelValue??'').replace(/(Z|[+-]\d\d:\d\d)$/,'').replace(' ','T'))
function toggleOffset(){
  if(offset.value){put(localTime.value);return}
  const date=new Date(localTime.value)
  if(!Number.isFinite(date.getTime())){error.value='请先选择有效的日期时间';return}
  const minutes=-date.getTimezoneOffset()
  const pad=(n:number)=>String(n).padStart(2,'0')
  error.value=''
  put(localTime.value+(minutes<0?'-':'+')+pad(Math.floor(Math.abs(minutes)/60))+':'+pad(Math.abs(minutes)%60))
}
function change(name:string,v:unknown,remove=false){
  if(kind.value==='array'){
    const items=[...(props.modelValue as unknown[]||[])]
    if(remove)items.splice(Number(name),1)
    else items[Number(name)]=v
    put(items)
  }else{
    const item={...(props.modelValue as Record<string,unknown>)}
    if(remove)delete item[name]
    else item[name]=v
    put(item)
  }
}
function add(){
  const name=kind.value==='array'?String(entries.value.length):key.value.trim()
  if(!name||['prototype','constructor','__proto__'].includes(name)||entries.value.some(([k])=>k===name)){error.value='请输入有效且未重复的字段名';return}
  change(name,'');key.value='';error.value=''
}
function pasteValues(e:ClipboardEvent){
  const text=e.clipboardData?.getData('text').trim()
  if(!text)return
  e.preventDefault()
  if(text.length>131072){error.value='粘贴内容过长，请分批添加';return}
  try{
    let remaining=500
    const value:unknown=JSON.parse(text,(k,x)=>{
      if(--remaining<0||['prototype','constructor','__proto__'].includes(k)||typeof x==='number'&&!Number.isFinite(x))throw Error()
      return x
    })
    function checkDepth(item:unknown,depth=0){
      if(depth>12)throw Error()
      if(item&&typeof item==='object')Object.values(item).forEach(child=>checkDepth(child,depth+1))
    }
    checkDepth(value)
    if(valueKind(value)!==kind.value)throw Error()
    if(kind.value==='array')put([...(props.modelValue as unknown[]||[]),...value as unknown[]])
    else{
      const item=value as Record<string,unknown>
      if(Object.keys(item).some(k=>entries.value.some(([name])=>name===k))){
        error.value='粘贴内容含已有字段，请先移除重名字段'
        return
      }
      put({...props.modelValue as object,...item})
    }
    error.value=''
  }catch{error.value=kind.value==='array'?'请粘贴有效的数组':'请粘贴有效的对象'}
}
</script>
<template>
  <div class="value-tree">
    <select v-if="dynamic" aria-label="值类型" :value="kind" @change="e=>{const t=(e.target as HTMLSelectElement).value;put(t==='null'?null:emptyValue(t))}">
      <option v-for="t in ['text','number','boolean','array','object','null']" :key="t" :value="t">{{types[t]||'空值'}}</option>
    </select>
    <select v-if="kind==='boolean'" :aria-label="label" :value="String(modelValue)" @change="e=>put((e.target as HTMLSelectElement).value==='true')">
      <option value="undefined" disabled>请选择</option><option value="true">是</option><option value="false">否</option>
    </select>
    <div v-else-if="kind==='array'||kind==='object'" class="nested">
      <input class="ds-input" :placeholder="'Ctrl+V 追加'+(kind==='array'?'数组':'对象字段')" value="" @beforeinput.prevent @keydown.stop @paste.stop.prevent="pasteValues"/>
      <div v-for="([k,value]) in entries" :key="k" class="line">
        <b>{{kind==='array'?Number(k)+1:k}}</b>
        <ValueTree :model-value="value" :label="k" @update:model-value="change(k,$event)"/>
        <DsButton size="sm" variant="ghost" @click="change(k,null,true)">移除</DsButton>
      </div>
      <div class="line"><DsInput v-if="kind==='object'" v-model="key" placeholder="字段名"/><DsButton size="sm" @click="add">{{kind==='array'?'添加元素':'添加字段'}}</DsButton></div>
    </div>
    <div v-else-if="kind==='file'" class="line wrap">
      <FileUpload :label="file?.hash?'更换文件':'选择文件'" @done="put"/>
      <template v-if="file?.hash"><a :href="'/api/files/'+file.hash" :download="file.name">{{file.name}}</a><DsButton size="sm" @click="put(undefined)">移除</DsButton></template>
    </div>
    <div v-else-if="kind==='datetime'">
      <input type="datetime-local" class="ds-input" step="any" :aria-label="label" :value="localTime" @change="e=>{const t=(e.target as HTMLInputElement).value;put(t?t+offset:'')}"/>
      <label class="line"><input type="checkbox" :checked="!!offset" :disabled="!localTime" @change="toggleOffset"/>{{offset?'固定时区偏移 '+offset:'附加本地时区偏移'}}</label>
    </div>
    <DsInput v-else-if="kind!=='null'" :aria-label="label" :model-value="String(modelValue??'')" :type="kind==='number'?'number':'text'" @update:model-value="put(kind==='number'?($event===''?undefined:Number($event)):$event)"/>
    <small v-if="error" class="bad">{{error}}</small>
  </div>
</template>
