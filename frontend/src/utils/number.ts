export function formatCompactNumber(value: number): string {
  if (!Number.isFinite(value)) return '0'

  const units = [
    { value: 1e12, symbol: 'T' },
    { value: 1e9, symbol: 'B' },
    { value: 1e6, symbol: 'M' },
    { value: 1e3, symbol: 'K' },
  ]

  const sign = value < 0 ? '-' : ''
  const absValue = Math.abs(value)

  for (const unit of units) {
    if (absValue >= unit.value) {
      const compact = (absValue / unit.value).toFixed(absValue / unit.value >= 100 ? 0 : 1)
      return `${sign}${Number(compact).toString()}${unit.symbol}`
    }
  }

  return `${sign}${Math.round(absValue)}`
}

/** 美元费用：未知返回空串（表格内空值直接留空），小额保留更多有效位 */
export function formatUSD(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return ''
  if (value === 0) return '$0'
  const abs = Math.abs(value)
  if (abs < 0.0001) return '<$0.0001'
  // 单次请求费用通常不足 1 美元，保留至 4 位小数并去掉末尾 0
  if (abs < 1) return `$${Number(value.toFixed(4))}`
  if (abs < 100) return `$${value.toFixed(2)}`
  return `$${value.toLocaleString('en-US', { maximumFractionDigits: 0 })}`
}
