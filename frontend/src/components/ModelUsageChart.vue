<template>
  <section class="panel-card">
    <header class="panel-card__header table-toolbar">
      <div><h3 class="panel-card__title">模型 Token 用量</h3><span class="form-hint">{{ trend?.timezone || timezone }} · 含今天，截至当前时间 · 渠道消耗包含重试</span></div>
      <div class="table-toolbar__actions">
        <n-select v-model:value="days" :options="dayOptions" size="small" style="width:110px" aria-label="用量日期范围" />
        <n-select v-model:value="dimension" :options="dimensionOptions" size="small" style="width:130px" aria-label="Token 类型" />
        <n-button size="small" @click="tableView = !tableView">{{ tableView ? '折线图' : '数据表' }}</n-button>
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </div>
    </header>
    <div class="panel-card__body">
      <n-alert v-if="error" type="error" :bordered="false">{{ error }}</n-alert>
      <n-empty v-else-if="trend && !models.length" description="区间内没有可展示的模型用量" />
      <n-data-table v-else-if="tableView" :data="trend?.rows || []" :columns="columns" :pagination="{ pageSize: 10 }" :scroll-x="880" />
      <div v-show="!tableView && models.length > 0" ref="chartElement" class="model-usage-chart" role="img" aria-label="按日期和模型展示 Token 用量折线图，可切换数据表" />
      <p v-if="unknownRequests" class="form-hint">{{ unknownRequests }} 次请求的用量不完整，已知部分仍计入；空缺数据不会填成 0。</p>
      <p v-if="legacyRequests" class="form-hint">包含 {{ legacyRequests }} 次历史请求，只有旧口径输入/输出统计，缓存等明细未知。</p>
      <p v-if="models.length > 5" class="form-hint">默认展示用量最多的 5 个模型，点击图例可显示其他模型。</p>
    </div>
  </section>
</template>
<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NDataTable, NEmpty, NSelect, type DataTableColumns } from 'naive-ui'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { GridComponent, TooltipComponent, LegendComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { dashboardService, type ModelUsageTrend, type ModelUsageDay } from '@/services/dashboardService'
import { getErrorMessage } from '@/utils/error'
import { formatCompactNumber } from '@/utils/number'
echarts.use([LineChart,GridComponent,TooltipComponent,LegendComponent,CanvasRenderer])
const router = useRouter()
const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone || 'Asia/Shanghai'
const days = ref(7), dimension = ref('total'), tableView = ref(false), loading = ref(false), error = ref('')
const trend = ref<ModelUsageTrend | null>(null)
const chartElement = ref<HTMLDivElement>()
let chart: echarts.ECharts | undefined
let observer: ResizeObserver | undefined
let interval: ReturnType<typeof setInterval> | undefined
let sequence = 0
const legendSelection: Record<string,boolean> = {}
const dayOptions = computed(() => Array.from(new Set([Math.min(7,trend.value?.retention_days || 7),14,30])).filter(value => value <= (trend.value?.retention_days || 7)).map(value => ({ label:`近 ${value} 天`, value })))
const dimensionOptions = [{label:'输入 + 输出',value:'total'},{label:'输入',value:'input_tokens'},{label:'输出',value:'output_tokens'},{label:'缓存读取',value:'cache_read_tokens'},{label:'缓存写入',value:'cache_write_tokens'},{label:'推理输出',value:'reasoning_tokens'}]
const models = computed(() => {
  const totals = new Map<string,number>()
  for (const row of trend.value?.rows || []) totals.set(row.model,(totals.get(row.model)||0)+row.input_tokens+row.output_tokens)
  return [...totals].filter(([model,total]) => total>0 || (trend.value?.rows.some(row => row.model===model && row.unknown_requests>0))).sort((a,b) => b[1]-a[1]).map(([name])=>name)
})
const unknownRequests = computed(() => trend.value?.rows.reduce((sum,row)=>sum+row.unknown_requests,0)||0)
const legacyRequests = computed(() => trend.value?.rows.reduce((sum,row)=>sum+row.legacy_requests,0)||0)
const columns: DataTableColumns<ModelUsageDay> = [
 {title:'日期',key:'date',width:120},{title:'模型',key:'model',minWidth:200},
 ...[{title:'输入',key:'input_tokens'},{title:'输出',key:'output_tokens'},{title:'缓存读',key:'cache_read_tokens'},{title:'缓存写',key:'cache_write_tokens'},{title:'推理',key:'reasoning_tokens'}].map(item=>({...item,width:100,render:(row:ModelUsageDay)=>valueFor(row,item.key)?.toLocaleString('en-US') ?? '未上报'})),
 {title:'请求',key:'requests',width:80},
]
function valueFor(row: ModelUsageDay, key: string): number | null {
 const values: Record<string,number> = { total:row.input_tokens+row.output_tokens,input_tokens:row.input_tokens,output_tokens:row.output_tokens,cache_read_tokens:row.cache_read_tokens,cache_write_tokens:row.cache_write_tokens,reasoning_tokens:row.reasoning_tokens }
 const counts: Record<string,number> = { total:row.total_known_requests,input_tokens:row.input_known_requests,output_tokens:row.output_known_requests,cache_read_tokens:row.cache_read_known_requests,cache_write_tokens:row.cache_write_known_requests,reasoning_tokens:row.reasoning_known_requests }
 return (counts[key] || 0)>0 ? values[key] ?? null : null
}
function modelColor(name:string) { let hash=0; for (const char of name) hash=(hash*31+char.charCodeAt(0))>>>0; return `hsl(${hash%360}, 55%, 43%)` }
async function render() {
 await nextTick()
 if (!chartElement.value || tableView.value || !models.value.length) return
 if (!chart) {
  chart=echarts.init(chartElement.value)
  chart.on('legendselectchanged', (event: unknown) => {
   const selected = (event as {selected: Record<string,boolean>}).selected
   Object.assign(legendSelection, selected)
  })
  chart.on('click', params => {
   if (params.componentType!=='series' || !trend.value || typeof params.dataIndex!=='number') return
   const date = trend.value.dates[params.dataIndex]
   const row = trend.value.rows.find(row=>row.date===date && row.model===params.seriesName)
   if (!row) return
   void router.push({path:'/logs',query:{model:row.model,start_at_ms:String(row.start_at_ms),end_at_ms:String(row.end_at_ms)}})
  })
 }
 const selected: Record<string,boolean> = {};models.value.forEach((name,index)=>selected[name]=legendSelection[name] ?? index<5)
 const parts = trend.value?.coverage_start ? new Intl.DateTimeFormat('en-US',{timeZone:timezone,year:'numeric',month:'2-digit',day:'2-digit'}).formatToParts(new Date(trend.value.coverage_start)) : []
 const part = (type:string) => parts.find(item=>item.type===type)?.value || ''
 const coverageDate = parts.length ? `${part('year')}-${part('month')}-${part('day')}` : ''
 chart.setOption({
  animationDuration:200,
  legend:{type:'scroll',top:0,selected,data:models.value},
  tooltip:{trigger:'axis',renderMode:'richText',formatter:(parameters: unknown) => {
   const entries = (Array.isArray(parameters) ? parameters : [parameters]) as Array<{seriesName:string;dataIndex:number;value:unknown}>
   const date = trend.value?.dates[entries[0]?.dataIndex ?? 0] || ''
   return [date,...entries.map(item=>{
    const row=trend.value?.rows.find(row=>row.date===date && row.model===item.seriesName)
    const number=(value:number|null)=>value==null?'未上报':value.toLocaleString('en-US')
    return `${item.seriesName}: ${number(typeof item.value==='number'?item.value:null)} Token\n  输入 ${row?number(valueFor(row,'input_tokens')):'—'} · 输出 ${row?number(valueFor(row,'output_tokens')):'—'} · 请求 ${row?.requests ?? 0}${row?.unknown_requests?' · 含不完整用量':''}`
   })].join('\n')
  }},
  grid:{left:24,right:24,top:48,bottom:24,containLabel:true},
  xAxis:{type:'category',boundaryGap:false,data:trend.value?.dates || []},
  yAxis:{type:'value',min:0,name:'Token',axisLabel:{formatter:formatCompactNumber}},
  series:models.value.map(model=>({name:model,type:'line',smooth:false,showSymbol:true,symbolSize:6,connectNulls:false,itemStyle:{color:modelColor(model)},lineStyle:{width:2},data:trend.value?.dates.map(date=>{
   const row=trend.value?.rows.find(row=>row.date===date && row.model===model)
   if (row) return valueFor(row,dimension.value)
   if (!trend.value?.coverage_start || date < coverageDate) return null
   return 0
  })})),
 },true)
 chart.resize()
}
async function load() {
 const current=++sequence;loading.value=true
 try { const result=await dashboardService.getUsageTrend(days.value,timezone);if(current!==sequence)return;trend.value=result;error.value='';if(days.value>result.dates.length){days.value=result.dates.length;return}await render() }
 catch(err) {if(current===sequence)error.value=getErrorMessage(err,'加载模型用量失败')}
 finally {if(current===sequence)loading.value=false}
}
watch(days,()=>{void load()})
watch([dimension,tableView],()=>{void render()})
onMounted(()=>{void load();observer=new ResizeObserver(()=>chart?.resize());if(chartElement.value)observer.observe(chartElement.value);interval=setInterval(()=>{if(!document.hidden&&!loading.value)void load()},30000)})
onUnmounted(()=>{++sequence;if(interval)clearInterval(interval);observer?.disconnect();chart?.dispose()})
</script>
<style scoped>
.model-usage-chart { width:100%;height:320px; }
@media(max-width:720px) { .table-toolbar { flex-wrap:wrap; } .model-usage-chart { height:260px; } }
</style>
