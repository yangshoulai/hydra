<template>
  <section class="panel-card">
    <header class="panel-card__header table-toolbar">
      <div class="table-toolbar__filters">
        <h3 class="panel-card__title">熔断事件</h3>
        <n-select
          v-model:value="filters.kind"
          class="table-filter-select"
          size="small"
          clearable
          placeholder="对象"
          :options="kindOptions"
          @update:value="reload"
        />
        <n-select
          v-model:value="filters.event"
          class="table-filter-select"
          size="small"
          clearable
          placeholder="事件"
          :options="eventOptions"
          @update:value="reload"
        />
      </div>
      <div class="table-toolbar__actions">
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </div>
    </header>
    <div class="panel-card__body">
      <n-data-table
        size="small"
        :columns="columns"
        :data="events"
        :loading="loading"
        :pagination="false"
        :single-line="false"
        :scroll-x="1080"
      >
        <template #empty><table-empty :text="loading ? '加载中...' : '暂无熔断事件'" /></template>
      </n-data-table>
      <div class="table-pagination">
        <n-pagination v-model:page="page" :page-size="pageSize" :item-count="total" @update:page="load" />
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { h, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { type DataTableColumns, NButton, NDataTable, NPagination, NSelect, NTag } from 'naive-ui'
import { dashboardService, type CircuitEvent } from '@/services/dashboardService'
import { getErrorMessage } from '@/utils/error'
import { feedback } from '@/services/feedback'

const router = useRouter()
const loading = ref(false)
const events = ref<CircuitEvent[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = 10
const filters = reactive({ kind: null as CircuitEvent['kind'] | null, event: null as CircuitEvent['event'] | null })

const kindOptions = [
  { label: '密钥', value: 'key' },
  { label: '渠道模型', value: 'model' },
]

const eventMeta: Record<CircuitEvent['event'], { label: string; type: 'default' | 'success' | 'error' }> = {
  cooling: { label: '冷却', type: 'error' },
  inactive: { label: '停用', type: 'error' },
  rate_limited: { label: '限流冷却', type: 'default' },
  recovered: { label: '已恢复', type: 'success' },
  manual_clear: { label: '手动清除', type: 'success' },
}
const eventOptions = Object.entries(eventMeta).map(([value, meta]) => ({ label: meta.label, value }))

function formatTime(value?: string | null) {
  return value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : ''
}

const columns: DataTableColumns<CircuitEvent> = [
  { title: '时间', key: 'created_at', width: 170, render: (row) => formatTime(row.created_at) },
  {
    title: '事件',
    key: 'event',
    width: 100,
    align: 'center',
    render: (row) => {
      const meta = eventMeta[row.event] || { label: row.event, type: 'default' as const }
      return h(NTag, { size: 'small', bordered: false, type: meta.type }, { default: () => meta.label })
    },
  },
  { title: '对象', key: 'kind', width: 90, render: (row) => (row.kind === 'key' ? `密钥 #${row.target_id}` : `配置 #${row.target_id}`) },
  { title: '渠道', key: 'channel_name', width: 150, ellipsis: { tooltip: true } },
  { title: '渠道模型', key: 'channel_model', width: 180, ellipsis: { tooltip: true } },
  { title: '失败次数', key: 'failure_count', width: 90, align: 'right', render: (row) => (row.failure_count ? String(row.failure_count) : '') },
  { title: '冷却至', key: 'until', width: 170, render: (row) => formatTime(row.until) },
  { title: '原因', key: 'reason', minWidth: 220, ellipsis: { tooltip: true } },
  {
    title: '请求',
    key: 'trace_id',
    width: 90,
    fixed: 'right',
    align: 'center',
    render: (row) =>
      row.trace_id
        ? h(
            NButton,
            { size: 'tiny', text: true, onClick: () => router.push({ path: '/logs', query: { trace_id: row.trace_id } }) },
            { default: () => '查看日志' },
          )
        : '',
  },
]

function reload() {
  page.value = 1
  void load()
}

async function load() {
  loading.value = true
  try {
    const result = await dashboardService.listCircuitEvents({
      page: page.value,
      page_size: pageSize,
      kind: filters.kind || undefined,
      event: filters.event || undefined,
    })
    events.value = result.data
    total.value = result.total
  } catch (err) {
    feedback.message?.error(getErrorMessage(err, '加载熔断事件失败'))
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>
