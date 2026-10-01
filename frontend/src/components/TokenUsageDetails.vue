<template>
  <section class="usage-details">
    <div class="usage-details__header">
      <strong>Token 用量</strong>
      <n-tag size="small" :bordered="false">{{ statusLabel }}</n-tag>
    </div>
    <div class="usage-details__grid">
      <div v-for="item in items" :key="item.key" class="usage-details__item">
        <span>{{ item.label }}</span><span>{{ format(item.value) }}</span>
      </div>
    </div>
    <p class="form-hint">缓存计数已归入输入总量；推理计数属于输出总量。“未上报”表示未知。</p>
    <p v-if="usage?.error" class="form-hint">{{ usage.error }}</p>
    <n-collapse v-if="usage?.raw_usage_json">
      <n-collapse-item title="上游原始用量" name="raw"><pre>{{ rawUsage }}</pre></n-collapse-item>
    </n-collapse>
  </section>
</template>
<script setup lang="ts">
import { computed } from 'vue'
import { NTag, NCollapse, NCollapseItem } from 'naive-ui'
import type { TokenUsage } from '@/services/requestLogService'
const props = defineProps<{ usage?: TokenUsage | null; legacyInput?: number; legacyOutput?: number }>()
const statusLabel = computed(() => ({ reported: '已上报', partial: '部分上报', missing: '未上报', invalid: '用量异常', legacy_unknown: '历史口径' }[props.usage?.status || 'legacy_unknown']))
const fields: Array<{ key: keyof TokenUsage; label: string }> = [
  { key: 'input_tokens', label: '输入总量' }, { key: 'output_tokens', label: '输出总量' },
  { key: 'input_uncached_tokens', label: '普通输入' }, { key: 'cache_read_input_tokens', label: '缓存读取' },
  { key: 'cache_write_input_tokens', label: '缓存写入' }, { key: 'cache_write_5m_input_tokens', label: '其中 5 分钟缓存' },
  { key: 'cache_write_1h_input_tokens', label: '其中 1 小时缓存' }, { key: 'reasoning_output_tokens', label: '其中推理输出' },
  { key: 'input_text_tokens', label: '文本输入' }, { key: 'input_audio_tokens', label: '音频输入' }, { key: 'input_image_tokens', label: '图像输入' },
  { key: 'output_text_tokens', label: '文本输出' }, { key: 'output_audio_tokens', label: '音频输出' }, { key: 'output_image_tokens', label: '图像输出' },
]
const items = computed(() => fields.map(item => ({ ...item, value: props.usage ? props.usage[item.key] : item.key === 'input_tokens' ? props.legacyInput : item.key === 'output_tokens' ? props.legacyOutput : null })).filter(item => !item.key.includes('text_') && !item.key.includes('audio_') && !item.key.includes('image_') || item.value != null))
function format(value: unknown) { return typeof value === 'number' ? value.toLocaleString('en-US') : '未上报' }
const rawUsage = computed(() => { try { return JSON.stringify(JSON.parse(props.usage?.raw_usage_json || '{}'), null, 2) } catch { return props.usage?.raw_usage_json } })
</script>
<style scoped>
.usage-details { padding: 12px 0; }
.usage-details__header { display: flex; gap: 8px; align-items: center; margin-bottom: 12px; }
.usage-details__grid { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 8px 24px; }
.usage-details__item { display:flex; justify-content:space-between; gap:12px; font-size:13px; }
.usage-details__item span:first-child { color:var(--hydra-text-secondary,#737373); }
pre { white-space:pre-wrap; overflow-wrap:anywhere; font-size:12px; }
@media(max-width:600px) { .usage-details__grid { grid-template-columns:1fr; } }
</style>
