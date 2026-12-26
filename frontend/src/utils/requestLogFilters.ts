import type { RequestLogListParams, RequestLogStatus } from '@/services/requestLogService'

type Flag = 'true' | 'false'
export type RequestLogSortKey = 'created_at' | 'duration_ms' | 'first_content_ms'

export interface RequestLogFilters {
  range: [number, number] | null
  status: RequestLogStatus | null
  model: string | null
  channelID: number | null
  traceID: string
  accessTokenID: number | null
  endpointType: string | null
  stream: Flag | null
  converted: Flag | null
  hasRetry: Flag | null
  failureStage: string | null
  failureType: string | null
  failureScope: string | null
  statusCode: number | null
  minDurationMS: number | null
  minFirstMS: number | null
  clientIP: string
}

export interface RequestLogSort {
  by: RequestLogSortKey
  order: 'asc' | 'desc'
}

const DEFAULT_PAGE_SIZE = 20
export const REQUEST_LOG_PAGE_SIZES = [DEFAULT_PAGE_SIZE, 50, 100]

const STATUSES: RequestLogStatus[] = ['success', 'failed', 'pending', 'cancelled', 'interrupted']
const SORT_KEYS: RequestLogSortKey[] = ['created_at', 'duration_ms', 'first_content_ms']

export function emptyRequestLogFilters(): RequestLogFilters {
  return {
    range: null,
    status: null,
    model: null,
    channelID: null,
    traceID: '',
    accessTokenID: null,
    endpointType: null,
    stream: null,
    converted: null,
    hasRetry: null,
    failureStage: null,
    failureType: null,
    failureScope: null,
    statusCode: null,
    minDurationMS: null,
    minFirstMS: null,
    clientIP: '',
  }
}

/** 收进「更多筛选」的条件；用于显示已启用的数量 */
const ADVANCED_KEYS = [
  'accessTokenID',
  'endpointType',
  'stream',
  'converted',
  'hasRetry',
  'failureStage',
  'failureType',
  'failureScope',
  'statusCode',
  'minDurationMS',
  'minFirstMS',
  'clientIP',
] as const

export function advancedFilterCount(filters: RequestLogFilters): number {
  return ADVANCED_KEYS.filter((key) => Boolean(filters[key])).length
}

export function hasAnyFilter(filters: RequestLogFilters): boolean {
  return Object.values(filters).some(Boolean)
}

function flag(value: Flag | null): boolean | undefined {
  return value === null ? undefined : value === 'true'
}

/** 筛选条件 → 接口参数，未设置的条件不出现在结果里 */
export function toRequestLogParams(filters: RequestLogFilters, sort: RequestLogSort): RequestLogListParams {
  const params: RequestLogListParams = {
    start_at_ms: filters.range?.[0],
    end_at_ms: filters.range?.[1],
    status: filters.status || undefined,
    model: filters.model || undefined,
    channel_id: filters.channelID || undefined,
    trace_id: filters.traceID.trim() || undefined,
    access_token_id: filters.accessTokenID || undefined,
    endpoint_type: filters.endpointType || undefined,
    is_stream: flag(filters.stream),
    converted: flag(filters.converted),
    has_retry: filters.hasRetry || undefined,
    failure_stage: filters.failureStage || undefined,
    failure_type: filters.failureType || undefined,
    failure_scope: filters.failureScope || undefined,
    status_code: filters.statusCode || undefined,
    min_duration_ms: filters.minDurationMS || undefined,
    min_first_content_ms: filters.minFirstMS || undefined,
    client_ip: filters.clientIP.trim() || undefined,
    sort_by: sort.by,
    sort_order: sort.order,
  }
  return Object.fromEntries(Object.entries(params).filter(([, value]) => value !== undefined)) as RequestLogListParams
}

/** 接口参数 → 地址栏查询串；默认排序与默认分页不写入，保持链接简短 */
export function toRequestLogQuery(params: RequestLogListParams): Record<string, string> {
  const query: Record<string, string> = {}
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== '') query[key] = String(value)
  }
  if (query.sort_by === 'created_at' && query.sort_order === 'desc') {
    delete query.sort_by
    delete query.sort_order
  }
  if (query.page === '1') delete query.page
  if (query.page_size === String(DEFAULT_PAGE_SIZE)) delete query.page_size
  return query
}

/** 地址栏查询串 → 筛选状态；无法识别的值按未设置处理 */
export function parseRequestLogQuery(query: Record<string, unknown>): {
  filters: RequestLogFilters
  sort: RequestLogSort
  page: number
  pageSize: number
} {
  const text = (key: string) => (typeof query[key] === 'string' ? (query[key] as string).trim() : '')
  const positive = (key: string) => {
    const value = Number(text(key))
    return Number.isInteger(value) && value > 0 ? value : null
  }
  const oneOf = <T extends string>(key: string, allowed: readonly T[]) => allowed.find((item) => item === text(key)) ?? null
  const flags = ['true', 'false'] as const

  const start = positive('start_at_ms')
  const end = positive('end_at_ms')
  const pageSize = positive('page_size')
  return {
    filters: {
      range: start && end ? [start, end] : null,
      status: oneOf('status', STATUSES),
      model: text('model') || null,
      channelID: positive('channel_id'),
      traceID: text('trace_id'),
      accessTokenID: positive('access_token_id'),
      endpointType: text('endpoint_type') || null,
      stream: oneOf('is_stream', flags),
      converted: oneOf('converted', flags),
      hasRetry: oneOf('has_retry', flags),
      failureStage: text('failure_stage') || null,
      failureType: text('failure_type') || null,
      failureScope: text('failure_scope') || null,
      statusCode: positive('status_code'),
      minDurationMS: positive('min_duration_ms'),
      minFirstMS: positive('min_first_content_ms'),
      clientIP: text('client_ip'),
    },
    sort: { by: oneOf('sort_by', SORT_KEYS) ?? 'created_at', order: text('sort_order') === 'asc' ? 'asc' : 'desc' },
    page: positive('page') ?? 1,
    pageSize: pageSize && REQUEST_LOG_PAGE_SIZES.includes(pageSize) ? pageSize : DEFAULT_PAGE_SIZE,
  }
}
