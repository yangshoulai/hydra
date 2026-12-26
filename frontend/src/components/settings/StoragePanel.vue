<template>
  <section class="panel-card">
    <header class="panel-card__header table-toolbar">
      <h3 class="panel-card__title">运行与存储</h3>
      <div class="table-toolbar__actions">
        <n-button size="small" secondary :loading="loading" @click="load">刷新</n-button>
        <n-button size="small" secondary :loading="creating" @click="createBackup">创建数据库备份</n-button>
      </div>
    </header>
    <div class="panel-card__body">
      <n-alert v-if="error" type="error" :bordered="false">{{ error }}</n-alert>
      <dl v-if="status" class="storage-grid">
        <div v-for="item in stats" :key="item.label" :class="{ 'storage-grid__alert': item.alert }">
          <dt>{{ item.label }}</dt>
          <dd>{{ item.value }}</dd>
        </div>
      </dl>
      <p v-if="status" class="form-hint">
        请求日志保留 {{ status.log_retention_days }} 天，{{ cleanupText }}。用量明细独立保存，不随请求日志删除。
      </p>
      <h4 class="storage-subtitle">数据库备份</h4>
      <n-data-table
        size="small"
        :data="backups"
        :columns="columns"
        :row-key="(row: Backup) => row.name"
        :pagination="backups.length > 5 ? { pageSize: 5 } : false"
        :scroll-x="640"
      >
        <template #empty><table-empty :text="loading ? '加载中...' : '还没有备份，点击右上角创建'" /></template>
      </n-data-table>
      <p class="form-hint">备份包含渠道密钥和访问令牌，请妥善保管。恢复时先停止服务，再用备份文件替换数据目录中的 hydra.db，并删除同名的 -wal 与 -shm 文件。</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import TableEmpty from '@/components/TableEmpty.vue'
import { computed, onMounted, ref } from 'vue'
import { NAlert, NButton, NDataTable, useDialog, useMessage, type DataTableColumns } from 'naive-ui'
import { DownloadOutline } from '@vicons/ionicons5'
import { apiClient } from '@/services/api'
import { downloadFile } from '@/services/download'
import { getErrorMessage, toastApiError } from '@/utils/error'
import { formatBytes, formatDateTime } from '@/utils/format'
import { renderActionIcon } from '@/utils/tableActions'

interface Backup {
  name: string
  size: number
  created_at: string
}

interface StorageStatus {
  database_bytes: number
  wal_bytes: number
  request_log_bytes: number
  system_log_bytes: number
  backup_bytes: number
  oldest_request_at: string | null
  recorder_errors: Record<string, number> | null
  recorder_queues?: Record<string, { length: number; capacity: number; dropped: number }>
  log_retention_days: number
  jobs: Record<string, { finished_at: string; success: boolean; error: string }> | null
}

const message = useMessage()
const dialog = useDialog()
const status = ref<StorageStatus | null>(null)
const backups = ref<Backup[]>([])
const error = ref('')
const loading = ref(false)
const creating = ref(false)

const queueLabels: Record<string, string> = { request_log: '日志写入队列', usage: '用量写入队列' }

const stats = computed<Array<{ label: string; value: string; alert?: boolean }>>(() => {
  const data = status.value
  if (!data) return []
  const errors = (data.recorder_errors?.request_log || 0) + (data.recorder_errors?.usage || 0)
  return [
    { label: '数据库', value: formatBytes(data.database_bytes + data.wal_bytes) },
    { label: '调用日志文件', value: formatBytes(data.request_log_bytes) },
    { label: '运行日志', value: formatBytes(Math.max(0, data.system_log_bytes - data.request_log_bytes)) },
    { label: '备份', value: formatBytes(data.backup_bytes) },
    { label: '最早的请求日志', value: formatDateTime(data.oldest_request_at) || '暂无' },
    ...Object.entries(data.recorder_queues || {}).map(([key, queue]) => ({
      label: queueLabels[key] || key,
      value: `${queue.length} / ${queue.capacity}${queue.dropped ? `，已丢弃 ${queue.dropped}` : ''}`,
      alert: queue.dropped > 0 || queue.length >= queue.capacity * 0.8,
    })),
    { label: '写入失败', value: `${errors} 次`, alert: errors > 0 },
  ]
})

const cleanupText = computed(() => {
  const job = status.value?.jobs?.['request-log-cleanup']
  if (!job) return '本次启动后尚未执行清理'
  return `最近一次清理：${formatDateTime(job.finished_at)}${job.success ? '' : `，失败：${job.error}`}`
})

const columns: DataTableColumns<Backup> = [
  { title: '文件', key: 'name', minWidth: 290, ellipsis: { tooltip: true } },
  { title: '创建时间', key: 'created_at', width: 170, render: (row) => formatDateTime(row.created_at) },
  { title: '大小', key: 'size', width: 110, align: 'right', render: (row) => formatBytes(row.size) },
  {
    title: '操作',
    key: 'actions',
    width: 70,
    fixed: 'right',
    align: 'center',
    render: (row) => renderActionIcon({ tooltip: '下载', ariaLabel: `下载备份 ${row.name}`, icon: DownloadOutline, onClick: () => void downloadBackup(row) }),
  },
]

async function load() {
  loading.value = true
  try {
    const [statusRes, backupRes] = await Promise.all([apiClient.get('/admin/api/system/status'), apiClient.get('/admin/api/system/backups')])
    status.value = statusRes.data.data
    backups.value = backupRes.data.data || []
    error.value = ''
  } catch (err) {
    error.value = getErrorMessage(err, '获取运行状态失败')
  } finally {
    loading.value = false
  }
}

async function downloadBackup(row: Backup) {
  try {
    await downloadFile(`/admin/api/system/backups/${encodeURIComponent(row.name)}`, row.name)
  } catch (err) {
    toastApiError(err, '下载备份失败')
  }
}

function createBackup() {
  dialog.warning({
    title: '创建数据库备份',
    content: '备份包含全部渠道密钥和访问令牌，请妥善保管。',
    positiveText: '创建',
    negativeText: '取消',
    onPositiveClick: async () => {
      creating.value = true
      try {
        await apiClient.post('/admin/api/system/backups')
        message.success('备份已创建')
        await load()
      } catch (err) {
        toastApiError(err, '创建备份失败')
      } finally {
        creating.value = false
      }
    },
  })
}

onMounted(load)
</script>

<style scoped>
.storage-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin: 0;
}

.storage-grid > div {
  padding: 10px 12px;
  border-radius: var(--hydra-radius-md);
  background: var(--hydra-bg-soft);
}

.storage-grid dt {
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}

.storage-grid dd {
  margin: 4px 0 0;
  font-size: 13px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.storage-grid__alert dd {
  color: #b42318;
}

.storage-subtitle {
  margin: 18px 0 8px;
  font-size: 13px;
  font-weight: 650;
}

@media (max-width: 820px) {
  .storage-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
