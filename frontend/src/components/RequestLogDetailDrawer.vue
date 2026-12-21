<template>
  <n-drawer :show="show" :width="drawerWidth" placement="right" @update:show="handleShowUpdate">
    <n-drawer-content :native-scrollbar="false" closable body-content-class="log-drawer__body">
      <template #header>
        <div class="log-drawer__header">
          <span>请求详情</span>
          <button v-if="full" type="button" class="trace-chip" title="复制 Trace ID" @click="copyTrace">
            <span>{{ full.log.trace_id.slice(0, 8) }}</span>
            <n-icon><CopyOutline /></n-icon>
          </button>
        </div>
      </template>

      <div v-if="loading" class="drawer-state"><n-spin size="medium" /></div>
      <div v-else-if="loadError" class="drawer-state">
        <n-alert type="error" :bordered="false">{{ loadError }}</n-alert>
      </div>

      <div v-else-if="full" class="log-detail">
        <!-- 概览 -->
        <section class="overview">
          <div class="overview__top">
            <span class="status-pill" :class="`status-pill--${successType}`">{{ statusText }}</span>
            <span class="overview__endpoint">
              <span class="overview__method">{{ full.log.method }}</span>{{ full.log.path }}
            </span>
            <span class="overview__time">{{ formatTime(full.log.created_at) }}</span>
          </div>
          <div class="overview__stats">
            <div v-for="stat in overviewStats" :key="stat.label" class="stat">
              <span class="stat__label">{{ stat.label }}</span>
              <span class="stat__value">{{ stat.value }}</span>
              <span v-if="stat.sub" class="stat__sub">{{ stat.sub }}</span>
            </div>
          </div>
        </section>

        <!-- 失败原因 -->
        <section v-if="!full.log.success && full.log.processing_status !== 'pending' && (full.log.error_message || full.log.failure_stage)" class="failure">
          <div class="failure__head">
            <span class="failure__title">失败原因</span>
            <span v-if="full.log.failure_stage" class="failure__tag">阶段 {{ full.log.failure_stage }}</span>
            <span v-if="full.log.failure_type" class="failure__tag">类型 {{ full.log.failure_type }}</span>
            <span v-if="full.log.failure_scope" class="failure__tag">范围 {{ full.log.failure_scope }}</span>
          </div>
          <pre v-if="full.log.error_message" class="failure__message">{{ full.log.error_message }}</pre>
        </section>

        <RequestReplayPanel
          v-if="full.has_request_body"
          :trace-id="full.log.trace_id"
          :model="full.log.model"
          :endpoint-type="full.log.endpoint_type"
          :default-config-id="full.log.final_model_config_id || undefined"
        />

        <!-- 请求信息 -->
        <section class="block">
          <h4 class="block__title">请求信息</h4>
          <dl class="info-grid">
            <div v-for="item in infoItems" :key="item.label" class="info-grid__item" :class="{ 'info-grid__item--wide': item.wide }">
              <dt>{{ item.label }}</dt>
              <dd :class="{ mono: item.mono }">{{ item.value }}</dd>
            </div>
          </dl>
        </section>

        <!-- Token 用量 -->
        <section class="block">
          <TokenUsageDetails
            :usage="full.log.usage"
            :legacy-input="full.log.prompt_tokens"
            :legacy-output="full.log.completion_tokens"
            :cost="full.log.cost_usd ?? null"
          />
        </section>

        <!-- 报文 -->
        <section class="block block--flush">
          <n-tabs type="segment" size="small" animated class="log-tabs">
            <n-tab-pane name="client" tab="客户端报文">
              <div class="tab-body">
                <div v-if="clientLogAttempt !== null" class="tab-toolbar">
                  <n-button size="small" @click="downloadClientLog">
                    <template #icon><n-icon><DownloadOutline /></n-icon></template>
                    下载完整日志
                  </n-button>
                </div>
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
              </div>
            </n-tab-pane>

            <n-tab-pane name="upstream" :tab="`上游调用 · ${full.attempts.length}`">
              <div class="tab-body">
                <p v-if="full.attempts.length > 0 && !hasAnyAttemptPayload" class="tab-hint">
                  请求和响应头始终记录；开启「记录调用日志」后可下载完整正文和流式内容。
                </p>
                <ol v-if="full.attempts.length > 0" class="timeline">
                  <li
                    v-for="a in full.attempts"
                    :key="a.id"
                    class="timeline__item"
                    :class="{ 'timeline__item--failed': !a.success, 'timeline__item--final': a === lastAttempt && a.success }"
                  >
                    <span class="timeline__dot">{{ a.attempt_num }}</span>
                    <div class="attempt">
                      <div class="attempt__head">
                        <div class="attempt__title">
                          <span class="attempt__channel">{{ a.channel_name }}</span>
                          <span v-if="a.model || a.channel_model" class="attempt__route">
                            {{ a.model }}<template v-if="a.channel_model && a.channel_model !== a.model"> → {{ a.channel_model }}</template>
                          </span>
                        </div>
                        <div class="attempt__badges">
                          <span v-if="a === lastAttempt && a.success" class="final-badge">最终响应</span>
                          <span class="status-pill status-pill--small" :class="`status-pill--${a.success ? 'success' : 'error'}`">
                            {{ attemptStatus(a) }}
                          </span>
                          <span class="attempt__duration">{{ formatDuration(a.duration_ms) }}</span>
                          <n-button
                            size="tiny"
                            quaternary
                            :disabled="!a.has_log_file"
                            :title="a.has_log_file ? '下载本次调用日志' : '本次调用没有可下载的调试日志'"
                            @click.stop="downloadAttempt(a)"
                          >
                            <template #icon><n-icon><DownloadOutline /></n-icon></template>
                          </n-button>
                        </div>
                      </div>

                      <div class="attempt__meta">
                        <span v-if="keyDisplay(a)">密钥 {{ keyDisplay(a) }}<template v-if="a.key_masked"> · {{ a.key_masked }}</template></span>
                        <span v-if="attemptTokens(a)">Token {{ attemptTokens(a) }}</span>
                        <span v-if="a.cost_usd != null">费用 {{ formatUSD(a.cost_usd) }}</span>
                        <span v-if="a.failure_stage">阶段 {{ a.failure_stage }}</span>
                      </div>

                      <pre v-if="a.error_message" class="attempt__error">{{ a.error_message }}</pre>

                      <div v-if="hasAttemptPayload(a)" class="attempt__payloads">
                        <BodySection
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
                  </li>
                </ol>
                <n-empty v-else description="没有上游调用记录" />
              </div>
            </n-tab-pane>
          </n-tabs>
        </section>
      </div>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import { computed, ref, watch, onUnmounted } from 'vue'
import { NAlert, NButton, NDrawer, NDrawerContent, NEmpty, NIcon, NSpin, NTabPane, NTabs, useMessage } from 'naive-ui'
import { CopyOutline, DownloadOutline } from '@vicons/ionicons5'
import { requestLogService, type RequestLogAttempt, type RequestLogFull } from '@/services/requestLogService'
import BodySection from '@/components/BodySection.vue'
import TokenUsageDetails from '@/components/TokenUsageDetails.vue'
import RequestReplayPanel from '@/components/RequestReplayPanel.vue'
import { formatUSD } from '@/utils/number'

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
  if (!full.value) return ''
  if (full.value.log.processing_status === 'pending') return '处理中'
  if (full.value.log.processing_status === 'interrupted') return '已中断'
  if (full.value.log.success) return '成功'
  if (full.value.log.status_code === 499) return '客户端取消'
  return '失败'
})

const sessionLabels: Record<string, string> = { hit: '命中原路由', new: '新建会话绑定', token_new: '新建访问令牌绑定', fallback: '切换路由', missing: '未识别会话', capacity: '缓存容量已满' }

interface OverviewStat { label: string; value: string; sub?: string }

// 概览指标：没有值的指标不展示
const overviewStats = computed<OverviewStat[]>(() => {
  if (!full.value) return []
  const log = full.value.log
  const stats: OverviewStat[] = []
  if (log.status_code) stats.push({ label: '状态码', value: String(log.status_code) })
  stats.push({
    label: '耗时',
    value: formatDuration(log.duration_ms),
    sub: log.first_content_ms != null ? `首内容 ${formatDuration(log.first_content_ms)}` : undefined,
  })
  const input = log.usage ? log.usage.input_tokens : log.prompt_tokens
  const output = log.usage ? log.usage.output_tokens : log.completion_tokens
  if (input != null || output != null) {
    stats.push({ label: 'Token 输入 / 输出', value: `${formatCount(input)} / ${formatCount(output)}` })
  }
  if (log.cost_usd != null) stats.push({ label: '估算费用', value: formatUSD(log.cost_usd) })
  if (log.route_attempts) {
    stats.push({ label: '上游调用', value: `${log.route_attempts} 次`, sub: log.retry_count > 0 ? `重试 ${log.retry_count} 次` : undefined })
  }
  return stats
})

interface InfoItem { label: string; value: string; mono?: boolean; wide?: boolean }

// 请求信息：空值字段直接省略
const infoItems = computed<InfoItem[]>(() => {
  if (!full.value) return []
  const log = full.value.log
  const channelName = present(log.final_channel_name)
  const channelModel = present(log.final_channel_model)
  const items: Array<InfoItem | null> = [
    present(log.model) ? { label: '模型', value: log.model, mono: true } : null,
    channelName ? { label: '最终渠道', value: channelModel ? `${channelName} · ${channelModel}` : channelName } : null,
    { label: '调用方式', value: log.is_stream ? '流式' : '非流式' },
    log.reasoning_effort ? { label: '思考程度', value: log.reasoning_effort } : null,
    log.access_token_name ? { label: '访问令牌', value: log.access_token_name } : null,
    log.client_ip ? { label: '客户端 IP', value: log.client_ip, mono: true } : null,
    log.session_status && log.session_status !== 'disabled'
      ? {
          label: '会话粘滞',
          value: [sessionLabels[log.session_status] || log.session_status, log.session_source, log.session_reason].filter(Boolean).join(' · '),
        }
      : null,
    { label: 'Trace ID', value: log.trace_id, mono: true, wide: true },
  ]
  return items.filter((item): item is InfoItem => item !== null)
})

// 历史日志用 "-" 作为空值占位，展示时视同为空
function present(value: string | null | undefined): string {
  return value && value !== '-' ? value : ''
}

function formatCount(value: number | null | undefined): string {
  return value == null ? '?' : value.toLocaleString('en-US')
}

function attemptTokens(a: RequestLogAttempt): string {
  const input = a.usage?.input_tokens
  const output = a.usage?.output_tokens
  if (input == null && output == null) return ''
  return `${formatCount(input)} / ${formatCount(output)}`
}

function attemptStatus(a: RequestLogAttempt): string {
  if (a.upstream_status_code) return String(a.upstream_status_code)
  return a.success ? '成功' : '失败'
}

function copyTrace() {
  if (!full.value) return
  navigator.clipboard.writeText(full.value.log.trace_id).then(
    () => message.success('已复制 Trace ID'),
    () => message.error('复制失败'),
  )
}

function handleShowUpdate(value: boolean) {
  emit('update:show', value)
}

function keyDisplay(a: RequestLogAttempt): string {
  if (a.key_name) return a.key_name
  if (a.key_id) return `#${a.key_id}`
  return ''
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
  if (!s) return ''
  const d = new Date(s)
  if (isNaN(d.getTime())) return s
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

function formatDuration(ms: number): string {
  if (ms < 1000) return `${ms} ms`
  return `${(ms / 1000).toFixed(2)} s`
}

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

.log-drawer__header {
  display: flex;
  align-items: center;
  gap: 10px;
}

.trace-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 2px 8px;
  border: 1px solid var(--hydra-border);
  border-radius: 999px;
  background: var(--hydra-bg-soft);
  color: var(--hydra-text-tertiary);
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}

.trace-chip:hover {
  color: var(--hydra-text);
  border-color: var(--hydra-border-strong);
}

.log-detail {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

/* 概览 */
.overview {
  padding: 16px;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-lg);
  background: #fff;
}

.overview__top {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.overview__endpoint {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 14px;
  font-weight: 600;
}

.overview__method {
  margin-right: 8px;
  padding: 2px 6px;
  border-radius: 5px;
  background: var(--hydra-text);
  color: #fff;
  font-size: 11px;
}

.overview__time {
  margin-left: auto;
  flex: 0 0 auto;
  font-size: 12px;
  color: var(--hydra-text-tertiary);
  font-variant-numeric: tabular-nums;
}

.overview__stats {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(130px, 1fr));
  gap: 8px;
  margin-top: 14px;
}

.stat {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px 12px;
  border-radius: var(--hydra-radius-md);
  background: var(--hydra-bg-soft);
}

.stat__label {
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}

.stat__value {
  font-size: 18px;
  font-weight: 700;
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
}

.stat__sub {
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}

/* 状态胶囊：成功黑白，失败使用主题中唯一保留的红色 */
.status-pill {
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  height: 24px;
  padding: 0 10px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 650;
}

.status-pill--small {
  height: 20px;
  padding: 0 8px;
  font-size: 11px;
}

.status-pill--success {
  background: var(--hydra-text);
  color: #fff;
}

.status-pill--warning {
  background: #ececec;
  color: var(--hydra-text);
}

.status-pill--error {
  background: #fdecea;
  color: #b42318;
}

/* 失败原因 */
.failure {
  padding: 12px 14px;
  border: 1px solid #f3d2ce;
  border-left: 3px solid #c4372c;
  border-radius: var(--hydra-radius-md);
  background: #fffafa;
}

.failure__head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}

.failure__title {
  margin-right: 4px;
  font-size: 13px;
  font-weight: 650;
  color: #b42318;
}

.failure__tag {
  padding: 1px 8px;
  border-radius: 999px;
  background: #fff;
  border: 1px solid #f3d2ce;
  font-size: 11px;
  color: #7a271a;
}

.failure__message {
  margin: 10px 0 0;
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px;
  line-height: 1.6;
  color: #7a271a;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

/* 通用区块 */
.block {
  padding: 14px 16px;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-lg);
  background: #fff;
}

.block--flush {
  padding: 12px;
}

.block__title {
  margin: 0 0 12px;
  font-size: 13px;
  font-weight: 650;
}

.info-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px 24px;
  margin: 0;
}

.info-grid__item {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.info-grid__item--wide {
  grid-column: 1 / -1;
}

.info-grid dt {
  font-size: 11px;
  color: var(--hydra-text-tertiary);
}

.info-grid dd {
  margin: 0;
  font-size: 13px;
  overflow-wrap: anywhere;
}

.mono {
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px !important;
}

/* 报文页签 */
.log-tabs :deep(.n-tabs-rail) {
  max-width: 320px;
}

.tab-body {
  padding-top: 12px;
}

.tab-toolbar {
  display: flex;
  justify-content: flex-end;
  margin-bottom: 10px;
}

.tab-hint {
  margin: 0 0 12px;
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}

/* 上游调用时间线 */
.timeline {
  list-style: none;
  margin: 0;
  padding: 0;
}

.timeline__item {
  position: relative;
  padding-left: 38px;
}

.timeline__item + .timeline__item {
  margin-top: 12px;
}

/* 竖线连接相邻的调用 */
.timeline__item:not(:last-child)::before {
  content: "";
  position: absolute;
  left: 12px;
  top: 28px;
  bottom: -12px;
  width: 1px;
  background: var(--hydra-border);
}

.timeline__dot {
  position: absolute;
  left: 0;
  top: 10px;
  width: 25px;
  height: 25px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid var(--hydra-border-strong);
  border-radius: 50%;
  background: #fff;
  font-size: 11px;
  font-weight: 700;
}

.timeline__item--final .timeline__dot {
  border-color: var(--hydra-text);
  background: var(--hydra-text);
  color: #fff;
}

.timeline__item--failed .timeline__dot {
  border-color: #e7b4ae;
  color: #b42318;
}

.attempt {
  padding: 12px 14px;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-md);
  background: #fff;
}

.timeline__item--final .attempt {
  border-color: var(--hydra-border-strong);
}

.attempt__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.attempt__title {
  display: flex;
  align-items: baseline;
  gap: 10px;
  min-width: 0;
  flex-wrap: wrap;
}

.attempt__channel {
  font-size: 13px;
  font-weight: 650;
}

.attempt__route {
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}

.attempt__badges {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 0 0 auto;
}

.attempt__duration {
  font-size: 12px;
  color: var(--hydra-text-tertiary);
  font-variant-numeric: tabular-nums;
}

.final-badge {
  padding: 1px 8px;
  border: 1px solid var(--hydra-text);
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
}

.attempt__meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
  margin-top: 8px;
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}

.attempt__error {
  margin: 10px 0 0;
  padding: 8px 10px;
  border-radius: var(--hydra-radius-sm);
  background: #fffafa;
  border: 1px solid #f3d2ce;
  color: #7a271a;
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.attempt__payloads {
  margin-top: 10px;
}

@media (max-width: 680px) {
  .info-grid {
    grid-template-columns: 1fr;
  }

  .overview__top,
  .attempt__head {
    flex-wrap: wrap;
  }

  .overview__time {
    margin-left: 0;
  }
}
</style>
