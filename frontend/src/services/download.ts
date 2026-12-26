import { apiClient } from './api'

/** 触发浏览器保存文件 */
export function saveBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** 携带登录凭证下载接口返回的文件 */
export async function downloadFile(path: string, filename: string, params?: object): Promise<void> {
  const response = await apiClient.get<Blob>(path, { params, responseType: 'blob' })
  saveBlob(response.data, filename)
}

/** 文件名用的时间戳：YYYYMMDDTHHmmss */
export function fileStamp(): string {
  return new Date().toISOString().slice(0, 19).replace(/[-:]/g, '')
}
