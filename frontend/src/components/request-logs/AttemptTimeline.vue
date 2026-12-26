<template>
  <ol class="timeline">
    <li
      v-for="a in attempts"
      :key="a.id"
      class="timeline__item"
      :class="{ 'timeline__item--failed': !a.success, 'timeline__item--final': isFinal(a) }"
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
            <span v-if="isFinal(a)" class="final-badge">最终响应</span>
            <span class="attempt__status" :class="{ 'attempt__status--error': !a.success }">{{ attemptStatus(a) }}</span>
            <span class="attempt__duration">{{ formatDuration(a.duration_ms) }}</span>
            <n-button
              size="tiny"
              quaternary
              :disabled="!a.has_log_file"
              :title="a.has_log_file ? '下载本次调用日志' : '本次调用没有可下载的日志'"
              aria-label="下载本次调用日志"
              @click.stop="emit('download', a)"
            >
              <template #icon><n-icon><DownloadOutline /></n-icon></template>
            </n-button>
          </div>
        </div>

        <div class="attempt__meta">
          <span v-if="keyDisplay(a)">密钥 {{ keyDisplay(a) }}</span>
          <span v-if="conversionText(a)">协议转换 {{ conversionText(a) }}</span>
          <span v-if="tokenText(a)">Token {{ tokenText(a) }}</span>
          <span v-if="a.cost_usd != null">费用 {{ formatUSD(a.cost_usd) }}</span>
        </div>

        <RouteTracePanel v-if="a.route" :trace="a.route" />

        <div v-if="!a.success && (failureText(a) || a.error_message)" class="attempt__error">
          <strong v-if="failureText(a)">{{ failureText(a) }}</strong>
          <pre v-if="a.error_message">{{ a.error_message }}</pre>
        </div>

        <div v-if="hasPayload(a)" class="attempt__payloads">
          <BodySection
            title="上游请求"
            :method="log.method"
            :url="a.upstream_url"
            :headers-json="a.upstream_request_headers_json"
            :body="a.upstream_request_body"
            :body-size="a.upstream_request_body_size"
            :body-available-in-file="a.has_log_file"
            :show-curl="true"
            :filename-prefix="`${log.trace_id}_upstream_${a.attempt_num}_request`"
            :default-closed="true"
          />
          <BodySection
            title="上游响应"
            :headers-json="a.upstream_response_headers_json"
            :body="a.upstream_response_body"
            :body-size="a.upstream_response_body_size"
            :body-available-in-file="a.has_log_file"
            :filename-prefix="`${log.trace_id}_upstream_${a.attempt_num}_response`"
            :default-closed="true"
          />
        </div>
      </div>
    </li>
  </ol>
</template>

<script setup lang="ts">
import { NButton, NIcon } from 'naive-ui'
import { DownloadOutline } from '@vicons/ionicons5'
import BodySection from '@/components/BodySection.vue'
import RouteTracePanel from '@/components/request-logs/RouteTracePanel.vue'
import type { RequestLog, RequestLogAttempt } from '@/services/requestLogService'
import { useEndpointStore } from '@/stores/endpoint'
import { formatDuration } from '@/utils/format'
import { formatUSD } from '@/utils/number'
import { FAILURE_SCOPE_LABELS, FAILURE_STAGE_LABELS, FAILURE_TYPE_LABELS, isConverted, labelOf } from '@/utils/requestLog'

const props = defineProps<{ log: RequestLog; attempts: RequestLogAttempt[] }>()
const emit = defineEmits<{ download: [attempt: RequestLogAttempt] }>()

const endpointStore = useEndpointStore()
const endpointName = (type: string) => endpointStore.getEndpointByType(type)?.name || type

function isFinal(a: RequestLogAttempt): boolean {
  return a.success && a === props.attempts[props.attempts.length - 1]
}

function attemptStatus(a: RequestLogAttempt): string {
  if (a.upstream_status_code) return String(a.upstream_status_code)
  return a.success ? '成功' : '失败'
}

function keyDisplay(a: RequestLogAttempt): string {
  const name = a.key_name || (a.key_id ? `#${a.key_id}` : '')
  return [name, a.key_masked].filter(Boolean).join(' · ')
}

function conversionText(a: RequestLogAttempt): string {
  const upstream = a.upstream_endpoint_type
  if (!upstream || !isConverted({ endpoint_type: props.log.endpoint_type, upstream_endpoint_type: upstream })) return ''
  return `${endpointName(props.log.endpoint_type)} → ${endpointName(upstream)}`
}

function tokenText(a: RequestLogAttempt): string {
  const input = a.usage?.input_tokens
  const output = a.usage?.output_tokens
  if (input == null && output == null) return ''
  return [input != null ? `输入 ${input.toLocaleString('en-US')}` : '', output != null ? `输出 ${output.toLocaleString('en-US')}` : '']
    .filter(Boolean)
    .join(' / ')
}

/** 例如「调用上游 · 计入熔断（密钥）」 */
function failureText(a: RequestLogAttempt): string {
  const type = labelOf(FAILURE_TYPE_LABELS, a.failure_type)
  const scope = labelOf(FAILURE_SCOPE_LABELS, a.failure_scope)
  return [labelOf(FAILURE_STAGE_LABELS, a.failure_stage), type && scope ? `${type}（${scope}）` : type].filter(Boolean).join(' · ')
}

function hasPayload(a: RequestLogAttempt): boolean {
  return Boolean(a.upstream_request_headers_json || a.upstream_request_body || a.upstream_response_headers_json || a.upstream_response_body)
}
</script>

<style scoped>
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
  font-size: 12px;
}

.attempt__error pre {
  margin: 4px 0 0;
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.attempt__payloads {
  margin-top: 10px;
}

.attempt__status {
  padding: 1px 8px;
  border-radius: 999px;
  background: var(--hydra-text);
  color: #fff;
  font-size: 11px;
  font-weight: 650;
}

.attempt__status--error {
  background: #fdecea;
  color: #b42318;
}

@media (max-width: 680px) {
  .attempt__head {
    flex-wrap: wrap;
  }
}
</style>
