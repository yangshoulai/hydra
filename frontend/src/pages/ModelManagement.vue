<template>
  <div class="app-page">
    <div class="metric-grid">
      <div class="metric-tile">
        <div class="metric-tile__label">统一模型</div>
        <div class="metric-tile__value">{{ stats?.total ?? '—' }}</div>
        <div class="metric-tile__meta">可路由 {{ stats?.routable ?? 0 }} 个</div>
      </div>
      <div class="metric-tile">
        <div class="metric-tile__label">已关联模型库</div>
        <div class="metric-tile__value">{{ stats?.linked ?? '—' }}</div>
        <div class="metric-tile__meta">自动更新 {{ stats?.auto_sync ?? 0 }} 个</div>
      </div>
      <div class="metric-tile">
        <div class="metric-tile__label">模型库</div>
        <div class="metric-tile__value">{{ catalogStatus?.total ?? '—' }}</div>
        <div class="metric-tile__meta">来源 models.dev</div>
      </div>
      <div class="metric-tile">
        <div class="metric-tile__label">上次同步</div>
        <div class="metric-tile__value metric-tile__value--text">{{ lastSyncText }}</div>
        <div class="metric-tile__meta" :class="{ 'metric-tile__meta--error': catalogStatus?.last_error }">{{ syncMetaText }}</div>
      </div>
    </div>

    <section class="panel-card">
      <header class="panel-card__header table-toolbar">
        <div class="table-toolbar__filters">
          <n-input
            v-model:value="filters.name"
            class="table-filter-input"
            size="small"
            clearable
            placeholder="模型名称"
            @keyup.enter="handleSearch"
          >
            <template #prefix>
              <n-icon><SearchOutline /></n-icon>
            </template>
          </n-input>
          <n-select
            v-model:value="filters.vendor"
            class="table-filter-select"
            size="small"
            clearable
            filterable
            placeholder="厂商"
            :options="vendorFilterOptions"
          />
          <n-select
            v-model:value="filters.capability"
            class="table-filter-select"
            size="small"
            clearable
            placeholder="能力"
            :options="CAPABILITY_OPTIONS"
          />
          <n-button size="small" type="primary" secondary @click="handleSearch">查询</n-button>
          <n-button size="small" quaternary @click="handleReset">重置</n-button>
        </div>
        <div class="table-toolbar__actions">
          <n-button-group size="small">
            <n-button :loading="syncing" @click="handleSync">
              <template #icon>
                <n-icon><RefreshOutline /></n-icon>
              </template>
              同步模型库
            </n-button>
            <n-popover v-model:show="showSyncSettings" trigger="click" placement="bottom-end" :width="300">
              <template #trigger>
                <n-button aria-label="模型库同步设置">
                  <template #icon>
                    <n-icon><SettingsOutline /></n-icon>
                  </template>
                </n-button>
              </template>
              <div class="sync-settings">
                <div class="sync-settings__title">自动同步</div>
                <div class="sync-settings__row">
                  <span>定时从模型库更新</span>
                  <n-switch v-model:value="syncSettings.auto_sync" size="small" />
                </div>
                <div class="sync-settings__row">
                  <span>同步间隔</span>
                  <n-input-number
                    v-model:value="syncSettings.interval_hours"
                    size="small"
                    :min="1"
                    :max="720"
                    :disabled="!syncSettings.auto_sync"
                    style="width: 120px"
                  >
                    <template #suffix>小时</template>
                  </n-input-number>
                </div>
                <p class="form-hint">仅更新开启「自动更新」的模型；手动维护的元数据不受影响。</p>
                <n-space justify="end">
                  <n-button size="small" type="primary" :loading="savingSettings" @click="handleSaveSyncSettings">保存</n-button>
                </n-space>
              </div>
            </n-popover>
          </n-button-group>
          <n-button size="small" @click="openCreate">
            <template #icon>
              <n-icon><AddOutline /></n-icon>
            </template>
            手动添加
          </n-button>
          <n-button size="small" type="primary" @click="showCatalogDrawer = true">
            <template #icon>
              <n-icon><LibraryOutline /></n-icon>
            </template>
            从模型库导入
          </n-button>
        </div>
      </header>
      <div class="panel-card__body">
        <n-data-table
          :columns="columns"
          :data="models"
          :pagination="false"
          :loading="loading"
          :locale="tableLocale"
          :single-line="false"
          :scroll-x="1350"
          :row-key="(row: Model) => row.id"
          @update:sorter="handleSorterChange"
        />

        <div class="table-pagination">
          <n-pagination
            v-model:page="pagination.page"
            v-model:page-size="pagination.pageSize"
            :item-count="pagination.total"
            :page-sizes="[10, 20, 50]"
            show-size-picker
            @update:page="loadModels"
            @update:page-size="handlePageSizeChange"
          />
        </div>
      </div>
    </section>

    <ModelEditorDrawer v-model:show="showEditor" :model="editingModel" :vendors="vendors" @saved="refreshAll" />
    <ModelCatalogDrawer v-model:show="showCatalogDrawer" :vendors="vendors" @imported="refreshAll" />
    <ModelChannelsDrawer :model-id="selectedModelId" :model-name="selectedModelName" v-model:show="showChannelsDrawer" />
  </div>
</template>

<script setup lang="ts">
import { computed, h, onMounted, reactive, ref } from 'vue'
import { useRouteSearch } from '@/composables/useRouteSearch'
import {
  type DataTableColumns,
  NButton,
  NButtonGroup,
  NDataTable,
  NIcon,
  NInput,
  NInputNumber,
  NPagination,
  NPopover,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
  NTooltip,
} from 'naive-ui'
import {
  AddOutline,
  CopyOutline,
  LayersOutline,
  LibraryOutline,
  PencilOutline,
  RefreshOutline,
  SearchOutline,
  SettingsOutline,
  TrashOutline,
} from '@vicons/ionicons5'
import { catalogApi, modelApi } from '@/services/modelService'
import type { CatalogStatus, Model, ModelCapability, ModelListParams, ModelStats, VendorOption } from '@/types/model'
import ModelChannelsDrawer from '@/components/ModelChannelsDrawer.vue'
import ModelEditorDrawer from '@/components/ModelEditorDrawer.vue'
import ModelCatalogDrawer from '@/components/ModelCatalogDrawer.vue'
import { CAPABILITY_OPTIONS } from '@/utils/modelSpec'
import { renderCapabilityTags, renderContextCell, renderPriceCell, renderVendorCell } from '@/utils/modelRender'
import { toastApiError } from '@/utils/error'
import { feedback } from '@/services/feedback'

type SortKey = NonNullable<ModelListParams['sort_by']>

const loading = ref(false)
const syncing = ref(false)
const savingSettings = ref(false)

const models = ref<Model[]>([])
const vendors = ref<VendorOption[]>([])
const stats = ref<ModelStats | null>(null)
const catalogStatus = ref<CatalogStatus | null>(null)

const showEditor = ref(false)
const showCatalogDrawer = ref(false)
const showChannelsDrawer = ref(false)
const showSyncSettings = ref(false)
const editingModel = ref<Model | null>(null)
const selectedModelId = ref(0)
const selectedModelName = ref('')

const filters = reactive({
  name: '',
  vendor: null as string | null,
  capability: null as ModelCapability | null,
})

const sortState = reactive({
  columnKey: '' as SortKey | '',
  order: false as false | 'asc' | 'desc',
})

const pagination = reactive({ page: 1, pageSize: 20, total: 0 })

const syncSettings = reactive({ auto_sync: true, interval_hours: 24 })

const vendorNameMap = computed(() => new Map(vendors.value.map((item) => [item.vendor, item.vendor_name])))
const vendorFilterOptions = computed(() =>
  vendors.value
    .filter((item) => item.model_count > 0)
    .map((item) => ({ label: `${item.vendor_name}（${item.model_count}）`, value: item.vendor })),
)

const tableLocale = computed(() => ({
  emptyText: loading.value ? '加载中...' : '暂无模型，可从模型库导入或手动添加',
}))

function formatRelative(value: string | null | undefined): string {
  if (!value) return '从未同步'
  const diff = Date.now() - new Date(value).getTime()
  const minutes = Math.floor(diff / 60_000)
  if (minutes < 1) return '刚刚'
  if (minutes < 60) return `${minutes} 分钟前`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} 小时前`
  return `${Math.floor(hours / 24)} 天前`
}

const lastSyncText = computed(() => (syncing.value || catalogStatus.value?.running ? '同步中…' : formatRelative(catalogStatus.value?.last_synced_at)))
const syncMetaText = computed(() => {
  const status = catalogStatus.value
  if (!status) return ''
  if (status.last_error) return `失败：${status.last_error}`
  if (!status.auto_sync) return '自动同步已关闭'
  return `每 ${status.interval_hours} 小时自动同步`
})

function sortOrderOf(key: SortKey) {
  if (sortState.columnKey !== key || !sortState.order) return false
  return sortState.order === 'asc' ? 'ascend' : 'descend'
}

const columns = computed<DataTableColumns<Model>>(() => [
  { title: 'ID', key: 'id', width: 70, sorter: true, sortOrder: sortOrderOf('id') },
  {
    title: '模型',
    key: 'name',
    minWidth: 240,
    sorter: true,
    sortOrder: sortOrderOf('name'),
    render: (row) =>
      h('div', { class: 'model-cell-name' }, [
        h('div', { class: 'model-cell-name__row' }, [
          h('span', { class: 'inline-code' }, row.name),
          renderActionIcon({
            tooltip: '复制模型名',
            ariaLabel: `复制模型名 ${row.name}`,
            icon: CopyOutline,
            onClick: (event) => handleCopyModelName(row, event),
          }),
        ]),
        row.display_name && row.display_name !== row.name ? h('div', { class: 'muted' }, row.display_name) : null,
      ]),
  },
  {
    title: '可调用',
    key: 'available',
    width: 86,
    align: 'center',
    render: (row) => {
      const tag = h(NTag, { size: 'small', bordered: false, type: row.available ? 'success' : 'default' }, { default: () => (row.available ? '可用' : '不可用') })
      const tip = row.available
        ? '已出现在 /v1/models，可被客户端调用'
        : (row.channel_count ?? 0) > 0
          ? '已配置渠道，但没有启用的渠道 / 渠道模型、匹配密钥分组的可用密钥或端点类型，或已全部熔断'
          : '尚未配置任何渠道，不会出现在 /v1/models'
      return h(NTooltip, null, { trigger: () => tag, default: () => tip })
    },
  },
  {
    title: '厂商',
    key: 'vendor',
    width: 150,
    sorter: true,
    sortOrder: sortOrderOf('vendor'),
    render: (row) => renderVendorCell(row.vendor, vendorNameMap.value.get(row.vendor)),
  },
  { title: '能力', key: 'capabilities', width: 200, render: (row) => renderCapabilityTags(row) },
  {
    title: '上下文',
    key: 'context_window',
    width: 100,
    sorter: true,
    sortOrder: sortOrderOf('context_window'),
    render: (row) => renderContextCell(row),
  },
  {
    title: '价格（输入/输出）',
    key: 'input_price',
    width: 150,
    sorter: true,
    sortOrder: sortOrderOf('input_price'),
    render: (row) => renderPriceCell(row),
  },
  { title: '渠道', key: 'channel_count', width: 70, align: 'center', render: (row) => row.channel_count ?? 0 },
  {
    title: '元数据',
    key: 'auto_sync',
    width: 96,
    render: (row) => {
      const linked = Boolean(row.catalog_id)
      const label = row.auto_sync ? (linked ? '自动更新' : '待匹配') : '手动维护'
      const tag = h(NTag, { size: 'small', bordered: false, type: row.auto_sync && linked ? 'success' : 'default' }, { default: () => label })
      const tip = linked
        ? `模型库：${row.catalog_id}`
        : row.auto_sync
          ? '未在模型库中找到同名模型，同步时会继续尝试匹配'
          : '元数据由管理员手动维护'
      return h(NTooltip, null, { trigger: () => tag, default: () => tip })
    },
  },
  {
    title: '操作',
    key: 'actions',
    width: 120,
    fixed: 'right',
    align: 'center',
    render: (row) =>
      h(NSpace, { size: 4, justify: 'center', class: 'table-action-group' }, {
        default: () => [
          renderActionIcon({ tooltip: '关联渠道', ariaLabel: `查看模型 ${row.name} 的关联渠道`, icon: LayersOutline, onClick: () => handleViewChannels(row) }),
          renderActionIcon({ tooltip: '编辑', ariaLabel: `编辑模型 ${row.name}`, icon: PencilOutline, onClick: () => openEdit(row) }),
          renderActionIcon({ tooltip: '删除', ariaLabel: `删除模型 ${row.name}`, icon: TrashOutline, type: 'error', onClick: () => handleDelete(row) }),
        ],
      }),
  },
])

function renderActionIcon(options: {
  tooltip: string
  ariaLabel: string
  icon: typeof CopyOutline
  type?: 'default' | 'error'
  onClick: (event: MouseEvent) => void
}) {
  return h(NTooltip, null, {
    trigger: () =>
      h(
        NButton,
        {
          class: 'table-action-btn',
          size: 'tiny',
          quaternary: true,
          circle: true,
          type: options.type ?? 'default',
          'aria-label': options.ariaLabel,
          onClick: options.onClick,
        },
        { icon: () => h(NIcon, null, { default: () => h(options.icon) }) },
      ),
    default: () => options.tooltip,
  })
}

function handleSorterChange(sorter: { columnKey: string; order: 'ascend' | 'descend' | false } | null) {
  if (sorter?.columnKey && sorter.order) {
    sortState.columnKey = sorter.columnKey as SortKey
    sortState.order = sorter.order === 'ascend' ? 'asc' : 'desc'
  } else {
    sortState.columnKey = ''
    sortState.order = false
  }
  pagination.page = 1
  loadModels()
}

function handleSearch() {
  pagination.page = 1
  loadModels()
}

function handleReset() {
  filters.name = ''
  filters.vendor = null
  filters.capability = null
  handleSearch()
}

function handlePageSizeChange() {
  pagination.page = 1
  loadModels()
}

async function loadModels() {
  loading.value = true
  try {
    const params: ModelListParams = {
      page: pagination.page,
      page_size: pagination.pageSize,
      name: filters.name.trim() || undefined,
      vendor: filters.vendor || undefined,
      capability: filters.capability || undefined,
    }
    if (sortState.columnKey && sortState.order) {
      params.sort_by = sortState.columnKey
      params.sort_order = sortState.order
    }
    const result = await modelApi.list(params)
    models.value = result.items
    pagination.total = result.total
  } catch (err) {
    toastApiError(err, '加载模型列表失败')
  } finally {
    loading.value = false
  }
}

async function loadMeta() {
  const [vendorResult, statsResult, statusResult] = await Promise.allSettled([modelApi.vendors(), modelApi.stats(), catalogApi.status()])
  if (vendorResult.status === 'fulfilled') vendors.value = vendorResult.value
  if (statsResult.status === 'fulfilled') stats.value = statsResult.value
  if (statusResult.status === 'fulfilled') {
    catalogStatus.value = statusResult.value
    syncSettings.auto_sync = statusResult.value.auto_sync
    syncSettings.interval_hours = statusResult.value.interval_hours
  }
}

function refreshAll() {
  loadModels()
  loadMeta()
}

async function handleSync() {
  syncing.value = true
  try {
    const result = await catalogApi.sync()
    const changes = result.models_linked + result.models_updated
    feedback.message?.success(
      `模型库已同步 ${result.catalog_total} 个模型${changes ? `，更新 ${changes} 个统一模型` : ''}`,
    )
    refreshAll()
  } catch (err) {
    toastApiError(err, '同步失败')
    loadMeta()
  } finally {
    syncing.value = false
  }
}

async function handleSaveSyncSettings() {
  savingSettings.value = true
  try {
    catalogStatus.value = await catalogApi.updateSettings({
      auto_sync: syncSettings.auto_sync,
      interval_hours: syncSettings.interval_hours,
      source_url: catalogStatus.value?.source_url ?? '',
    })
    feedback.message?.success('同步设置已保存')
    showSyncSettings.value = false
  } catch (err) {
    toastApiError(err, '保存失败')
  } finally {
    savingSettings.value = false
  }
}

function openCreate() {
  editingModel.value = null
  showEditor.value = true
}

function openEdit(model: Model) {
  editingModel.value = model
  showEditor.value = true
}

function handleDelete(model: Model) {
  feedback.dialog?.warning({
    title: '确认删除',
    content: `确定删除模型“${model.name}”吗？`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await modelApi.delete(model.id)
        feedback.message?.success('删除成功')
        refreshAll()
      } catch (err) {
        toastApiError(err, '删除失败')
      }
    },
  })
}

function handleViewChannels(model: Model) {
  selectedModelId.value = model.id
  selectedModelName.value = model.name
  showChannelsDrawer.value = true
}

function handleCopyModelName(model: Model, event: MouseEvent) {
  event.stopPropagation()
  navigator.clipboard
    .writeText(model.name)
    .then(() => feedback.message?.success(`已复制模型名：${model.name}`))
    .catch(() => feedback.message?.error('复制失败'))
}

let routeSearchApplied = false
useRouteSearch({
  search: (keyword) => {
    filters.name = keyword
    pagination.page = 1
    routeSearchApplied = true
    loadModels()
  },
  open: (id) => {
    modelApi
      .get(id)
      .then((model) => openEdit(model))
      .catch(() => feedback.message?.error('打开模型失败'))
  },
})

onMounted(() => {
  if (routeSearchApplied) loadMeta()
  else refreshAll()
})
</script>

<style scoped>
.sync-settings {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 4px 2px;
}

.sync-settings__title {
  font-size: 13px;
  font-weight: 650;
}

.sync-settings__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
}
</style>
