<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Layers, Cpu, AlertTriangle, Eye, Rocket, Save, Check, RefreshCw } from 'lucide-vue-next'
import { apiFetch } from '../api'
import PageSkeleton from '../components/PageSkeleton.vue'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()
const ready = ref(false)

interface CompItem {
  enabled: boolean
  type: string
  label: string
  desc: string
  version: string
  versions: string[]
  customVer?: boolean
  mem_limit_mb: number
  port: number
  extensions: string[]
  pkgsText: string
  start_cmd: string
  db_name: string
  db_user: string
}

const step = ref<'pick' | 'preview'>('pick')
const stackName = ref('php-stack')
const hostMemMB = ref(2048)
const mirrorMode = ref('global')
const combos = ref<any[]>([])
const phpExtOptions = ref<string[]>([])
const versionsMap = ref<Record<string, string[]>>({})
const versionsSource = ref('builtin')
const versionsUpdated = ref(0)
const refreshingVersions = ref(false)
const previewLoading = ref(false)
const saving = ref(false)
const errMsg = ref('')

// Preview editable files
const previewTab = ref('compose')
const composeYAML = ref('')
const envContent = ref('')
const extraFiles = ref<Record<string, string>>({})

const items = ref<CompItem[]>([])

function initComponents(small: boolean) {
  items.value = [
    { enabled: true, type: 'php', label: 'PHP-FPM', desc: '纯净容器 + 可选扩展，挂载 /www 供 PHP 站点共用', version: '8.2', versions: ['8.4', '8.3', '8.2', '8.1', '8.0', '7.4'], mem_limit_mb: small ? 384 : 768, port: 9000, extensions: ['pdo_mysql', 'mysqli', 'redis', 'gd', 'zip', 'opcache'], pkgsText: '', start_cmd: '', db_name: '', db_user: '' },
    { enabled: true, type: 'mysql', label: 'MySQL', desc: '默认仅绑 127.0.0.1 + 关 performance_schema 防 OOM', version: '8.0', versions: ['8.4', '8.0', '5.7'], mem_limit_mb: small ? 640 : 1280, port: 3306, extensions: [], pkgsText: '', start_cmd: '', db_name: 'app_db', db_user: 'app_user' },
    { enabled: true, type: 'redis', label: 'Redis', desc: '带密码认证 + maxmemory 限流与 AOF 持久化', version: '7.4', versions: ['8.0', '7.4', '7.2', '7', '6.2'], mem_limit_mb: small ? 128 : 256, port: 6379, extensions: [], pkgsText: '', start_cmd: '', db_name: '', db_user: '' },
    { enabled: false, type: 'mongodb', label: 'MongoDB', desc: '限制 WiredTiger 缓存防爆内存，仅绑本机回环', version: '7.0', versions: ['8.0', '7.0', '6.0', '5.0'], mem_limit_mb: small ? 512 : 1024, port: 27017, extensions: [], pkgsText: '', start_cmd: '', db_name: 'app_db', db_user: 'mongo_admin' },
    { enabled: false, type: 'postgres', label: 'PostgreSQL', desc: '轻量 Alpine 镜像，仅绑 127.0.0.1 安全访问', version: '16', versions: ['17', '16', '15', '14', '13'], mem_limit_mb: small ? 384 : 768, port: 5432, extensions: [], pkgsText: '', start_cmd: '', db_name: 'app_db', db_user: 'pg_user' },
    { enabled: false, type: 'nodejs', label: 'Node.js 运行环境', desc: 'Debian glibc 镜像兼容 sharp 等原生模块，挂 /apps 目录', version: '22', versions: ['24', '22', '20', '18'], mem_limit_mb: small ? 384 : 512, port: 3000, extensions: [], pkgsText: '', start_cmd: 'node app.js', db_name: '', db_user: '' },
    { enabled: false, type: 'python', label: 'Python 运行环境', desc: '自动装 pip 依赖（国内模式自动走清华源），挂 /apps 目录', version: '3.12', versions: ['3.13', '3.12', '3.11', '3.10', '3.9'], mem_limit_mb: small ? 384 : 768, port: 8000, extensions: [], pkgsText: 'fastapi uvicorn', start_cmd: 'uvicorn main:app --host 0.0.0.0 --port 8000', db_name: '', db_user: '' },
  ]
}

onMounted(async () => {
  step.value = 'pick'
  errMsg.value = ''
  try {
    const res = await apiFetch<any>('/api/stacks/catalog')
    hostMemMB.value = res.host_mem_mb || 2048
    mirrorMode.value = res.mirror_mode || 'global'
    combos.value = res.combos || []
    phpExtOptions.value = res.php_exts || []
    versionsMap.value = res.versions || {}
    versionsSource.value = res.versions_source || 'builtin'
    versionsUpdated.value = Number(res.versions_updated || 0)
    initComponents(hostMemMB.value <= 2560)
    applyVersionsToItems(versionsMap.value)
  } catch (e: any) {
    errMsg.value = e.message
    initComponents(true)
  } finally {
    if (route.query.preset === 'db-only') {
      stackName.value = 'db-stack'
      for (const it of items.value) {
        it.enabled = it.type === 'mysql'
      }
    }
    ready.value = true
  }
})

function applyVersionsToItems(vmap: Record<string, string[]>) {
  if (!vmap) return
  for (const it of items.value) {
    const list = vmap[it.type]
    if (Array.isArray(list) && list.length > 0) {
      it.versions = [...list]
      if (!it.customVer && !list.includes(it.version)) {
        it.version = list[0]
      }
    }
  }
}

async function refreshVersionsOnline() {
  refreshingVersions.value = true
  try {
    const res = await apiFetch<any>('/api/stacks/versions/refresh', { method: 'POST' })
    if (res.versions) {
      versionsMap.value = res.versions
      applyVersionsToItems(res.versions)
    }
    versionsSource.value = res.versions_source || versionsSource.value
    versionsUpdated.value = Number(res.versions_updated || versionsUpdated.value)
    if (res.ok) {
      emit('toast', `已同步 ${res.fetched_repos || 7} 个官方镜像最新标签并缓存 24 小时`)
    } else {
      emit('toast', res.error || '拉取在线版本失败，已保留本地缓存', 'err')
    }
  } catch (e: any) {
    emit('toast', e.message || '同步版本失败', 'err')
  } finally {
    refreshingVersions.value = false
  }
}

function onVersionChange(it: CompItem, ev: Event) {
  const val = (ev.target as HTMLSelectElement).value
  if (val === '__custom__') {
    it.customVer = true
  } else {
    it.customVer = false
    it.version = val
  }
}

function fmtCacheTime(ts: number) {
  if (!ts) return '内置多版本清单'
  return `Docker Hub 缓存 · ${new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })}`
}

function applyCombo(cb: any) {
  stackName.value = cb.default_name || 'my-stack'
  const byType: Record<string, any> = {}
  for (const c of cb.components || []) byType[c.type] = c
  for (const it of items.value) {
    const match = byType[it.type]
    it.enabled = !!match
    if (match) {
      if (match.version) it.version = match.version
      if (match.port) it.port = match.port
      if (match.start_cmd) it.start_cmd = match.start_cmd
      if (match.extensions?.length) {
        it.extensions = [...match.extensions]
        if (it.type === 'python') it.pkgsText = match.extensions.join(' ')
      }
      if (match.db_name) it.db_name = match.db_name
      if (match.db_user) it.db_user = match.db_user
    }
  }
}

function togglePhpExt(it: CompItem, ext: string) {
  const idx = it.extensions.indexOf(ext)
  if (idx >= 0) it.extensions.splice(idx, 1)
  else it.extensions.push(ext)
}

const selectedItems = computed(() => items.value.filter(i => i.enabled))
const allocatedMB = computed(() => selectedItems.value.reduce((acc, i) => acc + (Number(i.mem_limit_mb) || 0), 0))
const budgetPct = computed(() => Math.min(100, Math.round((allocatedMB.value * 100) / Math.max(1, hostMemMB.value))))
const rawPct = computed(() => Math.round((allocatedMB.value * 100) / Math.max(1, hostMemMB.value)))

function buildRequest() {
  return {
    name: stackName.value.trim(),
    components: selectedItems.value.map(it => ({
      type: it.type,
      version: it.version,
      mem_limit_mb: Number(it.mem_limit_mb) || 0,
      port: Number(it.port) || 0,
      extensions: it.type === 'python' ? it.pkgsText.split(/[\s,]+/).filter(Boolean) : it.extensions,
      start_cmd: it.start_cmd,
      db_name: it.db_name,
      db_user: it.db_user,
    })),
  }
}

async function goPreview() {
  previewLoading.value = true
  errMsg.value = ''
  try {
    const gen = await apiFetch<any>('/api/stacks/preview', {
      method: 'POST',
      body: JSON.stringify(buildRequest()),
    })
    composeYAML.value = gen.compose_yaml
    envContent.value = gen.env_content
    extraFiles.value = gen.extra_files || {}
    previewTab.value = 'compose'
    step.value = 'preview'
  } catch (e: any) {
    errMsg.value = e.message || '生成预览失败'
  } finally {
    previewLoading.value = false
  }
}

async function saveStack(startNow: boolean) {
  saving.value = true
  errMsg.value = ''
  try {
    const payload: any = step.value === 'preview'
      ? { name: stackName.value.trim(), compose_yaml: composeYAML.value, env_content: envContent.value, extra_files: extraFiles.value }
      : buildRequest()
    const res = await apiFetch<{ name: string }>('/api/stacks', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
    emit('toast', `环境栈 ${res.name} 已生成标准 docker-compose.yml`)
    if (startNow) {
      router.push({ path: '/stacks', query: { run: res.name, op: 'up' } })
    } else {
      router.push('/stacks')
    }
  } catch (e: any) {
    errMsg.value = e.message || '保存环境栈失败'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push('/stacks')"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回环境工坊
      </button>
      <span class="text-xs text-slate-400">当前源：{{ mirrorMode === 'cn' ? '国内加速镜像' : '海外官方源' }}</span>
    </div>

    <PageSkeleton v-if="!ready" variant="cards" :rows="2" />

    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <!-- Header -->
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-6 py-4">
        <div class="flex items-center gap-2.5">
          <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-slate-900 text-white">
            <Layers class="h-4 w-4" />
          </div>
          <div>
            <h2 class="text-sm font-semibold text-slate-900">创建环境组合</h2>
            <p class="text-xs text-slate-500">勾选组件生成标准 docker-compose.yml · 内存预算防 OOM</p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <span class="rounded-lg bg-slate-100 px-2.5 py-1 text-[11px] text-slate-500">
            {{ fmtCacheTime(versionsUpdated) }}
          </span>
          <button
            type="button"
            :disabled="refreshingVersions"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:border-slate-900 hover:text-slate-900 disabled:opacity-50"
            @click="refreshVersionsOnline"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': refreshingVersions }" />
            {{ refreshingVersions ? '拉取中...' : '同步最新镜像版本' }}
          </button>
        </div>
      </div>

      <!-- Memory Budget Bar -->
      <div class="border-b border-slate-200 bg-slate-50/80 px-6 py-3">
        <div class="flex items-center justify-between text-xs">
          <span class="inline-flex items-center gap-1.5 font-medium text-slate-700">
            <Cpu class="h-3.5 w-3.5" /> 宿主机内存预算：已选 <strong>{{ allocatedMB }} MB</strong> / 总计 {{ hostMemMB }} MB（{{ rawPct }}%）
          </span>
          <span v-if="rawPct >= 80" class="inline-flex items-center gap-1 text-[11px] font-medium text-red-600">
            <AlertTriangle class="h-3.5 w-3.5" /> 偏高，小机建议调低上限或减少组件
          </span>
          <span v-else class="text-[11px] text-emerald-700">配额健康</span>
        </div>
        <div class="mt-2 h-2 w-full overflow-hidden rounded-full bg-slate-200">
          <div
            class="h-full rounded-full transition-all"
            :class="rawPct >= 85 ? 'bg-red-500' : rawPct >= 70 ? 'bg-amber-400' : 'bg-emerald-500'"
            :style="{ width: budgetPct + '%' }"
          />
        </div>
      </div>

      <!-- Body -->
      <div class="space-y-5 p-6">
        <div v-if="errMsg" class="rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700">
          {{ errMsg }}
        </div>

        <!-- STEP 1: PICK COMPONENTS -->
        <template v-if="step === 'pick'">
          <!-- Quick Combos -->
          <div>
            <div class="mb-2 text-xs font-semibold text-slate-800">一键推荐组合</div>
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <button
                v-for="cb in combos"
                :key="cb.id"
                type="button"
                class="rounded-xl border border-slate-200 bg-white p-3 text-left transition hover:border-slate-900"
                @click="applyCombo(cb)"
              >
                <div class="text-xs font-semibold text-slate-900">{{ cb.title }}</div>
                <div class="mt-0.5 text-[11px] text-slate-500">{{ cb.description }}</div>
              </button>
            </div>
          </div>

          <!-- Stack Name -->
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">环境栈名称（目录将保存在 <code class="font-mono">/opt/ypanel/stacks/&lt;名称&gt;</code>）*</label>
            <input v-model="stackName" placeholder="php-stack" class="w-full max-w-xs rounded-xl border border-slate-200 px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none" />
          </div>

          <!-- Component Cards -->
          <div class="space-y-3">
            <div class="text-xs font-semibold text-slate-800">勾选并微调组件（已选 {{ selectedItems.length }} 项）</div>
            <div
              v-for="it in items"
              :key="it.type"
              class="rounded-2xl border p-4 transition"
              :class="it.enabled ? 'border-slate-900 bg-slate-50/60' : 'border-slate-200 bg-white'"
            >
              <div class="flex items-start justify-between gap-3">
                <label class="flex cursor-pointer items-start gap-3">
                  <input v-model="it.enabled" type="checkbox" class="mt-0.5 rounded border-slate-300" />
                  <div>
                    <div class="text-xs font-semibold text-slate-900">{{ it.label }}</div>
                    <div class="text-[11px] text-slate-500">{{ it.desc }}</div>
                  </div>
                </label>

                <div v-if="it.enabled" class="flex shrink-0 items-center gap-2">
                  <template v-if="!it.customVer">
                    <select
                      :value="it.versions.includes(it.version) ? it.version : '__custom__'"
                      class="rounded-lg border border-slate-200 bg-white px-2 py-1 font-mono text-xs"
                      @change="onVersionChange(it, $event)"
                    >
                      <option v-for="v in it.versions" :key="v" :value="v">v{{ v }}</option>
                      <option value="__custom__">自定义标签...</option>
                    </select>
                  </template>
                  <div v-else class="flex items-center gap-1">
                    <input
                      v-model="it.version"
                      placeholder="如 8.2.28"
                      class="w-24 rounded-lg border border-slate-300 bg-white px-2 py-1 font-mono text-xs focus:border-slate-900 focus:outline-none"
                    />
                    <button
                      type="button"
                      class="rounded border border-slate-200 bg-white px-1.5 py-1 text-[10px] text-slate-500 hover:text-slate-900"
                      @click="it.customVer = false; it.version = it.versions[0] || it.version"
                    >
                      列表
                    </button>
                  </div>
                  <div class="flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs">
                    <input v-model.number="it.mem_limit_mb" type="number" min="64" max="8192" step="64" class="w-14 font-mono text-right focus:outline-none" />
                    <span class="text-[10px] text-slate-400">MB</span>
                  </div>
                </div>
              </div>

              <!-- Extra options when enabled -->
              <div v-if="it.enabled" class="mt-3 border-t border-slate-200/70 pt-3">
                <!-- PHP Extensions -->
                <div v-if="it.type === 'php'">
                  <div class="mb-1.5 text-[11px] font-medium text-slate-600">PHP 扩展（自动写入 Dockerfile 构建）</div>
                  <div class="flex flex-wrap gap-1.5">
                    <button
                      v-for="ext in phpExtOptions"
                      :key="ext"
                      type="button"
                      class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-[11px] transition"
                      :class="it.extensions.includes(ext) ? 'bg-slate-900 text-white' : 'border border-slate-200 bg-white text-slate-600 hover:border-slate-400'"
                      @click="togglePhpExt(it, ext)"
                    >
                      <Check v-if="it.extensions.includes(ext)" class="h-3 w-3" /> {{ ext }}
                    </button>
                  </div>
                </div>

                <!-- DB options -->
                <div v-if="['mysql', 'mongodb', 'postgres'].includes(it.type)" class="grid grid-cols-3 gap-2.5">
                  <div>
                    <label class="mb-1 block text-[10px] text-slate-500">本机回环端口 (127.0.0.1)</label>
                    <input v-model.number="it.port" type="number" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-xs" />
                  </div>
                  <div>
                    <label class="mb-1 block text-[10px] text-slate-500">默认数据库名</label>
                    <input v-model="it.db_name" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-xs" />
                  </div>
                  <div>
                    <label class="mb-1 block text-[10px] text-slate-500">默认用户名（强密码自动生成）</label>
                    <input v-model="it.db_user" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-xs" />
                  </div>
                </div>

                <!-- Node / Python options -->
                <div v-if="it.type === 'nodejs' || it.type === 'python'" class="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                  <div>
                    <label class="mb-1 block text-[10px] text-slate-500">服务监听端口</label>
                    <input v-model.number="it.port" type="number" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-xs" />
                  </div>
                  <div class="sm:col-span-2">
                    <label class="mb-1 block text-[10px] text-slate-500">启动命令</label>
                    <input v-model="it.start_cmd" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-xs" />
                  </div>
                  <div v-if="it.type === 'python'" class="sm:col-span-3">
                    <label class="mb-1 block text-[10px] text-slate-500">预装 pip 包（空格分隔）</label>
                    <input v-model="it.pkgsText" placeholder="fastapi uvicorn requests" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-xs" />
                  </div>
                </div>
              </div>
            </div>
          </div>
        </template>

        <!-- STEP 2: PREVIEW & TWEAK COMPOSE -->
        <template v-else>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="inline-flex rounded-xl border border-slate-200 bg-slate-50 p-1 text-xs">
              <button class="rounded-lg px-3 py-1 font-mono font-medium" :class="previewTab === 'compose' ? 'bg-slate-900 text-white' : 'text-slate-600'" @click="previewTab = 'compose'">docker-compose.yml</button>
              <button class="rounded-lg px-3 py-1 font-mono font-medium" :class="previewTab === 'env' ? 'bg-slate-900 text-white' : 'text-slate-600'" @click="previewTab = 'env'">.env</button>
              <button
                v-for="fname in Object.keys(extraFiles)"
                :key="fname"
                class="rounded-lg px-3 py-1 font-mono font-medium"
                :class="previewTab === fname ? 'bg-slate-900 text-white' : 'text-slate-600'"
                @click="previewTab = fname"
              >
                {{ fname }}
              </button>
            </div>
            <button type="button" class="text-xs font-medium text-slate-600 underline hover:text-slate-900" @click="step = 'pick'">← 返回调整组件</button>
          </div>

          <textarea
            v-if="previewTab === 'compose'"
            v-model="composeYAML"
            rows="20"
            class="w-full rounded-xl bg-slate-950 p-4 font-mono text-xs leading-relaxed text-emerald-300 focus:outline-none"
          />
          <textarea
            v-else-if="previewTab === 'env'"
            v-model="envContent"
            rows="14"
            class="w-full rounded-xl bg-slate-950 p-4 font-mono text-xs leading-relaxed text-amber-200 focus:outline-none"
          />
          <textarea
            v-else
            v-model="extraFiles[previewTab]"
            rows="16"
            class="w-full rounded-xl bg-slate-950 p-4 font-mono text-xs leading-relaxed text-sky-200 focus:outline-none"
          />
        </template>
      </div>

      <!-- Footer -->
      <div class="flex items-center justify-between border-t border-slate-200 bg-slate-50 px-6 py-3.5">
        <span class="text-xs text-slate-500">所有数据库均默认仅绑定 <code class="font-mono">127.0.0.1</code> 与内网 <code class="font-mono">ypanel-net</code></span>
        <div class="flex items-center gap-2">
          <button
            v-if="step === 'pick'"
            type="button"
            :disabled="previewLoading || selectedItems.length === 0"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-800 hover:bg-slate-100 disabled:opacity-50"
            @click="goPreview"
          >
            <Eye class="h-3.5 w-3.5" /> {{ previewLoading ? '生成中...' : '预览 Compose' }}
          </button>
          <button
            type="button"
            :disabled="saving || selectedItems.length === 0"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50"
            @click="saveStack(false)"
          >
            <Save class="h-3.5 w-3.5" /> 仅保存配置
          </button>
          <button
            type="button"
            :disabled="saving || selectedItems.length === 0"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="saveStack(true)"
          >
            <Rocket class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存并拉取启动' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
