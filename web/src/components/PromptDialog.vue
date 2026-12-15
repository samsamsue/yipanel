<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { AlertTriangle, PencilLine, X, CheckCircle2 } from 'lucide-vue-next'
import { promptState, resolvePrompt } from '../composables/prompt'

const inputRef = ref<HTMLInputElement | null>(null)

const canSubmit = computed(() => {
  if (promptState.matchExact) {
    return promptState.value === promptState.matchExact
  }
  return promptState.value.trim().length > 0
})

watch(
  () => promptState.open,
  (isOpen) => {
    if (isOpen) {
      nextTick(() => {
        inputRef.value?.focus()
        if (promptState.value) {
          inputRef.value?.select()
        }
      })
    }
  },
)

function submit() {
  if (!canSubmit.value) return
  resolvePrompt(promptState.value)
}

function onKey(e: KeyboardEvent) {
  if (!promptState.open) return
  if (e.key === 'Escape') {
    e.preventDefault()
    resolvePrompt(null)
  }
}

onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <Transition name="yp-fade">
    <div
      v-if="promptState.open"
      class="fixed inset-0 z-[72] flex items-center justify-center bg-slate-900/45 p-4 backdrop-blur-[2px]"
      @click.self="resolvePrompt(null)"
    >
      <form
        class="w-full max-w-md overflow-hidden rounded-2xl border border-slate-200/80 bg-white shadow-2xl"
        role="dialog"
        aria-modal="true"
        @submit.prevent="submit"
      >
        <div class="flex items-start gap-3.5 p-5">
          <div
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl"
            :class="promptState.danger ? 'bg-red-50 text-red-600' : 'bg-slate-100 text-slate-700'"
          >
            <AlertTriangle v-if="promptState.danger" class="h-5 w-5" />
            <PencilLine v-else class="h-5 w-5" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="flex items-center justify-between gap-2">
              <h3 class="text-sm font-semibold text-slate-900">{{ promptState.title }}</h3>
              <button
                type="button"
                class="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
                @click="resolvePrompt(null)"
              >
                <X class="h-4 w-4" />
              </button>
            </div>
            <p v-if="promptState.message" class="mt-1.5 text-xs leading-relaxed text-slate-600 whitespace-pre-line">
              {{ promptState.message }}
            </p>

            <div
              v-if="promptState.matchExact"
              class="mt-3 flex items-center justify-between rounded-xl border border-red-200 bg-red-50/70 px-3 py-2 text-[11px] text-red-800"
            >
              <span>请输入目标名称确认：</span>
              <code class="rounded bg-white px-2 py-0.5 font-mono font-semibold text-red-700 shadow-2xs">
                {{ promptState.matchExact }}
              </code>
            </div>

            <div class="relative mt-3">
              <input
                ref="inputRef"
                v-model="promptState.value"
                type="text"
                :placeholder="promptState.placeholder || (promptState.matchExact ? `输入 ${promptState.matchExact}` : '请输入...')"
                class="w-full rounded-xl border border-slate-200 bg-slate-50/40 px-3.5 py-2 text-xs text-slate-900 transition focus:border-slate-900 focus:bg-white focus:outline-none"
                :class="[
                  promptState.mono || promptState.matchExact ? 'font-mono' : '',
                  promptState.matchExact && canSubmit ? 'border-emerald-400 pr-9' : '',
                ]"
              />
              <CheckCircle2
                v-if="promptState.matchExact && canSubmit"
                class="pointer-events-none absolute top-1/2 right-3 h-4 w-4 -translate-y-1/2 text-emerald-500"
              />
            </div>
          </div>
        </div>

        <div class="flex items-center justify-end gap-2 border-t border-slate-100 bg-slate-50/70 px-5 py-3.5">
          <button
            type="button"
            class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-600 transition hover:bg-slate-100"
            @click="resolvePrompt(null)"
          >
            {{ promptState.cancelText }}
          </button>
          <button
            type="submit"
            :disabled="!canSubmit"
            class="rounded-xl px-4 py-2 text-xs font-medium text-white shadow-xs transition disabled:cursor-not-allowed disabled:opacity-45"
            :class="promptState.danger ? 'bg-red-600 hover:bg-red-700' : 'bg-slate-900 hover:bg-slate-800'"
          >
            {{ promptState.confirmText }}
          </button>
        </div>
      </form>
    </div>
  </Transition>
</template>
