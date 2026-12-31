import { describe, expect, it } from 'vitest'
import type { ChannelModelConfig } from '@/types/channel'
import { buildModelChanges, draftFromConfig, inferEndpoints, newDraft, parseKeyLines, validateDrafts } from '../channelModels'

const config: ChannelModelConfig = {
  id: 7, channel_id: 1, model: 'gpt-4o', channel_model: 'gpt-4o', weight: 100, priority: 0, status: 'active',
  endpoint_types: ['OpenAIChatCompletions'], protocol_map: {}, test_prompt: '', remark: '', created_at: '', updated_at: '',
}

describe('inferEndpoints', () => {
  it.each([
    ['text-embedding-3-large', ['OpenAIEmbeddings']],
    ['BAAI/bge-reranker-v2-m3', ['Rerank']],
    ['BAAI/bge-m3', ['OpenAIEmbeddings']],
    ['gpt-image-1', ['OpenAIImagesGenerations', 'OpenAIImagesEdits']],
    ['whisper-1', ['OpenAIAudioTranscriptions']],
    ['gpt-4o-mini-tts', ['OpenAIAudioSpeech']],
    ['gpt-5.4', ['OpenAIChatCompletions', 'OpenAIResponses']],
    ['gpt-5.4-codex', ['OpenAIResponses']],
    ['deepseek-chat', ['OpenAIChatCompletions']],
  ])('%s', (name, expected) => {
    expect(inferEndpoints(name).endpoint_types).toEqual(expected)
  })

  it('Claude 模型开放 Chat 端点并转换为 Messages', () => {
    expect(inferEndpoints('anthropic/claude-opus-4-5')).toEqual({
      endpoint_types: ['AnthropicMessages', 'OpenAIChatCompletions'],
      protocol_map: { OpenAIChatCompletions: 'AnthropicMessages' },
    })
  })
})

describe('buildModelChanges', () => {
  it('未修改时不提交', () => {
    expect(buildModelChanges([draftFromConfig(config)], [config])).toBeNull()
  })

  it('区分新增、更新与删除', () => {
    const second = { ...config, id: 8, channel_model: 'old' }
    const changes = buildModelChanges(
      [{ ...draftFromConfig(config), weight: 50 }, { ...draftFromConfig(second), removed: true }, newDraft('new', 80, ['new']), { ...newDraft('dropped', 1), removed: true }],
      [config, second],
    )
    expect(changes?.update_models).toMatchObject([{ id: 7, weight: 50 }])
    expect(changes?.delete_model_ids).toEqual([8])
    expect(changes?.add_models).toMatchObject([{ channel_model: 'new', model: 'new', weight: 80, status: 'active' }])
  })
})

it('新增时匹配已有统一模型，忽略大小写与厂商前缀', () => {
  expect(newDraft('OpenAI/GPT-4o', 1, ['gpt-4o']).model).toBe('gpt-4o')
})

it('匹配不到统一模型时留空，未选择前不能保存', () => {
  const draft = newDraft('unknown/x', 1, ['gpt-4o'])
  expect(draft.model).toBe('')
  expect(validateDrafts([draft])).toContain('选择统一模型')
  expect(validateDrafts([{ ...draft, model: 'gpt-4o' }])).toBe('')
  expect(validateDrafts([{ ...draft, removed: true }])).toBe('')
})

it('校验重复与缺少端点', () => {
  const draft = newDraft('a', 1, ['a'])
  expect(validateDrafts([draft, draft])).toContain('重复')
  expect(validateDrafts([{ ...draft, endpoint_types: [] }])).toContain('端点')
  expect(validateDrafts([draft, { ...draft, removed: true }])).toBe('')
})

it('解析密钥输入', () => {
  expect(parseKeyLines(' sk-1 \n\nsk-2,sk-1')).toEqual(['sk-1', 'sk-2'])
})
