<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, computed, onMounted, onUnmounted, nextTick } from 'vue'
import { HardDrive, Download, Trash2, Sparkles, RefreshCw, Search, Terminal, X } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, apiUrl } from '../api'

interface ImageItem {
  id: string
  short_id: string
  repo_tags: string[]
  size_bytes: number
  size_mb: number
  created: number
  dangling: boolean
  in_use: boolean
  containers?: string[]
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

const available = ref(true)
const images = ref<ImageItem[]>([])
const totalSizeMB = ref(0)
const danglingCount = ref(0)
const unusedCount = ref(0)
const loading = ref(false)
const ready = ref(false)
const pruning = ref(false)
const busyId = ref('')
const search = ref('')
const filter = ref<'all' | 'in_use' | 'unused' | 'dangling'>('all')

// Pull image SSE state
const pullName = ref('')
const pullModal = ref({ open: false, image: '', lines: [] as string[], done: false, failed: false })
const pullEl = ref<HTMLElement | null>(null)
let pullEs: EventSource | null = null

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<any>('/api/docker/images')
    available.value = Boolean(res.available)
    images.value = res.images || []
    totalSizeMB.value = res.total_size_mb || 0
    danglingCount.value = res.dangling_count || 0
    unusedCount.value = res.unused_count || 0
  } catch (e: any) {
    emit('toast', e.message || '加载镜像列表失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

function closePullModal() {
  if (pullEs) {
    pullEs.close()
    pullEs = null
  }
  pullModal.value.open = false
}

onUnmounted(closePullModal)

function startPull() {
  const img = pullName.value.trim()
  if (!img) {
    emit('toast', '请输入要拉取的镜像名，如 nginx:alpine', 'err')
    return
  }
  closePullModal()
  pullModal.value = { open: true, image: img, lines: [], done: false, failed: false }
  pullEs = new EventSource(apiUrl(`/api/docker/images/pull/stream?image=${encodeURIComponent(img)}`))
  pullEs.onmessage = (ev) => {
    try {
      pullModal.value.lines.push(JSON.parse(ev.data))
    } catch {
      pullModal.value.lines.push(ev.data)
    }
    nextTick(() => {
      if (pullEl.value) pullEl.value.scrollTop = pullEl.value.scrollHeight
    })
  }
  pullEs.addEventListener('done', (ev: any) => {
    try {
      const payload = JSON.parse(ev.data)
      pullModal.value.failed = payload.status !== 'ok'
    } catch {
      // ignore
    }
    pullModal.value.done = true
    if (pullEs) {
      pullEs.close()
      pullEs = null
    }
    if (!pullModal.value.failed) {
      pullName.value = ''
      emit('toast', `镜像 ${img} 拉取完成`)
      load()
    }
  })
  pullEs.onerror = () => {
    if (!pullModal.value.done) {
      pullModal.value.done = true
      pullModal.value.failed = true
    }
    if (pullEs) {
      pullEs.close()
      pullEs = null
    }
  }
}

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return images.value.filter((im) => {
    if (filter.value === 'in_use' && !im.in_use) return false
    if (filter.value === 'unused' && im.in_use) return false
    if (filter.value === 'dangling' && !im.dangling) return false
    if (!q) return true
    return (
      im.short_id.toLowerCase().includes(q) ||
      im.repo_tags.some(t => t.toLowerCase().includes(q)) ||
      (im.containers || []).some(c => c.toLowerCase().includes(q))
    )
  })
})

async function removeImage(im: ImageItem) {
  const tag = im.repo_tags[0] || im.short_id
  const msg = im.in_use
    ? `镜像「${tag}」当前正被容器 (${(im.containers || []).join(', ')}) 使用，确定要强制删除吗？`
    : `确定删除镜像「${tag}」(${fmtMB(im.size_mb)}) 吗？`
  if (!await askConfirm(msg)) return

  busyId.value = im.id
  try {
    await apiFetch(`/api/docker/images/${encodeURIComponent(im.short_id)}?force=${im.in_use ? '1' : '0'}`, {
      method: 'DELETE',
    })
    emit('toast', `已删除镜像 ${tag}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    busyId.value = ''
  }
}

async function pruneImages(all: boolean) {
  const desc = all
    ? `确定清理全部未使用的镜像（当前 ${unusedCount.value} 个）以释放磁盘空间吗？（运行中容器使用的镜像不受影响）`
    : `确定清理全部悬空 (<none>) 镜像（当前 ${danglingCount.value} 个）吗？`
  if (!await askConfirm(desc)) return

  pruning.value = true
  try {
    const res = await apiFetch<{ deleted: number; reclaimed_mb: number }>('/api/docker/images/prune', {
      method: 'POST',
      body: JSON.stringify({ all }),
    })
    emit('toast', `清理完成：移除 ${res.deleted} 条镜像记录，释放 ${fmtMB(res.reclaimed_mb)}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    pruning.value = false
  }
}

function fmtMB(mb: number) {
  if (mb >= 1024) return `${(mb / 1024).toFixed(2)} GB`
  return `${mb.toFixed(1)} MB`
}

function fmtDate(ts: number) {
  if (!ts) return '-'
  return new Date(ts * 1000).toLocaleDateString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="table" :rows="6" />
  <div v-else class="space-y-5">
    <!-- Offline banner -->
    <div v-if="!available" class="rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-800">
      当前未检测到本机 Docker Socket，无法管理本地镜像。
    </div>

    <!-- Summary KPI Cards -->
    <div class="grid grid-cols-2 gap-3.5 lg:grid-cols-4">
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-xs text-slate-500">本地镜像总数</div>
        <div class="mt-1.5 text-2xl font-semibold text-slate-900">{{ images.length }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-xs text-slate-500">镜像总占用</div>
        <div class="mt-1.5 font-mono text-2xl font-semibold text-slate-900">{{ fmtMB(totalSizeMB) }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-xs text-slate-500">未使用镜像</div>
        <div class="mt-1.5 flex items-baseline gap-2">
          <span class="text-2xl font-semibold text-slate-900">{{ unusedCount }}</span>
          <span class="text-xs text-slate-400">可随时释放</span>
        </div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-xs text-slate-500">悬空镜像 (&lt;none&gt;)</div>
        <div class="mt-1.5 flex items-baseline gap-2">
          <span class="text-2xl font-semibold" :class="danglingCount > 0 ? 'text-amber-600' : 'text-slate-900'">{{ danglingCount }}</span>
          <span class="text-xs text-slate-400">构建遗留层</span>
        </div>
      </div>
    </div>

    <!-- Pull Bar + Prune Actions -->
    <div class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200/80 bg-white p-4">
      <form class="flex min-w-[260px] flex-1 items-center gap-2" @submit.prevent="startPull">
        <input
          v-model="pullName"
          :disabled="!available"
          placeholder="输入镜像名拉取，如 nginx:alpine、redis:7-alpine、mysql:8.0"
          class="w-full max-w-md rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none disabled:bg-slate-50"
        />
        <button
          type="submit"
          :disabled="!available"
          class="inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-40"
        >
          <Download class="h-3.5 w-3.5" /> 拉取镜像
        </button>
      </form>

      <div class="flex flex-wrap items-center gap-2">
        <button
          :disabled="!available || pruning"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
          @click="pruneImages(false)"
        >
          <Sparkles class="h-3.5 w-3.5 text-amber-500" /> 清理悬空 ({{ danglingCount }})
        </button>
        <button
          :disabled="!available || pruning"
          class="inline-flex items-center gap-1.5 rounded-xl border border-red-200 bg-red-50/60 px-3 py-2 text-xs font-medium text-red-700 hover:bg-red-100 disabled:opacity-40"
          @click="pruneImages(true)"
        >
          <Trash2 class="h-3.5 w-3.5" /> 清理未使用 ({{ unusedCount }})
        </button>
      </div>
    </div>

    <!-- Search & Filter Toolbar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <div class="relative">
          <Search class="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
          <input
            v-model="search"
            placeholder="搜索镜像名、ID 或关联容器..."
            class="w-60 rounded-xl border border-slate-200 bg-white py-2 pr-3 pl-8 text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>
        <div class="inline-flex rounded-xl border border-slate-200 bg-white p-1 text-xs">
          <button
            v-for="f in [
              { id: 'all', label: '全部' },
              { id: 'in_use', label: '使用中' },
              { id: 'unused', label: '未使用' },
              { id: 'dangling', label: '悬空' },
            ]"
            :key="f.id"
            class="rounded-lg px-3 py-1 font-medium transition"
            :class="filter === f.id ? 'bg-slate-900 text-white' : 'text-slate-600 hover:text-slate-900'"
            @click="filter = f.id as any"
          >
            {{ f.label }}
          </button>
        </div>
      </div>

      <button
        :disabled="loading"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="load"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
      </button>
    </div>

    <!-- Images Table -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div v-if="filtered.length === 0" class="py-14 text-center">
        <HardDrive class="mx-auto h-8 w-8 text-slate-300" />
        <p class="mt-3 text-sm font-medium text-slate-700">没有匹配的本地镜像</p>
      </div>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] text-slate-500">
            <tr>
              <th class="px-5 py-3 font-medium">镜像名称 / Tag</th>
              <th class="px-4 py-3 font-medium">ID</th>
              <th class="px-4 py-3 font-medium">大小</th>
              <th class="px-4 py-3 font-medium">状态 / 关联容器</th>
              <th class="px-4 py-3 font-medium">创建时间</th>
              <th class="px-5 py-3 text-right font-medium">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="im in filtered" :key="im.id" class="hover:bg-slate-50/60">
              <td class="px-5 py-3">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span
                    v-for="tag in im.repo_tags"
                    :key="tag"
                    class="font-mono font-medium"
                    :class="im.dangling ? 'rounded bg-amber-100 px-1.5 py-0.5 text-[11px] text-amber-800' : 'text-slate-900'"
                  >
                    {{ tag }}
                  </span>
                </div>
              </td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-500">{{ im.short_id }}</td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-[11px] font-medium text-slate-700">{{ fmtMB(im.size_mb) }}</td>
              <td class="px-4 py-3">
                <div v-if="im.in_use" class="flex flex-wrap items-center gap-1">
                  <span class="rounded bg-emerald-50 px-1.5 py-0.5 text-[11px] font-medium text-emerald-700">使用中</span>
                  <span
                    v-for="c in im.containers || []"
                    :key="c"
                    class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-600"
                  >
                    {{ c }}
                  </span>
                </div>
                <span v-else class="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-500">未使用</span>
              </td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-[11px] text-slate-400">{{ fmtDate(im.created) }}</td>
              <td class="whitespace-nowrap px-5 py-3 text-right">
                <button
                  :disabled="busyId === im.id"
                  class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600 disabled:opacity-40"
                  :title="im.in_use ? '强制删除镜像' : '删除镜像'"
                  @click="removeImage(im)"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Live Image Pull Progress Terminal Modal -->
    <div v-if="pullModal.open" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="pullModal.done && closePullModal()">
      <div class="flex h-[70vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl bg-slate-950 text-slate-100 shadow-2xl">
        <div class="flex items-center justify-between border-b border-slate-800 px-5 py-3">
          <div class="flex items-center gap-2">
            <Terminal class="h-4 w-4 text-emerald-400" />
            <span class="font-mono text-xs text-slate-200">拉取镜像 · {{ pullModal.image }}</span>
            <span v-if="!pullModal.done" class="rounded bg-sky-900/80 px-2 py-0.5 text-[10px] text-sky-300">下载中...</span>
            <span v-else-if="pullModal.failed" class="rounded bg-red-900/80 px-2 py-0.5 text-[10px] text-red-300">失败</span>
            <span v-else class="rounded bg-emerald-900/80 px-2 py-0.5 text-[10px] text-emerald-300">完成</span>
          </div>
          <button class="rounded p-1 text-slate-400 hover:text-white" @click="closePullModal"><X class="h-4 w-4" /></button>
        </div>
        <div ref="pullEl" class="flex-1 overflow-auto p-4 font-mono text-[11px] leading-relaxed text-slate-200">
          <div v-if="pullModal.lines.length === 0" class="text-slate-500">正在连接镜像仓库...</div>
          <div v-for="(ln, idx) in pullModal.lines" :key="idx" class="whitespace-pre-wrap break-all">{{ ln }}</div>
        </div>
      </div>
    </div>
  </div>
</template>
