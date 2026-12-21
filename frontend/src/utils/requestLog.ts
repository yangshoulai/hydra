import type { RequestLog } from '@/services/requestLogService'

/** 输出速度（tok/s）：输出 Token ÷ 生成阶段耗时（总耗时 − 首字延迟）；失败、无输出或耗时过短时返回 null */
export function outputTokensPerSecond(row: Pick<RequestLog, 'success' | 'completion_tokens' | 'duration_ms' | 'first_content_ms'>): number | null {
  if (!row.success || !row.completion_tokens || row.completion_tokens <= 0) return null
  const generationMS = row.duration_ms - (row.first_content_ms ?? 0)
  if (generationMS < 50) return null
  return Math.round((row.completion_tokens / generationMS) * 1000)
}
