import { reactive } from 'vue'

export interface ConfirmOptions {
  title?: string
  message: string
  confirmText?: string
  cancelText?: string
  danger?: boolean
}

export const confirmState = reactive({
  open: false,
  title: '确认操作',
  message: '',
  confirmText: '确定',
  cancelText: '取消',
  danger: false,
})

let pendingResolve: ((v: boolean) => void) | null = null

export function askConfirm(opts: string | ConfirmOptions): Promise<boolean> {
  const o: ConfirmOptions = typeof opts === 'string' ? { message: opts } : opts
  const autoDanger =
    o.danger !== undefined
      ? o.danger
      : /删除|移除|覆盖|清空|清理|永久|不可撤销|断开|卸载|重置|强制|停止/.test(o.message)

  confirmState.title = o.title || (autoDanger ? '请确认此操作' : '确认操作')
  confirmState.message = o.message
  confirmState.confirmText = o.confirmText || (autoDanger ? '确认执行' : '确定')
  confirmState.cancelText = o.cancelText || '取消'
  confirmState.danger = autoDanger
  confirmState.open = true

  return new Promise<boolean>((resolve) => {
    pendingResolve = resolve
  })
}

export function resolveConfirm(result: boolean) {
  confirmState.open = false
  if (pendingResolve) {
    const fn = pendingResolve
    pendingResolve = null
    fn(result)
  }
}
