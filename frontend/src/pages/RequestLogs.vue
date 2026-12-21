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
        <div class="table-toolbar__filters">
          <n-date-picker
            v-model:value="filters.range"
            type="datetimerange"
            clearable
            size="small"
            class="log-range-picker"
            :time-picker-props="{ format: 'HH:mm:ss' }"
            @update:value="handleSearch"
          />
          <n-select
            v-model:value="filters.status"
            class="table-filter-select log-filter"
            size="small"
            clearable
            placeholder="状态"
            :options="statusOptions"
            @update:value="handleSearch"
          />
          <n-select
            v-model:value="filters.hasRetry"
            class="table-filter-select log-filter"
            size="small"
            clearable
            placeholder="是否有重试"
            :options="retryOptions"
            @update:value="handleSearch"
          />
          <n-select
            v-model:value="filters.model"
            class="table-filter-select log-filter"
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
            class="table-filter-select log-filter"
            size="small"
            clearable
            filterable
            placeholder="渠道"
            :options="channelOptions"
            :loading="loadingChannels"
            @update:value="handleSearch"
          />
          <n-select
            v-model:value="filters.failureType"
            class="table-filter-select log-filter"
            size="small"
            clearable
            placeholder="失败类型"
            :options="failureTypeOptions"
            @update:value="handleSearch"
          />
          <n-select
            v-model:value="filters.failureScope"
            class="table-filter-select log-filter"
            size="small"
            clearable
            placeholder="失败范围"
            :options="failureScopeOptions"
            @update:value="handleSearch"
          />
          <n-input-number
            v-model:value="filters.statusCode"
            class="log-number-filter"
            size="small"
            clearable
            :show-button="false"
            :min="100"
            :max="599"
            :precision="0"
            placeholder="状态码"
            @keyup.enter="handleSearch"
            @blur="handleSearch"
          />
          <n-input-number
            v-model:value="filters.minFirstMS"
            class="log-number-filter"
            size="small"
            clearable
            :show-button="false"
            :min="0"
            :precision="0"
            placeholder="首字 ≥ ms"
            @keyup.enter="handleSearch"
            @blur="handleSearch"
          />
          <n-select
            v-model:value="filters.sortBy"
            class="table-filter-select log-filter"
            size="small"
            :options="sortOptions"
            @update:value="handleSearch"
          />
          <n-input
            v-model:value="filters.traceID"
            class="table-filter-input log-trace-filter"
            size="small"
            clearable
            placeholder="Trace ID 前缀"
            @keyup.enter="handleSearch"
          >
            <template #prefix>
              <n-icon>
                <SearchOutline />
              </n-icon>
            </template>
          </n-input>
          <n-button size="small" type="primary" secondary @click="handleSearch">查询</n-button>
          <n-button size="small" quaternary @click="handleReset">重置</n-button>
        </div>
        <div class="table-toolbar__actions">
          <label class="inline-switch">
            <n-switch v-model:value="autoRefresh" size="small" aria-label="自动刷新日志" />
            <span>自动刷新</span>
          </label>
          <n-button size="small" secondary :loading="exporting" @click="handleExport">导出 CSV</n-button>
          <n-button
            size="small"
            type="error"
            secondary
            :disabled="checkedRowKeys.length === 0"
            :loading="deleting"
            @click="handleDeleteSelected"
          >
            删除已选{{ checkedRowKeys.length ? `（${checkedRowKeys.length}）` : '' }}
          </n-button>
          <n-button size="small" type="error" quaternary :loading="deleting" @click="handleDeleteAll">删除全部</n-button>
        </div>
      </header>

      <div class="panel-card__body">
        <n-data-table
            :columns="columns"
            :data="logs"
            :loading="isLoading"
            :locale="tableLocale"
            :pagination="false"
            :single-line="false"
            :scroll-x="1840"
            :row-key="(row: RequestLog) => row.id"
            v-model:checked-row-keys="checkedRowKeys"
            :row-props="rowProps"
        />

        <div class="table-pagination">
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
import {type DataTableColumns, NAlert, NButton, NDataTable, NDatePicker, NIcon, NInput, NInputNumber, NPagination, NSelect, NSwitch, NSpace, NTag, NTooltip,} from 'naive-ui'
import {SearchOutline} from '@vicons/ionicons5'
import {type RequestLog, type RequestLogListParams, requestLogService} from '@/services/requestLogService'
import {modelApi} from '@/services/modelService'
import {channelApi} from '@/services/channelService'
import RequestLogDetailDrawer from '@/components/RequestLogDetailDrawer.vue'
import {outputTokensPerSecond} from '@/utils/requestLog'
import {COL_WIDTH} from '@/constants/tableColumns'
import {formatUSD} from '@/utils/number'
import {getErrorMessage, toastApiError} from '@/utils/error'
import { feedback } from '@/services/feedback'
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
const failureTypeOptions = [
  {label: '硬失败（触发熔断）', value: 'hard'},
  {label: '软失败（不熔断）', value: 'soft'},
  {label: '模型不存在', value: 'model_not_found'},
]
const failureScopeOptions = [
  {label: '密钥', value: 'key'},
  {label: '渠道模型', value: 'model_config'},
  {label: '密钥 + 渠道模型', value: 'both'},
]
const sortOptions = [
  {label: '按时间排序', value: 'created_at'},
  {label: '按耗时排序', value: 'duration_ms'},
  {label: '按首字延迟排序', value: 'first_content_ms'},
]
const exporting = ref(false)
const retryOptions = [
  {label: '有重试', value: 'true'},
  {label: '无重试', value: 'false'},
]

const modelOptions = ref<Array<{ label: string; value: string }>>([])
const channelOptions = ref<Array<{ label: string; value: number }>>([])
const loadingModels = ref(false)
const loadingChannels = ref(false)

interface FilterState {
  range: [number, number] | null
  status: 'success' | 'failed' | 'pending' | null
  hasRetry: 'true' | 'false' | null
  model: string | null
  channelID: number | null
  traceID: string
  failureType: string | null
  failureScope: string | null
  statusCode: number | null
  minFirstMS: number | null
  sortBy: 'created_at' | 'duration_ms' | 'first_content_ms'
}

const filters = reactive<FilterState>({
 range: null,
  status: null,
  hasRetry: null,
  model: null,
  channelID: null,
  traceID: '',
  failureType: null,
  failureScope: null,
  statusCode: null,
  minFirstMS: null,
  sortBy: 'created_at',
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
  if (!s) return ''
  const d = new Date(s)
  if (isNaN(d.getTime())) return s
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

// 输入 / 输出 Token：两侧都未知时留空，只知道一侧时标明是哪一侧
function formatTokenPair(row: RequestLog): string {
  const input = row.usage ? row.usage.input_tokens : row.prompt_tokens
  const output = row.usage ? row.usage.output_tokens : row.completion_tokens
  const fmt = (n: number) => n.toLocaleString('en-US')
  if (input == null && output == null) return ''
  if (input != null && output != null) return `${fmt(input)} / ${fmt(output)}`
  return input != null ? `输入 ${fmt(input)}` : `输出 ${fmt(output as number)}`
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
  const code = row.status_code || (row.success ? 200 : 0)
  const label = row.success ? '成功' : row.status_code === 499 ? '客户端取消' : '失败'
  return h(
      NTag,
      {type, bordered: false, size: 'small', class: 'status-tag'},
      {default: () => (code ? `${code} · ${label}` : label)},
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
    title: '费用',
    key: 'cost_usd',
    width: 90,
    align: 'right',
    render: (row) => formatUSD(row.cost_usd),
  },
  {
    title: '思考程度',
    key: 'reasoning_effort',
    width: 110,
    align: 'center',
    ellipsis: {tooltip: true},
    render: (row) => row.reasoning_effort || '',
  },
  {
    title: '渠道',
    key: 'final_channel_name',
    width: COL_WIDTH.channel,
    ellipsis: {tooltip: true},
    render: (row) => (row.final_channel_name && row.final_channel_name !== '-' ? row.final_channel_name : ''),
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
    title: '首字 / 速度',
    key: 'first_content_ms',
    width: 130,
    align: 'right',
    render: (row) => {
      const parts: string[] = []
      if (row.first_content_ms !== null && row.first_content_ms !== undefined) parts.push(formatDuration(row.first_content_ms))
      const tps = outputTokensPerSecond(row)
      if (tps !== null) parts.push(`${tps} t/s`)
      return parts.join(' · ')
    },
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
    render: (row) => formatTokenPair(row),
    align: 'right',
  },
  {
    title: 'IP',
    key: 'client_ip',
    width: 140,
    ellipsis: {tooltip: true},
    render: (row) => row.client_ip || '',
  },
  {
    title: '操作',
    key: 'actions',
    width: 92,
    fixed: 'right',
    render: (row) => h(NButton, {
      size: 'tiny',
      type: 'error',
      secondary: true,
      disabled: row.processing_status === 'pending',
      onClick: (event: MouseEvent) => {
        event.stopPropagation()
        handleDeleteSingle(row)
      },
    }, {default: () => '删除'}),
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
    sort_by: filters.sortBy,
    sort_order: 'desc',
  }
  if (filters.failureType) q.failure_type = filters.failureType
  if (filters.failureScope) q.failure_scope = filters.failureScope
  if (filters.statusCode) q.status_code = filters.statusCode
  if (filters.minFirstMS) q.min_first_content_ms = filters.minFirstMS
  if (filters.range) {
    q.start_at_ms = filters.range[0]
    q.end_at_ms = filters.range[1]
  }
  if (filters.status) q.status = filters.status
  if (filters.hasRetry) q.has_retry = filters.hasRetry
  if (filters.model) q.model = filters.model
  if (filters.channelID) q.channel_id = filters.channelID
  if (filters.traceID.trim()) q.trace_id = filters.traceID.trim()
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
    const [modelsRes, channelsRes] = await Promise.all([
      modelApi.list({page: 1, page_size: 1000}).catch(() => null),
      channelApi.list({page: 1, page_size: 1000}).catch(() => null),
    ])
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
  filters.failureType = null
  filters.failureScope = null
  filters.statusCode = null
  filters.minFirstMS = null
  filters.sortBy = 'created_at'
  pagination.page = 1
 handleSearch()
}

async function handleExport() {
  exporting.value = true
  try {
    await requestLogService.exportCSV(buildQuery())
  } catch (err) {
    toastApiError(err, '导出请求日志失败')
  } finally {
    exporting.value = false
  }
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

function handleDeleteSingle(row: RequestLog) {
  feedback.dialog?.warning({
    title: '确认删除请求日志',
    content: '删除后会同时移除请求详情、上游调用记录和对应的日志文件，且无法恢复。',
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      deleting.value = true
      try {
        const res = await requestLogService.delete([row.id])
        checkedRowKeys.value = checkedRowKeys.value.filter(id => id !== row.id)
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

function handleDeleteAll() {
  feedback.dialog?.warning({
    title: '确认删除全部请求日志',
    content: '将删除所有已完成或已中断的请求日志、请求详情、上游调用记录和对应日志文件。处理中请求不会删除，此操作无法恢复。',
    positiveText: '删除全部',
    negativeText: '取消',
    onPositiveClick: async () => {
      deleting.value = true
      try {
        const res = await requestLogService.deleteAll()
        checkedRowKeys.value = []
        pagination.page = 1
        feedback.message?.success(`已删除 ${res.deleted_count} 条请求日志`)
        await loadLogs()
      } catch (err) {
        toastApiError(err, '删除全部请求日志失败')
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
 filters.model=str('model')||null;filters.channelID=num('channel_id')
 filters.traceID=str('trace_id')
 filters.failureType=['hard','soft','model_not_found'].includes(str('failure_type'))?str('failure_type'):null
 filters.failureScope=['key','model_config','both'].includes(str('failure_scope'))?str('failure_scope'):null
 filters.statusCode=num('status_code');filters.minFirstMS=num('min_first_content_ms')
 filters.sortBy=(['duration_ms','first_content_ms'].includes(str('sort_by'))?str('sort_by'):'created_at') as FilterState['sortBy']
 filters.status=['success','failed','pending'].includes(str('status'))?str('status') as FilterState['status']:null
 filters.hasRetry=['true','false'].includes(str('has_retry'))?str('has_retry') as FilterState['hasRetry']:null
 pagination.page=Math.floor(num('page')||1)
 void loadLogs()
}
watch(()=>route.query,applyURLFilters,{immediate:true})
onMounted(()=>{void loadFilterOptions();refreshInterval=setInterval(()=>{if(autoRefresh.value&&!document.hidden&&!isLoading.value&&!deleting.value)void loadLogs(true)},3000)})
onUnmounted(()=>{++listSequence;if(refreshInterval)clearInterval(refreshInterval)})
</script>

<style scoped>
.log-range-picker {
  width: 310px;
  flex: 0 0 310px;
}

.log-trace-filter {
  width: 168px !important;
  flex: 0 0 168px;
}

.log-number-filter {
  width: 104px;
  flex: 0 0 104px;
}

/* 日志筛选项较多，收窄以减少换行 */
.log-filter {
  width: 128px !important;
  flex: 0 0 128px;
}
</style>
