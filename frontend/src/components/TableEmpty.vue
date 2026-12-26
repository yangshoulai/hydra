<template>
  <n-empty size="small" :description="text" />
</template>

<script setup lang="ts">
import { NEmpty } from 'naive-ui'

/** 表格空态：说明为什么为空、下一步做什么。放在 n-data-table 的 #empty 插槽中 */
defineProps<{ text: string }>()
</script>
