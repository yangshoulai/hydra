<template>
  <section class="panel-card">
    <header class="panel-card__header"><h3 class="panel-card__title">客户端接入</h3></header>
    <div class="panel-card__body">
      <n-input-group>
        <n-input v-model:value="baseURL" placeholder="网关地址，例如 https://gateway.example.com/v1" />
        <n-button @click="copy(base)">复制地址</n-button>
      </n-input-group>
      <p class="form-hint">
        OpenAI 兼容客户端（含 Codex）填写上面的地址；Claude Code 的 ANTHROPIC_BASE_URL 使用去掉 /v1 的地址。示例中将访问令牌放在环境变量 HYDRA_API_KEY，并替换 YOUR_MODEL。
      </p>
      <div class="example-list">
        <article v-for="item in examples" :key="item.title" class="example">
          <header class="example__head">
            <strong>{{ item.title }}</strong>
            <n-button size="tiny" quaternary @click="copy(item.command)">复制</n-button>
          </header>
          <pre>{{ item.command }}</pre>
        </article>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { NButton, NInput, NInputGroup, useMessage } from 'naive-ui'

const props = defineProps<{ serverPort: number }>()
const STORAGE_KEY = 'hydra-client-base-url'
const message = useMessage()

// 开发模式下页面由 Vite 提供，接口在后端端口
const defaultURL = import.meta.env.DEV ? `${location.protocol}//${location.hostname}:${props.serverPort}/v1` : `${location.origin}/v1`
const baseURL = ref(localStorage.getItem(STORAGE_KEY) || defaultURL)
watch(baseURL, (value) => {
  const url = value.trim()
  if (url && url !== defaultURL) localStorage.setItem(STORAGE_KEY, url)
  else localStorage.removeItem(STORAGE_KEY)
})

const base = computed(() => baseURL.value.trim().replace(/\/+$/, ''))
const quote = (value: string) => `'${value.split("'").join("'\\''")}'`

function curl(path: string, auth: string[], body?: object): string {
  const lines = [`curl ${quote(base.value + path)}`, ...auth.map((line) => `-H ${line}`)]
  if (body) lines.push(`-H 'Content-Type: application/json'`, `-d ${quote(JSON.stringify(body))}`)
  return lines.join(' \\\n  ')
}

const examples = computed(() => {
  const bearer = ['"Authorization: Bearer $HYDRA_API_KEY"']
  const messages = [{ role: 'user', content: '你好' }]
  return [
    { title: '获取模型列表', command: curl('/models', bearer) },
    { title: 'Chat Completions', command: curl('/chat/completions', bearer, { model: 'YOUR_MODEL', messages, stream: true, stream_options: { include_usage: true } }) },
    { title: 'Responses（Codex）', command: curl('/responses', bearer, { model: 'YOUR_MODEL', input: '你好', stream: true }) },
    { title: 'Messages（Claude Code）', command: curl('/messages', ['"x-api-key: $HYDRA_API_KEY"', `'anthropic-version: 2023-06-01'`], { model: 'YOUR_MODEL', max_tokens: 1024, messages }) },
  ]
})

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    message.success('已复制')
  } catch {
    message.error('复制失败，请手动选择文本')
  }
}
</script>

<style scoped>
.example-list {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
  margin-top: 14px;
}

.example {
  border: 1px solid var(--hydra-border);
  border-radius: var(--hydra-radius-md);
  overflow: hidden;
}

.example__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 8px 6px 12px;
  border-bottom: 1px solid var(--hydra-border);
  background: var(--hydra-bg-soft);
  font-size: 12px;
}

.example pre {
  margin: 0;
  padding: 10px 12px;
  font: 12px/1.6 "JetBrains Mono", "SFMono-Regular", Menlo, monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

@media (max-width: 900px) {
  .example-list {
    grid-template-columns: 1fr;
  }
}
</style>
