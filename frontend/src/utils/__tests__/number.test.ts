import { describe, expect, it } from 'vitest'
import { formatCompactNumber, formatUSD } from '@/utils/number'

describe('formatCompactNumber', () => {
  it('formats with units', () => {
    expect(formatCompactNumber(999)).toBe('999')
    expect(formatCompactNumber(1500)).toBe('1.5K')
    expect(formatCompactNumber(2_000_000)).toBe('2M')
    expect(formatCompactNumber(-1200)).toBe('-1.2K')
  })

  it('handles non-finite values', () => {
    expect(formatCompactNumber(Number.NaN)).toBe('0')
  })
})

describe('formatUSD', () => {
  it('returns empty string for unknown cost', () => {
    expect(formatUSD(null)).toBe('')
    expect(formatUSD(undefined)).toBe('')
  })

  it('keeps precision for small amounts', () => {
    expect(formatUSD(0)).toBe('$0')
    expect(formatUSD(0.00001)).toBe('<$0.0001')
    expect(formatUSD(0.01234)).toBe('$0.0123')
    expect(formatUSD(12.345)).toBe('$12.35')
    expect(formatUSD(12345)).toBe('$12,345')
  })
})
