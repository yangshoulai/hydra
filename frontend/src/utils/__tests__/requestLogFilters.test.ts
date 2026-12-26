import { describe, expect, it } from 'vitest'
import {
  advancedFilterCount,
  emptyRequestLogFilters,
  hasAnyFilter,
  parseRequestLogQuery,
  toRequestLogParams,
  toRequestLogQuery,
} from '@/utils/requestLogFilters'

const defaultSort = { by: 'created_at', order: 'desc' } as const

describe('requestLogFilters', () => {
  it('omits unset filters and default sort from the URL', () => {
    const params = toRequestLogParams(emptyRequestLogFilters(), defaultSort)
    expect(params).toEqual({ sort_by: 'created_at', sort_order: 'desc' })
    expect(toRequestLogQuery({ ...params, page: 1, page_size: 20 })).toEqual({})
    expect(hasAnyFilter(emptyRequestLogFilters())).toBe(false)
  })

  it('round-trips filters through the URL', () => {
    const filters = {
      ...emptyRequestLogFilters(),
      range: [1000, 2000] as [number, number],
      status: 'cancelled' as const,
      converted: 'false' as const,
      stream: 'true' as const,
      accessTokenID: 3,
      statusCode: 502,
    }
    const params = { ...toRequestLogParams(filters, { by: 'duration_ms', order: 'asc' }), page: 2, page_size: 50 }
    expect(params.converted).toBe(false)
    const parsed = parseRequestLogQuery(toRequestLogQuery(params))
    expect(parsed).toEqual({ filters, sort: { by: 'duration_ms', order: 'asc' }, page: 2, pageSize: 50 })
    expect(advancedFilterCount(parsed.filters)).toBe(4)
  })

  it('ignores malformed values', () => {
    const parsed = parseRequestLogQuery({ status: 'bogus', channel_id: '-1', page: 'x', page_size: '7', sort_by: 'evil', is_stream: 'yes' })
    expect(parsed).toEqual({ filters: emptyRequestLogFilters(), sort: defaultSort, page: 1, pageSize: 20 })
  })
})
