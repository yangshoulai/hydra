<template>
  <div class="models-panel">
    <div class="table-toolbar">
      <div class="table-toolbar__filters">
        <n-input v-model:value="keyword" class="table-filter-input" size="small" clearable placeholder="搜索模型" />
        <template v-if="checked.length">
          <n-text depth="3" style="font-size: 12px">已选 {{ checked.length }} 项</n-text>
          <n-button size="small" secondary :loading="testing" @click="testChecked">测试</n-button>
          <n-button size="small" secondary @click="openEditor(checked)">设置端点</n-button>
          <n-button size="small" secondary @click="patchChecked({ status: 'active' })">启用</n-button>
          <n-button size="small" secondary @click="patchChecked({ status: 'inactive' })">停用</n-button>
          <n-button size="small" type="error" quaternary @click="removeChecked">移除</n-button>
        </template>
      </div>
      <div class="table-toolbar__actions">
        <n-input-group v-if="adding">
          <n-input
            ref="addInput"
            v-model:value="addName"
            size="small"
            style="width: 220px"
            maxlength="100"
            placeholder="上游模型名，回车添加"
            @keyup.enter="confirmAdd"
            @keyup.esc="adding = false"
          />
          <n-button size="small" @click="confirmAdd">添加</n-button>
        </n-input-group>
        <n-button v-else size="small" @click="startAdd">手动添加</n-button>
        <n-tooltip :disabled="hasKeys">
          <template #trigger>
            <span><n-button size="small" type="primary" :disabled="!hasKeys" @click="showPicker = true">从上游选择</n-button></span>
          </template>
          请先在「连接与密钥」中添加密钥
        </n-tooltip>
      </div>
    </div>

    <div v-if="unmapped.length" class="unmapped-bar">
      <span>{{ unmapped.length }} 个上游模型还没有选择统一模型</span>
      <n-button size="tiny" secondary @click="createUnmapped">按上游名称新建</n-button>
    </div>

    <n-data-table
      v-model:checked-row-keys="checked"
      size="small"
      :columns="columns"
      :data="rows"
      :row-key="(row: ModelDraft) => row.key"
      :row-class-name="(row: ModelDraft) => (row.removed ? 'draft-removed' : '')"
      :single-line="false"
      :scroll-x="1056"
      :pagination="rows.length > 20 ? { pageSize: 20 } : false"
    >
      <template #empty><table-empty :text="keyword ? '没有匹配的模型' : '还没有模型。从上游选择或手动添加后，该渠道才会参与路由'" /></template>
    </n-data-table>
    <p class="form-hint">
      统一模型是客户端调用时使用的名称，选择已有模型即可完成映射；输入新名称则会在保存时新建。优先级数值越大越先使用，同优先级按权重分配流量。
    </p>

    <UpstreamModelPicker v-model:show="showPicker" :channel-id="channelId" :configured="configuredNames" @select="addModels" />
    <ModelDraftEditor v-model:show="showEditor" :draft="editorDraft" :bulk-count="editorKeys.length" @apply="applyEditor" />
    <ModelTester ref="tester" />
  </div>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { computed, h, nextTick, onMounted, ref } from 'vue'
import { type DataTableColumns, type InputInst, NButton, NDataTable, NInput, NInputGroup, NInputNumber, NSelect, NSpace, NSwitch, NTag, NText, NTooltip } from 'naive-ui'
import { ArrowUndoOutline, CreateOutline, PlayOutline, TrashOutline } from '@vicons/ionicons5'
import ModelDraftEditor, { type ModelDraftPatch } from '@/components/channel/ModelDraftEditor.vue'
import ModelTester, { type TestTarget } from '@/components/channel/ModelTester.vue'
import UpstreamModelPicker from '@/components/channel/UpstreamModelPicker.vue'
import { feedback } from '@/services/feedback'
import { modelApi } from '@/services/modelService'
import { useEndpointStore } from '@/stores/endpoint'
import { findUnifiedModel, newDraft, type ModelDraft } from '@/utils/channelModels'
import { toastApiError } from '@/utils/error'
import { renderActionIcon } from '@/utils/tableActions'

const drafts = defineModel<ModelDraft[]>('drafts', { required: true })
const props = defineProps<{ channelId: number; channelName: string; channelWeight: number; hasKeys: boolean }>()

const store = useEndpointStore()
const tester = ref<InstanceType<typeof ModelTester> | null>(null)
const addInput = ref<InputInst | null>(null)
const keyword = ref('')
const checked = ref<string[]>([])
const adding = ref(false)
const addName = ref('')
const testing = ref(false)
const showPicker = ref(false)
const showEditor = ref(false)
const editorKeys = ref<string[]>([])
const unifiedModels = ref<string[]>([])
const unifiedLoaded = ref(false)

const rows = computed(() => {
  const query = keyword.value.trim().toLowerCase()
  return query ? drafts.value.filter((row) => `${row.channel_model} ${row.model}`.toLowerCase().includes(query)) : drafts.value
})
const configuredNames = computed(() => new Set(drafts.value.filter((row) => !row.removed).map((row) => row.channel_model)))
const editorDraft = computed(() => drafts.value.find((row) => row.key === editorKeys.value[0]) || null)
const modelOptions = computed(() => unifiedModels.value.map((name) => ({ label: name, value: name })))
const unmapped = computed(() => drafts.value.filter((row) => !row.removed && !row.model.trim()))

function patch(keys: string[], change: Partial<ModelDraft>) {
  const scope = new Set(keys)
  drafts.value = drafts.value.map((row) => (scope.has(row.key) ? { ...row, ...change } : row))
}

/** 该行的统一模型尚不存在，保存时会新建 */
function willCreate(row: ModelDraft) {
  return unifiedLoaded.value && !row.removed && !!row.model.trim() && !findUnifiedModel(row.model, unifiedModels.value)
}

function createUnmapped() {
  const scope = new Set(unmapped.value.map((row) => row.key))
  drafts.value = drafts.value.map((row) => (scope.has(row.key) ? { ...row, model: row.channel_model } : row))
}

function endpointName(type: string) {
  return store.getEndpointByType(type)?.name || type
}

function targetOf(row: ModelDraft): TestTarget {
  return {
    key: row.key,
    channelId: props.channelId,
    channelName: props.channelName,
    channelModel: row.channel_model,
    model: row.model,
    endpointTypes: row.endpoint_types,
    protocolMap: row.protocol_map,
    testPrompt: row.test_prompt,
  }
}

const columns = computed<DataTableColumns<ModelDraft>>(() => [
  { type: 'selection', width: 40, disabled: (row) => row.removed },
  {
    title: '上游模型',
    key: 'channel_model',
    minWidth: 200,
    // 保留 ellipsis 以启用固定表格布局，否则长模型名会撑宽列、把测试列挤到固定列下面
    ellipsis: true,
    render: (row) =>
      h('div', { class: 'draft-name' }, [
        h('span', { class: 'inline-code draft-name__text', title: row.channel_model }, row.channel_model),
        row.id || row.removed ? null : h(NTag, { size: 'small', bordered: true }, { default: () => '新增' }),
      ]),
  },
  {
    title: '统一模型',
    key: 'model',
    width: 210,
    render: (row) => [
      h(NSelect, {
        value: row.model || null,
        options: modelOptions.value,
        size: 'small',
        filterable: true,
        tag: true,
        disabled: row.removed,
        placeholder: '选择统一模型',
        onUpdateValue: (value: string) => patch([row.key], { model: findUnifiedModel(value, unifiedModels.value) ?? value.trim() }),
      }),
      willCreate(row) ? h('div', { class: 'draft-create' }, '保存时新建该模型') : null,
    ],
  },
  {
    title: '端点',
    key: 'endpoint_types',
    width: 210,
    render: (row) =>
      h(
        'button',
        { class: 'draft-endpoints', type: 'button', disabled: row.removed, 'aria-label': `设置 ${row.channel_model} 的端点`, onClick: () => openEditor([row.key]) },
        row.endpoint_types.map((type) => {
          const upstream = row.protocol_map[type]
          return h('span', { key: type }, upstream ? `${endpointName(type)} → ${endpointName(upstream)}` : endpointName(type))
        }),
      ),
  },
  {
    title: '优先级',
    key: 'priority',
    width: 84,
    render: (row) =>
      h(NInputNumber, {
        value: row.priority, size: 'small', min: -100, max: 100, precision: 0, showButton: false, disabled: row.removed, placeholder: '0',
        onUpdateValue: (value: number | null) => patch([row.key], { priority: value ?? 0 }),
      }),
  },
  {
    title: '权重',
    key: 'weight',
    width: 84,
    render: (row) =>
      h(NInputNumber, {
        value: row.weight, size: 'small', min: 1, max: 1000, precision: 0, showButton: false, disabled: row.removed, placeholder: '100',
        onUpdateValue: (value: number | null) => value && patch([row.key], { weight: value }),
      }),
  },
  {
    title: '启用',
    key: 'status',
    width: 64,
    align: 'center',
    render: (row) =>
      h(NSwitch, {
        value: row.status === 'active', size: 'small', disabled: row.removed, 'aria-label': `启用 ${row.channel_model}`,
        onUpdateValue: (value: boolean) => patch([row.key], { status: value ? 'active' : 'inactive' }),
      }),
  },
  {
    title: '测试',
    key: 'test',
    width: 64,
    align: 'center',
    render: (row) => {
      const state = tester.value?.stateOf(row.key)
      if (!state || state === 'testing') return ''
      return h(
        NButton,
        { text: true, size: 'tiny', type: state === 'error' ? 'error' : 'default', onClick: () => tester.value?.showResult(targetOf(row)) },
        { default: () => (state === 'success' ? '通过' : '失败') },
      )
    },
  },
  {
    title: '操作',
    key: 'actions',
    width: 100,
    fixed: 'right',
    align: 'center',
    render: (row) => {
      if (row.removed) {
        return renderActionIcon({ tooltip: '撤销移除', ariaLabel: `撤销移除 ${row.channel_model}`, icon: ArrowUndoOutline, onClick: () => patch([row.key], { removed: false }) })
      }
      return h(NSpace, { size: 4, justify: 'center', class: 'table-action-group', wrap: false }, {
        default: () => [
          renderActionIcon({
            tooltip: '测试当前配置', ariaLabel: `测试 ${row.channel_model}`, icon: PlayOutline,
            loading: tester.value?.stateOf(row.key) === 'testing', disabled: !row.endpoint_types.length,
            onClick: () => void tester.value?.test(targetOf(row)),
          }),
          renderActionIcon({ tooltip: '端点、协议转换与备注', ariaLabel: `配置 ${row.channel_model}`, icon: CreateOutline, onClick: () => openEditor([row.key]) }),
          renderActionIcon({ tooltip: '移除', ariaLabel: `移除 ${row.channel_model}`, icon: TrashOutline, type: 'error', onClick: () => remove([row.key]) }),
        ],
      })
    },
  },
])

function openEditor(keys: string[]) {
  editorKeys.value = [...keys]
  showEditor.value = true
}

function applyEditor(change: ModelDraftPatch) {
  patch(editorKeys.value, change)
  editorKeys.value.forEach((key) => tester.value?.invalidate(key))
}

function patchChecked(change: Partial<ModelDraft>) {
  patch(checked.value, change)
}

/** 未保存的新增项直接去掉，已保存的标记为移除并可撤销 */
function remove(keys: string[]) {
  const scope = new Set(keys)
  drafts.value = drafts.value
    .filter((row) => row.id || !scope.has(row.key))
    .map((row) => (scope.has(row.key) ? { ...row, removed: true } : row))
  checked.value = checked.value.filter((key) => !scope.has(key))
}

function removeChecked() {
  remove(checked.value)
}

async function testChecked() {
  const targets = drafts.value.filter((row) => checked.value.includes(row.key) && row.endpoint_types.length).map(targetOf)
  testing.value = true
  try {
    const skipped = (await tester.value?.testMany(targets)) || 0
    const failed = targets.filter((item) => tester.value?.stateOf(item.key) === 'error').length
    const suffix = skipped ? `，${skipped} 个图片模型需单独测试` : ''
    if (failed) feedback.message?.error(`${failed} 个模型测试失败，点击「失败」查看原因${suffix}`)
    else feedback.message?.success(`${targets.length - skipped} 个模型测试通过${suffix}`)
  } finally {
    testing.value = false
  }
}

function startAdd() {
  adding.value = true
  addName.value = ''
  void nextTick(() => addInput.value?.focus())
}

function confirmAdd() {
  const name = addName.value.trim()
  if (!name) return
  if (configuredNames.value.has(name)) {
    feedback.message?.error(`模型 ${name} 已存在`)
    return
  }
  addModels([name])
  addName.value = ''
}

function addModels(names: string[]) {
  const revived = new Set(names)
  // 重新添加被标记移除的模型时恢复原配置
  const next = drafts.value.map((row) => {
    if (!row.removed || !revived.has(row.channel_model)) return row
    revived.delete(row.channel_model)
    return { ...row, removed: false }
  })
  const added = [...revived].map((name) => newDraft(name, props.channelWeight, unifiedModels.value))
  drafts.value = [...added, ...next]
}

function reset() {
  keyword.value = ''
  checked.value = []
  adding.value = false
  tester.value?.reset()
}

async function loadUnifiedModels() {
  try {
    const result = await modelApi.list({ page: 1, page_size: 1000 })
    unifiedModels.value = result.items.map((item) => item.name)
    unifiedLoaded.value = true
  } catch (err) {
    toastApiError(err, '加载统一模型失败')
  }
}

onMounted(() => {
  store.fetchEndpoints().catch(() => undefined)
  void loadUnifiedModels()
})

defineExpose({ reset, loadUnifiedModels, openPicker: () => (showPicker.value = true) })
</script>

<style scoped>
.models-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

:deep(.draft-name) {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

:deep(.draft-name__text) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

:deep(.draft-create) {
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.4;
  color: var(--hydra-text-tertiary);
}

.unmapped-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
}

:deep(.draft-endpoints) {
  display: flex;
  flex-direction: column;
  gap: 2px;
  width: 100%;
  padding: 2px 4px;
  border: 0;
  border-radius: 6px;
  background: none;
  font: inherit;
  text-align: left;
  color: inherit;
  cursor: pointer;
}

:deep(.draft-endpoints:hover:not(:disabled)) {
  background: var(--hydra-bg);
}

:deep(.draft-removed .n-data-table-td) {
  opacity: 0.45;
}

:deep(.draft-removed .n-data-table-td:last-child) {
  opacity: 1;
}
</style>
