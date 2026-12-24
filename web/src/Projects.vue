<script setup lang="ts">
import {computed,onMounted,ref,shallowRef} from 'vue'
import {DsButton,DsInput,DsDialog} from '@mbse/studio-vue'
import {api,clone,fail,token} from './domain'
import {ask,kinds,slots,views,types,dataType,type Directory,type Entry} from './ui'
import Access from './Access.vue'
import WrapperForm,{type Draft} from './WrapperForm.vue'
type Project={id?:string;name:string;root:string;module:string;python:string;exports:string[];include?:string[];modules?:Record<string,string[]>}
const projects=ref<Project[]>([]),directory=ref<Directory[]>([]),selected=ref(''),query=ref(''),moduleName=ref('')
const current=computed(()=>directory.value.find(p=>p.id===selected.value))
const project=computed(()=>projects.value.find(p=>p.id===selected.value))
const base=computed(()=>'projects/'+selected.value+'/interfaces')
const admin=ref(false),review=ref(false),busy=ref(false),error=ref(''),message=ref(''),page=ref('已发布')
const form=ref<Project>(),exportsText=ref(''),includeText=ref(''),problem=ref('')
const items=ref<Entry[]>([]),drafts=ref<Draft[]>([]),authoring=shallowRef<{entry:Entry;draft?:Draft;locked?:boolean}>()
const stages:Record<string,string>={pending:'待独立审核',draft:'待试跑',approved:'审核通过',published:'已发布',returned:'已退回'}
const lines=(s:string)=>s.split(/[,，]+/).map(x=>x.trim()).filter(Boolean)
async function run(fn:()=>Promise<void>){
 if(busy.value)return
 busy.value=true;error.value='';message.value=''
 try{await fn()}catch(e){error.value=fail(e)}
 finally{busy.value=false}
}
async function loadDrafts(){
 drafts.value=[]
 if(!selected.value||!(admin.value||review.value))return
 drafts.value=Object.values(await api<Record<string,Draft>>(base.value+'/drafts',undefined,admin.value?'admin':'review')).reverse()
}
async function select(id:string){
 selected.value=id;authoring.value=undefined;items.value=[];query.value='';moduleName.value=project.value?.module||''
 await loadDrafts()
}
async function refresh(id=selected.value){
 admin.value=false;review.value=!!token('review')
 projects.value=[];items.value=[];drafts.value=[];authoring.value=undefined
 directory.value=await api<Directory[]>('directory')
 if(token('admin')){
  try{projects.value=await api<Project[]>('projects',undefined,'admin');admin.value=true}
  catch{error.value='管理凭据未通过，当前仅显示公开目录'}
 }
 if(!admin.value&&page.value==='公开方法')page.value='已发布'
 await select(directory.value.some(x=>x.id===id)?id:directory.value[0]?.id||'')
}
function edit(p?:Project){
 form.value=p?clone(p):{name:'',root:'',module:'',python:'',exports:[]}
 exportsText.value=p?.exports?.join(', ')||'';includeText.value=p?.include?.join(', ')||'';problem.value=''
}
function announce(){
 if(typeof BroadcastChannel==='undefined')return
 const bus=new BroadcastChannel('diag-directory')
 bus.postMessage('refresh')
 bus.close()
}
async function save(){
 if(!form.value||busy.value)return
 const f=form.value
 busy.value=true;problem.value=''
 try{
  const result=await api<Project>(f.id?'projects/'+f.id:'projects',{...f,exports:lines(exportsText.value.replace(/\s+/g,',')),include:lines(includeText.value)},'admin',f.id?'PATCH':'POST')
  announce();form.value=undefined;await refresh(result.id);page.value='公开方法';message.value='工程登记已更新，请重新探测接口'
 }catch(e){if(form.value)problem.value=fail(e);else error.value=fail(e)}
 finally{busy.value=false}
}
async function remove(){
 if(await ask({title:'删除工程登记',message:'移除「'+current.value?.name+'」的授权。依赖此工程的槽位将无法运行，原业务文件不变。',danger:true})===null)return
 await api('projects/'+selected.value,undefined,'admin','DELETE');announce();await refresh()
}
async function probe(){
 items.value=[];page.value='公开方法';authoring.value=undefined
 items.value=await api<Entry[]>('projects/'+selected.value+'/probe?module='+encodeURIComponent(moduleName.value),undefined,'admin')
 message.value='已核对 '+items.value.length+' 个接口'
}
const allowed=(item:Entry)=>current.value?.direct.some(x=>x.module===item.module&&x.name===item.name)
function wrap(d:Draft,locked:boolean){
 const entry=items.value.find(x=>x.module===d.module&&x.name===d.spec.symbol)||{name:d.spec.symbol,module:d.module,kind:d.spec.kind,parameters:d.spec.inputs?.map(x=>({name:x.key,type:x.schema.type,required:!!x.schema.required}))}
 authoring.value={entry,draft:d,locked}
}
async function saved(){authoring.value=undefined;page.value='受管封装';await loadDrafts();message.value='草稿已登记，请试跑验真'}
async function advance(d:Draft,action:string,approve=true){
 const reason=action==='review'?await ask({title:approve?'独立审核通过':'退回修订',label:'审核意见',message:d.name+' · '+d.version,ok:approve?'通过审核':'退回'}):''
 if(reason===null)return
 if(action==='publish'&&await ask({title:'发布业务接口',message:'确认发布 '+d.name+' · '+d.version+'？发布后可在设计页绑定此版本。',ok:'确认发布'})===null)return
 const r=await api<{stage:string}>(base.value+'/'+action,{id:d.id,version:d.version,generation:d.generation,approve,reason},action==='review'?'review':'admin')
 authoring.value=undefined
 if(action==='publish'){announce();await refresh();page.value='已发布'}else await loadDrafts()
 message.value=d.name+' · '+stages[r.stage]
}
onMounted(()=>run(()=>refresh()))
</script>
<template>
  <div class="project-area">
    <div class="tools">
      <b>业务接口</b><span class="sub">工程管理 / 接口封装</span><span class="grow"/>
      <span class="status" :class="{ok:admin}">{{admin?'管理已授权':'未获管理授权 · 只读目录'}}</span>
      <span class="sub">{{review?'审核凭据已配置':'未配置审核凭据'}}</span>
      <Access @change="run(()=>refresh())"/>
      <DsButton :disabled="busy" @click="run(()=>refresh())">刷新</DsButton>
    </div>
    <div class="workspace">
      <aside class="rail">
        <div class="rail-head line"><b class="grow">业务工程 · {{directory.length}}</b><DsButton size="sm" :disabled="busy||!admin" @click="edit()">登记工程</DsButton></div>
        <div class="tree">
          <button v-for="p in directory" :key="p.id" class="project-item" :aria-current="p.id===selected" :disabled="busy" @click="run(()=>select(p.id))"><b>{{p.name}}</b><small>已发布 {{p.managed.length}}　授权直连 {{p.direct.length}}</small></button>
        </div>
        <div v-if="admin&&project" class="rail-actions line"><DsButton size="sm" @click="edit(project)">编辑工程</DsButton><DsButton size="sm" @click="run(remove)">删除登记</DsButton></div>
      </aside>
      <div class="library project-body">
        <div class="line"><h2>{{current?.name||'暂无业务工程'}}</h2><span class="grow"/>
          <template v-if="project&&!authoring">
            <select aria-label="探测模块" v-model="moduleName" @change="items=[];authoring=undefined">
              <option v-for="m in [project.module,...Object.keys(project.modules||{})]" :key="m">{{m}}</option>
            </select>
            <DsButton variant="primary" :disabled="busy" @click="run(probe)">在线探测</DsButton>
          </template>
        </div>
        <div class="steps"><span v-for="(s,i) in ['授权工程','选择接口','端口映射','试跑验真','独立审核','发布版本']" :key="s" :class="{chosen:i===(authoring?(authoring.locked?4:2):page==='已发布'?5:page==='受管封装'?3:1)}">{{i+1}}　{{s}}</span></div>
        <div class="line feedback" :class="{bad:error}">{{busy?'正在核对…':error||message||(!admin?'普通作者可直接浏览已发布接口。管理工程请先配置凭据。':'选择接口进行封装，已登记的契约按版本管理。')}}</div>
        <template v-if="authoring">
          <WrapperForm v-bind="authoring" :readonly="authoring.locked" :base="base" :items="items" @saved="run(saved)" @close="authoring=undefined"/>
          <div v-if="authoring.locked&&authoring.draft?.stage==='pending'&&review" class="line review">
            <DsButton variant="primary" @click="run(()=>advance(authoring!.draft!,'review'))">通过审核</DsButton>
            <DsButton @click="run(()=>advance(authoring!.draft!,'review',false))">退回修订</DsButton>
          </div>
        </template>
        <template v-else-if="current">
          <div class="line section-name">
            <div class="segmented">
              <button v-for="t in ['已发布','公开方法','受管封装']" :key="t" :aria-pressed="page===t" :disabled="t==='受管封装'&&!review&&!admin" @click="page=t;query=''">{{t}}</button>
            </div>
            <div class="grow"/><DsInput v-model="query" placeholder="搜索接口名称"/>
          </div>
          <template v-if="page==='已发布'">
            <table><thead><tr><th>业务接口</th><th>版本</th><th>调用形态</th><th>默认槽位</th><th>公开输入</th><th>公开返回</th><th>对象</th></tr></thead>
              <tbody><tr v-for="v in current.managed.filter(v=>(v.name+v.id).includes(query))" :key="v.id+v.version"><td><b>{{v.name}}</b><small>{{v.id}}</small></td><td>{{v.version}}</td><td>{{kinds[v.kind]}}</td><td>{{slots[v.slotRole]}}{{v.defaultView?' · '+views[v.defaultView]:''}}</td><td>{{v.inputs.map(x=>x.label).join('、')||'—'}}</td><td>{{v.outputs.map(x=>x.label).join('、')||'—'}}</td><td>{{v.objectOutput||v.objectBinding||'—'}}</td></tr></tbody>
            </table>
            <p class="empty" v-if="!current.managed.length">暂无已发布接口。可在公开方法中查看已授权直连的调用形态。</p>
          </template>
          <template v-else-if="page==='公开方法'">
            <table><thead><tr><th>模块 / 接口</th><th>调用形态</th><th>形参 · * 必填</th><th>授权状态</th><th v-if="admin">操作</th></tr></thead>
              <tbody><tr v-for="item in (items.length?items:current.direct).filter(x=>(x.module+x.name).includes(query))" :key="item.name+item.module">
                <td><b>{{item.name}}</b><small>{{item.module}}</small><details v-if="admin&&item.docstring"><summary>使用说明</summary><pre style="white-space:pre-wrap">{{item.docstring}}</pre></details></td><td>{{kinds[item.kind]}}</td>
                <td><span v-if="!item.parameters" class="sub">选择接口时核对</span><span v-else-if="!item.parameters.length">无形参</span>
                  <div v-for="p in item.parameters" :key="p.name">{{p.name}}{{p.required?' *':''}} · {{types[dataType(p.type)]||'动态类型'}}{{admin&&item.defaults&&Object.hasOwn(item.defaults,p.name)?' · 默认 '+JSON.stringify(item.defaults[p.name]):p.hasDefault?' · 有默认值':''}}</div></td>
                <td>{{allowed(item)?'允许直连':'待授权'}}</td>
                <td v-if="admin"><DsButton v-if="!allowed(item)" size="sm" @click="edit(project);exportsText=[exportsText,item.name].filter(Boolean).join(', ')">添加授权</DsButton>
                  <DsButton v-else size="sm" :disabled="!item.parameters||!item.keywordSupported" @click="authoring={entry:item}">新建封装</DsButton></td>
              </tr></tbody>
            </table>
            <p v-if="admin&&!items.length" class="empty">在线探测后可为当前模块的已授权接口建立受管封装。</p>
          </template>
          <template v-else>
            <table><thead><tr><th>业务接口</th><th>版本</th><th>目标</th><th>阶段</th><th>操作</th></tr></thead>
              <tbody><tr v-for="d in drafts.filter(d=>(d.name+d.id).includes(query))" :key="d.id+d.version">
                <td>{{d.name}}<small>{{d.id}}</small></td><td>{{d.version}}</td><td>{{d.spec.symbol}}</td><td><b class="status">{{stages[d.stage]}}</b></td>
                <td><div class="line wrap">
                  <DsButton size="sm" @click="wrap(d,true)">{{d.stage==='pending'?'独立审核':'核对'}}</DsButton>
                  <DsButton v-if="admin" size="sm" @click="wrap(d,false)">{{d.stage==='returned'?'编辑重提':'编辑新版'}}</DsButton>
                  <DsButton v-if="d.stage==='draft'&&admin" size="sm" variant="primary" :disabled="busy" @click="run(()=>advance(d,'trial'))">试跑验真</DsButton>
                  <DsButton v-if="d.stage==='approved'&&admin" size="sm" variant="primary" :disabled="busy" @click="run(()=>advance(d,'publish'))">发布接口</DsButton>
                </div></td>
              </tr></tbody>
            </table>
            <p v-if="!drafts.length" class="empty">暂无封装记录</p>
          </template>
        </template>
      </div>
    </div>
    <DsDialog :open="!!form" :title="form?.id?'编辑业务工程':'登记业务工程'" width="580px" @close="form=undefined">
      <form v-if="form" id="project-form" class="stack" @submit.prevent="save">
        <div class="pair"><label>工程名称<DsInput v-model="form.name" aria-label="工程名称" required/></label><label>默认模块<DsInput v-model="form.module" aria-label="默认模块" placeholder="不含 .py" required/></label></div>
        <label>独立根目录<DsInput v-model="form.root" aria-label="独立根目录" required/></label>
        <label>Python 解释器路径<DsInput v-model="form.python" aria-label="Python 解释器路径" placeholder="留空使用宿主预设"/></label>
        <label>默认模块授权方法<DsInput v-model="exportsText" aria-label="授权方法" placeholder="多个名称用逗号分开，留空只探测"/></label>
        <label>附加依赖文件<DsInput v-model="includeText" placeholder="相对路径，多个文件用逗号分开"/></label>
        <small v-if="form.id">变更工程将更新环境锁，旧接口及流程需重新验证。</small>
        <small v-if="problem" class="bad">{{problem}}</small>
      </form>
      <template #footer><DsButton @click="form=undefined">取消</DsButton><DsButton type="submit" form="project-form" :disabled="busy" variant="primary">保存工程</DsButton></template>
    </DsDialog>
  </div>
</template>
