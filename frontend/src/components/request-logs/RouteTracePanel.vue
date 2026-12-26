<template>
  <div class="route-trace" :class="{ 'route-trace--failed': failed }">
    <button type="button" class="route-trace__summary" :aria-expanded="open" @click="open = !open">
      <span class="route-trace__label">{{ failed ? '没有可用路由' : '选路' }}</span>
      <span class="route-trace__text">{{ describeRoute(trace) }}</span>
      <n-icon class="route-trace__arrow" :class="{ 'route-trace__arrow--open': open }"><ChevronDownOutline /></n-icon>
    </button>
    <table v-if="open && candidates.length > 0" class="route-trace__table">
      <thead>
        <tr><th>渠道 / 模型</th><th>优先级</th><th>权重</th><th>可用密钥</th><th>状态</th></tr>
      </thead>
      <tbody>
        <tr v-for="item in candidates" :key="item.model_config_id" :class="{ 'is-selected': item.state === 'selected' }">
          <td>{{ item.channel_name }}<span class="route-trace__model">{{ item.channel_model }}</span></td>
          <td>{{ item.priority }}</td>
          <td>{{ item.weight }}</td>
          <td>{{ item.keys_available }} / {{ item.keys_total }}</td>
          <td>{{ labelOf(ROUTE_STATE_LABELS, item.state) }}</td>
        </tr>
      </tbody>
    </table>
    <p v-if="open && candidates.length === 0" class="form-hint">没有渠道同时配置了该模型和请求的协议。</p>
    <p v-if="open && trace.omitted" class="form-hint">另有 {{ trace.omitted }} 个候选未记录。</p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { NIcon } from 'naive-ui'
import { ChevronDownOutline } from '@vicons/ionicons5'
import type { RouteTrace } from '@/services/requestLogService'
import { ROUTE_STATE_LABELS, describeRoute, labelOf } from '@/utils/requestLog'

const props = defineProps<{ trace: RouteTrace; defaultOpen?: boolean; failed?: boolean }>()

const open = ref(props.defaultOpen)
const candidates = computed(() => props.trace.candidates || [])
</script>

<style scoped>
.route-trace {
  margin-top: 10px;
  padding: 8px 10px;
  border-radius: var(--hydra-radius-sm);
  background: var(--hydra-bg-soft);
  font-size: 12px;
}

.route-trace--failed {
  margin-top: 0;
}

.route-trace__summary {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0;
  border: 0;
  background: none;
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.route-trace__label {
  font-weight: 650;
}

.route-trace--failed .route-trace__label {
  color: #b42318;
}

.route-trace__text {
  color: var(--hydra-text-secondary);
}

.route-trace__arrow {
  margin-left: auto;
  color: var(--hydra-text-tertiary);
  transition: transform 0.15s ease;
}

.route-trace__arrow--open {
  transform: rotate(180deg);
}

.route-trace__table {
  width: 100%;
  margin-top: 8px;
  border-collapse: collapse;
  font-variant-numeric: tabular-nums;
}

.route-trace__table th,
.route-trace__table td {
  padding: 5px 8px;
  border-top: 1px solid var(--hydra-border);
  text-align: left;
  color: var(--hydra-text-secondary);
  overflow-wrap: anywhere;
}

.route-trace__table th {
  font-weight: 500;
  color: var(--hydra-text-tertiary);
  white-space: nowrap;
}

.route-trace__table .is-selected td {
  color: var(--hydra-text);
  font-weight: 600;
}

.route-trace__model {
  margin-left: 6px;
  color: var(--hydra-text-tertiary);
  font-weight: 400;
}
</style>
