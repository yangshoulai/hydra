import { defineStore } from 'pinia'
import { ref } from 'vue'
import { endpointApi } from '@/services/endpointService'
import type { EndpointInfo } from '@/types/endpoint'

export const useEndpointStore = defineStore('endpoint', () => {
  const endpoints = ref<EndpointInfo[]>([])
  const loading = ref(false)
  const loaded = ref(false)
  /** 支持的协议转换：客户端协议 → 可选上游协议 */
  const conversions = ref<Record<string, string[]>>({})
  const conversionsLoaded = ref(false)

  async function fetchConversions() {
    if (conversionsLoaded.value) return conversions.value
    conversions.value = await endpointApi.conversions()
    conversionsLoaded.value = true
    return conversions.value
  }

  async function fetchEndpoints() {
    if (loaded.value) return endpoints.value

    loading.value = true
    try {
      endpoints.value = await endpointApi.list()
      loaded.value = true
      return endpoints.value
    } finally {
      loading.value = false
    }
  }

  function getEndpointByType(type: string): EndpointInfo | undefined {
    return endpoints.value.find(ep => ep.type === type)
  }

  function getEndpointByPath(path: string): EndpointInfo | undefined {
    return endpoints.value.find(ep => ep.path === path)
  }

  return {
    endpoints,
    loading,
    loaded,
    fetchEndpoints,
    conversions,
    fetchConversions,
    getEndpointByType,
    getEndpointByPath
  }
})
