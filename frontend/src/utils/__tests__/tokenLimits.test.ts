import { describe, expect, it } from 'vitest'
import { emptyTokenLimits, pickTokenLimits, summarizeTokenLimits } from '@/utils/tokenLimits'

describe('token limits', () => {
  it('empty limits summarize to empty string', () => {
    expect(summarizeTokenLimits(emptyTokenLimits())).toBe('')
    expect(summarizeTokenLimits(null)).toBe('')
  })

  it('summarizes configured limits', () => {
    expect(summarizeTokenLimits({ budget_usd: 50, budget_period: 'monthly', rpm_limit: 60, tpm_limit: 100000, max_concurrency: 4 })).toBe(
      '每月 $50.00 · 60 RPM · 100K TPM · 并发 4',
    )
  })

  it('picks defaults from partial source', () => {
    expect(pickTokenLimits({ rpm_limit: 10 })).toEqual({ budget_usd: null, budget_period: 'total', rpm_limit: 10, tpm_limit: 0, max_concurrency: 0 })
  })
})
