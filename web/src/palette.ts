import {computed,type Ref} from 'vue'
import type {EmbeddedOptions,StudioDefinition,StudioStore} from '@mbse/studio-vue'
import type {FlowNode} from '@mbse/flow-canvas-vue'
import {config,clone,decl,type Binding,type NodeType} from './domain'
import {kinds,slots,type Directory,type Public,type RoleName} from './ui'

type Entry={project:Directory;item:Public;definition:StudioDefinition}
function binding(project:Directory,item:Public):Binding{
  const args=Object.fromEntries(item.inputs.filter(p=>p.value!==undefined).map(p=>[p.key,{lit:clone(p.value)}]))
  const result:Binding={project:project.name,managed:{id:item.id,version:item.version},arguments:args}
  const object=item.objectOutput||item.objectBinding
  if(object)result.object=object
  if(item.slotRole==='present')result.view=item.defaultView||'metrics'
  return result
}
function attach(root:FlowNode,ctor:Binding){
  const cfg=config(root)
  root.meta={...root.meta,diag:{...cfg,slots:{...cfg.slots,constructs:[...(cfg.slots?.constructs||[]),ctor]}}}
}

export function usePalette(native:StudioStore,types:NodeType[],directory:Ref<Directory[]>,
  report:(text:string,target?:string)=>void){
  const proc=native.activeProcess
  const starts=computed(()=>proc.value.graph.nodes.filter(n=>n.kind==='start'))
  // The public catalog participates in palette lookup only, never snapshotDraft.
  const entries=computed(()=>{
    const result=new Map<string,Entry>()
    for(const project of directory.value)for(const item of project.managed){
      const id='diag.managed.'+JSON.stringify([project.id,item.id,item.version])
      const definition={id,operation:'published',category:'已发布接口 · '+project.name,
        name:item.name+' · v'+item.version,version:item.version}
      result.set(id,{project,item,definition})
    }
    return result
  })
  const allDefinitions=computed(()=>[
    ...native.definitions.value.filter(d=>d.operation!=='start'||!starts.value.length),
    ...Array.from(entries.value.values(),e=>e.definition)
  ])
  // The embedded SDK button exposes a name and group, but no custom tooltip slot.
  function describe(event:Event){
    const button=(event.target as Element)?.closest<HTMLButtonElement>('.palette-entry .pal-item')
    if(!button)return
    const group=button.closest('details')?.querySelector('summary')?.getAttribute('aria-label')
    const entry=[...entries.value.values()].find(e=>e.definition.category===group&&e.definition.name===button.getAttribute('aria-label'))
    if(entry){
      const {definition,item,project}=entry
      button.title=[definition.name,project.name,kinds[item.kind],'推荐'+slots[item.slotRole]+'槽','拖放或点击添加'].join(' · ')
    }
  }
  function resolve(b:Binding){
    return directory.value.find(p=>p.name===b.project)?.managed.find(i=>i.id===b.managed?.id&&i.version===b.managed?.version)
  }
  function objectName(b:Binding){return b.object||resolve(b)?.objectOutput}
  const summary=computed(()=>{
    const result:{key:string;text:string;project:string}[]=[]
    const node=native.selectedNode.value
    if(!node||!['start','investigation'].includes(node.kind))return result
    const cfg=config(node).slots
    if(!cfg)return result
    function add(role:RoleName,key:string,b?:Binding){
      if(!b?.managed)return
      const info=resolve(b),name=info?.name||'接口已失效'
      const object=objectName(b)||info?.objectBinding
      result.push({key,text:slots[role]+' · '+name+' v'+b.managed.version+(object?' ('+object+')':''),project:b.project||''})
    }
    if(node.kind==='start')cfg.constructs?.forEach((b,i)=>add('constructs','constructs:'+i,b))
    for(const role of ['fetch','process','present','decide'] as const){
      if(node.kind==='investigation'||role==='fetch'||role==='process')add(role,role,cfg[role])
    }
    return result
  })
  const template=(kind:string)=>decl(types.find(t=>t.key===kind)!)
  // 普通已发布接口实际插入排查节点。构造器仅挂载在开始节点，不能接续。
  const investigation=computed(()=>native.definitions.value.find(d=>d.operation==='investigation')?.node)
  const quickInsertFilter:NonNullable<EmbeddedOptions['quickInsertFilter']>=(def,{canConnect})=>{
    let target=def.node
    if(def.operation==='published'){
      const entry=entries.value.get(def.id)
      if(!entry||entry.item.kind==='constructor'||starts.value.length>1)return false
      target=investigation.value
    }
    return !!target?.ports?.some(p=>p.direction==='in'&&p.kind!=='data')&&canConnect(target)
  }
  const insertDefinition:StudioStore['insertDefinition']=(def,opts={})=>{
    if(native.readonly.value||native.subflowPath.value.length)return
    if(def.operation==='start'&&starts.value.length){
      report('流程已有开始节点，请直接配置现有入口')
      return
    }
    if(def.operation!=='published')return native.insertDefinition(def,opts)
    const entry=entries.value.get(def.id)
    if(!entry){report('该接口已失效，请重新选择');return}
    const {item,project}=entry
    const graph=proc.value.graph
    if(opts.processId&&opts.processId!==graph.id)return
    const roots=starts.value
    if(roots.length>1){report('请先修复重复的开始节点');return}
    const root=roots[0]
    const constructors=config(root).slots?.constructs||[]
    const call=binding(project,item)
    if(item.kind==='constructor'){
      if(opts.fromNodeId){report('构造器只可挂载到开始节点，不能作为下游节点');return}
      if(!item.objectOutput){report('构造器缺少输出对象');return}
      const index=constructors.findIndex(c=>objectName(c)===item.objectOutput)
      let start=root
      if(index<0){
        if(root)native.mutateProcess(graph.id,p=>attach(p.graph.nodes.find(n=>n.id===root.id)!,call),'挂载构造器')
        else{
          const base=template('start')
          attach(base.node!,call)
          const created=native.insertDefinition(base,opts)
          if(!created)return
          start=created
        }
      }
      native.selectNodes([start.id])
      report(index<0?'已将构造器「'+item.name+'」挂载到开始节点':'开始节点已存在对象 '+item.objectOutput+'，已为你定位',
        'constructs:'+(index<0?constructors.length:index))
      return start
    }
    if(opts.fromNodeId){
      const source=graph.nodes.find(n=>n.id===opts.fromNodeId)
      const port=source?.ports?.find(p=>p.direction==='out'&&p.id===opts.fromPortId)
      if(!port){report('请从有效的诊断出口接续节点');return}
    }
    const base=template('investigation')
    base.name=base.node!.title=item.name
    base.node!.meta={...base.node!.meta,diag:{slots:{[item.slotRole]:call}}}
    const handle=item.objectBinding
    const exists=constructors.find(c=>objectName(c)===handle)
    let info='已插入「'+item.name+'」'
    let dependency:Public|undefined
    if(item.kind==='instance_method'&&handle){
      const matches=project.managed.filter(c=>c.kind==='constructor'&&c.objectOutput===handle)
      if(exists&&exists.project!==project.name)info+='，对象 '+handle+' 已被其他工程占用，请核对构造槽'
      else if(!exists){
        if(root&&matches.length===1)dependency=matches[0]
        else info+='，开始节点尚未构造对象 '+handle+'，请前往开始节点配置构造槽'
      }
    }
    // SDK nested mutations share one history entry. Attach only after native
    // insertion accepts the edge, so a denied connection has no side effects.
    let created:FlowNode|undefined
    if(dependency){
      const ctor=dependency
      native.mutateProcess(graph.id,p=>{
        created=native.insertDefinition(base,opts)
        if(created)attach(p.graph.nodes.find(n=>n.id===root.id)!,binding(project,ctor))
      },'插入排查节点并挂载依赖构造器')
      info+='，并自动在开始节点挂载依赖构造器「'+ctor.name+'」('+handle+')'
    }else created=native.insertDefinition(base,opts)
    if(created)report(info,'')
    else report('连接规则禁止此处接续排查节点，请检查源端口和后继数量')
    return created
  }
  return {allDefinitions,quickInsertFilter,insertDefinition,summary,describe}
}
