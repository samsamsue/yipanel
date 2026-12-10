<script setup lang="ts">
import { ref, watch, onUnmounted, nextTick } from 'vue'
import { X, Pause, Play, Trash2, Search } from 'lucide-vue-next'
import { apiUrl, type Site } from '../api'

const props = defineProps<{
  open: boolean
  site: Site | null
}>()

const emit = defineEmits<{ (e: 'close'): void }>()

const lines = ref<string[]>([])
const keyword = ref('')
const paused = ref(false)
const connected = ref(false)
const logBox = ref<HTMLElement | null>(null)
let es: EventSource | null = null

function disconnect() {
  if (es) {
    es.close()
    es = null
  }
  connected.value = false
}

function connect() {
  disconnect()
  if (!props.open || !props.site) return
  lines.value = []
  const qs = keyword.value.trim() ? `?q=${encodeURIComponent(keyword.value.trim())}` : ''
  es = new EventSource(apiUrl(`/api/sites/${props.site.id}/logs/stream${qs}`))
  es.onopen = () => { connected.value = true }
  es.onmessage = async (ev) => {
    if (paused.value) return
    try {
      const line = JSON.parse(ev.data)
      lines.value.push(line)
      if (lines.value.length > 500) {
        lines.value.splice(0, lines.value.length - 500)
      }
      await nextTick()
      if (logBox.value) {
        logBox.value.scrollTop = logBox.value.scrollHeight
      }
    } catch {
      // ignore malformed
    }
  }
  es.onerror = () => { connected.value = false }
}

watch(() => [props.open, props.site?.id], ([isOpen]) => {
  if (isOpen) connect()
  else disconnect()
})

onUnmounted(disconnect)
</script>

<template>
  <div v-if="open && site" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-[1px]" @click.self="emit('close')">
    <div class="flex h-[80vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl bg-slate-950 text-slate-100 shadow-2xl">
      <div class="flex items-center justify-between border-b border-slate-800 px-5 py-3.5">
        <div class="flex items-center gap-2.5">
          <span class="h-2 w-2 rounded-full" :class="connected ? 'bg-emerald-400' : 'bg-amber-400'" />
          <h3 class="text-sm font-semibold">实时访问日志 · {{ site.name }}</h3>
          <span class="font-mono text-xs text-slate-400">site-{{ site.id }}.log</span>
        </div>
        <div class="flex items-center gap-2">
          <div class="relative">
            <Search class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
            <input
              v-model="keyword"
              placeholder="关键字过滤（回车应用）"
              class="rounded-lg border border-slate-700 bg-slate-900 py-1 pr-2.5 pl-8 text-xs text-slate-100 placeholder:text-slate-500 focus:border-slate-500 focus:outline-none"
              @keyup.enter="connect"
            />
          </div>
          <button
            class="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-300 hover:bg-slate-800"
            @click="paused = !paused"
          >
            <Play v-if="paused" class="h-3.5 w-3.5" />
            <Pause v-else class="h-3.5 w-3.5" />
            {{ paused ? '继续' : '暂停' }}
          </button>
          <button
            class="inline-flex items-center gap-1 rounded-lg border border-slate-700 px-2.5 py-1 text-xs text-slate-300 hover:bg-slate-800"
            @click="lines = []"
          >
            <Trash2 class="h-3.5 w-3.5" /> 清屏
          </button>
          <button class="rounded-lg p-1 text-slate-400 hover:bg-slate-800 hover:text-white" @click="emit('close')">
            <X class="h-4 w-4" />
          </button>
        </div>
      </div>

      <div ref="logBox" class="flex-1 overflow-y-auto p-4 font-mono text-[11px] leading-5">
        <div v-if="lines.length === 0" class="py-12 text-center text-slate-500">
          暂无日志输出（确保站点已开启“访问日志”并且已有请求到达）
        </div>
        <div v-for="(l, idx) in lines" :key="idx" class="break-all border-b border-slate-900/60 py-0.5 text-slate-200">
          {{ l }}
        </div>
      </div>
    </div>
  </div>
</template>
