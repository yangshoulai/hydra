<template>
  <ImageTestDialog
    v-if="imageTarget"
    v-model:show="showImageDialog"
    :initial-prompt="imageTarget.testPrompt || ''"
    :initial-text-prompt="imageTarget.testPrompt || ''"
    :initial-generation-prompt="imageTarget.testPrompt || GENERATION_PROMPT"
    :initial-edit-prompt="imageTarget.testPrompt || EDIT_PROMPT"
    :mode="imageMode"
    :endpoint-types="imageTarget.endpointTypes"
    @submit="handleImageSubmit"
  />
  <ModelTestResultDialog v-model:show="showResultDialog" :title="resultTitle" :items="resultItems" />
</template>

<script setup lang="ts">
import { computed, reactive, ref, shallowRef } from 'vue'
import ImageTestDialog from '@/components/ImageTestDialog.vue'
import ModelTestResultDialog from '@/components/ModelTestResultDialog.vue'
import { channelApi, type TestModelOptions } from '@/services/channelService'
import type { ModelTestResultItem } from '@/types/modelTest'
import { getErrorMessage } from '@/utils/error'
import { createModelTestResultItem } from '@/utils/modelTest'

/** 一条待测试的渠道模型；protocolMap 传入时按其测试未保存的协议转换 */
export interface TestTarget {
  key: string
  channelId: number
  channelName: string
  channelModel: string
  model: string
  endpointTypes: string[]
  protocolMap?: Record<string, string>
  testPrompt?: string
}

export type TestState = 'testing' | 'success' | 'error'

const GENERATION_PROMPT = '请生成一只戴着耳机的柯基'
const EDIT_PROMPT = '请将图片中的背景替换为星空，并保持主体不变'
const IMAGE_TYPES = ['OpenAIImagesGenerations', 'OpenAIImagesEdits']
const CONCURRENCY = 3

const states = reactive<Record<string, TestState>>({})
const results = reactive<Record<string, ModelTestResultItem[]>>({})
const imageTarget = shallowRef<TestTarget | null>(null)
const showImageDialog = ref(false)
const showResultDialog = ref(false)
const resultTitle = ref('')
const resultItems = ref<ModelTestResultItem[]>([])

const imageMode = computed(() => {
  const types = imageTarget.value?.endpointTypes || []
  if (types.includes(IMAGE_TYPES[0]!) && types.includes(IMAGE_TYPES[1]!)) return 'mixed'
  return types.includes(IMAGE_TYPES[0]!) ? 'generation' : 'edit'
})

async function execute(target: TestTarget, overrides?: (endpointType: string) => Partial<TestModelOptions>) {
  states[target.key] = 'testing'
  const items = await Promise.all(
    target.endpointTypes.map(async (endpointType) => {
      const base = {
        id: `${target.key}:${endpointType}`,
        channelName: target.channelName,
        modelName: target.model,
        channelModel: target.channelModel,
        endpointType,
      }
      try {
        const result = await channelApi.testModel(target.channelId, {
          channelModel: target.channelModel,
          model: target.model,
          endpointType,
          upstreamType: target.protocolMap ? (target.protocolMap[endpointType] ?? '') : undefined,
          testPrompt: target.testPrompt,
          ...overrides?.(endpointType),
        })
        return createModelTestResultItem({ ...base, result })
      } catch (err) {
        return createModelTestResultItem({ ...base, errorMessage: getErrorMessage(err, '测试失败') })
      }
    }),
  )
  results[target.key] = items
  states[target.key] = items.every((item) => item.success) ? 'success' : 'error'
}

/** 测试单个模型并展示结果；图片类模型先收集提示词与图片 */
async function test(target: TestTarget) {
  if (target.endpointTypes.some((type) => IMAGE_TYPES.includes(type))) {
    imageTarget.value = target
    showImageDialog.value = true
    return
  }
  await execute(target)
  showResult(target)
}

/** 批量测试，结果直接反映在表格中。返回跳过的图片类模型数量 */
async function testMany(targets: TestTarget[]): Promise<number> {
  const queue = targets.filter((target) => !target.endpointTypes.some((type) => IMAGE_TYPES.includes(type)))
  const skipped = targets.length - queue.length
  await Promise.all(
    Array.from({ length: CONCURRENCY }, async () => {
      for (let target = queue.shift(); target; target = queue.shift()) await execute(target)
    }),
  )
  return skipped
}

async function handleImageSubmit(payload: {
  textPrompt: string
  generationPrompt: string
  editPrompt: string
  imageData: string
  size: string
  quality: string
}) {
  const target = imageTarget.value
  if (!target) return
  showImageDialog.value = false
  await execute(target, (type) => {
    if (type === 'OpenAIImagesGenerations') {
      return { testPrompt: payload.generationPrompt, imageSize: payload.size, imageQuality: payload.quality }
    }
    if (type === 'OpenAIImagesEdits') {
      return { testPrompt: payload.editPrompt, imageData: payload.imageData, imageSize: payload.size, imageQuality: payload.quality }
    }
    return { testPrompt: payload.textPrompt }
  })
  showResult(target)
}

function showResult(target: Pick<TestTarget, 'key' | 'channelName' | 'channelModel'>) {
  resultItems.value = results[target.key] || []
  if (!resultItems.value.length) return
  resultTitle.value = `测试结果 · ${target.channelName} / ${target.channelModel}`
  showResultDialog.value = true
}

/** 配置改动后旧的测试结论不再适用 */
function invalidate(key: string) {
  delete states[key]
  delete results[key]
}

function reset() {
  Object.keys(states).forEach(invalidate)
}

const stateOf = (key: string): TestState | undefined => states[key]

defineExpose({ test, testMany, showResult, stateOf, invalidate, reset })
</script>
