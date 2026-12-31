import type { ApplySyncRequest, ChannelModelConfig, ModelConfigItem } from '@/types/channel'
import { cleanProtocolMap, sameProtocolMap } from '@/utils/protocolMap'

const CHAT = 'OpenAIChatCompletions'
const RESPONSES = 'OpenAIResponses'
const MESSAGES = 'AnthropicMessages'

/** 工作台中的一行模型配置，保存前只存在于页面 */
export interface ModelDraft extends ModelConfigItem {
  key: string
  id?: number
  /** 标记为移除，保存后才真正删除 */
  removed: boolean
}

export interface EndpointDefaults {
  endpoint_types: string[]
  protocol_map: Record<string, string>
}

/**
 * 按模型名推断端点类型，减少逐个配置。
 * Claude 模型同时开放 Chat 端点，由网关转换为上游的 Messages 协议。
 */
export function inferEndpoints(channelModel: string): EndpointDefaults {
  const name = channelModel.toLowerCase().split('/').pop() || ''
  const only = (...types: string[]): EndpointDefaults => ({ endpoint_types: types, protocol_map: {} })
  if (/rerank/.test(name)) return only('Rerank')
  if (/embed|^bge-|^e5-|^gte-/.test(name)) return only('OpenAIEmbeddings')
  if (/whisper|transcribe/.test(name)) return only('OpenAIAudioTranscriptions')
  if (/(^|-)tts/.test(name)) return only('OpenAIAudioSpeech')
  if (/^(gpt-image|chatgpt-image|dall-e-2)/.test(name)) return only('OpenAIImagesGenerations', 'OpenAIImagesEdits')
  if (/^dall-e|^flux|stable-diffusion|^sd3|seedream|^imagen|qwen-image/.test(name)) return only('OpenAIImagesGenerations')
  if (/claude/.test(name)) return { endpoint_types: [MESSAGES, CHAT], protocol_map: { [CHAT]: MESSAGES } }
  if (/codex/.test(name)) return only(RESPONSES)
  if (/^gpt-[5-9]|^o[1-9](-|$)/.test(name)) return only(CHAT, RESPONSES)
  return only(CHAT)
}

export function draftFromConfig(config: ChannelModelConfig): ModelDraft {
  return {
    key: `c${config.id}`,
    id: config.id,
    model: config.model,
    channel_model: config.channel_model,
    weight: config.weight,
    priority: config.priority ?? 0,
    status: config.status,
    endpoint_types: [...(config.endpoint_types || [CHAT])],
    protocol_map: { ...(config.protocol_map || {}) },
    test_prompt: config.test_prompt || '',
    remark: config.remark || '',
    removed: false,
  }
}

/** 按名称查找统一模型，忽略大小写，返回其原有写法 */
export function findUnifiedModel(name: string, unifiedModels: string[]): string | undefined {
  const target = name.trim().toLowerCase()
  return unifiedModels.find((item) => item.toLowerCase() === target)
}

/** 新增一行；匹配不到已有统一模型时留空，由用户选择，不擅自新建 */
export function newDraft(channelModel: string, weight: number, unifiedModels: string[] = []): ModelDraft {
  const bare = channelModel.split('/').pop() || channelModel
  return {
    key: `n${channelModel}`,
    model: findUnifiedModel(channelModel, unifiedModels) ?? findUnifiedModel(bare, unifiedModels) ?? '',
    channel_model: channelModel,
    weight,
    priority: 0,
    status: 'active',
    ...inferEndpoints(channelModel),
    test_prompt: '',
    remark: '',
    removed: false,
  }
}

function toItem(draft: ModelDraft): ModelConfigItem {
  return {
    model: draft.model.trim(),
    channel_model: draft.channel_model.trim(),
    weight: draft.weight,
    priority: draft.priority,
    status: draft.status,
    endpoint_types: draft.endpoint_types,
    protocol_map: cleanProtocolMap(draft.protocol_map, draft.endpoint_types),
    test_prompt: draft.test_prompt.trim(),
    remark: draft.remark.trim(),
  }
}

export function isDraftChanged(draft: ModelDraft, original?: ChannelModelConfig): boolean {
  if (!original) return true
  const next = toItem(draft)
  const prev = toItem(draftFromConfig(original))
  return (
    next.model !== prev.model ||
    next.channel_model !== prev.channel_model ||
    next.weight !== prev.weight ||
    next.priority !== prev.priority ||
    next.status !== prev.status ||
    next.test_prompt !== prev.test_prompt ||
    next.remark !== prev.remark ||
    [...next.endpoint_types].sort().join() !== [...prev.endpoint_types].sort().join() ||
    !sameProtocolMap(next.protocol_map, prev.protocol_map)
  )
}

/** 对比原配置，得到一次事务提交的变更；没有变更时返回 null */
export function buildModelChanges(drafts: ModelDraft[], originals: ChannelModelConfig[]): ApplySyncRequest | null {
  const byId = new Map(originals.map((item) => [item.id, item]))
  const request: ApplySyncRequest = { add_models: [], update_models: [], delete_model_ids: [], create_missing_models: true }
  for (const draft of drafts) {
    if (draft.removed) {
      if (draft.id) request.delete_model_ids.push(draft.id)
    } else if (!draft.id) {
      request.add_models.push(toItem(draft))
    } else if (isDraftChanged(draft, byId.get(draft.id))) {
      request.update_models.push({ id: draft.id, ...toItem(draft) })
    }
  }
  return request.add_models.length + request.update_models.length + request.delete_model_ids.length ? request : null
}

/** 返回第一条不合法配置的说明 */
export function validateDrafts(drafts: ModelDraft[]): string {
  const seen = new Set<string>()
  for (const draft of drafts) {
    if (draft.removed) continue
    const name = draft.channel_model.trim()
    if (!name) return '存在未填写上游模型名的配置'
    if (seen.has(name)) return `上游模型 ${name} 重复`
    seen.add(name)
    if (!draft.model.trim()) return `请为上游模型 ${name} 选择统一模型`
    if (!draft.endpoint_types.length) return `模型 ${name} 至少需要一个端点类型`
  }
  return ''
}

/** 解析多行密钥输入，去除空行与重复项 */
export function parseKeyLines(text: string): string[] {
  return [...new Set(text.split(/[\n,，]/).map((line) => line.trim()).filter(Boolean))]
}
