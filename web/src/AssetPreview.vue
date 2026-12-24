<script setup lang="ts">
import {onBeforeUnmount,ref} from 'vue'
import {DsDialog} from '@mbse/studio-vue'
import {assetURL,fail,previewable} from './domain'
const props=defineProps<{file:{hash:string;name:string}}>()
const open=ref(false),content=ref(''),error=ref(''),encoding=ref('')
let request:AbortController|undefined
function close(){
  request?.abort()
  open.value=false
  content.value=''
}
onBeforeUnmount(close)
async function preview(){
  close()
  const controller=new AbortController()
  request=controller
  open.value=true
  error.value=''
  encoding.value=''
  try{
    const response=await fetch(assetURL(props.file),{signal:controller.signal})
    if(!response.ok)throw Error('无法读取文件')
    const limit=1024*1024
    const reader=response.body?.getReader()
    if(!reader)throw Error('浏览器无法预览此文件')
    const data=new Uint8Array(limit)
    let used=0
    while(true){
      const {done,value}=await reader.read()
      if(done)break
      if(value.length+used>limit){
        await reader.cancel()
        throw Error('文本超过 1 MiB，请下载后查看。')
      }
      data.set(value,used)
      used+=value.length
    }
    if(controller.signal.aborted)return
    const bytes=data.subarray(0,used)
    if(bytes.includes(0))throw Error('该文件可能为二进制文件，请下载后查看。')
    try{
      content.value=new TextDecoder('utf-8',{fatal:true}).decode(bytes)
      encoding.value='UTF-8'
    }catch{
      content.value=new TextDecoder('gbk').decode(bytes)
      encoding.value='GBK'
    }
  }catch(e){if(!controller.signal.aborted)error.value=fail(e)}
}
</script>
<template>
  <template v-if="/\.(txt|csv)$/i.test(file.name)">
    <button type="button" class="link" :aria-label="'预览 '+file.name" @click="preview">预览</button>
    <DsDialog v-if="open" open title="文本预览" width="820px" @close="close">
      <div class="line"><b>{{file.name}}</b><small>{{encoding}}</small></div>
      <pre v-if="encoding">{{content}}</pre>
      <p v-else>{{error||'正在读取…'}}</p>
    </DsDialog>
  </template>
  <a v-else-if="previewable(file.name)" :href="assetURL(file)" target="_blank" rel="noopener noreferrer" :aria-label="'预览 '+file.name">预览</a>
</template>
<style scoped>
pre {max-height:60vh;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere}
</style>
