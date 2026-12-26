/**
 * 渠道管理 API 客户端
 */

import { apiClient } from './api'
import type {
  Channel,
  ChannelKey,
  ChannelModelConfig,
  ModelRelatedChannelInfo,
  CreateChannelRequest,
  UpdateChannelRequest,
  ChannelListResponse,
  ChannelListParams,
  AddChannelKeysResult,
  UpdateChannelKeyRequest,
  ChannelHealthCheckResult,
  ChannelKeyHealthResult,
  SyncResult,
  ApplySyncRequest,
  ApplySyncResponse,
  TestModelResponse,
  BalanceResult,
} from '../types/channel'

export interface TestModelOptions {
  channelModel: string
  model: string
  endpointType: string
  upstreamType?: string
  testPrompt?: string
  imageData?: string
  imageSize?: string
  imageQuality?: string
}

export const channelApi = {
  /**
   * 获取渠道列表
   */
  async list(params?: ChannelListParams): Promise<ChannelListResponse> {
    const response = await apiClient.get<ChannelListResponse>(
      '/admin/api/channels',
      { params }
    )
    return response.data
  },

  /**
   * 获取渠道详情
   */
  async get(id: number): Promise<Channel> {
    const response = await apiClient.get<Channel>(`/admin/api/channels/${id}`)
    return response.data
  },

  /**
   * 创建渠道
   */
  async create(data: CreateChannelRequest): Promise<Channel> {
    const response = await apiClient.post<Channel>('/admin/api/channels', data)
    return response.data
  },

  /**
   * 更新渠道
   */
  async update(id: number, data: UpdateChannelRequest): Promise<Channel> {
    const response = await apiClient.put<Channel>(`/admin/api/channels/${id}`, data)
    return response.data
  },

  /**
   * 删除渠道
   */
  async delete(id: number): Promise<void> {
    await apiClient.delete(`/admin/api/channels/${id}`)
  },

  /**
   * 添加一个或多个渠道密钥，渠道内已存在的自动跳过
   */
  async addKeys(channelId: number, values: string[], remark = ''): Promise<AddChannelKeysResult> {
    const response = await apiClient.post<AddChannelKeysResult>('/admin/api/channel-keys', {
      channel_id: channelId,
      channel_key_values: values,
      remark,
    })
    return response.data
  },

  /**
   * 删除渠道密钥
   */
  async deleteChannelKey(id: number): Promise<void> {
    await apiClient.delete(`/admin/api/channel-keys/${id}`)
  },

  /**
   * 修改渠道密钥的状态或备注
   */
  async updateKey(id: number, data: UpdateChannelKeyRequest): Promise<ChannelKey> {
    const response = await apiClient.patch<ChannelKey>(`/admin/api/channel-keys/${id}`, data)
    return response.data
  },

  /**
   * 测试渠道所有渠道密钥的健康状态
   */
  async testChannelKeys(channelId: number): Promise<ChannelHealthCheckResult> {
    const response = await apiClient.post<ChannelHealthCheckResult>(
      `/admin/api/channels/${channelId}/test-channel-keys`
    )
    return response.data
  },

  /**
   * 测试单个渠道密钥的健康状态
   */
  async testSingleChannelKey(channelKeyId: number): Promise<ChannelKeyHealthResult> {
    const response = await apiClient.post<ChannelKeyHealthResult>(
      `/admin/api/channel-keys/${channelKeyId}/test`
    )
    return response.data
  },

  /**
   * 同步渠道模型
   */
  async syncModels(channelId: number): Promise<SyncResult> {
    const response = await apiClient.post<SyncResult>(
      `/admin/api/channels/${channelId}/sync-models`,
      null,
      { timeout: 120_000 },
    )
    return response.data
  },

  /**
   * 更新模型配置
   */
  async updateModelConfig(
    id: number,
    data: Partial<ChannelModelConfig>
  ): Promise<ChannelModelConfig> {
    const response = await apiClient.put<ChannelModelConfig>(
      `/admin/api/channel-models/${id}`,
      data
    )
    return response.data
  },

  /**
   * 在一个事务内保存渠道的模型变更（新增 / 更新 / 删除）
   */
  async applySync(channelId: number, data: ApplySyncRequest): Promise<ApplySyncResponse> {
    const response = await apiClient.post<ApplySyncResponse>(
      `/admin/api/channels/${channelId}/apply-sync`,
      data
    )
    return response.data
  },

  /**
   * 测试单个模型；upstreamType 用于测试尚未保存的协议转换，空串表示不转换，不传则使用已保存的配置
   */
  async testModel(channelId: number, options: TestModelOptions): Promise<TestModelResponse> {
    const response = await apiClient.post<TestModelResponse>(
      `/admin/api/channels/${channelId}/test-model`,
      {
        channel_model: options.channelModel,
        model: options.model,
        endpoint_type: options.endpointType,
        upstream_type: options.upstreamType,
        test_prompt: options.testPrompt || '',
        image_data: options.imageData || '',
        image_size: options.imageSize || '',
        image_quality: options.imageQuality || '',
      },
      { timeout: 660_000 },
    )
    return response.data
  },

  /**
   * 获取模型关联的渠道列表
   */
  async getChannelsByModel(modelId: number): Promise<ModelRelatedChannelInfo[]> {
    const response = await apiClient.get<ModelRelatedChannelInfo[]>(`/admin/api/models/${modelId}/channels`)
    return response.data
  },

  /**
   * 克隆渠道（复制基础信息与模型配置，不含密钥；新渠道默认停用）
   */
  async clone(id: number, name: string): Promise<Channel> {
    const response = await apiClient.post<{ data: Channel }>(`/admin/api/channels/${id}/clone`, { name })
    return response.data.data
  },

  /**
   * 批量启用 / 停用 / 设置权重
   */
  async batch(ids: number[], action: 'enable' | 'disable' | 'set_weight', weight?: number): Promise<void> {
    await apiClient.post('/admin/api/channels/batch', { ids, action, weight })
  },

  /**
   * 批量删除密钥
   */
  async batchDeleteKeys(ids: number[]): Promise<void> {
    await apiClient.post('/admin/api/channel-keys/batch-delete', { ids })
  },

  /**
   * 立即查询渠道所有启用密钥的余额
   */
  async refreshBalance(channelId: number): Promise<BalanceResult[]> {
    const response = await apiClient.post<{ data: BalanceResult[] }>(`/admin/api/channels/${channelId}/balance/refresh`)
    return response.data.data
  }
}
