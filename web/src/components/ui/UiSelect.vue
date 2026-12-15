<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { ChevronDown, Check, Search } from 'lucide-vue-next'

export interface SelectOption {
  value: string | number
  label: string
  desc?: string
  disabled?: boolean
}

const props = withDefaults(
  defineProps<{
    modelValue: string | number | null | undefined
    options: SelectOption[]
    placeholder?: string
    disabled?: boolean
    size?: 'sm' | 'md'
    mono?: boolean
    searchable?: boolean
  }>(),
  {
    placeholder: '请选择...',
    disabled: false,
    size: 'md',
    mono: false,
    searchable: false,
  },
)

const emit = defineEmits<{
  (e: 'update:modelValue', v: any): void
  (e: 'change', v: any): void
}>()

const open = ref(false)
const triggerRef = ref<HTMLButtonElement | null>(null)
const menuRef = ref<HTMLDivElement | null>(null)
const searchInputRef = ref<HTMLInputElement | null>(null)
const query = ref('')
const activeIdx = ref(-1)
const menuStyle = ref<Record<string, string>>({})

const showSearch = computed(() => props.searchable || props.options.length >= 10)

const selectedOption = computed(() =>
  props.options.find((o) => String(o.value) === String(props.modelValue ?? '')),
)

const filteredOptions = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return props.options
  return props.options.filter(
    (o) =>
      o.label.toLowerCase().includes(q) ||
      String(o.value).toLowerCase().includes(q) ||
      (o.desc || '').toLowerCase().includes(q),
  )
})

function updatePosition() {
  const el = triggerRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  const vw = window.innerWidth
  const vh = window.innerHeight
  const menuHeight = Math.min(300, filteredOptions.value.length * 36 + (showSearch.value ? 52 : 16))
  const spaceBelow = vh - rect.bottom
  const flipUp = spaceBelow < Math.min(menuHeight + 12, 240) && rect.top > spaceBelow

  const width = Math.max(rect.width, 160)
  const left = Math.max(8, Math.min(rect.left, vw - width - 8))

  if (flipUp) {
    menuStyle.value = {
      position: 'fixed',
      left: `${left}px`,
      bottom: `${vh - rect.top + 6}px`,
      minWidth: `${rect.width}px`,
      maxWidth: `${Math.min(vw - 16, Math.max(rect.width, 380))}px`,
      zIndex: '90',
    }
  } else {
    menuStyle.value = {
      position: 'fixed',
      left: `${left}px`,
      top: `${rect.bottom + 6}px`,
      minWidth: `${rect.width}px`,
      maxWidth: `${Math.min(vw - 16, Math.max(rect.width, 380))}px`,
      zIndex: '90',
    }
  }
}

function toggle() {
  if (props.disabled) return
  if (open.value) {
    close()
  } else {
    openMenu()
  }
}

function openMenu() {
  query.value = ''
  open.value = true
  const idx = props.options.findIndex((o) => String(o.value) === String(props.modelValue ?? ''))
  activeIdx.value = idx >= 0 ? idx : 0
  nextTick(() => {
    updatePosition()
    if (showSearch.value) {
      searchInputRef.value?.focus()
    }
  })
}

function close() {
  open.value = false
  query.value = ''
}

function choose(opt: SelectOption) {
  if (opt.disabled) return
  emit('update:modelValue', opt.value)
  emit('change', opt.value)
  close()
  triggerRef.value?.focus()
}

function onKeyDown(e: KeyboardEvent) {
  if (props.disabled) return
  if (!open.value) {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp' || e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      openMenu()
    }
    return
  }
  const list = filteredOptions.value
  if (e.key === 'Escape') {
    e.preventDefault()
    close()
    triggerRef.value?.focus()
  } else if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (list.length) activeIdx.value = (activeIdx.value + 1) % list.length
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (list.length) activeIdx.value = (activeIdx.value - 1 + list.length) % list.length
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const item = list[activeIdx.value]
    if (item && !item.disabled) choose(item)
  } else if (e.key === 'Tab') {
    close()
  }
}

function onDocPointerDown(e: MouseEvent) {
  if (!open.value) return
  const target = e.target as Node
  if (triggerRef.value?.contains(target) || menuRef.value?.contains(target)) return
  close()
}

function onWindowScrollOrResize(e: Event) {
  if (!open.value) return
  if (menuRef.value && e.target instanceof Node && menuRef.value.contains(e.target)) return
  updatePosition()
}

watch(filteredOptions, (list) => {
  if (activeIdx.value >= list.length) activeIdx.value = Math.max(0, list.length - 1)
})

onMounted(() => {
  document.addEventListener('mousedown', onDocPointerDown)
  window.addEventListener('scroll', onWindowScrollOrResize, true)
  window.addEventListener('resize', onWindowScrollOrResize)
})

onUnmounted(() => {
  document.removeEventListener('mousedown', onDocPointerDown)
  window.removeEventListener('scroll', onWindowScrollOrResize, true)
  window.removeEventListener('resize', onWindowScrollOrResize)
})
</script>

<template>
  <div class="relative inline-block w-full">
    <button
      ref="triggerRef"
      type="button"
      role="combobox"
      :aria-expanded="open"
      :disabled="disabled"
      class="yp-select-trigger flex w-full items-center justify-between gap-2 rounded-xl border bg-white text-left transition disabled:cursor-not-allowed disabled:bg-slate-50 disabled:opacity-60"
      :class="[
        size === 'sm' ? 'px-2.5 py-1.5 text-xs' : 'px-3.5 py-2 text-xs',
        mono ? 'font-mono' : '',
        open ? 'yp-focus-ring border-[var(--yp-accent)]' : 'border-slate-200 hover:border-slate-300',
      ]"
      @click="toggle"
      @keydown="onKeyDown"
    >
      <span class="truncate" :class="selectedOption ? 'text-slate-800' : 'text-slate-400'">
        {{ selectedOption ? selectedOption.label : placeholder }}
      </span>
      <ChevronDown
        class="h-3.5 w-3.5 shrink-0 text-slate-400 transition-transform duration-150"
        :class="open ? 'rotate-180 text-slate-600' : ''"
      />
    </button>

    <Teleport to="body">
      <Transition name="yp-popover">
        <div
          v-if="open"
          ref="menuRef"
          :style="menuStyle"
          class="overflow-hidden rounded-2xl border border-slate-200/90 bg-white shadow-xl shadow-slate-900/10 ring-1 ring-black/5"
          @keydown="onKeyDown"
        >
          <div v-if="showSearch" class="border-b border-slate-100 p-2">
            <div class="relative">
              <Search class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                ref="searchInputRef"
                v-model="query"
                type="text"
                placeholder="筛选选项..."
                class="w-full rounded-lg border border-slate-200 bg-slate-50/70 py-1.5 pr-2.5 pl-8 text-xs text-slate-800 placeholder:text-slate-400 focus:border-[var(--yp-accent)] focus:bg-white focus:outline-none"
              />
            </div>
          </div>

          <div class="max-h-64 overflow-y-auto p-1.5" role="listbox">
            <div
              v-if="filteredOptions.length === 0"
              class="px-3 py-4 text-center text-xs text-slate-400"
            >
              无匹配项
            </div>
            <button
              v-for="(opt, idx) in filteredOptions"
              :key="String(opt.value)"
              type="button"
              role="option"
              :disabled="opt.disabled"
              :aria-selected="String(opt.value) === String(modelValue ?? '')"
              class="flex w-full items-center justify-between gap-2.5 rounded-xl px-2.5 py-2 text-left text-xs transition disabled:cursor-not-allowed disabled:opacity-45"
              :class="[
                mono ? 'font-mono' : '',
                String(opt.value) === String(modelValue ?? '')
                  ? 'yp-select-option-selected font-medium'
                  : idx === activeIdx
                    ? 'bg-slate-100/90 text-slate-900'
                    : 'text-slate-700 hover:bg-slate-50 hover:text-slate-900',
              ]"
              @mouseenter="activeIdx = idx"
              @click="choose(opt)"
            >
              <div class="min-w-0 flex-1">
                <div class="truncate">{{ opt.label }}</div>
                <div v-if="opt.desc" class="mt-0.5 truncate text-[10px] opacity-70">{{ opt.desc }}</div>
              </div>
              <Check
                v-if="String(opt.value) === String(modelValue ?? '')"
                class="h-3.5 w-3.5 shrink-0"
                style="color: var(--yp-accent)"
              />
            </button>
          </div>
        </div>
      </Transition>
    </Teleport>
  </div>
</template>
