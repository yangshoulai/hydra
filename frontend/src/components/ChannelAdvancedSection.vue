<template>
  <section class="panel-card">
    <header class="panel-card__header">
      <h3 class="panel-card__title">高级设置</h3>
    </header>
    <div class="panel-card__body">
      <n-form label-placement="top" size="medium">
        <n-form-item label="请求体改写规则">
          <div class="form-stack rule-editor">
            <div v-for="(rule, index) in rules" :key="rule.uid" class="rule-row">
              <n-select v-model:value="rule.op" class="rule-row__op" size="small" :options="opOptions" placeholder="操作" />
              <n-input v-model:value="rule.path" class="rule-row__path" size="small" placeholder="字段路径，如 max_tokens" />
              <n-input
                v-model:value="rule.valueText"
                class="rule-row__value"
                size="small"
                :disabled="rule.op === 'delete'"
                :placeholder="rule.op === 'delete' ? '无需取值' : valuePlaceholder(rule.op)"
              />
              <n-select
                v-model:value="rule.endpoints"
                class="rule-row__endpoints"
                size="small"
                multiple
                clearable
                max-tag-count="responsive"
                :options="endpointOptions"
                placeholder="全部端点"
              />
              <n-button quaternary circle size="small" type="error" :aria-label="`删除第 ${index + 1} 条规则`" @click="removeRule(index)">
                <template #icon>
                  <n-icon><TrashOutline /></n-icon>
                </template>
              </n-button>
            </div>
            <div>
              <n-button size="small" secondary @click="addRule">
                <template #icon>
                  <n-icon><AddOutline /></n-icon>
                </template>
                添加规则
              </n-button>
            </div>
            <p class="form-hint">
              作用于发往上游的 JSON 请求体（协议转换之后）。取值按 JSON 解析，例如 true、0.7、"text"；无法解析时按字符串处理。model 字段不可改写。
            </p>
          </div>
        </n-form-item>

        <n-grid :cols="3" :x-gap="16" responsive="screen">
          <n-grid-item span="3 m:1">
            <n-form-item label="余额查询">
              <n-select v-model:value="balance.provider" :options="balanceProviderOptions" clearable placeholder="不查询" />
            </n-form-item>
          </n-grid-item>
          <n-grid-item span="3 m:1">
            <n-form-item label="余额告警阈值">
              <n-input-number
                v-model:value="balance.threshold"
                :disabled="!balance.provider"
                :min="0"
                :precision="2"
                clearable
                style="width: 100%"
                placeholder="低于该值时通知"
              />
            </n-form-item>
          </n-grid-item>
          <n-grid-item span="3 m:1">
            <n-form-item label="余额耗尽时停用密钥">
              <n-switch v-model:value="balance.autoDisable" :disabled="!balance.provider" />
            </n-form-item>
          </n-grid-item>
        </n-grid>
        <p v-if="balance.provider" class="form-hint">
          每 30 分钟查询一次启用密钥的余额，余额以上游返回的币种为准；也可以在密钥列表中手动刷新。
        </p>
      </n-form>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { NButton, NForm, NFormItem, NGrid, NGridItem, NIcon, NInput, NInputNumber, NSelect, NSwitch } from 'naive-ui'
import { AddOutline, TrashOutline } from '@vicons/ionicons5'
import type { BalanceProvider, BodyRule, BodyRuleOp, Channel } from '@/types/channel'
import { useEndpointStore } from '@/stores/endpoint'

export interface ChannelAdvancedValue {
  body_rules: BodyRule[]
  balance_provider: BalanceProvider | ''
  balance_threshold: number | null
  balance_auto_disable: boolean
}

const props = defineProps<{ channel?: Channel | null; visible: boolean }>()

interface EditableRule {
  uid: number
  op: BodyRuleOp
  path: string
  valueText: string
  endpoints: string[]
}

const endpointStore = useEndpointStore()
const rules = ref<EditableRule[]>([])
const balance = reactive({ provider: null as BalanceProvider | null, threshold: null as number | null, autoDisable: false })
let uid = 0

const opOptions = [
  { label: '强制设置', value: 'set' },
  { label: '缺省填充', value: 'default' },
  { label: '删除字段', value: 'delete' },
  { label: '数值上限', value: 'max' },
  { label: '数值下限', value: 'min' },
]

const balanceProviderOptions = [
  { label: 'OpenAI 兼容（one-api / new-api）', value: 'openai_compatible' },
  { label: 'OpenRouter', value: 'openrouter' },
  { label: 'DeepSeek', value: 'deepseek' },
  { label: '硅基流动 SiliconFlow', value: 'siliconflow' },
  { label: 'Moonshot / Kimi', value: 'moonshot' },
]

const endpointOptions = computed(() => endpointStore.endpoints.map(ep => ({ label: ep.name, value: ep.type })))

function valuePlaceholder(op: BodyRuleOp) {
  return op === 'max' || op === 'min' ? '数字，如 4096' : '取值，如 true / 0.7 / "text"'
}

function toText(value: unknown): string {
  if (value === undefined || value === null) return ''
  return JSON.stringify(value)
}

function reset(channel?: Channel | null) {
  rules.value = (channel?.body_rules || []).map(rule => ({
    uid: ++uid,
    op: rule.op,
    path: rule.path,
    valueText: toText(rule.value),
    endpoints: rule.endpoints || [],
  }))
  balance.provider = (channel?.balance_provider || null) as BalanceProvider | null
  balance.threshold = channel?.balance_threshold ?? null
  balance.autoDisable = !!channel?.balance_auto_disable
}

watch(() => [props.channel, props.visible] as const, ([channel, visible]) => {
  if (visible) reset(channel)
}, { immediate: true })

onMounted(() => {
  endpointStore.fetchEndpoints().catch(() => undefined)
})

function addRule() {
  rules.value.push({ uid: ++uid, op: 'set', path: '', valueText: '', endpoints: [] })
}

function removeRule(index: number) {
  rules.value.splice(index, 1)
}

function parseValue(text: string): unknown {
  const trimmed = text.trim()
  if (!trimmed) return undefined
  try {
    return JSON.parse(trimmed)
  } catch {
    return trimmed
  }
}

/** 校验并输出提交值；校验失败时返回错误信息 */
function collect(): { value?: ChannelAdvancedValue; error?: string } {
  const bodyRules: BodyRule[] = []
  for (const [index, rule] of rules.value.entries()) {
    const path = rule.path.trim()
    if (!path) return { error: `第 ${index + 1} 条改写规则缺少字段路径` }
    const value = rule.op === 'delete' ? undefined : parseValue(rule.valueText)
    if ((rule.op === 'set' || rule.op === 'default') && value === undefined) {
      return { error: `第 ${index + 1} 条改写规则缺少取值` }
    }
    if ((rule.op === 'max' || rule.op === 'min') && typeof value !== 'number') {
      return { error: `第 ${index + 1} 条改写规则的取值必须是数字` }
    }
    bodyRules.push({ op: rule.op, path, value, endpoints: rule.endpoints.length ? rule.endpoints : undefined })
  }
  return {
    value: {
      body_rules: bodyRules,
      balance_provider: balance.provider || '',
      balance_threshold: balance.provider ? balance.threshold : null,
      balance_auto_disable: !!balance.provider && balance.autoDisable,
    },
  }
}

defineExpose({ collect })
</script>

<style scoped>
.rule-editor {
  width: 100%;
  gap: 8px;
}

.rule-row {
  display: grid;
  grid-template-columns: 120px minmax(140px, 1fr) minmax(120px, 1fr) minmax(150px, 1.2fr) 32px;
  gap: 8px;
  align-items: center;
}

@media (max-width: 820px) {
  .rule-row {
    grid-template-columns: 1fr 1fr;
  }
}
</style>
