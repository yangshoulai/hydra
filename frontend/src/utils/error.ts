import axios from 'axios'
import { feedback } from '@/services/feedback'

export function getErrorMessage(err: unknown, fallback = '操作失败'): string {
  if (axios.isAxiosError(err)) {
    const data = err.response?.data as { error?: unknown; message?: unknown } | undefined
    const error = typeof data?.error === 'string' ? data.error : ''
    const message = typeof data?.message === 'string' ? data.message : ''
    if (error && message && error !== message) return `${error}：${message}`
    if (error || message) return error || message
    if (err.code === 'ECONNABORTED') return '请求超时，请稍后重试'
    if (!err.response) return '无法连接到服务，请检查网络'
    if (err.message) return err.message
  }
  if (err instanceof Error) return err.message
  if (typeof err === 'string') return err
  return fallback
}

export function toastApiError(err: unknown, prefix = ''): void {
  const msg = getErrorMessage(err)
  feedback.message?.error(prefix ? `${prefix}：${msg}` : msg)
}
