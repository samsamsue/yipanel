<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, watch, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Globe, FolderOpen, ShieldCheck, Eye, Plus, Trash2, Box, RefreshCw, Layers, ArrowRight, Lock, Unlock } from 'lucide-vue-next'
import { apiFetch, type Site, type ContainerSummary, type StackBindTarget } from '../api'
import PageSkeleton from '../components/PageSkeleton.vue'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const ready = ref(false)
const editingSite = ref<Site | null>(null)
const isEdit = computed(() => Boolean(route.params.id))

const activeTab = ref<'basic' | 'tls' | 'advanced' | 'preview'>('basic')
const uiMode = ref<'stack' | 'static' | 'proxy'>('stack')
const initialUiMode = ref<'stack' | 'static' | 'proxy'>('stack')
const modeUnlocked = ref(false)
const saving = ref(false)
const errorMsg = ref('')
const previewText = ref('')
const previewLoading = ref(false)
const containers = ref<ContainerSummary[]>([])
const customCerts = ref<{ name: string; domain: string; days_left: number }[]>([])
const dockerAvailable = ref(false)
const stackTargets = ref<StackBindTarget[]>([])
const targetsLoading = ref(false)
const selectedTargetKey = ref('') // "<stack_name>::<container>"

const form = ref({
  name: '',
  domainsText: '',
  enabled: true,
  tls_mode: 'auto' as 'auto' | 'dns' | 'custom' | 'off',
  remark: '',
  extra_caddyfile: '',
  stack_name: '',
  php_upstream: '',
  // proxy
  upstreamsText: '127.0.0.1:8080',
  proxy_routes: [] as { path: string; upstream: string; strip_prefix?: boolean }[],
  custom_headers: [] as { key: string; value: string }[],
  proxy_timeout_sec: 0,
  max_body_mb: 0,
  sse_flush: false,
  preserve_host: true,
  insecure_upstream: false,
  // static / php stack
  root_dir: '',
  public_subdir: '',
  spa_mode: false,
  browse: false,
  cache_max_age: '7d',
  php_version: '8.2',
  rewrite_preset: 'default',
  custom_rewrite: '',
  block_sensitive: true,
  // shared
  compression: true,
  access_log: true,
  dns_provider: 'cloudflare',
  custom_cert_name: '',
  custom_cert_pem: '',
  custom_key_pem: '',
  basic_auth_plain: [] as { username: string; password: string }[],
})

function targetKey(t: StackBindTarget): string {
  return `${t.stack_name}::${t.container}`
}

const selectedTarget = computed<StackBindTarget | null>(() => {
  if (!selectedTargetKey.value) return null
  return stackTargets.value.find(t => targetKey(t) === selectedTargetKey.value) || null
})

// Effective backend site type derived dynamically from uiMode + selected stack runtime
const effectiveSiteType = computed<'php' | 'proxy' | 'static'>(() => {
  if (uiMode.value === 'static') return 'static'
  if (uiMode.value === 'proxy') return 'proxy'
  if (selectedTarget.value) return selectedTarget.value.site_type
  if (editingSite.value?.type === 'php' || form.value.php_upstream) return 'php'
  return 'proxy'
})

function runtimeBadge(runtime: string): { label: string; cls: string } {
  switch (runtime) {
    case 'php':
      return { label: 'PHP FastCGI', cls: 'bg-violet-100 text-violet-700' }
    case 'nodejs':
      return { label: 'Node.js', cls: 'bg-emerald-100 text-emerald-700' }
    case 'python':
      return { label: 'Python', cls: 'bg-sky-100 text-sky-700' }
    default:
      return { label: 'HTTP 容器', cls: 'bg-slate-200 text-slate-700' }
  }
}

function selectStackTarget(t: StackBindTarget, preserveExisting = false) {
  selectedTargetKey.value = targetKey(t)
  form.value.stack_name = t.stack_name
  if (!preserveExisting && !form.value.name) {
    form.value.name = t.stack_name
  }
  if (t.site_type === 'php') {
    form.value.php_upstream = t.upstream
    form.value.php_version = t.php_version || '8.2'
    if (!preserveExisting && !form.value.root_dir) {
      form.value.root_dir = t.default_root || t.stack_name
    }
  } else {
    form.value.php_upstream = ''
    if (!preserveExisting) {
      form.value.upstreamsText = t.upstream
    }
  }
}

async function initPage() {
  ready.value = false
  activeTab.value = 'basic'
  errorMsg.value = ''
  previewText.value = ''
  selectedTargetKey.value = ''
  editingSite.value = null
  modeUnlocked.value = false

  const siteIdParam = Number(route.params.id || 0)
  const [sitesRes, cRes, tRes] = await Promise.all([
    siteIdParam > 0 ? apiFetch<{ sites: Site[] }>('/api/sites').catch(() => ({ sites: [] })) : Promise.resolve({ sites: [] }),
    apiFetch<{ available: boolean; containers: ContainerSummary[] }>('/api/docker/containers').catch(() => ({ available: false, containers: [] })),
    apiFetch<{ targets: StackBindTarget[] }>('/api/stacks/targets').catch(() => ({ targets: [] })),
  ])

  dockerAvailable.value = cRes.available
  containers.value = (cRes.containers || []).filter(c => c.state === 'running')
  stackTargets.value = tRes.targets || []
  targetsLoading.value = false

  if (siteIdParam > 0) {
    const found = (sitesRes.sites || []).find(x => x.id === siteIdParam) || null
    if (!found) {
      emit('toast', `未找到 ID=${siteIdParam} 的站点`, 'err')
      router.replace('/sites')
      return
    }
    editingSite.value = found
  }

  if (editingSite.value) {
    const s = editingSite.value
    form.value = {
      name: s.name || '',
      domainsText: (s.domains || []).join('\n'),
      enabled: s.enabled,
      tls_mode: s.tls_mode || 'auto',
      remark: s.remark || '',
      extra_caddyfile: s.extra_caddyfile || '',
      stack_name: s.config.stack_name || '',
      php_upstream: s.config.php_upstream || '',
      upstreamsText: (s.config.upstreams || ['127.0.0.1:8080']).join('\n'),
      proxy_routes: (s.config.proxy_routes || []).map((r: any) => ({ path: r.path, upstream: r.upstream, strip_prefix: Boolean(r.strip_prefix) })),
      custom_headers: Object.entries(s.config.custom_headers || {}).map(([key, value]) => ({ key, value: String(value) })),
      proxy_timeout_sec: Number((s.config as any).proxy_timeout_sec || 0),
      max_body_mb: Number((s.config as any).max_body_mb || 0),
      sse_flush: (s.config as any).flush_interval === '-1',
      preserve_host: s.config.preserve_host ?? true,
      insecure_upstream: s.config.insecure_upstream ?? false,
      root_dir: s.config.root_dir || '',
      public_subdir: s.config.public_subdir ?? '',
      spa_mode: s.config.spa_mode ?? false,
      browse: s.config.browse ?? false,
      cache_max_age: s.config.cache_max_age || '7d',
      php_version: s.config.php_version || '8.2',
      rewrite_preset: s.config.rewrite_preset || 'default',
      custom_rewrite: s.config.custom_rewrite || '',
      block_sensitive: s.config.block_sensitive ?? true,
      compression: s.config.compression ?? true,
      access_log: s.config.access_log ?? true,
      dns_provider: s.config.dns_provider || 'cloudflare',
      custom_cert_name: s.config.custom_cert_name || '',
      custom_cert_pem: '',
      custom_key_pem: '',
      basic_auth_plain: (s.config.basic_auth || []).map(u => ({ username: u.username, password: '' })),
    }
    if (s.config.stack_name || s.type === 'php') {
      uiMode.value = 'stack'
    } else if (s.type === 'static') {
      uiMode.value = 'static'
    } else {
      uiMode.value = 'proxy'
    }
    initialUiMode.value = uiMode.value
  } else {
    form.value = {
      name: '',
      domainsText: '',
      enabled: true,
      tls_mode: 'auto',
      remark: '',
      extra_caddyfile: '',
      stack_name: '',
      php_upstream: '',
      upstreamsText: '127.0.0.1:8080',
      proxy_routes: [],
      custom_headers: [],
      proxy_timeout_sec: 0,
      max_body_mb: 0,
      sse_flush: false,
      preserve_host: true,
      insecure_upstream: false,
      root_dir: '',
      public_subdir: '',
      spa_mode: false,
      browse: false,
      cache_max_age: '7d',
      php_version: '8.2',
      rewrite_preset: 'default',
      custom_rewrite: '',
      block_sensitive: true,
      compression: true,
      access_log: true,
      dns_provider: 'cloudflare',
      custom_cert_name: '',
      custom_cert_pem: '',
      custom_key_pem: '',
      basic_auth_plain: [],
    }
    uiMode.value = 'stack'
  }

  if (editingSite.value && uiMode.value === 'stack') {
    const s = editingSite.value
    const match = stackTargets.value.find(t =>
      (s.config.php_upstream && t.upstream === s.config.php_upstream) ||
      (s.config.stack_name && t.stack_name === s.config.stack_name && t.site_type === s.type) ||
      (s.config.stack_name && t.stack_name === s.config.stack_name),
    )
    if (match) {
      selectStackTarget(match, true)
    }
  } else if (!editingSite.value) {
    const qStack = String(route.query.bindStack || '').trim()
    const qCtr = String(route.query.container || '').trim()
    const matchedQuery = qStack
      ? stackTargets.value.find(t => t.stack_name === qStack && (!qCtr || t.container === qCtr)) ||
        stackTargets.value.find(t => t.stack_name === qStack)
      : null
    if (matchedQuery) {
      uiMode.value = 'stack'
      selectStackTarget(matchedQuery)
    } else if (stackTargets.value.length > 0) {
      uiMode.value = 'stack'
      const first = stackTargets.value.find(t => t.running) || stackTargets.value[0]
      selectStackTarget(first)
    } else {
      uiMode.value = 'proxy'
    }
  }
  ready.value = true
}

onMounted(initPage)
watch(() => route.fullPath, () => {
  if (route.path === '/sites/new' || route.name === 'sites-edit') {
    initPage()
  }
})

function switchMode(mode: 'stack' | 'static' | 'proxy') {
  uiMode.value = mode
  if (mode === 'stack' && !selectedTarget.value && stackTargets.value.length > 0) {
    const first = stackTargets.value.find(t => t.running) || stackTargets.value[0]
    selectStackTarget(first)
  }
}

function buildPayload() {
  const domains = form.value.domainsText
    .split(/[\n,\s]+/)
    .map(s => s.trim())
    .filter(Boolean)
  const upstreams = form.value.upstreamsText
    .split(/[\n,]+/)
    .map(s => s.trim())
    .filter(Boolean)

  const siteType = effectiveSiteType.value
  const isStack = uiMode.value === 'stack'

  return {
    name: form.value.name.trim() || domains[0] || '',
    domains,
    type: siteType,
    enabled: form.value.enabled,
    tls_mode: form.value.tls_mode,
    remark: form.value.remark.trim(),
    extra_caddyfile: form.value.extra_caddyfile,
    basic_auth_plain: form.value.basic_auth_plain.filter(u => u.username.trim()),
    custom_cert_pem: form.value.custom_cert_pem,
    custom_key_pem: form.value.custom_key_pem,
    config: {
      stack_name: isStack ? form.value.stack_name.trim() : '',
      php_upstream: siteType === 'php' ? form.value.php_upstream.trim() : '',
      upstreams,
      proxy_routes: form.value.proxy_routes.filter(r => r.path.trim() && r.upstream.trim()),
      custom_headers: Object.fromEntries(form.value.custom_headers.filter(h => h.key.trim()).map(h => [h.key.trim(), h.value])),
      proxy_timeout_sec: Number(form.value.proxy_timeout_sec) || 0,
      max_body_mb: Number(form.value.max_body_mb) || 0,
      flush_interval: form.value.sse_flush ? '-1' : '',
      preserve_host: form.value.preserve_host,
      insecure_upstream: form.value.insecure_upstream,
      root_dir: form.value.root_dir.trim(),
      public_subdir: form.value.public_subdir.trim(),
      spa_mode: form.value.spa_mode,
      browse: form.value.browse,
      cache_max_age: form.value.cache_max_age,
      php_version: form.value.php_version,
      rewrite_preset: form.value.rewrite_preset,
      custom_rewrite: form.value.custom_rewrite,
      block_sensitive: form.value.block_sensitive,
      compression: form.value.compression,
      access_log: form.value.access_log,
      dns_provider: form.value.dns_provider,
      custom_cert_name: form.value.custom_cert_name.trim(),
    },
  }
}

async function loadPreview() {
  previewLoading.value = true
  errorMsg.value = ''
  try {
    const res = await apiFetch<{ caddyfile: string }>('/api/sites/preview', {
      method: 'POST',
      body: JSON.stringify(buildPayload()),
    })
    previewText.value = res.caddyfile
  } catch (e: any) {
    previewText.value = `# 无法预览: ${e.message}`
  } finally {
    previewLoading.value = false
  }
}

watch(activeTab, (t) => {
  if (t === 'preview') loadPreview()
})

function pickContainer(ct: ContainerSummary) {
  const firstPort = ct.ports[0]?.match(/(\d+)\/tcp/)?.[1] || '80'
  form.value.upstreamsText = `${ct.name}:${firstPort}`
}

async function handleSave() {
  if (uiMode.value === 'stack' && !selectedTarget.value && !form.value.php_upstream && !form.value.stack_name) {
    errorMsg.value = '请先选择一个环境栈服务，或切换为「静态网站 / 自定义反代」'
    return
  }
  saving.value = true
  errorMsg.value = ''
  try {
    const payload = buildPayload()
    let res: any
    if (editingSite.value) {
      res = await apiFetch(`/api/sites/${editingSite.value.id}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      })
    } else {
      res = await apiFetch('/api/sites', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
    }
    const warn = res?.sync?.warning ? `（${res.sync.warning}）` : '并已热重载 Caddy'
    emit('toast', `${editingSite.value ? '站点已更新' : '站点已创建'}${warn}`)
    router.push('/sites')
  } catch (e: any) {
    errorMsg.value = e.message || '保存失败'
  } finally {
    saving.value = false
  }
}

const modeMeta = computed(() => {
  if (uiMode.value === 'stack') {
    const stackLabel = form.value.stack_name ? `已绑定环境栈 ${form.value.stack_name}` : '按所选环境栈自动适配'
    const rt = selectedTarget.value ? ` · ${runtimeBadge(selectedTarget.value.runtime).label}` : (effectiveSiteType.value === 'php' ? ' · PHP FastCGI' : '')
    return { icon: Layers, label: '环境栈应用', desc: stackLabel + rt }
  }
  if (uiMode.value === 'static') {
    return { icon: FolderOpen, label: '静态网站', desc: 'HTML / Vue / SPA 静态文件服务' }
  }
  return { icon: Globe, label: '自定义反代', desc: '宿主机端口 / 外部地址 / 独立容器' }
})

async function requestUnlockMode() {
  if (!await askConfirm('确定解锁更改「接入方式」吗？\n\n切换接入方式会改变该站点的底层路由模式（如从环境栈切换为自定义反代或静态网站），保存后原模式专属配置将被清理；站点域名与 HTTPS 证书配置会保留。')) {
    return
  }
  modeUnlocked.value = true
}

function relockMode() {
  uiMode.value = initialUiMode.value
  modeUnlocked.value = false
}

const title = computed(() => (editingSite.value ? `编辑站点 · ${editingSite.value.name}` : '新建站点'))
</script>

<template>
  <div class="space-y-5">
    <!-- Top Breadcrumb Bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push('/sites')"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回站点管理
      </button>
      <div class="text-xs text-slate-400">{{ isEdit ? `正在编辑站点 #${route.params.id}` : '配置域名入口与自动 HTTPS' }}</div>
    </div>

    <PageSkeleton v-if="!ready" variant="settings" />

    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <!-- Header -->
      <div class="flex items-center justify-between border-b border-slate-100 px-6 py-4">
        <div>
          <h2 class="text-sm font-semibold text-slate-900">{{ title }}</h2>
          <p class="mt-0.5 text-xs text-slate-500">保存前自动语法校验，热生效不断流，失败自动回滚</p>
        </div>
      </div>

      <!-- Tabs -->
      <div class="flex gap-1 border-b border-slate-200 bg-slate-50/70 px-6 pt-2">
        <button
          v-for="tab in [
            { id: 'basic', label: '基础配置' },
            { id: 'tls', label: 'HTTPS / 证书' },
            { id: 'advanced', label: '访问控制 & 高级' },
            { id: 'preview', label: 'Caddyfile 预览' },
          ]"
          :key="tab.id"
          class="border-b-2 px-3 py-2 text-xs font-medium transition"
          :class="activeTab === tab.id ? 'border-slate-900 text-slate-900' : 'border-transparent text-slate-500 hover:text-slate-700'"
          @click="activeTab = tab.id as any"
        >
          {{ tab.label }}
        </button>
      </div>

      <!-- Body -->
      <div class="space-y-5 p-6">
        <div v-if="errorMsg" class="rounded-lg border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700">
          {{ errorMsg }}
        </div>

        <!-- TAB 1: BASIC -->
        <template v-if="activeTab === 'basic'">
          <!-- Language-agnostic 3-mode Selector (locked by default when editing existing site) -->
          <div>
            <div class="mb-2 flex items-center justify-between gap-2">
              <label class="block text-xs font-medium text-slate-700">接入方式</label>
              <button
                v-if="isEdit && modeUnlocked"
                type="button"
                class="inline-flex items-center gap-1 text-[11px] font-medium text-slate-500 hover:text-slate-900"
                @click="relockMode"
              >
                <Lock class="h-3 w-3" /> 取消更改并重新锁定
              </button>
            </div>

            <!-- Locked read-only badge on edit -->
            <div
              v-if="isEdit && !modeUnlocked"
              class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200 bg-slate-50/80 px-4 py-3"
            >
              <div class="flex items-center gap-3">
                <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-slate-900 text-white">
                  <component :is="modeMeta.icon" class="h-4 w-4" />
                </div>
                <div>
                  <div class="flex items-center gap-2">
                    <span class="text-xs font-semibold text-slate-900">{{ modeMeta.label }}</span>
                    <span class="inline-flex items-center gap-1 rounded-full bg-slate-200/80 px-2 py-0.5 text-[10px] font-medium text-slate-600">
                      <Lock class="h-2.5 w-2.5" /> 已锁定防误改
                    </span>
                  </div>
                  <div class="mt-0.5 text-[11px] text-slate-500">{{ modeMeta.desc }}</div>
                </div>
              </div>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-[11px] font-medium text-slate-600 hover:border-slate-300 hover:text-slate-900"
                @click="requestUnlockMode"
              >
                <Unlock class="h-3 w-3" /> 更改接入方式
              </button>
            </div>

            <!-- Full 3-card selector on create or after explicit unlock -->
            <div v-else class="space-y-2.5">
              <div
                v-if="isEdit && modeUnlocked"
                class="rounded-xl border border-amber-200 bg-amber-50/80 px-3.5 py-2 text-[11px] text-amber-900"
              >
                已解锁架构迁移模式：切换接入方式后，原模式专属配置将在保存时自动清理，域名与 HTTPS 证书配置会保留。
              </div>
              <div class="grid grid-cols-3 gap-2.5">
                <button
                  type="button"
                  class="flex flex-col items-start rounded-xl border p-3 text-left transition"
                  :class="uiMode === 'stack' ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-700 hover:border-slate-300'"
                  @click="switchMode('stack')"
                >
                  <Layers class="mb-1.5 h-4 w-4" />
                  <span class="text-xs font-semibold">环境栈应用</span>
                  <span class="mt-0.5 text-[11px] opacity-75">按所选栈自动适配</span>
                </button>
                <button
                  type="button"
                  class="flex flex-col items-start rounded-xl border p-3 text-left transition"
                  :class="uiMode === 'static' ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-700 hover:border-slate-300'"
                  @click="switchMode('static')"
                >
                  <FolderOpen class="mb-1.5 h-4 w-4" />
                  <span class="text-xs font-semibold">静态网站</span>
                  <span class="mt-0.5 text-[11px] opacity-75">HTML / Vue / SPA</span>
                </button>
                <button
                  type="button"
                  class="flex flex-col items-start rounded-xl border p-3 text-left transition"
                  :class="uiMode === 'proxy' ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-700 hover:border-slate-300'"
                  @click="switchMode('proxy')"
                >
                  <Globe class="mb-1.5 h-4 w-4" />
                  <span class="text-xs font-semibold">自定义反代</span>
                  <span class="mt-0.5 text-[11px] opacity-75">端口 / 外部 / 独立容器</span>
                </button>
              </div>
            </div>
          </div>

          <!-- Domains & Name -->
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div class="sm:col-span-2">
              <label class="mb-1 block text-xs font-medium text-slate-700">绑定域名（每行一个或逗号分隔）*</label>
              <textarea
                v-model="form.domainsText"
                rows="2"
                placeholder="example.com&#10;www.example.com"
                class="w-full rounded-lg border border-slate-200 px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">站点名称（留空默认取主域名）</label>
              <input v-model="form.name" placeholder="我的应用" class="w-full rounded-lg border border-slate-200 px-3 py-2 text-xs focus:border-slate-900 focus:outline-none" />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">备注</label>
              <input v-model="form.remark" placeholder="可选说明" class="w-full rounded-lg border border-slate-200 px-3 py-2 text-xs focus:border-slate-900 focus:outline-none" />
            </div>
          </div>

          <!-- MODE A: ENVIRONMENT STACK PICKER -->
          <div v-if="uiMode === 'stack'" class="space-y-3 rounded-xl border border-slate-200 bg-slate-50/60 p-4">
            <div class="flex items-center justify-between">
              <span class="flex items-center gap-1.5 text-xs font-semibold text-slate-800">
                <Layers class="h-3.5 w-3.5 text-violet-600" /> 选择要绑定的环境栈服务
              </span>
              <button
                type="button"
                class="inline-flex items-center gap-1 text-[11px] font-medium text-slate-600 hover:text-slate-900"
                @click="router.push('/stacks')"
              >
                去环境工坊新建 <ArrowRight class="h-3 w-3" />
              </button>
            </div>

            <div v-if="targetsLoading" class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <div v-for="i in 2" :key="i" class="rounded-xl border border-slate-200 bg-white p-3">
                <div class="flex items-center justify-between">
                  <div class="sk h-3.5 w-28 rounded" />
                  <div class="sk h-4 w-16 rounded" />
                </div>
                <div class="sk mt-2 h-2.5 w-36 rounded" />
              </div>
            </div>

            <div v-else-if="stackTargets.length === 0" class="rounded-lg border border-dashed border-slate-300 bg-white px-4 py-5 text-center">
              <p class="text-xs font-medium text-slate-700">当前还没有可绑定的环境栈 Web 服务</p>
              <p class="mt-1 text-[11px] text-slate-500">先在「环境工坊」勾选 PHP、Node.js、Python 或自定义服务生成环境栈，这里会自动识别并适配配置。</p>
              <button
                type="button"
                class="mt-3 inline-flex items-center gap-1.5 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800"
                @click="router.push('/stacks')"
              >
                前往环境工坊创建
              </button>
            </div>

            <div v-else class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <button
                v-for="t in stackTargets"
                :key="targetKey(t)"
                type="button"
                class="flex flex-col items-start rounded-xl border p-3 text-left transition"
                :class="selectedTargetKey === targetKey(t) ? 'border-slate-900 bg-white ring-2 ring-slate-900/10' : 'border-slate-200 bg-white hover:border-slate-400'"
                @click="selectStackTarget(t)"
              >
                <div class="flex w-full items-center justify-between gap-2">
                  <span class="flex items-center gap-1.5 truncate text-xs font-semibold text-slate-900">
                    <span class="h-2 w-2 shrink-0 rounded-full" :class="t.running ? 'bg-emerald-500' : 'bg-slate-300'" />
                    {{ t.label }}
                  </span>
                  <span class="shrink-0 rounded px-1.5 py-0.5 text-[10px] font-medium" :class="runtimeBadge(t.runtime).cls">
                    {{ runtimeBadge(t.runtime).label }}
                  </span>
                </div>
                <span class="mt-1 font-mono text-[10px] text-slate-400">{{ t.upstream }}</span>
              </button>
            </div>

            <p v-if="!selectedTarget && form.php_upstream" class="rounded-lg bg-amber-50 px-3 py-2 font-mono text-[11px] text-amber-800">
              当前沿用 FastCGI 上游：{{ form.php_upstream }}（也可点击上方任意环境栈切换）
            </p>
          </div>

          <!-- DYNAMIC SECTION 1: PROXY SETTINGS (Custom Proxy OR Non-PHP Stack Target) -->
          <div
            v-if="uiMode === 'proxy' || (uiMode === 'stack' && effectiveSiteType === 'proxy' && selectedTarget)"
            class="space-y-4 rounded-xl border border-slate-200 bg-slate-50/50 p-4"
          >
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">
                {{ uiMode === 'stack' ? '环境栈上游地址（已自动填充，可按需微调）' : '上游目标地址（支持多行负载均衡）*' }}
              </label>
              <textarea
                v-model="form.upstreamsText"
                rows="2"
                placeholder="host.docker.internal:7860 或 app-container:3000"
                class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
              <p v-if="uiMode === 'proxy'" class="mt-1 text-[11px] text-slate-500">
                反代宿主机端口请用 <code class="rounded bg-slate-200/70 px-1">host.docker.internal:端口</code>；反代同网络容器直接填 <code class="rounded bg-slate-200/70 px-1">容器名:端口</code>。WebSocket 默认自动支持。
              </p>
            </div>

            <!-- Docker Container Quick Picker (only in Custom Proxy mode) -->
            <div v-if="uiMode === 'proxy' && dockerAvailable && containers.length > 0">
              <div class="mb-1.5 flex items-center gap-1.5 text-[11px] font-medium text-slate-600">
                <Box class="h-3.5 w-3.5" /> 点击快速填入运行中的容器
              </div>
              <div class="flex flex-wrap gap-1.5">
                <button
                  v-for="ct in containers"
                  :key="ct.id"
                  type="button"
                  class="rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-[11px] text-slate-700 hover:border-slate-900 hover:text-slate-900"
                  @click="pickContainer(ct)"
                >
                  {{ ct.name }} <span v-if="ct.ports[0]" class="text-slate-400">({{ ct.ports[0] }})</span>
                </button>
              </div>
            </div>

            <div class="flex flex-wrap gap-5 pt-1 text-xs text-slate-700">
              <label class="flex cursor-pointer items-center gap-2">
                <input v-model="form.preserve_host" type="checkbox" class="rounded border-slate-300" />
                透传原始 Host 头
              </label>
              <label class="flex cursor-pointer items-center gap-2">
                <input v-model="form.insecure_upstream" type="checkbox" class="rounded border-slate-300" />
                跳过上游自签名 HTTPS 校验（如 Portainer :9443）
              </label>
              <label class="flex cursor-pointer items-center gap-2">
                <input v-model="form.sse_flush" type="checkbox" class="rounded border-slate-300" />
                流式即时刷新（AI / SSE / 日志推送推荐）
              </label>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">响应头超时（秒，0 为默认不限）</label>
                <input
                  v-model.number="form.proxy_timeout_sec"
                  type="number"
                  min="0"
                  max="3600"
                  placeholder="0（如 300 适配长耗时接口）"
                  class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">单次请求体 / 上传上限（MB，0 为不限）</label>
                <input
                  v-model.number="form.max_body_mb"
                  type="number"
                  min="0"
                  max="10240"
                  placeholder="0（如 200 限制最大 200MB）"
                  class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs"
                />
              </div>
            </div>

            <!-- Sub-path proxy routes (with handle vs handle_path strip_prefix toggle!) -->
            <div>
              <div class="mb-1.5 flex items-center justify-between">
                <span class="text-xs font-medium text-slate-700">路径分流反代（可选，如 <code class="font-mono">/api/*</code>，支持去前缀）</span>
                <button
                  type="button"
                  class="inline-flex items-center gap-1 text-xs font-medium text-slate-700 hover:text-slate-900"
                  @click="form.proxy_routes.push({ path: '/api/*', upstream: '', strip_prefix: false })"
                >
                  <Plus class="h-3.5 w-3.5" /> 添加分流
                </button>
              </div>
              <div v-for="(rt, idx) in form.proxy_routes" :key="idx" class="mb-2 flex flex-wrap items-center gap-2">
                <input v-model="rt.path" placeholder="/api/*" class="w-1/4 min-w-[110px] rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
                <input v-model="rt.upstream" placeholder="127.0.0.1:8000 或 backend:8000" class="min-w-[160px] flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
                <label class="flex shrink-0 cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1.5 text-[11px] text-slate-600" title="勾选后使用 handle_path 剥离匹配前缀再转发">
                  <input v-model="rt.strip_prefix" type="checkbox" class="rounded border-slate-300" />
                  去前缀
                </label>
                <button type="button" class="rounded p-1.5 text-slate-400 hover:text-red-600" @click="form.proxy_routes.splice(idx, 1)">
                  <Trash2 class="h-4 w-4" />
                </button>
              </div>
            </div>

            <!-- Custom Upstream Request Headers -->
            <div>
              <div class="mb-1.5 flex items-center justify-between">
                <span class="text-xs font-medium text-slate-700">自定义转发请求头（<code class="font-mono">header_up</code>，可选）</span>
                <button
                  type="button"
                  class="inline-flex items-center gap-1 text-xs font-medium text-slate-700 hover:text-slate-900"
                  @click="form.custom_headers.push({ key: '', value: '' })"
                >
                  <Plus class="h-3.5 w-3.5" /> 添加 Header
                </button>
              </div>
              <div v-for="(h, idx) in form.custom_headers" :key="idx" class="mb-2 flex items-center gap-2">
                <input v-model="h.key" placeholder="X-Forwarded-Prefix" class="w-2/5 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
                <input v-model="h.value" placeholder="/app 或 {remote_host}" class="flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
                <button type="button" class="rounded p-1.5 text-slate-400 hover:text-red-600" @click="form.custom_headers.splice(idx, 1)">
                  <Trash2 class="h-4 w-4" />
                </button>
              </div>
            </div>
          </div>

          <!-- DYNAMIC SECTION 2: STATIC OR PHP-STACK SETTINGS -->
          <div
            v-if="uiMode === 'static' || (uiMode === 'stack' && effectiveSiteType === 'php')"
            class="space-y-4 rounded-xl border border-slate-200 bg-slate-50/50 p-4"
          >
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">网站目录名（位于 <code class="font-mono">www/</code> 下，留空自动用主域名）</label>
                <input v-model="form.root_dir" placeholder="example.com" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 font-mono text-xs" />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">运行子目录（推荐 <code class="font-mono">public</code> 隔离源码）</label>
                <input v-model="form.public_subdir" placeholder="public 或留空" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 font-mono text-xs" />
              </div>
            </div>

            <!-- PHP-specific rewrite options (shown automatically only when selected stack is PHP) -->
            <div v-if="effectiveSiteType === 'php'" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">伪静态规则预设</label>
                <select v-model="form.rewrite_preset" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs">
                  <option value="default">默认 / Laravel (自动 index.php)</option>
                  <option value="thinkphp">ThinkPHP (/index.php?s={path})</option>
                  <option value="wordpress">WordPress</option>
                  <option value="custom">自定义 Caddy 重写指令</option>
                </select>
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">静态资源缓存</label>
                <select v-model="form.cache_max_age" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs">
                  <option value="">不设置</option>
                  <option value="12h">12 小时</option>
                  <option value="7d">7 天</option>
                  <option value="30d">30 天</option>
                  <option value="1y">1 年</option>
                </select>
              </div>
              <div v-if="form.rewrite_preset === 'custom'" class="sm:col-span-2">
                <label class="mb-1 block text-xs font-medium text-slate-700">自定义重写指令</label>
                <textarea v-model="form.custom_rewrite" rows="4" placeholder="try_files {path} {path}/ /index.php?{query}" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 font-mono text-xs" />
              </div>
            </div>

            <div v-if="uiMode === 'static'" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">静态资源缓存</label>
                <select v-model="form.cache_max_age" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs">
                  <option value="">不设置</option>
                  <option value="12h">12 小时</option>
                  <option value="7d">7 天</option>
                  <option value="30d">30 天</option>
                  <option value="1y">1 年</option>
                </select>
              </div>
            </div>

            <div class="flex flex-wrap gap-5 pt-1 text-xs text-slate-700">
              <label v-if="uiMode === 'static'" class="flex cursor-pointer items-center gap-2">
                <input v-model="form.spa_mode" type="checkbox" class="rounded border-slate-300" />
                SPA 单页模式（Vue/React 防刷新 404）
              </label>
              <label v-if="uiMode === 'static'" class="flex cursor-pointer items-center gap-2">
                <input v-model="form.browse" type="checkbox" class="rounded border-slate-300" />
                开启目录列表浏览
              </label>
              <label class="flex cursor-pointer items-center gap-2">
                <input v-model="form.block_sensitive" type="checkbox" class="rounded border-slate-300" />
                屏蔽敏感路径（.env / .git / *.sql / *.bak）
              </label>
            </div>
          </div>

          <!-- Common toggles -->
          <div class="flex flex-wrap gap-6 text-xs text-slate-700">
            <label class="flex cursor-pointer items-center gap-2">
              <input v-model="form.compression" type="checkbox" class="rounded border-slate-300" />
              启用 Zstd / Gzip 压缩
            </label>
            <label class="flex cursor-pointer items-center gap-2">
              <input v-model="form.access_log" type="checkbox" class="rounded border-slate-300" />
              开启站点访问日志（自动 20MB×3 轮转）
            </label>
          </div>
        </template>

        <!-- TAB 2: TLS -->
        <template v-if="activeTab === 'tls'">
          <div class="space-y-4">
            <label class="block text-xs font-medium text-slate-700">HTTPS 证书模式</label>
            <div class="grid grid-cols-2 gap-2.5">
              <button
                v-for="opt in [
                  { id: 'auto', title: '自动 HTTPS (推荐)', desc: 'Let\'s Encrypt HTTP-01 自动签发与续签' },
                  { id: 'dns', title: 'DNS 泛域名证书', desc: '通过 Cloudflare / DNS API 签发 *.domain' },
                  { id: 'custom', title: '自定义证书', desc: '手动粘贴 PEM 证书链与私钥' },
                  { id: 'off', title: '仅 HTTP', desc: '关闭 HTTPS（适合内网或调试）' },
                ]"
                :key="opt.id"
                type="button"
                class="rounded-xl border p-3 text-left transition"
                :class="form.tls_mode === opt.id ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-700 hover:border-slate-300'"
                @click="form.tls_mode = opt.id as any"
              >
                <div class="flex items-center gap-1.5 text-xs font-semibold">
                  <ShieldCheck class="h-3.5 w-3.5" /> {{ opt.title }}
                </div>
                <div class="mt-1 text-[11px] opacity-75">{{ opt.desc }}</div>
              </button>
            </div>

            <div v-if="form.tls_mode === 'dns'" class="rounded-xl border border-slate-200 bg-slate-50 p-4">
              <label class="mb-1 block text-xs font-medium text-slate-700">DNS 服务商</label>
              <select v-model="form.dns_provider" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs">
                <option value="cloudflare">Cloudflare（在“安全与设置”中填入 API Token）</option>
                <option value="alidns">阿里云 DNS</option>
                <option value="dnspod">腾讯云 DNSPod</option>
              </select>
            </div>

            <div v-if="form.tls_mode === 'custom'" class="space-y-3 rounded-xl border border-slate-200 bg-slate-50 p-4">
              <div>
                <div class="mb-1 flex items-center justify-between">
                  <label class="text-xs font-medium text-slate-700">复用已上传的自定义证书（可选）</label>
                  <button type="button" class="text-[11px] text-indigo-600 hover:underline" @click="router.push('/certs/upload')">去上传新证书 →</button>
                </div>
                <select v-model="form.custom_cert_name" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs">
                  <option value="">不复用（在下方直接粘贴本站点专属证书）</option>
                  <option v-for="cc in customCerts" :key="cc.name" :value="cc.name">
                    {{ cc.name }} · {{ cc.domain }}（剩余 {{ cc.days_left }} 天）
                  </option>
                </select>
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">证书链 PEM (fullchain.pem)</label>
                <textarea v-model="form.custom_cert_pem" rows="4" placeholder="-----BEGIN CERTIFICATE-----" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 font-mono text-xs" />
              </div>
              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">私钥 PEM (privkey.pem)</label>
                <textarea v-model="form.custom_key_pem" rows="4" placeholder="-----BEGIN PRIVATE KEY-----" class="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 font-mono text-xs" />
              </div>
            </div>
          </div>
        </template>

        <!-- TAB 3: ADVANCED -->
        <template v-if="activeTab === 'advanced'">
          <div class="space-y-5">
            <div class="rounded-xl border border-slate-200 bg-slate-50/50 p-4">
              <div class="mb-2 flex items-center justify-between">
                <div>
                  <h3 class="text-xs font-semibold text-slate-800">HTTP BasicAuth 访问密码</h3>
                  <p class="text-[11px] text-slate-500">给管理后台或内网工具加一层浏览器基础认证（保存自动 bcrypt 加密）</p>
                </div>
                <button
                  type="button"
                  class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:border-slate-900"
                  @click="form.basic_auth_plain.push({ username: '', password: '' })"
                >
                  <Plus class="h-3.5 w-3.5" /> 添加账号
                </button>
              </div>
              <div v-for="(acc, idx) in form.basic_auth_plain" :key="idx" class="mb-2 flex items-center gap-2">
                <input v-model="acc.username" placeholder="用户名" class="w-1/3 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs" />
                <input v-model="acc.password" type="password" placeholder="密码（编辑留空则保持原密码）" class="flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs" />
                <button type="button" class="rounded p-1.5 text-slate-400 hover:text-red-600" @click="form.basic_auth_plain.splice(idx, 1)">
                  <Trash2 class="h-4 w-4" />
                </button>
              </div>
            </div>

            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">高级逃生舱：附加 Caddyfile 指令（原样注入站点块内）</label>
              <textarea
                v-model="form.extra_caddyfile"
                rows="6"
                placeholder="# 例如：自定义响应头、限流或特殊路由&#10;header X-Powered-By YiPanel"
                class="w-full rounded-lg border border-slate-200 bg-slate-950 px-3.5 py-3 font-mono text-xs text-slate-100 focus:outline-none"
              />
            </div>
          </div>
        </template>

        <!-- TAB 4: PREVIEW -->
        <template v-if="activeTab === 'preview'">
          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <span class="flex items-center gap-1.5 text-xs font-medium text-slate-700">
                <Eye class="h-4 w-4" /> 即将生成的标准 Caddyfile 片段
              </span>
              <button type="button" class="inline-flex items-center gap-1 text-xs text-slate-600 hover:text-slate-900" @click="loadPreview">
                <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': previewLoading }" /> 刷新预览
              </button>
            </div>
            <pre class="overflow-x-auto rounded-xl bg-slate-950 p-4 font-mono text-xs leading-relaxed text-emerald-300">{{ previewText || '加载中...' }}</pre>
          </div>
        </template>
      </div>

      <!-- Footer -->
      <div class="flex items-center justify-between border-t border-slate-200 bg-slate-50 px-6 py-3.5">
        <label class="flex cursor-pointer items-center gap-2 text-xs text-slate-700">
          <input v-model="form.enabled" type="checkbox" class="rounded border-slate-300" />
          保存后立即启用站点
        </label>
        <div class="flex items-center gap-2.5">
          <button type="button" class="rounded-lg border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100" @click="router.push('/sites')">
            取消
          </button>
          <button
            type="button"
            :disabled="saving"
            class="rounded-lg bg-slate-900 px-5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="handleSave"
          >
            {{ saving ? '校验并热重载中...' : '保存并生效' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
