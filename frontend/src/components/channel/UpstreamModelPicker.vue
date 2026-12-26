<template>
  <n-modal v-model:show="visible" preset="card" title="从上游选择模型" style="width: min(680px, calc(100vw - 32px))">
    <n-spin :show="loading">
      <div v-if="error" class="picker-error">
        <p>{{ error }}</p>
        <n-button size="small" @click="fetchModels">重试</n-button>
      </div>
      <template v-else>
        <div class="picker-toolbar">
          <n-input v-model:value="keyword" size="small" clearable placeholder="搜索模型名" />
          <n-button size="small" :disabled="!selectable.length" @click="toggleAll">{{ allSelected ? '取消全选' : '全选' }}</n-button>
        </div>
        <n-scrollbar style="max-height: 46vh">
          <n-checkbox-group v-model:value="selected" class="picker-list">
            <n-checkbox v-for="name in filtered" :key="name" class="picker-item" :value="name" :disabled="configured.has(name)">
              <span class="picker-item__label">
                <span class="picker-item__name inline-code" :title="name">{{ name }}</span>
                <span class="picker-item__meta">{{ configured.has(name) ? '已配置' : endpointText(name) }}</span>
              </span>
            </n-checkbox>
          </n-checkbox-group>
          <n-empty v-if="!loading && !filtered.length" size="small" :description="models.length ? '没有匹配的模型' : '上游没有返回任何模型'" style="padding: 24px 0" />
        </n-scrollbar>
        <p v-if="missing.length" class="form-hint">
          有 {{ missing.length }} 个已配置的模型不在上游列表中：{{ missing.slice(0, 5).join('、') }}{{ missing.length > 5 ? ' 等' : '' }}。部分上游不会列出全部模型，请测试后再决定是否移除。
        </p>
      </template>
    </n-spin>
    <template #footer>
      <n-space justify="space-between" align="center">
        <n-text depth="3" style="font-size: 12px">端点类型按模型名自动识别，添加后可修改</n-text>
        <n-space>
          <n-button @click="visible = false">取消</n-button>
          <n-button type="primary" :disabled="!selected.length" @click="confirm">添加{{ selected.length ? ` ${selected.length} 个` : '' }}</n-button>
        </n-space>
      </n-space>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { NButton, NCheckbox, NCheckboxGroup, NEmpty, NInput, NModal, NScrollbar, NSpace, NSpin, NText } from 'naive-ui'
import { channelApi } from '@/services/channelService'
import { useEndpointStore } from '@/stores/endpoint'
import { inferEndpoints } from '@/utils/channelModels'
import { getErrorMessage } from '@/utils/error'

const visible = defineModel<boolean>('show', { required: true })
const props = defineProps<{ channelId: number; configured: Set<string> }>()
const emit = defineEmits<{ select: [names: string[]] }>()

const store = useEndpointStore()
const loading = ref(false)
const error = ref('')
const keyword = ref('')
const models = ref<string[]>([])
const selected = ref<string[]>([])

const filtered = computed(() => {
  const query = keyword.value.trim().toLowerCase()
  return query ? models.value.filter((name) => name.toLowerCase().includes(query)) : models.value
})
const selectable = computed(() => filtered.value.filter((name) => !props.configured.has(name)))
const allSelected = computed(() => selectable.value.length > 0 && selectable.value.every((name) => selected.value.includes(name)))
const missing = computed(() => (models.value.length ? [...props.configured].filter((name) => !models.value.includes(name)) : []))

function endpointText(name: string) {
  return inferEndpoints(name).endpoint_types.map((type) => store.getEndpointByType(type)?.name || type).join('、')
}

function toggleAll() {
  const scope = new Set(selectable.value)
  const rest = selected.value.filter((name) => !scope.has(name))
  selected.value = allSelected.value ? rest : [...rest, ...scope]
}

async function fetchModels() {
  loading.value = true
  error.value = ''
  try {
    const result = await channelApi.syncModels(props.channelId)
    models.value = [...new Set(result.upstream_models || [])].sort((a, b) => a.localeCompare(b))
  } catch (err) {
    error.value = getErrorMessage(err, '获取上游模型失败')
  } finally {
    loading.value = false
  }
}

function confirm() {
  emit('select', [...selected.value])
  visible.value = false
}

watch(visible, (show) => {
  if (!show) return
  keyword.value = ''
  models.value = []
  selected.value = []
  void fetchModels()
})
</script>

<style scoped>
.picker-toolbar {
  display: flex;
  gap: 8px;
  margin-bottom: 10px;
}

.picker-list {
  display: flex;
  flex-direction: column;
}

.picker-item {
  padding: 7px 8px;
  border-radius: 8px;
}

.picker-item :deep(.n-checkbox__label) {
  flex: 1;
  min-width: 0;
}

.picker-item__label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.picker-item:hover {
  background: var(--hydra-bg-soft);
}

.picker-item__name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.picker-item__meta {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}

.picker-error {
  padding: 24px 0;
  text-align: center;
}
</style>
