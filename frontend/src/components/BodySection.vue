<template>
  <section class="payload" :class="{ 'payload--open': expanded }">
    <header class="payload__head" role="button" tabindex="0" @click="expanded = !expanded" @keydown.enter.prevent="expanded = !expanded">
      <n-icon class="payload__chevron" :class="{ 'payload__chevron--open': expanded }"><ChevronForwardOutline /></n-icon>
      <span class="payload__title">{{ title }}</span>
      <span class="payload__meta">{{ sizeLabel }}</span>
      <span v-if="prettyJSON" class="payload__meta">JSON</span>
      <span v-if="headerEntries.length" class="payload__meta">{{ headerEntries.length }} 个头部字段</span>
      <div class="payload__actions" @click.stop>
        <n-button v-if="showCurl" size="tiny" quaternary @click="copyCurl">
          <template #icon><n-icon><TerminalOutline /></n-icon></template>
          复制 curl
        </n-button>
        <n-button v-if="body" size="tiny" quaternary @click="copyBody">
          <template #icon><n-icon><CopyOutline /></n-icon></template>
          复制正文
        </n-button>
        <n-button v-if="!bodyAvailableInFile && (body || headersJson)" size="tiny" quaternary @click="downloadAll">
          <template #icon><n-icon><DownloadOutline /></n-icon></template>
          下载
        </n-button>
      </div>
    </header>

    <div v-show="expanded" class="payload__body">
      <div v-if="url" class="payload__url">
        <span v-if="method" class="payload__method">{{ method }}</span>
        <span class="payload__url-text">{{ url }}</span>
      </div>

      <dl v-if="headerEntries.length > 0" class="payload__headers">
        <template v-for="[key, values] in headerEntries" :key="key">
          <dt>{{ key }}</dt>
          <dd>{{ values.join(', ') }}</dd>
        </template>
      </dl>

      <pre v-if="body" class="payload__pre">{{ prettyBody }}</pre>
      <p v-else class="payload__empty">{{ emptyBodyDescription }}</p>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { NButton, NIcon, useMessage } from 'naive-ui'
import { ChevronForwardOutline, CopyOutline, DownloadOutline, TerminalOutline } from '@vicons/ionicons5'

const props = withDefaults(
  defineProps<{
    title: string
    method?: string
    url?: string
    headersJson?: string
    body?: string
    bodySize?: number
    showCurl?: boolean
    filenamePrefix?: string
    defaultClosed?: boolean
    bodyAvailableInFile?: boolean
  }>(),
  {
    method: '',
    url: '',
    headersJson: '',
    body: '',
    bodySize: 0,
    showCurl: false,
    filenamePrefix: 'body',
    defaultClosed: false,
    bodyAvailableInFile: false,
  },
)

const message = useMessage()
const expanded = ref(!props.defaultClosed)

const parsedHeaders = computed<Record<string, string[]> | null>(() => {
  if (!props.headersJson) return null
  try {
    return JSON.parse(props.headersJson) as Record<string, string[]>
  } catch {
    return null
  }
})

const headerEntries = computed<Array<[string, string[]]>>(() => {
  if (!parsedHeaders.value) return []
  return Object.entries(parsedHeaders.value).sort(([a], [b]) => a.localeCompare(b))
})

// 尝试把 body 按 JSON 美化
const prettyResult = computed<{ text: string; isJSON: boolean }>(() => {
  if (!props.body) return { text: '', isJSON: false }
  const trimmed = props.body.trim()
  if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) {
    return { text: props.body, isJSON: false }
  }
  try {
    return { text: JSON.stringify(JSON.parse(trimmed), null, 2), isJSON: true }
  } catch {
    return { text: props.body, isJSON: false }
  }
})

const prettyBody = computed(() => prettyResult.value.text)
const prettyJSON = computed(() => prettyResult.value.isJSON)

const sizeLabel = computed(() => {
  const size = props.bodySize || props.body?.length || 0
  if (size < 1024) return `${size} B`
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`
  return `${(size / 1024 / 1024).toFixed(2)} MB`
})

const emptyBodyDescription = computed(() => {
  if (props.bodyAvailableInFile) return '正文未存入数据库，请下载调用日志查看'
  if (props.bodySize) return '正文未记录，开启「记录调用日志」后可查看'
  return '无正文'
})

function downloadAll() {
  const headersText = props.headersJson ? `# Headers\n${props.headersJson}\n\n` : ''
  const bodyText = props.body || ''
  const content = `${headersText}${bodyText ? '# Body\n' + bodyText : ''}`
  if (!content) {
    message.info('内容为空，无需下载')
    return
  }
  const blob = new Blob([content], { type: 'text/plain;charset=utf-8' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = `${props.filenamePrefix}.${prettyJSON.value ? 'json' : 'txt'}`
  a.click()
  URL.revokeObjectURL(a.href)
}

function copyBody() {
  navigator.clipboard.writeText(prettyBody.value).then(
    () => message.success('已复制正文'),
    () => message.error('复制失败'),
  )
}

function copyCurl() {
  if (!props.url) {
    message.warning('未记录请求 URL')
    return
  }
  const headerLines = parsedHeaders.value
    ? Object.entries(parsedHeaders.value)
        .flatMap(([k, vs]) => vs.map((v) => `  -H '${escapeSingleQuote(`${k}: ${v}`)}'`))
        .join(' \\\n')
    : ''
  const lines: string[] = [`curl -X ${props.method || 'GET'} '${props.url}'`]
  if (headerLines) lines.push(headerLines)
  if (props.body) lines.push(`  --data-raw '${escapeSingleQuote(props.body)}'`)
  navigator.clipboard.writeText(lines.join(' \\\n')).then(
    () => message.success('已复制 curl，敏感头已脱敏为 *** 需手工替换'),
    () => message.error('复制失败'),
  )
}

function escapeSingleQuote(s: string): string {
  return s.replace(/'/g, "'\\''")
}
</script>

<style scoped>
.payload {
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-md);
  background: #fff;
  overflow: hidden;
}

.payload + .payload {
  margin-top: 10px;
}

.payload__head {
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 40px;
  padding: 6px 8px 6px 12px;
  cursor: pointer;
  user-select: none;
}

.payload__head:hover {
  background: var(--hydra-bg-soft);
}

.payload--open .payload__head {
  border-bottom: 1px solid var(--hydra-border);
  background: var(--hydra-bg-subtle);
}

.payload__chevron {
  font-size: 13px;
  color: var(--hydra-text-tertiary);
  transition: transform 0.15s ease;
}

.payload__chevron--open {
  transform: rotate(90deg);
}

.payload__title {
  font-size: 13px;
  font-weight: 650;
}

.payload__meta {
  font-size: 11px;
  color: var(--hydra-text-tertiary);
  padding: 1px 7px;
  border-radius: 999px;
  background: #f0f0f0;
}

.payload__actions {
  margin-left: auto;
  display: flex;
  gap: 2px;
}

.payload__body {
  padding: 12px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.payload__url {
  display: flex;
  gap: 8px;
  align-items: baseline;
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px;
  word-break: break-all;
}

.payload__method {
  flex: 0 0 auto;
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--hydra-text);
  color: #fff;
  font-size: 11px;
  font-weight: 650;
}

.payload__headers {
  display: grid;
  grid-template-columns: minmax(140px, 220px) 1fr;
  margin: 0;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-sm);
  overflow: hidden;
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px;
}

.payload__headers dt,
.payload__headers dd {
  margin: 0;
  padding: 6px 10px;
  border-bottom: 1px solid #efefef;
  min-width: 0;
}

.payload__headers dt {
  color: var(--hydra-text-tertiary);
  background: var(--hydra-bg-soft);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.payload__headers dd {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.payload__headers dt:nth-last-of-type(1),
.payload__headers dd:nth-last-of-type(1) {
  border-bottom: none;
}

.payload__pre {
  margin: 0;
  padding: 12px 14px;
  max-height: 480px;
  overflow: auto;
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-sm);
  background: var(--hydra-bg-soft);
  font-family: "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.payload__empty {
  margin: 0;
  padding: 14px;
  border: 1px dashed var(--hydra-border);
  border-radius: var(--hydra-radius-sm);
  text-align: center;
  font-size: 12px;
  color: var(--hydra-text-tertiary);
}
</style>
