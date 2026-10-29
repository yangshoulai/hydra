<template>
  <n-drawer v-model:show="visible" :width="720" placement="right" :trap-focus="true" :mask-closable="true">
    <n-drawer-content :title="isEdit ? '编辑模型' : '手动添加模型'" closable>
      <n-space vertical :size="14">
        <section class="panel-card">
          <header class="panel-card__header">
            <h3 class="panel-card__title">基础信息</h3>
          </header>
          <div class="panel-card__body">
            <n-form label-placement="top" size="medium">
              <n-grid :cols="2" :x-gap="16" :y-gap="18">
                <n-grid-item>
                  <n-form-item label="模型名称">
                    <n-input v-model:value="form.name" placeholder="客户端请求时使用的名称，如 gpt-4o" />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item>
                  <n-form-item label="厂商">
                    <n-select
                      v-model:value="vendorValue"
                      :options="vendorOptions"
                      :render-label="renderVendorLabel"
                      filterable
                      tag
                      clearable
                      placeholder="选择或输入厂商标识"
                    />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item :span="2">
                  <n-form-item label="关联模型库">
                    <div class="form-stack">
                      <n-select
                        v-model:value="form.catalog_id"
                        :options="catalogOptions"
                        :loading="catalogSearching"
                        filterable
                        remote
                        clearable
                        placeholder="搜索模型库，如 claude-sonnet、gpt-5、qwen3"
                        @search="searchCatalog"
                        @update:value="handleCatalogSelect"
                      />
                      <div class="sync-toggle">
                        <n-switch v-model:value="form.auto_sync" size="small" />
                        <span>随模型库自动更新能力、上下文与价格</span>
                      </div>
                      <p class="form-hint">
                        {{ form.catalog_id ? '已关联，同步时以模型库数据为准。' : '未关联时，保存与同步会按模型名称自动匹配模型库。' }}
                        需要自定义元数据时请关闭自动更新。
                      </p>
                    </div>
                  </n-form-item>
                </n-grid-item>
                <n-grid-item :span="2">
                  <n-form-item label="备注">
                    <n-input v-model:value="form.remark" type="textarea" :autosize="{ minRows: 2, maxRows: 4 }" placeholder="可选" />
                  </n-form-item>
                </n-grid-item>
              </n-grid>
            </n-form>
          </div>
        </section>

        <section class="panel-card">
          <header class="panel-card__header">
            <h3 class="panel-card__title">能力与价格</h3>
            <n-tag v-if="specLocked" size="small" :bordered="false">由模型库维护</n-tag>
          </header>
          <div class="panel-card__body">
            <n-form label-placement="top" size="medium" :disabled="specLocked">
              <n-grid :cols="2" :x-gap="16" :y-gap="18">
                <n-grid-item>
                  <n-form-item label="展示名称">
                    <n-input v-model:value="spec.display_name" placeholder="如 GPT-4o" />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item>
                  <n-form-item label="模型系列">
                    <n-input v-model:value="spec.family" placeholder="如 gpt、claude-sonnet" />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item :span="2">
                  <n-form-item label="能力">
                    <div class="capability-checks">
                      <n-checkbox v-model:checked="spec.reasoning">推理</n-checkbox>
                      <n-checkbox v-model:checked="spec.tool_call">工具调用</n-checkbox>
                      <n-checkbox v-model:checked="spec.structured_output">结构化输出</n-checkbox>
                      <n-checkbox v-model:checked="spec.attachment">附件输入</n-checkbox>
                      <n-checkbox v-model:checked="spec.open_weights">开放权重</n-checkbox>
                    </div>
                  </n-form-item>
                </n-grid-item>
                <n-grid-item>
                  <n-form-item label="输入模态">
                    <n-select v-model:value="spec.input_modalities" :options="MODALITY_OPTIONS" multiple placeholder="选择输入模态" />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item>
                  <n-form-item label="输出模态">
                    <n-select v-model:value="spec.output_modalities" :options="MODALITY_OPTIONS" multiple placeholder="选择输出模态" />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item>
                  <n-form-item label="上下文窗口（Token）">
                    <n-input-number v-model:value="spec.context_window" :min="0" :step="1000" :show-button="false" placeholder="如 128000" class="full-width" />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item>
                  <n-form-item label="最大输出（Token）">
                    <n-input-number v-model:value="spec.max_output" :min="0" :step="1000" :show-button="false" placeholder="如 16384" class="full-width" />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item v-for="field in priceFields" :key="field.key">
                  <n-form-item :label="field.label">
                    <n-input-number
                      v-model:value="spec[field.key]"
                      :min="0"
                      :precision="4"
                      :show-button="false"
                      clearable
                      placeholder="美元 / 百万 Token"
                      class="full-width"
                    >
                      <template #prefix>$</template>
                    </n-input-number>
                  </n-form-item>
                </n-grid-item>
                <n-grid-item>
                  <n-form-item label="知识截止">
                    <n-input v-model:value="spec.knowledge" placeholder="YYYY-MM" />
                  </n-form-item>
                </n-grid-item>
                <n-grid-item>
                  <n-form-item label="发布日期">
                    <n-input v-model:value="spec.release_date" placeholder="YYYY-MM-DD" />
                  </n-form-item>
                </n-grid-item>
              </n-grid>
            </n-form>
          </div>
        </section>
      </n-space>

      <template #footer>
        <n-space justify="end">
          <n-button @click="visible = false">取消</n-button>
          <n-button type="primary" :loading="saving" @click="handleSubmit">{{ isEdit ? '保存' : '创建' }}</n-button>
        </n-space>
      </template>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import { computed, h, reactive, ref, watch } from 'vue'
import {
  NButton,
  NCheckbox,
  NDrawer,
  NDrawerContent,
  NForm,
  NFormItem,
  NGrid,
  NGridItem,
  NInput,
  NInputNumber,
  NSelect,
  NSpace,
  NSwitch,
  NTag,
  type SelectOption,
} from 'naive-ui'
import VendorIcon from '@/components/VendorIcon.vue'
import { catalogApi, modelApi } from '@/services/modelService'
import { feedback } from '@/services/feedback'
import type { CatalogEntry, Model, ModelSpec, VendorOption } from '@/types/model'
import { MODALITY_OPTIONS, emptyModelSpec, pickModelSpec } from '@/utils/modelSpec'
import { toastApiError } from '@/utils/error'

const props = defineProps<{
  show: boolean
  model: Model | null
  vendors: VendorOption[]
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  saved: [model: Model]
}>()

const visible = computed({
  get: () => props.show,
  set: (value: boolean) => emit('update:show', value),
})

const isEdit = computed(() => Boolean(props.model))
const saving = ref(false)

const form = reactive({
  name: '',
  vendor: '',
  remark: '',
  catalog_id: null as string | null,
  auto_sync: true,
})
const spec = reactive<ModelSpec>(emptyModelSpec())

type PriceKey = 'input_price' | 'output_price' | 'cache_read_price' | 'cache_write_price'
const priceFields: Array<{ key: PriceKey; label: string }> = [
  { key: 'input_price', label: '输入价格' },
  { key: 'output_price', label: '输出价格' },
  { key: 'cache_read_price', label: '缓存读取价格' },
  { key: 'cache_write_price', label: '缓存写入价格' },
]

const specLocked = computed(() => form.auto_sync && Boolean(form.catalog_id))

// n-select 的 clearable 会写入 null，这里统一为空串
const vendorValue = computed({
  get: () => form.vendor || null,
  set: (value: string | null) => {
    form.vendor = (value ?? '').trim().toLowerCase()
  },
})

const vendorNameMap = computed(() => new Map(props.vendors.map((item) => [item.vendor, item.vendor_name])))
const vendorOptions = computed<SelectOption[]>(() =>
  props.vendors.map((item) => ({ label: item.vendor_name, value: item.vendor })),
)

function renderVendorLabel(option: SelectOption) {
  const vendor = String(option.value ?? '')
  const name = vendorNameMap.value.get(vendor) ?? String(option.label ?? vendor)
  return h('span', { class: 'vendor-option' }, [
    h(VendorIcon, { vendor, name, size: 16 }),
    h('span', null, name),
    name !== vendor ? h('span', { class: 'muted' }, vendor) : null,
  ])
}

const catalogEntries = ref<CatalogEntry[]>([])
const catalogSearching = ref(false)
const catalogOptions = computed<SelectOption[]>(() => {
  const options = catalogEntries.value.map((entry) => ({
    label: `${entry.id}${entry.display_name ? ` · ${entry.display_name}` : ''}`,
    value: entry.id,
  }))
  if (form.catalog_id && !options.some((item) => item.value === form.catalog_id)) {
    options.unshift({ label: form.catalog_id, value: form.catalog_id })
  }
  return options
})

let searchSeq = 0
async function searchCatalog(keyword: string) {
  const seq = ++searchSeq
  catalogSearching.value = true
  try {
    const result = await catalogApi.list({ keyword, page_size: 30, include_deprecated: true })
    if (seq === searchSeq) catalogEntries.value = result.items
  } catch (err) {
    toastApiError(err, '搜索模型库失败')
  } finally {
    if (seq === searchSeq) catalogSearching.value = false
  }
}

function handleCatalogSelect(id: string | null) {
  const entry = catalogEntries.value.find((item) => item.id === id)
  if (!entry) return
  Object.assign(spec, pickModelSpec(entry))
  form.vendor = entry.vendor
  if (!form.name.trim()) form.name = entry.model_id
}

watch(
  () => props.show,
  (show) => {
    if (!show) return
    const model = props.model
    form.name = model?.name ?? ''
    form.vendor = model?.vendor ?? ''
    form.remark = model?.remark ?? ''
    form.catalog_id = model?.catalog_id ?? null
    form.auto_sync = model ? model.auto_sync : true
    Object.assign(spec, model ? pickModelSpec(model) : emptyModelSpec())
    catalogEntries.value = []
    void searchCatalog(model?.name ?? '')
  },
)

async function handleSubmit() {
  const name = form.name.trim()
  if (!name) {
    feedback.message?.warning('请输入模型名称')
    return
  }
  saving.value = true
  try {
    const payload = {
      ...spec,
      name,
      vendor: form.vendor,
      remark: form.remark.trim(),
      catalog_id: form.catalog_id || null,
      auto_sync: form.auto_sync,
    }
    const saved = props.model ? await modelApi.update(props.model.id, payload) : await modelApi.create(payload)
    const linkedHint = !props.model && saved.catalog_id && !form.catalog_id ? `，已自动关联 ${saved.catalog_id}` : ''
    feedback.message?.success(`${props.model ? '模型已保存' : '模型已创建'}${linkedHint}`)
    emit('saved', saved)
    visible.value = false
  } catch (err) {
    toastApiError(err, props.model ? '保存失败' : '创建失败')
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.sync-toggle {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
  font-size: 13px;
  color: var(--hydra-text-secondary);
}

.capability-checks {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 18px;
}

.full-width {
  width: 100%;
}

:deep(.vendor-option) {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
</style>
