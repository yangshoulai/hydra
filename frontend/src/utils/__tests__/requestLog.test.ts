import { describe, expect, it } from 'vitest'
import { FAILURE_STAGE_LABELS, describeRoute, isConverted, labelOf, outputTokensPerSecond, requestStatus } from '@/utils/requestLog'

describe('outputTokensPerSecond', () => {
  it('uses generation time after first content', () => {
    expect(outputTokensPerSecond({ success: true, completion_tokens: 100, duration_ms: 3000, first_content_ms: 1000 })).toBe(50)
  })

  it('falls back to total duration without first content', () => {
    expect(outputTokensPerSecond({ success: true, completion_tokens: 100, duration_ms: 2000, first_content_ms: null })).toBe(50)
  })

  it('returns null when data is insufficient', () => {
    expect(outputTokensPerSecond({ success: false, completion_tokens: 100, duration_ms: 2000, first_content_ms: 100 })).toBeNull()
    expect(outputTokensPerSecond({ success: true, completion_tokens: 0, duration_ms: 2000, first_content_ms: 100 })).toBeNull()
    expect(outputTokensPerSecond({ success: true, completion_tokens: 10, duration_ms: 120, first_content_ms: 100 })).toBeNull()
  })
})

describe('requestStatus', () => {
  const base = { processing_status: 'completed' as const, success: false, status_code: 502, failure_stage: '' }
  it('separates cancelled and interrupted requests from failures', () => {
    expect(requestStatus(base)).toBe('failed')
    expect(requestStatus({ ...base, success: true, status_code: 200 })).toBe('success')
    expect(requestStatus({ ...base, status_code: 499 })).toBe('cancelled')
    expect(requestStatus({ ...base, status_code: 200, failure_stage: 'client_cancelled' })).toBe('cancelled')
    expect(requestStatus({ ...base, processing_status: 'interrupted' })).toBe('interrupted')
    expect(requestStatus({ ...base, processing_status: 'pending' })).toBe('pending')
  })
})

describe('route display helpers', () => {
  it('falls back to the raw code and hides placeholders', () => {
    expect(labelOf(FAILURE_STAGE_LABELS, 'upstream_call')).toBe('调用上游')
    expect(labelOf(FAILURE_STAGE_LABELS, 'brand_new')).toBe('brand_new')
    expect(labelOf(FAILURE_STAGE_LABELS, 'none')).toBe('')
    expect(labelOf(FAILURE_STAGE_LABELS, '-')).toBe('')
  })

  it('treats logs without upstream protocol as not converted', () => {
    expect(isConverted({ endpoint_type: 'AnthropicMessages', upstream_endpoint_type: 'OpenAIChatCompletions' })).toBe(true)
    expect(isConverted({ endpoint_type: 'AnthropicMessages', upstream_endpoint_type: 'AnthropicMessages' })).toBe(false)
    expect(isConverted({ endpoint_type: 'AnthropicMessages' })).toBe(false)
  })

  it('describes a route decision including omitted candidates', () => {
    const candidate = { channel_id: 1, channel_name: 'a', model_config_id: 1, channel_model: 'm', priority: 0, weight: 1, keys_available: 1, keys_total: 1, state: 'selected' as const }
    expect(describeRoute({ reason: 'weighted', candidates: [candidate], omitted: 2 })).toBe('同优先级按权重分配 · 3 个候选')
    expect(describeRoute({ candidates: null })).toBe('')
    expect(describeRoute(null)).toBe('')
  })
})
