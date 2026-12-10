<script setup lang="ts">
import { ref, watch, onUnmounted, nextTick } from 'vue'
import { X, Loader2, CheckCircle2, XCircle } from 'lucide-vue-next'
import { apiUrl } from '../api'

const props = defineProps<{
  open: boolean
  stackName: string
  mode: 'action' | 'logs'
  op?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'done'): void
}>()

const lines = ref<string[]>([])
const running = ref(false)
const finalStatus = ref<'' | 'ok' | 'error'>('')
const box = ref<HTMLElement | null>(null)
let es: EventSource | null = null

function closeStream() {
  if (es) {
    es.close()
    es = null
  }
  running.value = false
}

function startStream() {
  closeStream()
  if (!props.open || !props.stackName) return
  lines.value = []
  finalStatus.value = ''
  running.value = true

  const path = props.mode === 'logs'
    ? `/api/stacks/${encodeURIComponent(props.stackName)}/logs/stream`
    : `/api/stacks/${encodeURIComponent(props.stackName)}/action/stream?op=${encodeURIComponent(props.op || 'up')}`

  es = new EventSource(apiUrl(path))
  es.onmessage = async (ev) => {
    try {
      lines.value.push(JSON.parse(ev.data))
      if (lines.value.length > 800) lines.value.splice(0, lines.value.length - 800)
      await nextTick()
      if (box.value) box.value.scrollTop = box.value.scrollHeight
    } catch {}
  }
  es.addEventListener('done', (ev: any) => {
    closeStream()
    try {
      const res = JSON.parse(ev.data)
      finalStatus.value = res.status === 'ok' ? 'ok' : 'error'
    } catch {
      finalStatus.value = 'ok'
    }
    emit('done')
  })
  es.onerror = () => {
    closeStream()
  }
}

watch(() => [props.open, props.stackName, props.mode, props.op], ([isOpen]) => {
  if (isOpen) startStream()
  else closeStream()
})

onUnmounted(closeStream)
</script>

<template>
  <div v-if="open" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-[1px]" @click.self="emit('close')">
    <div class="flex h-[78vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl bg-slate-950 text-slate-100 shadow-2xl">
      <div class="flex items-center justify-between border-b border-slate-800 px-5 py-3.5">
        <div class="flex items-center gap-2.5">
          <Loader2 v-if="running" class="h-4 w-4 animate-spin text-sky-400" />
          <CheckCircle2 v-else-if="finalStatus === 'ok'" class="h-4 w-4 text-emerald-400" />
          <XCircle v-else-if="finalStatus === 'error'" class="h-4 w-4 text-red-400" />
          <h3 class="font-mono text-xs font-semibold">
            {{ mode === 'logs' ? `docker compose logs · ${stackName}` : `docker compose ${op || 'up'} · ${stackName}` }}
          </h3>
        </div>
        <button class="rounded-lg p-1 text-slate-400 hover:bg-slate-800 hover:text-white" @click="emit('close')">
          <X class="h-4 w-4" />
        </button>
      </div>

      <div ref="box" class="flex-1 overflow-y-auto p-4 font-mono text-[11.5px] leading-relaxed">
        <div v-if="lines.length === 0" class="py-12 text-center text-slate-500">正在连接终端输出...</div>
        <div
          v-for="(l, idx) in lines"
          :key="idx"
          class="break-all py-0.5"
          :class="{
            'text-red-400': l.includes('❌') || l.toLowerCase().includes('error'),
            'text-emerald-300': l.includes('✅'),
            'text-amber-300': l.includes('⚠️'),
            'text-sky-300': l.includes('🐳') || l.includes('🌐'),
            'text-slate-200': !l.includes('❌') && !l.includes('✅') && !l.includes('⚠️') && !l.includes('🐳'),
          }"
        >
          {{ l }}
        </div>
      </div>
    </div>
  </div>
</template>
