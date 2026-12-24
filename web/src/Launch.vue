<script setup lang="ts">
import {computed,ref} from 'vue'
import {DsButton,DsDialog} from '@mbse/studio-vue'
import {api,fail,modes,rootOf,type Flow,type Trace} from './domain'
import Parameters from './Parameters.vue'
const props=defineProps<{flow:Flow;version?:string}>()
const emit=defineEmits<{cancel:[];run:[string]}>()
const id=ref(props.version||props.flow.Releases.at(-1)?.ID)
const release=computed(()=>props.flow.Releases.find(r=>r.ID===id.value))
const params=ref<InstanceType<typeof Parameters>>()
const mode=ref('serial'),limit=ref(2),error=ref(''),busy=ref(false)
const invalidLimit=computed(()=>mode.value==='parallel'&&(!Number.isInteger(limit.value)||limit.value<1||limit.value>64))
async function start(){
  if(busy.value||!release.value||params.value?.blocked||invalidLimit.value)return
  busy.value=true
  try{
    const run=await api<Trace>('flows/'+props.flow.ID+'/runs',{background:true,mode:mode.value,release:id.value,limit:mode.value==='parallel'?limit.value:1,values:params.value?.values()})
    emit('run',run.ID)
  }catch(e){error.value=fail(e)}
  finally{busy.value=false}
}
</script>
<template>
  <DsDialog open title="启动诊断" @close="emit('cancel')">
    <section class="dialog stack" >

      <label>锁定已发布版本<select v-model="id">
        <option v-for="r in flow.Releases.slice().reverse()" :key="r.ID" :value="r.ID">v{{r.Number}} · {{r.Note}} · {{r.Created}}</option>
      </select></label>
      <label>执行方式<select v-model="mode"><option v-for="(m,k) in modes" :key="k" :value="k">{{m}}</option></select></label>
      <label v-if="mode==='parallel'">并发上限<input type="number" v-model.number="limit" min="1" max="64"/></label>
      <small v-if="invalidLimit" class="bad">请输入 1 到 64 之间的整数</small>
      <Parameters v-if="release" :key="id" ref="params" :params="rootOf(release.Process).inputs||[]" :defaults="release.Probe.defaults" :required="release.Probe.required"/>
      <small>{{mode==='manual'?'手动模式下不调用业务接口。':'只调用此版本授权的业务接口。'}}草稿修改不影响本次执行。</small>
      <p v-if="error" class="bad">{{error}}</p>
      <div class="line"><a :href="'#runs/'+flow.ID" class="grow">查看诊断记录</a><DsButton :disabled="busy" @click="emit('cancel')">取消</DsButton><DsButton variant="primary" :disabled="busy||!release||params?.blocked||invalidLimit" @click="start">{{busy?'执行中…':'确认启动'}}</DsButton></div>
    </section>
  </DsDialog>
</template>
