<template>
  <section v-for="group in groups" :key="group.title" class="panel-card">
    <header class="panel-card__header"><h3 class="panel-card__title">{{ group.title }}</h3></header>
    <div class="panel-card__body setting-list">
      <div v-for="field in group.fields" :key="field.key" class="setting-row" :class="{ 'setting-row--block': field.type === 'textarea' }">
        <div class="setting-row__info">
          <div class="setting-row__label">{{ field.label }}</div>
          <div class="setting-row__desc">{{ field.hint }}</div>
        </div>
        <div class="setting-row__control">
          <n-switch
            v-if="field.type === 'switch'"
            :value="Boolean(form[field.key])"
            :aria-label="field.label"
            @update:value="(value: boolean) => toggle(field, value)"
          />
          <n-input-number
            v-else-if="field.type === 'number'"
            :value="(form[field.key] as number | null)"
            :min="field.min"
            :max="field.max"
            :disabled="isDisabled(field)"
            :placeholder="`${field.min}-${field.max}`"
            :input-props="{ 'aria-label': field.label }"
            class="setting-control"
            @update:value="(value: number | null) => (form[field.key] = value)"
          >
            <template v-if="field.unit" #suffix>{{ field.unit }}</template>
          </n-input-number>
          <n-select
            v-else-if="field.type === 'select'"
            :value="String(form[field.key] ?? '')"
            :options="field.options"
            :disabled="isDisabled(field)"
            class="setting-control"
            @update:value="(value: string) => (form[field.key] = value)"
          />
          <n-input
            v-else
            :value="String(form[field.key] ?? '')"
            :type="field.type"
            :show-password-on="field.type === 'password' ? 'click' : undefined"
            :autosize="field.type === 'textarea' ? { minRows: 2, maxRows: 8 } : undefined"
            :disabled="isDisabled(field)"
            :placeholder="field.placeholder"
            :input-props="{ 'aria-label': field.label, autocomplete: 'off' }"
            class="setting-control"
            @update:value="(value: string) => (form[field.key] = value)"
          />
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { h } from 'vue'
import { NInput, NInputNumber, NSelect, NSwitch, useDialog } from 'naive-ui'
import type { SettingField, SettingGroup, SettingsForm } from '@/utils/settings'

defineProps<{ groups: SettingGroup[] }>()
const form = defineModel<SettingsForm>('form', { required: true })
const dialog = useDialog()

const isDisabled = (field: SettingField) => Boolean(field.dependsOn && !form.value[field.dependsOn])

function toggle(field: SettingField, value: boolean) {
  if (!value || !field.confirm) {
    form.value[field.key] = value
    return
  }
  dialog.warning({
    title: `开启「${field.label}」`,
    content: () => field.confirm!.map((line) => h('div', line)),
    positiveText: '开启',
    negativeText: '取消',
    onPositiveClick: () => {
      form.value[field.key] = true
    },
  })
}
</script>
