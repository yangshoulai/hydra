<template>
  <div class="app-page">
    <n-alert v-if="listError" type="error" :bordered="false">
      <div class="log-error">
        <span>{{ listError }}</span>
        <n-button text type="error" @click="loadLogs()">重试</n-button>
      </div>
    </n-alert>

    <section class="panel-card">
      <header class="panel-card__header table-toolbar">
        <div class="table-toolbar__filters">
          <RequestLogFilterBar v-model:filters="filters" @search="handleSearch" @reset="handleReset" />
        </div>
        <div class="table-toolbar__actions">
          <label class="inline-switch">
            <n-switch v-model:value="autoRefresh" size="small" aria-label="自动刷新日志" />
            <span>自动刷新</span>
          </label>
          <n-button size="small" secondary :loading="exporting" @click="handleExport">导出 CSV</n-button>
          <n-button
            v-if="checkedRowKeys.length > 0"
            size="small"
            type="error"
            secondary
            :loading="deleting"
            @click="confirmDelete(checkedRowKeys)"
          >
            删除已选（{{ checkedRowKeys.length }}）
          </n-button>
          <n-button v-else size="small" type="error" quaternary :loading="deleting" @click="confirmDeleteAll">清空日志</n-button>
        </div>
      </header>

      <div class="panel-card__body">
        <n-data-table
          v-model:checked-row-keys="checkedRowKeys"
          remote
          :columns="columns"
          :data="logs"
          :loading="isLoading"
          :pagination="false"
          :single-line="false"
          :scroll-x="scrollX"
          :row-key="(row: RequestLog) => row.id"
          :row-props="rowProps"
          @update:sorter="handleSorter"
        >
          <template #empty><table-empty :text="tableLocale.emptyText" /></template>
        </n-data-table>

        <div class="table-pagination">
          <n-pagination
            :page="page"
            :page-size="pageSize"
            :item-count="total"
            :page-sizes="REQUEST_LOG_PAGE_SIZES"
            show-size-picker
            @update:page="(value: number) => navigate(value)"
            @update:page-size="(value: number) => navigate(1, value)"
          />
        </div>
      </div>
    </section>

    <RequestLogDetailDrawer v-model:show="detailDrawerShow" :trace-id="selectedTraceID" />
  </div>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { computed, h, onMounted, onUnmounted, ref, watch, type VNodeChild } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NAlert, NButton, NDataTable, NPagination, NSpace, NSwitch, NTag, NTooltip, type DataTableColumns, type DataTableSortState } from 'naive-ui'
import { ReaderOutline, TrashOutline } from '@vicons/ionicons5'
import RequestLogDetailDrawer from '@/components/RequestLogDetailDrawer.vue'
import RequestLogFilterBar from '@/components/request-logs/RequestLogFilterBar.vue'
import { feedback } from '@/services/feedback'
import { requestLogService, type RequestLog } from '@/services/requestLogService'
import { useEndpointStore } from '@/stores/endpoint'
import { getErrorMessage, toastApiError } from '@/utils/error'
import { formatDateTime, formatDuration } from '@/utils/format'
import { formatUSD } from '@/utils/number'
import { FAILURE_STAGE_LABELS, REQUEST_STATUS_LABELS, isConverted, labelOf, outputTokensPerSecond, requestStatus } from '@/utils/requestLog'
import {
  REQUEST_LOG_PAGE_SIZES,
  emptyRequestLogFilters,
  hasAnyFilter,
  parseRequestLogQuery,
  toRequestLogParams,
  toRequestLogQuery,
  type RequestLogFilters,
  type RequestLogSort,
  type RequestLogSortKey,
} from '@/utils/requestLogFilters'
import { renderActionIcon } from '@/utils/tableActions'

const route = useRoute()
const router = useRouter()
const endpointStore = useEndpointStore()

const initial = parseRequestLogQuery(route.query)
const filters = ref<RequestLogFilters>(initial.filters)
const sort = ref<RequestLogSort>(initial.sort)
const page = ref(initial.page)
const pageSize = ref(initial.pageSize)
const total = ref(0)

const logs = ref<RequestLog[]>([])
const isLoading = ref(false)
const listError = ref('')
const autoRefresh = ref(true)
const exporting = ref(false)
const deleting = ref(false)
const checkedRowKeys = ref<number[]>([])
const detailDrawerShow = ref(false)
const selectedTraceID = ref('')

const tableLocale = computed(() => {
  if (isLoading.value) return { emptyText: '加载中...' }
  return { emptyText: hasAnyFilter(filters.value) ? '没有符合条件的请求，调整筛选条件后再试' : '还没有请求，客户端调用网关后会显示在这里' }
})

function stack(main: VNodeChild, sub: VNodeChild) {
  return h('div', { class: 'log-cell' }, [h('span', { class: 'log-cell__main' }, [main]), sub ? h('span', { class: 'log-cell__sub' }, [sub]) : null])
}

function present(value: string | null | undefined): string {
  return value && value !== '-' ? value : ''
}

function endpointName(type: string | undefined): string {
  return type ? endpointStore.getEndpointByType(type)?.name || type : ''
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

function renderStatus(row: RequestLog) {
  const status = requestStatus(row)
  const type = status === 'success' ? 'success' : status === 'failed' ? 'error' : 'default'
  const code = status === 'pending' || !row.status_code ? '' : `${row.status_code} · `
  const tag = () => h(NTag, { type, bordered: false, size: 'small' }, { default: () => `${code}${REQUEST_STATUS_LABELS[status]}` })
  const reason = [labelOf(FAILURE_STAGE_LABELS, row.failure_stage), present(row.error_message)].filter(Boolean).join('：')
  if (status === 'success' || status === 'pending' || !reason) return tag()
  return h(NTooltip, { style: { maxWidth: '420px' } }, { trigger: tag, default: () => (reason.length > 300 ? `${reason.slice(0, 300)}…` : reason) })
}

function renderChannel(row: RequestLog) {
  const name = present(row.final_channel_name)
  const model = present(row.final_channel_model)
  return name ? stack(name, model && model !== row.model ? model : '') : ''
}

function renderEndpoint(row: RequestLog) {
  const main = `${endpointName(row.endpoint_type) || row.path}${row.is_stream ? ' · 流式' : ''}`
  return stack(main, isConverted(row) ? `→ ${endpointName(row.upstream_endpoint_type)}` : '')
}

function renderSpeed(row: RequestLog): string {
  const tps = outputTokensPerSecond(row)
  return [formatDuration(row.first_content_ms), tps !== null ? `${tps} t/s` : ''].filter(Boolean).join(' · ')
}

function openDetail(row: RequestLog) {
  selectedTraceID.value = row.trace_id
  detailDrawerShow.value = true
}

const sortOrder = (key: RequestLogSortKey) => (sort.value.by === key ? (sort.value.order === 'asc' ? ('ascend' as const) : ('descend' as const)) : false)

const columns = computed<DataTableColumns<RequestLog>>(() => [
  { type: 'selection', width: 44, fixed: 'left', disabled: (row: RequestLog) => row.processing_status === 'pending' },
  { title: '时间', key: 'created_at', width: 136, fixed: 'left', sorter: true, sortOrder: sortOrder('created_at'), render: (row) => h('span', { title: formatDateTime(row.created_at) }, formatDateTime(row.created_at).slice(5)) },
  { title: '模型', key: 'model', width: 170, fixed: 'left', render: (row) => stack(present(row.model), row.reasoning_effort ? `思考程度 ${row.reasoning_effort}` : '') },
  { title: '状态', key: 'status_code', width: 126, align: 'center', render: renderStatus },
  { title: '渠道', key: 'final_channel_name', width: 140, render: renderChannel },
  { title: '协议', key: 'endpoint_type', width: 210, render: renderEndpoint },
  { title: '耗时', key: 'duration_ms', width: 92, align: 'right', sorter: true, sortOrder: sortOrder('duration_ms'), render: (row) => (row.processing_status === 'pending' ? '' : formatDuration(row.duration_ms)) },
  { title: '首字 / 速度', key: 'first_content_ms', width: 140, align: 'right', sorter: true, sortOrder: sortOrder('first_content_ms'), render: renderSpeed },
  { title: 'Token 入 / 出', key: 'tokens', width: 130, align: 'right', render: formatTokenPair },
  { title: '费用', key: 'cost_usd', width: 80, align: 'right', render: (row) => formatUSD(row.cost_usd) },
  { title: '重试', key: 'retry_count', width: 64, align: 'center', render: (row) => (row.retry_count > 0 ? `${row.retry_count} 次` : '') },
  { title: '访问令牌', key: 'access_token_name', width: 140, ellipsis: { tooltip: true }, render: (row) => present(row.access_token_name) },
  { title: '客户端 IP', key: 'client_ip', width: 130, ellipsis: { tooltip: true }, render: (row) => row.client_ip || '' },
  {
    title: '操作',
    key: 'actions',
    width: 86,
    fixed: 'right',
    align: 'center',
    render: (row) =>
      h(NSpace, { size: 6, justify: 'center', class: 'table-action-group' }, {
        default: () => [
          renderActionIcon({ tooltip: '查看详情', ariaLabel: '查看请求详情', icon: ReaderOutline, onClick: () => openDetail(row) }),
          renderActionIcon({
            tooltip: row.processing_status === 'pending' ? '处理中的请求不能删除' : '删除',
            ariaLabel: '删除请求日志',
            icon: TrashOutline,
            type: 'error',
            disabled: row.processing_status === 'pending',
            onClick: () => confirmDelete([row.id]),
          }),
        ],
      }),
  },
])
const scrollX = computed(() => columns.value.reduce((sum, column) => sum + Number(column.width || 0), 0))

function rowProps(row: RequestLog) {
  return {
    style: 'cursor: pointer',
    onClick: (event: MouseEvent) => {
      const target = event.target as HTMLElement | null
      if (target?.closest('.n-checkbox, input, button, a')) return
      openDetail(row)
    },
  }
}

/** 已生效的查询条件以地址栏为准，尚未点「查询」的输入不会影响自动刷新和导出 */
function appliedParams() {
  const applied = parseRequestLogQuery(route.query)
  return { ...toRequestLogParams(applied.filters, applied.sort), page: applied.page, page_size: applied.pageSize }
}

let listSequence = 0
async function loadLogs(silent = false) {
  const sequence = ++listSequence
  if (!silent) isLoading.value = true
  try {
    const res = await requestLogService.list(appliedParams())
    if (sequence !== listSequence) return
    listError.value = ''
    logs.value = res.items
    total.value = res.total
    checkedRowKeys.value = checkedRowKeys.value.filter((id) => res.items.some((item) => item.id === id))
  } catch (err) {
    if (sequence === listSequence) listError.value = getErrorMessage(err, '加载请求日志失败')
  } finally {
    if (sequence === listSequence) isLoading.value = false
  }
}

/** 筛选、排序与分页都写入地址栏，刷新或分享链接能还原同一视图 */
function navigate(nextPage: number, nextSize = pageSize.value) {
  page.value = nextPage
  pageSize.value = nextSize
  const query = toRequestLogQuery({ ...toRequestLogParams(filters.value, sort.value), page: nextPage, page_size: nextSize })
  if (JSON.stringify(query) === JSON.stringify(route.query)) void loadLogs()
  else void router.replace({ query })
}

function handleSearch() {
  navigate(1)
}

function handleReset() {
  filters.value = emptyRequestLogFilters()
  sort.value = { by: 'created_at', order: 'desc' }
  navigate(1)
}

function handleSorter(state: DataTableSortState | DataTableSortState[] | null) {
  const next = Array.isArray(state) ? state[0] : state
  sort.value =
    next && next.order
      ? { by: next.columnKey as RequestLogSortKey, order: next.order === 'ascend' ? 'asc' : 'desc' }
      : { by: 'created_at', order: 'desc' }
  navigate(1)
}

async function handleExport() {
  exporting.value = true
  try {
    await requestLogService.exportCSV(appliedParams())
  } catch (err) {
    toastApiError(err, '导出请求日志失败')
  } finally {
    exporting.value = false
  }
}

async function runDelete(action: () => Promise<{ deleted_count: number }>) {
  deleting.value = true
  try {
    const res = await action()
    checkedRowKeys.value = []
    feedback.message?.success(`已删除 ${res.deleted_count} 条请求日志`)
    const maxPage = Math.max(1, Math.ceil((total.value - res.deleted_count) / pageSize.value))
    navigate(Math.min(page.value, maxPage))
  } catch (err) {
    toastApiError(err, '删除请求日志失败')
  } finally {
    deleting.value = false
  }
}

function confirmDelete(ids: number[]) {
  const targets = [...ids]
  feedback.dialog?.warning({
    title: '删除请求日志',
    content: `将删除 ${targets.length} 条日志及其请求详情、上游调用记录和日志文件，无法恢复。用量统计不受影响。`,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: () => runDelete(() => requestLogService.delete(targets)),
  })
}

function confirmDeleteAll() {
  feedback.dialog?.warning({
    title: '清空全部请求日志',
    content: '将删除所有已结束的请求日志（不受当前筛选影响）及其详情和日志文件，无法恢复。处理中的请求会保留，用量统计不受影响。',
    positiveText: '清空',
    negativeText: '取消',
    onPositiveClick: () => runDelete(() => requestLogService.deleteAll()),
  })
}

watch(
  () => route.query,
  (query) => {
    // 离开页面时查询串会随新路由变化，不再触发加载
    if (route.name !== 'RequestLogs') return
    const parsed = parseRequestLogQuery(query)
    filters.value = parsed.filters
    sort.value = parsed.sort
    page.value = parsed.page
    pageSize.value = parsed.pageSize
    void loadLogs()
  },
  { immediate: true },
)

let refreshTimer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  void endpointStore.fetchEndpoints().catch(() => undefined)
  refreshTimer = setInterval(() => {
    // 翻到后面几页时不自动刷新，避免新请求把正在查看的行顶走
    if (autoRefresh.value && page.value === 1 && !document.hidden && !isLoading.value && !deleting.value) void loadLogs(true)
  }, 3000)
})
onUnmounted(() => {
  ++listSequence
  clearInterval(refreshTimer)
})
</script>

<style scoped>
.log-error {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

:deep(.log-cell) {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

:deep(.log-cell__main),
:deep(.log-cell__sub) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

:deep(.log-cell__sub) {
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}
</style>
