import type { TokenLimits } from '@/services/tokensService'
import { formatCompactNumber, formatUSD } from './number'

export function emptyTokenLimits(): TokenLimits {
  return { budget_usd: null, budget_period: 'total', rpm_limit: 0, tpm_limit: 0, max_concurrency: 0 }
}

export function pickTokenLimits(source: Partial<TokenLimits> | null | undefined): TokenLimits {
  return {
    budget_usd: source?.budget_usd ?? null,
    budget_period: source?.budget_period || 'total',
    rpm_limit: source?.rpm_limit || 0,
    tpm_limit: source?.tpm_limit || 0,
    max_concurrency: source?.max_concurrency || 0,
  }
}

const periodLabels: Record<string, string> = { total: '累计', monthly: '每月', daily: '每天' }

/** 配额摘要，例如「每月 $50 · 60 RPM」；未配置任何限制时返回空串 */
export function summarizeTokenLimits(limits: Partial<TokenLimits> | null | undefined): string {
  if (!limits) return ''
  const parts: string[] = []
  if (limits.budget_usd) parts.push(`${periodLabels[limits.budget_period || 'total'] || ''} ${formatUSD(limits.budget_usd)}`.trim())
  if (limits.rpm_limit) parts.push(`${formatCompactNumber(limits.rpm_limit)} RPM`)
  if (limits.tpm_limit) parts.push(`${formatCompactNumber(limits.tpm_limit)} TPM`)
  if (limits.max_concurrency) parts.push(`并发 ${limits.max_concurrency}`)
  return parts.join(' · ')
}
