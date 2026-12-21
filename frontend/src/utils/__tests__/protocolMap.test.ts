import { describe, expect, it } from 'vitest'
import { cleanProtocolMap, sameProtocolMap } from '@/utils/protocolMap'

describe('protocol map', () => {
  it('drops mappings for disabled endpoints and empty targets', () => {
    expect(
      cleanProtocolMap({ AnthropicMessages: 'OpenAIChatCompletions', OpenAIResponses: '', OpenAIChatCompletions: 'AnthropicMessages' }, [
        'AnthropicMessages',
        'OpenAIResponses',
      ]),
    ).toEqual({ AnthropicMessages: 'OpenAIChatCompletions' })
    expect(cleanProtocolMap(null, ['AnthropicMessages'])).toEqual({})
  })

  it('compares ignoring key order and nullish', () => {
    expect(sameProtocolMap({ a: '1', b: '2' }, { b: '2', a: '1' })).toBe(true)
    expect(sameProtocolMap({}, null)).toBe(true)
    expect(sameProtocolMap({ a: '1' }, { a: '2' })).toBe(false)
  })
})
