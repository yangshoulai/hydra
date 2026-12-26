<template>
  <section class="panel-card">
    <header class="panel-card__header">
      <h3 class="panel-card__title">渠道密钥</h3>
      <n-space v-if="keys.length" size="small">
        <n-button size="small" secondary :loading="testing" @click="testAll">检测全部</n-button>
        <n-button v-if="balanceEnabled" size="small" secondary :loading="refreshing" @click="refreshBalance">刷新余额</n-button>
        <n-button v-if="inactiveIds.length" size="small" type="error" quaternary @click="removeInactive">清理停用（{{ inactiveIds.length }}）</n-button>
      </n-space>
    </header>
    <div class="panel-card__body keys-body">
      <div v-for="item in keys" :key="item.id" class="key-row">
        <div class="key-row__main">
          <span class="inline-code">{{ maskKey(item.channel_key_value) }}</span>
          <n-input
            :default-value="item.remark"
            class="key-row__remark"
            size="tiny"
            maxlength="200"
            placeholder="备注"
            :aria-label="`密钥 ${item.id} 的备注`"
            @blur="(event: FocusEvent) => saveRemark(item, (event.target as HTMLInputElement).value)"
          />
          <span v-if="balanceText(item)" class="muted key-row__info">{{ balanceText(item) }}</span>
          <span v-if="health[item.id]" class="key-row__info" :class="health[item.id]!.status === 'healthy' ? 'muted' : 'key-row__error'">
            {{ health[item.id]!.status === 'healthy' ? '可用' : health[item.id]!.message }}
          </span>
        </div>
        <n-switch
          size="small"
          :value="item.status === 'active'"
          :aria-label="`启用密钥 ${item.id}`"
          @update:value="(value: boolean) => toggle(item, value)"
        />
        <component :is="action(item, 'copy')" />
        <component :is="action(item, 'delete')" />
      </div>
      <n-input
        v-model:value="draft"
        type="textarea"
        :autosize="{ minRows: keys.length ? 1 : 3, maxRows: 10 }"
        :placeholder="keys.length ? '添加密钥，每行一个，随「保存」一起生效' : '粘贴上游 API Key，每行一个；多个密钥会轮询使用，单个密钥限流或失效时自动切换'"
      />
      <p v-if="draftCount" class="form-hint">将添加 {{ draftCount }} 个密钥，重复的会自动跳过。</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { NButton, NInput, NSpace, NSwitch } from 'naive-ui'
import { CopyOutline, TrashOutline } from '@vicons/ionicons5'
import { channelApi } from '@/services/channelService'
import { feedback } from '@/services/feedback'
import type { ChannelKey, ChannelKeyHealthResult } from '@/types/channel'
import { parseKeyLines } from '@/utils/channelModels'
import { toastApiError } from '@/utils/error'
import { renderActionIcon } from '@/utils/tableActions'

const draft = defineModel<string>('draft', { required: true })
const props = defineProps<{ channelId: number; keys: ChannelKey[]; balanceEnabled: boolean }>()
/** 密钥的启停、删除立即生效，通知父组件重新加载 */
const emit = defineEmits<{ changed: [] }>()

const testing = ref(false)
const refreshing = ref(false)
const health = reactive<Record<number, ChannelKeyHealthResult>>({})
const inactiveIds = computed(() => props.keys.filter((item) => item.status === 'inactive').map((item) => item.id))
const draftCount = computed(() => parseKeyLines(draft.value).length)

watch(() => props.channelId, () => Object.keys(health).forEach((id) => delete health[Number(id)]))

function maskKey(value: string) {
  return value.length < 12 ? value.replace(/.(?=.{2})/g, '*') : `${value.slice(0, 6)}****${value.slice(-4)}`
}

function balanceText(item: ChannelKey) {
  if (item.balance_error) return `余额查询失败：${item.balance_error}`
  if (item.balance === undefined || item.balance === null) return ''
  return `余额 ${item.balance.toFixed(2)} ${item.balance_currency || ''}`.trim()
}

function action(item: ChannelKey, kind: 'copy' | 'delete') {
  return kind === 'copy'
    ? renderActionIcon({ tooltip: '复制密钥', ariaLabel: `复制密钥 ${item.id}`, icon: CopyOutline, onClick: () => void copy(item) })
    : renderActionIcon({ tooltip: '删除密钥', ariaLabel: `删除密钥 ${item.id}`, icon: TrashOutline, type: 'error', onClick: () => confirmRemove([item.id], '确定删除该密钥吗？此操作不可恢复。') })
}

async function copy(item: ChannelKey) {
  try {
    await navigator.clipboard.writeText(item.channel_key_value)
    feedback.message?.success('密钥已复制')
  } catch {
    feedback.message?.error('复制失败，浏览器未授权访问剪贴板')
  }
}

async function run(task: () => Promise<unknown>, failure: string) {
  try {
    await task()
    emit('changed')
  } catch (err) {
    toastApiError(err, failure)
  }
}

function toggle(item: ChannelKey, active: boolean) {
  void run(() => channelApi.updateKey(item.id, { status: active ? 'active' : 'inactive' }), '修改密钥状态失败')
}

function saveRemark(item: ChannelKey, remark: string) {
  if (remark.trim() === (item.remark || '')) return
  void run(() => channelApi.updateKey(item.id, { remark: remark.trim() }), '保存备注失败')
}

function confirmRemove(ids: number[], content: string) {
  feedback.dialog?.warning({
    title: '删除密钥',
    content,
    positiveText: '删除',
    negativeText: '取消',
    onPositiveClick: () => run(() => channelApi.batchDeleteKeys(ids), '删除密钥失败'),
  })
}

function removeInactive() {
  confirmRemove(inactiveIds.value, `确定删除全部 ${inactiveIds.value.length} 个停用密钥吗？此操作不可恢复。`)
}

async function testAll() {
  testing.value = true
  try {
    const result = await channelApi.testChannelKeys(props.channelId)
    result.channel_key_results.forEach((item) => (health[item.channel_key_id] = item))
    const text = `${result.healthy_channel_keys} / ${result.total_channel_keys} 个密钥可用`
    if (result.healthy_channel_keys === result.total_channel_keys) feedback.message?.success(text)
    else feedback.message?.error(text)
  } catch (err) {
    toastApiError(err, '检测失败')
  } finally {
    testing.value = false
  }
}

async function refreshBalance() {
  refreshing.value = true
  await run(() => channelApi.refreshBalance(props.channelId), '刷新余额失败')
  refreshing.value = false
}
</script>

<style scoped>
.keys-body {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.key-row {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  border: 1px solid var(--hydra-border);
  border-radius: 8px;
}

.key-row__main {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 12px;
}

.key-row__remark {
  width: 180px;
}

.key-row__info {
  font-size: 12px;
  overflow-wrap: anywhere;
}

.key-row__error {
  color: #b42318;
}
</style>
