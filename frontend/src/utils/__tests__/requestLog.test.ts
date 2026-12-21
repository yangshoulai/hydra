import { describe, expect, it } from 'vitest'
import { outputTokensPerSecond } from '@/utils/requestLog'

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
