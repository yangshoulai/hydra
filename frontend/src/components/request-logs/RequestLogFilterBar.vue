<template>
  <n-date-picker
    v-model:value="filters.range"
    type="datetimerange"
    clearable
    size="small"
    class="log-range-picker"
    :shortcuts="rangeShortcuts"
    :time-picker-props="{ format: 'HH:mm:ss' }"
    start-placeholder="开始时间"
    end-placeholder="结束时间"
    @update:value="emit('search')"
  />
  <n-select
    v-model:value="filters.status"
    class="table-filter-select log-filter"
    size="small"
    clearable
    placeholder="状态"
    :options="statusOptions"
    @update:value="emit('search')"
  />
  <n-select
    v-model:value="filters.model"
    class="table-filter-select log-filter log-filter--wide"
    size="small"
    clearable
    filterable
    placeholder="模型"
    :options="modelOptions"
    @update:value="emit('search')"
  />
  <n-select
    v-model:value="filters.channelID"
    class="table-filter-select log-filter log-filter--wide"
    size="small"
    clearable
    filterable
    placeholder="渠道"
    :options="channelOptions"
    @update:value="emit('search')"
  />
  <n-input
    v-model:value="filters.traceID"
    class="table-filter-input log-filter--wide"
    size="small"
    clearable
    placeholder="Trace ID 前缀"
    @keyup.enter="emit('search')"
    @clear="emit('search')"
  >
    <template #prefix><n-icon><SearchOutline /></n-icon></template>
  </n-input>
  <n-button size="small" type="primary" secondary @click="emit('search')">查询</n-button>
  <n-button size="small" quaternary @click="emit('reset')">重置</n-button>
  <n-button size="small" quaternary icon-placement="right" :aria-expanded="expanded" @click="expanded = !expanded">
    更多筛选{{ advancedCount ? `（${advancedCount}）` : '' }}
    <template #icon><n-icon><ChevronUpOutline v-if="expanded" /><ChevronDownOutline v-else /></n-icon></template>
  </n-button>

  <div v-show="expanded" class="log-advanced">
    <n-select
      v-for="item in advancedSelects"
      :key="item.key"
      :value="(filters[item.key] as string | number | null)"
      class="table-filter-select log-filter"
      size="small"
      clearable
      filterable
      :placeholder="item.placeholder"
      :options="item.options"
      @update:value="(value: string | number | null) => setSelect(item.key, value)"
    />
    <n-input-number
      v-for="item in advancedNumbers"
      :key="item.key"
      v-model:value="filters[item.key]"
      class="log-number-filter"
      size="small"
      clearable
      :show-button="false"
      :min="item.min"
      :max="item.max"
      :precision="0"
      :placeholder="item.placeholder"
      @keyup.enter="emit('search')"
      @clear="emit('search')"
    />
    <n-input
      v-model:value="filters.clientIP"
      class="table-filter-input log-filter"
      size="small"
      clearable
      placeholder="客户端 IP"
      @keyup.enter="emit('search')"
      @clear="emit('search')"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { NButton, NDatePicker, NIcon, NInput, NInputNumber, NSelect, type SelectOption } from 'naive-ui'
import { ChevronDownOutline, ChevronUpOutline, SearchOutline } from '@vicons/ionicons5'
import { channelApi } from '@/services/channelService'
import { modelApi } from '@/services/modelService'
import { tokensService } from '@/services/tokensService'
import { useEndpointStore } from '@/stores/endpoint'
import { FAILURE_SCOPE_LABELS, FAILURE_STAGE_LABELS, FAILURE_TYPE_LABELS, REQUEST_STATUS_LABELS } from '@/utils/requestLog'
import { advancedFilterCount, type RequestLogFilters } from '@/utils/requestLogFilters'

const filters = defineModel<RequestLogFilters>('filters', { required: true })
const emit = defineEmits<{ search: []; reset: [] }>()

const endpointStore = useEndpointStore()
const advancedCount = computed(() => advancedFilterCount(filters.value))
// 从链接带入高级条件时直接展开，避免「看不到为什么被筛掉」
const expanded = ref(advancedCount.value > 0)

const toOptions = (labels: Record<string, string>): SelectOption[] => Object.entries(labels).map(([value, label]) => ({ value, label }))
const flagOptions = (yes: string, no: string): SelectOption[] => [{ label: yes, value: 'true' }, { label: no, value: 'false' }]

const statusOptions = toOptions(REQUEST_STATUS_LABELS)
const modelOptions = ref<SelectOption[]>([])
const channelOptions = ref<SelectOption[]>([])
const tokenOptions = ref<SelectOption[]>([])

type SelectKey = 'accessTokenID' | 'endpointType' | 'stream' | 'converted' | 'hasRetry' | 'failureStage' | 'failureType' | 'failureScope'
const advancedSelects = computed<Array<{ key: SelectKey; placeholder: string; options: SelectOption[] }>>(() => [
  { key: 'accessTokenID', placeholder: '访问令牌', options: tokenOptions.value },
  { key: 'endpointType', placeholder: '客户端协议', options: endpointStore.endpoints.map((item) => ({ label: item.name, value: item.type })) },
  { key: 'converted', placeholder: '协议转换', options: flagOptions('经过转换', '未转换') },
  { key: 'stream', placeholder: '调用方式', options: flagOptions('流式', '非流式') },
  { key: 'hasRetry', placeholder: '重试', options: flagOptions('有重试', '无重试') },
  { key: 'failureStage', placeholder: '失败阶段', options: toOptions(FAILURE_STAGE_LABELS) },
  { key: 'failureType', placeholder: '熔断影响', options: toOptions(FAILURE_TYPE_LABELS) },
  { key: 'failureScope', placeholder: '失败范围', options: toOptions(FAILURE_SCOPE_LABELS) },
])

const advancedNumbers: Array<{ key: 'statusCode' | 'minDurationMS' | 'minFirstMS'; placeholder: string; min: number; max?: number }> = [
  { key: 'statusCode', placeholder: '状态码', min: 100, max: 599 },
  { key: 'minDurationMS', placeholder: '耗时 ≥ ms', min: 0 },
  { key: 'minFirstMS', placeholder: '首字 ≥ ms', min: 0 },
]

function setSelect(key: SelectKey, value: string | number | null) {
  Object.assign(filters.value, { [key]: value })
  emit('search')
}

const HOUR = 3600_000
const recent = (ms: number) => (): [number, number] => [Date.now() - ms, Date.now()]
const rangeShortcuts = {
  '近 15 分钟': recent(HOUR / 4),
  '近 1 小时': recent(HOUR),
  '近 24 小时': recent(24 * HOUR),
  '近 7 天': recent(7 * 24 * HOUR),
  今天: (): [number, number] => [new Date().setHours(0, 0, 0, 0), new Date().setHours(23, 59, 59, 999)],
}

// 选项加载失败时仍可用其它条件查询
async function loadOptions() {
  const page = { page: 1, page_size: 1000 }
  void endpointStore.fetchEndpoints().catch(() => undefined)
  const [models, channels, tokens] = await Promise.all([
    modelApi.list(page).catch(() => null),
    channelApi.list(page).catch(() => null),
    tokensService.list(page).catch(() => null),
  ])
  modelOptions.value = (models?.items || []).map((item) => ({ label: item.name, value: item.name }))
  channelOptions.value = (channels?.items || []).map((item) => ({ label: item.name, value: item.id }))
  tokenOptions.value = (tokens?.items || []).map((item) => ({ label: item.name, value: item.id }))
}

onMounted(loadOptions)
</script>

<style scoped>
.log-range-picker {
  width: 320px;
  flex: 0 0 320px;
}

.log-filter {
  width: 128px !important;
  flex: 0 0 128px;
}

.log-filter--wide {
  width: 160px !important;
  flex: 0 0 160px;
}

.log-number-filter {
  width: 128px;
  flex: 0 0 128px;
}

/* 高级条件独占一行，展开时不挤动常用条件 */
.log-advanced {
  flex: 1 0 100%;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding-top: 8px;
  border-top: 1px dashed var(--hydra-border);
}

@media (max-width: 680px) {
  .log-range-picker,
  .log-filter,
  .log-filter--wide,
  .log-number-filter {
    width: 100% !important;
    flex: 1 1 100%;
  }
}
</style>
