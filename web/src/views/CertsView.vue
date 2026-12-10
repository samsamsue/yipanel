<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { ShieldCheck, ShieldAlert, RefreshCw, Search, Upload, Trash2 } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, type CertInfo } from '../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const certs = ref<CertInfo[]>([])
const loading = ref(false)
const ready = ref(false)
const search = ref('')
const deleting = ref('')

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<{ certs: CertInfo[] }>('/api/certs')
    certs.value = res.certs || []
  } catch (e: any) {
    emit('toast', e.message || '加载证书失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

async function removeCustomCert(c: CertInfo) {
  if (!c.name) return
  if (!await askConfirm(`确定删除自定义证书「${c.name}」（${c.domain}）吗？`)) return
  deleting.value = c.name
  try {
    await apiFetch(`/api/certs/custom/${encodeURIComponent(c.name)}`, { method: 'DELETE' })
    emit('toast', `已删除自定义证书 ${c.name}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message || '删除失败', 'err')
  } finally {
    deleting.value = ''
  }
}

const filtered = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return certs.value
  return certs.value.filter(
    (c) =>
      c.domain.toLowerCase().includes(q) ||
      c.issuer.toLowerCase().includes(q) ||
      (c.name || '').toLowerCase().includes(q),
  )
})

const validCnt = computed(() => certs.value.filter((c) => c.status === 'valid').length)
const warnCnt = computed(() => certs.value.filter((c) => c.status !== 'valid').length)

function fmtDate(ts: number) {
  if (!ts) return '-'
  return new Date(ts * 1000).toLocaleDateString('zh-CN', { year: 'numeric', month: '2-digit', day: '2-digit' })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="table" :rows="5" />
  <div v-else class="space-y-5">
    <!-- Toolbar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-3">
        <div class="relative">
          <Search class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input
            v-model="search"
            placeholder="搜索域名、标识名或颁发机构..."
            class="w-64 rounded-xl border border-slate-200 bg-white py-2 pr-3 pl-9 text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>
        <div class="flex items-center gap-2 text-xs">
          <span class="rounded-lg bg-emerald-50 px-2.5 py-1 font-medium text-emerald-700">正常 {{ validCnt }}</span>
          <span v-if="warnCnt > 0" class="rounded-lg bg-amber-100 px-2.5 py-1 font-medium text-amber-800">预警/过期 {{ warnCnt }}</span>
        </div>
      </div>

      <div class="flex items-center gap-2">
        <button
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-800"
          @click="router.push('/certs/upload')"
        >
          <Upload class="h-3.5 w-3.5" /> 上传自定义证书
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
          @click="load"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
        </button>
      </div>
    </div>

    <!-- Empty -->
    <div v-if="!filtered.length" class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center">
      <ShieldCheck class="mx-auto mb-2.5 h-8 w-8 text-slate-300" />
      <p class="text-sm font-medium text-slate-700">暂无已签发或上传的 SSL 证书</p>
      <p class="mt-1 text-xs text-slate-500">启用公网域名站点后 Caddy 会自动签发 Let's Encrypt 证书，或点击右上角手动上传自定义证书。</p>
    </div>

    <!-- Table -->
    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] font-medium text-slate-500">
            <tr>
              <th class="px-5 py-3">主域名 / SAN</th>
              <th class="px-4 py-3">来源</th>
              <th class="px-4 py-3">颁发机构</th>
              <th class="px-4 py-3">有效期至</th>
              <th class="px-4 py-3">剩余天数</th>
              <th class="px-4 py-3 text-right">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="c in filtered" :key="c.path" class="hover:bg-slate-50/50">
              <td class="px-5 py-3.5">
                <div class="flex items-center gap-2 font-mono font-medium text-slate-900">
                  <ShieldCheck v-if="c.status === 'valid'" class="h-4 w-4 text-emerald-600" />
                  <ShieldAlert v-else class="h-4 w-4 text-amber-600" />
                  <span>{{ c.domain }}</span>
                  <span v-if="c.name" class="rounded bg-indigo-50 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700">
                    {{ c.name }}
                  </span>
                </div>
                <div v-if="c.sans && c.sans.length > 1" class="mt-0.5 pl-6 text-[11px] text-slate-400">
                  SAN: {{ c.sans.join(', ') }}
                </div>
              </td>
              <td class="px-4 py-3.5">
                <span
                  class="rounded-md px-2 py-0.5 text-[11px] font-medium"
                  :class="c.source === 'custom' ? 'bg-indigo-50 text-indigo-700' : 'bg-slate-100 text-slate-600'"
                >
                  {{ c.source === 'custom' ? '自定义上传' : 'ACME 自动' }}
                </span>
              </td>
              <td class="px-4 py-3.5 text-slate-600">{{ c.issuer || '-' }}</td>
              <td class="px-4 py-3.5 font-mono text-slate-600">{{ fmtDate(c.not_after) }}</td>
              <td class="px-4 py-3.5">
                <span
                  class="rounded-md px-2 py-0.5 font-mono text-[11px] font-medium"
                  :class="
                    c.status === 'expired'
                      ? 'bg-red-100 text-red-700'
                      : c.status === 'expiring'
                        ? 'bg-amber-100 text-amber-800'
                        : 'bg-emerald-50 text-emerald-700'
                  "
                >
                  {{ c.days_left < 0 ? `已过期 ${-c.days_left} 天` : `${c.days_left} 天` }}
                </span>
              </td>
              <td class="px-4 py-3.5 text-right">
                <button
                  v-if="c.source === 'custom' && c.name"
                  :disabled="deleting === c.name"
                  class="inline-flex items-center gap-1 rounded-lg border border-red-200 px-2.5 py-1 text-[11px] text-red-600 hover:bg-red-50 disabled:opacity-50"
                  @click="removeCustomCert(c)"
                >
                  <Trash2 class="h-3 w-3" /> 删除
                </button>
                <span v-else class="text-[11px] text-slate-400">自动续签</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
