import { h, type Component } from 'vue'
import { NButton, NIcon, NTooltip } from 'naive-ui'

export interface ActionIconOptions {
  tooltip: string
  ariaLabel: string
  icon: Component
  type?: 'default' | 'primary' | 'error'
  loading?: boolean
  disabled?: boolean
  onClick: () => void
}

/** 表格操作列统一使用的圆形图标按钮 */
export function renderActionIcon(options: ActionIconOptions) {
  return h(NTooltip, null, {
    trigger: () =>
      h(
        NButton,
        {
          class: 'table-action-btn',
          size: 'tiny',
          quaternary: true,
          circle: true,
          type: options.type,
          loading: options.loading,
          disabled: options.disabled,
          'aria-label': options.ariaLabel,
          onClick: options.onClick,
        },
        { icon: () => h(NIcon, null, { default: () => h(options.icon) }) },
      ),
    default: () => options.tooltip,
  })
}
