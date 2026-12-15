<script setup lang="ts">
import { Minus, Plus } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    modelValue: number | null | undefined
    min?: number
    max?: number
    step?: number
    unit?: string
    disabled?: boolean
    size?: 'sm' | 'md'
    controls?: boolean
    placeholder?: string
  }>(),
  {
    step: 1,
    unit: '',
    disabled: false,
    size: 'md',
    controls: true,
    placeholder: '',
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', v: number): void
}>()

function clamp(v: number): number {
  let n = Number.isFinite(v) ? v : props.min ?? 0
  if (props.min !== undefined && n < props.min) n = props.min
  if (props.max !== undefined && n > props.max) n = props.max
  return n
}

function stepBy(delta: number) {
  if (props.disabled) return
  const cur = Number(props.modelValue ?? props.min ?? 0)
  emit('update:modelValue', clamp(cur + delta))
}

function onInput(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  if (raw === '' || raw === '-') return
  const n = Number(raw)
  if (Number.isFinite(n)) {
    emit('update:modelValue', n)
  }
}

function onBlur(e: Event) {
  const raw = (e.target as HTMLInputElement).value
  const n = Number(raw)
  const clamped = clamp(Number.isFinite(n) && raw !== '' ? n : props.min ?? 0)
  emit('update:modelValue', clamped)
}
</script>

<template>
  <div
    class="yp-num-input inline-flex w-full items-center overflow-hidden rounded-xl border border-slate-200 bg-white transition focus-within:border-[var(--yp-accent)]"
    :class="[
      disabled ? 'bg-slate-50 opacity-60' : 'hover:border-slate-300',
      size === 'sm' ? 'h-8' : 'h-9',
    ]"
  >
    <button
      v-if="controls"
      type="button"
      :disabled="disabled || (min !== undefined && Number(modelValue ?? 0) <= min)"
      class="flex h-full shrink-0 items-center justify-center border-r border-slate-100 text-slate-400 transition hover:bg-slate-50 hover:text-slate-700 disabled:cursor-not-allowed disabled:opacity-35"
      :class="size === 'sm' ? 'w-7' : 'w-8'"
      tabindex="-1"
      @click="stepBy(-step)"
    >
      <Minus class="h-3 w-3" />
    </button>

    <input
      :value="modelValue"
      type="number"
      :min="min"
      :max="max"
      :step="step"
      :disabled="disabled"
      :placeholder="placeholder"
      class="min-w-0 flex-1 bg-transparent px-2.5 font-mono text-xs font-semibold text-slate-900 tabular-nums focus:outline-none"
      :class="controls ? 'text-center' : 'text-left'"
      @input="onInput"
      @blur="onBlur"
    />

    <span
      v-if="unit"
      class="shrink-0 pr-2.5 text-[11px] font-medium text-slate-400 select-none"
    >
      {{ unit }}
    </span>

    <button
      v-if="controls"
      type="button"
      :disabled="disabled || (max !== undefined && Number(modelValue ?? 0) >= max)"
      class="flex h-full shrink-0 items-center justify-center border-l border-slate-100 text-slate-400 transition hover:bg-slate-50 hover:text-slate-700 disabled:cursor-not-allowed disabled:opacity-35"
      :class="size === 'sm' ? 'w-7' : 'w-8'"
      tabindex="-1"
      @click="stepBy(step)"
    >
      <Plus class="h-3 w-3" />
    </button>
  </div>
</template>
