import { h } from 'vue'
import { NTag } from 'naive-ui'
import VendorIcon from '@/components/VendorIcon.vue'
import type { ModelSpec } from '@/types/model'
import { capabilitiesOf, formatPrice, formatTokenCount } from '@/utils/modelSpec'

/** 厂商单元格：图标 + 名称 */
export function renderVendorCell(vendor: string, vendorName?: string) {
  if (!vendor) return ''
  const name = vendorName || vendor
  return h('span', { class: 'model-cell-vendor' }, [
    h(VendorIcon, { vendor, name, size: 16 }),
    h('span', { class: 'model-cell-vendor__name' }, name),
  ])
}

/** 能力标签 */
export function renderCapabilityTags(spec: Partial<ModelSpec>) {
  const caps = capabilitiesOf(spec)
  if (caps.length === 0) return ''
  return h(
    'span',
    { class: 'model-cell-tags' },
    caps.map((cap) => h(NTag, { size: 'small', bordered: false, title: cap.label }, { default: () => cap.short })),
  )
}

/** 上下文 / 最大输出 */
export function renderContextCell(spec: Partial<ModelSpec>) {
  if (!spec.context_window && !spec.max_output) return ''
  return h('span', { class: 'model-cell-stack' }, [
    spec.context_window ? h('span', null, formatTokenCount(spec.context_window)) : null,
    spec.max_output ? h('span', { class: 'muted' }, `输出 ${formatTokenCount(spec.max_output)}`) : null,
  ])
}

/** 输入 / 输出价格（美元 / 百万 Token） */
export function renderPriceCell(spec: Partial<ModelSpec>) {
  if (spec.input_price == null && spec.output_price == null) return ''
  // 只有一侧价格时标注是哪一侧，避免出现占位符
  const main =
    spec.input_price != null && spec.output_price != null
      ? `${formatPrice(spec.input_price)} / ${formatPrice(spec.output_price)}`
      : spec.input_price != null
        ? `输入 ${formatPrice(spec.input_price)}`
        : `输出 ${formatPrice(spec.output_price)}`
  return h('span', { class: 'model-cell-stack' }, [
    h('span', null, main),
    spec.cache_read_price != null ? h('span', { class: 'muted' }, `缓存 ${formatPrice(spec.cache_read_price)}`) : null,
  ])
}
