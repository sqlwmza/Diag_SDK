<script setup lang="ts">
import { nextTick,computed, provide, ref, onBeforeUnmount, onMounted, watch, shallowRef } from 'vue'
import { WorkbenchShell, createCoreContribution, createStudioStore, DsInput, DsButton, StudioFieldControl,
  type StudioStore, type StudioDraft, type WorkbenchContribution } from '@mbse/studio-vue'
import { api, clone, config, decl, download, fail, assetURL, rootOf, token,
  type Flow, type Catalog, type Issue, type Config } from './domain'
import {usePalette} from './palette'
import Slots from './Slots.vue'
import FileUpload from './FileUpload.vue'
import AssetPreview from './AssetPreview.vue'
import FlowFocus from './FlowFocus.vue'
import Access from './Access.vue'
import {ask,edgeRouting,uploadCount,type Directory} from './ui'
import Launch from './Launch.vue'

const props = defineProps<{initial:Flow;catalog:Catalog;theme:'light'|'dark';versions?:boolean;version?:string}>()
const emit = defineEmits<{changed:[boolean];reopen:[Flow];run:[string]}>()
const flow = shallowRef(props.initial)
const types = props.catalog.profile.types
const typesByKind = computed(()=>new Map(types.map(t=>[t.key,t])))
const {editorTypes}=createCoreContribution()
const contributions:WorkbenchContribution[]=[{id:'diag',editorTypes:editorTypes?.filter(t=>t.type==='flow')}]
const busy=ref(false), message=ref(''), error=ref(''), note=ref(''), server=ref<Issue[]>([])
const pane=ref(props.versions?'版本':'节点')
const uploads=ref(0)
provide(uploadCount,uploads)
const collapsed=ref(false)
const widthKey='diag.inspector.width'
const width=ref(Number(localStorage.getItem(widthKey))||0)
const minWidth=computed(()=>pane.value==='接入'?365:264)
const columns=computed(()=>collapsed.value?'minmax(0,1fr) 0px':width.value?
  'minmax(0,1fr) clamp('+minWidth.value+'px,'+width.value+'px,55vw)':undefined)
function resize(px:number){
  width.value=Math.max(minWidth.value,Math.min(Math.round(px),Math.floor(window.innerWidth*.55)))
}
function nudge(delta:number){
  resize((inspector.value?.offsetWidth||minWidth.value)+delta)
  rememberWidth()
}
function rememberWidth(){if(width.value)localStorage.setItem(widthKey,String(width.value))}
function resetWidth(){width.value=0;localStorage.removeItem(widthKey)}
function drag(e:PointerEvent){
  if((e.currentTarget as HTMLElement).hasPointerCapture(e.pointerId)&&inspector.value)
    resize(inspector.value.getBoundingClientRect().right-e.clientX)
}
function show(tab:string){
  collapsed.value=false
  pane.value=tab
}
const directory=shallowRef<Directory[]>([])
const blocked=ref(false)
const foreign=computed(()=>!!flow.value.Owner&&!flow.value.Mine)
const locked=computed(()=>blocked.value||foreign.value)
const admin=ref(!!token('admin'))
const base=(flow.value.Mine&&flow.value.Working) || flow.value.Shared || flow.value.Head
const endpoint='flows/'+flow.value.ID
async function change(action:string, body:Record<string,unknown>={}){
  const result=await api<Flow|{issues:Issue[]}>(endpoint+'/'+action,{stamp:flow.value.Stamp,...body},action.startsWith('admin/')?'admin':undefined,action==='working'?'PUT':'POST')
  if('issues' in result){
    server.value=result.issues
    show('检查')
    throw Error('请先处理模型问题，未完成时可选择“保存并解锁”')
  }
  flow.value=result
}
let queue:Promise<void>=Promise.resolve()
let pending=0, disposed=false, autoTimer=0, pollTimer=0
function serialize(fn:()=>Promise<void>){
  ++pending
  const next=queue.then(async()=>{
    if(disposed)return
    try{await fn()}catch(e){
      if(/冲突|持有|已检出|工作副本/.test(fail(e))){
        const fresh=await api<Flow>(endpoint)
        if(fresh.Stamp!==flow.value.Stamp){flow.value=fresh;blocked.value=true}
      }
      throw e
    }
  }).finally(()=>{--pending})
  queue=next.catch(()=>{})
  return next
}
async function checkout(){
  if(locked.value)throw Error('当前流程只读，请刷新后继续')
  if(!flow.value.Mine)await change('checkout')
}
async function sync(){
  if(pending||busy.value||disposed||blocked.value||uploads.value)return
  const stamp=flow.value.Stamp
  try{
    const latest=await api<Flow>(endpoint)
    if(disposed||pending||busy.value||uploads.value||flow.value.Stamp!==stamp)return
    if(latest.Stamp===stamp&&!!latest.Mine===!!flow.value.Mine)return
    if(dirty.value){
      blocked.value=true
      flow.value=latest
      error.value='持锁状态已变化，请先导出本地副本再重新载入'
      return
    }
    // 同一用户的其他窗口也能暂存。切换工作副本时必须连同画布一起载入，防止旧内容覆盖新修订。
    if(latest.Mine||flow.value.Mine||!latest.Owner||JSON.stringify(latest.Shared)!==JSON.stringify(flow.value.Shared)){
      emit('reopen',latest)
    }else flow.value=latest
  }catch(e){error.value=fail(e)}
}
async function reopen(){
  if(dirty.value&&await ask({title:'重新载入',message:'放弃本地未暂存修改并读取最新记录？'})===null)return
  emit('reopen',await api<Flow>(endpoint))
}
const native=createStudioStore({
  projectId:flow.value.ID,projectName:base.graph.name,revisionId:flow.value.Stamp,processes:[base],
  initialSelection:base.graph.nodes[0]?.id,definitions:types.map(decl),policy:props.catalog.profile.policy,
  modelingOnly:true,readonly:locked.value,
  saveDraft:async draft=>{
    try{
      await serialize(async()=>{await checkout();await change('working',{draft})})
      if(!message.value)message.value='已保存工作副本'
      error.value=''
      return 'saved'
    }catch(e){error.value=fail(e);return 'conflict'}
  }
})
const {activeProcess:proc,selectedNode:node,dirty,canUndo,canRedo}=native
watch(locked,v=>native.readonly.value=v,{flush:'sync'})
const multi=(id?:string)=>types.find(t=>t.key===proc.value.graph.nodes.find(n=>n.id===id)?.kind)?.multiple
const selectedType = computed(()=>node.value && typesByKind.value.get(node.value.kind))
const diagnostics=computed(()=>{
  const findings=native.diagnostics.value.filter(d=>!(d.code==='duplicate_exit' && multi(d.nodeId)))
  for(const item of server.value) if(!findings.some(d=>d.nodeId===item.nodeId && (d.message===item.message ||
    (item.code==='required'&&d.message.includes(item.message.slice(3))&&d.message.includes('请填写')))))
    findings.push({...item,level:'error'})
  return findings
})
const focusSlot=ref(''),slotKey=ref(0)
function openSlot(target:string){
  focusSlot.value=target
  slotKey.value++
  show('接入')
  nextTick(()=>{
    const [role,index]=target.split(':')
    const card=inspector.value?.querySelectorAll<HTMLElement>('[data-slot="'+role+'"]')[Number(index||0)]
    card?.scrollIntoView({block:'nearest'})
  })
}
const inspector=ref<HTMLElement>()
const {allDefinitions,quickInsertFilter,insertDefinition,summary,describe}=usePalette(native,types,directory,(info,target)=>{
  nextTick(()=>{
    if(disposed)return
    message.value=info
    if(target)openSlot(target)
    else if(target==='')pane.value='节点'
  })
})
// 在工作台编辑入口保护唯一开始节点，多选粘贴仍保留其余节点和内部连线。
const mutateProcess:StudioStore['mutateProcess']=(id,edit,label)=>native.mutateProcess(id,p=>{
  const starts=p.graph.nodes.filter(n=>n.kind==='start')
  if(starts.length!==1){edit(p);return}
  const start=starts[0],fields=p.fields[start.id],edges=p.graph.edges
  const index=p.graph.nodes.indexOf(start)
  edit(p)
  if(!p.graph.nodes.some(n=>n.id===start.id)){
    p.graph.nodes.splice(index,0,start)
    p.fields[start.id]=fields
    const kept=new Set(p.graph.nodes.map(n=>n.id))
    p.graph.edges=edges.filter(e=>kept.has(e.source)&&kept.has(e.target))
    nextTick(()=>{message.value='已保留唯一的开始节点'})
  }
  const extra=new Set(p.graph.nodes.filter(n=>n.kind==='start'&&n.id!==start.id).map(n=>n.id))
  if(extra.size){
    p.graph.nodes=p.graph.nodes.filter(n=>!extra.has(n.id))
    p.graph.edges=p.graph.edges.filter(e=>!extra.has(e.source)&&!extra.has(e.target))
    for(const key of extra)delete p.fields[key]
    nextTick(()=>{message.value='已跳过重复的开始节点'})
  }
},label)
const store:StudioStore={...native,diagnostics,allDefinitions,insertDefinition,mutateProcess,
  selectNodes:ids=>native.selectNodes(ids.filter(id=>proc.value.graph.nodes.some(n=>n.id===id)))}
native.sidebarOpen.value=false
native.dockOpen.value=false
const incoming=computed(()=>proc.value.graph.edges.filter(e=>e.target===node.value?.id))
const branchName=(port?:string)=>port==='yes'?'是':port==='no'?'否':'默认'
const groups=computed(()=>{
  const edges=proc.value.graph.edges.filter(e=>e.source===node.value?.id)
  return [...new Set(edges.map(e=>e.sourcePort))].map(port=>({
    port,edges:edges.filter(e=>e.sourcePort===port)
  }))
})
const titleOf=(id:string)=>proc.value.graph.nodes.find(n=>n.id===id)?.title||id
function locate(id:string){
  native.locateNode(proc.value.graph.id,id,{openInspector:false})
  pane.value='节点'
}
const fields=computed(()=>proc.value.fields[node.value?.id||'']||[])
const cfg=computed(()=>config(node.value))
function update(value:Config){
  if(locked.value)return
  const id=node.value?.id
  native.mutateProcess(proc.value.graph.id,p=>{
    const target=p.graph.nodes.find(n=>n.id===id)
    if(target) target.meta={...target.meta,diag:clone(value)}
  },'编辑诊断配置')
}
function convert(event:Event) {
  const input=event.target as HTMLSelectElement
  const n=node.value,t=typesByKind.value.get(input.value)
  if(!n||!t||n.kind===t.key)return
  input.value=n.kind
  if(n.kind==='start'&&proc.value.graph.nodes.filter(x=>x.kind==='start').length===1)return
  native.mutateProcess(proc.value.graph.id,p=>{
    const current=p.graph.nodes.find(x=>x.id===n.id)!
    const next=clone(decl(t).node!)
    const saved=clone(config(current))
    const values:Record<string,string>={...saved.parked}
    if(saved.detail!=null)values.detail=saved.detail
    for(const f of p.fields[n.id]||[])values[f.key]=String(f.value??'')
    const fields=clone(t.fields)
    for(const f of fields){f.value=values[f.key]??'';delete values[f.key]}
    saved.detail=values.detail
    delete values.detail
    saved.parked=values
    Object.assign(current,{kind:t.key,ports:next.ports,meta:{...next.meta,diag:saved}})
    p.fields[n.id]=fields
  },'变更诊断节点类型')
  input.value=node.value?.kind||n.kind
}
function reorder(edge:string,other?:string){
  if(!other) return
  native.mutateProcess(proc.value.graph.id,p=>{
    const list=p.graph.edges, i=list.findIndex(e=>e.id===edge),j=list.findIndex(e=>e.id===other)
    if(i>=0 && j>=0) [list[i],list[j]]=[list[j],list[i]]
  },'调整排查优先级')
}
function attach(file:{name:string;hash:string}){
  update({...cfg.value,attachments:[...(cfg.value.attachments||[]),file]})
}
let generation=0, timer:number
async function check(draft:StudioDraft,seq:number){
  if(locked.value)return
  await queue
  if(seq!==generation||disposed)return
  try{
    const result=await api<{issues:Issue[]}>(endpoint,{action:'validate',stamp:flow.value.Stamp,draft})
    if(seq===generation) server.value=result.issues||[]
  }catch(e){if(seq===generation&&!pending&&!busy.value) error.value=fail(e)}
}
watch(proc,()=>{
  clearTimeout(timer)
  const seq=++generation
  server.value=[]
  message.value=''
  timer=window.setTimeout(()=>check(native.snapshotDraft(),seq),260)
},{immediate:true,deep:true})
watch(dirty,v=>emit('changed',v))
watch(proc,()=>{
  clearTimeout(autoTimer)
  if(locked.value||disposed)return
  if(!dirty.value&&!flow.value.Mine&&!pending)return
  emit('changed',dirty.value)
  if(!flow.value.Mine&&!pending)void serialize(checkout).catch(e=>error.value=fail(e))
  autoTimer=window.setTimeout(()=>{
    if(!disposed&&!locked.value&&!busy.value&&(dirty.value||flow.value.Mine))void native.save().then(()=>emit('changed',dirty.value))
  },2000)
},{deep:true,flush:'post'})
watch(node,(n,prev)=>{if(n?.id!==prev?.id){focusSlot.value='';if(!launch.value&&pane.value!=='版本')pane.value='节点'}})
const launch=ref(!!props.version)
const version=ref(props.version||'')
function start(versionId=''){
  version.value=versionId
  launch.value=true
}
async function operate(action:string,release=''){
  if(busy.value)return
  if(uploads.value){error.value='请先完成或取消文件上传';return}
  busy.value=true
  error.value=''
  message.value=''
  try{
    clearTimeout(autoTimer)
    if(action.startsWith('admin/')||action==='discard'||action==='checkout'){
      const label=action==='admin/commit'?'管理员代存':action==='admin/discard'?'管理员丢弃':action==='discard'?'放弃工作副本':'检出历史版本'
      if(await ask({title:label,message:label+'将变更当前流程的工作副本，是否继续？',danger:action.includes('discard')})===null)return
      await serialize(()=>change(action,{release}))
      emit('reopen',flow.value)
      return
    }
    if(locked.value)return
    await queue
    if((action==='save'||action==='handoff')&&!dirty.value&&!flow.value.Mine)return
    if(dirty.value||flow.value.Mine){
      if(await native.save()!=='saved'||dirty.value)return
      emit('changed',false)
    }
    if(action==='save')return
    if(action==='handoff'){
      await serialize(()=>change('handoff'))
      clearTimeout(autoTimer)
      message.value='已保存共享草稿 · 已释放编辑锁'
      return
    }
    if(flow.value.Shared&&!flow.value.Mine)await serialize(checkout)
    if(flow.value.Mine){
      await serialize(()=>change('commit'))
      message.value='提交成功 · 已释放编辑锁'
    }
    if(action==='publish'){
      await serialize(()=>change('publish',{note:note.value}))
      note.value=''
      if(!dirty.value&&proc.value.graph.nodes.some(n=>config(n).parked))emit('reopen',flow.value)
      message.value='已发布 v'+flow.value.Releases.length
      pane.value='版本'
    }
  }catch(e){error.value=fail(e)}
  finally{busy.value=false;if(!locked.value&&dirty.value)autoTimer=window.setTimeout(()=>{if(!disposed&&!locked.value&&dirty.value)void native.save()},2000)}
}
function key(e:KeyboardEvent){
  if(document.querySelector('[role=dialog]'))return
  const cmd=e.ctrlKey || e.metaKey
  if((cmd && ['s','k','g'].includes(e.key.toLowerCase()))||['F5','F9','F10'].includes(e.key)||(e.altKey && e.key==='b')){
    e.stopImmediatePropagation()
    e.preventDefault()
    if(cmd && e.key.toLowerCase()==='s'){
      if(document.activeElement instanceof HTMLInputElement)document.activeElement.blur()
      void operate('save')
    }
    if(e.key==='F5'&&flow.value.Releases.length)start()
  }
}
let directorySeq=0,bus:BroadcastChannel|undefined
const directoryError=ref('')
async function refreshDirectory(){
  const seq=++directorySeq
  try{
    const items=await api<Directory[]>('directory')
    if(disposed||seq!==directorySeq)return
    directory.value=items
    directoryError.value=''
  }catch(e){
    if(disposed||seq!==directorySeq)return
    directory.value=[]
    directoryError.value=fail(e)
  }
}
onMounted(()=>{
  void refreshDirectory()
  window.addEventListener('focus',refreshDirectory)
  if(typeof BroadcastChannel!=='undefined'){
    bus=new BroadcastChannel('diag-directory')
    bus.onmessage=refreshDirectory
  }
  pollTimer=window.setInterval(sync,3000)
  native.dockOpen.value=false
  window.addEventListener('keydown',key,true)
})
onBeforeUnmount(()=>{
  bus?.close();window.removeEventListener('focus',refreshDirectory)
  disposed=true;clearTimeout(autoTimer);clearInterval(pollTimer)
  clearTimeout(timer)
  window.removeEventListener('keydown',key,true)
})
</script>

<template>
  <div class="design" :class="{wider:pane==='接入'}" :style="{gridTemplateColumns:columns}">
    <div v-if="locked" class="lock-banner line">
      <b>只读</b><span class="grow">{{foreign?'工作副本由 '+flow.Owner+' 持有':'持锁状态已变更'}} · {{error||(flow.Shared?'当前显示共享草稿':'当前显示已提交版本')}}</span>
      <DsButton @click="reopen">重新载入</DsButton>
      <Access @change="admin=!!token('admin')"/>
      <DsButton v-if="foreign" :disabled="!admin||busy" @click="operate('admin/commit')">管理员代存</DsButton>
      <DsButton v-if="foreign" :disabled="!admin||busy" @click="operate('admin/discard')">管理员丢弃</DsButton>
    </div>
    <div class="tools">
      <DsInput aria-label="流程名称" :readonly="locked||busy" :model-value="proc.graph.name" @update:model-value="native.renameProcess(proc.graph.id,$event)" />
      <span class="sub">{{locked?'只读':dirty?'已修改':flow.Mine?'持锁编辑':flow.Shared?'共享草稿 · 未提交':'只读 · 首改自动检出'}}</span>
      <DsButton :disabled="locked||busy||!canUndo" @click="native.undo()">撤销</DsButton>
      <DsButton :disabled="locked||busy||!canRedo" @click="native.redo()">重做</DsButton>
      <DsButton @click="download(proc.graph.name||'diag',native.snapshotDraft())">导出</DsButton>
      <DsButton :disabled="locked||busy||!dirty&&!flow.Mine" @click="operate('save')" title="保存工作副本 · Ctrl+S">保存</DsButton>
      <DsButton :disabled="locked||busy||!dirty&&!flow.Mine" @click="operate('handoff')" title="允许未完成的流程保存为共享草稿，其他人可继续编辑。不会提交或发布。">保存并解锁</DsButton>
      <DsButton :disabled="locked||busy||!dirty&&!flow.Mine&&!flow.Shared" @click="operate('commit')">提交</DsButton>
      <span class="grow notice" role="status" :class="{bad:!!(error||directoryError)}" :title="error||directoryError||message">{{error||directoryError||message}}</span>
      <DsButton :aria-expanded="!collapsed" @click="collapsed=!collapsed">{{collapsed?'展开属性':'收起属性'}}</DsButton>
      <DsButton @click="show('检查')">检查 {{diagnostics.length}}</DsButton>
      <DsButton @click="show('版本')">发布与版本 {{flow.Releases.length}}</DsButton>
      <DsButton variant="primary" :disabled="!flow.Releases.length" @click="start()">启动诊断</DsButton>
    </div>
    <section class="canvas-host" @mouseover="describe" @focusin="describe" :inert="busy">
      <WorkbenchShell :store="store" :contributions="contributions" chrome-mode="embedded" :diagram-frame="{kind:'diag',context:'[诊断流程]'}"
        :embedded-options="{hideToolbar:true,hideTabbar:true,hideSubflowFold:true,hideDataAction:true,dockTabIds:[],paletteFlat:false,raiseSelectionEdges:true,revealSelection:true,edgeRouting,quickInsertFilter}" :theme="theme" brand="#0B5CAD" :radius="0" density="compact" />
      <FlowFocus :graph="proc.graph" :types-by-kind="typesByKind" :selection="native.selectedNodeIds.value" @jump="locate" @clear="native.selectNodes([])"/>
    </section>
    <aside v-show="!collapsed" ref="inspector" class="inspector">
      <div role="separator" tabindex="0" class="resize" aria-label="属性栏宽度" aria-orientation="vertical" title="拖动调整宽度，双击复位"
        @pointerdown.prevent="($event.currentTarget as HTMLElement).setPointerCapture($event.pointerId)" @pointermove="drag"
        @lostpointercapture="rememberWidth" @keydown.left.prevent="nudge(20)" @keydown.right.prevent="nudge(-20)" @dblclick="resetWidth"/>
      <nav><button v-for="tab in ['节点','接入','检查','版本']" :key="tab" :aria-current="pane===tab" @click="pane=tab">{{tab}}</button></nav>
      <section class="scroll">
        <div v-if="pane==='版本'" class="stack">
          <h3>发布新版本</h3>
          <small v-if="flow.Shared">共享草稿尚未提交。发布时会先校验并提交当前内容。</small>
          <DsInput placeholder="本次修订说明" v-model="note"/>
          <DsButton variant="primary" :disabled="busy||locked" @click="operate('publish')">保存、校验并发布</DsButton>
          <DsButton v-if="flow.Mine&&!locked" @click="operate('discard')">放弃工作副本</DsButton>
          <div v-for="r in flow.Releases.slice().reverse()" :key="r.ID" class="entry">
            <b>v{{r.Number}} · {{r.Note || r.Process.graph.name}}</b>
            <small>{{r.Created}} · {{r.Digest.slice(0,12)}}</small>
            <a :href="'#design/'+flow.ID+'/versions/'+r.ID" @click.exact.prevent="start(r.ID)">启动 v{{r.Number}}</a>
            <DsButton :disabled="locked||!!flow.Working" @click="operate('checkout',r.ID)">检出为工作副本</DsButton>
          </div>
        </div>
        <div v-else-if="pane==='检查'" class="stack">
          <h3>模型检查 · {{diagnostics.length}}</h3>
          <p v-if="!diagnostics.length">结构检查无问题。发布时将核对外接接口签名和入参。</p>
          <button v-for="(d,i) in diagnostics" :key="i" class="entry" @click="d.nodeId && locate(d.nodeId)">
            <b :class="{bad:d.level==='error'}">{{proc.graph.nodes.find(n=>n.id===d.nodeId)?.title || '流程'}} · {{d.code}}</b>{{d.message}}
          </button>
        </div>
        <p v-else-if="!node">选择节点查看配置，或从图元面板拖入新节点。</p>
        <fieldset v-else-if="pane==='接入'" :disabled="locked||busy">
          <Slots :key="node.id+node.kind+slotKey" :focus-slot="focusSlot" :kind="node.kind" :cfg="cfg" :root="rootOf(proc)" :directory="directory" @change="update"/>
        </fieldset>
        <fieldset v-else class="stack" :key="node.id" :disabled="locked||busy">
          <h3>{{selectedType?.name}} <small>{{node.id.slice(0,12)}}</small></h3>
          <small v-for="(d,i) in diagnostics.filter(item=>item.nodeId===node?.id)" :key="i" class="bad">{{d.message}}</small>
          <label>节点类型<select :value="node.kind" :disabled="node.kind==='start'&&proc.graph.nodes.filter(n=>n.kind==='start').length===1" @change="convert"><option v-for="t in types" :key="t.key" :value="t.key" :disabled="t.key==='start'&&node.kind!=='start'&&proc.graph.nodes.some(x=>x.kind==='start')">{{t.name}}</option></select></label>
          <small v-if="node.kind==='investigation'">{{cfg.slots?.decide&&!cfg.slots.decide.human&&(cfg.slots.decide.interface||cfg.slots.decide.managed)?'自动判定':'人工判定'}}</small>
          <small v-if="node.kind==='start'">启动参数 {{cfg.inputs?.length||0}} 项</small>
          <label>节点名称<DsInput :model-value="node.title" @update:model-value="native.renameNode(node.id,$event)"/></label>
          <section v-if="summary.length" class="managed-summary">
            <h3>已绑定业务接口</h3>
            <button type="button" v-for="row in summary" :key="row.key" @click="openSlot(row.key)" :title="row.project+' · 调整参数绑定'">
              <span>{{row.text}}</span><span>接入</span>
            </button>
          </section>
          <StudioFieldControl v-for="f in fields" :key="f.key" :field-id="f.key" :label="f.label" :schema="f.schema||{type:'text'}" :model-value="f.value" @update:model-value="native.updateNodeField(node.id,f.key,$event)"/>
          <DsButton v-if="['start','investigation'].includes(node.kind)" @click="pane='接入'">参数与业务接口</DsButton>
          <template v-if="incoming.length">
            <h3>上游节点</h3>
            <button v-for="e in incoming" :key="e.id" class="link jump" type="button" @click="locate(e.source)">{{titleOf(e.source)}} · {{branchName(e.sourcePort)}}</button>
          </template>
          <template v-for="g in groups" :key="g.port">
            <h3>{{g.port==='yes'||g.port==='no'?branchName(g.port)+'分支 · ':''}}后继顺序</h3>
            <div class="line" v-for="(e,i) in g.edges" :key="e.id">
              <button type="button" class="link jump grow" @click="locate(e.target)">{{i+1}} · {{titleOf(e.target)}}</button>
              <DsButton v-if="i>0" size="sm" @click="reorder(e.id,g.edges[i-1].id)">上移</DsButton>
              <DsButton v-if="i+1<g.edges.length" size="sm" @click="reorder(e.id,g.edges[i+1].id)">下移</DsButton>
            </div>
          </template>
          <h3>现场资料</h3>
          <div v-for="(f,i) in cfg.attachments" :key="f.hash+i" class="line">
            <a class="grow" :href="assetURL(f)" :download="f.name">{{f.name}}</a>
            <AssetPreview :file="f"/>
            <DsButton @click="update({...cfg,attachments:cfg.attachments?.filter((_,j)=>j!==i)})">移除</DsButton>
          </div>
          <FileUpload :key="node.id" label="添加资料" @done="attach"/>
        </fieldset>
        <p v-if="error" class="bad">{{error}}</p>
      </section>
    </aside>
    <Launch v-if="launch" :flow="flow" :version="version" @cancel="launch=false" @run="emit('run',$event)"/>
  </div>
</template>
<style scoped>
.canvas-host {display:flex;flex-direction:column}
.canvas-host :deep(.ds-shell) {flex:1;min-height:0}
.inspector {position:relative}
.resize {position:absolute;left:-4px;top:0;bottom:0;width:8px;cursor:col-resize;touch-action:none;z-index:2}
.resize:hover,.resize:focus-visible {background:var(--brand);opacity:.45}
.jump {text-align:left;overflow-wrap:anywhere}
</style>

