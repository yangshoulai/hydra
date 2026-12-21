import { apiClient } from './api'

export interface TokenUsage {
 schema_version: number
 parser_version: number
 protocol: string
 source?: string
 normalization?: string
 status: 'reported' | 'partial' | 'missing' | 'legacy_unknown' | 'invalid'
 raw_usage_json: string
 error: string
 input_tokens: number | null
 input_uncached_tokens: number | null
 cache_read_input_tokens: number | null
 cache_write_input_tokens: number | null
 cache_write_5m_input_tokens: number | null
 cache_write_1h_input_tokens: number | null
 output_tokens: number | null
 reasoning_output_tokens: number | null
 total_tokens: number | null
 input_text_tokens: number | null
 input_audio_tokens: number | null
 input_image_tokens: number | null
 output_text_tokens: number | null
 output_audio_tokens: number | null
 output_image_tokens: number | null
}

export interface RequestLog {
 usage: TokenUsage | null
 session_hash: string
 session_source: string
 session_status: string
 session_reason: string
  id: number
  created_at: string
  trace_id: string
  processing_status: 'pending' | 'completed' | 'interrupted'
  reasoning_effort: string
  client_ip: string
  access_token_id: number
  access_token_name: string
  method: string
  path: string
  endpoint_type: string
  model: string
  is_stream: boolean
  status_code: number
  success: boolean
  first_content_ms: number | null
  duration_ms: number
  route_attempts: number
  retry_count: number
  final_channel_id: number
  final_channel_name: string
  final_key_id: number
  final_model_config_id: number
  final_channel_model: string
  prompt_tokens: number
  completion_tokens: number
  /** 估算费用（美元），价格或用量未知时为 null */
  cost_usd: number | null
  failure_type: string
  failure_scope: string
  failure_stage: string
  error_message: string
}

export interface RequestLogDetail {
  trace_id: string
  created_at: string
  request_headers_json: string
  request_body: string
  request_body_size: number
  response_headers_json: string
  response_body: string
  response_body_size: number
}

export interface RequestLogAttempt {
 usage: TokenUsage | null
 cost_usd: number | null
  id: number
  created_at: string
  trace_id: string
  attempt_num: number
  has_log_file: boolean
  channel_id: number
  channel_name: string
  model_config_id: number
  model: string
  channel_model: string
  key_id: number
  key_name: string
  key_masked: string
  upstream_url: string
  duration_ms: number
  upstream_status_code: number
  success: boolean
  failure_type: string
  failure_scope: string
  failure_stage: string
  error_message: string
  upstream_request_headers_json: string
  upstream_request_body: string
  upstream_request_body_size: number
  upstream_response_headers_json: string
  upstream_response_body: string
  upstream_response_body_size: number
}

export interface RequestLogFull {
  log: RequestLog
  detail: RequestLogDetail | null
  attempts: RequestLogAttempt[]
  has_client_log_file: boolean
  /** 是否保存了原始请求体（调试模式产生，可重放） */
  has_request_body?: boolean
}

export interface ReplayResult {
  success: boolean
  status_code: number
  latency_ms: number
  channel_id: number
  channel_name: string
  channel_model: string
  upstream_url: string
  upstream_type: string
  message: string
  response_headers: Record<string, string>
  response_body: string
  truncated: boolean
}

export interface RequestLogListParams {
 reasoning_effort?: string
 is_stream?: boolean
 failure_stage?: string
 min_duration_ms?: number
  min_first_content_ms?: number
  failure_type?: string
  failure_scope?: string
  status_code?: number
  page?: number
  page_size?: number
  start_at_ms?: number
  end_at_ms?: number
  model?: string
  channel_id?: number
  access_token_id?: number
  endpoint_type?: string
  status?: 'success' | 'failed' | 'pending' | ''
  has_retry?: 'true' | 'false' | ''
  trace_id?: string
  client_ip?: string
  sort_by?: 'created_at' | 'duration_ms' | 'first_content_ms'
  sort_order?: 'asc' | 'desc'
}

export interface RequestLogListResponse {
  total: number
  page: number
  page_size: number
  items: RequestLog[]
}

export interface DeleteRequestLogsResponse {
  deleted_count: number
}

class RequestLogService {
  async list(params?: RequestLogListParams): Promise<RequestLogListResponse> {
    const res = await apiClient.get<RequestLogListResponse>('/admin/api/request-logs', { params })
    return res.data
  }

  async get(traceID: string): Promise<RequestLogFull> {
    const res = await apiClient.get<RequestLogFull>(`/admin/api/request-logs/${traceID}`)
    return res.data
  }

  async downloadAttempt(traceID: string, attempt: number): Promise<void> {
    const res = await apiClient.get<Blob>(`/admin/api/request-logs/${encodeURIComponent(traceID)}/attempts/${attempt}/download`, {
      responseType: 'blob',
    })
    const url = URL.createObjectURL(res.data)
    const link = document.createElement('a')
    link.href = url
    link.download = `${traceID}_${attempt}.log`
    link.click()
    URL.revokeObjectURL(url)
  }

  /** 按筛选条件导出 CSV（最多 5 万行） */
  async exportCSV(params: RequestLogListParams): Promise<void> {
    const { page: _page, page_size: _size, ...filters } = params
    const res = await apiClient.get<Blob>('/admin/api/request-logs/export', { params: filters, responseType: 'blob' })
    const url = URL.createObjectURL(res.data)
    const link = document.createElement('a')
    link.href = url
    const stamp = new Date().toISOString().slice(0, 19).replace(/[-:T]/g, '')
    link.download = `request-logs-${stamp}.csv`
    link.click()
    URL.revokeObjectURL(url)
  }

  async replay(traceID: string, modelConfigID: number): Promise<ReplayResult> {
    const res = await apiClient.post<{ data: ReplayResult }>(`/admin/api/request-logs/${encodeURIComponent(traceID)}/replay`, {
      model_config_id: modelConfigID,
    })
    return res.data.data
  }

  async delete(ids: number[]): Promise<DeleteRequestLogsResponse> {
    const res = await apiClient.delete<DeleteRequestLogsResponse>('/admin/api/request-logs', {
      data: { ids },
    })
    return res.data
  }

  async deleteAll(): Promise<DeleteRequestLogsResponse> {
    const res = await apiClient.delete<DeleteRequestLogsResponse>('/admin/api/request-logs/all')
    return res.data
  }
}

export const requestLogService = new RequestLogService()
