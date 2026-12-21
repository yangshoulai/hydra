/** 只保留已启用端点且有目标协议的映射，避免提交无效配置 */
export function cleanProtocolMap(map: Record<string, string> | null | undefined, endpointTypes: string[]): Record<string, string> {
  const result: Record<string, string> = {}
  for (const [clientType, upstream] of Object.entries(map || {})) {
    if (upstream && endpointTypes.includes(clientType)) result[clientType] = upstream
  }
  return result
}

/** 忽略键顺序比较两个协议映射 */
export function sameProtocolMap(a?: Record<string, string> | null, b?: Record<string, string> | null): boolean {
  const left = Object.entries(a || {}).sort(([x], [y]) => x.localeCompare(y))
  const right = Object.entries(b || {}).sort(([x], [y]) => x.localeCompare(y))
  return JSON.stringify(left) === JSON.stringify(right)
}
