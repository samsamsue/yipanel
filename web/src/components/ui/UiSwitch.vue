<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    modelValue: boolean
    disabled?: boolean
    size?: 'sm' | 'md'
    label?: string
  }>(),
  {
    disabled: false,
    size: 'md',
    label: '',
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'change', v: boolean): void
}>()

function toggle() {
  if (props.disabled) return
  const next = !props.modelValue
  emit('update:modelValue', next)
  emit('change', next)
}
</script>

<template>
  <button
    type="button"
    role="switch"
    :aria-checked="modelValue"
    :aria-label="label || undefined"
    :disabled="disabled"
    class="relative inline-flex shrink-0 items-center rounded-full border-2 border-transparent transition-colors duration-200 focus:outline-none disabled:cursor-not-allowed disabled:opacity-50"
    :class="[
      size === 'sm' ? 'h-[18px] w-8' : 'h-[22px] w-10',
      modelValue ? '' : 'bg-slate-200 hover:bg-slate-300/90',
    ]"
    :style="modelValue ? { backgroundColor: 'var(--yp-accent)' } : undefined"
    @click.stop="toggle"
  >
    <span
      class="pointer-events-none inline-block rounded-full bg-white shadow-xs ring-0 transition-transform duration-200 ease-out"
      :class="[
        size === 'sm' ? 'h-3.5 w-3.5' : 'h-[18px] w-[18px]',
        modelValue
          ? size === 'sm'
            ? 'translate-x-3.5'
            : 'translate-x-[18px]'
          : 'translate-x-0',
      ]"
    />
  </button>
</template>
