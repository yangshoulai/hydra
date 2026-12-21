import { watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

/**
 * 全局搜索跳转约定：列表页读取 `?q=关键字` 作为名称筛选，`?open=<id>` 打开对应编辑器。
 * 处理后会移除 open 参数，避免刷新页面时重复打开。
 */
export function useRouteSearch(handlers: { search: (keyword: string) => void; open?: (id: number) => void }) {
  const route = useRoute()
  const router = useRouter()

  watch(
    () => [route.query.q, route.query.open] as const,
    ([q, open]) => {
      if (typeof q === 'string') handlers.search(q)
      const id = typeof open === 'string' ? Number(open) : NaN
      if (handlers.open && Number.isInteger(id) && id > 0) {
        handlers.open(id)
        const { open: _open, ...rest } = route.query
        void router.replace({ query: rest })
      }
    },
    { immediate: true },
  )
}
