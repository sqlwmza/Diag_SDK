<script setup lang="ts">
import {computed,ref,shallowRef,watch} from 'vue'
import {DsButton,DsDialog} from '@mbse/studio-vue'
import {FlowCanvas} from '@mbse/flow-canvas-vue'
import {savePackage,api,caption,clone,config,download,fail,modes,type Release,type Trace,type Visit} from './domain'
import {ask,edgeRouting} from './ui'
import VisitEvidence from './VisitEvidence.vue'
import FlowFocus from './FlowFocus.vue'
import {stripes} from './nodeStripes'
import {runHistory} from './runHistory'
import {useRunEvents} from './runEvents'
import Parameters from './Parameters.vue'
const props=defineProps<{initial:Trace;release:Release}>()
const run=shallowRef(props.initial)
const visits=computed(()=>run.value.Visits||[])
const graph=clone(props.release.Process.graph)
const target=(id:string)=>graph.nodes.find(n=>n.id===id)
// Keep decision text at the SDK ports, away from shared edge midpoints.
for(const edge of graph.edges){
  if(['yes','no'].includes(edge.sourcePort||'')&&['是','否'].includes(edge.label||''))edge.label=''
}
const history=computed(()=>runHistory(visits.value,graph))
const canvas=ref<{centerOn:(id:string)=>void}>()
const tab=ref('到访记录'),branch=ref('')
const leaf=computed(()=>history.value.leaves.find(v=>v.ID===branch.value)||history.value.leaves.at(-1))
const records=computed(()=>tab.value==='待办'?history.value.tasks:
  tab.value==='诊断路径'?history.value.path(leaf.value?.ID||''):visits.value)
const choicesText:Record<string,string>={finish:'结束',continue:'继续排查',yes:'是',no:'否',default:'默认',serial:'自动串行',parallel:'自动并行'}
const actionText:Record<string,string>={choice:'分类选择',action:'确认完成',decision:'人工判断',parameters:'提交现场参数',failure:'结束异常分支',after_success:'解决后选择',rollback:'回退',switch:'转自动',stop:'终止诊断'}
const choiceText=(s:string)=>choicesText[s]||target(s)?.title||'—'
const switching=ref(''),limit=ref(2),direction=ref('')
const invalidLimit=computed(()=>switching.value==='parallel'&&(!Number.isInteger(limit.value)||limit.value<1||limit.value>64))
const focus=ref(''),error=ref(''),reason=ref(''),busy=ref(false),back=ref(false)
const sync=useRunEvents(run,busy)
const failureNames={route:'排查失败',execution:'执行报错'}
function failure(v:Visit){
  if(!['failure','failed','cancelled'].includes(v.Status))return
  if(v.Reason?.startsWith('route/'))return 'route'
  if(v.Reason?.startsWith('execution/')||v.Status==='failure')return 'execution'
}
function detail(v:Visit){
  if(failure(v)==='route')return '无匹配分支，本分支已自然结束。'
  if(failure(v)==='execution'){
    if(v.Reason==='execution/interrupted')return '接口执行中断'
    const parts=v.Reason?.split(' · ').slice(1)||[]
    if(parts[0]===v.Node)parts.shift()
    return parts.join(' · ')||'接口调用异常'
  }
  return v.Reason
}
const problems=computed(()=>visits.value.filter(v=>v.Current&&failure(v)))
const incident=computed(()=>problems.value.find(v=>v.Task)||problems.value.at(-1))
const selected=computed(()=>visits.value.find(v=>v.ID===focus.value)||visits.value.find(v=>v.Task)||(run.value.Status==='failed'&&incident.value)||visits.value.at(-1))
// 清除画布选区或查看未到访节点时，保留正在填写的待办。
const canvasPick=ref<string|null>(null)
const picked=computed(()=>canvasPick.value??selected.value?.Node)
const preview=computed(()=>canvasPick.value&&!history.value.byNode.has(canvasPick.value)?target(canvasPick.value):undefined)
const pickedIds=computed(()=>picked.value?[picked.value]:[])
watch(()=>[selected.value?.ID,selected.value?.Task,selected.value?.Current,run.value.Generation].join('/'),()=>{
  reason.value=''
  back.value=false
  direction.value=''
},{flush:'sync'})
watch(()=>history.value.tasks[0]?.Task,()=>{switching.value=''})
const sameNode=computed(()=>history.value.byNode.get(selected.value?.Node||'')||[])
// 查看记录独立于待办选区，实时快照更新时仍按到访 ID 读取。
const recordId=ref('')
const record=computed(()=>history.value.byId.get(recordId.value))
const recordVisits=computed(()=>record.value&&record.value.Kind!=='rollback'
  ?history.value.byNode.get(record.value.Node)?.slice().reverse()||[]:[])
const operations=computed(()=>run.value.Actions?.filter(a=>a.Visit===recordId.value)||[])
function inspect(v?:Visit){
  if(v)recordId.value=v.ID
}
function inspectNode(id:string){
  inspect(history.value.byNode.get(id)?.at(-1))
}
function showTask(id:string){
  if(busy.value)return
  tab.value='待办'
  locate(history.value.byNode.get(id)?.find(v=>v.Current&&v.Task))
}
const node=computed(()=>target(selected.value?.Node||''))
const data=computed(()=>config(node.value))
const params=ref<InstanceType<typeof Parameters>>()
const choices=computed(()=>{
  const v=selected.value
  if(!v)return []
  const mode=back.value?v.Kind:v.Status
  const actions:Record<string,string[]>={
    decision:['是','否'],investigation:['是','否'],after_success:['结束本轮','继续排查'],failure:['结束分支'],parameters:['提交现场参数']
  }
  if(['choice','category'].includes(mode))
    return graph.edges.filter(e=>e.source===v.Node).map(e=>({key:e.target,label:target(e.target)?.title}))
  const keys:Record<string,string[]>={decision:['yes','no'],investigation:['yes','no'],after_success:['finish','continue'],failure:['finish']}
  return (actions[mode]||[back.value?'从此处继续':'确认完成']).map((label,i)=>({label,key:keys[mode]?.[i]||'default'}))
    .filter(c=>!back.value||graph.edges.some(e=>e.source===v.Node&&e.sourcePort===c.key))
})
function select(v?:Visit){
  if(busy.value)return
  canvasPick.value=null
  if(v?.ID&&v.ID===selected.value?.ID&&!back.value)return
  focus.value=v?.ID||'';back.value=false;reason.value='';error.value='';direction.value=''
}
function locate(v?:Visit){
  if(!v||busy.value)return
  select(v)
  canvas.value?.centerOn(v.Node)
}
function selectNode(id:string){
  if(busy.value)return
  const all=history.value.byNode.get(id)
  if(!all){canvasPick.value=id;return}
  const todo=all.find(v=>v.Current&&v.Task)
  if(todo)tab.value='待办'
  select(todo||all.filter(v=>v.Current).at(-1)||all.at(-1))
}
function jump(id:string){
  if(busy.value)return
  selectNode(id)
  canvas.value?.centerOn(id)
}
function rollbackTo(id:string){
  const v=history.value.byId.get(id)
  if(!v||busy.value||!canReturn(v))return
  locate(v)
  back.value=true
  reason.value=''
}
async function send(action:string,choice='',mode=''){
  if(busy.value||action==='answer'&&params.value?.blocked||action==='switch'&&invalidLimit.value)return
  const v=selected.value
  if(!v&&action!=='stop')return
  if(action==='stop'&&await ask({title:'终止诊断',message:'确定终止本次诊断？当前待办将失效。',danger:true})===null)return
  if(action==='rollback'){
    if(!reason.value.trim()){error.value='请填写回退原因';return}
    if(await ask({title:'确认回退',message:'回退到「'+v!.Title+'」，出口为「'+choiceText(choice)+'」。其他路径和待办将失效，已执行的设备操作不会撤销。',danger:true,ok:'确认回退'})===null)return
    if(v?.ID!==selected.value?.ID||!back.value)return
  }
  busy.value=true
  try{
    run.value=await api<Trace>('runs/'+run.value.ID,{action,mode,limit:mode==='parallel'?limit.value:1,task:v?.Task,target:v?.ID,choice,reason:reason.value,values:action==='answer'?params.value?.values():undefined})
    focus.value='';reason.value='';direction.value='';error.value='';back.value=false
    if(tab.value==='待办'&&!history.value.tasks.length)tab.value='到访记录'
  }catch(e){error.value=fail(e)}
  finally{busy.value=false;switching.value=''}
}
function canReturn(v:Visit){
  return v.Current&&v.Status==='done'&&!['start','escalation','problemSolved'].includes(v.Kind)&&graph.edges.some(e=>e.source===v.Node)
}
const targets=computed(()=>visits.value.filter(canReturn).reverse())
const previous=computed(()=>visits.value.slice(0,visits.value.indexOf(selected.value!)).reverse().find(canReturn))
const guidance=computed(()=>{
  if(!selected.value?.Task)return '此到访已结束，无需答复。'
  return previous.value?'接口异常，已挂起。请选择有效到访回退，或结束分支。':'接口异常，已挂起。此前无可回退到访，请结束分支。'
})
const problem=computed(()=>selected.value&&failure(selected.value))
</script>
<template>
  <div class="instance">
    <div class="tools">
      <a :href="'#design/'+run.Flow+'/versions'" class="link" title="查看流程的发布版本" target="_blank" rel="noopener noreferrer"><b>{{run.Name}} ↗</b></a>
      <span class="chip">v{{release.Number}}</span><span>{{modes[run.Mode]}}</span>
      <span v-if="!incident||run.Status!=='failed'" class="chip">{{caption(run.Status)}}</span>
      <button v-if="incident" class="incident" :class="failure(incident)" @click="locate(incident)">{{failureNames[failure(incident)!]}} · {{incident.Task?'待人工处理':incident.Status==='cancelled'?'已取消':'分支结束'}}</button>
      <small class="sync" role="status">{{sync}}</small><small>代次 {{run.Generation}} · 并发 {{run.Peak}} / {{run.Limit}}</small>
      <span class="grow"/>
      <template v-if="run.Status==='waiting'&&run.Mode==='manual'&&history.tasks[0]?.Status!=='failure'">
        <DsButton :disabled="busy" @click="switching='serial'">转自动串行</DsButton>
        <DsButton :disabled="busy" @click="switching='parallel'">转自动并行</DsButton>
      </template>
      <DsButton v-if="run.Mode!=='manual'" @click="savePackage('code',run.ID).catch(e=>error=fail(e))">离线包</DsButton>
      <DsButton @click="download(run.Name+'-记录',run)">导出记录</DsButton>
      <DsButton v-if="['running','waiting'].includes(run.Status)" :disabled="busy" @click="send('stop')">终止</DsButton>
    </div>
    <section class="replay">
      <div class="replay-canvas">
        <FlowCanvas ref="canvas" :graph="history.graph" readonly show-exit-labels raise-selection-edges reveal-selection :edge-routing="edgeRouting" :selected-node-ids="pickedIds" :edge-trace="history.trace" :skipped-nodes="history.skipped"
          @node-double-click="n=>inspectNode(n.id)" @update:selected-node-ids="ids=>selectNode(ids.at(-1)||'')">
          <template #relations>
            <!-- 在原有 SVG 卡片填充内绘制 6px 实色带，不改变边框、图标或端口。 -->
            <defs>
              <linearGradient v-for="([day,night],kind) in stripes" :key="kind" :id="'diag-stripe-'+kind"
                gradientUnits="userSpaceOnUse" x1="1" x2="13" y1="0" y2="0">
                <stop offset="50%" :stop-color="day" :style="{'--stripe-night':night}"/>
                <stop offset="50%" stop-color="var(--fc-surface)"/>
              </linearGradient>
            </defs>
            <g v-for="a in history.actions" :key="a.id" :transform="'translate('+a.x+' '+a.y+')'">
              <g class="record-action" :class="{expired:history.skipped.has(a.id)}" role="button" tabindex="0"
                :transform="a.pending?'translate(-33 0)':undefined"
                :aria-label="a.title+' · 查看执行记录 '+a.count" @pointerdown.stop @click.stop="inspectNode(a.id)"
                @keydown.enter.stop.prevent="inspectNode(a.id)" @keydown.space.stop.prevent="inspectNode(a.id)">
                <title>{{a.title}} · 查看执行记录{{history.skipped.has(a.id)?'（已失效）':''}}</title>
                <rect x="-31" y="-12" width="62" height="24" rx="4"/>
                <text y="5" text-anchor="middle">记录 {{a.count}}</text>
              </g>
              <g v-if="a.pending" class="record-action task" role="button" tabindex="0" transform="translate(33 0)"
                :aria-label="a.title+' · 处理待办 '+a.pending" @pointerdown.stop @click.stop="showTask(a.id)"
                @keydown.enter.stop.prevent="showTask(a.id)" @keydown.space.stop.prevent="showTask(a.id)">
                <title>处理「{{a.title}}」的待办</title>
                <rect x="-31" y="-12" width="62" height="24" rx="4"/>
                <text y="5" text-anchor="middle">处理 {{a.pending}}</text>
              </g>
            </g>
          </template>
        </FlowCanvas>
        <FlowFocus replay :graph="graph" :selection="pickedIds" @jump="jump" @clear="selectNode('')"/>
      </div>
      <div class="records">
        <div class="line overview">
          <div class="segmented">
            <button v-for="t in ['到访记录','待办','诊断路径','人工操作']" :key="t" :aria-pressed="tab===t" @click="tab=t">{{t}}{{t==='待办'?' '+history.tasks.length:''}}</button>
          </div>
          <button v-if="history.running.length" class="link" @click="locate(history.running[0])">定位运行中 · {{history.running.length}}</button>
          <small v-if="history.skipped.size">淡色表示已失效</small>
          <span class="grow"/>
          <progress :max="graph.nodes.length||1" :value="history.completed" aria-label="已完成节点数"/>
          <small title="按有效到访去重，未经过的分支也计入节点总数">已完成节点 {{history.completed}} / {{graph.nodes.length}}</small>
        </div>
        <div v-if="tab==='诊断路径'" class="line overview">
          <label>按实际到访查看路径
            <select :value="leaf?.ID" @change="branch=($event.target as HTMLSelectElement).value;locate(history.byId.get(branch))">
              <option v-for="(v,i) in history.leaves" :key="v.ID" :value="v.ID">{{i+1}} · {{v.Title}} · {{caption(v.Status)}}</option>
            </select>
          </label>
          <small>共 {{history.leaves.length}} 条 · 失败 {{history.leaves.filter(v=>v.Status==='failed').length}} 条</small>
        </div>
        <div class="log">
        <template v-if="tab==='人工操作'">
          <table v-if="run.Actions?.length">
            <thead><tr><th>时间</th><th>节点</th><th>执行方式</th><th>操作</th><th>选择</th></tr></thead>
            <tbody><tr v-for="(a,i) in run.Actions" :key="i" @click="locate(history.byId.get(a.Visit))">
              <td>{{a.At}}</td><td><button v-if="a.Visit" class="link">{{history.byId.get(a.Visit)?.Title}}</button><span v-else>全流程</span></td><td>{{modes[a.Mode]}}</td><td>{{actionText[a.Action]||a.Action}}</td><td>{{choiceText(a.Choice)}}</td>
            </tr></tbody>
          </table>
          <p v-else>尚无独立的人工操作记录。旧记录可在到访表中查看。</p>
        </template>
        <table v-else-if="records.length">
          <thead><tr><th>到访</th><th>节点</th><th>状态</th><th>出口</th><th>复核记录</th><th>执行方式</th><th>时间</th></tr></thead>
          <tbody><tr v-for="v in records" :key="v.ID" :class="{active:!preview&&v.ID===selected?.ID,dim:!v.Current}" @click="locate(v)">
            <td>{{history.ordinal.get(v.ID)}} / G{{v.Generation}}</td><td><button class="link" :title="tab==='待办'?'定位待办':'查看执行记录'" @click.stop="tab==='待办'?locate(v):inspect(v)">{{v.Title}}</button></td>
            <td><span v-if="failure(v)" class="incident" :class="failure(v)">{{failureNames[failure(v)!]}}</span><span v-else-if="v.Current">{{caption(v.Status)}}</span><span v-if="!v.Current">已失效</span></td><td>{{choiceText(v.Route)}}</td>
            <td class="comment">{{detail(v)}}</td><td>{{modes[v.Mode]}}</td><td :title="v.Started">{{v.Started.slice(11)}}</td>
          </tr></tbody>
        </table>
        <p v-else>{{tab==='待办'?'当前没有待办。':'尚无到访记录。'}}</p>
        </div>
        <div class="line overview"><small>启动 {{run.Started}}</small><small v-if="run.Ended">结束 {{run.Ended}}</small><small v-else-if="run.Updated">快照 {{run.Updated}}</small><small v-if="run.Initiator">发起会话 {{run.Initiator}}</small></div>
      </div>
    </section>
    <aside v-if="preview" class="inspector scroll stack">
      <small>当前没有到访记录</small>
      <h2>{{preview.title}}</h2>
      <div v-for="f in release.Process.fields[preview.id]?.filter(f=>f.value)" :key="f.key"><small>{{f.label}}</small><div>{{f.value}}</div></div>
      <DsButton v-if="selected" @click="locate(selected)">返回「{{selected.Title}}」</DsButton>
    </aside>
    <aside class="inspector scroll stack" v-if="!selected" v-show="!preview"><h3>{{caption(run.Status)}}</h3><p :class="{bad:run.Status!=='running'}">{{run.Note||error||'正在准备目标业务接口…'}}</p></aside>
    <aside class="inspector scroll stack" v-else v-show="!preview" :key="selected.ID">
      <small>到访 #{{visits.indexOf(selected)+1}} · {{!selected.Current?'历史记录':problem?failureNames[problem]:caption(selected.Status)}}</small>
      <div class="line"><h2 class="grow">{{selected.Title}}</h2><button class="link" @click="inspect(selected)">执行记录</button></div>
      <small>{{selected.Started}} · {{modes[selected.Mode]}}</small>
      <small v-if="selected.Ended">结束 {{selected.Ended}}</small>
      <label v-if="sameNode.length>1">同节点到访 · {{sameNode.length}} 次
        <select :value="selected.ID" @change="locate(history.byId.get(($event.target as HTMLSelectElement).value))">
          <option v-for="v in sameNode" :key="v.ID" :value="v.ID">#{{history.ordinal.get(v.ID)}} · {{v.Started}} · {{v.Current?caption(v.Status):'已失效'}}</option>
        </select>
      </label>
      <div v-if="problem" class="incident explanation" :class="problem">
        <strong>{{failureNames[problem]}}</strong>
        <div>{{detail(selected)}}</div>
        <div v-if="problem==='execution'">{{guidance}}</div>
      </div>
      <VisitEvidence :selected="selected" :run="run" :release="release">
      <b v-if="selected.Reason&&!problem">{{selected.Reason}}</b>
      <template v-if="(selected.Task||back)&&run.Status==='waiting'">
        <h3>{{back?'回退并重选后继':problem?'人工处理':caption(selected.Status)}}</h3>
        <Parameters v-if="selected.Status==='parameters'" ref="params" :params="data.runtimeInputs||[]"/>
        <textarea v-if="back||!problem" v-model="reason" rows="3" :placeholder="back?'回退原因（必填）':selected.Status==='decision'?'判断依据（必填）':'补充记录'"/>
        <DsButton v-if="problem==='execution'&&previous" :disabled="busy" @click="rollbackTo(previous.ID)">回退至「{{previous.Title}}」</DsButton>
        <p v-if="back" class="bad">其他路径和待办将失效，已执行的设备操作不会撤销。</p>
        <template v-if="!back&&selected.Status==='choice'">
          <label class="line" v-for="(c,i) in choices" :key="c.key"><input type="radio" name="direction" v-model="direction" :value="c.key" :disabled="busy"/>{{i+1}} · {{c.label}}</label>
          <DsButton variant="primary" :disabled="busy||!direction" @click="send('answer',direction)">确认方向</DsButton>
        </template>
        <template v-else>
          <DsButton v-for="c in choices" variant="primary" :key="c.key" :disabled="busy||params?.blocked||back&&!reason.trim()" @click="send(back?'rollback':'answer',c.key)">{{c.label}}</DsButton>
        </template>
        <DsButton v-if="back" @click="back=false">取消回退</DsButton>
      </template>
      <template v-else-if="run.Status==='waiting'">
        <DsButton v-if="canReturn(selected)" @click="rollbackTo(selected.ID)">回退到本次到访</DsButton>
        <DsButton @click="locate(history.tasks[0]);tab='待办'">返回待办</DsButton>
      </template>
      <label v-if="run.Status==='waiting'&&targets.length&&!back">选择回退目标
        <select :disabled="busy" value="" @change="rollbackTo(($event.target as HTMLSelectElement).value)">
          <option disabled value="">选择已完成的有效到访</option>
          <option v-for="v in targets" :key="v.ID" :value="v.ID">#{{history.ordinal.get(v.ID)}} · {{v.Title}} · {{v.Started.slice(11)}}</option>
        </select>
      </label>
      <p v-if="error||run.Note" class="bad">{{error||run.Note}}</p>
      </VisitEvidence>
    </aside>
    <DsDialog v-if="record" open :title="'执行记录 · '+record.Title" width="680px" @close="recordId=''">
      <section class="dialog stack record-detail">
        <label v-if="recordVisits.length>1">同节点到访 · {{recordVisits.length}} 次
          <select v-model="recordId">
            <option v-for="v in recordVisits" :value="v.ID" :key="v.ID">#{{history.ordinal.get(v.ID)}} · 第 {{v.Generation}} 代 · {{v.Started}} · {{v.Current?caption(v.Status):'已失效'}}</option>
          </select>
        </label>
        <div class="line wrap">
          <strong>{{failure(record)?failureNames[failure(record)!]:caption(record.Status)}}</strong>
          <strong v-if="!record.Current" class="bad">已失效</strong>
          <span>到访 #{{history.ordinal.get(record.ID)}} · 第 {{record.Generation}} 代 · {{modes[record.Mode]}}</span>
          <span v-if="record.Route" class="chip">出口 · {{choiceText(record.Route)}}</span>
        </div>
        <small>开始 {{record.Started}}<template v-if="record.Ended">　结束 {{record.Ended}}</template></small>
        <p v-if="detail(record)||record.Result?.reason" :class="{bad:failure(record)}">{{detail(record)||record.Result?.reason}}</p>
        <div v-if="operations.length">
          <h3>人工操作</h3>
          <div v-for="(a,i) in operations" :key="i">{{a.At}} · {{actionText[a.Action]||a.Action}}<template v-if="a.Choice"> · {{choiceText(a.Choice)}}</template></div>
        </div>
        <VisitEvidence :key="record.ID" :selected="record" :run="run" :release="release"/>
      </section>
    </DsDialog>
    <DsDialog v-if="switching" open title="转为自动诊断" @close="switching=''">
      <section class="dialog stack">
        <p>切换后不能恢复手动模式。将执行开始节点的业务接口，并从「{{history.tasks[0]?.Title}}」重新执行。此前完成的节点不会逐一重跑。</p>
        <label>执行方式<select v-model="switching"><option value="serial">自动串行</option><option value="parallel">自动并行</option></select></label>
        <label v-if="switching==='parallel'">并发上限（1 至 64）<input v-model.number="limit" type="number" min="1" max="64"/></label>
        <div class="line"><DsButton @click="switching=''">取消</DsButton><DsButton variant="primary" :disabled="busy||invalidLimit" @click="send('switch','',switching)">确认切换</DsButton></div>
      </section>
    </DsDialog>
  </div>
</template>
<style scoped>
[data-theme=dark] .replay stop:first-child {stop-color:var(--stripe-night)}
.instance {--route:#865000;--execution:#ad2525}
[data-theme=dark] .instance {--route:#f3bc62;--execution:#ff9999}
.incident {padding:2px 6px;font:inherit;font-weight:600;white-space:nowrap;background:var(--surface);border:1px solid currentColor}
button.incident {cursor:pointer}
.route {color:var(--route)}
.execution {color:var(--execution)}
.explanation {white-space:normal;line-height:1.6;font-weight:400;padding:8px 10px;border-left-width:3px}
.comment {max-width:320px;overflow-wrap:anywhere}
.replay {--ink-secondary:var(--text);--bg-panel:var(--bg);min-height:0;min-width:0;grid-template-columns:minmax(0,1fr)}
.replay-canvas {display:flex;flex-direction:column;min-height:0;min-width:0;overflow:hidden}
.replay-canvas :deep(.fc-canvas) {min-height:0;flex:1}
.records {display:flex;flex-direction:column;min-height:0}
.records .log {flex:1;padding:0}
.records p {margin:10px;color:var(--muted)}
.overview {padding:4px 10px;border-top:1px solid var(--line);white-space:nowrap;overflow:auto;flex:none}
.overview select {max-width:280px;background:var(--surface);color:var(--text);border:1px solid var(--line)}
.overview progress {width:76px;accent-color:var(--brand)}
.overview small {color:var(--muted)}
.record-detail :deep(.line) {justify-content:flex-start}
.record-detail :deep(h3) {margin:0 0 6px;font-size:13px;color:var(--brand);border-bottom:1px solid var(--line);padding-bottom:5px}
.record-action {color:var(--brand);cursor:pointer}
.record-action.expired {color:var(--muted)}
.record-action.task {color:var(--route)}
.record-action rect {fill:var(--surface);stroke:currentColor;stroke-opacity:.45}
.record-action text {fill:currentColor;font-size:14px;font-weight:600;pointer-events:none}
.record-action:hover rect,.record-action:focus-visible rect {fill:var(--selection-bg);stroke-opacity:1;stroke-width:2}
.replay :deep(.fc-port text) {font-size:14px!important}
.replay :deep(.fc-port[data-fc-port="no"] text) {transform:translateY(26px)}
</style>
