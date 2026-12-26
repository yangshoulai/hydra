<template>
  <section class="panel-card">
    <header class="panel-card__header table-toolbar"><div><h3 class="panel-card__title">延迟与重试（近 24 小时）</h3><span class="form-hint">首内容从客户端请求开始计时，不含网关保活空白；输出速度 = 输出 Token ÷ 首内容之后的生成耗时。旧记录未采集时显示空缺。</span></div><div class="table-toolbar__actions"><n-select v-model:value="group" size="small" style="width:130px" :options="[{label:'按模型',value:'model'},{label:'按渠道',value:'channel'},{label:'按渠道模型',value:'channel_model'}]" aria-label="延迟统计分组" /><n-button size="small" :loading="loading" @click="load">刷新</n-button></div></header>
    <div class="panel-card__body"><p v-if="error" class="form-hint">{{ error }}</p><n-data-table :columns="columns" :data="rows" :loading="loading" :pagination="{pageSize:5}" :scroll-x="1120">
  <template #empty><table-empty text="近 24 小时暂无已完成的请求" /></template>
</n-data-table></div>
  </section>
</template>
<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { onMounted,onUnmounted,ref,watch } from 'vue'
import { NButton,NDataTable,NSelect,type DataTableColumns } from 'naive-ui'
import { apiClient } from '@/services/api'
import { getErrorMessage } from '@/utils/error'
interface Row {name:string;requests:number;p50_ms:number;p95_ms:number;first_p50_ms:number|null;first_p95_ms:number|null;retry_requests:number;recovered_requests:number;success_requests:number;output_tokens_per_sec:number|null}
const group=ref('model'),rows=ref<Row[]>([]),loading=ref(false),error=ref('')
let timer:ReturnType<typeof setInterval>|undefined,sequence=0
function duration(value:number|null){return value==null?'':value<1000?`${value} ms`:`${(value/1000).toFixed(2)} s`}
const columns:DataTableColumns<Row>=[{title:'名称',key:'name',minWidth:200},{title:'请求',key:'requests',width:80},{title:'成功率',key:'success_requests',width:90,render:row=>row.requests?`${(row.success_requests/row.requests*100).toFixed(1)}%`:''},{title:'耗时 P50',key:'p50_ms',width:120,render:row=>duration(row.p50_ms)},{title:'耗时 P95',key:'p95_ms',width:120,render:row=>duration(row.p95_ms)},{title:'首内容 P50',key:'first_p50_ms',width:120,render:row=>duration(row.first_p50_ms)},{title:'首内容 P95',key:'first_p95_ms',width:120,render:row=>duration(row.first_p95_ms)},{title:'输出速度',key:'output_tokens_per_sec',width:110,render:row=>row.output_tokens_per_sec==null?'':`${Math.round(row.output_tokens_per_sec)} tok/s`},{title:'重试率',key:'retry_requests',width:100,render:row=>row.requests?`${(row.retry_requests/row.requests*100).toFixed(1)}%`:''},{title:'重试恢复率',key:'recovered_requests',width:120,render:row=>row.retry_requests?`${(row.recovered_requests/row.retry_requests*100).toFixed(1)}%`:''}]
async function load(){const current=++sequence;loading.value=true;try{const response=await apiClient.get('/admin/api/system/performance',{params:{group:group.value}});if(current===sequence){rows.value=response.data.data;error.value=''}}catch(err){if(current===sequence)error.value=getErrorMessage(err,'获取延迟统计失败')}finally{if(current===sequence)loading.value=false}}
watch(group,()=>void load())
onMounted(()=>{void load();timer=setInterval(()=>{if(!document.hidden&&!loading.value)void load()},30000)})
onUnmounted(()=>{++sequence;if(timer)clearInterval(timer)})
</script>
