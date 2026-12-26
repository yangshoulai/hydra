<template>
  <section class="panel-card">
    <div class="panel-card__body">
      <n-form label-placement="top" size="medium">
        <n-grid :cols="2" :x-gap="16" :y-gap="18" responsive="screen" item-responsive>
          <n-grid-item span="2 m:1">
            <n-form-item label="默认权重">
              <div class="form-stack">
                <n-input-number v-model:value="network.weight" :min="1" :max="1000" style="width: 100%" placeholder="1-1000" />
                <p class="form-hint">新增模型时使用的初始权重，不影响已有模型。</p>
              </div>
            </n-form-item>
          </n-grid-item>
          <n-grid-item span="2 m:1">
            <n-form-item label="网络代理">
              <div class="form-stack">
                <n-switch v-model:value="network.useProxy" aria-label="使用系统网络代理" style="align-self: flex-start" />
                <p class="form-hint">开启后，该渠道的请求经由系统设置中的网络代理发出。</p>
              </div>
            </n-form-item>
          </n-grid-item>
        </n-grid>
        <n-form-item label="补充客户端请求头">
          <div class="form-stack">
            <n-select v-model:value="network.headerProfile" :options="headerProfileOptions" :loading="loadingProfiles" :disabled="loadingProfiles" placeholder="不补充" />
            <p class="form-hint">{{ headerProfileHint }}</p>
          </div>
        </n-form-item>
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

        <n-grid :cols="3" :x-gap="16" :y-gap="18" responsive="screen" item-responsive>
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
import { settingsService } from '@/services/settingsService'
import type { BalanceProvider, BodyRule, BodyRuleOp, Channel } from '@/types/channel'
import { buildModelTestClientHeaderProfileOptions, parseModelTestClientHeaderProfiles, type ModelTestClientHeaderProfile } from '@/utils/modelTestClientHeaders'
import { useEndpointStore } from '@/stores/endpoint'

export interface ChannelAdvancedValue {
  weight: number
  use_proxy: boolean
  /** 未修改时不提交，避免改动旧版手填请求头或已失效的档案绑定 */
  proxy_header_profile_id?: string | null
  body_rules: BodyRule[]
  balance_provider: BalanceProvider | ''
  balance_threshold: number | null
  balance_auto_disable: boolean
}

const props = defineProps<{ channel?: Channel | null }>()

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

// 档案 ID 为字符串，数字仅表示下拉框中的本地选项，避免与用户设置的 ID 冲突
const NO_HEADERS = 0
const LEGACY_HEADERS = -1
type HeaderChoice = string | typeof NO_HEADERS | typeof LEGACY_HEADERS
const network = reactive({ weight: 100 as number | null, useProxy: false, headerProfile: NO_HEADERS as HeaderChoice })
const savedHeaderProfile = ref<HeaderChoice>(NO_HEADERS)
const profiles = ref<ModelTestClientHeaderProfile[]>([])
const loadingProfiles = ref(false)
const profilesFailed = ref(false)

const headerProfileOptions = computed(() => {
  const saved = savedHeaderProfile.value
  const options = buildModelTestClientHeaderProfileOptions(profiles.value, '仅补充测试 User-Agent')
  const choices: { label: string; value: HeaderChoice; disabled?: boolean }[] = [{ label: '不补充', value: NO_HEADERS }, ...options]
  if (saved === LEGACY_HEADERS) {
    choices.push({ label: '沿用旧版本手填的请求头', value: LEGACY_HEADERS })
  } else if (saved && !options.some((option) => option.value === saved)) {
    choices.push({ label: loadingProfiles.value || profilesFailed.value ? saved : `档案已失效（${saved}）`, value: saved, disabled: true })
  }
  return choices
})

const headerProfileHint = computed(() => {
  const selected = network.headerProfile
  if (selected === LEGACY_HEADERS) return '当前沿用旧配置，改选其他选项并保存后将清除手填的请求头。'
  if (profilesFailed.value) return '请求头档案加载失败，原选择已保留。'
  if (selected && !loadingProfiles.value && !profiles.value.some((item) => item.id === selected)) return '系统设置中找不到此档案，当前不补充请求头，请重新选择。'
  return '部分上游只接受特定客户端。仅补充请求中缺少的请求头，档案在系统设置中维护；模型测试同样使用。'
})

async function loadProfiles() {
  loadingProfiles.value = true
  profilesFailed.value = false
  try {
    const settings = await settingsService.getAllSettings()
    profiles.value = parseModelTestClientHeaderProfiles(settings.model_test_client_header_profiles)
  } catch {
    profilesFailed.value = true
  } finally {
    loadingProfiles.value = false
  }
}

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
  network.weight = channel?.weight ?? 100
  network.useProxy = !!channel?.use_proxy
  savedHeaderProfile.value = channel?.proxy_header_profile_id
    ?? (Object.keys(channel?.proxy_default_headers ?? {}).length ? LEGACY_HEADERS : NO_HEADERS)
  network.headerProfile = savedHeaderProfile.value
}

watch(() => props.channel, (channel) => reset(channel), { immediate: true })

onMounted(() => {
  endpointStore.fetchEndpoints().catch(() => undefined)
  void loadProfiles()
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
  const choice = network.headerProfile
  return {
    value: {
      weight: network.weight || 100,
      use_proxy: network.useProxy,
      ...(choice !== LEGACY_HEADERS && choice !== savedHeaderProfile.value ? { proxy_header_profile_id: choice === NO_HEADERS ? null : choice } : {}),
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
