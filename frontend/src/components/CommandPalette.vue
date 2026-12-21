<template>
  <n-modal
    :show="show"
    :mask-closable="true"
    :auto-focus="false"
    transform-origin="center"
    class="command-palette"
    @update:show="(value: boolean) => emit('update:show', value)"
    @after-enter="focusInput"
  >
    <div class="command-palette__panel" role="dialog" aria-label="全局搜索">
      <n-input
        ref="inputRef"
        v-model:value="keyword"
        size="large"
        clearable
        placeholder="搜索页面、渠道、模型、令牌，或粘贴 Trace ID"
        @keydown="handleKeydown"
      >
        <template #prefix>
          <n-icon><SearchOutline /></n-icon>
        </template>
      </n-input>

      <div class="command-palette__list" role="listbox">
        <template v-for="group in groups" :key="group.title">
          <div class="command-palette__group">{{ group.title }}</div>
          <button
            v-for="item in group.items"
            :key="item.key"
            type="button"
            class="command-palette__item"
            :class="{ 'command-palette__item--active': item.index === activeIndex }"
            role="option"
            :aria-selected="item.index === activeIndex"
            @mouseenter="activeIndex = item.index"
            @click="select(item)"
          >
            <span class="command-palette__label">{{ item.label }}</span>
            <span v-if="item.hint" class="command-palette__hint">{{ item.hint }}</span>
          </button>
        </template>
        <div v-if="!flatItems.length" class="command-palette__empty">
          {{ searching ? '搜索中...' : keyword.trim() ? '没有匹配的结果' : '输入关键字开始搜索' }}
        </div>
      </div>

      <div class="command-palette__footer">
        <span>↑↓ 选择</span><span>Enter 打开</span><span>Esc 关闭</span>
      </div>
    </div>
  </n-modal>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter, type RouteLocationRaw } from 'vue-router'
import { NIcon, NInput, NModal, type InputInst } from 'naive-ui'
import { SearchOutline } from '@vicons/ionicons5'
import { channelApi } from '@/services/channelService'
import { modelApi } from '@/services/modelService'
import { tokensService } from '@/services/tokensService'

interface PaletteItem {
  key: string
  label: string
  hint?: string
  to: RouteLocationRaw
  index: number
}

interface PaletteGroup {
  title: string
  items: PaletteItem[]
}

const props = defineProps<{ show: boolean }>()
const emit = defineEmits<{ 'update:show': [value: boolean] }>()

const router = useRouter()
const inputRef = ref<InputInst | null>(null)
const keyword = ref('')
const activeIndex = ref(0)
const searching = ref(false)
const remote = ref<{ channels: PaletteItem[]; models: PaletteItem[]; tokens: PaletteItem[] }>({ channels: [], models: [], tokens: [] })
let sequence = 0
let timer: ReturnType<typeof setTimeout> | undefined

const pages = [
  { label: '仪表盘', keywords: 'dashboard 首页 监控 熔断', to: '/dashboard' },
  { label: '渠道管理', keywords: 'channels 渠道 密钥 key', to: '/channels' },
  { label: '模型管理', keywords: 'models 模型 模型库 catalog', to: '/models' },
  { label: '访问令牌', keywords: 'tokens 令牌 配额 预算', to: '/tokens' },
  { label: '请求日志', keywords: 'logs 日志 trace 请求', to: '/logs' },
  { label: '系统设置', keywords: 'settings 设置 通知 webhook 备份 诊断', to: '/settings' },
]

const TRACE_PATTERN = /^[0-9a-f-]{8,64}$/i

const groups = computed<PaletteGroup[]>(() => {
  const q = keyword.value.trim().toLowerCase()
  const result: PaletteGroup[] = []
  let index = 0
  const withIndex = (items: Omit<PaletteItem, 'index'>[]) => items.map((item) => ({ ...item, index: index++ }))

  const pageItems = pages
    .filter((page) => !q || page.label.toLowerCase().includes(q) || page.keywords.includes(q))
    .map((page) => ({ key: `page:${page.to}`, label: page.label, hint: '页面', to: page.to }))
  if (pageItems.length) result.push({ title: '页面', items: withIndex(pageItems) })

  if (q && TRACE_PATTERN.test(q)) {
    result.push({
      title: '请求日志',
      items: withIndex([{ key: `trace:${q}`, label: `按 Trace ID 查找 ${q}`, hint: '日志', to: { path: '/logs', query: { trace_id: q } } }]),
    })
  }
  if (remote.value.channels.length) result.push({ title: '渠道', items: withIndex(remote.value.channels) })
  if (remote.value.models.length) result.push({ title: '模型', items: withIndex(remote.value.models) })
  if (remote.value.tokens.length) result.push({ title: '令牌', items: withIndex(remote.value.tokens) })
  return result
})

const flatItems = computed(() => groups.value.flatMap((group) => group.items))

async function searchRemote(q: string) {
  const current = ++sequence
  if (!q) {
    remote.value = { channels: [], models: [], tokens: [] }
    searching.value = false
    return
  }
  searching.value = true
  const [channels, models, tokens] = await Promise.all([
    channelApi.list({ page: 1, page_size: 5, name: q }).catch(() => null),
    modelApi.list({ page: 1, page_size: 5, name: q }).catch(() => null),
    tokensService.list({ page: 1, page_size: 5, name: q }).catch(() => null),
  ])
  if (current !== sequence) return
  remote.value = {
    channels: (channels?.items || []).map((item) => ({
      key: `channel:${item.id}`,
      label: item.name,
      hint: item.status === 'active' ? '渠道' : '渠道 · 停用',
      to: { path: '/channels', query: { q: item.name, open: String(item.id) } },
      index: 0,
    })),
    models: (models?.items || []).map((item) => ({
      key: `model:${item.id}`,
      label: item.name,
      hint: item.vendor ? `模型 · ${item.vendor}` : '模型',
      to: { path: '/models', query: { q: item.name, open: String(item.id) } },
      index: 0,
    })),
    tokens: (tokens?.items || []).map((item) => ({
      key: `token:${item.id}`,
      label: item.name,
      hint: `令牌 · ${item.token_preview}`,
      to: { path: '/tokens', query: { q: item.name } },
      index: 0,
    })),
  }
  searching.value = false
}

watch(keyword, (value) => {
  activeIndex.value = 0
  if (timer) clearTimeout(timer)
  timer = setTimeout(() => void searchRemote(value.trim()), 200)
})

watch(
  () => props.show,
  (visible) => {
    if (!visible) return
    keyword.value = ''
    remote.value = { channels: [], models: [], tokens: [] }
    activeIndex.value = 0
  },
)

function focusInput() {
  void nextTick(() => inputRef.value?.focus())
}

function select(item: PaletteItem) {
  emit('update:show', false)
  void router.push(item.to)
}

function handleKeydown(event: KeyboardEvent) {
  const total = flatItems.value.length
  if (event.key === 'ArrowDown' && total) {
    event.preventDefault()
    activeIndex.value = (activeIndex.value + 1) % total
  } else if (event.key === 'ArrowUp' && total) {
    event.preventDefault()
    activeIndex.value = (activeIndex.value - 1 + total) % total
  } else if (event.key === 'Enter') {
    event.preventDefault()
    const item = flatItems.value[activeIndex.value]
    if (item) select(item)
  }
}
</script>

<style scoped>
.command-palette__panel {
  width: min(600px, calc(100vw - 32px));
  margin-top: -12vh;
  padding: 12px;
  border-radius: 14px;
  border: 1px solid var(--hydra-border);
  background: #fff;
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.18);
}

.command-palette__list {
  max-height: 380px;
  overflow-y: auto;
  margin-top: 10px;
}

.command-palette__group {
  padding: 8px 10px 4px;
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}

.command-palette__item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
  padding: 8px 10px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  color: var(--hydra-text);
  font-size: 13px;
  text-align: left;
  cursor: pointer;
}

.command-palette__item--active {
  background: #f2f2f2;
}

.command-palette__label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.command-palette__hint {
  flex-shrink: 0;
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}

.command-palette__empty {
  padding: 24px 10px;
  text-align: center;
  font-size: 13px;
  color: var(--hydra-text-tertiary);
}

.command-palette__footer {
  display: flex;
  gap: 14px;
  padding: 10px 10px 2px;
  margin-top: 6px;
  border-top: 1px solid var(--hydra-border);
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}
</style>
