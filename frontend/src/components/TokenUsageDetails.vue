<template>
  <section class="usage">
    <header class="usage__head">
      <h4 class="usage__title">Token 用量</h4>
      <n-tag size="small" :bordered="false">{{ statusLabel }}</n-tag>
      <div v-if="cost !== undefined" class="usage__cost" :title="costHint">
        <span class="usage__cost-label">估算费用</span>
        <span v-if="cost != null" class="usage__cost-value">{{ formatUSD(cost) }}</span>
        <span v-else class="usage__cost-unknown">未计价</span>
      </div>
    </header>

    <div v-if="items.length" class="usage__grid">
      <div v-for="item in items" :key="item.key" class="usage__item" :class="{ 'usage__item--sub': item.sub }">
        <span class="usage__label">{{ item.label }}</span>
        <span class="usage__value">{{ item.value.toLocaleString('en-US') }}</span>
      </div>
    </div>
    <p v-else class="usage__empty">
      上游未返回用量
      <n-button v-if="usage?.raw_usage_json" text size="tiny" class="usage__raw-toggle" @click="showRaw = !showRaw">查看原始用量</n-button>
    </p>

    <p v-if="items.length" class="usage__hint">
      缓存读写计入输入总量，推理计入输出总量；未列出的分项表示上游未上报。
      <n-button v-if="usage?.raw_usage_json" text size="tiny" class="usage__raw-toggle" @click="showRaw = !showRaw">
        {{ showRaw ? '收起原始用量' : '查看原始用量' }}
      </n-button>
    </p>
    <p v-if="usage?.error" class="usage__hint">{{ usage.error }}</p>
    <pre v-if="showRaw && usage?.raw_usage_json" class="usage__raw">{{ rawUsage }}</pre>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { NButton, NTag } from 'naive-ui'
import type { TokenUsage } from '@/services/requestLogService'
import { formatUSD } from '@/utils/number'

const props = defineProps<{ usage?: TokenUsage | null; legacyInput?: number; legacyOutput?: number; cost?: number | null }>()

const showRaw = ref(false)

const statusLabel = computed(
  () =>
    ({ reported: '已上报', partial: '部分上报', missing: '未上报', invalid: '用量异常', legacy_unknown: '历史口径' })[
      props.usage?.status || 'legacy_unknown'
    ],
)
const costHint = computed(() =>
  props.cost == null
    ? '模型未配置价格，或输入 / 输出用量未完整上报'
    : '按记录时模型管理中的价格估算（美元），非渠道实际结算价',
)

// sub 表示该项是上一项的子项，展示时缩进弱化
const fields: Array<{ key: keyof TokenUsage; label: string; sub?: boolean }> = [
  { key: 'input_tokens', label: '输入总量' },
  { key: 'input_uncached_tokens', label: '普通输入', sub: true },
  { key: 'cache_read_input_tokens', label: '缓存读取', sub: true },
  { key: 'cache_write_input_tokens', label: '缓存写入', sub: true },
  { key: 'cache_write_5m_input_tokens', label: '5 分钟缓存写入', sub: true },
  { key: 'cache_write_1h_input_tokens', label: '1 小时缓存写入', sub: true },
  { key: 'input_text_tokens', label: '文本输入', sub: true },
  { key: 'input_audio_tokens', label: '音频输入', sub: true },
  { key: 'input_image_tokens', label: '图像输入', sub: true },
  { key: 'output_tokens', label: '输出总量' },
  { key: 'reasoning_output_tokens', label: '推理输出', sub: true },
  { key: 'output_text_tokens', label: '文本输出', sub: true },
  { key: 'output_audio_tokens', label: '音频输出', sub: true },
  { key: 'output_image_tokens', label: '图像输出', sub: true },
]

const items = computed(() =>
  fields
    .map((field) => {
      let value: unknown = props.usage ? props.usage[field.key] : undefined
      if (!props.usage) {
        if (field.key === 'input_tokens') value = props.legacyInput
        if (field.key === 'output_tokens') value = props.legacyOutput
      }
      return { ...field, value }
    })
    .filter((item): item is typeof item & { value: number } => typeof item.value === 'number'),
)

const rawUsage = computed(() => {
  try {
    return JSON.stringify(JSON.parse(props.usage?.raw_usage_json || '{}'), null, 2)
  } catch {
    return props.usage?.raw_usage_json
  }
})
</script>

<style scoped>
.usage__head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
}

.usage__title {
  margin: 0;
  font-size: 13px;
  font-weight: 650;
}

.usage__cost {
  margin-left: auto;
  display: inline-flex;
  align-items: baseline;
  gap: 8px;
}

.usage__cost-label {
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}

.usage__cost-value {
  font-size: 16px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}

.usage__cost-unknown {
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}

.usage__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 8px;
}

.usage__item {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px 12px;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-sm);
  background: #fff;
}

.usage__item--sub {
  background: var(--hydra-bg-soft);
}

.usage__label {
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}

.usage__value {
  font-size: 15px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}

.usage__empty {
  margin: 0;
  padding: 12px;
  border: 1px dashed var(--hydra-border);
  border-radius: var(--hydra-radius-sm);
  font-size: 12px;
  color: var(--hydra-text-tertiary);
  text-align: center;
}

.usage__hint {
  margin: 10px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--hydra-text-tertiary);
}

.usage__raw-toggle {
  margin-left: 6px;
  font-size: 12px;
}

.usage__raw {
  margin: 8px 0 0;
  padding: 10px 12px;
  max-height: 280px;
  overflow: auto;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-sm);
  background: var(--hydra-bg-soft);
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
