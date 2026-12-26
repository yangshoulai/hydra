/**
 * 统一模型与模型库相关类型定义
 */

/** 模型元数据：能力、模态、上下文限制与价格（美元 / 百万 Token） */
export interface ModelSpec {
  display_name: string
  family: string
  reasoning: boolean
  tool_call: boolean
  structured_output: boolean
  attachment: boolean
  open_weights: boolean
  input_modalities: string[]
  output_modalities: string[]
  context_window: number
  max_output: number
  input_price: number | null
  output_price: number | null
  cache_read_price: number | null
  cache_write_price: number | null
  knowledge: string
  release_date: string
}

export type ModelSource = 'manual' | 'catalog'

export interface Model extends ModelSpec {
  id: number
  name: string
  vendor: string
  remark: string
  source: ModelSource
  catalog_id: string | null
  auto_sync: boolean
  synced_at: string | null
  created_at: string
  updated_at: string
  /** 关联渠道数，含已停用（由后端列表接口聚合返回） */
  channel_count?: number
  /** 渠道与模型配置均启用的渠道数 */
  active_channel_count?: number
  /** 当前是否可被调用，即是否出现在 /v1/models（由后端列表接口返回） */
  available?: boolean
}

export interface SaveModelRequest extends Partial<ModelSpec> {
  name: string
  vendor?: string
  remark?: string
  catalog_id?: string | null
  auto_sync?: boolean
}

export type ModelCapability =
  | 'reasoning'
  | 'tool_call'
  | 'structured_output'
  | 'attachment'
  | 'vision'
  | 'image_output'
  | 'open_weights'

export interface ModelListParams {
  page?: number
  page_size?: number
  name?: string
  vendor?: string | null
  capability?: ModelCapability | null
  source?: ModelSource | null
  sort_by?: 'id' | 'name' | 'vendor' | 'context_window' | 'input_price' | 'output_price' | 'created_at'
  sort_order?: 'asc' | 'desc'
}

export interface ModelListResponse {
  total: number
  page: number
  page_size: number
  items: Model[]
}

export interface ModelStats {
  total: number
  linked: number
  auto_sync: number
  routable: number
}

export interface VendorOption {
  vendor: string
  vendor_name: string
  model_count: number
  catalog_count: number
}

export interface CatalogEntry extends ModelSpec {
  /** 规范 ID，形如 anthropic/claude-opus-4-5 */
  id: string
  vendor: string
  vendor_name: string
  model_id: string
  description: string
  status: '' | 'beta' | 'alpha' | 'deprecated'
  last_updated: string
  synced_at: string
  imported: boolean
}

export interface CatalogListParams {
  page?: number
  page_size?: number
  keyword?: string
  vendor?: string | null
  capability?: ModelCapability | null
  include_deprecated?: boolean
}

export interface CatalogListResponse {
  total: number
  page: number
  page_size: number
  items: CatalogEntry[]
}

export interface CatalogSyncResult {
  trigger: 'manual' | 'auto'
  started_at: string
  finished_at: string
  catalog_total: number
  catalog_removed: number
  models_linked: number
  models_updated: number
}

export interface CatalogStatus {
  source_url: string
  auto_sync: boolean
  total: number
  last_synced_at: string | null
  next_sync_at: string | null
  running: boolean
  last_result: CatalogSyncResult | null
  last_error: string
  last_error_at: string | null
}

export interface CatalogSettings {
  auto_sync: boolean
  source_url: string
}

export interface ImportModelsResult {
  created: Model[]
  skipped: string[]
}
