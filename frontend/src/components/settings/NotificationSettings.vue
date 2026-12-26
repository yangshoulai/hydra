<template>
  <section class="panel-card">
    <header class="panel-card__header">
      <h3 class="panel-card__title">通知</h3>
      <n-tag v-if="statusText" size="small" :bordered="false">{{ statusText }}</n-tag>
    </header>
    <div class="panel-card__body setting-list">
      <div class="setting-row">
        <div class="setting-row__info">
          <div class="setting-row__label">启用通知</div>
          <div class="setting-row__desc">完成渠道配置并勾选事件后才会发送。</div>
        </div>
        <div class="setting-row__control">
          <n-switch :value="Boolean(form.notification_enabled)" aria-label="启用通知" @update:value="(value: boolean) => (form.notification_enabled = value)" />
        </div>
      </div>

      <div class="setting-row">
        <div class="setting-row__info">
          <div class="setting-row__label">通知渠道</div>
          <div class="setting-row__desc">Webhook 支持通用 JSON、飞书、企业微信和钉钉机器人。</div>
        </div>
        <div class="setting-row__control">
          <div class="notification-channel">
            <n-select v-model:value="channel" :options="channelOptions" />
            <n-button @click="showModal = true">{{ notificationChannelReady(form) ? '修改配置' : '配置' }}</n-button>
          </div>
        </div>
      </div>

      <div class="setting-row setting-row--block">
        <div class="setting-row__info">
          <div class="setting-row__label">通知事件</div>
        </div>
        <n-checkbox-group v-model:value="events" class="notification-events">
          <label v-for="item in NOTIFICATION_EVENTS" :key="item.value" class="notification-event">
            <n-checkbox :value="item.value">{{ item.label }}</n-checkbox>
            <span>{{ item.description }}</span>
          </label>
        </n-checkbox-group>
      </div>
    </div>

    <NotificationChannelModal v-model:show="showModal" :channel="channel" :value="channelConfig" @confirm="applyChannelConfig" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { NButton, NCheckbox, NCheckboxGroup, NSelect, NSwitch, NTag } from 'naive-ui'
import NotificationChannelModal, {
  type NotificationChannel,
  type NotificationChannelConfig,
  type WebhookFormat,
} from '@/components/settings/NotificationChannelModal.vue'
import { NOTIFICATION_EVENTS, notificationChannelReady, parseNotificationEvents, type SettingsForm } from '@/utils/settings'

const form = defineModel<SettingsForm>('form', { required: true })
const showModal = ref(false)

const channelOptions = [
  { label: 'Telegram', value: 'telegram' },
  { label: 'Webhook', value: 'webhook' },
]

const channel = computed<NotificationChannel>({
  get: () => (form.value.notification_channel === 'webhook' ? 'webhook' : 'telegram'),
  set: (value) => (form.value.notification_channel = value),
})
const events = computed<string[]>({
  get: () => parseNotificationEvents(form.value.notification_events),
  set: (value) => (form.value.notification_events = JSON.stringify(parseNotificationEvents(JSON.stringify(value)))),
})

const statusText = computed(() => {
  if (!form.value.notification_enabled) return ''
  if (!notificationChannelReady(form.value)) return '待配置渠道'
  return events.value.length === 0 ? '待选择事件' : ''
})

const text = (key: string) => String(form.value[key] ?? '')
const channelConfig = computed<NotificationChannelConfig>(() => ({
  telegram_bot_token: text('notification_telegram_bot_token'),
  telegram_chat_id: text('notification_telegram_chat_id'),
  webhook_url: text('notification_webhook_url'),
  webhook_format: (text('notification_webhook_format') || 'generic') as WebhookFormat,
  webhook_secret: text('notification_webhook_secret'),
}))

function applyChannelConfig(value: NotificationChannelConfig) {
  for (const [key, item] of Object.entries(value)) form.value[`notification_${key}`] = item
}
</script>

<style scoped>
.notification-channel {
  display: flex;
  gap: 8px;
  width: 100%;
}

.notification-events {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.notification-event {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px 12px;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-md);
  cursor: pointer;
}

.notification-event:hover {
  border-color: var(--hydra-border-strong);
}

.notification-event span {
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}

@media (max-width: 820px) {
  .notification-events {
    grid-template-columns: 1fr;
  }
}
</style>
