<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { Plus, RefreshCw, Search, Globe, FolderOpen, ShieldCheck, ShieldAlert, FileCode, Terminal, Pencil, Trash2, ExternalLink, Layers } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, type Site } from '../api'
import SiteLogsModal from '../components/SiteLogsModal.vue'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const sites = ref<Site[]>([])
const loading = ref(false)
const ready = ref(false)
const reloading = ref(false)
const search = ref('')
const filterType = ref<'all' | 'stack' | 'static' | 'proxy'>('all')

const logsOpen = ref(false)
const logsSite = ref<Site | null>(null)
const caddyPreview = ref<{ title: string; content: string } | null>(null)

async function refresh() {
  loading.value = true
  try {
    const sRes = await apiFetch<{ sites: Site[] }>('/api/sites')
    sites.value = sRes.sites || []
  } catch (e: any) {
    emit('toast', e.message || '加载站点失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(refresh)

const filteredSites = computed(() => {
  const q = search.value.trim().toLowerCase()
  return sites.value.filter((s) => {
    const isStackSite = Boolean(s.config?.stack_name) || s.type === 'php'
    if (filterType.value === 'stack' && !isStackSite) return false
    if (filterType.value === 'static' && s.type !== 'static') return false
    if (filterType.value === 'proxy' && (s.type !== 'proxy' || isStackSite)) return false
    if (!q) return true
    return (
      s.name.toLowerCase().includes(q) ||
      s.domains.some(d => d.toLowerCase().includes(q)) ||
      (s.config?.stack_name || '').toLowerCase().includes(q) ||
      (s.remark || '').toLowerCase().includes(q)
    )
  })
})

function openCreate() {
  router.push('/sites/new')
}

function openEdit(site: Site) {
  router.push(`/sites/${site.id}/edit`)
}

function openLogs(site: Site) {
  logsSite.value = site
  logsOpen.value = true
}

async function openCaddyfile(site: Site) {
  try {
    const res = await apiFetch<{ filename: string; caddyfile: string }>(`/api/sites/${site.id}/caddyfile`)
    caddyPreview.value = { title: res.filename, content: res.caddyfile }
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function toggleSite(site: Site) {
  try {
    await apiFetch(`/api/sites/${site.id}/toggle`, { method: 'POST' })
    emit('toast', `${site.name} 已${site.enabled ? '停用' : '启用'}`)
    refresh()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function deleteSite(site: Site) {
  if (!await askConfirm(`确定删除站点「${site.name}」吗？（网站目录内的业务文件不会被删除）`)) return
  try {
    await apiFetch(`/api/sites/${site.id}`, { method: 'DELETE' })
    emit('toast', `已删除站点 ${site.name}`)
    refresh()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function reloadCaddy() {
  reloading.value = true
  try {
    const res = await apiFetch<any>('/api/runtimes/caddy/reload', { method: 'POST' })
    if (res?.sync?.warning) emit('toast', res.sync.warning, 'ok')
    else emit('toast', 'Caddy 配置已校验并热重载成功')
    refresh()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    reloading.value = false
  }
}

function targetSummary(site: Site): string {
  if (site.type === 'proxy') {
    return (site.config.upstreams || []).join(', ') || '-'
  }
  const root = site.config.root_dir || site.domains[0] || `site-${site.id}`
  const sub = site.config.public_subdir ? `/${site.config.public_subdir}` : ''
  if (site.type === 'php') {
    const rt = site.config.stack_name
      ? `栈 ${site.config.stack_name} (PHP ${site.config.php_version || '8.2'})`
      : `PHP ${site.config.php_version || '8.2'}`
    return `${rt} · /var/www/${root}${sub}`
  }
  return `/var/www/${root}${sub}${site.config.spa_mode ? ' (SPA)' : ''}`
}

function siteHref(site: Site, domain: string): string {
  if (domain.startsWith('http://') || domain.startsWith('https://')) return domain
  if (domain.startsWith(':')) {
    const port = domain.slice(1)
    return `${window.location.protocol}//${window.location.hostname}${port === '80' ? ':8080' : ':' + port}/`
  }
  return (site.tls_mode === 'off' ? 'http://' : 'https://') + domain.replace(/^\*\./, '')
}

function tlsLabel(site: Site): { text: string; tone: string } {
  if (site.tls_mode === 'off') return { text: '仅 HTTP', tone: 'bg-slate-100 text-slate-600' }
  if (site.cert) {
    if (site.cert.status === 'expired') return { text: '证书已过期', tone: 'bg-red-100 text-red-700' }
    if (site.cert.status === 'expiring') return { text: `HTTPS · 剩 ${site.cert.days_left} 天`, tone: 'bg-amber-100 text-amber-700' }
    return { text: `HTTPS · 剩 ${site.cert.days_left} 天`, tone: 'bg-emerald-50 text-emerald-700' }
  }
  const modeMap: Record<string, string> = { auto: '自动 HTTPS', dns: 'DNS 泛域名', custom: '自定义证书' }
  return { text: modeMap[site.tls_mode] || 'HTTPS', tone: 'bg-sky-50 text-sky-700' }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="list" :rows="4" />
  <div v-else class="space-y-5">
    <!-- Toolbar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <div class="relative">
          <Search class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-slate-400" />
          <input
            v-model="search"
            placeholder="搜索域名、环境栈或备注..."
            class="w-60 rounded-xl border border-slate-200 bg-white py-2 pr-3 pl-9 text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>
        <div class="inline-flex rounded-xl border border-slate-200 bg-white p-1 text-xs">
          <button
            v-for="pill in [
              { id: 'all', label: '全部' },
              { id: 'stack', label: '环境栈' },
              { id: 'static', label: '静态' },
              { id: 'proxy', label: '反代' },
            ]"
            :key="pill.id"
            class="rounded-lg px-3 py-1 font-medium transition"
            :class="filterType === pill.id ? 'bg-slate-900 text-white' : 'text-slate-600 hover:text-slate-900'"
            @click="filterType = pill.id as any"
          >
            {{ pill.label }}
          </button>
        </div>
      </div>

      <div class="flex items-center gap-2">
        <button
          :disabled="reloading"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="reloadCaddy"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': reloading || loading }" /> 热重载 Caddy
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
          @click="openCreate"
        >
          <Plus class="h-4 w-4" /> 新建站点
        </button>
      </div>
    </div>

    <!-- Empty State -->
    <div v-if="filteredSites.length === 0" class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center">
      <Globe class="mx-auto h-8 w-8 text-slate-300" />
      <p class="mt-3 text-sm font-medium text-slate-700">还没有站点配置</p>
      <p class="mt-1 text-xs text-slate-500">支持直接绑定环境栈应用（PHP / Node / Python 等）、静态网站与自定义反代，全自动 HTTPS 零配置。</p>
      <button class="mt-4 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800" @click="openCreate">
        <Plus class="h-4 w-4" /> 创建第一个站点
      </button>
    </div>

    <!-- Sites List -->
    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="divide-y divide-slate-100">
        <div
          v-for="site in filteredSites"
          :key="site.id"
          class="flex flex-col justify-between gap-4 px-5 py-4 transition hover:bg-slate-50/70 sm:flex-row sm:items-center"
        >
          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex flex-wrap items-center gap-2">
              <span
                class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium"
                :class="{
                  'bg-violet-50 text-violet-700': Boolean(site.config?.stack_name) || site.type === 'php',
                  'bg-amber-50 text-amber-700': !site.config?.stack_name && site.type === 'static',
                  'bg-indigo-50 text-indigo-700': !site.config?.stack_name && site.type === 'proxy',
                }"
              >
                <Layers v-if="Boolean(site.config?.stack_name) || site.type === 'php'" class="h-3 w-3" />
                <FolderOpen v-else-if="site.type === 'static'" class="h-3 w-3" />
                <Globe v-else class="h-3 w-3" />
                {{ Boolean(site.config?.stack_name) || site.type === 'php' ? '环境栈' : site.type === 'static' ? '静态' : '反代' }}
              </span>

              <span class="truncate text-sm font-semibold text-slate-900" :class="{ 'line-through opacity-50': !site.enabled }">
                {{ site.name }}
              </span>

              <span class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium" :class="tlsLabel(site).tone">
                <ShieldAlert v-if="site.cert?.status === 'expired'" class="h-3 w-3" />
                <ShieldCheck v-else class="h-3 w-3" />
                {{ tlsLabel(site).text }}
              </span>

              <button
                v-if="site.config.stack_name"
                type="button"
                class="inline-flex items-center gap-1 rounded-md bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 hover:bg-emerald-100"
                title="点击前往环境工坊查看该环境栈"
                @click="router.push('/stacks')"
              >
                <Layers class="h-3 w-3" />
                环境栈: {{ site.config.stack_name }}
              </button>
            </div>

            <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-slate-500">
              <a
                v-for="d in site.domains"
                :key="d"
                :href="siteHref(site, d)"
                target="_blank"
                rel="noopener"
                class="inline-flex items-center gap-0.5 font-mono text-slate-700 hover:text-slate-950 hover:underline"
              >
                {{ d }} <ExternalLink class="h-2.5 w-2.5 opacity-50" />
              </a>
              <span class="text-slate-300">|</span>
              <span class="truncate font-mono text-[11px] text-slate-500">{{ targetSummary(site) }}</span>
              <span v-if="site.remark" class="text-[11px] text-slate-400">· {{ site.remark }}</span>
            </div>
          </div>

          <!-- Actions -->
          <div class="flex shrink-0 items-center gap-1.5">
            <button
              type="button"
              role="switch"
              :aria-checked="site.enabled"
              class="relative mr-2 inline-flex h-5 w-9 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors"
              :class="site.enabled ? 'bg-emerald-500' : 'bg-slate-200'"
              :title="site.enabled ? '点击停用' : '点击启用'"
              @click="toggleSite(site)"
            >
              <span
                class="pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow transition"
                :class="site.enabled ? 'translate-x-4' : 'translate-x-0'"
              />
            </button>

            <button class="rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-900" title="编辑站点" @click="openEdit(site)">
              <Pencil class="h-4 w-4" />
            </button>
            <button class="rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-900" title="查看 Caddyfile" @click="openCaddyfile(site)">
              <FileCode class="h-4 w-4" />
            </button>
            <button class="rounded-lg p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-900" title="实时日志" @click="openLogs(site)">
              <Terminal class="h-4 w-4" />
            </button>
            <button class="rounded-lg p-2 text-slate-400 hover:bg-red-50 hover:text-red-600" title="删除站点" @click="deleteSite(site)">
              <Trash2 class="h-4 w-4" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Modals -->
    <SiteLogsModal :open="logsOpen" :site="logsSite" @close="logsOpen = false" />

    <!-- Caddyfile Viewer Modal -->
    <div v-if="caddyPreview" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="caddyPreview = null">
      <div class="w-full max-w-2xl overflow-hidden rounded-2xl bg-slate-950 text-slate-100 shadow-2xl">
        <div class="flex items-center justify-between border-b border-slate-800 px-5 py-3">
          <span class="font-mono text-xs text-slate-300">{{ caddyPreview.title }}</span>
          <button class="text-xs text-slate-400 hover:text-white" @click="caddyPreview = null">关闭</button>
        </div>
        <pre class="max-h-[70vh] overflow-auto p-5 font-mono text-xs leading-relaxed text-emerald-300">{{ caddyPreview.content }}</pre>
      </div>
    </div>
  </div>
</template>
