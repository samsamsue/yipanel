import { reactive } from 'vue'

export interface PromptOptions {
  title: string
  message?: string
  placeholder?: string
  defaultValue?: string
  confirmText?: string
  cancelText?: string
  danger?: boolean
  mono?: boolean
  matchExact?: string
}

export const promptState = reactive({
  open: false,
  title: '请输入',
  message: '',
  placeholder: '',
  value: '',
  confirmText: '确定',
  cancelText: '取消',
  danger: false,
  mono: false,
  matchExact: '',
})

let pendingResolve: ((v: string | null) => void) | null = null

export function askPrompt(opts: PromptOptions): Promise<string | null> {
  promptState.title = opts.title
  promptState.message = opts.message || ''
  promptState.placeholder = opts.placeholder || ''
  promptState.value = opts.defaultValue || ''
  promptState.confirmText = opts.confirmText || (opts.danger ? '确认执行' : '确定')
  promptState.cancelText = opts.cancelText || '取消'
  promptState.danger = Boolean(opts.danger)
  promptState.mono = Boolean(opts.mono)
  promptState.matchExact = opts.matchExact || ''
  promptState.open = true

  return new Promise<string | null>((resolve) => {
    pendingResolve = resolve
  })
}

export function resolvePrompt(value: string | null) {
  promptState.open = false
  if (pendingResolve) {
    const fn = pendingResolve
    pendingResolve = null
    fn(value)
  }
}
