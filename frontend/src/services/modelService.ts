/**
 * 统一模型与模型库 API 客户端
 */

import { apiClient } from './api'
import type {
  CatalogListParams,
  CatalogListResponse,
  CatalogSettings,
  CatalogStatus,
  CatalogSyncResult,
  ImportModelsResult,
  Model,
  ModelListParams,
  ModelListResponse,
  ModelStats,
  SaveModelRequest,
  VendorOption,
} from '@/types/model'

export const modelApi = {
  /**
   * 获取模型列表（分页，支持过滤和排序）
   */
  async list(params?: ModelListParams): Promise<ModelListResponse> {
    const response = await apiClient.get<Partial<ModelListResponse>>('/admin/api/models', { params })
    const data = response.data ?? {}

    return {
      total: typeof data.total === 'number' ? data.total : 0,
      page: typeof data.page === 'number' ? data.page : (params?.page ?? 1),
      page_size: typeof data.page_size === 'number' ? data.page_size : (params?.page_size ?? 20),
      items: Array.isArray(data.items) ? data.items : [],
    }
  },

  async get(id: number): Promise<Model> {
    const response = await apiClient.get<Model>(`/admin/api/models/${id}`)
    return response.data
  },

  async create(data: SaveModelRequest): Promise<Model> {
    const response = await apiClient.post<Model>('/admin/api/models', data)
    return response.data
  },

  async update(id: number, data: SaveModelRequest): Promise<Model> {
    const response = await apiClient.put<Model>(`/admin/api/models/${id}`, data)
    return response.data
  },

  async delete(id: number): Promise<void> {
    await apiClient.delete(`/admin/api/models/${id}`)
  },

  async stats(): Promise<ModelStats> {
    const response = await apiClient.get<ModelStats>('/admin/api/models/stats')
    return response.data
  },

  /** 厂商列表：模型库厂商 + 已使用的自定义厂商 */
  async vendors(): Promise<VendorOption[]> {
    const response = await apiClient.get<VendorOption[] | null>('/admin/api/models/vendors')
    return Array.isArray(response.data) ? response.data : []
  },

  /** 从模型库导入模型 */
  async importFromCatalog(catalogIds: string[], autoSync = true): Promise<ImportModelsResult> {
    const response = await apiClient.post<ImportModelsResult>('/admin/api/models/import', {
      catalog_ids: catalogIds,
      auto_sync: autoSync,
    })
    return response.data
  },
}

export const catalogApi = {
  async list(params?: CatalogListParams): Promise<CatalogListResponse> {
    const response = await apiClient.get<Partial<CatalogListResponse>>('/admin/api/model-catalog', { params })
    const data = response.data ?? {}
    return {
      total: typeof data.total === 'number' ? data.total : 0,
      page: typeof data.page === 'number' ? data.page : (params?.page ?? 1),
      page_size: typeof data.page_size === 'number' ? data.page_size : (params?.page_size ?? 20),
      items: Array.isArray(data.items) ? data.items : [],
    }
  },

  async status(): Promise<CatalogStatus> {
    const response = await apiClient.get<CatalogStatus>('/admin/api/model-catalog/status')
    return response.data
  },

  /** 立即同步（拉取约 6MB 数据，放宽超时） */
  async sync(): Promise<CatalogSyncResult> {
    const response = await apiClient.post<CatalogSyncResult>('/admin/api/model-catalog/sync', null, { timeout: 120_000 })
    return response.data
  },

  async updateSettings(settings: CatalogSettings): Promise<CatalogStatus> {
    const response = await apiClient.put<CatalogStatus>('/admin/api/model-catalog/settings', settings)
    return response.data
  },
}

export type { SaveModelRequest }
