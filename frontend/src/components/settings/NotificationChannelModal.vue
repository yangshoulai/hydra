<template>
  <n-modal
    :show="show"
    preset="dialog"
    :title="channel === 'webhook' ? 'Webhook 渠道配置' : 'Telegram 渠道配置'"
    :mask-closable="true"
    style="width: 560px"
    @update:show="(value: boolean) => emit('update:show', value)"
  >
    <n-space v-if="channel === 'telegram'" vertical :size="12">
      <div>
        <n-input
          v-model:value="draft.telegram_bot_token"
          type="password"
          show-password-on="click"
          placeholder="Bot Token，例如：123456789:AAHxxxx"
        />
        <div class="form-hint">在 Telegram 中通过 BotFather 创建 Bot 后获取。</div>
      </div>
      <div>
        <n-input v-model:value="draft.telegram_chat_id" placeholder="Chat ID，例如：123456789 或 -1001234567890" />
        <div class="form-hint">可填写个人、群组或频道的 Chat ID；确保 Bot 已加入目标会话。</div>
      </div>
    </n-space>

    <n-space v-else vertical :size="12">
      <n-select v-model:value="draft.webhook_format" :options="webhookFormatOptions" placeholder="消息格式" />
      <div>
        <n-input v-model:value="draft.webhook_url" placeholder="Webhook 地址，例如：https://open.feishu.cn/open-apis/bot/v2/hook/xxx" />
        <div class="form-hint">{{ formatHint }}</div>
      </div>
      <div>
        <n-input
          v-model:value="draft.webhook_secret"
          type="password"
          show-password-on="click"
          :placeholder="draft.webhook_format === 'wecom' ? '企业微信无需签名密钥' : '签名密钥（可选）'"
          :disabled="draft.webhook_format === 'wecom'"
        />
        <div class="form-hint">{{ secretHint }}</div>
      </div>
    </n-space>

    <template #action>
      <n-space>
        <n-button @click="emit('update:show', false)">取消</n-button>
        <n-button :loading="testing" @click="handleTest">发送测试</n-button>
        <n-button type="primary" @click="handleConfirm">保存到草稿</n-button>
      </n-space>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import axios from 'axios'
import { NButton, NInput, NModal, NSelect, NSpace, useMessage } from 'naive-ui'
import { settingsService } from '@/services/settingsService'

export type NotificationChannel = 'telegram' | 'webhook'
export type WebhookFormat = 'generic' | 'feishu' | 'wecom' | 'dingtalk'

export interface NotificationChannelConfig {
  telegram_bot_token: string
  telegram_chat_id: string
  webhook_url: string
  webhook_format: WebhookFormat
  webhook_secret: string
}

const props = defineProps<{ show: boolean; channel: NotificationChannel; value: NotificationChannelConfig }>()
const emit = defineEmits<{ 'update:show': [value: boolean]; confirm: [value: NotificationChannelConfig] }>()

const message = useMessage()
const testing = ref(false)
const draft = reactive<NotificationChannelConfig>({ ...props.value })

watch(
  () => props.show,
  (visible) => {
    if (visible) Object.assign(draft, props.value)
  },
)

const webhookFormatOptions = [
  { label: '通用 JSON', value: 'generic' },
  { label: '飞书机器人', value: 'feishu' },
  { label: '企业微信机器人', value: 'wecom' },
  { label: '钉钉机器人', value: 'dingtalk' },
]

const formatHint = computed(() => {
  switch (draft.webhook_format) {
    case 'feishu':
      return '在飞书群设置 → 群机器人 → 自定义机器人中获取地址。'
    case 'wecom':
      return '在企业微信群 → 添加群机器人后获取地址。'
    case 'dingtalk':
      return '在钉钉群设置 → 智能群助手 → 自定义机器人中获取地址。'
    default:
      return 'POST JSON：{ event, title, message, fields, timestamp }，适合接入自建告警系统。'
  }
})

const secretHint = computed(() => {
  switch (draft.webhook_format) {
    case 'feishu':
      return '机器人开启「签名校验」时填写。'
    case 'dingtalk':
      return '机器人安全设置选择「加签」时填写（SEC 开头）。'
    case 'wecom':
      return '企业微信机器人通过地址中的 key 鉴权。'
    default:
      return '填写后请求头携带 X-Hydra-Signature（HMAC-SHA256，sha256=<hex>），用于校验来源。'
  }
})

function normalized(): NotificationChannelConfig {
  return {
    telegram_bot_token: draft.telegram_bot_token.trim(),
    telegram_chat_id: draft.telegram_chat_id.trim(),
    webhook_url: draft.webhook_url.trim(),
    webhook_format: draft.webhook_format || 'generic',
    webhook_secret: draft.webhook_format === 'wecom' ? '' : draft.webhook_secret.trim(),
  }
}

function validate(value: NotificationChannelConfig): string {
  if (props.channel === 'telegram') {
    return value.telegram_bot_token && value.telegram_chat_id ? '' : '请先填写 Telegram Bot Token 和 Chat ID'
  }
  if (!/^https?:\/\//i.test(value.webhook_url)) return '请填写以 http:// 或 https:// 开头的 Webhook 地址'
  return ''
}

async function handleTest() {
  const value = normalized()
  const error = validate(value)
  if (error) {
    message.error(error)
    return
  }
  testing.value = true
  try {
    await settingsService.testNotification({ channel: props.channel, ...value })
    message.success('测试通知已发送')
  } catch (err) {
    const detail = axios.isAxiosError(err) ? (err.response?.data as { message?: string } | undefined)?.message : ''
    message.error(detail || '测试通知发送失败')
  } finally {
    testing.value = false
  }
}

function handleConfirm() {
  const value = normalized()
  if (props.channel === 'webhook' && value.webhook_url) {
    const error = validate(value)
    if (error) {
      message.error(error)
      return
    }
  }
  emit('confirm', value)
  emit('update:show', false)
}
</script>
