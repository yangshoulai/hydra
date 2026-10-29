<template>
  <span class="vendor-icon" :style="{ width: `${size}px`, height: `${size}px` }" :title="name || vendor">
    <img v-if="vendor && !failed" :src="vendorLogoURL(vendor)" :alt="name || vendor" loading="lazy" @error="failed = true" />
    <span v-else class="vendor-icon__fallback" :style="{ fontSize: `${Math.max(10, size * 0.5)}px` }">{{ initial }}</span>
  </span>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { vendorLogoURL } from '@/utils/modelSpec'

const props = withDefaults(defineProps<{ vendor?: string; name?: string; size?: number }>(), {
  vendor: '',
  name: '',
  size: 18,
})

const failed = ref(false)
watch(() => props.vendor, () => {
  failed.value = false
})

const initial = computed(() => (props.name || props.vendor || '?').trim().charAt(0).toUpperCase())
</script>

<style scoped>
.vendor-icon {
  display: inline-flex;
  flex: 0 0 auto;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  overflow: hidden;
}

.vendor-icon img {
  width: 100%;
  height: 100%;
  object-fit: contain;
}

.vendor-icon__fallback {
  width: 100%;
  height: 100%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-weight: 650;
  color: #404040;
  background: #ececec;
}
</style>
