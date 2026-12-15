<script setup lang="ts">
import { ref, computed, nextTick, onBeforeUnmount } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Terminal, Play, Square, Trash2 } from 'lucide-vue-next'
import { apiUrl } from '../api'
import UiSelect from '../components/ui/UiSelect.vue'

const route = useRoute()
const router = useRouter()

const containerRef = computed(() => decodeURIComponent(String(route.params.id || '')))
const shell = ref('/bin/sh')
const cwd = ref('/')
const cmdInput = ref('')
const running = ref(false)
const outputEl = ref<HTMLElement | null>(null)
const inputEl = ref<HTMLInputElement | null>(null)
let abortCtrl: AbortController | null = null

interface TermBlock {
  type: 'cmd' | 'out' | 'meta' | 'err'
  text: string
}

const lines = ref<TermBlock[]>([
  { type: 'meta', text: `已连接到容器 ${containerRef.value}（支持持久工作目录 cd、实时流式输出与中止）` },
])
const history = ref<string[]>([])
let histIdx = -1

const quickCmds = ['ls -la', 'pwd && whoami', 'df -h', 'ps aux', 'env | sort', 'php -v', 'node -v']

function scrollToBottom() {
  nextTick(() => {
    if (outputEl.value) outputEl.value.scrollTop = outputEl.value.scrollHeight
  })
}

async function runCommand(overrideCmd?: string) {
  const cmd = (overrideCmd ?? cmdInput.value).trim()
  if (!cmd || running.value) return
  if (overrideCmd === undefined) cmdInput.value = ''

  if (history.value[history.value.length - 1] !== cmd) {
    history.value.push(cmd)
  }
  histIdx = history.value.length

  lines.value.push({ type: 'cmd', text: `${cwd.value} $ ${cmd}` })
  scrollToBottom()

  running.value = true
  abortCtrl = new AbortController()
  try {
    const resp = await fetch(apiUrl(`/api/docker/containers/${encodeURIComponent(containerRef.value)}/exec/stream`), {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ cmd, cwd: cwd.value, shell: shell.value, timeout_sec: 120 }),
      signal: abortCtrl.signal,
    })
    if (!resp.ok) {
      const txt = await resp.text()
      lines.value.push({ type: 'err', text: txt || `HTTP ${resp.status}` })
      return
    }
    const reader = resp.body?.getReader()
    if (!reader) return
    const decoder = new TextDecoder()
    let buf = ''
    let evName = 'message'

    while (true) {
      const { value, done } = await reader.read()
      if (done) break
      buf += decoder.decode(value, { stream: true })
      const parts = buf.split('\n')
      buf = parts.pop() || ''
      for (const rawLine of parts) {
        if (rawLine.startsWith('event:')) {
          evName = rawLine.slice(6).trim()
        } else if (rawLine.startsWith('data:')) {
          const payload = rawLine.slice(5).trim()
          try {
            const obj = JSON.parse(payload)
            if (evName === 'line') {
              lines.value.push({ type: 'out', text: obj.text ?? '' })
            } else if (evName === 'done') {
              if (obj.cwd) cwd.value = obj.cwd
              if (obj.exit_code !== 0) {
                lines.value.push({ type: 'err', text: `[exit ${obj.exit_code}] (${obj.duration_ms}ms)` })
              }
            } else if (evName === 'error') {
              if (obj.cwd) cwd.value = obj.cwd
              lines.value.push({ type: 'err', text: obj.error || '执行异常' })
            }
          } catch {
            if (payload) lines.value.push({ type: 'out', text: payload })
          }
          scrollToBottom()
        }
      }
    }
  } catch (e: any) {
    if (e?.name === 'AbortError') {
      lines.value.push({ type: 'err', text: '^C 已中止命令' })
    } else {
      lines.value.push({ type: 'err', text: e?.message || '连接中断' })
    }
  } finally {
    running.value = false
    abortCtrl = null
    scrollToBottom()
    nextTick(() => inputEl.value?.focus())
  }
}

function stopRunning() {
  abortCtrl?.abort()
}

function clearScreen() {
  lines.value = []
}

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'ArrowUp') {
    if (history.value.length === 0) return
    e.preventDefault()
    histIdx = Math.max(0, histIdx - 1)
    cmdInput.value = history.value[histIdx] || ''
  } else if (e.key === 'ArrowDown') {
    if (history.value.length === 0) return
    e.preventDefault()
    histIdx = Math.min(history.value.length, histIdx + 1)
    cmdInput.value = history.value[histIdx] || ''
  }
}

onBeforeUnmount(() => abortCtrl?.abort())
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-3">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
          @click="router.push('/containers')"
        >
          <ArrowLeft class="h-3.5 w-3.5" /> 返回容器列表
        </button>
        <div class="flex items-center gap-2 rounded-xl bg-slate-900 px-3 py-1.5 text-xs text-white">
          <Terminal class="h-3.5 w-3.5 text-emerald-400" />
          <span class="font-mono font-medium">{{ containerRef }}</span>
        </div>
      </div>

      <div class="flex items-center gap-2">
        <div class="w-32">
          <UiSelect
            v-model="shell"
            size="sm"
            mono
            :options="[
              { value: '/bin/sh', label: '/bin/sh' },
              { value: '/bin/bash', label: '/bin/bash' },
            ]"
          />
        </div>
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-600 hover:bg-slate-50"
          @click="clearScreen"
        >
          <Trash2 class="h-3.5 w-3.5" /> 清屏
        </button>
      </div>
    </div>

    <div class="flex flex-wrap items-center gap-1.5">
      <span class="text-[11px] text-slate-400">快捷命令：</span>
      <button
        v-for="q in quickCmds"
        :key="q"
        type="button"
        :disabled="running"
        class="rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-[11px] text-slate-600 hover:border-slate-900 hover:text-slate-900 disabled:opacity-50"
        @click="runCommand(q)"
      >
        {{ q }}
      </button>
    </div>

    <div class="overflow-hidden rounded-2xl border border-slate-800 bg-slate-950 shadow-sm">
      <div ref="outputEl" class="h-[460px] overflow-y-auto p-4 font-mono text-xs leading-relaxed">
        <div
          v-for="(ln, idx) in lines"
          :key="idx"
          class="whitespace-pre-wrap break-all"
          :class="
            ln.type === 'cmd'
              ? 'mt-2 font-semibold text-emerald-400'
              : ln.type === 'err'
                ? 'text-red-400'
                : ln.type === 'meta'
                  ? 'text-slate-400'
                  : 'text-slate-100'
          "
        >
          {{ ln.text }}
        </div>
      </div>

      <form class="flex items-center gap-2 border-t border-slate-800 bg-slate-900 px-4 py-3" @submit.prevent="runCommand()">
        <span class="shrink-0 font-mono text-xs text-emerald-400">{{ cwd }} $</span>
        <input
          ref="inputEl"
          v-model="cmdInput"
          :disabled="running"
          autofocus
          placeholder="输入命令后按回车执行（支持方向键切换历史命令）..."
          class="flex-1 bg-transparent font-mono text-xs text-white placeholder-slate-500 focus:outline-none"
          @keydown="onKeyDown"
        />
        <button
          v-if="!running"
          type="submit"
          class="inline-flex items-center gap-1 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-500"
        >
          <Play class="h-3 w-3" /> 执行
        </button>
        <button
          v-else
          type="button"
          class="inline-flex items-center gap-1 rounded-lg bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-500"
          @click="stopRunning"
        >
          <Square class="h-3 w-3" /> 中止
        </button>
      </form>
    </div>
  </div>
</template>
