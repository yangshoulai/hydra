import { apiClient } from './api'

// Settings types
export interface SystemSettings {
  [key: string]: string
}

export interface ApplicationStatus {
  /** pending_restart：需要重启服务的设置正在应用 */
  state: 'applied' | 'pending_restart' | 'failed'
  error?: string
  listen_address?: string
}

export interface TestNotificationRequest {
  channel: 'telegram' | 'webhook'
  telegram_bot_token?: string
  telegram_chat_id?: string
  webhook_url?: string
  webhook_format?: string
  webhook_secret?: string
}

// Settings API client
class SettingsService {
  /** 读取全部设置与应用状态 */
  async load(): Promise<{ settings: SystemSettings; application: ApplicationStatus }> {
    const response = await apiClient.get('/admin/api/settings')
    return { settings: response.data.data, application: response.data.application || { state: 'applied' } }
  }

  async getAllSettings(): Promise<SystemSettings> {
    return (await this.load()).settings
  }

  /** 只提交变更项；expected 为修改前的值，与服务端不一致时拒绝保存 */
  async update(settings: SystemSettings, expected: SystemSettings): Promise<ApplicationStatus> {
    const response = await apiClient.put('/admin/api/settings', { settings, expected_settings: expected })
    return response.data.application || { state: 'applied' }
  }

  async restorePrevious(): Promise<void> {
    await apiClient.post('/admin/api/settings/restore')
  }

  // 测试通知渠道
  async testNotification(request: TestNotificationRequest): Promise<void> {
    await apiClient.post('/admin/api/settings/notifications/test', request)
  }
}

export const settingsService = new SettingsService()
