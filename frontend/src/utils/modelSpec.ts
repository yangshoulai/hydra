import type { ModelCapability, ModelSpec } from '@/types/model'

export interface CapabilityDef {
  key: ModelCapability
  label: string
  short: string
}

/** 能力定义：label 用于筛选与表单，short 用于表格内的紧凑标签 */
export const CAPABILITIES: CapabilityDef[] = [
  { key: 'reasoning', label: '推理', short: '推理' },
  { key: 'tool_call', label: '工具调用', short: '工具' },
  { key: 'vision', label: '视觉输入', short: '视觉' },
  { key: 'structured_output', label: '结构化输出', short: '结构化' },
  { key: 'attachment', label: '附件输入', short: '附件' },
  { key: 'image_output', label: '图像输出', short: '生图' },
  { key: 'open_weights', label: '开放权重', short: '开源' },
]

export const CAPABILITY_OPTIONS = CAPABILITIES.map((item) => ({ label: item.label, value: item.key }))

export const MODALITY_OPTIONS = [
  { label: '文本', value: 'text' },
  { label: '图像', value: 'image' },
  { label: '音频', value: 'audio' },
  { label: '视频', value: 'video' },
  { label: 'PDF', value: 'pdf' },
]

export function hasCapability(spec: Partial<ModelSpec>, key: ModelCapability): boolean {
  switch (key) {
    case 'vision':
      return (spec.input_modalities ?? []).includes('image')
    case 'image_output':
      return (spec.output_modalities ?? []).includes('image')
    default:
      return Boolean(spec[key])
  }
}

export function capabilitiesOf(spec: Partial<ModelSpec>): CapabilityDef[] {
  return CAPABILITIES.filter((item) => hasCapability(spec, item.key))
}

/** 128000 -> 128K，1048576 -> 1M */
export function formatTokenCount(value: number | null | undefined): string {
  if (!value || value <= 0) return ''
  if (value >= 1_000_000) {
    const m = value / 1_000_000
    return `${Number.isInteger(m) ? m : m.toFixed(m >= 10 ? 0 : 1).replace(/\.0$/, '')}M`
  }
  if (value >= 1000) {
    return `${Math.round(value / 1000)}K`
  }
  return String(value)
}

/** 美元 / 百万 Token */
export function formatPrice(value: number | null | undefined): string {
  if (value === null || value === undefined) return ''
  if (value === 0) return '免费'
  if (value < 0.01) return `$${value.toFixed(4).replace(/0+$/, '')}`
  return `$${Number(value.toFixed(2))}`
}

export function vendorLogoURL(vendor: string): string {
  return `https://models.dev/logos/${encodeURIComponent(vendor)}.svg`
}

export function emptyModelSpec(): ModelSpec {
  return {
    display_name: '',
    family: '',
    reasoning: false,
    tool_call: false,
    structured_output: false,
    attachment: false,
    open_weights: false,
    input_modalities: ['text'],
    output_modalities: ['text'],
    context_window: 0,
    max_output: 0,
    input_price: null,
    output_price: null,
    cache_read_price: null,
    cache_write_price: null,
    knowledge: '',
    release_date: '',
  }
}

export function pickModelSpec(source: Partial<ModelSpec>): ModelSpec {
  const base = emptyModelSpec()
  return {
    display_name: source.display_name ?? base.display_name,
    family: source.family ?? base.family,
    reasoning: source.reasoning ?? false,
    tool_call: source.tool_call ?? false,
    structured_output: source.structured_output ?? false,
    attachment: source.attachment ?? false,
    open_weights: source.open_weights ?? false,
    input_modalities: [...(source.input_modalities ?? base.input_modalities)],
    output_modalities: [...(source.output_modalities ?? base.output_modalities)],
    context_window: source.context_window ?? 0,
    max_output: source.max_output ?? 0,
    input_price: source.input_price ?? null,
    output_price: source.output_price ?? null,
    cache_read_price: source.cache_read_price ?? null,
    cache_write_price: source.cache_write_price ?? null,
    knowledge: source.knowledge ?? '',
    release_date: source.release_date ?? '',
  }
}
