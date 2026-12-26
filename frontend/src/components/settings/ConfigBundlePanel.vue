<template>
  <section class="panel-card">
    <header class="panel-card__header table-toolbar">
      <h3 class="panel-card__title">配置迁移</h3>
      <div class="table-toolbar__actions">
        <label class="inline-switch">
          <n-switch v-model:value="includeSecrets" size="small" aria-label="导出时包含密钥" />
          <span>包含密钥与令牌</span>
        </label>
        <n-button size="small" secondary :loading="exporting" @click="handleExport">导出配置包</n-button>
        <n-button size="small" secondary :loading="importing" @click="pickFile">导入配置包</n-button>
        <n-button size="small" quaternary @click="exportSettings">导出系统设置（脱敏）</n-button>
        <input ref="fileInput" type="file" accept="application/json,.json" class="bundle-file" @change="handleFile" />
      </div>
    </header>
    <div class="panel-card__body">
      <p class="form-hint">
        在实例之间迁移渠道、统一模型与访问令牌。导入时跳过同名条目，不覆盖现有数据；中途失败则全部不写入。
      </p>
      <p v-if="includeSecrets" class="form-hint bundle-warning">包含密钥的配置包等同于全部上游凭据，请妥善保管。</p>
      <dl v-if="report" class="bundle-report">
        <div><dt>新增渠道</dt><dd>{{ report.channels_created }}</dd></div>
        <div><dt>新增密钥</dt><dd>{{ report.keys_created }}</dd></div>
        <div><dt>新增模型</dt><dd>{{ report.models_created }}</dd></div>
        <div><dt>新增令牌</dt><dd>{{ report.tokens_created }}</dd></div>
        <div v-if="report.channels_skipped.length" class="bundle-report__wide"><dt>跳过的渠道（已存在）</dt><dd>{{ report.channels_skipped.join('、') }}</dd></div>
        <div v-if="report.models_skipped" class="bundle-report__wide"><dt>跳过的模型（已存在）</dt><dd>{{ report.models_skipped }} 个</dd></div>
        <div v-if="report.tokens_skipped.length" class="bundle-report__wide"><dt>跳过的令牌（已存在）</dt><dd>{{ report.tokens_skipped.join('、') }}</dd></div>
      </dl>
    </div>
  </section>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { NButton, NSwitch, useDialog, useMessage } from 'naive-ui'
import { apiClient } from '@/services/api'
import { downloadFile, fileStamp } from '@/services/download'
import { getErrorMessage } from '@/utils/error'

interface ImportReport {
  channels_created: number
  channels_skipped: string[]
  models_created: number
  models_skipped: number
  tokens_created: number
  tokens_skipped: string[]
  keys_created: number
}

const message = useMessage()
const dialog = useDialog()
const includeSecrets = ref(false)
const exporting = ref(false)
const importing = ref(false)
const report = ref<ImportReport | null>(null)
const fileInput = ref<HTMLInputElement | null>(null)

async function handleExport() {
  exporting.value = true
  try {
    const secrets = includeSecrets.value
    await downloadFile('/admin/api/system/config-bundle', `hydra-config-${fileStamp()}${secrets ? '-secrets' : ''}.json`, secrets ? { secrets: 'true' } : undefined)
  } catch (err) {
    message.error(getErrorMessage(err, '导出配置包失败'))
  } finally {
    exporting.value = false
  }
}

async function exportSettings() {
  try {
    await downloadFile('/admin/api/system/config-export', 'hydra-settings.json')
  } catch (err) {
    message.error(getErrorMessage(err, '导出系统设置失败'))
  }
}

function pickFile() {
  fileInput.value?.click()
}

async function handleFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  let bundle: unknown
  try {
    bundle = JSON.parse(await file.text())
  } catch {
    message.error('文件不是有效的 JSON')
    return
  }
  dialog.warning({
    title: '导入配置包',
    content: `将从「${file.name}」导入配置，同名条目会跳过。导入的渠道保持导出时的启用状态。`,
    positiveText: '导入',
    negativeText: '取消',
    onPositiveClick: async () => {
      importing.value = true
      try {
        const response = await apiClient.post<{ data: ImportReport }>('/admin/api/system/config-bundle', bundle)
        report.value = response.data.data
        message.success('配置包已导入')
      } catch (err) {
        message.error(getErrorMessage(err, '导入配置包失败'))
      } finally {
        importing.value = false
      }
    },
  })
}
</script>

<style scoped>
.bundle-file {
  display: none;
}

.bundle-warning {
  color: #b42318;
}

.bundle-report {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px 16px;
  margin: 12px 0 0;
  font-size: 13px;
}

.bundle-report dt {
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}

.bundle-report dd {
  margin: 2px 0 0;
  overflow-wrap: anywhere;
}

.bundle-report__wide {
  grid-column: 1 / -1;
}
</style>
