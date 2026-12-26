<template>
  <div class="app-page settings-page">
    <n-alert v-if="loadError" type="error" :bordered="false">
      <div class="settings-notice">
        <span>{{ loadError }}</span>
        <n-button text type="error" @click="loadSettings">重试</n-button>
      </div>
    </n-alert>
    <n-alert v-if="applicationNotice" :type="application.state === 'failed' ? 'error' : 'default'" :bordered="false">{{ applicationNotice }}</n-alert>

    <n-tabs :value="tab" type="line" @update:value="switchTab">
      <n-tab v-for="item in SETTINGS_TABS" :key="item.name" :name="item.name">
        {{ item.label }}<span v-if="changedTabs.has(item.name)" class="settings-dot" title="有未保存的修改" />
      </n-tab>
    </n-tabs>

    <section v-if="isLoading" class="panel-card">
      <div class="panel-card__body"><n-skeleton text :repeat="8" /></div>
    </section>

    <template v-else-if="loaded">
      <SettingGroups v-if="SETTING_GROUPS[tab]" v-model:form="form" :groups="SETTING_GROUPS[tab]!" />
      <NotificationSettings v-if="tab === 'notification'" v-model:form="form" />
      <HeaderProfilesEditor v-if="tab === 'test'" v-model:profiles="headerProfiles" />
      <template v-if="tab === 'diagnosis'">
        <RouteDiagnosisPanel />
        <ClientAccessPanel :server-port="Number(saved.server_port) || 8080" />
      </template>
      <template v-if="tab === 'system'">
        <StoragePanel />
        <ConfigBundlePanel />
        <section class="panel-card">
          <div class="panel-card__body setting-list">
            <div class="setting-row">
              <div class="setting-row__info">
                <div class="setting-row__label">恢复上一次的系统设置</div>
                <div class="setting-row__desc">撤销最近一次保存，不影响渠道、模型和令牌。</div>
              </div>
              <div class="setting-row__control"><n-button @click="restorePrevious">恢复</n-button></div>
            </div>
          </div>
        </section>
      </template>
    </template>

    <transition name="settings-bar">
      <footer v-if="changedCount > 0" class="settings-bar">
        <span>{{ changedCount }} 项修改尚未保存</span>
        <div class="settings-bar__actions">
          <n-button size="small" quaternary :disabled="isSaving" @click="discard">放弃修改</n-button>
          <n-button size="small" type="primary" :loading="isSaving" @click="handleSave">保存</n-button>
        </div>
      </footer>
    </transition>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router'
import { NAlert, NButton, NSkeleton, NTab, NTabs, useDialog, useMessage } from 'naive-ui'
import ClientAccessPanel from '@/components/settings/ClientAccessPanel.vue'
import ConfigBundlePanel from '@/components/settings/ConfigBundlePanel.vue'
import HeaderProfilesEditor from '@/components/settings/HeaderProfilesEditor.vue'
import NotificationSettings from '@/components/settings/NotificationSettings.vue'
import RouteDiagnosisPanel from '@/components/settings/RouteDiagnosisPanel.vue'
import SettingGroups from '@/components/settings/SettingGroups.vue'
import StoragePanel from '@/components/settings/StoragePanel.vue'
import { settingsService, type ApplicationStatus } from '@/services/settingsService'
import { getErrorMessage, toastApiError } from '@/utils/error'
import { encodeHeaderProfiles, toHeaderProfileDrafts, validateHeaderProfiles, type HeaderProfileDraft } from '@/utils/modelTestClientHeaders'
import {
  HEADER_PROFILES_KEY,
  SETTINGS_TABS,
  SETTING_GROUPS,
  changedSettings,
  decodeSettings,
  encodeSettings,
  settingTab,
  validateSettings,
  type SettingsForm,
  type SettingsTab,
} from '@/utils/settings'

const route = useRoute()
const router = useRouter()
const dialog = useDialog()
const message = useMessage()

const isLoading = ref(false)
const loaded = ref(false)
const isSaving = ref(false)
const loadError = ref('')
const form = ref<SettingsForm>({})
const headerProfiles = ref<HeaderProfileDraft[]>([])
/** 已保存内容规范化后的结果，用于判断是否有修改 */
const saved = ref<Record<string, string>>({})
/** 服务端存储的原文，保存时用于冲突检测 */
let stored: Record<string, string> = {}

const tab = computed<SettingsTab>(() => SETTINGS_TABS.find((item) => item.name === route.query.tab)?.name ?? 'gateway')
function switchTab(name: string) {
  void router.replace({ query: name === 'gateway' ? {} : { tab: name } })
}

const encodeAll = () => ({ ...encodeSettings(form.value), [HEADER_PROFILES_KEY]: encodeHeaderProfiles(headerProfiles.value) })
const patch = computed(() => (loaded.value ? changedSettings(saved.value, encodeAll()) : {}))
const changedCount = computed(() => Object.keys(patch.value).length)
const changedTabs = computed(() => new Set(Object.keys(patch.value).map(settingTab)))

function applyRaw(raw: Record<string, string>) {
  form.value = decodeSettings(raw)
  headerProfiles.value = toHeaderProfileDrafts(raw[HEADER_PROFILES_KEY])
  saved.value = encodeAll()
}

async function loadSettings() {
  isLoading.value = true
  loadError.value = ''
  try {
    const result = await settingsService.load()
    stored = result.settings
    applyRaw(stored)
    application.value = result.application
    loaded.value = true
    scheduleStatusCheck()
  } catch (err) {
    loadError.value = getErrorMessage(err, '加载系统设置失败')
  } finally {
    isLoading.value = false
  }
}

function discard() {
  applyRaw(stored)
}

async function handleSave() {
  const problem = validateSettings(form.value)
  const profileProblem = validateHeaderProfiles(headerProfiles.value)
  if (problem || profileProblem) {
    message.error(problem?.message || profileProblem)
    switchTab(problem?.tab || 'test')
    return
  }
  if (!('server_port' in patch.value)) return save()
  dialog.warning({
    title: '修改服务端口',
    content: `服务将重启并改为监听 ${patch.value.server_port} 端口，之后需要用新端口访问控制台，客户端的网关地址也要同步修改。`,
    positiveText: '保存并重启',
    negativeText: '取消',
    onPositiveClick: () => save(),
  })
}

async function save() {
  const changes = { ...patch.value }
  isSaving.value = true
  try {
    // 携带修改前的值，避免覆盖其它页面刚保存的内容
    const expected = Object.fromEntries(Object.keys(changes).filter((key) => key in stored).map((key) => [key, stored[key]!]))
    application.value = await settingsService.update(changes, expected)
    stored = { ...stored, ...changes }
    saved.value = { ...saved.value, ...changes }
    message.success(application.value.state === 'pending_restart' ? '已保存，服务正在重启' : '已保存')
    scheduleStatusCheck()
  } catch (err) {
    toastApiError(err, '保存失败')
  } finally {
    isSaving.value = false
  }
}

function restorePrevious() {
  dialog.warning({
    title: '恢复上一次的系统设置',
    content: '将撤销最近一次保存的系统设置并立即生效。',
    positiveText: '恢复',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await settingsService.restorePrevious()
        message.success('已恢复上一次的设置')
        await loadSettings()
      } catch (err) {
        toastApiError(err, '恢复失败')
      }
    },
  })
}

// 端口等设置需要重启服务，轮询直到生效
const application = ref<ApplicationStatus>({ state: 'applied' })
const applicationNotice = computed(() => {
  if (application.value.state === 'pending_restart') return application.value.error || '设置已保存，服务正在重启…'
  if (application.value.state === 'failed') return `设置应用失败：${application.value.error || '未知错误'}`
  return ''
})
let statusTimer: ReturnType<typeof setTimeout> | undefined
function scheduleStatusCheck() {
  clearTimeout(statusTimer)
  if (application.value.state !== 'pending_restart') return
  statusTimer = setTimeout(async () => {
    try {
      application.value = (await settingsService.load()).application
    } catch {
      application.value = { state: 'pending_restart', error: '暂时无法连接服务；如果修改了端口，请用新端口打开控制台' }
    }
    scheduleStatusCheck()
  }, 1500)
}

function warnUnload(event: BeforeUnloadEvent) {
  if (changedCount.value > 0) event.preventDefault()
}

onBeforeRouteLeave(() => {
  if (changedCount.value === 0) return true
  return new Promise<boolean>((resolve) => {
    dialog.warning({
      title: '有未保存的修改',
      content: `${changedCount.value} 项系统设置尚未保存，离开后将丢失。`,
      positiveText: '放弃并离开',
      negativeText: '留在此页',
      onPositiveClick: () => resolve(true),
      onNegativeClick: () => resolve(false),
      onClose: () => resolve(false),
      onMaskClick: () => resolve(false),
      onEsc: () => resolve(false),
    })
  })
})

onMounted(() => {
  window.addEventListener('beforeunload', warnUnload)
  void loadSettings()
})
onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', warnUnload)
  clearTimeout(statusTimer)
})
</script>

<style scoped>
.settings-page {
  max-width: 1100px;
}

.settings-notice {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.settings-dot {
  width: 6px;
  height: 6px;
  margin-left: 6px;
  border-radius: 50%;
  background: var(--hydra-text);
}

/* 有修改时才出现，固定在可视区底部 */
.settings-bar {
  position: sticky;
  bottom: 12px;
  z-index: 5;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px 10px 18px;
  border: 1px solid var(--hydra-border-strong);
  border-radius: var(--hydra-radius-lg);
  background: #fff;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.1);
  font-size: 13px;
}

.settings-bar__actions {
  display: flex;
  gap: 8px;
}

.settings-bar-enter-active,
.settings-bar-leave-active {
  transition: opacity 0.15s ease, transform 0.15s ease;
}

.settings-bar-enter-from,
.settings-bar-leave-to {
  opacity: 0;
  transform: translateY(8px);
}
</style>
