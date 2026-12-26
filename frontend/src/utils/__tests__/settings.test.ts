import { describe, expect, it } from 'vitest'
import { changedSettings, decodeSettings, encodeSettings, parseNotificationEvents, settingTab, validateSettings } from '@/utils/settings'
import { encodeHeaderProfiles, toHeaderProfileDrafts, validateHeaderProfiles } from '@/utils/modelTestClientHeaders'

describe('settings form', () => {
  it('round-trips stored values without phantom changes', () => {
    const saved = encodeSettings(decodeSettings({ proxy_max_body_bytes: '52428800', proxy_rate_limit_enabled: 'false', server_port: '9000', proxy_network_url: '' }))
    expect(saved.proxy_max_body_bytes).toBe('52428800')
    expect(saved.proxy_rate_limit_enabled).toBe('false')
    expect(changedSettings(saved, encodeSettings(decodeSettings(saved)))).toEqual({})
  })

  it('reports only changed keys and converts units back', () => {
    const saved = encodeSettings(decodeSettings({}))
    const form = decodeSettings(saved)
    form.proxy_max_body_bytes = 1.5
    form.metrics_enabled = true
    expect(changedSettings(saved, encodeSettings(form))).toEqual({ proxy_max_body_bytes: '1572864', metrics_enabled: 'true' })
  })

  it('validates ranges and notification prerequisites with the owning tab', () => {
    const form = decodeSettings({})
    expect(validateSettings(form)).toBeNull()
    expect(validateSettings({ ...form, log_retention_days: null })?.tab).toBe('logs')
    expect(validateSettings({ ...form, server_port: 70000 })?.tab).toBe('system')
    expect(validateSettings({ ...form, notification_enabled: true })?.message).toContain('通知渠道')
    const webhook = { ...form, notification_enabled: true, notification_channel: 'webhook', notification_webhook_url: 'https://example.com/hook' }
    expect(validateSettings(webhook)?.message).toContain('通知事件')
    expect(validateSettings({ ...webhook, notification_events: '["admin_login"]' })).toBeNull()
  })

  it('drops unknown notification events and locates tabs', () => {
    expect(parseNotificationEvents('["admin_login","legacy"]')).toEqual(['admin_login'])
    expect(parseNotificationEvents('oops')).toEqual([])
    expect(settingTab('metrics_token')).toBe('logs')
    expect(settingTab('model_test_client_header_profiles')).toBe('test')
  })
})

describe('header profile drafts', () => {
  it('round-trips and validates', () => {
    const raw = '[{"id":"a","name":"A","headers":{"X-Test":"1"}}]'
    const drafts = toHeaderProfileDrafts(raw)
    expect(encodeHeaderProfiles(drafts)).toBe(raw)
    expect(validateHeaderProfiles(drafts)).toBe('')
    drafts[0]!.headers.push({ uid: 99, name: 'x-test', value: '2' })
    expect(validateHeaderProfiles(drafts)).toContain('重复')
    drafts[0]!.headers[1]!.name = 'Authorization'
    expect(validateHeaderProfiles(drafts)).toContain('受保护')
  })
})
