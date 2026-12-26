<template>
  <n-drawer v-model:show="visible" :width="1080" placement="right" :trap-focus="true" :mask-closable="true">
    <n-drawer-content title="从模型库导入" closable :native-scrollbar="false">
      <section class="panel-card">
        <header class="panel-card__header table-toolbar">
          <div class="table-toolbar__filters">
            <n-input
              v-model:value="filters.keyword"
              class="table-filter-input"
              size="small"
              clearable
              placeholder="模型 ID / 名称 / 系列"
              @keyup.enter="handleSearch"
              @clear="handleSearch"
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
              :options="vendorOptions"
              @update:value="handleSearch"
            />
            <n-select
              v-model:value="filters.capability"
              class="table-filter-select"
              size="small"
              clearable
              placeholder="能力"
              :options="CAPABILITY_OPTIONS"
              @update:value="handleSearch"
            />
            <label class="inline-switch">
              <n-switch v-model:value="filters.include_deprecated" size="small" @update:value="handleSearch" />
              <span>含已弃用</span>
            </label>
          </div>
          <div class="table-toolbar__actions">
            <n-button size="small" @click="handleSearch">查询</n-button>
          </div>
        </header>
        <div class="panel-card__body">
          <n-data-table
            v-model:checked-row-keys="checkedKeys"
            :columns="columns"
            :data="entries"
            :loading="loading"
            :pagination="false"
            :single-line="false"
            :scroll-x="1000"
            :max-height="'calc(100vh - 330px)'"
            :row-key="(row: CatalogEntry) => row.id"
          >
            <template #empty><table-empty :text="tableLocale.emptyText" /></template>
          </n-data-table>
          <div class="table-pagination">
            <n-pagination
              v-model:page="pagination.page"
              v-model:page-size="pagination.pageSize"
              :item-count="pagination.total"
              :page-sizes="[20, 50, 100]"
              show-size-picker
              @update:page="loadEntries"
              @update:page-size="handlePageSizeChange"
            />
          </div>
        </div>
      </section>

      <template #footer>
        <div class="import-footer">
          <label class="inline-switch">
            <n-switch v-model:value="autoSync" size="small" />
            <span>导入后随模型库自动更新</span>
          </label>
          <n-space>
            <n-button @click="visible = false">取消</n-button>
            <n-button type="primary" :loading="importing" :disabled="checkedKeys.length === 0" @click="handleImport">
              导入{{ checkedKeys.length ? ` ${checkedKeys.length} 个模型` : '' }}
            </n-button>
          </n-space>
        </div>
      </template>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { computed, h, reactive, ref, watch } from 'vue'
import {
  type DataTableColumns,
  type DataTableRowKey,
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NIcon,
  NInput,
  NPagination,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
} from 'naive-ui'
import { SearchOutline } from '@vicons/ionicons5'
import { catalogApi, modelApi } from '@/services/modelService'
import { feedback } from '@/services/feedback'
import type { CatalogEntry, CatalogListParams, VendorOption } from '@/types/model'
import { CAPABILITY_OPTIONS } from '@/utils/modelSpec'
import { renderCapabilityTags, renderContextCell, renderPriceCell, renderVendorCell } from '@/utils/modelRender'
import { toastApiError } from '@/utils/error'

const props = defineProps<{
  show: boolean
  vendors: VendorOption[]
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  imported: []
}>()

const visible = computed({
  get: () => props.show,
  set: (value: boolean) => emit('update:show', value),
})

const loading = ref(false)
const importing = ref(false)
const autoSync = ref(true)
const entries = ref<CatalogEntry[]>([])
const checkedKeys = ref<DataTableRowKey[]>([])

const filters = reactive<Required<Pick<CatalogListParams, 'keyword' | 'include_deprecated'>> & Pick<CatalogListParams, 'vendor' | 'capability'>>({
  keyword: '',
  vendor: null,
  capability: null,
  include_deprecated: false,
})

const pagination = reactive({ page: 1, pageSize: 20, total: 0 })

const vendorOptions = computed(() =>
  props.vendors
    .filter((item) => item.catalog_count > 0)
    .map((item) => ({ label: `${item.vendor_name}（${item.catalog_count}）`, value: item.vendor })),
)

const tableLocale = computed(() => ({
  emptyText: loading.value ? '加载中...' : '模型库为空或没有匹配的模型，请先同步模型库',
}))

const statusLabels: Record<string, string> = { deprecated: '已弃用', beta: 'Beta', alpha: 'Alpha' }

const columns = computed<DataTableColumns<CatalogEntry>>(() => [
  {
    type: 'selection',
    disabled: (row) => row.imported,
  },
  {
    title: '模型',
    key: 'id',
    minWidth: 260,
    render: (row) =>
      h('div', { class: 'model-cell-name' }, [
        h('div', { class: 'model-cell-name__row' }, [
          h('span', { class: 'inline-code' }, row.model_id),
          row.imported ? h(NTag, { size: 'small', bordered: false }, { default: () => '已导入' }) : null,
          row.status ? h(NTag, { size: 'small', bordered: false, type: 'warning' }, { default: () => statusLabels[row.status] ?? row.status }) : null,
        ]),
        row.display_name ? h('div', { class: 'muted' }, row.display_name) : null,
      ]),
  },
  {
    title: '厂商',
    key: 'vendor',
    width: 150,
    render: (row) => renderVendorCell(row.vendor, row.vendor_name),
  },
  {
    title: '能力',
    key: 'capabilities',
    width: 200,
    render: (row) => renderCapabilityTags(row),
  },
  {
    title: '上下文',
    key: 'context_window',
    width: 100,
    render: (row) => renderContextCell(row),
  },
  {
    title: '价格（输入/输出）',
    key: 'price',
    width: 150,
    render: (row) => renderPriceCell(row),
  },
  {
    title: '发布',
    key: 'release_date',
    width: 100,
    render: (row) => row.release_date || '',
  },
])

async function loadEntries() {
  loading.value = true
  try {
    const result = await catalogApi.list({
      page: pagination.page,
      page_size: pagination.pageSize,
      keyword: filters.keyword.trim() || undefined,
      vendor: filters.vendor || undefined,
      capability: filters.capability || undefined,
      include_deprecated: filters.include_deprecated || undefined,
    })
    entries.value = result.items
    pagination.total = result.total
  } catch (err) {
    toastApiError(err, '加载模型库失败')
  } finally {
    loading.value = false
  }
}

function handleSearch() {
  pagination.page = 1
  loadEntries()
}

function handlePageSizeChange() {
  pagination.page = 1
  loadEntries()
}

async function handleImport() {
  if (checkedKeys.value.length === 0) return
  importing.value = true
  try {
    const result = await modelApi.importFromCatalog(checkedKeys.value.map(String), autoSync.value)
    const skipped = result.skipped.length ? `，${result.skipped.length} 个同名模型已存在已跳过` : ''
    feedback.message?.success(`已导入 ${result.created.length} 个模型${skipped}`)
    checkedKeys.value = []
    emit('imported')
    visible.value = false
  } catch (err) {
    toastApiError(err, '导入失败')
  } finally {
    importing.value = false
  }
}

watch(
  () => props.show,
  (show) => {
    if (!show) return
    checkedKeys.value = []
    handleSearch()
  },
)
</script>

<style scoped>
.import-footer {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
</style>
