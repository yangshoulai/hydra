<template>
  <div class="token-limits">
    <n-grid :cols="2" :x-gap="12" :y-gap="18" responsive="screen" item-responsive>
      <n-grid-item span="2 m:1">
        <n-form-item label="费用预算（美元）" label-placement="top">
          <n-input-number
            :value="modelValue.budget_usd"
            :min="0"
            :precision="2"
            clearable
            style="width: 100%"
            placeholder="不限制"
            @update:value="(value: number | null) => patch({ budget_usd: value && value > 0 ? value : null })"
          />
        </n-form-item>
      </n-grid-item>
      <n-grid-item span="2 m:1">
        <n-form-item label="预算周期" label-placement="top">
          <n-select
            :value="modelValue.budget_period"
            :options="periodOptions"
            :disabled="!modelValue.budget_usd"
            @update:value="(value: BudgetPeriod) => patch({ budget_period: value })"
          />
        </n-form-item>
      </n-grid-item>
      <n-grid-item span="2 m:1">
        <n-form-item label="每分钟请求数（RPM）" label-placement="top">
          <n-input-number
            :value="modelValue.rpm_limit || null"
            :min="0"
            :precision="0"
            clearable
            style="width: 100%"
            placeholder="不限制"
            @update:value="(value: number | null) => patch({ rpm_limit: value || 0 })"
          />
        </n-form-item>
      </n-grid-item>
      <n-grid-item span="2 m:1">
        <n-form-item label="每分钟 Token 数（TPM）" label-placement="top">
          <n-input-number
            :value="modelValue.tpm_limit || null"
            :min="0"
            :precision="0"
            clearable
            style="width: 100%"
            placeholder="不限制"
            @update:value="(value: number | null) => patch({ tpm_limit: value || 0 })"
          />
        </n-form-item>
      </n-grid-item>
      <n-grid-item span="2 m:1">
        <n-form-item label="最大并发" label-placement="top">
          <n-input-number
            :value="modelValue.max_concurrency || null"
            :min="0"
            :precision="0"
            clearable
            style="width: 100%"
            placeholder="不限制"
            @update:value="(value: number | null) => patch({ max_concurrency: value || 0 })"
          />
        </n-form-item>
      </n-grid-item>
    </n-grid>
    <p class="form-hint">留空表示不限制。超出限制时返回 HTTP 429；预算按估算费用累计，价格未知的请求不计入。</p>
  </div>
</template>

<script setup lang="ts">
import { NFormItem, NGrid, NGridItem, NInputNumber, NSelect } from 'naive-ui'
import type { BudgetPeriod, TokenLimits } from '@/services/tokensService'

const props = defineProps<{ modelValue: TokenLimits }>()
const emit = defineEmits<{ 'update:modelValue': [value: TokenLimits] }>()

const periodOptions = [
  { label: '累计（不重置）', value: 'total' },
  { label: '每月（自然月）', value: 'monthly' },
  { label: '每天（自然日）', value: 'daily' },
]

function patch(partial: Partial<TokenLimits>) {
  emit('update:modelValue', { ...props.modelValue, ...partial })
}
</script>

<style scoped>
.token-limits {
  width: 100%;
}
</style>
