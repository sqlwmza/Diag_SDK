<script setup lang="ts">
import {computed} from 'vue'
import {config,rootOf,type Release,type Trace,type Visit} from './domain'
import {assetURL as asset} from './domain'
import AssetPreview from './AssetPreview.vue'
import ResultImages from './ResultImages.vue'
import ReadingPlot from './ReadingPlot.vue'

const props=defineProps<{selected:Visit;run:Trace;release:Release}>()
const data=computed(()=>config(props.release.Process.graph.nodes.find(n=>n.id===props.selected.Node)))
const inputs=rootOf(props.release.Process).inputs
const inputLabel=(key:string)=>inputs?.find(p=>p.name===key)?.label||key
const slotNames:Record<string,string>={constructs:'构造',fetch:'拉取',process:'处理',present:'展示',decide:'判定'}
const view=computed(()=>props.selected.Result?.view)
const table=computed(()=>view.value?.value as {columns?:string[];rows?:unknown[][]})
const rows=computed(()=>{
  const value=view.value?.value
  return table.value?.rows || (Array.isArray(value)?value:typeof value==='object'&&value?Object.entries(value).map(([label,value])=>({label,value})):[])
})
</script>
<template>
  <div v-for="f in release.Process.fields[selected.Node]?.filter(f=>f.value)" :key="f.key"><small>{{f.label}}</small><div>{{f.value}}</div></div>
  <div v-if="data.attachments?.length" class="attachments">
    <div v-for="file in data.attachments" :key="file.hash+file.name" class="line">
      <span class="grow">{{file.name}}</span>
      <AssetPreview :file="file"/>
      <a :href="asset(file)" :download="file.name" :aria-label="'下载 '+file.name">下载</a>
    </div>
  </div>
  <template v-if="view">
    <a v-if="['line','image'].includes(view.type)" :href="'#figure/'+run.ID+'/'+selected.ID" target="_blank" rel="noopener noreferrer">在新窗口查看图形 ↗</a>
    <ResultImages v-if="view.type==='image'" :value="view.value"/>
    <div class="metrics" v-else-if="view.type==='metrics'">
      <div v-for="(m,i) in rows" :key="i"><small>{{m.label||m.name}}</small><strong>{{m.value}} {{m.unit}}</strong></div>
    </div>
    <table v-else-if="view.type==='table'"><thead v-if="table.columns"><tr><th v-for="col in table.columns" :key="col">{{col}}</th></tr></thead><tbody><tr v-for="(row,i) in rows" :key="i"><td v-for="(cell,j) in row" :key="j">{{cell}}</td></tr></tbody></table>
    <ReadingPlot v-else-if="view.type==='line'" :value="view.value"/>
    <pre v-else>{{view.value}}</pre>
  </template>
  <slot/>
  <section v-if="selected.Result?.calls?.length" class="calls">
    <h3>调用记录</h3>
    <div v-for="(c,i) in selected.Result.calls" :key="i">
      <div class="line wrap"><small>{{slotNames[c.slot]||'调用'}}</small>{{c.project?c.project+' · ':''}}{{c.interface}}<span v-if="c.cached">已用缓存</span><span v-if="c.durationMs!=null">{{c.durationMs}} ms</span></div>
      <details v-if="c.arguments&&Object.keys(c.arguments).length"><summary>参数类型</summary><div v-for="(t,k) in c.arguments" :key="k">{{k}} · {{t}}</div></details>
    </div>
  </section>
  <details v-if="selected.Result?.parameters"><summary>现场参数</summary><div v-for="(value,k) in selected.Result.parameters" :key="k">{{k}} · {{value}}</div></details>
  <h3>启动参数</h3>
  <div v-for="(v,k) in run.Inputs" :key="k" class="line"><small>{{inputLabel(k)}}</small>{{v}}</div>
  <small>修订 {{run.Digest.slice(0,16)}}</small>
</template>
<style scoped>
.calls .line,.attachments .line {padding:5px 0;border-bottom:1px solid var(--line)}
.calls small {min-width:3em}
.attachments a {flex:none}
summary {color:var(--brand);cursor:pointer}
.metrics {flex-wrap:wrap}
</style>
