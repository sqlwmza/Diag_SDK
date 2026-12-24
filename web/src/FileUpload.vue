<script setup lang="ts">
import {inject,onBeforeUnmount,ref} from 'vue'
import {DsButton} from '@mbse/studio-vue'
import {uploadCount} from './ui'
import UploadButton from './UploadButton.vue'

defineProps<{label:string}>()
const emit=defineEmits<{done:[{hash:string;name:string}]}>()
const count=inject(uploadCount)
const percent=ref(0),name=ref(''),error=ref('')
let request:XMLHttpRequest|undefined
function finish(){
  if(!request)return
  request=undefined
  name.value=''
  if(count)count.value--
}
function cancel(){
  const xhr=request
  finish()
  xhr?.abort()
}
onBeforeUnmount(cancel)
function upload(file:File){
  if(request)return
  error.value=''
  if(!file.size||file.size>64*1024*1024){
    error.value=file.size?'文件超过 64 MiB 上限':'不能上传空文件'
    return
  }
  const xhr=new XMLHttpRequest()
  request=xhr
  name.value=file.name
  percent.value=0
  if(count)count.value++
  xhr.upload.onprogress=e=>{
    if(request===xhr&&e.lengthComputable)percent.value=Math.floor(e.loaded/e.total*100)
  }
  xhr.onloadend=()=>{
    if(request!==xhr)return
    finish()
    if(xhr.status===200&&xhr.response?.hash)emit('done',{hash:xhr.response.hash,name:file.name})
    else error.value='上传失败，请重新选择文件'
  }
  try{
    xhr.open('POST','/api/files/')
    xhr.responseType='json'
    xhr.send(file)
  }catch{
    finish()
    error.value='无法上传文件'
  }
}
</script>
<template>
  <div class="transfer">
    <UploadButton v-if="!name" :label="label" @pick="upload"/>
    <template v-else>
      <small role="status">{{name}} · {{percent===100?'正在保存':percent+'%'}}</small>
      <div class="line">
        <progress class="grow" :value="percent" max="100" :aria-label="label"/>
        <DsButton size="sm" @click="cancel">取消上传</DsButton>
      </div>
    </template>
    <small v-if="error" class="bad" role="alert">{{error}}</small>
  </div>
</template>
<style scoped>
.transfer{min-width:0;overflow-wrap:anywhere}
progress{width:100%;accent-color:var(--brand)}
</style>
