import {nodeAppearance} from '@mbse/flow-canvas-vue'
import type {Process,Visit} from './domain'

export function runHistory(visits:Visit[],graph:Process['graph']){
  const byId=new Map<string,Visit>(),ordinal=new Map<string,number>()
  const byNode=new Map<string,Visit[]>(),parents=new Set<string>()
  const routes=new Map<string,string>()
  const tasks:Visit[]=[],running:Visit[]=[]
  const trace=new Map<string,'passed'|'skipped'>()
  const edges=new Map<string,typeof graph.edges>()
  for(const e of graph.edges){
    if(!edges.has(e.source))edges.set(e.source,[])
    edges.get(e.source)!.push(e)
  }
  visits.forEach((v,i)=>{
    byId.set(v.ID,v)
    ordinal.set(v.ID,i+1)
    if(v.Kind==='rollback'){
      routes.set(v.Generation+'/'+v.Parent,v.Route)
      return
    }
    if(!byNode.has(v.Node))byNode.set(v.Node,[])
    byNode.get(v.Node)!.push(v)
    if(v.Current){
      parents.add(v.Parent)
      if(v.Task)tasks.push(v)
      if(v.Status==='running')running.push(v)
    }
  })
  function routeFor(parent:Visit,child?:Visit){
    return child?.Parent===parent.ID?routes.get(child.Generation+'/'+parent.ID)??parent.Route:parent.Route
  }
  for(const v of visits){
    const parent=byId.get(v.Parent)
    if(!parent||v.Kind==='rollback')continue
    // 回退后保留原到访的判断，重选出口只影响该代的新路径。
    const route=routeFor(parent,v)
    const edge=edges.get(parent.Node)?.find(e=>e.target===v.Node&&
      (parent.Kind!=='investigation'||e.sourcePort===route))
    if(edge&&(v.Current||!trace.has(edge.id)))trace.set(edge.id,v.Current?'passed':'skipped')
  }
  const leaves=visits.filter(v=>v.Current&&v.Kind!=='rollback'&&!parents.has(v.ID))
  function path(id:string){
    const branch:Visit[]=[]
    let v=byId.get(id)
    while(v&&branch.length<visits.length){
      branch.push(v)
      v=byId.get(v.Parent)
    }
    branch.reverse()
    return branch.map((step,index)=>({...step,Route:routeFor(step,branch[index+1])}))
  }
  const skipped=new Set<string>()
  const actions:{id:string;title:string;x:number;y:number;count:number;pending:number}[]=[]
  let completed=0
  const nodes=graph.nodes.map(n=>{
    const all=byNode.get(n.id)
    if(!all)return n
    const current=all.filter(v=>v.Current)
    const pending=current.filter(v=>v.Task).length
    if(!current.length)skipped.add(n.id)
    const active=current.some(v=>v.Status==='running')
    if(!pending&&!active&&current.some(v=>v.Status==='done'))completed++
    const latest=current.at(-1)
    const status=pending?'waiting' as const:active?'running' as const:
      latest?.Status==='failed'?'error' as const:latest?.Status==='done'?'success' as const:undefined
    // 摘要文字不接收点击。按画布公开的节点尺寸将独立操作放在标题下方。
    const {width,summaryY}=nodeAppearance(n)
    actions.push({id:n.id,title:n.title||n.id,x:n.position.x+width/2,y:n.position.y+summaryY+1,count:all.length,pending})
    return {...n,meta:{...n.meta,status,summary:undefined}}
  })
  return {byId,byNode,ordinal,tasks,running,trace,skipped,completed,leaves,path,actions,graph:{...graph,nodes}}
}
