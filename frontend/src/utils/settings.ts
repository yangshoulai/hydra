/**
 * 系统设置的字段定义：页面渲染、默认值、范围校验与提交内容都以此为准。
 * 新增配置项时只需要在这里补一条（后端会拒绝未知的配置键）。
 */

export type SettingValue = string | number | boolean | null
export type SettingsForm = Record<string, SettingValue>

export interface SettingField {
  key: string
  label: string
  hint: string
  type: 'switch' | 'number' | 'text' | 'password' | 'textarea' | 'select'
  default: string | number | boolean
  min?: number
  max?: number
  unit?: string
  /** 界面数值 × scale = 存储数值，例如 MB → 字节 */
  scale?: number
  placeholder?: string
  options?: Array<{ label: string; value: string }>
  /** 该开关关闭时禁用本字段 */
  dependsOn?: string
  /** 打开开关前需要用户确认的说明 */
  confirm?: string[]
}

export interface SettingGroup {
  title: string
  fields: SettingField[]
}

export type SettingsTab = 'gateway' | 'logs' | 'notification' | 'test' | 'diagnosis' | 'system'

export const SETTINGS_TABS: Array<{ name: SettingsTab; label: string }> = [
  { name: 'gateway', label: '网关' },
  { name: 'logs', label: '日志与监控' },
  { name: 'notification', label: '通知' },
  { name: 'test', label: '模型测试' },
  { name: 'diagnosis', label: '诊断与接入' },
  { name: 'system', label: '系统与备份' },
]

const MB = 1024 * 1024

export const SETTING_GROUPS: Partial<Record<SettingsTab, SettingGroup[]>> = {
  gateway: [
    {
      title: '重试与熔断',
      fields: [
        { key: 'proxy_max_retry', label: '最多尝试的路由数', hint: '一次请求最多调用几个上游路由（含首次）。0 表示失败后不重试。', type: 'number', default: 3, min: 0, max: 10 },
        { key: 'circuit_breaker_failure_threshold', label: '熔断失败阈值', hint: '密钥或渠道模型连续失败达到次数后暂停使用。', type: 'number', default: 3, min: 1, max: 100, unit: '次' },
        { key: 'circuit_breaker_cooling_duration', label: '熔断冷却时长', hint: '暂停后经过这段时间再尝试恢复。', type: 'number', default: 300, min: 10, max: 86400, unit: '秒' },
      ],
    },
    {
      title: '会话粘滞',
      fields: [
        { key: 'proxy_session_affinity_enabled', label: '启用会话粘滞', hint: '同一会话复用相同渠道和密钥，提高提示词缓存命中率。识别不到会话标识时按访问令牌绑定；原路由不可用时自动切换。', type: 'switch', default: false },
        { key: 'proxy_session_affinity_ttl', label: '会话空闲有效期', hint: '空闲超过此时长后重新选路，每次请求都会刷新。', type: 'number', default: 1800, min: 60, max: 86400, unit: '秒', dependsOn: 'proxy_session_affinity_enabled' },
      ],
    },
    {
      title: '超时与保活',
      fields: [
        { key: 'proxy_upstream_header_timeout', label: '等待上游响应超时', hint: '上游迟迟不开始响应时换路由重试。不影响正在输出的流；0 表示不限制。', type: 'number', default: 60, min: 0, max: 3600, unit: '秒' },
        { key: 'proxy_stream_idle_timeout', label: '流式空闲超时', hint: '流式响应持续没有新数据时终止；0 表示不限制。', type: 'number', default: 120, min: 0, max: 3600, unit: '秒' },
        { key: 'proxy_total_timeout', label: '请求总时长上限', hint: '包含所有重试和流式输出的总耗时。长回复会被截断，建议保持 0（不限制）。', type: 'number', default: 0, min: 0, max: 3600, unit: '秒' },
        { key: 'proxy_keepalive_interval', label: '流式保活间隔', hint: '上游暂无数据时向客户端发送注释帧，避免中间代理断开连接；0 表示关闭。', type: 'number', default: 15, min: 0, max: 120, unit: '秒' },
        {
          key: 'proxy_non_stream_keepalive_enabled',
          label: '非流式保活',
          hint: '等待超过 80 秒后开始写出空白心跳，避免 CDN 等中间代理超时断开。',
          type: 'switch',
          default: false,
          confirm: ['首个心跳写出后，HTTP 状态码固定为 200。', '之后上游失败时只能在响应正文中返回错误，部分客户端 SDK 可能无法识别。'],
        },
      ],
    },
    {
      title: '流量限制',
      fields: [
        { key: 'proxy_rate_limit_enabled', label: '启用限流', hint: '按全局和单个访问令牌限制请求速率，允许短时达到两倍。令牌的 RPM / TPM 配额不受此开关影响。', type: 'switch', default: true },
        { key: 'proxy_rate_limit_global_rps', label: '全局速率', hint: '所有请求共享；0 表示不限制。', type: 'number', default: 300, min: 0, max: 100000, unit: '次/秒', dependsOn: 'proxy_rate_limit_enabled' },
        { key: 'proxy_rate_limit_token_rps', label: '单令牌速率', hint: '每个访问令牌独立计算；0 表示不限制。', type: 'number', default: 60, min: 0, max: 100000, unit: '次/秒', dependsOn: 'proxy_rate_limit_enabled' },
        { key: 'proxy_max_body_bytes', label: '请求体上限', hint: '超出时返回 413；0 表示不限制。', type: 'number', default: 50 * MB, min: 0, max: 1024, unit: 'MB', scale: MB },
        { key: 'proxy_max_response_bytes', label: '非流式响应上限', hint: '避免异常上游耗尽内存；0 表示不限制。', type: 'number', default: 50 * MB, min: 0, max: 1024, unit: 'MB', scale: MB },
      ],
    },
    {
      title: '上游网络',
      fields: [
        { key: 'proxy_network_url', label: '系统代理地址', hint: '仅对启用了「使用系统代理」的渠道生效，支持 HTTP / HTTPS / SOCKS5。', type: 'text', default: '', placeholder: '例如 socks5://127.0.0.1:1080' },
      ],
    },
  ],
  logs: [
    {
      title: '日志',
      fields: [
        {
          key: 'log_debug_enabled',
          label: '记录调用日志',
          hint: '保存客户端与上游的完整报文，可在请求详情中下载和重放。',
          type: 'switch',
          default: false,
          confirm: ['会记录完整的请求与响应正文，可能包含敏感信息。', '日志量较大，建议只在排查问题时临时开启。'],
        },
        { key: 'log_retention_days', label: '日志保留天数', hint: '过期的请求记录和调用日志自动清理，用量统计不受影响。', type: 'number', default: 30, min: 1, max: 3650, unit: '天' },
        { key: 'log_format', label: '运行日志格式', hint: '接入 Loki、ELK 等日志平台时选择 JSON。', type: 'select', default: 'text', options: [{ label: '文本', value: 'text' }, { label: 'JSON', value: 'json' }] },
      ],
    },
    {
      title: '监控指标',
      fields: [
        { key: 'metrics_enabled', label: 'Prometheus 指标', hint: '在服务端口提供 /metrics；关闭时返回 404。', type: 'switch', default: false },
        { key: 'metrics_token', label: '指标访问令牌', hint: '抓取时需携带 Authorization: Bearer <令牌>；留空则不校验，仅建议在内网使用。', type: 'password', default: '', placeholder: '留空则不校验', dependsOn: 'metrics_enabled' },
      ],
    },
  ],
  test: [
    {
      title: '默认测试参数',
      fields: [
        { key: 'model_test_prompt', label: '默认提示词', hint: '渠道模型单独设置了测试提示词时优先使用后者。', type: 'textarea', default: 'Hi', placeholder: '例如：Hi' },
        { key: 'model_test_user_agent', label: '默认 User-Agent', hint: '用于模型测试、模型同步和恢复探测；启用请求头档案的渠道也用它补充缺失的 User-Agent。', type: 'textarea', default: '', placeholder: '例如：Mozilla/5.0 ...' },
      ],
    },
  ],
  system: [
    {
      title: '服务',
      fields: [{ key: 'server_port', label: '服务端口', hint: '保存后服务自动重启，约 1 秒不可用；之后需用新端口访问。', type: 'number', default: 8080, min: 1, max: 65535 }],
    },
  ],
}

/** 由专用面板编辑的配置项 */
export const NOTIFICATION_FIELDS: SettingField[] = [
  { key: 'notification_enabled', label: '启用通知', hint: '', type: 'switch', default: false },
  { key: 'notification_channel', label: '通知渠道', hint: '', type: 'select', default: 'telegram' },
  { key: 'notification_events', label: '通知事件', hint: '', type: 'text', default: '[]' },
  { key: 'notification_telegram_bot_token', label: 'Telegram Bot Token', hint: '', type: 'password', default: '' },
  { key: 'notification_telegram_chat_id', label: 'Telegram Chat ID', hint: '', type: 'text', default: '' },
  { key: 'notification_webhook_url', label: 'Webhook 地址', hint: '', type: 'text', default: '' },
  { key: 'notification_webhook_format', label: 'Webhook 格式', hint: '', type: 'text', default: 'generic' },
  { key: 'notification_webhook_secret', label: 'Webhook 签名密钥', hint: '', type: 'password', default: '' },
]

export const HEADER_PROFILES_KEY = 'model_test_client_header_profiles'

const FIELDS: Array<{ tab: SettingsTab; field: SettingField }> = [
  ...Object.entries(SETTING_GROUPS).flatMap(([tab, groups]) =>
    (groups || []).flatMap((group) => group.fields.map((field) => ({ tab: tab as SettingsTab, field }))),
  ),
  ...NOTIFICATION_FIELDS.map((field) => ({ tab: 'notification' as const, field })),
]

export function settingTab(key: string): SettingsTab {
  if (key === HEADER_PROFILES_KEY) return 'test'
  return FIELDS.find((item) => item.field.key === key)?.tab ?? 'gateway'
}

function decode(field: SettingField, raw: string | undefined): SettingValue {
  const scale = field.scale ?? 1
  if (field.type === 'switch') return raw === undefined ? Boolean(field.default) : raw === 'true'
  if (field.type === 'number') {
    const value = raw === undefined || raw === '' ? Number(field.default) : Number(raw)
    return (Number.isFinite(value) ? value : Number(field.default)) / scale
  }
  return raw ?? String(field.default)
}

function encode(field: SettingField, value: SettingValue): string {
  if (field.type === 'number') return value === null ? '' : String(Math.round(Number(value) * (field.scale ?? 1)))
  return String(value ?? '').trim()
}

/** 接口返回的字符串配置 → 表单值，缺失的配置使用默认值 */
export function decodeSettings(raw: Record<string, string>): SettingsForm {
  return Object.fromEntries(FIELDS.map(({ field }) => [field.key, decode(field, raw[field.key])]))
}

/** 表单值 → 提交内容 */
export function encodeSettings(form: SettingsForm): Record<string, string> {
  return Object.fromEntries(FIELDS.map(({ field }) => [field.key, encode(field, form[field.key] ?? null)]))
}

/** 相对已保存内容的变更项 */
export function changedSettings(saved: Record<string, string>, draft: Record<string, string>): Record<string, string> {
  return Object.fromEntries(Object.entries(draft).filter(([key, value]) => saved[key] !== value))
}

/** 校验表单，返回第一个问题以及所在页签 */
export function validateSettings(form: SettingsForm): { tab: SettingsTab; message: string } | null {
  for (const { tab, field } of FIELDS) {
    const value = form[field.key]
    if (field.type !== 'number') continue
    const range = `${field.min}-${field.max}${field.unit ? ` ${field.unit}` : ''}`
    if (value === null || value === undefined || !Number.isFinite(Number(value))) return { tab, message: `请填写「${field.label}」（${range}）` }
    if (Number(value) < (field.min ?? -Infinity) || Number(value) > (field.max ?? Infinity)) {
      return { tab, message: `「${field.label}」应在 ${range} 之间` }
    }
  }
  if (form.notification_enabled) {
    if (!notificationChannelReady(form)) return { tab: 'notification', message: '启用通知前请先完成通知渠道配置' }
    if (parseNotificationEvents(form.notification_events).length === 0) return { tab: 'notification', message: '启用通知前请至少选择一个通知事件' }
  }
  return null
}

export function notificationChannelReady(form: SettingsForm): boolean {
  if (form.notification_channel === 'webhook') return /^https?:\/\//i.test(String(form.notification_webhook_url || '').trim())
  return Boolean(String(form.notification_telegram_bot_token || '').trim() && String(form.notification_telegram_chat_id || '').trim())
}

export const NOTIFICATION_EVENTS = [
  { value: 'circuit_breaker', label: '渠道或密钥熔断', description: '渠道模型或密钥进入冷却、密钥被停用' },
  { value: 'route_unavailable', label: '模型无可用路由', description: '同一模型与协议 10 分钟内只通知一次' },
  { value: 'key_balance_low', label: '密钥余额不足', description: '低于渠道设置的余额告警阈值' },
  { value: 'token_budget', label: '令牌预算告警', description: '周期费用达到预算的 80% 与 100%' },
  { value: 'recorder_dropped', label: '日志写入丢弃', description: '写入队列已满，日志或用量被丢弃' },
  { value: 'model_catalog_sync_failed', label: '模型库同步失败', description: '定时或手动同步 models.dev 失败' },
  { value: 'admin_login', label: '管理员登录', description: '包含来源 IP 与 User-Agent' },
  { value: 'admin_password_change', label: '管理员修改密码', description: '密码修改成功后通知' },
  { value: 'daily_summary', label: '每日用量摘要', description: '每天 09:03 发送前一天的统计' },
]

export function parseNotificationEvents(value: SettingValue | undefined): string[] {
  try {
    const parsed: unknown = JSON.parse(String(value || '[]'))
    if (!Array.isArray(parsed)) return []
    return NOTIFICATION_EVENTS.map((item) => item.value).filter((event) => parsed.includes(event))
  } catch {
    return []
  }
}
