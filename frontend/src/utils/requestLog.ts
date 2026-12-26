import type { RequestLog, RequestLogStatus, RouteTrace } from '@/services/requestLogService'

/** 输出速度（tok/s）：输出 Token ÷ 生成阶段耗时（总耗时 − 首字延迟）；失败、无输出或耗时过短时返回 null */
export function outputTokensPerSecond(row: Pick<RequestLog, 'success' | 'completion_tokens' | 'duration_ms' | 'first_content_ms'>): number | null {
  if (!row.success || !row.completion_tokens || row.completion_tokens <= 0) return null
  const generationMS = row.duration_ms - (row.first_content_ms ?? 0)
  if (generationMS < 50) return null
  return Math.round((row.completion_tokens / generationMS) * 1000)
}

/** 请求在界面上的展示状态，与后端 status 筛选口径一致 */
export function requestStatus(
  row: Pick<RequestLog, 'processing_status' | 'success' | 'status_code' | 'failure_stage'>,
): RequestLogStatus {
  if (row.processing_status === 'pending') return 'pending'
  if (row.processing_status === 'interrupted') return 'interrupted'
  if (row.success) return 'success'
  return row.status_code === 499 || row.failure_stage === 'client_cancelled' ? 'cancelled' : 'failed'
}

export const REQUEST_STATUS_LABELS: Record<RequestLogStatus, string> = {
  success: '成功',
  failed: '失败',
  pending: '处理中',
  cancelled: '客户端取消',
  interrupted: '已中断',
}

export const FAILURE_STAGE_LABELS: Record<string, string> = {
  route: '选择路由',
  middleware: '鉴权与限流',
  build_request: '构造上游请求',
  upstream_call: '调用上游',
  response_invalid: '上游响应无效',
  handle_response: '处理响应',
  non_stream_read: '读取响应',
  stream_forward: '转发流式响应',
  stream_interrupted: '流式响应中断',
  request_total_budget: '超出请求总时限',
  client_cancelled: '客户端取消',
}

export const FAILURE_TYPE_LABELS: Record<string, string> = {
  hard: '计入熔断',
  soft: '不计入熔断',
  model_not_found: '上游无此模型',
}

export const FAILURE_SCOPE_LABELS: Record<string, string> = {
  key: '密钥',
  model_config: '渠道模型',
  both: '密钥与渠道模型',
}

export const ROUTE_REASON_LABELS: Record<string, string> = {
  single: '最高优先级中唯一可用',
  weighted: '同优先级按权重分配',
  session: '沿用会话绑定的路由',
  session_strict: '必须回到原路由（previous_response_id）',
}

export const ROUTE_STATE_LABELS: Record<string, string> = {
  selected: '本次选中',
  available: '可用，未抽中',
  lower_priority: '备用（优先级较低）',
  failed: '本次请求已失败',
  circuit_open: '熔断冷却中',
  key_unavailable: '无可用密钥',
  probe_busy: '等待恢复探测',
}

/** 取标签；未收录的编码原样返回，none / 空值返回空字符串 */
export function labelOf(labels: Record<string, string>, code: string | null | undefined): string {
  if (!code || code === '-' || code === 'none') return ''
  return labels[code] || code
}

/** 是否发生了协议转换（历史日志没有上游协议，视为未转换） */
export function isConverted(row: { endpoint_type?: string; upstream_endpoint_type?: string }): boolean {
  return Boolean(row.endpoint_type && row.upstream_endpoint_type && row.endpoint_type !== row.upstream_endpoint_type)
}

/** 一次选路的说明文字，例如「同优先级按权重分配 · 3 个候选」 */
export function describeRoute(trace: RouteTrace | null | undefined): string {
  if (!trace) return ''
  const total = (trace.candidates?.length ?? 0) + (trace.omitted ?? 0)
  return [labelOf(ROUTE_REASON_LABELS, trace.reason), trace.probe ? '熔断恢复探测' : '', total > 0 ? `${total} 个候选` : '']
    .filter(Boolean)
    .join(' · ')
}
