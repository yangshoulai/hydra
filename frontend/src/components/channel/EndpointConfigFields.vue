<template>
  <n-form-item label="端点类型">
    <div class="form-stack">
      <n-select
        :value="endpointTypes"
        :options="endpointOptions"
        multiple
        placeholder="客户端可以用哪些接口调用该模型"
        @update:value="updateTypes"
      />
      <p class="form-hint">客户端调用网关时可使用的接口协议。</p>
    </div>
  </n-form-item>
  <n-form-item v-if="convertible.length" label="协议转换">
    <div class="form-stack">
      <div class="protocol-map">
        <div v-for="clientType in convertible" :key="clientType" class="protocol-map__row">
          <span class="protocol-map__client" :title="endpointName(clientType)">{{ endpointName(clientType) }}</span>
          <n-icon :size="14" class="protocol-map__arrow"><ArrowForwardOutline /></n-icon>
          <n-select
            :value="protocolMap[clientType] || ''"
            :options="conversionOptions(clientType)"
            :aria-label="`${endpointName(clientType)} 的上游协议`"
            @update:value="(value: string) => updateConversion(clientType, value)"
          />
        </div>
      </div>
      <p class="form-hint">
        左侧为客户端使用的协议，右侧为上游实际提供的协议；上游没有对应接口时选择转换，请求与响应（含流式、工具调用）由网关双向转换。
      </p>
    </div>
  </n-form-item>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { NFormItem, NIcon, NSelect } from 'naive-ui'
import { ArrowForwardOutline } from '@vicons/ionicons5'
import { useEndpointStore } from '@/stores/endpoint'
import { cleanProtocolMap } from '@/utils/protocolMap'

const endpointTypes = defineModel<string[]>('endpointTypes', { required: true })
const protocolMap = defineModel<Record<string, string>>('protocolMap', { required: true })

const store = useEndpointStore()
const endpointOptions = computed(() => store.endpoints.map((item) => ({ label: item.name, value: item.type })))
const convertible = computed(() => endpointTypes.value.filter((type) => (store.conversions[type] || []).length > 0))

function endpointName(type: string) {
  return store.getEndpointByType(type)?.name || type
}

function conversionOptions(clientType: string) {
  return [
    { label: '直连（上游支持该协议）', value: '' },
    ...(store.conversions[clientType] || []).map((type) => ({ label: `转换为 ${endpointName(type)}`, value: type })),
  ]
}

function updateTypes(types: string[]) {
  endpointTypes.value = types
  protocolMap.value = cleanProtocolMap(protocolMap.value, types)
}

function updateConversion(clientType: string, upstream: string) {
  protocolMap.value = cleanProtocolMap({ ...protocolMap.value, [clientType]: upstream }, endpointTypes.value)
}

onMounted(() => {
  store.fetchEndpoints().catch(() => undefined)
  store.fetchConversions().catch(() => undefined)
})
</script>

<style scoped>
.protocol-map {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.protocol-map__row {
  display: grid;
  grid-template-columns: minmax(0, 200px) 16px minmax(0, 1fr);
  align-items: center;
  gap: 8px;
}

.protocol-map__client {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 13px;
}

.protocol-map__arrow {
  color: var(--hydra-text-tertiary);
}
</style>
