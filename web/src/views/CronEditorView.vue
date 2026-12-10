<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Clock, Save, Cloud, Bell, FolderArchive, Sparkles, Search, X, Ban } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'

interface StorageTarget {
  id: number
  name: string
  provider: string
  is_default: boolean
}

interface QuickDir {
  label: string
  path: string
}

interface GroupStat {
  name: string
  count: number
  bytes: number
}

interface FileSample {
  path: string
  size: number
}

interface DirPreviewReport {
  source_dir: string
  slug: string
  total_files: number
  total_bytes: number
  excluded_files: number
  excluded_bytes: number
  top_dirs: GroupStat[]
  top_exts: GroupStat[]
  largest_files: FileSample[]
  sample_files: FileSample[]
  truncated: boolean
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const isEdit = computed(() => Boolean(route.params.id))
const ready = ref(false)
const saving = ref(false)
const errMsg = ref('')
const dbOptions = ref<{ id: string; stack: string; type: string }[]>([])
const quickDirs = ref<QuickDir[]>([])
const storages = ref<StorageTarget[]>([])

// Directory pre-scan preview state
const previewLoading = ref(false)
const previewData = ref<DirPreviewReport | null>(null)
const previewErr = ref('')
const showSampleFiles = ref(false)

const form = ref({
  name: '',
  schedule: '0 3 * * *',
  job_type: 'db_backup',
  target: '',
  backup_mode: 'full' as 'full' | 'incremental',
  exclude_patterns: '',
  keep_count: 7,
  storage_id: 0,
  keep_local: true,
  enabled: true,
})

const schedulePresets = [
  { label: '每天凌晨 3:00', expr: '0 3 * * *' },
  { label: '每 6 小时', expr: '0 */6 * * *' },
  { label: '每小时整点', expr: '0 * * * *' },
  { label: '每周日凌晨 4:00', expr: '0 4 * * 0' },
  { label: '每 15 分钟', expr: '*/15 * * * *' },
]

const excludePresets = ['node_modules', '.git', 'vendor', '*.log', 'cache', 'tmp', '__pycache__']

const isBackupType = computed(
  () => form.value.job_type === 'db_backup' || form.value.job_type === 'dir_backup' || form.value.job_type === 'site_backup',
)
const isDirBackup = computed(() => form.value.job_type === 'dir_backup' || form.value.job_type === 'site_backup')

function toggleExcludePreset(pat: string) {
  const parts = form.value.exclude_patterns
    .split(/[,\n;]/)
    .map((s) => s.trim())
    .filter(Boolean)
  const idx = parts.indexOf(pat)
  if (idx >= 0) {
    parts.splice(idx, 1)
  } else {
    parts.push(pat)
  }
  form.value.exclude_patterns = parts.join(', ')
}

function hasExclude(pat: string) {
  return form.value.exclude_patterns
    .split(/[,\n;]/)
    .map((s) => s.trim())
    .includes(pat)
}

async function quickExcludeDir(dirLabel: string) {
  const clean = dirLabel.replace(/\/+$/, '')
  if (!clean || clean === '(根目录)') return
  if (!hasExclude(clean)) {
    toggleExcludePreset(clean)
  }
  await runPreviewScan()
}

async function runPreviewScan() {
  if (!form.value.target.trim()) {
    previewErr.value = '请先填写目标目录路径'
    return
  }
  previewLoading.value = true
  previewErr.value = ''
  try {
    const res = await apiFetch<{ preview: DirPreviewReport }>('/api/backups/preview-dir', {
      method: 'POST',
      body: JSON.stringify({
        target: form.value.target.trim(),
        exclude_patterns: form.value.exclude_patterns.trim(),
      }),
    })
    previewData.value = res.preview
  } catch (e: any) {
    previewErr.value = e.message || '预扫描失败'
    previewData.value = null
  } finally {
    previewLoading.value = false
  }
}

function fmtSize(sz: number) {
  if (!sz || sz <= 0) return '0 B'
  if (sz < 1024) return `${sz} B`
  if (sz < 1024 * 1024) return `${(sz / 1024).toFixed(1)} KB`
  return `${(sz / 1024 / 1024).toFixed(2)} MB`
}

function pct(part: number, total: number) {
  if (!total || total <= 0) return 0
  return Math.min(100, Math.round((part / total) * 100))
}

watch(
  () => form.value.job_type,
  (next) => {
    if (!ready.value) return
    previewData.value = null
    previewErr.value = ''
    if (next === 'db_backup' && dbOptions.value.length > 0 && !dbOptions.value.some((d) => d.id === form.value.target)) {
      form.value.target = dbOptions.value[0].id
    } else if (next === 'dir_backup' && (!form.value.target || dbOptions.value.some((d) => d.id === form.value.target))) {
      form.value.target = quickDirs.value[0]?.path || ''
    }
  },
)

onMounted(async () => {
  const id = Number(route.params.id || 0)
  const [dbRes, jobsRes] = await Promise.all([
    apiFetch<{ databases: any[]; storages?: StorageTarget[]; quick_dirs?: QuickDir[] }>('/api/databases').catch(() => ({
      databases: [],
      storages: [],
      quick_dirs: [],
    })),
    id > 0 ? apiFetch<{ jobs: any[] }>('/api/cron').catch(() => ({ jobs: [] })) : Promise.resolve({ jobs: [] }),
  ])
  dbOptions.value = (dbRes.databases || []).filter((d) => d.backup_supported)
  quickDirs.value = dbRes.quick_dirs || []
  storages.value = dbRes.storages || []

  if (id > 0) {
    const found = (jobsRes.jobs || []).find((j) => j.id === id)
    if (!found) {
      emit('toast', '未找到计划任务', 'err')
      router.replace('/cron')
      return
    }
    form.value = {
      name: found.name,
      schedule: found.schedule,
      job_type: found.job_type === 'site_backup' ? 'dir_backup' : found.job_type,
      target: found.target,
      backup_mode: found.backup_mode === 'incremental' ? 'incremental' : 'full',
      exclude_patterns: found.exclude_patterns || '',
      keep_count: found.keep_count || 7,
      storage_id: found.storage_id || 0,
      keep_local: found.keep_local !== false,
      enabled: found.enabled,
    }
  } else {
    if (route.query.type) {
      const qt = String(route.query.type)
      form.value.job_type = qt === 'site_backup' ? 'dir_backup' : qt
    }
    if (route.query.target) form.value.target = String(route.query.target)
    if (route.query.name) form.value.name = String(route.query.name)
    if (route.query.mode === 'incremental') form.value.backup_mode = 'incremental'
    if (form.value.job_type === 'db_backup' && !form.value.target && dbOptions.value.length > 0) {
      form.value.target = dbOptions.value[0].id
    }
    if (form.value.job_type === 'dir_backup' && !form.value.target && quickDirs.value.length > 0) {
      form.value.target = quickDirs.value[0].path
    }
    const def = storages.value.find((s) => s.is_default)
    if (def && isBackupType.value) {
      form.value.storage_id = def.id
    }
  }
  ready.value = true
})

async function save() {
  saving.value = true
  errMsg.value = ''
  try {
    if (isEdit.value) {
      await apiFetch(`/api/cron/${route.params.id}`, {
        method: 'PUT',
        body: JSON.stringify(form.value),
      })
      emit('toast', '计划任务已更新')
    } else {
      await apiFetch('/api/cron', {
        method: 'POST',
        body: JSON.stringify(form.value),
      })
      emit('toast', '计划任务已创建')
    }
    router.push('/cron')
  } catch (e: any) {
    errMsg.value = e.message || '保存失败'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="mx-auto max-w-4xl space-y-5">
    <div class="flex items-center justify-between">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push('/cron')"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回计划任务
      </button>
    </div>

    <PageSkeleton v-if="!ready" variant="settings" />

    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center gap-2.5 border-b border-slate-100 px-6 py-4">
        <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-slate-900 text-white">
          <Clock class="h-4 w-4" />
        </div>
        <div>
          <h2 class="text-sm font-semibold text-slate-900">{{ isEdit ? '编辑计划任务' : '新建计划任务' }}</h2>
          <p class="text-xs text-slate-500">使用标准 5 段 Cron 表达式（分 时 日 月 周）</p>
        </div>
      </div>

      <div class="space-y-5 p-6">
        <div v-if="errMsg" class="rounded-xl border border-red-200 bg-red-50 px-4 py-2.5 text-xs text-red-700">
          {{ errMsg }}
        </div>

        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">任务名称 *</label>
            <input
              v-model="form.name"
              placeholder="例如：每日增量备份网站目录至 WebDAV"
              class="w-full rounded-xl border border-slate-200 px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">任务类型</label>
            <select
              v-model="form.job_type"
              class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
            >
              <option value="db_backup">数据库定时备份（自动压缩 + 远程同步 + 滚动清理）</option>
              <option value="dir_backup">指定目录备份（支持任意路径、全量 / 增量与排除规则）</option>
              <option value="url">定时 HTTP GET 请求（健康检查 / Webhook 触发）</option>
              <option value="shell">定时 Shell 命令 / 脚本</option>
              <option value="docker_prune">定期清理无用 Docker 镜像与构建缓存</option>
            </select>
          </div>
        </div>

        <div>
          <label class="mb-1 block text-xs font-medium text-slate-700">Cron 调度表达式 *</label>
          <input
            v-model="form.schedule"
            placeholder="0 3 * * *"
            class="w-full max-w-sm rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
          <div class="mt-2 flex flex-wrap gap-1.5">
            <button
              v-for="p in schedulePresets"
              :key="p.expr"
              type="button"
              class="rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-[11px] text-slate-600 hover:border-slate-900 hover:text-slate-900"
              @click="form.schedule = p.expr"
            >
              {{ p.label }} (<span class="font-mono">{{ p.expr }}</span>)
            </button>
          </div>
        </div>

        <!-- Backup Target & Storage Settings -->
        <div v-if="isBackupType" class="space-y-4 rounded-2xl border border-slate-200 bg-slate-50/60 p-5">
          <!-- DB Backup Target -->
          <div v-if="form.job_type === 'db_backup'" class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">选择要备份的数据库</label>
              <select
                v-if="dbOptions.length > 0"
                v-model="form.target"
                class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs"
              >
                <option v-for="d in dbOptions" :key="d.id" :value="d.id">{{ d.stack }} ({{ d.type }})</option>
              </select>
              <input
                v-else
                v-model="form.target"
                placeholder="stack:mysql"
                class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs"
              />
            </div>

            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">保留最近份数（本地与远端同步滚动清理）</label>
              <input
                v-model.number="form.keep_count"
                type="number"
                min="1"
                max="100"
                class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs"
              />
            </div>
          </div>

          <!-- Directory Backup Settings -->
          <div v-else-if="isDirBackup" class="space-y-4">
            <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
              <div class="sm:col-span-2">
                <label class="mb-1 block text-xs font-medium text-slate-700">指定备份目录路径 *</label>
                <div class="flex gap-2">
                  <input
                    v-model="form.target"
                    placeholder="支持任意宿主机绝对路径（如 /var/www/app、/etc/nginx）或受管目录名"
                    class="min-w-0 flex-1 rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
                  />
                  <button
                    type="button"
                    :disabled="previewLoading"
                    class="inline-flex shrink-0 items-center gap-1.5 rounded-xl border border-slate-300 bg-white px-3 py-2 text-xs font-medium text-slate-800 hover:border-slate-900 hover:bg-slate-50 disabled:opacity-50"
                    @click="runPreviewScan"
                  >
                    <Search class="h-3.5 w-3.5 text-sky-600" />
                    {{ previewLoading ? '扫描中...' : '预扫描预览' }}
                  </button>
                </div>
                <div v-if="quickDirs.length > 0" class="mt-2 flex flex-wrap items-center gap-1.5">
                  <span class="text-[10px] font-medium text-slate-500">快捷填入：</span>
                  <button
                    v-for="qd in quickDirs"
                    :key="qd.path"
                    type="button"
                    class="rounded-lg border border-slate-200 bg-white px-2 py-0.5 text-[11px] text-slate-600 hover:border-slate-900 hover:text-slate-900"
                    @click="form.target = qd.path"
                  >
                    {{ qd.label }}
                  </button>
                </div>
              </div>

              <div>
                <label class="mb-1 block text-xs font-medium text-slate-700">
                  {{ form.backup_mode === 'incremental' ? '周期保留份数（满周期自动新建基线）' : '保留最近份数' }}
                </label>
                <input
                  v-model.number="form.keep_count"
                  type="number"
                  min="2"
                  max="100"
                  class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs"
                />
              </div>
            </div>

            <!-- Full vs Incremental Selector -->
            <div>
              <label class="mb-2 block text-xs font-semibold text-slate-800">备份方式</label>
              <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                <button
                  type="button"
                  class="flex items-start gap-2.5 rounded-xl border p-3.5 text-left transition"
                  :class="
                    form.backup_mode === 'full'
                      ? 'border-slate-900 bg-slate-900 text-white'
                      : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400'
                  "
                  @click="form.backup_mode = 'full'"
                >
                  <FolderArchive class="mt-0.5 h-4 w-4 shrink-0" />
                  <div>
                    <div class="text-xs font-semibold">全量备份</div>
                    <div class="mt-0.5 text-[11px] opacity-80">每次完整打包目录内全部文件，单个归档即可独立恢复</div>
                  </div>
                </button>

                <button
                  type="button"
                  class="flex items-start gap-2.5 rounded-xl border p-3.5 text-left transition"
                  :class="
                    form.backup_mode === 'incremental'
                      ? 'border-slate-900 bg-slate-900 text-white'
                      : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400'
                  "
                  @click="form.backup_mode = 'incremental'"
                >
                  <Sparkles class="mt-0.5 h-4 w-4 shrink-0" />
                  <div>
                    <div class="text-xs font-semibold">增量备份（省空间 / 省流量）</div>
                    <div class="mt-0.5 text-[11px] opacity-80">
                      首次自动建全量基线，后续仅打包新增/修改文件；无变更自动跳过，并保护当前恢复链不被误删
                    </div>
                  </div>
                </button>
              </div>
            </div>

            <!-- Exclude Patterns -->
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">排除规则（可选，逗号分隔目录名或通配符）</label>
              <input
                v-model="form.exclude_patterns"
                placeholder="例如：node_modules, .git, *.log, cache"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
              <div class="mt-1.5 flex flex-wrap items-center gap-1.5">
                <span class="text-[10px] text-slate-500">常用排除：</span>
                <button
                  v-for="pat in excludePresets"
                  :key="pat"
                  type="button"
                  class="rounded-md border px-2 py-0.5 font-mono text-[10px] transition"
                  :class="
                    hasExclude(pat)
                      ? 'border-slate-900 bg-slate-900 text-white'
                      : 'border-slate-200 bg-white text-slate-600 hover:border-slate-400'
                  "
                  @click="toggleExcludePreset(pat)"
                >
                  {{ pat }}
                </button>
              </div>
            </div>

            <!-- Pre-scan Preview Panel -->
            <div v-if="previewErr" class="rounded-xl border border-red-200 bg-red-50 px-3.5 py-2 text-xs text-red-700">
              {{ previewErr }}
            </div>
            <div v-if="previewData" class="space-y-3 rounded-2xl border border-sky-200 bg-white p-4 text-xs">
              <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 pb-2.5">
                <div class="flex flex-wrap items-center gap-3">
                  <span class="font-semibold text-slate-900">预扫描结果</span>
                  <span class="rounded-md bg-emerald-50 px-2 py-0.5 font-semibold text-emerald-700">
                    将备份 {{ previewData.total_files }} 个文件 · {{ fmtSize(previewData.total_bytes) }}
                  </span>
                  <span
                    v-if="previewData.excluded_files > 0"
                    class="rounded-md bg-slate-100 px-2 py-0.5 text-slate-600"
                  >
                    已排除 {{ previewData.excluded_files }} 个文件（省下 {{ fmtSize(previewData.excluded_bytes) }}）
                  </span>
                </div>
                <button type="button" class="text-slate-400 hover:text-slate-700" @click="previewData = null">
                  <X class="h-4 w-4" />
                </button>
              </div>

              <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
                <!-- Top Subdirs (with 1-click exclude!) -->
                <div>
                  <div class="mb-1.5 text-[11px] font-semibold text-slate-700">顶级子目录体积分布（Top 8）</div>
                  <div v-if="!previewData.top_dirs?.length" class="text-[11px] text-slate-400">空目录</div>
                  <div v-else class="space-y-1.5">
                    <div v-for="d in previewData.top_dirs" :key="d.name" class="space-y-0.5">
                      <div class="flex items-center justify-between gap-2 text-[11px]">
                        <span class="truncate font-mono text-slate-800">{{ d.name }}</span>
                        <div class="flex shrink-0 items-center gap-2">
                          <span class="text-slate-500">{{ d.count }} 文件 · {{ fmtSize(d.bytes) }}</span>
                          <button
                            v-if="d.name !== '(根目录)'"
                            type="button"
                            class="inline-flex items-center gap-0.5 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] text-slate-600 hover:bg-red-50 hover:text-red-600"
                            title="加入排除规则并重扫"
                            @click="quickExcludeDir(d.name)"
                          >
                            <Ban class="h-2.5 w-2.5" /> 排除
                          </button>
                        </div>
                      </div>
                      <div class="h-1.5 w-full overflow-hidden rounded-full bg-slate-100">
                        <div class="h-full rounded-full bg-sky-500" :style="{ width: pct(d.bytes, previewData.total_bytes) + '%' }" />
                      </div>
                    </div>
                  </div>
                </div>

                <!-- Top Exts + Largest Files -->
                <div class="space-y-3">
                  <div>
                    <div class="mb-1.5 text-[11px] font-semibold text-slate-700">主要文件类型</div>
                    <div class="flex flex-wrap gap-1.5">
                      <span
                        v-for="e in previewData.top_exts"
                        :key="e.name"
                        class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 font-mono text-[10px] text-slate-700"
                      >
                        {{ e.name }} ({{ e.count }} · {{ fmtSize(e.bytes) }})
                      </span>
                    </div>
                  </div>
                  <div v-if="previewData.largest_files?.length">
                    <div class="mb-1 text-[11px] font-semibold text-slate-700">体积最大文件（排查大文件漏排）</div>
                    <ul class="max-h-28 space-y-0.5 overflow-auto font-mono text-[10px] text-slate-600">
                      <li v-for="lf in previewData.largest_files" :key="lf.path" class="flex items-center justify-between gap-2">
                        <span class="truncate" :title="lf.path">{{ lf.path }}</span>
                        <span class="shrink-0 text-slate-400">{{ fmtSize(lf.size) }}</span>
                      </li>
                    </ul>
                  </div>
                </div>
              </div>

              <!-- Sample files toggle -->
              <div v-if="previewData.sample_files?.length" class="border-t border-slate-100 pt-2">
                <button
                  type="button"
                  class="text-[11px] font-medium text-sky-600 hover:underline"
                  @click="showSampleFiles = !showSampleFiles"
                >
                  {{ showSampleFiles ? '收起待备份文件样例' : `展开待备份文件样例（前 ${previewData.sample_files.length} 个）` }}
                </button>
                <ul
                  v-if="showSampleFiles"
                  class="mt-2 max-h-36 space-y-0.5 overflow-auto rounded-lg bg-slate-50 p-2 font-mono text-[10px] text-slate-600"
                >
                  <li v-for="sf in previewData.sample_files" :key="sf.path" class="flex justify-between gap-2">
                    <span class="truncate">{{ sf.path }}</span>
                    <span class="shrink-0 text-slate-400">{{ fmtSize(sf.size) }}</span>
                  </li>
                </ul>
              </div>
            </div>
          </div>

          <!-- Remote Storage Binding -->
          <div class="border-t border-slate-200/80 pt-4">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <label class="inline-flex items-center gap-1.5 text-xs font-semibold text-slate-800">
                <Cloud class="h-3.5 w-3.5 text-sky-600" /> 指定备份存储目标
              </label>
              <button
                type="button"
                class="text-[11px] font-medium text-sky-600 hover:underline"
                @click="router.push('/storage/new')"
              >
                + 添加 S3 / WebDAV / SFTP 存储
              </button>
            </div>
            <div class="mt-2 grid grid-cols-1 gap-3 sm:grid-cols-2">
              <select
                v-model.number="form.storage_id"
                class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs text-slate-800"
              >
                <option :value="0">仅保存在服务器本地目录</option>
                <option v-for="st in storages" :key="st.id" :value="st.id">
                  同步至远程：{{ st.name }} ({{ st.provider.toUpperCase() }}){{ st.is_default ? ' · 默认' : '' }}
                </option>
              </select>

              <label
                v-if="form.storage_id > 0"
                class="flex cursor-pointer items-center gap-2 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs text-slate-700"
              >
                <input v-model="form.keep_local" type="checkbox" class="rounded border-slate-300" />
                同时保留本地副本（取消则上传后自动删本地以省空间）
              </label>
            </div>
          </div>
        </div>

        <div v-else-if="form.job_type === 'url'">
          <label class="mb-1 block text-xs font-medium text-slate-700">目标 URL *</label>
          <input
            v-model="form.target"
            placeholder="https://example.com/api/cron/heartbeat"
            class="w-full rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs"
          />
        </div>

        <div v-else-if="form.job_type === 'shell'">
          <label class="mb-1 block text-xs font-medium text-slate-700">Shell 命令 / 脚本 *</label>
          <textarea
            v-model="form.target"
            rows="4"
            placeholder="echo 'hello from ypanel cron'"
            class="w-full rounded-xl border border-slate-200 bg-slate-950 p-3.5 font-mono text-xs text-emerald-300"
          />
        </div>

        <div v-else class="rounded-xl bg-slate-50 px-4 py-3 text-xs text-slate-600">
          将定期执行 <code class="font-mono">docker image prune -f && docker builder prune -f</code> 释放无用镜像和构建缓存，不影响运行中容器。
        </div>

        <div class="flex items-center justify-between rounded-xl border border-amber-200/70 bg-amber-50/60 px-4 py-2.5 text-[11px] text-amber-900">
          <span class="inline-flex items-center gap-1.5">
            <Bell class="h-3.5 w-3.5 text-amber-600" />
            当备份导出失败或远程存储上传异常时，系统会自动触发已启用的告警 Webhook。
          </span>
          <button
            type="button"
            class="shrink-0 font-semibold text-amber-800 hover:underline"
            @click="router.push('/settings/notifications')"
          >
            管理告警通道 →
          </button>
        </div>
      </div>

      <div class="flex items-center justify-between border-t border-slate-200 bg-slate-50 px-6 py-3.5">
        <label class="flex cursor-pointer items-center gap-2 text-xs text-slate-700">
          <input v-model="form.enabled" type="checkbox" class="rounded border-slate-300" />
          保存后立即启用调度
        </label>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100"
            @click="router.push('/cron')"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="saving"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="save"
          >
            <Save class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存任务' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
