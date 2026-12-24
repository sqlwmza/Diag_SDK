<script setup lang="ts">
import {computed,ref,shallowRef,onMounted} from 'vue'
import {DsButton,DsInput} from '@mbse/studio-vue'
import {api,savePackage,fail,caption,modes,type Catalog,type Row,type Flow,type Trace,type RunSummary} from './domain'
import Overlay from './Overlay.vue'
import Projects from './Projects.vue'
import UploadButton from './UploadButton.vue'
import {ask} from './ui'
import Design from './Design.vue'
import Launch from './Launch.vue'
import Instance from './Instance.vue'
import ReadingPlot from './ReadingPlot.vue'
import ResultImages from './ResultImages.vue'
const figureId=ref(''),zoom=ref(100)

const theme=ref<'light'|'dark'>(localStorage.getItem('diag.theme')==='dark'?'dark':'light')
const tabs:Record<string,string>={flows:'流程库',runs:'诊断记录',sources:'业务接口',bin:'回收站'}
const route=ref(''),error=ref(''),query=ref(''),name=ref(''),dirty=ref(false),key=ref(0)
const rows=shallowRef<Row[]>([]),history=shallowRef<RunSummary[]>([]),catalog=shallowRef<Catalog>()
const versions=ref(false),filterFlow=ref(''),filterStatus=ref(''),historyError=ref('')
const launchVersion=ref('')
const byFlow=computed(()=>{
  const map=new Map<string,RunSummary>()
  for(const r of history.value)if(!map.has(r.Flow))map.set(r.Flow,r)
  return map
})
const statuses=computed(()=>[...new Set(history.value.map(r=>r.Status))])
const records=computed(()=>history.value.filter(r=>(!filterFlow.value||r.Flow===filterFlow.value)&&
  (!filterStatus.value||r.Status===filterStatus.value)&&(r.Name+' '+r.Flow+' '+r.ID).toLowerCase().includes(query.value.trim().toLowerCase())))
async function loadHistory(){
  historyError.value=''
  try{
    history.value=(await api<RunSummary[]>('runs?summary=1')).sort((a,b)=>b.Started.localeCompare(a.Started))
  }catch(e){history.value=[];historyError.value=fail(e)}
}
function resetFilters(){query.value='';filterStatus.value='';filterFlow.value=''}
const flow=shallowRef<Flow>(),trace=shallowRef<Trace>(),launch=shallowRef<Flow>()
const figure=computed(()=>trace.value?.Visits?.find(v=>v.ID===figureId.value))
type Folder={id:string;name:string;parent:string;path:string}
const folder=ref(''),dirs=ref<Folder[]>([]),folded=ref(new Set<string>())
const sorted=computed(()=>[...dirs.value].sort((a,b)=>a.path.split('/').map(x=>x+'\0').join('').localeCompare(b.path.split('/').map(x=>x+'\0').join(''),'zh')))
const selected=computed(()=>dirs.value.find(d=>d.id===folder.value))
const visible=computed(()=>sorted.value.filter(d=>!dirs.value.some(a=>folded.value.has(a.id)&&d.path.startsWith(a.path+'/'))))
function matches(r:Row,d?:Folder){return !d||r.folder===d.path||r.folder.startsWith(d.path+'/')}
const active=computed(()=>rows.value.filter(r=>!r.trashed))
const list=computed(()=>rows.value.filter(r=>r.trashed===(route.value==='bin')&&(folder.value==='-'?!r.folder:matches(r,selected.value))&&(r.name+r.folder).includes(query.value)).sort((a,b)=>b.updated.localeCompare(a.updated)))
const choices=(omit?:Folder)=>[{value:'',text:'根目录'},...sorted.value.filter(d=>!omit||d.id!==omit.id&&!d.path.startsWith(omit.path+'/')).map(d=>({value:d.id,text:d.path}))]
async function refresh(){
  const [items,tree]=await Promise.all([api<Row[]>('flows'),api<Folder[]>('folders')])
  rows.value=items;dirs.value=tree
}
async function editFolder(action:string){
  const d=selected.value
  if(action!=='new'&&!d)return
  try{
    error.value=''
    if(action==='new'||action==='rename'){
      const value=await ask({title:action==='new'?'新建子目录':'重命名目录',message:'位置 · '+(action==='new'?d?.path||'根目录':d!.path),label:'目录名称',value:action==='new'?'':d!.name})
      if(!value)return
      const f=action==='new'?await api<Folder>('folders',{name:value,parent:d?.id||''}):await api<Folder>('folders/'+d!.id,{name:value},undefined,'PATCH')
      folded.value.delete(f.parent);folder.value=f.id
    }else if(action==='move'){
      const parent=await ask({title:'移动父目录',message:d!.path,label:'目标目录',choices:choices(d),value:d!.parent})
      if(parent===null)return
      await api('folders/'+d!.id,{parent},undefined,'PATCH')
      folded.value.clear()
    }else{
      if(await ask({title:'删除目录',message:'删除「'+d!.path+'」？只能删除空目录。',danger:true})===null)return
      await api('folders/'+d!.id,undefined,undefined,'DELETE')
      folder.value=d!.parent
    }
    await refresh()
  }catch(e){error.value=fail(e)}
}
const release=computed(()=>flow.value?.Releases.find(r=>r.ID===trace.value?.Release))
let last=''
async function load(){
  const hash=location.hash
  if(dirty.value&&await ask({title:'离开设计页',message:'尚有未暂存的修改。离开将保留最近的工作副本和持锁状态，丢弃未暂存部分。',ok:'离开'})===null){
    window.history.replaceState(null,'',last||'#flows')
    return
  }
  const [page,id,tab,requestedVersion]=hash.slice(1).split('/')
  error.value=''
  try{
    if(!catalog.value||page==='sources')catalog.value=await api<Catalog>('catalog')
    if(page==='figure'&&id&&tab){
      trace.value=await api<Trace>('runs/'+id)
      figureId.value=tab
      zoom.value=100
    }else if(id && (page==='design'||page==='run')){
      const run=page==='run'?await api<Trace>('runs/'+id):undefined
      const f=await api<Flow>('flows/'+(run?.Flow||id))
      trace.value=run
      flow.value=f
      versions.value=tab==='versions'
      launchVersion.value=versions.value&&f.Releases.some(r=>r.ID===requestedVersion)?requestedVersion:''
      if(versions.value&&requestedVersion&&!launchVersion.value)error.value='指定版本不存在，请在发布记录中重新选择。'
      key.value++
    }else if(page==='runs'){
      resetFilters()
      filterFlow.value=id||''
      await loadHistory()
    }else if(page!=='sources')await Promise.all([refresh(),page==='bin'?undefined:loadHistory()])
    dirty.value=false
    launch.value=undefined
    route.value=page||'flows'
    last=hash
    folder.value=''
    query.value=''

  }catch(e){error.value=fail(e)}
}
onMounted(()=>{
  void load()
  window.addEventListener('hashchange',load)

})
function open(id:string){location.hash='design/'+id}
function run(id:string){location.hash='run/'+id}
async function importFile(file:File){
  if(!/\.(zip|json)$/i.test(file.name)){error.value='请选择 JSON 或 ZIP 流程文件';return}
  if(await ask({title:'导入流程',message:'将「'+file.name+'」作为新流程导入到「'+(selected.value?.path||'未分类')+'」？',ok:'导入'})!==null)await create(file)
}
function drop(e:DragEvent){
  if(e.dataTransfer?.files.length!==1){error.value='请每次拖入一个流程文件';return}
  void importFile(e.dataTransfer.files[0])
}
function paste(e:ClipboardEvent){
  const data=e.clipboardData?.getData('text')?.trim()
  if(data)void importFile(new File([data],'粘贴的流程.json',{type:'application/json'}))
}
async function create(file?:File){
  try{
    const f=file?.name.toLowerCase().endsWith('.zip')?await api<Flow>('packages/import',file):
      await api<Flow>('flows',file?{import:JSON.parse(await file.text())}:{name:name.value})
    if(selected.value)await api('flows/'+f.ID,{action:'folder',stamp:f.Stamp,folderId:selected.value.id})
    open(f.ID)
    name.value=''
  }catch(e){error.value=fail(e)}
}
async function action(row:Row,action:string){
  try{
    if(action==='start'){
      launch.value=await api<Flow>('flows/'+row.id)
      return
    }
    const folderId=action==='folder'?await ask({title:'移动流程',message:row.name,label:'目标目录',value:dirs.value.find(d=>d.path===row.folder)?.id,choices:choices()}):''
    if(folderId===null||action==='trash'&&await ask({title:'移入回收站',message:'确定回收「'+row.name+'」？',danger:true})===null)return
    await api('flows/'+row.id,{action,stamp:row.stamp,folderId})
    await refresh()
  }catch(e){error.value=fail(e)}
}
async function createNew(){
  const v=await ask({title:'新建流程',label:'输入流程名称',ok:'创建',message:'所属目录 · '+(selected.value?.path||'未分类')})
  if(v){name.value=v;await create()}
}
function toggle(){
  theme.value=theme.value==='dark'?'light':'dark'
  localStorage.setItem('diag.theme',theme.value)
}
</script>
<template>
  <main class="product ds-shell" :data-theme="theme" data-density="compact">
    <header class="mast">
      <a href="#flows" class="identity"><svg viewBox="0 0 28 28"><path d="M2 14h6l4-10 5 20 4-10h5" stroke="currentColor" stroke-width="2.4" fill="none"/></svg>Diag</a>
      <nav><a v-for="(label,k) in tabs" :key="k" :href="'#'+k" :aria-current="route===k||(k==='flows'&&route==='design')||(k==='runs'&&route==='run')">{{label}}</a></nav>
      <span class="grow"/>
      <span class="sub">本地工作区</span>
      <DsButton size="sm" @click="toggle">{{theme==='dark'?'浅色':'深色'}}</DsButton>
    </header>
    <div v-if="error" class="fault">{{error}} <button @click="error=''">关闭</button></div>
    <Design v-if="route==='design'&&flow&&catalog" :key="key" :initial="flow" :versions="versions" :version="launchVersion" :catalog="catalog" :theme="theme" @changed="dirty=$event" @reopen="flow=$event;dirty=false;launchVersion='';key++" @run="run"/>
    <Instance v-else-if="route==='run'&&trace&&release" :key="key" :initial="trace" :release="release"/>
    <section v-else-if="route==='figure'&&trace" class="library stack">
      <div class="line wrap">
        <h2>{{trace.Name}} · {{figure?.Title}}</h2><small>{{figure?.Started}}</small>
        <a class="link" :href="'#run/'+trace.ID">查看诊断记录</a>
        <template v-if="figure?.Result?.view?.type==='line'">
          <DsButton :disabled="zoom<=50" @click="zoom-=25">缩小</DsButton>
          <DsButton @click="zoom=100">重置 · {{zoom}}%</DsButton>
          <DsButton :disabled="zoom>=300" @click="zoom+=25">放大</DsButton>
        </template>
      </div>
      <div v-if="figure?.Result?.view?.type==='line'" :style="{width:zoom+'%',maxWidth:'none'}"><ReadingPlot :value="figure.Result.view.value"/></div>
      <ResultImages v-else-if="figure?.Result?.view?.type==='image'" :value="figure.Result.view.value" large/>
      <p v-else>该到访没有可显示的图形。</p>
    </section>
    <Projects v-else-if="route==='sources'"/>
    <div v-else-if="route" class="workspace">
      <aside v-if="route==='flows'" class="rail">
        <div class="rail-head line"><b class="grow">流程目录</b><DsButton size="sm" @click="editFolder('new')">新建子目录</DsButton></div>
        <div class="tree" role="tree" aria-label="流程目录">
          <button class="tree-item" :aria-current="!folder" @click="folder=''"><span class="grow">全部流程</span>{{active.length}}</button>
          <button class="tree-item" :aria-current="folder==='-'" @click="folder='-'"><span class="grow">未分类</span>{{active.filter(r=>!r.folder).length}}</button>
          <div v-for="d in visible" :key="d.id" class="tree-row" :style="{paddingLeft:(d.path.split('/').length-1)*14+'px'}" :aria-current="folder===d.id">
            <button v-if="dirs.some(x=>x.parent===d.id)" class="expand" :aria-label="folded.has(d.id)?'展开':'折叠'" @click="folded.has(d.id)?folded.delete(d.id):folded.add(d.id)">{{folded.has(d.id)?'+':'−'}}</button>
            <span v-else class="stub"></span>
            <button class="tree-item" role="treeitem" :title="d.path" :aria-selected="folder===d.id" @click="folder=d.id">
              <svg width="15" height="15" viewBox="0 0 16 16" fill="none" stroke="currentColor"><path d="M1.5 3h5l2 2h6v8h-13Z M2 6.5h12"/></svg>
              <span class="grow">{{d.name}}</span>{{active.filter(r=>matches(r,d)).length}}
            </button>
          </div>
        </div>
        <div class="line rail-actions"><DsButton size="sm" :disabled="!selected" @click="editFolder('rename')">重命名</DsButton><DsButton size="sm" :disabled="!selected" @click="editFolder('move')">移动父目录</DsButton><DsButton size="sm" :disabled="!selected" @click="editFolder('delete')">删除目录</DsButton></div>
      </aside>
      <div class="library">
      <div class="line wrap">
        <h2>{{tabs[route]}}</h2>
        <span class="grow"/>
        <small v-if="route==='flows'">{{selected?.path||(folder==='-'?'未分类':'全部流程')}} · {{list.length}} 项</small>
        <template v-if="route==='runs'">
          <select v-model="filterFlow" aria-label="按流程筛选" style="max-width:240px">
            <option value="">全部流程</option>
            <option v-if="filterFlow&&!byFlow.has(filterFlow)" :value="filterFlow">{{filterFlow.slice(0,8)}} · 暂无记录</option>
            <option v-for="r in byFlow.values()" :key="r.Flow" :value="r.Flow">{{r.Name}} · {{r.Flow.slice(0,8)}}</option>
          </select>
          <select v-model="filterStatus" aria-label="按状态筛选"><option value="">全部状态</option><option v-for="s in statuses" :key="s" :value="s">{{caption(s)}}</option></select>
          <small>{{records.length}} 条</small>
          <DsButton @click="resetFilters">重置</DsButton>
        </template>
        <DsInput v-model="query" :placeholder="route==='runs'?'搜索名称、流程或记录 ID':'搜索名称或目录'"/>
        <DsButton @click="route==='runs'?loadHistory():load()">刷新</DsButton>
        <template v-if="route==='flows'">
          <div class="line import-zone" @dragover.prevent @drop.prevent="drop">
            <input aria-label="拖入流程文件或粘贴流程 JSON" placeholder="拖入文件或粘贴流程 JSON" @paste.stop.prevent="paste" @beforeinput.prevent/>
            <UploadButton label="导入流程" accept=".json,.zip" @pick="importFile"/>
          </div>
          <DsButton variant="primary" @click="createNew">新建流程</DsButton>
        </template>
      </div>
      <p v-if="historyError&&route!=='bin'" class="bad">诊断记录暂不可用 · {{historyError}}</p>
      <table v-if="route==='runs'">
        <thead><tr><th>流程</th><th>版本</th><th>方式</th><th>状态</th><th>到访</th><th>启动时间</th><th>结束时间</th><th>发起会话</th><th>固定修订</th></tr></thead>
        <tbody><tr v-for="r in records" :key="r.ID">
          <td><button class="link" @click="run(r.ID)">{{r.Name}}</button><br/><small :title="r.Flow">{{r.Flow.slice(0,8)}}</small></td>
          <td>{{r.ReleaseNumber?'v'+r.ReleaseNumber:'—'}}</td><td>{{modes[r.Mode]}}</td><td>{{caption(r.Status)}}</td><td>{{r.VisitCount??'—'}}</td><td>{{r.Started}}</td><td>{{r.Ended||'—'}}</td><td>{{r.Initiator||'—'}}</td><td>{{r.Digest.slice(0,12)}}</td>
        </tr></tbody>
      </table>
      <table v-else>
        <thead><tr><th>诊断流程</th><th>目录</th><th>节点</th><th>最新版本</th><th v-if="route==='flows'">最近诊断</th><th>{{route==='bin'?'回收时间':'修改时间'}}</th><th>操作</th></tr></thead>
        <tbody><tr v-for="r in list" :key="r.id">
          <td><button class="link" :disabled="r.trashed" @click="open(r.id)">{{r.name}}</button> <small v-if="r.shared" class="chip">共享草稿</small> <small v-if="r.working">{{r.owner||"有暂存"}} · 持锁</small></td>
          <td>{{r.folder||'根目录'}}</td><td>{{r.size}}</td>
          <td><a v-if="!r.trashed" class="link" :href="'#design/'+r.id+'/versions'">{{r.count?'v'+r.count:'去发布'}}</a><span v-else>{{r.count?'v'+r.count:'未发布'}}</span><div v-if="r.published"><small>{{r.published}}</small></div></td>
          <td v-if="route==='flows'"><a v-if="byFlow.has(r.id)" class="link" :href="'#run/'+byFlow.get(r.id)!.ID" :title="byFlow.get(r.id)?.Started">{{caption(byFlow.get(r.id)!.Status)}}</a><span v-else>—</span></td>
          <td>{{r.trashed?r.trashedAt||'—':r.updated}}</td>
          <td><div class="line">
            <DsButton v-if="r.trashed" @click="action(r,'restore')">恢复</DsButton>
            <template v-else>
              <DsButton @click="open(r.id)">设计</DsButton>
              <DsButton :disabled="!r.count" @click="action(r,'start')">启动诊断</DsButton>
              <DsButton variant="ghost" title="仅导出已提交内容，不含工作副本和共享草稿" @click="savePackage('flow',r.id).catch(e=>error=fail(e))">{{r.shared?'导出已提交版':'导出流程包'}}</DsButton>
              <DsButton variant="ghost" @click="action(r,'folder')">移动</DsButton>
              <DsButton variant="ghost" @click="action(r,'trash')">回收</DsButton>
            </template>
          </div></td>
        </tr></tbody>
      </table>
      <p v-if="route==='flows'&&!list.length">没有匹配的流程。新建诊断流程，或导入已保存的流程文件。</p>
      <p v-if="route==='runs'&&!records.length&&!historyError">{{history.length?'没有匹配的诊断记录，请调整筛选条件。':'尚无诊断记录。'}}</p>
    </div>
    </div>
    <Overlay/>
    <Launch v-if="launch" :flow="launch" @cancel="launch=undefined" @run="run"/>
  </main>
</template>
<style scoped>
.import-zone {border:1px dashed var(--line);padding:4px}
.import-zone:focus-within,.import-zone:hover {border-color:var(--brand)}
.import-zone input {font:inherit;color:inherit;background:transparent;width:175px;border:none;padding:4px}
</style>
