<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, computed, onMounted, onUnmounted, nextTick } from 'vue'
import { useRouter } from 'vue-router'
import { Server, Box, Play, Square, RotateCw, Terminal, SquareTerminal, Trash2, RefreshCw, Search, X } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, apiUrl, type RuntimeStatus, type ContainerSummary } from '../api'

const router = useRouter()
const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

const caddyRuntime = ref<RuntimeStatus | null>(null)
const containers = ref<ContainerSummary[]>([])
const dockerInfo = ref<any>(null)
const loading = ref(false)
const ready = ref(false)
const busyKey = ref('')
const search = ref('')
const stateFilter = ref<'all' | 'running' | 'stopped'>('all')

interface ContainerStat {
  id: string
  name: string
  cpu_percent: number
  mem_used_mb: number
  mem_limit_mb: number
  mem_percent: number
  net_rx_mb: number
  net_tx_mb: number
  pids: number
}
const containerStats = ref<Record<string, ContainerStat>>({})
const statsLoading = ref(false)
let statsTimer: any = null

async function loadStats() {
  if (!containers.value.some((c) => c.state === 'running')) return
  statsLoading.value = true
  try {
    const res = await apiFetch<{ available: boolean; stats: Record<string, ContainerStat> }>('/api/docker/containers/stats')
    if (res.available && res.stats) {
      containerStats.value = res.stats
    }
  } catch {
    // ignore transient stats failures
  } finally {
    statsLoading.value = false
  }
}

function fmtMem(mb: number): string {
  if (mb >= 1024) return `${(mb / 1024).toFixed(1)}G`
  return `${mb.toFixed(mb >= 100 ? 0 : 1)}M`
}

function statBarColor(pct: number): string {
  if (pct >= 90) return 'bg-red-500'
  if (pct >= 75) return 'bg-amber-500'
  return 'yp-accent-bg'
}

// Live container logs modal
const logModal = ref({ open: false, container: '', lines: [] as string[] })
const logEl = ref<HTMLElement | null>(null)
let logEs: EventSource | null = null

async function load() {
  loading.value = true
  try {
    const [rtRes, cRes] = await Promise.all([
      apiFetch<any>('/api/runtimes'),
      apiFetch<{ available: boolean; containers: ContainerSummary[] }>('/api/docker/containers').catch(() => ({ available: false, containers: [] })),
    ])
    const list: RuntimeStatus[] = rtRes.runtimes || []
    caddyRuntime.value = list.find(r => r.container === 'ypanel-caddy') || null
    dockerInfo.value = rtRes.docker
    containers.value = cRes.containers || []
    loadStats()
  } catch (e: any) {
    emit('toast', e.message || '加载容器信息失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(() => {
  load()
  statsTimer = setInterval(loadStats, 10000)
})

function closeLogs() {
  if (logEs) {
    logEs.close()
    logEs = null
  }
  logModal.value.open = false
}

onUnmounted(() => {
  closeLogs()
  if (statsTimer) clearInterval(statsTimer)
})

function openLogs(name: string) {
  closeLogs()
  logModal.value = { open: true, container: name, lines: [] }
  logEs = new EventSource(apiUrl(`/api/docker/containers/${encodeURIComponent(name)}/logs/stream?tail=150`))
  logEs.onmessage = (ev) => {
    try {
      logModal.value.lines.push(JSON.parse(ev.data))
    } catch {
      logModal.value.lines.push(ev.data)
    }
    if (logModal.value.lines.length > 600) {
      logModal.value.lines.splice(0, logModal.value.lines.length - 600)
    }
    nextTick(() => {
      if (logEl.value) logEl.value.scrollTop = logEl.value.scrollHeight
    })
  }
}

const filteredContainers = computed(() => {
  const q = search.value.trim().toLowerCase()
  return containers.value.filter((c) => {
    if (stateFilter.value === 'running' && c.state !== 'running') return false
    if (stateFilter.value === 'stopped' && c.state === 'running') return false
    if (!q) return true
    return c.name.toLowerCase().includes(q) || c.image.toLowerCase().includes(q)
  })
})

async function ensureCaddy(recreate = false) {
  if (recreate && !await askConfirm('确定重建 ypanel-caddy 容器以加载最新 DNS 凭据/镜像吗？（会短暂断开几秒）')) return
  busyKey.value = recreate ? 'caddy-recreate' : 'caddy-start'
  try {
    await apiFetch('/api/runtimes/caddy/ensure', {
      method: 'POST',
      body: JSON.stringify({ recreate }),
    })
    emit('toast', recreate ? 'Caddy 已重建并加载最新 DNS 凭据' : 'Caddy 引擎容器已启动就绪')
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    busyKey.value = ''
  }
}

async function runAction(ct: ContainerSummary, action: 'start' | 'stop' | 'restart') {
  busyKey.value = `${ct.id}:${action}`
  try {
    await apiFetch(`/api/docker/containers/${encodeURIComponent(ct.name)}/${action}`, { method: 'POST' })
    const map = { start: '已启动', stop: '已停止', restart: '已重启' }
    emit('toast', `容器 ${ct.name} ${map[action]}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    busyKey.value = ''
  }
}

async function removeContainer(ct: ContainerSummary) {
  const force = ct.state === 'running'
  if (!await askConfirm(`确定${force ? '强制停止并' : ''}删除容器「${ct.name}」吗？（持久化数据卷不会被删除）`)) return
  busyKey.value = `${ct.id}:rm`
  try {
    await apiFetch(`/api/docker/containers/${encodeURIComponent(ct.name)}?force=${force ? '1' : '0'}`, { method: 'DELETE' })
    emit('toast', `已删除容器 ${ct.name}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    busyKey.value = ''
  }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="containers" />
  <div v-else class="space-y-6">
    <!-- Docker offline banner -->
    <div v-if="dockerInfo && !dockerInfo.available" class="rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-800">
      当前未检测到本机 Docker Socket。部署到 Linux 服务器后，可在此一键管理 Caddy 引擎与宿主机全部容器。
    </div>

    <!-- Core Gateway Engine (Caddy only; all app runtimes live cleanly in Environment Workshop) -->
    <section v-if="caddyRuntime" class="rounded-2xl border border-slate-200/80 bg-white p-5">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex items-start gap-3.5">
          <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-slate-900 text-white">
            <Server class="h-5 w-5" />
          </div>
          <div>
            <div class="flex items-center gap-2">
              <h2 class="text-sm font-semibold text-slate-900">Caddy 核心反代引擎</h2>
              <span
                class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium"
                :class="caddyRuntime.running ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-600'"
              >
                <span class="h-1.5 w-1.5 rounded-full" :class="caddyRuntime.running ? 'bg-emerald-500' : 'bg-slate-400'" />
                {{ caddyRuntime.running ? '运行中' : caddyRuntime.exists ? '已停止' : '未创建' }}
              </span>
            </div>
            <p class="mt-0.5 font-mono text-[11px] text-slate-500">
              {{ caddyRuntime.container }} · {{ caddyRuntime.image }} · 内存上限 {{ caddyRuntime.mem_limit_mb }} MiB（PHP / Node / Python 等业务运行时请在「环境工坊」按栈管理）
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            v-if="caddyRuntime.running"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
            @click="openLogs('ypanel-caddy')"
          >
            <Terminal class="h-3.5 w-3.5" /> 引擎日志
          </button>
          <button
            v-if="caddyRuntime.exists"
            :disabled="busyKey === 'caddy-recreate' || !dockerInfo?.available"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
            @click="ensureCaddy(true)"
          >
            <RotateCw class="h-3.5 w-3.5" :class="{ 'animate-spin': busyKey === 'caddy-recreate' }" /> 重建加载 DNS 凭据
          </button>
          <button
            v-if="!caddyRuntime.running"
            :disabled="busyKey === 'caddy-start' || !dockerInfo?.available"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="ensureCaddy(false)"
          >
            <Play class="h-3.5 w-3.5" /> {{ caddyRuntime.exists ? '启动 Caddy' : '一键创建并启动' }}
          </button>
        </div>
      </div>
    </section>

    <!-- All Host Docker Containers -->
    <section class="space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 class="flex items-center gap-2 text-sm font-semibold text-slate-900">
          <Box class="h-4 w-4 text-slate-700" /> 宿主机全部 Docker 容器
          <span class="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] font-normal text-slate-600">{{ containers.length }}</span>
        </h2>

        <div class="flex flex-wrap items-center gap-2">
          <div class="relative">
            <Search class="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
            <input
              v-model="search"
              placeholder="搜索容器名或镜像..."
              class="w-52 rounded-xl border border-slate-200 bg-white py-1.5 pr-3 pl-8 text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div class="inline-flex rounded-xl border border-slate-200 bg-white p-0.5 text-xs">
            <button
              v-for="f in [
                { id: 'all', label: '全部' },
                { id: 'running', label: '运行中' },
                { id: 'stopped', label: '已停止' },
              ]"
              :key="f.id"
              class="rounded-lg px-2.5 py-1 font-medium transition"
              :class="stateFilter === f.id ? 'bg-slate-900 text-white' : 'text-slate-600 hover:text-slate-900'"
              @click="stateFilter = f.id as any"
            >
              {{ f.label }}
            </button>
          </div>
          <button
            :disabled="loading"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
            @click="load"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
          </button>
        </div>
      </div>

      <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
        <div v-if="filteredContainers.length === 0" class="py-12 text-center text-xs text-slate-400">
          暂无匹配的容器
        </div>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] text-slate-500">
              <tr>
                <th class="px-5 py-3 font-medium">容器名称</th>
                <th class="px-5 py-3 font-medium">镜像</th>
                <th class="px-5 py-3 font-medium">状态</th>
                <th class="px-5 py-3 font-medium">实时 CPU / 内存</th>
                <th class="px-5 py-3 font-medium">端口映射</th>
                <th class="px-5 py-3 font-medium">网络</th>
                <th class="px-5 py-3 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100">
              <tr v-for="ct in filteredContainers" :key="ct.id" class="hover:bg-slate-50/60">
                <td class="px-5 py-3">
                  <div class="flex items-center gap-2">
                    <span class="h-2 w-2 shrink-0 rounded-full" :class="ct.state === 'running' ? 'bg-emerald-500' : 'bg-slate-300'" />
                    <span class="font-mono font-medium text-slate-900">{{ ct.name }}</span>
                  </div>
                </td>
                <td class="max-w-[200px] truncate px-5 py-3 font-mono text-[11px] text-slate-600" :title="ct.image">{{ ct.image }}</td>
                <td class="whitespace-nowrap px-5 py-3 text-[11px] text-slate-600">{{ ct.status }}</td>
                <td class="min-w-[175px] px-5 py-3">
                  <div v-if="ct.state === 'running' && containerStats[ct.id]" class="space-y-1">
                    <div class="flex items-center justify-between gap-2 font-mono text-[10px] tabular-nums">
                      <span class="text-slate-600">CPU <strong class="text-slate-900">{{ containerStats[ct.id].cpu_percent.toFixed(1) }}%</strong></span>
                      <span class="text-slate-500">
                        <strong class="text-slate-800">{{ fmtMem(containerStats[ct.id].mem_used_mb) }}</strong><template v-if="containerStats[ct.id].mem_limit_mb > 0 && containerStats[ct.id].mem_limit_mb < 1048576"> / {{ fmtMem(containerStats[ct.id].mem_limit_mb) }}</template>
                      </span>
                    </div>
                    <div class="h-1.5 w-full overflow-hidden rounded-full bg-slate-100">
                      <div
                        class="h-full rounded-full transition-all duration-300"
                        :class="statBarColor(containerStats[ct.id].mem_percent)"
                        :style="{ width: Math.max(3, Math.min(100, containerStats[ct.id].mem_percent)) + '%' }"
                      />
                    </div>
                  </div>
                  <span v-else-if="ct.state === 'running'" class="text-[10px] text-slate-400">{{ statsLoading ? '采集中...' : '-' }}</span>
                  <span v-else class="text-[11px] text-slate-300">-</span>
                </td>
                <td class="px-5 py-3 font-mono text-[11px] text-slate-500">
                  {{ ct.ports && ct.ports.length ? ct.ports.join(', ') : '-' }}
                </td>
                <td class="px-5 py-3">
                  <div class="flex flex-wrap gap-1">
                    <span v-for="n in ct.networks || []" :key="n" class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-600">{{ n }}</span>
                  </div>
                </td>
                <td class="whitespace-nowrap px-5 py-3 text-right">
                  <div class="inline-flex items-center gap-1">
                    <button
                      v-if="ct.state !== 'running'"
                      :disabled="busyKey.startsWith(ct.id)"
                      class="rounded-lg p-1.5 text-emerald-600 hover:bg-emerald-50 disabled:opacity-40"
                      title="启动容器"
                      @click="runAction(ct, 'start')"
                    >
                      <Play class="h-3.5 w-3.5" />
                    </button>
                    <button
                      v-if="ct.state === 'running'"
                      :disabled="busyKey.startsWith(ct.id)"
                      class="rounded-lg p-1.5 text-amber-600 hover:bg-amber-50 disabled:opacity-40"
                      title="停止容器"
                      @click="runAction(ct, 'stop')"
                    >
                      <Square class="h-3.5 w-3.5" />
                    </button>
                    <button
                      :disabled="busyKey.startsWith(ct.id)"
                      class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900 disabled:opacity-40"
                      title="重启容器"
                      @click="runAction(ct, 'restart')"
                    >
                      <RotateCw class="h-3.5 w-3.5" />
                    </button>
                    <button
                      v-if="ct.state === 'running'"
                      class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
                      title="容器终端 (Exec)"
                      @click="router.push(`/containers/${encodeURIComponent(ct.name)}/terminal`)"
                    >
                      <SquareTerminal class="h-3.5 w-3.5" />
                    </button>
                    <button
                      class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
                      title="实时日志"
                      @click="openLogs(ct.name)"
                    >
                      <Terminal class="h-3.5 w-3.5" />
                    </button>
                    <button
                      :disabled="busyKey.startsWith(ct.id)"
                      class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600 disabled:opacity-40"
                      title="删除容器"
                      @click="removeContainer(ct)"
                    >
                      <Trash2 class="h-3.5 w-3.5" />
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </section>

    <!-- Single-Container Live Logs Modal -->
    <div v-if="logModal.open" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="closeLogs">
      <div class="flex h-[78vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl bg-slate-950 text-slate-100 shadow-2xl">
        <div class="flex items-center justify-between border-b border-slate-800 px-5 py-3">
          <div class="flex items-center gap-2">
            <Terminal class="h-4 w-4 text-emerald-400" />
            <span class="font-mono text-xs font-medium text-slate-200">容器实时日志 · {{ logModal.container }}</span>
          </div>
          <button class="rounded p-1 text-slate-400 hover:text-white" @click="closeLogs"><X class="h-4 w-4" /></button>
        </div>
        <div ref="logEl" class="flex-1 overflow-auto p-4 font-mono text-[11px] leading-relaxed text-slate-200">
          <div v-if="logModal.lines.length === 0" class="text-slate-500">等待容器日志输出...</div>
          <div v-for="(ln, idx) in logModal.lines" :key="idx" class="whitespace-pre-wrap break-all">{{ ln }}</div>
        </div>
      </div>
    </div>
  </div>
</template>
