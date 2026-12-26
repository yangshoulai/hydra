<template>
  <n-drawer v-model:show="show" :width="820" :mask-closable="true">
    <n-drawer-content :title="token ? `令牌用量 · ${token.name}` : '令牌用量'" closable :native-scrollbar="false">
      <n-spin :show="loading">
        <div class="usage-stack">
          <div class="usage-toolbar">
            <n-radio-group v-model:value="days" size="small" @update:value="load">
              <n-radio-button :value="1">今天</n-radio-button>
              <n-radio-button :value="7">近 7 天</n-radio-button>
              <n-radio-button :value="30">近 30 天</n-radio-button>
            </n-radio-group>
            <n-button size="small" quaternary @click="load">刷新</n-button>
          </div>

          <div class="metric-grid usage-metrics">
            <div v-for="item in quotaMetrics" :key="item.label" class="metric-tile">
              <div class="metric-tile__label">{{ item.label }}</div>
              <div class="metric-tile__value metric-tile__value--text">{{ item.value }}</div>
              <n-progress
                v-if="item.percent !== null"
                type="line"
                :percentage="item.percent"
                :show-indicator="false"
                :height="4"
                class="usage-progress"
                :status="item.percent >= 100 ? 'error' : 'default'"
              />
              <div v-else class="metric-tile__meta">不限制</div>
            </div>
          </div>

          <section>
            <h4 class="usage-section__title">按日趋势</h4>
            <n-data-table size="small" :columns="dailyColumns" :data="report?.daily || []" :pagination="false">
              <template #empty><table-empty :text="emptyLocale.emptyText" /></template>
            </n-data-table>
          </section>

          <section>
            <h4 class="usage-section__title">按模型</h4>
            <n-data-table size="small" :columns="modelColumns" :data="report?.by_model || []" :pagination="false">
              <template #empty><table-empty :text="emptyLocale.emptyText" /></template>
            </n-data-table>
          </section>

          <section>
            <h4 class="usage-section__title">最近错误</h4>
            <n-data-table
              size="small"
              :columns="errorColumns"
              :data="report?.recent_errors || []"
              :pagination="false"
              :scroll-x="760"
            >
              <template #empty><table-empty text="期间内没有失败请求" /></template>
            </n-data-table>
          </section>
        </div>
      </n-spin>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { formatDateTime } from '@/utils/format'
import { FAILURE_STAGE_LABELS, labelOf } from '@/utils/requestLog'
import { computed, ref, watch } from 'vue'
import {
  type DataTableColumns,
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NProgress,
  NRadioButton,
  NRadioGroup,
  NSpin,
} from 'naive-ui'
import { tokensService, type Token, type TokenUsageBucket, type TokenUsageReport } from '@/services/tokensService'
import type { RequestLog } from '@/services/requestLogService'
import { formatCompactNumber, formatUSD } from '@/utils/number'
import { toastApiError } from '@/utils/error'

const props = defineProps<{ modelValue: boolean; token: Token | null }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>()

const show = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})

const loading = ref(false)
const days = ref(7)
const report = ref<TokenUsageReport | null>(null)
const emptyLocale = { emptyText: '期间内暂无调用' }

const periodLabels: Record<string, string> = { total: '累计预算', monthly: '本月预算', daily: '今日预算' }

function percent(used: number, limit: number | null | undefined): number | null {
  if (!limit) return null
  return Math.min(100, Math.round((used / limit) * 100))
}

const quotaMetrics = computed(() => {
  const limits = report.value?.limits
  const quota = report.value?.quota
  const spent = report.value?.period_spent_usd ?? quota?.period_spent_usd ?? 0
  return [
    {
      label: periodLabels[limits?.budget_period || 'total'],
      value: limits?.budget_usd ? `${formatUSD(spent) || '$0'} / ${formatUSD(limits.budget_usd)}` : formatUSD(spent) || '$0',
      percent: percent(spent, limits?.budget_usd),
    },
    {
      label: '近 1 分钟请求',
      value: limits?.rpm_limit ? `${quota?.requests_last_minute ?? 0} / ${limits.rpm_limit}` : String(quota?.requests_last_minute ?? 0),
      percent: percent(quota?.requests_last_minute ?? 0, limits?.rpm_limit),
    },
    {
      label: '近 1 分钟 Token',
      value: limits?.tpm_limit
        ? `${formatCompactNumber(quota?.tokens_last_minute ?? 0)} / ${formatCompactNumber(limits.tpm_limit)}`
        : formatCompactNumber(quota?.tokens_last_minute ?? 0),
      percent: percent(quota?.tokens_last_minute ?? 0, limits?.tpm_limit),
    },
    {
      label: '当前并发',
      value: limits?.max_concurrency ? `${quota?.in_flight ?? 0} / ${limits.max_concurrency}` : String(quota?.in_flight ?? 0),
      percent: percent(quota?.in_flight ?? 0, limits?.max_concurrency),
    },
  ]
})

function bucketColumns<T extends TokenUsageBucket>(): DataTableColumns<T> {
  return [
    { title: '请求', key: 'requests', width: 90, align: 'right', render: (row) => formatCompactNumber(row.requests) },
    {
      title: '失败',
      key: 'failed',
      width: 90,
      align: 'right',
      render: (row) => (row.failed ? `${formatCompactNumber(row.failed)}（${((row.failed / Math.max(row.requests, 1)) * 100).toFixed(1)}%）` : ''),
    },
    { title: '输入', key: 'input_tokens', width: 100, align: 'right', render: (row) => formatCompactNumber(row.input_tokens) },
    { title: '输出', key: 'output_tokens', width: 100, align: 'right', render: (row) => formatCompactNumber(row.output_tokens) },
    { title: '估算费用', key: 'cost_usd', width: 110, align: 'right', render: (row) => formatUSD(row.cost_usd) },
  ]
}

const dailyColumns: DataTableColumns<TokenUsageReport['daily'][number]> = [
  { title: '日期', key: 'date', minWidth: 120 },
  ...bucketColumns<TokenUsageReport['daily'][number]>(),
]

const modelColumns: DataTableColumns<TokenUsageReport['by_model'][number]> = [
  { title: '模型', key: 'model', minWidth: 180, ellipsis: { tooltip: true } },
  ...bucketColumns<TokenUsageReport['by_model'][number]>(),
]

const errorColumns: DataTableColumns<RequestLog> = [
  { title: '时间', key: 'created_at', width: 170, render: (row) => formatDateTime(row.created_at) },
  { title: '模型', key: 'model', width: 160, ellipsis: { tooltip: true } },
  { title: '状态码', key: 'status_code', width: 86, align: 'center', render: (row) => (row.status_code ? String(row.status_code) : '') },
  { title: '失败阶段', key: 'failure_stage', width: 130, render: (row) => labelOf(FAILURE_STAGE_LABELS, row.failure_stage) },
  { title: '错误信息', key: 'error_message', minWidth: 220, ellipsis: { tooltip: true } },
]

async function load() {
  if (!props.token) return
  loading.value = true
  try {
    report.value = await tokensService.getUsage(props.token.id, days.value)
  } catch (err) {
    toastApiError(err, '加载令牌用量失败')
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.modelValue, props.token?.id] as const,
  ([visible]) => {
    if (visible) {
      report.value = null
      load()
    }
  },
)
</script>

<style scoped>
.usage-stack {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.usage-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.usage-metrics {
  grid-template-columns: repeat(4, minmax(0, 1fr));
}

.usage-progress {
  margin-top: 8px;
}

.usage-section__title {
  margin: 0 0 8px;
  font-size: 13px;
  font-weight: 600;
}
</style>
