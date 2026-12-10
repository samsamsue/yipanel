<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { History, Search, RefreshCw } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, type AuditLog } from '../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

const audits = ref<AuditLog[]>([])
const loading = ref(false)
const ready = ref(false)
const search = ref('')
const statusFilter = ref<'all' | 'ok' | 'fail'>('all')

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<{ audits: AuditLog[] }>('/api/audits?limit=150')
    audits.value = res.audits || []
  } catch (e: any) {
    emit('toast', e.message || '加载审计日志失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  return audits.value.filter((a) => {
    if (statusFilter.value === 'ok' && a.status !== 'ok') return false
    if (statusFilter.value === 'fail' && a.status === 'ok') return false
    if (!q) return true
    return (
      a.action.toLowerCase().includes(q) ||
      a.target.toLowerCase().includes(q) ||
      a.detail.toLowerCase().includes(q) ||
      a.ip.toLowerCase().includes(q)
    )
  })
})

function fmtTime(ts: number) {
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="table" :rows="7" />
  <div v-else class="space-y-5">
    <!-- Toolbar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <div class="relative">
          <Search class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input
            v-model="search"
            placeholder="搜索操作、对象、详情或 IP..."
            class="w-64 rounded-xl border border-slate-200 bg-white py-2 pr-3 pl-9 text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>
        <div class="inline-flex rounded-xl border border-slate-200 bg-white p-1 text-xs">
          <button
            v-for="f in [
              { id: 'all', label: '全部' },
              { id: 'ok', label: '成功' },
              { id: 'fail', label: '失败 / 拦截' },
            ]"
            :key="f.id"
            class="rounded-lg px-3 py-1 font-medium transition"
            :class="statusFilter === f.id ? 'bg-slate-900 text-white' : 'text-slate-600 hover:text-slate-900'"
            @click="statusFilter = f.id as any"
          >
            {{ f.label }}
          </button>
        </div>
      </div>

      <button
        :disabled="loading"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="load"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
      </button>
    </div>

    <!-- Table -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div v-if="filtered.length === 0" class="py-14 text-center">
        <History class="mx-auto h-8 w-8 text-slate-300" />
        <p class="mt-3 text-sm font-medium text-slate-700">没有匹配的审计记录</p>
      </div>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] text-slate-500">
            <tr>
              <th class="px-5 py-3 font-medium">时间</th>
              <th class="px-5 py-3 font-medium">操作</th>
              <th class="px-5 py-3 font-medium">对象</th>
              <th class="px-5 py-3 font-medium">状态</th>
              <th class="px-5 py-3 font-medium">详情</th>
              <th class="px-5 py-3 font-medium">来源 IP</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="a in filtered" :key="a.id" class="hover:bg-slate-50/60">
              <td class="whitespace-nowrap px-5 py-2.5 font-mono text-[11px] text-slate-500">{{ fmtTime(a.created_at) }}</td>
              <td class="px-5 py-2.5 font-mono text-slate-800">{{ a.action }}</td>
              <td class="px-5 py-2.5 text-slate-700">{{ a.target }}</td>
              <td class="px-5 py-2.5">
                <span class="rounded px-1.5 py-0.5 text-[11px] font-medium" :class="a.status === 'ok' ? 'bg-emerald-50 text-emerald-700' : 'bg-red-50 text-red-700'">
                  {{ a.status }}
                </span>
              </td>
              <td class="max-w-md truncate px-5 py-2.5 text-slate-500" :title="a.detail">{{ a.detail }}</td>
              <td class="px-5 py-2.5 font-mono text-[11px] text-slate-500">{{ a.ip }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
