<template>
  <n-layout has-sider class="app-shell" :native-scrollbar="true">
    <n-layout-sider
      bordered
      collapse-mode="width"
      :collapsed-width="siderCollapsedWidth"
      :width="siderWidth"
      :collapsed="collapsed"
      :show-trigger="false"
      :native-scrollbar="true"
      class="app-sider"
      :class="{ 'app-sider--collapsed': collapsed }"
    >
      <div class="app-sider-inner">
        <div
          class="app-brand"
          :class="{ 'app-brand--collapsed': collapsed }"
          role="button"
          tabindex="0"
          @click="router.push({ name: 'Dashboard' })"
          @keydown.enter.prevent="router.push({ name: 'Dashboard' })"
        >
          <div class="app-brand__logo">
            <svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg" class="app-brand__svg">
              <path d="M12 2L2 7L12 12L22 7L12 2Z" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
              <path d="M2 17L12 22L22 17" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
              <path d="M2 12L12 17L22 12" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
            </svg>
          </div>
          <div v-show="!collapsed" class="app-brand__meta">
            <p class="app-brand__name">Hydra Console</p>
            <p class="app-brand__desc">API Gateway</p>
          </div>
        </div>

        <n-menu
          :collapsed="collapsed"
          :collapsed-width="siderCollapsedWidth"
          :collapsed-icon-size="20"
          :options="menuOptions"
          :value="currentRoute"
          class="app-menu custom-scrollbar"
          @update:value="handleMenuSelect"
        />

        <div class="app-sider__footer" :class="{ 'app-sider__footer--collapsed': collapsed }">
          <template v-if="!collapsed">
            <div class="app-sider__footer-row">
              <span class="app-sider__footer-badge">v{{ appVersion }}</span>
              <span class="app-sider__footer-dot" aria-hidden="true" />
              <span class="app-sider__footer-date">{{ buildDate }}</span>
            </div>
          </template>
          <span v-else class="app-sider__footer-badge app-sider__footer-badge--mini">v{{ appVersion }}</span>
        </div>
      </div>
    </n-layout-sider>
    <div v-if="isMobile && !collapsed" class="app-sider-mask" @click="collapsed = true" />

    <n-layout class="app-main-layout" :native-scrollbar="true">
      <n-layout-header bordered class="app-header" :style="{ zIndex: 1000 }">
        <div class="app-header__left">
          <n-button quaternary circle aria-label="展开或折叠菜单" @click="collapsed = !collapsed">
            <template #icon>
              <n-icon>
                <MenuOutline />
              </n-icon>
            </template>
          </n-button>
          <h1 class="app-header__title">{{ currentRouteMeta.title }}</h1>
        </div>
        <div class="app-header__right">
          <button type="button" class="search-trigger" aria-label="全局搜索" @click="showPalette = true">
            <n-icon><SearchOutline /></n-icon>
            <span class="search-trigger__text">搜索</span>
            <kbd class="search-trigger__kbd">{{ shortcutLabel }}</kbd>
          </button>
          <n-dropdown :options="userMenuOptions" @select="handleUserMenuSelect">
            <div class="user-trigger" role="button" tabindex="0" @keydown.enter.prevent="handleUserTriggerKeydown">
              <div class="user-trigger__avatar">
                <n-icon>
                  <PersonOutline />
                </n-icon>
              </div>
              <span class="user-trigger__name">管理员</span>
            </div>
          </n-dropdown>
        </div>
      </n-layout-header>

      <div class="app-content custom-scrollbar">
        <n-alert v-if="defaultPassword" type="error" :bordered="false" class="default-password-notice">
          <div class="default-password-notice__body">
            <span>仍在使用初始密码，任何人都可以登录管理后台。</span>
            <n-button size="small" type="error" secondary @click="showChangePasswordDialog = true">修改密码</n-button>
          </div>
        </n-alert>
        <router-view />
      </div>
    </n-layout>
  </n-layout>

  <ChangePasswordDialog v-model:show="showChangePasswordDialog" @changed="defaultPassword = false" />
  <CommandPalette v-model:show="showPalette" />
</template>

<script setup lang="ts">
import { computed, h, onMounted, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  type DropdownOption,
  type MenuOption,
  NAlert,
  NButton,
  NDropdown,
  NIcon,
  NLayout,
  NLayoutHeader,
  NLayoutSider,
  NMenu,
} from 'naive-ui'
import {
  CubeOutline,
  DocumentTextOutline,
  GridOutline,
  HomeOutline,
  KeyOutline,
  LockClosedOutline,
  LogOutOutline,
  MenuOutline,
  PersonOutline,
  SearchOutline,
  SettingsOutline,
} from '@vicons/ionicons5'
import CommandPalette from '@/components/CommandPalette.vue'
import ChangePasswordDialog from '@/components/ChangePasswordDialog.vue'
import { clearAuthTokens, usesDefaultPassword } from '@/services/authSession'

const router = useRouter()
const route = useRoute()

const collapsed = ref(false)
const isMobile = ref(false)
const showChangePasswordDialog = ref(false)
const defaultPassword = ref(usesDefaultPassword())
const showPalette = ref(false)
const shortcutLabel = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘K' : 'Ctrl K'

function handleGlobalShortcut(event: KeyboardEvent) {
  if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
    event.preventDefault()
    showPalette.value = !showPalette.value
  }
}

const appVersion = __APP_VERSION__
const buildDate = __BUILD_DATE__

const currentRoute = computed(() => route.name as string)
const siderCollapsedWidth = computed(() => (isMobile.value ? 0 : 64))
const siderWidth = computed(() => 220)

const currentRouteMeta = computed(() => ({
  title: (route.meta?.title as string) || 'Hydra Console',
}))

const menuOptions = computed<MenuOption[]>(() => [
  {
    label: '仪表盘',
    key: 'Dashboard',
    icon: () => h(NIcon, null, { default: () => h(HomeOutline) }),
  },
  {
    label: '渠道管理',
    key: 'ChannelList',
    icon: () => h(NIcon, null, { default: () => h(GridOutline) }),
  },
  {
    label: '模型管理',
    key: 'ModelManagement',
    icon: () => h(NIcon, null, { default: () => h(CubeOutline) }),
  },
  {
    label: '访问令牌',
    key: 'TokenManagement',
    icon: () => h(NIcon, null, { default: () => h(KeyOutline) }),
  },
  {
    label: '请求日志',
    key: 'RequestLogs',
    icon: () => h(NIcon, null, { default: () => h(DocumentTextOutline) }),
  },
  {
    label: '系统设置',
    key: 'Settings',
    icon: () => h(NIcon, null, { default: () => h(SettingsOutline) }),
  },
])

const userMenuOptions: DropdownOption[] = [
  {
    label: '修改密码',
    key: 'change-password',
    icon: () => h(NIcon, null, { default: () => h(LockClosedOutline) }),
  },
  {
    label: '退出登录',
    key: 'logout',
    icon: () => h(NIcon, null, { default: () => h(LogOutOutline) }),
  },
]

const handleMenuSelect = (key: string) => {
  router.push({ name: key })
  if (isMobile.value) {
    collapsed.value = true
  }
}

const handleUserMenuSelect = (key: string) => {
  if (key === 'logout') {
    clearAuthTokens()
    router.push({ name: 'Login' })
    return
  }

  if (key === 'change-password') {
    showChangePasswordDialog.value = true
  }
}

const updateViewport = () => {
  const mobile = window.innerWidth <= 960
  isMobile.value = mobile
  if (mobile) {
    collapsed.value = true
  }
}

const handleUserTriggerKeydown = (event: KeyboardEvent) => {
  const current = event.currentTarget as HTMLElement | null
  current?.click()
}

onMounted(() => {
  updateViewport()
  window.addEventListener('resize', updateViewport)
  window.addEventListener('keydown', handleGlobalShortcut)
})

onUnmounted(() => {
  window.removeEventListener('resize', updateViewport)
  window.removeEventListener('keydown', handleGlobalShortcut)
})
</script>

<style scoped>
.app-header__right {
  display: flex;
  align-items: center;
}

.search-trigger {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 8px 0 10px;
  margin-right: 12px;
  border: 1px solid var(--hydra-border);
  border-radius: 8px;
  background: #fff;
  color: var(--hydra-text-tertiary);
  font-size: 12px;
  cursor: pointer;
}

.search-trigger:hover {
  border-color: var(--hydra-text-tertiary);
  color: var(--hydra-text);
}

.search-trigger__text {
  min-width: 72px;
  text-align: left;
}

.search-trigger__kbd {
  padding: 1px 5px;
  border-radius: 4px;
  background: #f2f2f2;
  font-family: inherit;
  font-size: 11px;
}

@media (max-width: 720px) {
  .search-trigger__text,
  .search-trigger__kbd {
    display: none;
  }
}

.app-shell {
  height: 100vh;
  width: 100vw;
  overflow: hidden;
  background: #f5f5f5;
}

.app-sider {
  border-right: 1px solid #e5e5e5;
  background: #ffffff;
  position: relative;
  z-index: 1100;
}

.app-sider :deep(.n-layout-sider-scroll-container) {
  height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden !important;
}

.app-sider-inner {
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.app-brand {
  height: 64px;
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 0 14px;
  cursor: pointer;
  border-bottom: 1px solid #e5e5e5;
  flex-shrink: 0;
  overflow: hidden;
  white-space: nowrap;
}

.app-brand--collapsed {
  padding: 0;
  gap: 0;
  justify-content: center;
}

.app-brand__logo {
  width: 32px;
  height: 32px;
  border-radius: 8px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #111111;
  color: #fff;
  box-shadow: 0 8px 18px rgba(0, 0, 0, 0.2);
  flex-shrink: 0;
}

.app-brand__svg {
  width: 20px;
  height: 20px;
}

.app-brand__meta {
  min-width: 0;
  flex: 1;
}

.app-brand__name {
  margin: 0;
  color: #111111;
  font-weight: 720;
  font-size: 13px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.app-brand__desc {
  margin: 2px 0 0;
  color: #737373;
  font-size: 10px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.app-menu {
  flex: 1 1 auto;
  min-height: 0;
  padding: 8px 6px;
  overflow-y: auto;
  overflow-x: hidden;
}

.app-sider__footer {
  flex-shrink: 0;
  border-top: 1px solid #eaeaea;
  padding: 10px 14px;
  display: flex;
  align-items: center;
  background: #fafafa;
  white-space: nowrap;
  overflow: hidden;
}

.app-sider__footer-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}

.app-sider__footer-badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border-radius: 999px;
  background: #111111;
  color: #ffffff;
  font-size: 10px;
  font-weight: 650;
  letter-spacing: 0.3px;
  line-height: 1.4;
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, Consolas, monospace;
}

.app-sider__footer-dot {
  width: 3px;
  height: 3px;
  border-radius: 50%;
  background: #c4c4c4;
  flex-shrink: 0;
}

.app-sider__footer-date {
  color: #737373;
  font-size: 11px;
  font-weight: 500;
  letter-spacing: 0.2px;
  font-feature-settings: "tnum";
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.app-sider__footer--collapsed {
  padding: 10px 0;
  justify-content: center;
}

.app-sider__footer-badge--mini {
  padding: 2px 6px;
  font-size: 9px;
}

.app-sider--collapsed .app-menu {
  padding: 8px 0;
}

.app-menu :deep(.n-menu-item-content) {
  border-radius: 10px;
  min-height: 38px;
  box-shadow: none !important;
}

.app-menu :deep(.n-menu-item-content:not(.n-menu-item-content--collapsed)) {
  margin: 4px 0;
}

.app-menu :deep(.n-menu-item-content:hover) {
  background: #f0f0f0;
  box-shadow: none !important;
}

.app-menu :deep(.n-menu-item-content::before),
.app-menu :deep(.n-menu-item-content::after) {
  display: none !important;
}

.app-menu :deep(.n-menu-item-content__icon) {
  color: #595959;
}

.app-menu :deep(.n-menu-item-content:not(.n-menu-item-content--selected):hover .n-menu-item-content__icon) {
  color: #111111;
}

/* 折叠状态下：让整个菜单项居中，图标自然居中 */
.app-menu :deep(.n-menu-item-content--collapsed) {
  margin: 4px 8px !important;
  padding: 0 !important;
  justify-content: center !important;
}

.app-menu :deep(.n-menu-item-content--collapsed .n-menu-item-content__icon) {
  position: static !important;
  margin: 0 !important;
  transform: none !important;
  left: auto !important;
  top: auto !important;
}

.app-menu :deep(.n-menu-item-content--selected) {
  background: #f0f0f0 !important;
  box-shadow: none !important;
}

.app-menu :deep(.n-menu-item-content--selected .n-menu-item-content-header),
.app-menu :deep(.n-menu-item-content--selected .n-menu-item-content__icon) {
  color: #111111 !important;
  font-weight: 600;
}

/* 展开态：选中项左侧加一条细条指示器 */
.app-sider:not(.app-sider--collapsed) .app-menu :deep(.n-menu-item-content--selected) {
  position: relative;
}

.app-sider:not(.app-sider--collapsed) .app-menu :deep(.n-menu-item-content--selected)::before {
  content: "";
  position: absolute;
  left: 4px;
  top: 50%;
  transform: translateY(-50%);
  width: 3px;
  height: 16px;
  border-radius: 2px;
  background: #111111;
  display: block !important;
}

.app-main-layout {
  height: 100vh;
  min-width: 0;
  overflow: hidden;
  display: flex !important;
  flex-direction: column;
}

/* 顶栏固定，只有内容区滚动（吸底 / 吸顶元素以内容区为准） */
.app-main-layout > :deep(.n-layout-scroll-container) {
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.app-sider-mask {
  position: fixed;
  inset: 0;
  background: rgba(15, 23, 42, 0.3);
  z-index: 1090;
}

.app-header {
  height: 64px;
  flex-shrink: 0;
  padding: 0 16px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  background: #ffffff;
}

.app-header__left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.app-header__title {
  margin: 0;
  font-size: 15px;
  line-height: 1.2;
  color: #111111;
  font-weight: 650;
}

.user-trigger {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 10px 5px 5px;
  border-radius: 10px;
  cursor: pointer;
  transition: background 0.2s ease;
}

.user-trigger:hover {
  background: #f3f3f3;
}

.user-trigger__avatar {
  width: 28px;
  height: 28px;
  border-radius: 8px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: #111111;
  color: #fff;
}

.user-trigger__name {
  font-size: 12px;
  color: #262626;
  font-weight: 600;
}

.default-password-notice {
  margin-bottom: 12px;
}

.default-password-notice__body {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.app-content {
  flex: 1 1 auto;
  min-height: 0;
  padding: 14px;
  overflow: auto;
}

@media (max-width: 960px) {
  .app-header {
    padding: 0 10px;
  }

  .user-trigger__name {
    display: none;
  }

  .app-content {
    padding: 10px;
  }
}
</style>
