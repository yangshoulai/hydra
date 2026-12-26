<template>
  <div class="app-page">
    <n-alert v-if="listError" type="error" :bordered="false">
      <n-space align="center" justify="space-between" style="width: 100%">
        <span>{{ listError }}</span>
        <n-button text type="error" @click="loadTokens">重试</n-button>
      </n-space>
    </n-alert>

    <section class="panel-card">
      <header class="panel-card__header table-toolbar">
        <div class="table-toolbar__filters">
          <n-input
            v-model:value="filters.name"
            class="table-filter-input"
            size="small"
            clearable
            placeholder="令牌名称"
            @keyup.enter="handleSearch"
          >
            <template #prefix>
              <n-icon>
                <SearchOutline />
              </n-icon>
            </template>
          </n-input>
          <n-select
            v-model:value="filters.status"
            class="table-filter-select"
            size="small"
            clearable
            placeholder="状态"
            :options="statusOptions"
            @update:value="handleSearch"
          />
          <n-button size="small" type="primary" secondary @click="handleSearch">查询</n-button>
          <n-button size="small" quaternary @click="handleReset">重置</n-button>
        </div>
        <div class="table-toolbar__actions">
          <n-button size="small" type="primary" @click="openEditor(null)">
            <template #icon>
              <n-icon>
                <AddOutline />
              </n-icon>
            </template>
            新建令牌
          </n-button>
        </div>
      </header>
      <div class="panel-card__body">
        <n-data-table
          :columns="columns"
          :data="tokens"
          :loading="isLoading"
          :pagination="false"
          :single-line="false"
          :scroll-x="1790"
          :row-key="(row: Token) => row.id"
          @update:sorter="handleSorterChange"
        >
          <template #empty><table-empty :text="tableLocale.emptyText" /></template>
        </n-data-table>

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

    <token-editor-drawer v-model:show="showEditor" :token="editingToken" :model-options="modelOptions" @saved="loadTokens" />
    <token-usage-drawer v-model="showUsageDrawer" :token="usageToken" />
  </div>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { computed, h, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import {
  type DataTableColumns,
  NAlert,
  NButton,
  NIcon,
  NInput,
  NPagination,
  NSelect,
  NSpace,
  NTag,
  NText,
  NTooltip,
  useDialog,
  useMessage,
} from 'naive-ui'
import {
  AddOutline,
  BarChartOutline,
  CopyOutline,
  PencilOutline,
  PowerOutline,
  ReaderOutline,
  SearchOutline,
  TrashOutline,
} from '@vicons/ionicons5'
import { tokensService, type Token, type TokenListParams } from '@/services/tokensService'
import TokenEditorDrawer from '@/components/token/TokenEditorDrawer.vue'
import TokenUsageDrawer from '@/components/token/TokenUsageDrawer.vue'
import { summarizeTokenLimits } from '@/utils/tokenLimits'
import { modelApi } from '@/services/modelService'
import { getErrorMessage, toastApiError } from '@/utils/error'
import { formatDateTime } from '@/utils/format'
import { renderActionIcon } from '@/utils/tableActions'
import { useRouteSearch } from '@/composables/useRouteSearch'
import { formatCompactNumber, formatUSD } from '@/utils/number'

const router = useRouter()
const dialog = useDialog()
const message = useMessage()

const isLoading = ref(false)
const listError = ref('')
const showEditor = ref(false)
const editingToken = ref<Token | null>(null)
const showUsageDrawer = ref(false)
const usageToken = ref<Token | null>(null)

const tokens = ref<Token[]>([])
const modelOptions = ref<Array<{ label: string; value: string }>>([])

const allModelNames = computed(() => modelOptions.value.map((item) => item.value))

const sortState = reactive({
  columnKey: 'created_at' as 'id' | 'status' | 'created_at' | 'last_used_at',
  order: 'desc' as 'asc' | 'desc',
})

const filters = reactive<TokenListParams>({
  name: '',
  status: null,
})

const statusOptions = [
  { label: '启用', value: 'active' },
  { label: '停用', value: 'disabled' },
]

const tableLocale = computed(() => ({
  emptyText: isLoading.value ? '加载中...' : filters.name || filters.status ? '没有符合条件的令牌' : '还没有访问令牌，新建后即可用于客户端调用',
}))

const pagination = reactive({
  page: 1,
  pageSize: 20,
  total: 0,
  showSizePicker: true,
  pageSizes: [10, 20, 50],
  onChange: (page: number) => {
    pagination.page = page
    loadTokens()
  },
  onUpdatePageSize: (size: number) => {
    pagination.pageSize = size
    pagination.page = 1
    loadTokens()
  },
})

function getSortOrder(key: string) {
  if (sortState.columnKey === key) {
    return sortState.order === 'asc' ? 'ascend' : 'descend'
  }
  return false
}

function getTokenAvailableModels(row: Token) {
  if (row.allowed_models?.length) {
    return row.allowed_models
  }
  return allModelNames.value
}

function renderTokenModelsTooltip(row: Token) {
  const isUnrestricted = !row.allowed_models || row.allowed_models.length === 0
  const models = [...getTokenAvailableModels(row)].sort((a, b) => a.localeCompare(b))

  if (models.length === 0) {
    return isUnrestricted ? '不限制模型，当前暂无可展示的模型' : '当前未配置可用模型'
  }

  return h('div', { class: 'token-model-tooltip' }, [
    h('div', { class: 'token-model-tooltip__head' }, `${isUnrestricted ? '全部模型' : '可用模型'} · ${models.length} 个`),
    h('div', models.join('、')),
  ])
}

const columns = computed<DataTableColumns<Token>>(() => [
  {
    title: 'ID',
    key: 'id',
    width: 70,
    fixed: 'left',
    sortable: true,
    sorter: 'default',
    sortOrder: getSortOrder('id'),
  },
  {
    title: '名称',
    key: 'name',
    width: 180,
    fixed: 'left',
    ellipsis: { tooltip: true },
  },
  {
    title: '状态',
    key: 'status',
    width: 90,
    align: 'center',
    sortable: true,
    sorter: 'default',
    sortOrder: getSortOrder('status'),
    render: (row) => {
      const isExpired = row.expires_at ? new Date(row.expires_at).getTime() < Date.now() : false
      const text = isExpired ? '已过期' : row.status === 'active' ? '启用' : '停用'
      const type = isExpired ? 'error' : row.status === 'active' ? 'success' : 'default'
      return h(NTag, { size: 'small', type, bordered: false }, { default: () => text })
    },
  },
  {
    title: '令牌',
    key: 'token_preview',
    width: 190,
    render: (row) => h(NText, { code: true, style: 'font-size: 12px' }, { default: () => row.token_preview }),
  },
  {
    title: '可用模型',
    key: 'allowed_models',
    width: 100,
    align: 'center',
    render: (row) => {
      const isUnrestricted = !row.allowed_models || row.allowed_models.length === 0
      const summary = isUnrestricted ? '全部' : `${row.allowed_models.length} 个`

      return h(
        NTooltip,
        { placement: 'top' },
        {
          trigger: () =>
            h(
              NTag,
              {
                size: 'small',
                bordered: false,
                style: 'cursor: help;',
              },
              { default: () => summary },
            ),
          default: () => renderTokenModelsTooltip(row),
        },
      )
    },
  },
  {
    title: 'Token 用量',
    key: 'token_usage',
    width: 150,
    align: 'right',
    render: (row) => `${formatCompactNumber(row.prompt_tokens)} / ${formatCompactNumber(row.completion_tokens)}`,
  },
  {
    title: '估算费用',
    key: 'cost_usd',
    width: 110,
    align: 'right',
    render: (row) => formatUSD(row.cost_usd ?? 0),
  },
  {
    title: '配额',
    key: 'limits',
    width: 200,
    ellipsis: { tooltip: true },
    render: (row) => summarizeTokenLimits(row),
  },
  {
    title: '过期时间',
    key: 'expires_at',
    width: 170,
    align: 'center',
    render: (row) => formatDateTime(row.expires_at) || '永不过期',
  },
  {
    title: '创建时间',
    key: 'created_at',
    width: 170,
    align: 'center',
    sortable: true,
    sorter: 'default',
    sortOrder: getSortOrder('created_at'),
    render: (row) => formatDateTime(row.created_at),
  },
  {
    title: '最后使用',
    key: 'last_used_at',
    width: 170,
    align: 'center',
    sortable: true,
    sorter: 'default',
    sortOrder: getSortOrder('last_used_at'),
    render: (row) => formatDateTime(row.last_used_at),
  },
  {
    title: '操作',
    key: 'actions',
    width: 190,
    fixed: 'right',
    align: 'center',
    render: (row) =>
      h(NSpace, { size: 4, justify: 'center', class: 'table-action-group' }, {
        default: () => [
          renderActionIcon({
            tooltip: '复制令牌',
            ariaLabel: `复制令牌 ${row.name}`,
            icon: CopyOutline,
            onClick: () => handleCopyTokenFromList(row),
          }),
          renderActionIcon({
            tooltip: '用量',
            ariaLabel: `查看令牌 ${row.name} 的用量`,
            icon: BarChartOutline,
            onClick: () => openUsageDrawer(row),
          }),
          renderActionIcon({
            tooltip: '编辑',
            ariaLabel: `编辑令牌 ${row.name}`,
            icon: PencilOutline,
            onClick: () => openEditor(row),
          }),
          renderActionIcon({
            tooltip: '请求日志',
            ariaLabel: `查看令牌 ${row.name} 的请求日志`,
            icon: ReaderOutline,
            onClick: () => void router.push({ path: '/logs', query: { access_token_id: String(row.id) } }),
          }),
          renderActionIcon({
            tooltip: row.status === 'active' ? '停用' : '启用',
            ariaLabel: `${row.status === 'active' ? '停用' : '启用'}令牌 ${row.name}`,
            icon: PowerOutline,
            onClick: () => handleToggleStatus(row),
          }),
          renderActionIcon({
            tooltip: '删除',
            ariaLabel: `删除令牌 ${row.name}`,
            icon: TrashOutline,
            type: 'error',
            onClick: () => handleDelete(row),
          }),
        ],
      }),
  },
])

function handleSorterChange(sorter: { columnKey: string; order: 'ascend' | 'descend' | false }) {
  if (sorter.columnKey) {
    sortState.columnKey = sorter.columnKey as 'id' | 'status' | 'created_at' | 'last_used_at'
    sortState.order = sorter.order === 'ascend' ? 'asc' : sorter.order === 'descend' ? 'desc' : 'desc'
  } else {
    sortState.columnKey = 'created_at'
    sortState.order = 'desc'
  }

  pagination.page = 1
  loadTokens()
}

function handleSearch() {
  pagination.page = 1
  loadTokens()
}

function handleReset() {
  filters.name = ''
  filters.status = null
  pagination.page = 1
  loadTokens()
}

async function loadModelOptions() {
  try {
    const result = await modelApi.list({ page: 1, page_size: 1000 })
    modelOptions.value = result.items.map((item) => ({
      label: item.name,
      value: item.name,
    }))
  } catch {
    message.error('加载模型选项失败')
  }
}

async function loadTokens() {
  isLoading.value = true
  listError.value = ''
  try {
    const params: TokenListParams = {
      page: pagination.page,
      page_size: pagination.pageSize,
      name: filters.name || undefined,
      status: filters.status || undefined,
      sort_by: sortState.columnKey,
      sort_order: sortState.order,
    }

    const result = await tokensService.list(params)
    tokens.value = result.items
    pagination.total = result.total
  } catch (err) {
    listError.value = getErrorMessage(err, '加载令牌列表失败')
  } finally {
    isLoading.value = false
  }
}

function openEditor(token: Token | null) {
  editingToken.value = token
  showEditor.value = true
}

async function handleCopyTokenFromList(token: Token) {
  try {
    await navigator.clipboard.writeText(token.token)
    message.success('令牌已复制')
  } catch {
    message.error('复制失败，请手动复制')
  }
}

function openUsageDrawer(token: Token) {
  usageToken.value = token
  showUsageDrawer.value = true
}

async function setStatus(token: Token, status: 'active' | 'disabled') {
  try {
    await tokensService.update(token.id, { status })
    message.success(status === 'active' ? '令牌已启用' : '令牌已停用')
    await loadTokens()
  } catch (err) {
    toastApiError(err, '更新令牌状态失败')
  }
}

function handleToggleStatus(token: Token) {
  if (token.status !== 'active') {
    void setStatus(token, 'active')
    return
  }
  dialog.warning({
    title: '停用令牌',
    content: `停用后，使用「${token.name}」的客户端会立即收到 401 错误，可随时重新启用。`,
    positiveText: '停用',
    negativeText: '取消',
    onPositiveClick: () => setStatus(token, 'disabled'),
  })
}

function handleDelete(token: Token) {
  dialog.warning({
    title: '删除确认',
    content: `确定删除令牌“${token.name}”吗？该操作不可恢复。`,
    positiveText: '确认删除',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await tokensService.deleteToken(token.id)
        message.success('令牌已删除')
        await loadTokens()
      } catch (err) {
        toastApiError(err, '删除令牌失败')
      }
    },
  })
}

let routeSearchApplied = false
useRouteSearch({
  search: (keyword) => {
    filters.name = keyword
    pagination.page = 1
    routeSearchApplied = true
    loadTokens()
  },
})

onMounted(() => {
  loadModelOptions()
  if (!routeSearchApplied) loadTokens()
})
</script>

<style>
/* 提示框渲染在 body 下，不能使用 scoped */
.token-model-tooltip {
  max-width: min(480px, calc(100vw - 48px));
  font-size: 12px;
  line-height: 1.7;
  overflow-wrap: anywhere;
}

.token-model-tooltip__head {
  margin-bottom: 4px;
  opacity: 0.75;
}
</style>
