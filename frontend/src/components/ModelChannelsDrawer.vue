<template>
  <n-drawer v-model:show="visible" width="min(1000px, 100vw)" placement="right" :mask-closable="true">
    <n-drawer-content :title="`路由配置 · ${modelName}`" closable>
      <n-data-table
        size="small"
        :columns="columns"
        :data="rows"
        :loading="loading"
        :single-line="false"
        :pagination="false"
        :row-key="(row: ModelRelatedChannelInfo) => row.config_id"
        :scroll-x="926"
      >
        <template #empty><table-empty :text="loading ? '加载中...' : '还没有渠道提供该模型，请在渠道的「模型」标签页中添加'" /></template>
      </n-data-table>
      <p class="form-hint">按优先级从高到低使用，同优先级按权重分配流量；修改后立即生效。</p>
      <ModelTester ref="tester" />
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { computed, h, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { type DataTableColumns, NDataTable, NDrawer, NDrawerContent, NInputNumber, NSwitch, NTag } from 'naive-ui'
import { PlayOutline } from '@vicons/ionicons5'
import EndpointTags from '@/components/EndpointTags.vue'
import ModelTester from '@/components/channel/ModelTester.vue'
import { channelApi } from '@/services/channelService'
import type { ChannelModelConfig, ModelRelatedChannelInfo } from '@/types/channel'
import { toastApiError } from '@/utils/error'
import { renderActionIcon } from '@/utils/tableActions'

const props = defineProps<{ modelId: number; modelName: string; show: boolean }>()
const emit = defineEmits<{ 'update:show': [value: boolean] }>()

const visible = computed({ get: () => props.show, set: (value) => emit('update:show', value) })
const router = useRouter()
const tester = ref<InstanceType<typeof ModelTester> | null>(null)
const loading = ref(false)
const channels = ref<ModelRelatedChannelInfo[]>([])

const rows = computed(() =>
  [...channels.value].sort((a, b) => (b.priority ?? 0) - (a.priority ?? 0) || b.weight - a.weight || a.channel_name.localeCompare(b.channel_name)),
)

async function load() {
  loading.value = true
  try {
    channels.value = await channelApi.getChannelsByModel(props.modelId)
  } catch (err) {
    toastApiError(err, '加载路由配置失败')
  } finally {
    loading.value = false
  }
}

watch(visible, (show) => {
  if (!show) return
  channels.value = []
  tester.value?.reset()
  void load()
})

async function update(row: ModelRelatedChannelInfo, change: Partial<Pick<ChannelModelConfig, 'weight' | 'priority' | 'status'>>) {
  try {
    const saved = await channelApi.updateModelConfig(row.config_id, change)
    channels.value = channels.value.map((item) =>
      item.config_id === row.config_id ? { ...item, weight: saved.weight, priority: saved.priority, config_status: saved.status } : item,
    )
  } catch (err) {
    toastApiError(err, '保存失败')
    void load()
  }
}

/** 失焦或回车时提交，避免输入过程中反复保存 */
function numberInput(row: ModelRelatedChannelInfo, field: 'weight' | 'priority', min: number, max: number) {
  return h(NInputNumber, {
    key: `${row.config_id}-${field}-${row[field]}`,
    defaultValue: row[field] ?? 0,
    size: 'small',
    min,
    max,
    precision: 0,
    showButton: false,
    updateValueOnInput: false,
    'aria-label': `${row.channel_name} 的${field === 'weight' ? '权重' : '优先级'}`,
    onUpdateValue: (value: number | null) => {
      if (value !== null && value !== row[field]) void update(row, { [field]: value })
    },
  })
}

const columns = computed<DataTableColumns<ModelRelatedChannelInfo>>(() => [
  {
    title: '渠道',
    key: 'channel_name',
    minWidth: 220,
    render: (row) =>
      h('div', { class: 'route-channel' }, [
        h(
          'button',
          { class: 'route-channel__name', type: 'button', title: row.channel_name, onClick: () => void router.push({ path: '/channels', query: { open: String(row.channel_id) } }) },
          row.channel_name,
        ),
        row.channel_status === 'active' ? null : h(NTag, { size: 'small', bordered: false, class: 'route-channel__tag' }, { default: () => '渠道已停用' }),
      ]),
  },
  { title: '上游模型', key: 'channel_model', width: 200, ellipsis: { tooltip: true } },
  { title: '端点', key: 'endpoint_types', width: 200, render: (row) => h(EndpointTags, { types: row.endpoint_types }) },
  { title: '优先级', key: 'priority', width: 84, render: (row) => numberInput(row, 'priority', -100, 100) },
  { title: '权重', key: 'weight', width: 84, render: (row) => numberInput(row, 'weight', 1, 1000) },
  {
    title: '启用',
    key: 'config_status',
    width: 64,
    align: 'center',
    render: (row) =>
      h(NSwitch, {
        value: row.config_status === 'active',
        size: 'small',
        'aria-label': `启用 ${row.channel_name}`,
        onUpdateValue: (value: boolean) => void update(row, { status: value ? 'active' : 'inactive' }),
      }),
  },
  {
    title: '测试',
    key: 'actions',
    width: 74,
    fixed: 'right',
    align: 'center',
    render: (row) => {
      const key = String(row.config_id)
      return renderActionIcon({
        tooltip: '测试该渠道',
        ariaLabel: `测试 ${row.channel_name}`,
        icon: PlayOutline,
        loading: tester.value?.stateOf(key) === 'testing',
        onClick: () =>
          void tester.value?.test({
            key,
            channelId: row.channel_id,
            channelName: row.channel_name,
            channelModel: row.channel_model,
            model: props.modelName,
            endpointTypes: row.endpoint_types,
          }),
      })
    },
  },
])
</script>

<style scoped>
:deep(.route-channel) {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}

:deep(.route-channel__name) {
  min-width: 0;
  padding: 0;
  border: 0;
  background: none;
  font: inherit;
  color: inherit;
  cursor: pointer;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

:deep(.route-channel__name:hover) {
  text-decoration: underline;
}

:deep(.route-channel__tag) {
  flex-shrink: 0;
}
</style>
