<template>
  <n-drawer v-model:show="visible" :width="drawerWidth" placement="right" :mask-closable="true">
    <n-drawer-content :title="created ? '令牌已创建' : token ? '编辑访问令牌' : '新建访问令牌'" closable>
      <div v-if="created" class="token-created">
        <p class="token-created__name">{{ created.name }}</p>
        <n-input-group>
          <n-input :value="created.access_token" readonly aria-label="访问令牌" />
          <n-button type="primary" @click="copy(created.access_token)">复制</n-button>
        </n-input-group>
        <p class="form-hint">在客户端的 API Key 处填写。之后也可以在令牌列表中再次复制。</p>
      </div>

      <n-form v-else label-placement="top">
        <n-form-item label="名称">
          <n-input v-model:value="form.name" :maxlength="50" placeholder="用于区分用途，例如：生产客户端-A" />
        </n-form-item>
        <n-form-item label="可访问模型">
          <div class="form-stack">
            <n-select
              v-model:value="form.allowedModels"
              :options="modelOptions"
              filterable
              multiple
              clearable
              placeholder="留空则不限制模型"
            />
            <p class="form-hint">不配置时默认不限制模型。</p>
          </div>
        </n-form-item>
        <n-form-item label="过期时间">
          <n-date-picker
            v-model:value="form.expiresAt"
            type="datetime"
            clearable
            placeholder="留空则永不过期"
            style="width: 100%"
            :shortcuts="expiryShortcuts"
            :is-date-disabled="(value: number) => value < startOfToday()"
          />
        </n-form-item>
        <TokenLimitsFields v-model="form.limits" />
      </n-form>

      <template #footer>
        <n-space justify="end">
          <n-button @click="visible = false">{{ created ? '关闭' : '取消' }}</n-button>
          <n-button v-if="!created" type="primary" :loading="saving" @click="handleSave">{{ token ? '保存' : '创建' }}</n-button>
        </n-space>
      </template>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { NButton, NDatePicker, NDrawer, NDrawerContent, NForm, NFormItem, NInput, NInputGroup, NSelect, NSpace, useMessage, type SelectOption } from 'naive-ui'
import TokenLimitsFields from '@/components/token/TokenLimitsFields.vue'
import { tokensService, type CreateTokenResponse, type Token } from '@/services/tokensService'
import { toastApiError } from '@/utils/error'
import { emptyTokenLimits, pickTokenLimits } from '@/utils/tokenLimits'

const props = defineProps<{ token: Token | null; modelOptions: SelectOption[] }>()
const visible = defineModel<boolean>('show', { required: true })
const emit = defineEmits<{ saved: [] }>()

const message = useMessage()
const saving = ref(false)
const created = ref<CreateTokenResponse | null>(null)
const drawerWidth = Math.min(560, window.innerWidth * 0.95)
const form = reactive({ name: '', allowedModels: [] as string[], expiresAt: null as number | null, limits: emptyTokenLimits() })

watch(visible, (show) => {
  if (!show) return
  created.value = null
  form.name = props.token?.name ?? ''
  form.allowedModels = [...(props.token?.allowed_models ?? [])]
  form.expiresAt = props.token?.expires_at ? new Date(props.token.expires_at).getTime() : null
  form.limits = pickTokenLimits(props.token)
})

const DAY = 86400_000
const startOfToday = () => new Date().setHours(0, 0, 0, 0)
const expiryShortcuts = {
  '7 天后': () => Date.now() + 7 * DAY,
  '30 天后': () => Date.now() + 30 * DAY,
  '90 天后': () => Date.now() + 90 * DAY,
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    message.success('已复制')
  } catch {
    message.error('复制失败，请手动选择复制')
  }
}

async function handleSave() {
  const name = form.name.trim()
  if (!name) {
    message.error('请填写令牌名称')
    return
  }
  const original = props.token?.expires_at ? new Date(props.token.expires_at).getTime() : null
  const expiryChanged = form.expiresAt !== original
  if (expiryChanged && form.expiresAt !== null && form.expiresAt <= Date.now()) {
    message.error('过期时间必须晚于当前时间')
    return
  }
  const expiresAt = form.expiresAt === null ? '' : new Date(form.expiresAt).toISOString()

  saving.value = true
  try {
    if (props.token) {
      await tokensService.update(props.token.id, {
        name,
        allowed_models: form.allowedModels,
        limits: form.limits,
        // 未改动时不提交，已过期的令牌仍可修改其它内容
        ...(expiryChanged ? { expires_at: expiresAt } : {}),
      })
      message.success('令牌已更新')
      visible.value = false
    } else {
      created.value = await tokensService.createToken({ name, allowed_models: form.allowedModels, expires_at: expiresAt, ...form.limits })
    }
    emit('saved')
  } catch (err) {
    toastApiError(err, props.token ? '更新令牌失败' : '创建令牌失败')
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.token-created__name {
  margin: 0 0 10px;
  font-size: 14px;
  font-weight: 650;
}
</style>
