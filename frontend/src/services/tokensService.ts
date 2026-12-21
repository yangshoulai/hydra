import { apiClient } from './api'
import type { RequestLog } from './requestLogService'

export type BudgetPeriod = 'total' | 'monthly' | 'daily'

/** 令牌配额；0 / null 表示不限制 */
export interface TokenLimits {
  budget_usd: number | null
  budget_period: BudgetPeriod
  rpm_limit: number
  tpm_limit: number
  max_concurrency: number
}

export interface TokenQuotaSnapshot {
  requests_last_minute: number
  tokens_last_minute: number
  in_flight: number
  period_spent_usd: number | null
}

export interface TokenUsageBucket {
  requests: number
  failed: number
  input_tokens: number
  output_tokens: number
  cost_usd: number
}

export interface TokenUsageReport {
  daily: Array<TokenUsageBucket & { date: string }>
  by_model: Array<TokenUsageBucket & { model: string }>
  recent_errors: RequestLog[]
  limits: TokenLimits
  quota: TokenQuotaSnapshot
  period_spent_usd: number | null
}

export interface Token extends Partial<TokenLimits> {
  id: number
  name: string
  token: string
  token_preview: string
  status: string
  created_at: string
  last_used_at?: string
  expires_at?: string
  prompt_tokens: number
  completion_tokens: number
  cost_usd: number
  allowed_models: string[]
}

export interface CreateTokenRequest extends Partial<TokenLimits> {
  name: string
  expires_at?: string
  allowed_models?: string[]
}

export interface CreateTokenResponse {
  id: number
  name: string
  token_preview: string
  access_token: string
  created_at: string
  message: string
}

export interface TokenListParams {
  page?: number
  page_size?: number
  name?: string
  status?: string | null
  token?: string
  sort_by?: 'id' | 'status' | 'created_at' | 'last_used_at'
  sort_order?: 'asc' | 'desc'
}

export interface TokenListResponse {
  total: number
  page: number
  page_size: number
  items: Token[]
}

class TokensService {
  async list(params?: TokenListParams): Promise<TokenListResponse> {
    const response = await apiClient.get<TokenListResponse>('/admin/api/tokens', { params })
    return response.data
  }

  async createToken(request: CreateTokenRequest): Promise<CreateTokenResponse> {
    const response = await apiClient.post('/admin/api/tokens', request)
    return response.data.data
  }

  async deleteToken(id: number): Promise<void> {
    await apiClient.delete(`/admin/api/tokens/${id}`)
  }

  async toggleTokenStatus(id: number): Promise<void> {
    await apiClient.patch(`/admin/api/tokens/${id}/toggle`)
  }

  async updateTokenModels(id: number, allowedModels: string[]): Promise<void> {
    await apiClient.patch(`/admin/api/tokens/${id}/models`, {
      allowed_models: allowedModels,
    })
  }

  async updateTokenLimits(id: number, limits: TokenLimits): Promise<TokenLimits> {
    const response = await apiClient.patch<{ data: TokenLimits }>(`/admin/api/tokens/${id}/limits`, limits)
    return response.data.data
  }

  async getUsage(id: number, days = 7): Promise<TokenUsageReport> {
    const response = await apiClient.get<{ data: TokenUsageReport }>(`/admin/api/tokens/${id}/usage`, { params: { days } })
    return response.data.data
  }
}

export const tokensService = new TokensService()
