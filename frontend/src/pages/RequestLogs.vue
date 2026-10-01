<template>
  <div class="app-page">
    <n-alert v-if="listError" type="error" :bordered="false">
      <n-space align="center" justify="space-between" style="width: 100%">
        <span>{{ listError }}</span>
        <n-button text type="error" @click="loadLogs()">重试</n-button>
      </n-space>
    </n-alert>

    <section class="panel-card">
      <header class="panel-card__header table-toolbar">
        <div class="table-toolbar__title">
          <h3 class="panel-card__title">请求日志</h3>
          <span class="panel-card__subtitle">记录每一次代理请求；调试报文可在请求详情中下载</span>
        </div>
        <div class="table-toolbar__actions">
          <n-switch v-model:value="autoRefresh" size="small" aria-label="自动刷新日志" /><span class="selection-summary">自动刷新</span>
 <n-button size="small" @click="handleReset">重置</n-button>
          <n-button size="small" type="primary" @click="handleSearch">刷新</n-button>
        </div>
      </header>

      <div class="panel-card__body">
        <div class="table-inline-search">
          <n-date-picker
              v-model:value="filters.range"
              type="datetimerange"
              clearable
              size="small"
              style="width: 340px"
              :time-picker-props="{ format: 'HH:mm:ss' }"
              @update:value="handleSearch"
          />
          <n-select
              v-model:value="filters.status"
              class="table-filter-select"
              size="small"
              clearable
              placeholder="状态"
              :options="statusOptions"
              @update:value="handleSearch"
          />
          <n-select
              v-model:value="filters.hasRetry"
              class="table-filter-select"
              size="small"
              clearable
              placeholder="是否有重试"
              :options="retryOptions"
              @update:value="handleSearch"
          />
          <n-select
              v-model:value="filters.model"
              class="table-filter-select"
              size="small"
              clearable
              filterable
              placeholder="模型"
              :options="modelOptions"
              :loading="loadingModels"
              @update:value="handleSearch"
          />
          <n-select
              v-model:value="filters.channelID"
              class="table-filter-select"
              size="small"
              clearable
              filterable
              placeholder="渠道"
              :options="channelOptions"
              :loading="loadingChannels"
              @update:value="handleSearch"
          />
          <n-select v-model:value="filters.reasoningEffort" size="small" clearable tag filterable placeholder="思考程度" class="table-filter-select" :options="['none','minimal','low','medium','high','xhigh','max'].map(value=>({label:value,value}))" @update:value="handleSearch" />
          <n-select v-model:value="filters.accessTokenID" size="small" clearable filterable placeholder="访问令牌" class="table-filter-select" :options="tokenOptions" @update:value="handleSearch" />
          <n-select v-model:value="filters.isStream" size="small" clearable placeholder="响应类型" class="table-filter-select" :options="[{label:'流式',value:'true'},{label:'非流式',value:'false'}]" @update:value="handleSearch" />
          <n-select v-model:value="filters.failureStage" size="small" clearable placeholder="失败阶段" class="table-filter-select" :options="[{label:'客户端取消',value:'client_cancelled'},{label:'总预算超时',value:'request_total_budget'},{label:'流式转发',value:'stream_forward'},{label:'响应读取',value:'non_stream_read'},{label:'路由失败',value:'route'}]" @update:value="handleSearch" />
          <n-input-number v-model:value="filters.minDurationMS" size="small" :min="0" clearable placeholder="最小耗时（ms）" class="table-filter-input" @update:value="handleSearch" />
          <n-input
              v-model:value="filters.traceID"
              class="table-filter-input"
              size="small"
              clearable
              placeholder="Trace ID 前缀"
              @keyup.enter="handleSearch"
          >
            <template #prefix>
              <n-icon>
                <SearchOutline/>
              </n-icon>
            </template>
          </n-input>
          <n-input
              v-model:value="filters.clientIP"
              class="table-filter-input"
              size="small"
              clearable
              placeholder="客户端 IP 前缀"
              @keyup.enter="handleSearch"
          >
            <template #prefix>
              <n-icon>
                <SearchOutline/>
              </n-icon>
            </template>
          </n-input>
          <n-button size="small" type="primary" @click="handleSearch">查询</n-button>
          <n-button
              size="small"
              type="error"
              secondary
              :disabled="checkedRowKeys.length === 0"
              :loading="deleting"
              @click="handleDeleteSelected"
          >
            删除已选
          </n-button>
          <span v-if="checkedRowKeys.length > 0" class="selection-summary">已选择 {{ checkedRowKeys.length }} 条</span>
        </div>

        <n-data-table
            :columns="columns"
            :data="logs"
            :loading="isLoading"
            :locale="tableLocale"
            :pagination="false"
            :single-line="false"
            :scroll-x="1620"
            :row-key="(row: RequestLog) => row.id"
            v-model:checked-row-keys="checkedRowKeys"
            :row-props="rowProps"
        />

        <div style="display: flex; justify-content: flex-end; margin-top: 16px">
          <n-pagination
              :page="pagination.page"
              :on-update-page="pagination.onChange"
              :page-size="pagination.pageSize"
              :on-update:page-size="pagination.onUpdatePageSize"
              :item-count="pagination.total"
              :page-sizes="pagination.pageSizes"
              :show-size-picker="pagination.showSizePicker"
          />
        </div>
      </div>
    </section>

    <RequestLogDetailDrawer
        v-model:show="detailDrawerShow"
        :trace-id="selectedTraceID"
    />
  </div>
</template>

<script setup lang="ts">
import {computed, h, onMounted, onUnmounted, watch, reactive, ref} from 'vue'
import {type DataTableColumns, NAlert, NButton, NDataTable, NDatePicker, NIcon, NInput, NPagination, NSelect, NSwitch, NInputNumber, NSpace, NTag, NTooltip,} from 'naive-ui'
import {SearchOutline} from '@vicons/ionicons5'
import {type RequestLog, type RequestLogListParams, requestLogService} from '@/services/requestLogService'
import {modelApi} from '@/services/modelService'
import {channelApi} from '@/services/channelService'
import RequestLogDetailDrawer from '@/components/RequestLogDetailDrawer.vue'
import {COL_WIDTH} from '@/constants/tableColumns'
import {getErrorMessage, toastApiError} from '@/utils/error'
import { feedback } from '@/services/feedback'
import { tokensService } from '@/services/tokensService'
import { useRoute, useRouter } from 'vue-router'

const route = useRoute(), router = useRouter()
const autoRefresh = ref(true)
let refreshInterval: ReturnType<typeof setInterval> | undefined
let listSequence = 0
const isLoading = ref(false)
const listError = ref('')
const logs = ref<RequestLog[]>([])
const deleting = ref(false)
const checkedRowKeys = ref<number[]>([])

const detailDrawerShow = ref(false)
const selectedTraceID = ref('')

const statusOptions = [
  {label: '处理中', value: 'pending'},
  {label: '成功', value: 'success'},
  {label: '失败', value: 'failed'},
]
const retryOptions = [
  {label: '有重试', value: 'true'},
  {label: '无重试', value: 'false'},
]

const modelOptions = ref<Array<{ label: string; value: string }>>([])
const tokenOptions = ref<Array<{label:string;value:number}>>([])
const channelOptions = ref<Array<{ label: string; value: number }>>([])
const loadingModels = ref(false)
const loadingChannels = ref(false)

interface FilterState {
  reasoningEffort: string | null
  isStream: 'true' | 'false' | null
  failureStage: string | null
  minDurationMS: number | null
  accessTokenID: number | null
  range: [number, number] | null
  status: 'success' | 'failed' | 'pending' | null
  hasRetry: 'true' | 'false' | null
  model: string | null
  channelID: number | null
  traceID: string
  clientIP: string
}

const filters = reactive<FilterState>({
  reasoningEffort:null,isStream:null,failureStage:null,minDurationMS:null,accessTokenID:null,
 range: null,
  status: null,
  hasRetry: null,
  model: null,
  channelID: null,
  traceID: '',
  clientIP: '',
})

const pagination = reactive({
  page: 1,
  pageSize: 20,
  total: 0,
  showSizePicker: true,
  pageSizes: [20, 50, 100],
  onChange: (page: number) => {
    pagination.page = page
    loadLogs()
  },
  onUpdatePageSize: (size: number) => {
    pagination.pageSize = size
    pagination.page = 1
    loadLogs()
  },
})

const tableLocale = computed(() => ({
  emptyText: isLoading.value ? '加载中...' : '暂无请求日志',
}))

function formatTime(s: string): string {
  if (!s) return '-'
  const d = new Date(s)
  if (isNaN(d.getTime())) return s
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${ms} ms`
  return `${(ms / 1000).toFixed(2)} s`
}

function renderStatusResult(row: RequestLog) {
  if (row.processing_status === 'pending') {
    return h(NTag, { type: 'info', bordered: false, size: 'small' }, { default: () => '处理中' })
  }
  if (row.processing_status === 'interrupted') {
    return h(NTag, { type: 'warning', bordered: false, size: 'small' }, { default: () => '已中断' })
  }
  const type = row.success ? 'success' : row.status_code === 499 ? 'warning' : 'error'
  const code = row.status_code || (row.success ? 200 : '—')
  const label = row.success ? '成功' : row.status_code === 499 ? '客户端取消' : '失败'
  return h(
      NTag,
      {type, bordered: false, size: 'small', class: 'status-tag'},
      {default: () => `${code} · ${label}`},
  )
}

function renderStreamType(row: RequestLog) {
  return h(
      NTag,
      {
        type: row.is_stream ? 'info' : 'default',
        bordered: false,
        size: 'small',
      },
      {
        default: () => (row.is_stream ? '流式' : '非流式'),
      },
  )
}

function renderTraceID(row: RequestLog) {
  const short = row.trace_id.slice(0, 8) + '…'
  return h(
      NTooltip,
      {},
      {
        trigger: () => h('span', {style: 'font-family: ui-monospace, monospace; font-size: 12px'}, short),
        default: () => row.trace_id,
      },
  )
}

const columns = computed<DataTableColumns<RequestLog>>(() => [
  {
    type: 'selection',
    width: 44,
    fixed: 'left',
    disabled: (row:RequestLog) => row.processing_status === 'pending',
  },
  {title: 'Trace', key: 'trace_id', width: 110, fixed: 'left', render: renderTraceID},
  {
    title: '时间',
    key: 'created_at',
    width: COL_WIDTH.time,
    fixed: 'left',
    render: (row) => formatTime(row.created_at),
    align: 'center',
  },
  {title: '模型', key: 'model', width: COL_WIDTH.model, fixed: 'left', ellipsis: {tooltip: true}},
  {
    title: '思考程度',
    key: 'reasoning_effort',
    width: 110,
    align: 'center',
    ellipsis: {tooltip: true},
    render: (row) => row.reasoning_effort || '—',
  },
  {
    title: '渠道',
    key: 'final_channel_name',
    width: COL_WIDTH.channel,
    ellipsis: {tooltip: true},
    render: (row) => row.final_channel_name || '—',
  },
  {title: '流式', key: 'is_stream', width: COL_WIDTH.stream, align: 'center', render: renderStreamType},
  {title: '状态', key: 'status_code', width: 130, render: renderStatusResult, align: 'center'},
  {
    title: '耗时',
    key: 'duration_ms',
    width: COL_WIDTH.duration,
    render: (row) => formatDuration(row.duration_ms),
    sorter: 'default',
    align: 'right',
  },
  {
    title: '重试',
    key: 'retry_count',
    width: COL_WIDTH.retry,
    align: 'center',
    render: (row) => row.retry_count > 0
        ? h(NTag, {type: 'warning', bordered: false, size: 'small'}, {default: () => `↻ ${row.retry_count}`})
        : '',
  },
  {
    title: 'Tokens',
    key: 'tokens',
    width: COL_WIDTH.tokens,
    render: (row) => row.usage ? `${row.usage.input_tokens?.toLocaleString('en-US') ?? '—'} / ${row.usage.output_tokens?.toLocaleString('en-US') ?? '—'}` : `${row.prompt_tokens.toLocaleString('en-US')} / ${row.completion_tokens.toLocaleString('en-US')}`,
    align: 'right',
  },
  {
    title: 'IP',
    key: 'client_ip',
    width: 140,
    ellipsis: {tooltip: true},
    render: (row) => row.client_ip || '—',
  },
])

function rowProps(row: RequestLog) {
  return {
    style: 'cursor: pointer',
    onClick: (event: MouseEvent) => {
      const target = event.target as HTMLElement | null
      if (
          target?.closest(
              '.n-checkbox, input[type="checkbox"], .n-button, button, a, .n-pagination, .n-base-selection',
          )
      ) {
        return
      }
      selectedTraceID.value = row.trace_id
      detailDrawerShow.value = true
    },
  }
}

function buildQuery(): RequestLogListParams {
  const q: RequestLogListParams = {
    page: pagination.page,
    page_size: pagination.pageSize,
    sort_by: 'created_at',
    sort_order: 'desc',
  }
  if (filters.range) {
    q.start_at_ms = filters.range[0]
    q.end_at_ms = filters.range[1]
  }
  if(filters.reasoningEffort)q.reasoning_effort=filters.reasoningEffort
  if(filters.isStream)q.is_stream=filters.isStream==='true'
  if(filters.failureStage)q.failure_stage=filters.failureStage
  if(filters.minDurationMS)q.min_duration_ms=filters.minDurationMS
  if(filters.accessTokenID)q.access_token_id=filters.accessTokenID
  if (filters.status) q.status = filters.status
  if (filters.hasRetry) q.has_retry = filters.hasRetry
  if (filters.model) q.model = filters.model
  if (filters.channelID) q.channel_id = filters.channelID
  if (filters.traceID.trim()) q.trace_id = filters.traceID.trim()
  if (filters.clientIP.trim()) q.client_ip = filters.clientIP.trim()
  return q
}

async function loadLogs(silent = false) {
  const sequence = ++listSequence
  if(!silent)isLoading.value = true
  listError.value = ''
  try {
    const res = await requestLogService.list(buildQuery())
    if(sequence !== listSequence)return
 logs.value = res.items
    pagination.total = res.total
    checkedRowKeys.value = checkedRowKeys.value.filter((id) => res.items.some((item) => item.id === id))
  } catch (err) {
    if(sequence===listSequence)listError.value = getErrorMessage(err, '加载请求日志失败')
  } finally {
    if(sequence===listSequence)isLoading.value = false
  }
}

async function loadFilterOptions() {
  loadingModels.value = true
  loadingChannels.value = true
  try {
    const [modelsRes, channelsRes, tokensRes] = await Promise.all([
      modelApi.list({page: 1, page_size: 1000}).catch(() => null),
      channelApi.list({page: 1, page_size: 1000}).catch(() => null),
 tokensService.list({page:1,page_size:1000}).catch(()=>null),
    ])
if(tokensRes)tokenOptions.value=tokensRes.items.map(token=>({label:token.name,value:token.id}))
    if (modelsRes && Array.isArray(modelsRes.items)) {
      modelOptions.value = modelsRes.items.map((m) => ({
        label: m.name,
        value: m.name,
      }))
    }
    if (channelsRes && Array.isArray(channelsRes.items)) {
      channelOptions.value = channelsRes.items.map((c) => ({
        label: c.name,
        value: c.id,
      }))
    }
  } finally {
    loadingModels.value = false
    loadingChannels.value = false
  }
}

function handleSearch() {
  pagination.page=1
  const query=Object.fromEntries(Object.entries(buildQuery()).filter(([,value])=>value!==undefined).map(([key,value])=>[key,String(value)]))
  if(JSON.stringify(route.query)===JSON.stringify(query))void loadLogs();else void router.replace({query})
}

function handleReset() {
  filters.range = null
  filters.status = null
  filters.hasRetry = null
  filters.model = null
  filters.channelID = null
  filters.traceID = ''
  filters.clientIP = ''
 filters.reasoningEffort=null;filters.isStream=null;filters.failureStage=null;filters.minDurationMS=null;filters.accessTokenID=null
  pagination.page = 1
 handleSearch()
}

async function handleDeleteSelected() {
  if (checkedRowKeys.value.length === 0) return

  const ids = [...checkedRowKeys.value]
  await feedback.dialog?.warning({
    title: '确认删除',
    content: `确定删除已选的 ${ids.length} 条请求日志吗？这会同时删除关联的请求详情和上游尝试记录。`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      deleting.value = true
      try {
        const res = await requestLogService.delete(ids)
        const deletingSelectedTrace = logs.value
            .filter((item) => ids.includes(item.id))
            .some((item) => item.trace_id === selectedTraceID.value)

        if (deletingSelectedTrace) {
          detailDrawerShow.value = false
          selectedTraceID.value = ''
        }

        const remainTotal = Math.max(0, pagination.total - res.deleted_count)
        const maxPage = Math.max(1, Math.ceil(remainTotal / pagination.pageSize))
        pagination.page = Math.min(pagination.page, maxPage)
        checkedRowKeys.value = []

        feedback.message?.success(`已删除 ${res.deleted_count} 条请求日志`)
        await loadLogs()
      } catch (err) {
        toastApiError(err, '删除失败')
      } finally {
        deleting.value = false
      }
    },
  })
}

function applyURLFilters() {
 const q=route.query
 const str=(key:string)=>typeof q[key]==='string'?q[key] as string:''
 const num=(key:string)=>{const n=Number(str(key));return Number.isFinite(n)&&n>0?n:null}
 const start=num('start_at_ms'),end=num('end_at_ms');filters.range=start&&end?[start,end]:null
 filters.model=str('model')||null;filters.channelID=num('channel_id');filters.accessTokenID=num('access_token_id')
 filters.traceID=str('trace_id');filters.clientIP=str('client_ip');filters.reasoningEffort=str('reasoning_effort')||null
 filters.failureStage=str('failure_stage')||null;filters.minDurationMS=num('min_duration_ms')
 filters.status=['success','failed','pending'].includes(str('status'))?str('status') as FilterState['status']:null
 filters.hasRetry=['true','false'].includes(str('has_retry'))?str('has_retry') as FilterState['hasRetry']:null
 filters.isStream=['true','false'].includes(str('is_stream'))?str('is_stream') as FilterState['isStream']:null
 pagination.page=Math.floor(num('page')||1)
 void loadLogs()
}
watch(()=>route.query,applyURLFilters,{immediate:true})
onMounted(()=>{void loadFilterOptions();refreshInterval=setInterval(()=>{if(autoRefresh.value&&!document.hidden&&!isLoading.value&&!deleting.value)void loadLogs(true)},3000)})
onUnmounted(()=>{++listSequence;if(refreshInterval)clearInterval(refreshInterval)})
</script>

<style scoped>
.panel-card__subtitle {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  color: var(--n-text-color-3, #888);
}

.table-inline-search {
  display: flex;
  flex-wrap: nowrap;
  gap: 8px;
  margin-bottom: 12px;
  align-items: center;
  overflow-x: auto;
  padding-bottom: 4px;
}

.table-filter-input {
  width: 150px;
  flex: 0 0 auto;
}

.table-filter-select {
  width: 128px;
  flex: 0 0 auto;
}

.table-inline-search > .n-date-picker { flex: 0 0 260px; }
.table-inline-search > .n-button { flex: 0 0 auto; }

.selection-summary {
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}
</style>
