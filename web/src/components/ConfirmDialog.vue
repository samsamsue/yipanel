<script setup lang="ts">
import { onMounted, onUnmounted } from 'vue'
import { AlertTriangle, HelpCircle, X } from 'lucide-vue-next'
import { confirmState, resolveConfirm } from '../composables/confirm'

function onKey(e: KeyboardEvent) {
  if (!confirmState.open) return
  if (e.key === 'Escape') {
    e.preventDefault()
    resolveConfirm(false)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    resolveConfirm(true)
  }
}

onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <Transition name="yp-fade">
    <div
      v-if="confirmState.open"
      class="fixed inset-0 z-[70] flex items-center justify-center bg-slate-900/45 p-4 backdrop-blur-[2px]"
      @click.self="resolveConfirm(false)"
    >
      <div
        class="w-full max-w-md overflow-hidden rounded-2xl border border-slate-200/80 bg-white shadow-2xl"
        role="alertdialog"
        aria-modal="true"
      >
        <div class="flex items-start gap-3.5 p-5">
          <div
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl"
            :class="confirmState.danger ? 'bg-red-50 text-red-600' : 'bg-slate-100 text-slate-700'"
          >
            <AlertTriangle v-if="confirmState.danger" class="h-5 w-5" />
            <HelpCircle v-else class="h-5 w-5" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="flex items-center justify-between gap-2">
              <h3 class="text-sm font-semibold text-slate-900">{{ confirmState.title }}</h3>
              <button
                type="button"
                class="rounded-lg p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
                @click="resolveConfirm(false)"
              >
                <X class="h-4 w-4" />
              </button>
            </div>
            <p class="mt-1.5 text-xs leading-relaxed text-slate-600 whitespace-pre-line">
              {{ confirmState.message }}
            </p>
          </div>
        </div>

        <div class="flex items-center justify-end gap-2 border-t border-slate-100 bg-slate-50/70 px-5 py-3.5">
          <button
            type="button"
            class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-600 transition hover:bg-slate-100"
            @click="resolveConfirm(false)"
          >
            {{ confirmState.cancelText }}
          </button>
          <button
            type="button"
            class="rounded-xl px-4 py-2 text-xs font-medium text-white shadow-xs transition"
            :class="confirmState.danger ? 'bg-red-600 hover:bg-red-700' : 'bg-slate-900 hover:bg-slate-800'"
            @click="resolveConfirm(true)"
          >
            {{ confirmState.confirmText }}
          </button>
        </div>
      </div>
    </div>
  </Transition>
</template>
