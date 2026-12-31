<template>
  <n-drawer :show="visible" width="min(1180px, 100vw)" placement="right" :mask-closable="true" @update:show="(value: boolean) => !value && requestClose()">
    <n-drawer-content :title="channel ? `渠道 · ${channel.name}` : '新建渠道'" closable :body-content-style="{ padding: '12px 20px 20px' }">
      <n-spin :show="loading">
        <n-tabs v-model:value="tab" type="line" animated>
          <n-tab-pane name="connection" tab="连接与密钥" display-directive="show">
            <div class="workbench-pane">
              <section class="panel-card">
                <div class="panel-card__body">
                  <n-form label-placement="top" size="medium">
                    <n-grid :cols="2" :x-gap="16" :y-gap="18" responsive="screen" item-responsive>
                      <n-grid-item span="2 m:1">
                        <n-form-item label="渠道名称" required>
                          <n-input v-model:value="form.name" maxlength="100" placeholder="例如：OpenAI 官方" />
                        </n-form-item>
                      </n-grid-item>
                      <n-grid-item span="2 m:1">
                        <n-form-item label="状态">
                          <n-select v-model:value="form.status" :options="statusOptions" />
                        </n-form-item>
                      </n-grid-item>
                      <n-grid-item span="2">
                        <n-form-item label="接口地址" required>
                          <div class="form-stack">
                            <n-input v-model:value="form.base_url" maxlength="500" placeholder="例如：https://api.openai.com" />
                            <p class="form-hint">不带版本号时自动补全 /v1；地址已包含版本路径（如 /v1、/api/v3）时按原样拼接。</p>
                          </div>
                        </n-form-item>
                      </n-grid-item>
                      <n-grid-item span="2">
                        <n-form-item label="描述">
                          <n-input v-model:value="form.description" type="textarea" maxlength="500" :autosize="{ minRows: 1, maxRows: 4 }" placeholder="可选" />
                        </n-form-item>
                      </n-grid-item>
                    </n-grid>
                  </n-form>
                </div>
              </section>
              <ChannelKeysPanel
                v-model:draft="keyDraft"
                :channel-id="channel?.id || 0"
                :keys="channel?.channel_keys || []"
                :balance-enabled="!!channel?.balance_provider"
                @changed="reloadKeys"
              />
            </div>
          </n-tab-pane>
          <n-tab-pane name="models" :tab="modelTabTitle" display-directive="show">
            <n-empty v-if="!channel" description="保存连接信息后，即可从上游选择模型" style="padding: 48px 0">
              <template #extra>
                <n-button type="primary" secondary :loading="saving" @click="saveAndPick">保存并选择模型</n-button>
              </template>
            </n-empty>
            <ChannelModelsPanel
              v-else
              ref="modelsPanel"
              v-model:drafts="drafts"
              :channel-id="channel.id"
              :channel-name="channel.name"
              :channel-weight="channel.weight"
              :has-keys="hasActiveKey"
            />
          </n-tab-pane>
          <n-tab-pane name="advanced" tab="高级" display-directive="show">
            <ChannelAdvancedPanel ref="advancedPanel" :channel="channel" />
          </n-tab-pane>
        </n-tabs>
      </n-spin>
      <template #footer>
        <n-space justify="end" align="center">
          <n-text v-if="changeSummary" depth="3" style="font-size: 12px">{{ changeSummary }}</n-text>
          <n-button @click="requestClose">关闭</n-button>
          <n-button v-if="!channel" type="primary" :loading="saving" @click="saveAndPick">保存并选择模型</n-button>
          <n-button v-else type="primary" :loading="saving" @click="handleSave">保存</n-button>
        </n-space>
      </template>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import { computed, nextTick, reactive, ref, shallowRef, watch } from 'vue'
import { NButton, NDrawer, NDrawerContent, NEmpty, NForm, NFormItem, NGrid, NGridItem, NInput, NSelect, NSpace, NSpin, NTabPane, NTabs, NText } from 'naive-ui'
import ChannelAdvancedPanel from '@/components/channel/ChannelAdvancedPanel.vue'
import ChannelKeysPanel from '@/components/channel/ChannelKeysPanel.vue'
import ChannelModelsPanel from '@/components/channel/ChannelModelsPanel.vue'
import { channelApi } from '@/services/channelService'
import { feedback } from '@/services/feedback'
import type { Channel } from '@/types/channel'
import { buildModelChanges, draftFromConfig, parseKeyLines, validateDrafts, type ModelDraft } from '@/utils/channelModels'
import { toastApiError } from '@/utils/error'

export type WorkbenchTab = 'connection' | 'models' | 'advanced'

const visible = defineModel<boolean>('show', { required: true })
/** channelId 为 0 表示新建 */
const props = defineProps<{ channelId: number; initialTab?: WorkbenchTab }>()
const emit = defineEmits<{ saved: [] }>()

const tab = ref<WorkbenchTab>('connection')
const channel = shallowRef<Channel | null>(null)
const loading = ref(false)
const saving = ref(false)
const drafts = ref<ModelDraft[]>([])
const keyDraft = ref('')
const modelsPanel = ref<InstanceType<typeof ChannelModelsPanel> | null>(null)
const advancedPanel = ref<InstanceType<typeof ChannelAdvancedPanel> | null>(null)
const form = reactive({ name: '', base_url: '', status: 'active' as 'active' | 'inactive', description: '' })
let baseline = ''

const statusOptions = [
  { label: '启用', value: 'active' },
  { label: '停用', value: 'inactive' },
]

const hasActiveKey = computed(() => !!channel.value?.channel_keys?.some((item) => item.status === 'active'))
const modelChanges = computed(() => buildModelChanges(drafts.value, channel.value?.model_configs || []))
const modelTabTitle = computed(() => (channel.value ? `模型（${drafts.value.filter((item) => !item.removed).length}）` : '模型'))
const changeSummary = computed(() => {
  const changes = modelChanges.value
  const parts = [
    [changes?.add_models.length, '新增'],
    [changes?.update_models.length, '修改'],
    [changes?.delete_model_ids.length, '移除'],
  ]
    .filter(([count]) => count)
    .map(([count, label]) => `${label} ${count}`)
  const pendingKeys = parseKeyLines(keyDraft.value).length
  return [parts.length ? `模型：${parts.join('、')}` : '', pendingKeys ? `新增密钥 ${pendingKeys}` : ''].filter(Boolean).join('；')
})

/** 基础信息与高级设置的快照，用于判断是否有未保存的修改 */
function snapshot() {
  return JSON.stringify([form, advancedPanel.value?.collect().value ?? null])
}

function isDirty() {
  return !!keyDraft.value.trim() || !!modelChanges.value || snapshot() !== baseline
}

async function apply(next: Channel | null) {
  channel.value = next
  form.name = next?.name || ''
  form.base_url = next?.base_url || ''
  form.status = next?.status || 'active'
  form.description = next?.description || ''
  drafts.value = (next?.model_configs || []).map(draftFromConfig).sort((a, b) => a.channel_model.localeCompare(b.channel_model))
  keyDraft.value = ''
  await nextTick()
  baseline = snapshot()
}

// immediate：从 ?open=<id> 进入时，组件挂载前 show 已经为 true
watch(visible, async (show) => {
  if (!show) return
  tab.value = props.initialTab || 'connection'
  modelsPanel.value?.reset()
  await apply(null)
  if (!props.channelId) return
  loading.value = true
  try {
    await apply(await channelApi.get(props.channelId))
  } catch (err) {
    toastApiError(err, '加载渠道失败')
    visible.value = false
  } finally {
    loading.value = false
  }
}, { immediate: true })

/** 密钥操作立即生效，只刷新密钥，保留其他未保存的修改 */
async function reloadKeys() {
  if (!channel.value) return
  emit('saved')
  try {
    const latest = await channelApi.get(channel.value.id)
    channel.value.channel_keys = latest.channel_keys
    channel.value = { ...channel.value }
  } catch (err) {
    toastApiError(err, '刷新密钥失败')
  }
}

function invalid(target: WorkbenchTab, message: string) {
  tab.value = target
  feedback.message?.error(message)
  return false
}

async function save(): Promise<boolean> {
  if (!form.name.trim()) return invalid('connection', '请填写渠道名称')
  if (!/^https?:\/\/[^\s/]+/.test(form.base_url.trim())) return invalid('connection', '接口地址必须以 http:// 或 https:// 开头')
  const draftError = validateDrafts(drafts.value)
  if (draftError) return invalid('models', draftError)
  const advanced = advancedPanel.value?.collect()
  if (advanced?.error) return invalid('advanced', advanced.error)

  const payload = { ...form, ...advanced?.value }
  const keys = parseKeyLines(keyDraft.value)
  const changes = modelChanges.value
  saving.value = true
  try {
    let id = channel.value?.id
    if (!id) {
      id = (await channelApi.create({ ...payload, keys })).id
    } else {
      const { balance_threshold, ...rest } = payload
      await channelApi.update(id, balance_threshold == null ? { ...rest, clear_balance_threshold: true } : payload)
      if (keys.length) await channelApi.addKeys(id, keys)
      keyDraft.value = ''
      if (changes) {
        const result = await channelApi.applySync(id, changes)
        if (result.created_models?.length) feedback.message?.info(`已新建统一模型：${result.created_models.join('、')}`)
        void modelsPanel.value?.loadUnifiedModels()
      }
    }
    emit('saved')
    await apply(await channelApi.get(id))
    feedback.message?.success('渠道已保存')
    return true
  } catch (err) {
    toastApiError(err, '保存失败')
    return false
  } finally {
    saving.value = false
  }
}

async function handleSave() {
  await save()
}

/** 新建流程：保存连接信息后直接进入模型选择 */
async function saveAndPick() {
  if (!(await save())) return
  tab.value = 'models'
  await nextTick()
  if (hasActiveKey.value) modelsPanel.value?.openPicker()
}

function requestClose() {
  if (saving.value) return
  if (!isDirty()) {
    visible.value = false
    return
  }
  feedback.dialog?.warning({
    title: '放弃未保存的修改？',
    content: '当前渠道有修改尚未保存，关闭后将丢失。',
    positiveText: '放弃修改',
    negativeText: '继续编辑',
    onPositiveClick: () => {
      visible.value = false
    },
  })
}
</script>

<style scoped>
.workbench-pane {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
</style>
