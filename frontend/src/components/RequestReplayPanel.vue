<template>
  <section class="replay">
    <div class="replay__head">
      <h4 class="replay__title">请求重放</h4>
      <div class="replay__controls">
        <n-select
          v-model:value="configID"
          size="small"
          class="replay__select"
          filterable
          :loading="loadingOptions"
          :options="options"
          placeholder="选择渠道模型"
        />
        <n-button size="small" type="primary" secondary :disabled="!configID" :loading="replaying" @click="handleReplay">
          重放
        </n-button>
      </div>
    </div>
    <p class="form-hint">使用调试模式保存的原始请求体直接调用所选渠道模型（含协议转换），不经过熔断与负载均衡，也不写入请求日志。</p>

    <div v-if="result" class="replay__result">
      <div class="replay__summary">
        <span class="replay__pill" :class="result.success ? 'replay__pill--success' : 'replay__pill--error'">
          {{ result.status_code || '失败' }}
        </span>
        <span>{{ result.message }}</span>
        <span class="muted">{{ result.latency_ms }} ms · {{ result.channel_name }} / {{ result.channel_model }}</span>
      </div>
      <div class="replay__meta replay__mono">{{ result.upstream_url }}</div>
      <div v-if="headerLines.length" class="replay__meta replay__mono">
        <div v-for="line in headerLines" :key="line">{{ line }}</div>
      </div>
      <pre class="replay__body">{{ prettyBody }}</pre>
      <p v-if="result.truncated" class="form-hint">响应超过 64 KB，已截断。</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { NButton, NSelect } from 'naive-ui'
import { requestLogService, type ReplayResult } from '@/services/requestLogService'
import { channelApi } from '@/services/channelService'
import { modelApi } from '@/services/modelService'
import { toastApiError } from '@/utils/error'

const props = defineProps<{ traceId: string; model: string; endpointType: string; defaultConfigId?: number }>()

const configID = ref<number | null>(null)
const options = ref<Array<{ label: string; value: number; disabled?: boolean }>>([])
const loadingOptions = ref(false)
const replaying = ref(false)
const result = ref<ReplayResult | null>(null)

const headerLines = computed(() => Object.entries(result.value?.response_headers || {}).map(([key, value]) => `${key}: ${value}`))

const prettyBody = computed(() => {
  const body = result.value?.response_body || ''
  try {
    return JSON.stringify(JSON.parse(body), null, 2)
  } catch {
    return body
  }
})

async function loadOptions() {
  options.value = []
  configID.value = null
  result.value = null
  if (!props.model) return
  loadingOptions.value = true
  try {
    const models = await modelApi.list({ page: 1, page_size: 50, name: props.model })
    const target = models.items.find((item) => item.name === props.model)
    if (!target) return
    const related = await channelApi.getChannelsByModel(target.id)
    options.value = related.map((item) => {
      const supports = item.endpoint_types.includes(props.endpointType)
      const inactive = item.channel_status !== 'active' || item.config_status !== 'active'
      return {
        label: `${item.channel_name} / ${item.channel_model}${inactive ? '（停用）' : ''}${supports ? '' : '（未启用该端点）'}`,
        value: item.config_id,
        disabled: !supports,
      }
    })
    const preferred = options.value.find((item) => item.value === props.defaultConfigId && !item.disabled)
    configID.value = (preferred || options.value.find((item) => !item.disabled))?.value ?? null
  } catch (err) {
    toastApiError(err, '加载可重放的渠道模型失败')
  } finally {
    loadingOptions.value = false
  }
}

async function handleReplay() {
  if (!configID.value) return
  replaying.value = true
  try {
    result.value = await requestLogService.replay(props.traceId, configID.value)
  } catch (err) {
    toastApiError(err, '重放失败')
  } finally {
    replaying.value = false
  }
}

watch(() => [props.traceId, props.model] as const, loadOptions, { immediate: true })
</script>

<style scoped>
.replay {
  padding: 14px 16px;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-lg);
  background: #fff;
}

.replay__title {
  margin: 0;
  font-size: 13px;
  font-weight: 650;
}

.replay__pill {
  display: inline-flex;
  align-items: center;
  height: 20px;
  padding: 0 8px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 650;
}

.replay__pill--success {
  background: var(--hydra-text);
  color: #fff;
}

.replay__pill--error {
  background: #fdecea;
  color: #b42318;
}

.replay__mono,
.replay__body {
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
}

.replay__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.replay__controls {
  display: flex;
  align-items: center;
  gap: 8px;
}

.replay__select {
  width: 320px;
}

.replay__result {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.replay__summary {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 13px;
}

.replay__meta {
  font-size: 12px;
  color: var(--hydra-text-tertiary);
  word-break: break-all;
}

.replay__body {
  margin: 0;
  max-height: 360px;
  overflow: auto;
  padding: 10px 12px;
  border-radius: 8px;
  border: 1px solid var(--hydra-border);
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
