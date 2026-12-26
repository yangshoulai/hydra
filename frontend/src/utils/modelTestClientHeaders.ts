export interface ModelTestClientHeaderProfile {
  id: string
  name: string
  headers: Record<string, string>
}

export const DEFAULT_MODEL_TEST_CLIENT_HEADER_PROFILES = [
  {
    id: 'codex_cli',
    name: 'Codex CLI',
    headers: {},
  },
  {
    id: 'claude_code',
    name: 'Claude Code',
    headers: {},
  },
] satisfies ModelTestClientHeaderProfile[]

export const DEFAULT_MODEL_TEST_CLIENT_HEADER_PROFILES_JSON = JSON.stringify(
  DEFAULT_MODEL_TEST_CLIENT_HEADER_PROFILES,
  null,
  2,
)

export function parseModelTestClientHeaderProfiles(value?: string): ModelTestClientHeaderProfile[] {
  if (!value?.trim()) return []
  try {
    const parsed = JSON.parse(value)
    if (!Array.isArray(parsed)) return []
    return parsed
      .map((item) => ({
        id: typeof item?.id === 'string' ? item.id.trim() : '',
        name: typeof item?.name === 'string' ? item.name.trim() : '',
        headers: normalizeHeaders(item?.headers),
      }))
      .filter((item) => item.id && item.name)
  } catch {
    return []
  }
}

export function buildModelTestClientHeaderProfileOptions(
  profiles: ModelTestClientHeaderProfile[],
  defaultLabel = '默认（不附加客户端请求头）',
) {
  return [
    { label: defaultLabel, value: '' },
    ...profiles.map((profile) => ({
      label: `${profile.name}（${Object.keys(profile.headers).length} 个请求头）`,
      value: profile.id,
    })),
  ]
}

/** 编辑器中的档案草稿；uid 只用于列表渲染 */
export interface HeaderProfileDraft {
  uid: number
  id: string
  name: string
  headers: Array<{ uid: number; name: string; value: string }>
}

export const MAX_HEADER_PROFILES = 20
export const MAX_PROFILE_HEADERS = 30
const PROTECTED_HEADERS = ['authorization', 'x-api-key', 'x-goog-api-key', 'cookie', 'set-cookie', 'content-type', 'content-length', 'host']

let nextUID = 0
export function nextDraftUID(): number {
  return ++nextUID
}

export function toHeaderProfileDrafts(raw?: string): HeaderProfileDraft[] {
  return parseModelTestClientHeaderProfiles(raw).map((profile) => ({
    uid: nextDraftUID(),
    id: profile.id,
    name: profile.name,
    headers: Object.entries(profile.headers).map(([name, value]) => ({ uid: nextDraftUID(), name, value })),
  }))
}

export function encodeHeaderProfiles(drafts: HeaderProfileDraft[]): string {
  return JSON.stringify(
    drafts.map((draft) => ({
      id: draft.id.trim(),
      name: draft.name.trim(),
      headers: Object.fromEntries(draft.headers.map((header) => [header.name.trim(), header.value.trim()])),
    })),
  )
}

/** 校验档案，返回第一个问题；通过时返回空字符串 */
export function validateHeaderProfiles(drafts: HeaderProfileDraft[]): string {
  if (drafts.length > MAX_HEADER_PROFILES) return `最多支持 ${MAX_HEADER_PROFILES} 个请求头档案`
  const ids = new Set<string>()
  for (const draft of drafts) {
    const id = draft.id.trim()
    const name = draft.name.trim()
    if (!id || !name) return '请填写请求头档案的 ID 和名称'
    if (ids.has(id)) return `请求头档案 ID 重复：${id}`
    ids.add(id)
    if (draft.headers.length > MAX_PROFILE_HEADERS) return `档案「${name}」最多支持 ${MAX_PROFILE_HEADERS} 个请求头`
    const names = new Set<string>()
    for (const header of draft.headers) {
      const key = header.name.trim()
      if (!key) return `档案「${name}」存在空的请求头名称`
      if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(key)) return `请求头名称无效：${key}`
      if (PROTECTED_HEADERS.includes(key.toLowerCase())) return `不允许配置受保护请求头：${key}`
      if (names.has(key.toLowerCase())) return `档案「${name}」存在重复请求头：${key}`
      if (header.value.length > 2000 || /[\r\n]/.test(header.value)) return `请求头值无效：${key}`
      names.add(key.toLowerCase())
    }
  }
  return ''
}

function normalizeHeaders(value: unknown): Record<string, string> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return {}
  const result: Record<string, string> = {}
  Object.entries(value as Record<string, unknown>).forEach(([key, val]) => {
    if (!key.trim()) return
    result[key.trim()] = typeof val === 'string' ? val.trim() : String(val ?? '').trim()
  })
  return result
}
