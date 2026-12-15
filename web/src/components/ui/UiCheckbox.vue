<script setup lang="ts">
import { Check } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    modelValue?: boolean
    checked?: boolean
    disabled?: boolean
    tone?: 'accent' | 'amber'
  }>(),
  {
    modelValue: undefined,
    checked: undefined,
    disabled: false,
    tone: 'accent',
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'change', v: boolean): void
}>()

function isOn(): boolean {
  return props.checked !== undefined ? props.checked : Boolean(props.modelValue)
}

function toggle() {
  if (props.disabled) return
  const next = !isOn()
  emit('update:modelValue', next)
  emit('change', next)
}
</script>

<template>
  <button
    type="button"
    role="checkbox"
    :aria-checked="isOn()"
    :disabled="disabled"
    class="inline-flex h-4 w-4 shrink-0 items-center justify-center rounded-[5px] border transition-all duration-150 focus:outline-none disabled:cursor-not-allowed disabled:opacity-50"
    :class="
      isOn()
        ? tone === 'amber'
          ? 'border-amber-600 bg-amber-600 text-white shadow-2xs'
          : 'border-transparent text-white shadow-2xs'
        : tone === 'amber'
          ? 'border-amber-300 bg-white hover:border-amber-500'
          : 'border-slate-300 bg-white hover:border-slate-400'
    "
    :style="isOn() && tone === 'accent' ? { backgroundColor: 'var(--yp-accent)', borderColor: 'var(--yp-accent)' } : undefined"
    @click.stop="toggle"
  >
    <Check v-if="isOn()" class="h-3 w-3 stroke-[3]" />
  </button>
</template>
