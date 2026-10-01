<template>
  <n-drawer
    :show="show"
    :width="drawerWidth"
    placement="right"
    @update:show="handleShowUpdate"
  >
    <n-drawer-content
      :native-scrollbar="false"
      closable
      :title="drawerTitle"
    >
      <div v-if="loading" class="drawer-state">
        <n-spin size="medium" />
      </div>
      <div v-else-if="loadError" class="drawer-state">
        <n-alert type="error" :bordered="false">{{ loadError }}</n-alert>
      </div>
      <template v-else-if="full">
        <section class="summary-card">
          <div class="summary-card__head">
            <n-tag :type="successType" :bordered="false">
              {{ statusText }}
            </n-tag>
            <span class="summary-card__title">{{ full.log.method }} {{ full.log.path }}</span>
          </div>
          <div class="summary-card__grid">
            <div class="kv-cell">
              <span class="kv-cell__label">时间</span>
              <span class="kv-cell__value">{{ formatTime(full.log.created_at) }}</span>
            </div>
            <div class="kv-cell">
              <span class="kv-cell__label">耗时 / 首内容</span>
              <span class="kv-cell__value">{{ formatDuration(full.log.duration_ms) }} / {{ full.log.first_content_ms == null ? '未记录' : formatDuration(full.log.first_content_ms) }}</span>
            </div>
            <div class="kv-cell">
              <span class="kv-cell__label">状态码</span>
              <span class="kv-cell__value">{{ full.log.status_code || '—' }}</span>
            </div>
            <div class="kv-cell">
              <span class="kv-cell__label">类型</span>
              <span class="kv-cell__value">{{ full.log.is_stream ? '流式' : '非流式' }}</span>
            </div>
            <div class="kv-cell">
              <span class="kv-cell__label">模型</span>
              <span class="kv-cell__value">{{ full.log.model || '—' }}</span>
            </div>
            <div class="kv-cell">
              <span class="kv-cell__label">思考程度</span>
              <span class="kv-cell__value">{{ full.log.reasoning_effort || '—' }}</span>
            </div>
            <div class="kv-cell">
              <span class="kv-cell__label">Tokens</span>
              <span class="kv-cell__value">{{ full.log.prompt_tokens.toLocaleString('en-US') }} / {{ full.log.completion_tokens.toLocaleString('en-US') }}</span>
            </div>
            <div class="kv-cell">
              <span class="kv-cell__label">令牌</span>
              <span class="kv-cell__value">{{ full.log.access_token_name || '—' }}</span>
            </div>
            <div class="kv-cell">
              <span class="kv-cell__label">客户端 IP</span>
              <span class="kv-cell__value">{{ full.log.client_ip || '—' }}</span>
            </div>
            <div class="kv-cell kv-cell--wide">
              <span class="kv-cell__label">最终渠道</span>
              <span class="kv-cell__value">
                {{ full.log.final_channel_name || '—' }}
                <span v-if="full.log.final_channel_model" class="muted"> · {{ full.log.final_channel_model }}</span>
                <span v-if="full.log.route_attempts" class="muted"> · 尝试 {{ full.log.route_attempts }} 次</span>
                <span v-if="full.log.retry_count > 0" class="muted"> · 重试 {{ full.log.retry_count }}</span>
              </span>
            </div>
            <div class="kv-cell kv-cell--wide">
              <span class="kv-cell__label">Trace</span>
              <n-text code class="kv-cell__value" style="word-break: break-all">{{ full.log.trace_id }}</n-text>
            </div>
          </div>
          <div v-if="full.log.error_message" class="summary-card__error">
            <span class="kv-cell__label">错误信息</span>
            <span class="kv-cell__value">{{ full.log.error_message }}</span>
          </div>
          <div v-if="full.log.failure_type || full.log.failure_stage" class="summary-card__tags">
            <n-tag v-if="full.log.failure_stage" size="small" :bordered="false">
              stage: {{ full.log.failure_stage }}
            </n-tag>
            <n-tag v-if="full.log.failure_type" size="small" :bordered="false">
              type: {{ full.log.failure_type }}
            </n-tag>
            <n-tag v-if="full.log.failure_scope" size="small" :bordered="false">
              scope: {{ full.log.failure_scope }}
            </n-tag>
          </div>
        </section>

        <div v-if="full.log.session_status && full.log.session_status !== 'disabled'" class="session-strip">
          <span class="session-strip__label">会话粘滞</span>
          <n-tag size="small" :bordered="false" :type="full.log.session_status === 'fallback' ? 'warning' : 'info'">
            {{ sessionLabels[full.log.session_status] || full.log.session_status }}
          </n-tag>
          <span v-if="full.log.session_source" class="muted">{{ full.log.session_source }}</span>
          <n-text v-if="full.log.session_hash" code class="muted">{{ full.log.session_hash.slice(0, 12) }}
          </n-text>
          <span v-if="full.log.session_reason" class="muted">{{ full.log.session_reason }}</span>
        </div>
        <TokenUsageDetails :usage="full.log.usage" :legacy-input="full.log.prompt_tokens" :legacy-output="full.log.completion_tokens" />
        <n-tabs type="line" animated>
          <n-tab-pane name="client" tab="客户端">
            <n-button v-if="clientLogAttempt !== null" size="small" @click="downloadClientLog">下载日志</n-button>
            <template v-if="full.detail">
              <BodySection
                title="请求"
                :method="full.log.method"
                :url="full.log.path"
                :headers-json="full.detail.request_headers_json"
                :body="full.detail.request_body"
                :body-size="full.detail.request_body_size"
                :body-available-in-file="clientLogAttempt !== null || full.attempts.some(a => a.has_log_file)"
                :show-curl="true"
                :filename-prefix="`${full.log.trace_id}_client_request`"
              />
              <BodySection
                title="响应"
                :headers-json="full.detail.response_headers_json"
                :body="full.detail.response_body"
                :body-size="full.detail.response_body_size"
                :body-available-in-file="clientLogAttempt !== null"
                :filename-prefix="`${full.log.trace_id}_client_response`"
              />
            </template>
            <n-empty v-else description="请求仍在处理中，头信息稍后可查看" />
          </n-tab-pane>

          <n-tab-pane name="upstream" :tab="`上游调用 (${full.attempts.length})`">
            <template v-if="full.attempts.length > 0">
              <div v-if="!hasAnyAttemptPayload" class="attempts-hint">
                请求和响应头始终记录；开启“记录调用日志”后可下载完整正文和流式内容。
              </div>
              <div class="attempts">
                <div
                  v-for="a in full.attempts"
                  :key="a.id"
                  class="attempt-card"
                  :class="{ 'attempt-card--success': a.success, 'attempt-card--failed': !a.success }"
                >
                  <div class="attempt-card__head">
                    <div class="attempt-card__identity"><span class="attempt-index">#{{ a.attempt_num }}</span>
                    <n-tag :type="a.success ? 'success' : 'error'" size="small" :bordered="false">
                      {{ a.upstream_status_code || (a.success ? 200 : '—') }}
                    </n-tag>
                    <span class="attempt-title">
                      {{ a.channel_name }}
                      <span v-if="a.model" class="muted"> · {{ a.model }}</span>
                      <span v-if="a.channel_model" class="muted"> → {{ a.channel_model }}</span>
                    </span></div>
                    <div class="attempt-card__meta"><span class="muted">密钥 {{ keyDisplay(a) }} ({{ a.key_masked }})</span><span class="muted">{{ formatDuration(a.duration_ms) }}</span><span v-if="a.failure_stage" class="muted">{{ a.failure_stage }}</span><span v-if="a === lastAttempt && a.success" class="final-marker">最终</span></div>
                    <n-button
                      size="tiny"
                      :disabled="!a.has_log_file"
                      :title="a.has_log_file ? '下载本次调用日志' : '本次调用没有可下载的调试日志'"
                      @click.stop="downloadAttempt(a)"
                    >下载日志</n-button>
                  </div>
                  <div v-if="a.error_message" class="attempt-card__error">
                    {{ a.error_message }}
                  </div>
                  <TokenUsageDetails :usage="a.usage" />
                  <BodySection
                    v-if="hasAttemptPayload(a)"
                    title="请求"
                    :method="full.log.method"
                    :url="a.upstream_url"
                    :headers-json="a.upstream_request_headers_json"
                    :body="a.upstream_request_body"
                    :body-size="a.upstream_request_body_size"
                    :body-available-in-file="a.has_log_file"
                    :show-curl="true"
                    :filename-prefix="`${full.log.trace_id}_upstream_${a.attempt_num}_request`"
                    :default-closed="true"
                  />
                  <BodySection
                    v-if="hasAttemptPayload(a)"
                    title="响应"
                    :headers-json="a.upstream_response_headers_json"
                    :body="a.upstream_response_body"
                    :body-size="a.upstream_response_body_size"
                    :body-available-in-file="a.has_log_file"
                    :filename-prefix="`${full.log.trace_id}_upstream_${a.attempt_num}_response`"
                    :default-closed="true"
                  />
                </div>
              </div>
            </template>
            <n-empty v-else description="无上游调用记录" />
          </n-tab-pane>
        </n-tabs>
      </template>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import { computed, ref, watch, onUnmounted } from 'vue'
import {
  NAlert,
  NButton,
  NDrawer,
  NDrawerContent,
  NEmpty,
  NSpin,
  NTabs,
  NTabPane,
  NTag,
  NText,
  useMessage,
} from 'naive-ui'
import { requestLogService, type RequestLogAttempt, type RequestLogFull } from '@/services/requestLogService'
import BodySection from '@/components/BodySection.vue'
import TokenUsageDetails from '@/components/TokenUsageDetails.vue'

const props = defineProps<{
  show: boolean
  traceId: string
}>()

const emit = defineEmits<{
  (e: 'update:show', value: boolean): void
}>()

const message = useMessage()

const loading = ref(false)
const loadError = ref('')
const full = ref<RequestLogFull | null>(null)

const drawerWidth = computed(() => Math.min(960, window.innerWidth * 0.95))
const drawerTitle = computed(() => {
  if (!full.value) return '请求详情'
  return `请求详情 · ${full.value.log.trace_id.slice(0, 12)}…`
})

const lastAttempt = computed(() => {
  if (!full.value || full.value.attempts.length === 0) return null
  return full.value.attempts[full.value.attempts.length - 1]
})

const clientLogAttempt = computed<number | null>(() => {
  if (!full.value) return null
  if (full.value.has_client_log_file) return 0
  const finalAttempt = full.value.attempts[full.value.attempts.length - 1]
  return finalAttempt?.has_log_file ? finalAttempt.attempt_num : null
})

const hasAnyAttemptPayload = computed(() => {
  return full.value?.attempts.some((attempt) => hasAttemptPayload(attempt)) ?? false
})

const successType = computed<'success' | 'warning' | 'error'>(() => {
  if (!full.value) return 'warning'
  if (full.value.log.processing_status === 'pending') return 'warning'
  if (full.value.log.processing_status === 'interrupted') return 'warning'
  if (full.value.log.success) return 'success'
  if (full.value.log.status_code === 499) return 'warning'
  return 'error'
})

const statusText = computed(() => {
  if (!full.value) return '—'
  if (full.value.log.processing_status === 'pending') return '处理中'
  if (full.value.log.processing_status === 'interrupted') return '已中断'
  if (full.value.log.success) return '成功'
  if (full.value.log.status_code === 499) return '客户端取消'
  return '失败'
})

function handleShowUpdate(value: boolean) {
  emit('update:show', value)
}

function keyDisplay(a: RequestLogAttempt): string {
  if (a.key_name) return a.key_name
  if (a.key_id) return `#${a.key_id}`
  return '—'
}

function hasAttemptPayload(a: RequestLogAttempt): boolean {
  return Boolean(
    a.upstream_request_headers_json ||
    a.upstream_request_body ||
    a.upstream_response_headers_json ||
    a.upstream_response_body,
  )
}

async function downloadAttempt(a: RequestLogAttempt) {
  if (!full.value) return
  try {
    await requestLogService.downloadAttempt(full.value.log.trace_id, a.attempt_num)
  } catch {
    message.error('下载调用日志失败，文件可能已过期')
  }
}

async function downloadClientLog() {
  if (!full.value || clientLogAttempt.value === null) return
  try {
    await requestLogService.downloadAttempt(full.value.log.trace_id, clientLogAttempt.value)
  } catch {
    message.error('下载请求日志失败，文件可能已过期')
  }
}

function formatTime(s: string): string {
  if (!s) return '-'
  const d = new Date(s)
  if (isNaN(d.getTime())) return s
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${ms} ms`
  return `${(ms / 1000).toFixed(2)} s`
}

const sessionLabels: Record<string,string> = { hit: '命中原路由', new: '新建会话绑定', token_new: '新建访问令牌绑定', fallback: '切换路由', missing: '未识别会话', capacity: '缓存容量已满' }
let loadSequence = 0
let refreshTimer: ReturnType<typeof setTimeout> | undefined
function stopRefresh() { if (refreshTimer) clearTimeout(refreshTimer); refreshTimer = undefined }
async function loadDetail(traceID: string, silent = false) {
  if (!traceID) return
  const sequence = ++loadSequence
  if (!silent) { loading.value = true; full.value = null; loadError.value = '' }
  try {
    const result = await requestLogService.get(traceID)
    if (sequence !== loadSequence || !props.show || props.traceId !== traceID) return
    full.value = result
    loadError.value = ''
  } catch (err) {
    if (sequence !== loadSequence) return
    if (!silent) { loadError.value = err instanceof Error ? err.message : '加载请求详情失败'; message.error(loadError.value) }
  } finally {
    if (sequence === loadSequence) {
      loading.value = false
      stopRefresh()
      if (props.show && full.value?.log.processing_status === 'pending') {
        refreshTimer = setTimeout(() => { if (!document.hidden) void loadDetail(traceID, true); else scheduleRefresh(traceID) }, 2500)
      }
    }
  }
}
function scheduleRefresh(traceID: string) {
  stopRefresh()
  if (props.show) refreshTimer = setTimeout(() => { if (!document.hidden) void loadDetail(traceID,true); else scheduleRefresh(traceID) },2500)
}
watch(() => [props.show,props.traceId], ([show,id]) => {
  stopRefresh(); ++loadSequence
  if (show && id) void loadDetail(id as string)
}, { immediate:true })
onUnmounted(() => { stopRefresh(); ++loadSequence })

</script>

<style scoped>
.drawer-state {
  display: flex;
  justify-content: center;
  padding: 40px 0;
}

.summary-card {
  padding: 18px 20px;
  margin-bottom: 18px;
  background: linear-gradient(135deg, rgba(245, 245, 245, .9), rgba(255, 255, 255, .98));
  border: 1px solid var(--n-border-color, rgba(0, 0, 0, 0.06));
  border-radius: 14px;
  box-shadow: 0 8px 24px rgba(0, 0, 0, .04);
}

.summary-card__head {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 14px;
  padding-bottom: 12px;
  border-bottom: 1px dashed var(--n-border-color, rgba(0, 0, 0, 0.08));
}

.summary-card__title {
  font-size: 15px;
  font-weight: 650;
  font-family: ui-monospace, monospace;
}

.summary-card__grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 20px;
  font-size: 13px;
}

.kv-cell {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  min-width: 0;
}

.kv-cell--wide {
  grid-column: span 2;
}

.kv-cell__label {
  width: 72px;
  color: var(--n-text-color-3, #888);
  font-size: 12px;
  flex-shrink: 0;
}

.kv-cell__value {
  flex: 1;
  min-width: 0;
  word-break: break-all;
}

.summary-card__error {
  margin-top: 12px;
  padding: 8px 10px;
  background: rgba(208, 48, 80, 0.08);
  border-radius: 4px;
  font-size: 13px;
  color: var(--n-color-error, #d03050);
  display: flex;
  gap: 10px;
}

.summary-card__tags {
  margin-top: 12px;
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.summary-card__error .kv-cell__value {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.muted {
  color: var(--n-text-color-3, #888);
}

.attempts {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.attempts-hint {
  margin-bottom: 12px;
  color: var(--n-text-color-3, #888);
  font-size: 12px;
}

.attempt-card {
  padding: 14px 16px;
  border: 1px solid var(--n-border-color, rgba(0, 0, 0, 0.08));
  border-radius: 12px;
  background: var(--n-color, #fff);
}

.attempt-card--success {
  border-left: 3px solid var(--n-color-success, #18a058);
}

.attempt-card--failed {
  border-left: 3px solid var(--n-color-error, #d03050);
}

.attempt-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 8px;
}
.attempt-card__identity,.attempt-card__meta { display:flex; align-items:center; gap:8px; min-width:0; flex-wrap:wrap; }
.attempt-card__meta { justify-content:flex-end; font-size:12px; }
.session-strip { display:flex; align-items:center; flex-wrap:wrap; gap:8px; margin:-4px 0 16px; padding:9px 12px; border:1px solid var(--n-border-color, rgba(0,0,0,.08)); border-radius:9px; background:rgba(245,248,255,.72); font-size:12px; }
.session-strip__label { color:var(--n-text-color-2,#555); font-weight:600; }

.attempt-index {
  font-weight: 600;
  font-family: ui-monospace, monospace;
}

.attempt-title {
  font-weight: 500;
}

.attempt-card__error {
  margin: 6px 0 10px;
  padding: 6px 10px;
  background: rgba(208, 48, 80, 0.08);
  border-radius: 4px;
  color: var(--n-color-error, #d03050);
  font-size: 12px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.final-marker {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  margin-left: 4px;
  background: var(--n-color-success, #18a058);
  color: #fff;
  border-radius: 3px;
  font-size: 11px;
}
@media (max-width: 680px) {
  .summary-card__grid { grid-template-columns: 1fr; }
  .kv-cell--wide { grid-column: auto; }
  .attempt-card__head { align-items:flex-start; flex-direction:column; }
  .attempt-card__meta { justify-content:flex-start; }
}
</style>
