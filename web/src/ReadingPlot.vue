<script setup lang="ts">
import {computed,ref} from 'vue'
const props=defineProps<{value:unknown}>()
type Point={label:string;value:number}
const points=computed(()=>{
  const raw=props.value as Record<string,unknown>
  if(!raw||typeof raw!=='object')return []
  const data=Array.isArray(raw)?raw:raw.points??raw.values??raw.samples??raw.data??raw.rows??Object.entries(raw)
  if(!Array.isArray(data))return []
  const result:Point[]=[]
  for(const [i,row] of data.entries()){
    const label=Array.isArray(row)?row[0]:row?.label??row?.x??row?.name
    const value=Array.isArray(row)?row[1]:row?.value??row?.y??row
    if((typeof value!=='number'&&typeof value!=='string')||String(value).trim()===''||!Number.isFinite(+value))return []
    result.push({label:String(label??i+1),value:+value})
  }
  return result
})
const chart=computed(()=>{
  let low=Infinity,high=-Infinity
  for(const {value} of points.value){low=Math.min(low,value);high=Math.max(high,value)}
  const middle=high/2+low/2
  const ticks=low===high?[low]:[high,middle,low]
  const y=(v:number)=>high===low?75:15+(high-v)/(high-low)*120
  const dots=points.value.map((p,i)=>({...p,x:points.value.length===1?177:62+i*230/(points.value.length-1),y:y(p.value)}))
  return {ticks:ticks.map(v=>({v,y:y(v)})),dots,line:dots.map(p=>p.x+','+p.y).join(' ')}
})
const short=(v:number)=>String(v).length<=7?String(v):Number(v.toPrecision(4)).toString()
const active=ref(-1)
const expanded=ref(false)
const reading=computed(()=>chart.value.dots[active.value])
function inspect(e:PointerEvent){
  const svg=e.currentTarget as SVGSVGElement
  const transform=svg.getScreenCTM()
  if(!transform)return
  const x=new DOMPoint(e.clientX,e.clientY).matrixTransform(transform.inverse()).x
  const last=chart.value.dots.length-1
  active.value=Math.max(0,Math.min(last,Math.round((x-62)/230*last)))
}
</script>
<template>
  <section v-if="points.length" class="plot">
    <div class="line"><b>趋势曲线</b><span class="grow"/><small>{{points.length}} 个采样点</small></div>
    <svg viewBox="0 0 308 164" role="img" aria-label="测量值随采样点变化" tabindex="0"
      @pointermove="inspect" @pointerleave="active=-1" @focus="active=0" @blur="active=-1"
      @keydown.left.prevent="active=Math.max(0,active-1)" @keydown.right.prevent="active=Math.min(points.length-1,active+1)">
      <g v-for="(tick,i) in chart.ticks" :key="i">
        <path :d="'M57 '+tick.y+'H292'" class="gridline"/>
        <text x="51" :y="tick.y+4" text-anchor="end">{{short(tick.v)}}</text>
      </g>
      <path class="axis" d="M62 8V135H298M62 135v5M292 135v5"/>
      <text x="62" y="156">{{points[0].label.slice(0,12)}}</text>
      <text v-if="points.length>1" x="292" y="156" text-anchor="end">{{points.at(-1)!.label.slice(0,12)}}</text>
      <polyline fill="none" stroke="var(--brand)" stroke-width="2" :points="chart.line"/>
      <g v-if="points.length<=50"><circle v-for="(pt,i) in chart.dots" :key="i" :cx="pt.x" :cy="pt.y" r="3"/></g>
      <g v-if="reading" class="cursor">
        <path :d="'M'+reading.x+' 8V135'"/><circle :cx="reading.x" :cy="reading.y" r="5"/>
      </g>
    </svg>
    <output v-if="reading">采样点 {{reading.label}} · 读数 {{reading.value}}</output>
    <small v-else>悬停或使用左右方向键读取数值</small>
    <details @toggle="expanded=($event.target as HTMLDetailsElement).open">
      <summary>全部读数 · {{points.length}} 项</summary>
      <div v-if="expanded" class="readings">
        <table><thead><tr><th>采样点</th><th>读数</th></tr></thead>
          <tbody><tr v-for="(p,i) in points" :key="i" @pointerenter="active=i" @pointerleave="active=-1"><td>{{p.label}}</td><td>{{p.value}}</td></tr></tbody>
        </table>
      </div>
    </details>
  </section>
  <div v-else><p class="bad">没有可绘制的数值序列</p><pre>{{value}}</pre></div>
</template>
<style scoped>
.plot {background:var(--soft);border:1px solid var(--line);padding:8px}
summary {cursor:pointer;color:var(--brand);padding-top:6px}
.readings {max-height:260px;overflow:auto}
.readings tr:hover {background:var(--selection-bg)}
svg {display:block;width:100%;margin:6px 0;cursor:crosshair}
text {fill:var(--muted);font-size:13px}
path {fill:none;stroke:var(--muted)}
.gridline {stroke:var(--line)}
circle {stroke:var(--surface);fill:var(--brand)}
.cursor {pointer-events:none}
.cursor path {stroke:var(--brand);stroke-dasharray:4 3}
output {font-weight:600;color:var(--brand)}
</style>
