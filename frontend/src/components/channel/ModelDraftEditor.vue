<template>
  <n-modal
    v-model:show="visible"
    preset="card"
    :title="bulkCount > 1 ? `批量设置端点 · ${bulkCount} 个模型` : `模型配置 · ${form.channel_model}`"
    style="width: min(600px, calc(100vw - 32px))"
  >
    <n-form label-placement="top" size="medium">
      <EndpointConfigFields v-model:endpoint-types="form.endpoint_types" v-model:protocol-map="form.protocol_map" />
      <template v-if="bulkCount <= 1">
        <n-form-item label="测试提示词">
          <n-input v-model:value="form.test_prompt" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" maxlength="4000" placeholder="留空使用系统设置中的默认提示词" />
        </n-form-item>
        <n-form-item label="备注">
          <n-input v-model:value="form.remark" maxlength="200" placeholder="可选，仅管理后台可见" />
        </n-form-item>
      </template>
    </n-form>
    <template #footer>
      <n-space justify="end">
        <n-button @click="visible = false">取消</n-button>
        <n-button type="primary" @click="apply">应用</n-button>
      </n-space>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { reactive, watch } from 'vue'
import { NButton, NForm, NFormItem, NInput, NModal, NSpace } from 'naive-ui'
import EndpointConfigFields from '@/components/channel/EndpointConfigFields.vue'
import { feedback } from '@/services/feedback'
import type { ModelDraft } from '@/utils/channelModels'

export type ModelDraftPatch = Pick<ModelDraft, 'endpoint_types' | 'protocol_map'> & Partial<Pick<ModelDraft, 'test_prompt' | 'remark'>>

const visible = defineModel<boolean>('show', { required: true })
const props = defineProps<{ draft: ModelDraft | null; bulkCount: number }>()
const emit = defineEmits<{ apply: [patch: ModelDraftPatch] }>()

const form = reactive({
  channel_model: '',
  endpoint_types: [] as string[],
  protocol_map: {} as Record<string, string>,
  test_prompt: '',
  remark: '',
})

watch(visible, (show) => {
  if (!show || !props.draft) return
  form.channel_model = props.draft.channel_model
  form.endpoint_types = [...props.draft.endpoint_types]
  form.protocol_map = { ...props.draft.protocol_map }
  form.test_prompt = props.draft.test_prompt
  form.remark = props.draft.remark
})

function apply() {
  if (!form.endpoint_types.length) {
    feedback.message?.error('请至少选择一个端点类型')
    return
  }
  const patch: ModelDraftPatch = { endpoint_types: [...form.endpoint_types], protocol_map: { ...form.protocol_map } }
  if (props.bulkCount <= 1) Object.assign(patch, { test_prompt: form.test_prompt, remark: form.remark })
  emit('apply', patch)
  visible.value = false
}
</script>
