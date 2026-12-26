<template>
  <section class="panel-card">
    <header class="panel-card__header table-toolbar">
      <div class="table-toolbar__filters">
        <h3 class="panel-card__title">路由诊断</h3>
        <n-select v-model:value="model" class="table-filter-select" size="small" :options="modelOptions" filterable tag clearable placeholder="统一模型" />
        <n-select v-model:value="endpoint" class="table-filter-select" size="small" :options="endpointOptions" placeholder="客户端协议" />
        <n-select v-model:value="tokenID" class="table-filter-select" size="small" :options="tokenOptions" filterable clearable placeholder="访问令牌（可选）" />
        <n-button size="small" type="primary" secondary :disabled="!model" :loading="loading" @click="diagnose">检查</n-button>
      </div>
    </header>
    <div class="panel-card__body">
      <p class="form-hint diagnosis-hint">{{ summary }}</p>
      <n-data-table
        v-if="routes"
        :data="routes"
        :columns="columns"
        :row-key="(row: DiagnosticRoute) => row.model_config_id"
        :pagination="false"
        :scroll-x="scrollX"
      >
        <template #empty><table-empty text="没有渠道配置了该模型，可在渠道的「模型」页签中添加" /></template>
      </n-data-table>
    </div>
  </section>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { computed, h, onMounted, ref } from 'vue'
import { NButton, NDataTable, NSelect, NTag, NTooltip, type DataTableColumns, type SelectOption } from 'naive-ui'
import { apiClient } from '@/services/api'
import { modelApi } from '@/services/modelService'
import { tokensService } from '@/services/tokensService'
import { useEndpointStore } from '@/stores/endpoint'
import { toastApiError } from '@/utils/error'

interface DiagnosticRoute {
  model_config_id: number
  channel_name: string
  channel_model: string
  weight: number
  priority: number
  upstream_endpoint_type?: string
  available: boolean
  active_tier: boolean
  reasons: string[]
  keys: Array<{ id: number; name: string; available: boolean; reason: string }>
}

const endpointStore = useEndpointStore()
const model = ref<string | null>(null)
const endpoint = ref('OpenAIChatCompletions')
const tokenID = ref<number | null>(null)
const routes = ref<DiagnosticRoute[] | null>(null)
const loading = ref(false)
const modelOptions = ref<SelectOption[]>([])
const tokenOptions = ref<SelectOption[]>([])
const endpointOptions = computed(() => endpointStore.endpoints.map((item) => ({ label: item.name, value: item.type })))

const summary = computed(() => {
  if (!routes.value) return '查看某个模型的请求会走哪些渠道、为什么不可用。只检查配置和熔断状态，不会调用上游。'
  const active = routes.value.filter((item) => item.active_tier)
  const standby = routes.value.filter((item) => item.available && !item.active_tier)
  if (active.length === 0) return `共 ${routes.value.length} 条路由配置，当前没有可用路由，请求会返回 503。`
  return `共 ${routes.value.length} 条路由配置：${active.length} 条正在分配流量${standby.length ? `，${standby.length} 条备用` : ''}。`
})

const topWeight = computed(() => (routes.value || []).filter((item) => item.active_tier).reduce((sum, item) => sum + item.weight, 0))

function renderResult(row: DiagnosticRoute) {
  const label = !row.available ? '不可用' : row.active_tier ? '分配流量' : '备用'
  return h(NTag, { size: 'small', bordered: false, type: !row.available ? 'error' : row.active_tier ? 'success' : 'default' }, { default: () => label })
}

function renderKeys(row: DiagnosticRoute) {
  const usable = row.keys.filter((key) => key.available).length
  const text = h('span', `${usable} / ${row.keys.length}`)
  if (row.keys.length === 0) return text
  return h(NTooltip, null, {
    trigger: () => text,
    default: () => row.keys.map((key) => h('div', `#${key.id} ${key.name}：${key.available ? '可用' : key.reason}`)),
  })
}

const columns: DataTableColumns<DiagnosticRoute> = [
  { title: '渠道', key: 'channel_name', width: 140, ellipsis: { tooltip: true } },
  { title: '渠道模型', key: 'channel_model', width: 180, ellipsis: { tooltip: true } },
  { title: '状态', key: 'available', width: 90, align: 'center', render: renderResult },
  { title: '不可用原因', key: 'reasons', width: 220, render: (row) => row.reasons.join('；') },
  { title: '优先级', key: 'priority', width: 66, align: 'center' },
  { title: '权重', key: 'weight', width: 60, align: 'center' },
  {
    title: '流量占比',
    key: 'share',
    width: 80,
    align: 'right',
    render: (row) => (row.active_tier && topWeight.value > 0 ? `${((row.weight / topWeight.value) * 100).toFixed(0)}%` : ''),
  },
  { title: '可用密钥', key: 'keys', width: 80, align: 'center', render: renderKeys },
  {
    title: '协议转换',
    key: 'upstream_endpoint_type',
    width: 150,
    ellipsis: { tooltip: true },
    render: (row) => (row.upstream_endpoint_type ? `→ ${endpointStore.getEndpointByType(row.upstream_endpoint_type)?.name || row.upstream_endpoint_type}` : ''),
  },
]
const scrollX = columns.reduce((sum, column) => sum + Number(column.width || 0), 0)

async function diagnose() {
  if (!model.value) return
  loading.value = true
  try {
    const response = await apiClient.get<{ data: DiagnosticRoute[] }>('/admin/api/system/route-diagnosis', {
      params: { model: model.value.trim(), endpoint: endpoint.value, access_token_id: tokenID.value || undefined },
    })
    // 与实际选路顺序一致：可用的在前，再按优先级、权重降序
    routes.value = [...response.data.data].sort(
      (a, b) => Number(b.available) - Number(a.available) || b.priority - a.priority || b.weight - a.weight,
    )
  } catch (err) {
    toastApiError(err, '路由诊断失败')
  } finally {
    loading.value = false
  }
}

onMounted(async () => {
  void endpointStore.fetchEndpoints().catch(() => undefined)
  const [models, tokens] = await Promise.all([
    modelApi.list({ page: 1, page_size: 1000, sort_by: 'name', sort_order: 'asc' }).catch(() => null),
    tokensService.list({ page: 1, page_size: 1000 }).catch(() => null),
  ])
  modelOptions.value = (models?.items || []).map((item) => ({ label: item.name, value: item.name }))
  tokenOptions.value = (tokens?.items || []).map((item) => ({ label: `${item.name}（${item.token_preview}）`, value: item.id }))
})
</script>

<style scoped>
.diagnosis-hint {
  margin: 0;
}

.diagnosis-hint + * {
  margin-top: 12px;
}
</style>
