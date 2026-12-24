<script setup lang="ts">
import {computed,h} from 'vue'
import type {NodeType,Process} from './domain'
import {stripes} from './nodeStripes'
import {edgeRouting,setEdgeRouting} from './ui'

const props=defineProps<{graph:Process['graph'];selection:string[];replay?:boolean;typesByKind?:ReadonlyMap<string,NodeType>}>()
const emit=defineEmits<{jump:[id:string];clear:[]}>()
const titles=computed(()=>new Map(props.graph.nodes.map(n=>[n.id,n.title||n.id])))
const title=(id:string)=>titles.value.get(id)||id
function branch(port?:string){
  return port==='yes'?'是 · ':port==='no'?'否 · ':''
}
const active=computed(()=>props.selection.length===1?props.selection[0]:'')
const links=computed(()=>{
  const id=active.value
  const edges=id?props.graph.edges.filter(e=>e.kind!=='data'&&(e.source===id||e.target===id)):[]
  const before=edges.filter(e=>e.target===id&&e.source!==id)
  const after=edges.filter(e=>e.source===id&&e.target!==id)
  return {edges,before,after}
})

// 只投影当前一跳关系。按画布输出的稳定 ID 应用主题，不改节点、路径、选区或撤销记录。
const rules=computed(()=>{
  if(!active.value)return ''
  const scope=props.replay?'.product .replay':'.product .canvas-host'
  const {before,after,edges}=links.value
  const upstream=new Set(before.map(e=>e.source))
  const downstream=new Set(after.map(e=>e.target).filter(id=>!upstream.has(id)))
  function rule(attribute:string,ids:Iterable<string>,declarations:string){
    const attributes=attribute==='data-edge-id'?['data-edge-id','data-foreground-edge-id']:[attribute]
    const selectors=Array.from(ids,id=>attributes.map(key=>'['+key+'="'+CSS.escape(id)+'"]').join(','))
    return selectors.length?scope+' :is('+selectors.join(',')+'){'+declarations+'}':''
  }
  function glow(ids:Iterable<string>,color:string){
    return rule('data-fc-node-id',ids,
      '--blk-border:'+color+';--fc-node-accent:'+color+';--diag-node-width:3;'+
      '--diag-ring:0 0 0 2px '+color+',0 0 0 7px color-mix(in srgb,'+color+' 19%,transparent);'+
      '--diag-halo:drop-shadow(0 0 3px color-mix(in srgb,'+color+' 55%,transparent));')
  }
  let css=glow([active.value],'var(--fc-selection,var(--brand))')+
    glow(upstream,'var(--diag-up)')+glow(downstream,'var(--diag-down)')
  // 共享线段交叠时压低普通线的对比度，保留回放轨迹、悬停和键盘焦点。
  if(edges.length)css+=scope+' .fc-edge:not([data-active],[data-trace],.is-selected,:hover,:focus-within){opacity:.36}'
  css+=rule('data-edge-id',edges.map(e=>e.id),
    '--diag-weight:2.8;--diag-motion:diag-edge-flow .7s linear infinite;--diag-dashes:7 5;--diag-wire:var(--diag-link);')
  if(!props.replay){
    css+=rule('data-edge-id',after.map(e=>e.id),'--diag-wire:var(--diag-down);')
    for(const port of ['yes','no']){
      css+=rule('data-edge-id',edges.filter(e=>e.sourcePort===port).map(e=>e.id),'--diag-wire:var(--diag-'+port+');')
    }
  }
  return css
})
// 卡片类型取自属性栏的目录。只在设计页替换普通标识，不把显示文字写入流程。
const cardRules=computed(()=>props.graph.nodes.map(({id,kind,meta,visualRole})=>{
  const node='[data-fc-node-id="'+CSS.escape(id)+'"]'
  const stripe=Object.hasOwn(stripes,kind)?stripes[kind]:undefined
  if(props.replay)return stripe?'.product .replay '+node+' rect.fc-node__body{fill:url(#diag-stripe-'+kind+')}':''
  const card='.product .canvas-host '+node
  let css=stripe?card+'{--stripe-day:'+stripe[0]+';--stripe-night:'+stripe[1]+'}':''
  const name=props.typesByKind?.get(kind)?.name
  if(name && !meta?.shared && meta?.operation!=='published' && (visualRole??kind)!=='subflow'){
    css+=card+' .sb-stereo:not(.sb-shared){--diag-type-label:"«'+CSS.escape(name)+'»";font-size:0;visibility:hidden}'
  }
  return css
}).join(''))
// 图元按类型目录着色，包括尚未拖入画布的类型。搜索、收藏和折叠不改变按钮名称。
const paletteRules=computed(()=>{
  if(!props.typesByKind||props.replay)return ''
  return Object.entries(stripes).map(([kind,[day,night]])=>{
    const name=props.typesByKind?.get(kind)?.name
    if(!name)return ''
    return '.product .canvas-host .palette-entry .pal-item[aria-label="'+CSS.escape(name)+'"]'+
      '{--stripe-day:'+day+';--stripe-night:'+night+'}'
  }).join('')
})
const FocusStyle=()=>h('style',paletteRules.value+cardRules.value+rules.value)
</script>
<template>
  <FocusStyle/>
  <nav class="flow-focus" aria-label="相邻节点导航">
    <template v-if="active">
      <b class="current" :title="title(active)">{{title(active)}}</b>
      <div class="neighbors" :key="active">
        <span class="key up">上游 {{links.before.length}}</span>
        <button type="button" v-for="e in links.before" :key="e.id" :title="'跳转到上游 · '+title(e.source)" @click="emit('jump',e.source)">{{title(e.source)}}{{e.sourcePort==='yes'?' · 是':e.sourcePort==='no'?' · 否':''}}</button>
        <span class="key down">下游 {{links.after.length}}</span>
        <button type="button" v-for="e in links.after" :key="e.id" :title="'跳转到下游 · '+title(e.target)" @click="emit('jump',e.target)">{{branch(e.sourcePort)}}{{title(e.target)}}</button>
        <span v-if="links.edges.some(e=>e.source===e.target)">回到本节点</span>
      </div>
    </template>
    <span v-else-if="selection.length" class="grow">已选 {{selection.length}} 个节点 · 单选查看上下游</span>
    <span v-else class="grow">选中节点查看上下游及流向 · 按住鼠标中键拖动画布</span>
    <button v-if="selection.length" type="button" class="clear" @click="emit('clear')">取消选中</button>
    <div class="routing" role="group" aria-label="连线模式">
      <button type="button" :aria-pressed="edgeRouting==='orthogonal'" @click="setEdgeRouting('orthogonal')">
        <svg aria-hidden="true" viewBox="0 0 20 14"><path d="M1 12H10V2H19"/></svg>折线
      </button>
      <button type="button" :aria-pressed="edgeRouting==='bezier'" @click="setEdgeRouting('bezier')">
        <svg aria-hidden="true" viewBox="0 0 20 14"><path d="M1 12C14 12 6 2 19 2"/></svg>贝塞尔曲线
      </button>
    </div>
  </nav>
</template>
<style>
.product {
  --diag-up:#2563eb;--diag-down:#15803d;--diag-link:#2768b4;
  --diag-yes:#168448;--diag-no:#c03934;
}
.product[data-theme=dark] {
  --diag-up:#79b4ff;--diag-down:#64d895;--diag-link:#90c5ff;
  --diag-yes:#64d895;--diag-no:#ff9288;
}
@keyframes diag-edge-flow {to {stroke-dashoffset:-24}}
.product .canvas-host .sb-stereo::before {
  content:var(--diag-type-label,none);visibility:visible;font-size:12px;white-space:nowrap;
  display:inline-block;max-width:6em;overflow:hidden;text-overflow:ellipsis;vertical-align:middle
}
.product .canvas-host .is-lod-macro .sb-stereo::before {font-size:18px}
.product .canvas-host .sysml-block:has(>.sb-head)::after {
  content:"";position:absolute;inset:0 auto 0 0;width:6px;pointer-events:none;
  background:var(--stripe-day,transparent)
}
.product .canvas-host .palette-entry .pal-item {position:relative}
.product .canvas-host .palette-entry .pal-item::before {
  content:"";position:absolute;inset:3px auto 3px 0;width:4px;pointer-events:none;
  background:var(--stripe-day,transparent)
}
.product[data-theme=dark] .canvas-host .sysml-block:has(>.sb-head)::after,
.product[data-theme=dark] .canvas-host .palette-entry .pal-item::before {background:var(--stripe-night,transparent)}
.product .canvas-host .sysml-block {box-shadow:var(--diag-ring,none)}
.product .canvas-host .role-actions {--diag-ring:none}
.product .canvas-host .sysml-block.selected {background:var(--selection-bg)}
.product .canvas-host .role-shape {stroke-width:var(--diag-node-width,1.5)}
.product .canvas-host .role-shape .solid {vector-effect:non-scaling-stroke}
.product .canvas-host .role-shape :is(.solid,polygon) {filter:var(--diag-halo,none)}
.product .replay .fc-node.is-selected .fc-node__body {filter:var(--diag-halo)}
.product .replay .fc-node:not(.is-selected,:focus-visible) .fc-node__body {
  stroke-width:var(--diag-node-width,1.5);filter:var(--diag-halo,none)
}
.product :is(.canvas-host,.replay) :is(.fc-edge,.fc-foreground-edge):not(.is-selected,.fc-edge--data) .fc-edge__line {
  stroke:var(--diag-wire,var(--fc-muted));
  stroke-width:var(--diag-weight,1.7);
  stroke-dasharray:var(--diag-dashes,none);
}
.product .replay :is(.fc-edge,.fc-foreground-edge)[data-trace=passed]:not(.is-selected) .fc-edge__line {
  stroke:var(--diag-down);stroke-width:var(--diag-weight,2.3)
}
.product .replay :is(.fc-edge,.fc-foreground-edge)[data-trace=skipped]:not(.is-selected) .fc-edge__line {
  stroke:var(--muted);stroke-dasharray:4 4
}
.product .replay :is(.fc-edge,.fc-foreground-edge)[data-trace=skipped]:not(.is-selected),
.product .replay .fc-node[data-skipped]:not(.is-selected) {opacity:.5!important}
.product .replay .fc-status--waiting {--fc-status-color:#ae6500}
.product[data-theme=dark] .replay .fc-status--waiting {--fc-status-color:#ffc65c}
@keyframes diag-status-pulse {50% {filter:drop-shadow(0 0 3px var(--fc-status-color))}}
@media (prefers-reduced-motion:no-preference) {
  .product :is(.canvas-host,.replay) .fc-edge__line {animation:var(--diag-motion,none)}
  .product .replay :is(.fc-status--waiting,.fc-status--running) {animation:diag-status-pulse 2.2s ease-in-out infinite}
}
</style>
<style scoped>
.flow-focus,.neighbors {display:flex;align-items:center;min-width:0;gap:10px;white-space:nowrap}
.flow-focus {flex:none;min-height:36px;padding:3px 12px;background:var(--surface);border-top:1px solid var(--line);color:var(--muted);font-size:12px}
.neighbors {overflow-x:auto;flex:1;scrollbar-width:thin}
.flow-focus button,.current {max-width:170px;overflow:hidden;text-overflow:ellipsis;flex:none}
.current {color:var(--text);max-width:22%;font-size:13px}
.key {display:flex;gap:6px;align-items:center;flex:none;font-weight:600}
.key::before {content:'';width:8px;height:8px;background:currentColor;border-radius:2px}
.up {color:var(--diag-up)}
.down {color:var(--diag-down)}
.flow-focus button {cursor:pointer;background:transparent;color:var(--text);font:inherit;border:0;padding:4px}
.flow-focus .clear {color:var(--muted)}
.flow-focus button:hover,.flow-focus button:focus-visible {background:var(--selection-bg);color:var(--brand);text-decoration:underline}
.flow-focus .grow {overflow:hidden;text-overflow:ellipsis}
.routing {display:flex;flex:none;border:1px solid var(--line);background:var(--soft)}
.routing button {display:flex;align-items:center;gap:5px;padding:4px 8px;color:var(--muted)}
.routing button+button {border-left:1px solid var(--line)}
.routing button[aria-pressed=true] {background:var(--selection-bg);color:var(--brand);box-shadow:inset 0 -2px var(--brand);font-weight:600}
.routing svg {width:18px;height:14px;fill:none;stroke:currentColor;stroke-width:1.7;stroke-linecap:round;stroke-linejoin:round}
</style>
