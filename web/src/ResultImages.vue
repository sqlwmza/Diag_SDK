<script setup lang="ts">
import {computed,ref,watch,nextTick} from 'vue'
import {DsButton,DsDialog} from '@mbse/studio-vue'
const props=defineProps<{value:unknown;large?:boolean}>()
const images=computed(()=>{
  const v=props.value
  const raw=v&&typeof v==='object'&&'images' in v?v.images:v
  return (Array.isArray(raw)?raw:[raw]).filter((x):x is string=>typeof x==='string'&&/^[a-f0-9]{64}$/.test(x))
})
const index=ref(0),open=ref(false),zoom=ref(100),stage=ref<HTMLElement>()
const url=computed(()=>'/api/files/'+images.value[index.value])
watch(()=>images.value.join(','),()=>{index.value=0;open.value=false})
watch([index,open],()=>scale(100))
async function scale(value:number){
  const box=stage.value
  const x=box?(box.scrollLeft+box.clientWidth/2)/box.scrollWidth:.5
  const y=box?(box.scrollTop+box.clientHeight/2)/box.scrollHeight:.5
  zoom.value=value
  await nextTick()
  if(box)box.scrollTo(x*box.scrollWidth-box.clientWidth/2,y*box.scrollHeight-box.clientHeight/2)
}
let drag:{id:number;x:number;y:number}|undefined
function start(e:PointerEvent){
  const box=stage.value
  if(!box||zoom.value<=100||e.button!==0)return
  box.setPointerCapture(e.pointerId)
  drag={id:e.pointerId,x:box.scrollLeft+e.clientX,y:box.scrollTop+e.clientY}
}
function move(e:PointerEvent){
  if(drag?.id===e.pointerId)stage.value?.scrollTo(drag.x-e.clientX,drag.y-e.clientY)
}
</script>
<template>
  <section v-if="images.length" class="gallery">
    <button type="button" class="picture" aria-label="打开现场图像" @click="open=true">
      <img :src="url" alt="现场图像" :style="large?{height:'65vh'}:undefined"><span>查看大图 · {{index+1}} / {{images.length}}</span>
    </button>
    <div v-if="images.length>1" class="thumbs">
      <button v-for="(hash,i) in images" :key="i" :aria-pressed="index===i" :aria-label="'查看第 '+(i+1)+' 张'" @click="index=i">
        <img loading="lazy" :src="'/api/files/'+hash" alt="">
      </button>
    </div>
    <DsDialog :open="open" title="现场图像" width="920px" @close="open=false">
      <template #badge><small>{{index+1}} / {{images.length}}</small></template>
      <div class="line viewer-bar">
        <DsButton :disabled="index===0" @click="index--">上一张</DsButton>
        <DsButton :disabled="index===images.length-1" @click="index++">下一张</DsButton>
        <small class="grow">放大后拖动平移</small>
        <DsButton :disabled="zoom<=25" @click="scale(zoom-25)">缩小</DsButton>
        <output>{{zoom}}%</output>
        <DsButton :disabled="zoom>=400" @click="scale(zoom+25)">放大</DsButton>
        <DsButton @click="scale(100)">重置</DsButton>
      </div>
      <div ref="stage" tabindex="0" class="stage" :class="{pan:zoom>100}" @pointerdown="start" @pointermove="move" @lostpointercapture="drag=undefined">
        <img :src="url" alt="现场图像大图" draggable="false" :style="{width:zoom+'%',height:zoom+'%'}">
      </div>
    </DsDialog>
  </section>
  <p v-else class="bad">未找到可用的图像文件。</p>
</template>
<style scoped>
.picture,.thumbs button {border:1px solid var(--line);background:var(--bg);padding:0;cursor:pointer}
.picture {width:100%;display:block;position:relative;cursor:zoom-in}
.picture img,.thumbs img {display:block;width:100%;object-fit:contain}
.picture img {height:145px}
.picture span {position:absolute;bottom:0;right:0;padding:3px 7px;color:var(--brand);background:var(--surface);font-size:12px}
.thumbs {display:flex;overflow-x:auto;gap:6px;padding:6px 0 0}
.thumbs button {flex:0 0 64px}
.thumbs img {height:39px}
.thumbs [aria-pressed=true],.picture:hover {border-color:var(--brand);outline:1px solid var(--brand);outline-offset:-2px}
.viewer-bar {margin-bottom:12px}
.viewer-bar output {min-width:46px;text-align:center}
.stage {height:60vh;overflow:auto;background:var(--bg);border:1px solid var(--line);display:flex;user-select:none}
.stage img {object-fit:contain;flex:none;margin:auto;max-width:none;max-height:none}
.pan {cursor:grab;touch-action:none}
.pan:active {cursor:grabbing}
</style>
