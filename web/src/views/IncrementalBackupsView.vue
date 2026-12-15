<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import {
  Archive,
  Plus,
  RefreshCw,
  Play,
  RotateCcw,
  Download,
  Eye,
  Trash2,
  Cloud,
  HardDrive,
  Sparkles,
  FolderOpen,
  Clock,
  ChevronDown,
  ChevronRight,
  Layers,
  CheckCircle2,
  Search,
  X,
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import UiCheckbox from '../components/ui/UiCheckbox.vue'
import { apiFetch, apiUrl } from '../api'

interface SnapshotRecord {
  archive: string
  file: string
  mode: string
  base_archive: string
  size: number
  created_at: number
  total_files: number
  added_count: number
  modified_count: number
  deleted_count: number
  storage_id?: number
  local_exists: boolean
  is_base?: boolean
  is_active?: boolean
}

interface SnapshotChain {
  id: string
  job_id: number
  slug: string
  target_path: string
  base_archive: string
  last_archive: string
  storage_id: number
  exclude_patterns: string
  keep_count: number
  total_files: number
  updated_at: number
  active_chain: SnapshotRecord[]
  older_snapshots: SnapshotRecord[]
  local_bytes: number
  job_name?: string
  job_schedule?: string
  job_mode?: string
  job_keep_local?: boolean
  storage_name?: string
  storage_provider?: string
}

interface PendingJob {
  id: number
  name: string
  schedule: string
  target: string
  backup_mode?: string
  storage_id?: number
}

interface GroupStat {
  name: string
  count: number
  bytes: number
}

interface ArchiveFileEntry {
  path: string
  size: number
}

interface ArchiveInspection {
  archive: string
  mode: string
  source_dir?: string
  base_archive?: string
  parent_archive?: string
  created_at?: string
  added?: string[]
  modified?: string[]
  deleted?: string[]
  entries?: ArchiveFileEntry[]
  total_entries: number
  uncompressed_bytes: number
  compressed_bytes?: number
  top_dirs?: GroupStat[]
  top_exts?: GroupStat[]
  truncated?: boolean
}

interface FileSample {
  path: string
  size: number
}

interface DryRunReport {
  chain_id: string
  source_dir: string
  base_archive: string
  total_files: number
  total_bytes: number
  estimated_bytes: number
  added_count: number
  modified_count: number
  deleted_count: number
  added: FileSample[]
  modified: FileSample[]
  deleted: string[]
  truncated: boolean
  will_force_full: boolean
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const chains = ref<SnapshotChain[]>([])
const pendingJobs = ref<PendingJob[]>([])
const loading = ref(false)
const ready = ref(false)
const busyKey = ref('')

const olderOpen = ref<Record<string, boolean>>({})

// Inline rich diff/content inspector
const inspectKey = ref('') // "<chainId>::<archive>"
const inspectLoading = ref(false)
const inspectData = ref<ArchiveInspection | null>(null)
const inspectSource = ref('')
const inspectQuery = ref('')

// Inline Dry-Run pending changes panel per chain
const dryRunChainId = ref('')
const dryRunLoading = ref(false)
const dryRunReport = ref<DryRunReport | null>(null)

// Inline point-in-time restore panel
const restoreState = ref<{
  chain: SnapshotChain
  node: SnapshotRecord
  replayNames: string[]
  destMode: 'new' | 'original'
  destDir: string
  applyDeletes: boolean
  cleanExtra: boolean
} | null>(null)

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<{ chains: SnapshotChain[]; pending_jobs: PendingJob[] }>('/api/backups/chains')
    chains.value = res.chains || []
    pendingJobs.value = res.pending_jobs || []
  } catch (e: any) {
    emit('toast', e.message || '加载增量备份链失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

const totalActiveNodes = computed(() => chains.value.reduce((acc, c) => acc + (c.active_chain?.length || 0), 0))
const totalLocalBytes = computed(() => chains.value.reduce((acc, c) => acc + (c.local_bytes || 0), 0))

const filteredAdded = computed(() => {
  const list = inspectData.value?.added || []
  const q = inspectQuery.value.trim().toLowerCase()
  return q ? list.filter((p) => p.toLowerCase().includes(q)) : list
})
const filteredModified = computed(() => {
  const list = inspectData.value?.modified || []
  const q = inspectQuery.value.trim().toLowerCase()
  return q ? list.filter((p) => p.toLowerCase().includes(q)) : list
})
const filteredDeleted = computed(() => {
  const list = inspectData.value?.deleted || []
  const q = inspectQuery.value.trim().toLowerCase()
  return q ? list.filter((p) => p.toLowerCase().includes(q)) : list
})
const filteredEntries = computed(() => {
  const list = inspectData.value?.entries || []
  const q = inspectQuery.value.trim().toLowerCase()
  return q ? list.filter((e) => e.path.toLowerCase().includes(q)) : list
})

async function runPendingJob(j: PendingJob) {
  busyKey.value = 'job:' + j.id
  try {
    const res = await apiFetch<{ ok: boolean; output: string; error?: string }>(`/api/cron/${j.id}/run`, { method: 'POST' })
    if (!res.ok) {
      emit('toast', res.error || '执行失败', 'err')
    } else {
      emit('toast', `「${j.name}」首个基线已建立`)
    }
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    busyKey.value = ''
  }
}

async function runDryRun(chain: SnapshotChain) {
  if (dryRunChainId.value === chain.id && dryRunReport.value) {
    dryRunChainId.value = ''
    dryRunReport.value = null
    return
  }
  dryRunChainId.value = chain.id
  dryRunReport.value = null
  dryRunLoading.value = true
  try {
    const res = await apiFetch<{ report: DryRunReport }>(`/api/backups/chains/${encodeURIComponent(chain.id)}/dry-run`)
    dryRunReport.value = res.report
  } catch (e: any) {
    emit('toast', e.message || '检查待变更失败', 'err')
    dryRunChainId.value = ''
  } finally {
    dryRunLoading.value = false
  }
}

async function runSnapshot(chain: SnapshotChain, forceFull: boolean) {
  if (forceFull && !await askConfirm(`确定立即为「${chain.target_path}」重打一份全新的全量基线包吗？`)) return
  busyKey.value = `${chain.id}:${forceFull ? 'full' : 'inc'}`
  try {
    const res = await apiFetch<{ ok: boolean; output: string }>(`/api/backups/chains/${encodeURIComponent(chain.id)}/snapshot`, {
      method: 'POST',
      body: JSON.stringify({ force_full: forceFull }),
    })
    const firstLine = (res.output || '快照完成').split('\n')[0]
    emit('toast', firstLine)
    if (dryRunChainId.value === chain.id) {
      dryRunChainId.value = ''
      dryRunReport.value = null
    }
    await load()
  } catch (e: any) {
    emit('toast', e.message || '快照执行失败', 'err')
  } finally {
    busyKey.value = ''
  }
}

async function toggleInspect(chain: SnapshotChain, node: SnapshotRecord) {
  const key = `${chain.id}::${node.archive}`
  if (inspectKey.value === key) {
    inspectKey.value = ''
    inspectData.value = null
    return
  }
  inspectKey.value = key
  inspectData.value = null
  inspectQuery.value = ''
  inspectLoading.value = true
  try {
    const stId = node.storage_id || chain.storage_id || 0
    const res = await apiFetch<{ inspection: ArchiveInspection; source: string }>(
      `/api/backups/chains/inspect?file=${encodeURIComponent(node.file)}&storage_id=${stId}`,
    )
    inspectData.value = res.inspection
    inspectSource.value = res.source
  } catch (e: any) {
    emit('toast', e.message || '读取归档明细失败', 'err')
    inspectKey.value = ''
  } finally {
    inspectLoading.value = false
  }
}

function extractFileHref(chain: SnapshotChain, node: SnapshotRecord, relPath: string) {
  const stId = node.storage_id || chain.storage_id || 0
  return apiUrl(
    `/api/backups/chains/extract?file=${encodeURIComponent(node.file)}&path=${encodeURIComponent(relPath)}&storage_id=${stId}`,
  )
}

function compressionSavedPct(insp: ArchiveInspection): string {
  if (!insp.uncompressed_bytes || !insp.compressed_bytes || insp.compressed_bytes >= insp.uncompressed_bytes) return ''
  const saved = Math.round((1 - insp.compressed_bytes / insp.uncompressed_bytes) * 100)
  return saved > 0 ? `压缩省 ${saved}%` : ''
}

function openRestore(chain: SnapshotChain, node: SnapshotRecord) {
  let replay: string[] = [node.archive]
  const activeIdx = chain.active_chain.findIndex((n) => n.archive === node.archive)
  if (activeIdx >= 0) {
    replay = node.mode === 'full' ? [node.archive] : chain.active_chain.slice(0, activeIdx + 1).map((n) => n.archive)
  } else if (node.mode === 'incremental' && node.base_archive) {
    const base = chain.older_snapshots.find((n) => n.archive === node.base_archive)
    const mids = chain.older_snapshots
      .filter((n) => n.base_archive === node.base_archive && n.archive <= node.archive)
      .sort((a, b) => a.archive.localeCompare(b.archive))
    if (base) {
      replay = [base.archive, ...mids.map((m) => m.archive)]
    }
  }

  const now = new Date()
  const stamp = `${String(now.getHours()).padStart(2, '0')}${String(now.getMinutes()).padStart(2, '0')}`
  const basePath = chain.target_path.replace(/\/+$/, '')

  restoreState.value = {
    chain,
    node,
    replayNames: replay,
    destMode: 'new',
    destDir: `${basePath}-restore-${stamp}`,
    applyDeletes: true,
    cleanExtra: true,
  }
}

async function confirmRestore() {
  const rs = restoreState.value
  if (!rs) return
  const dest = rs.destMode === 'original' ? rs.chain.target_path : rs.destDir.trim()
  if (!dest) {
    emit('toast', '请填写目标恢复目录路径', 'err')
    return
  }
  const warn =
    rs.destMode === 'original'
      ? `确定按时间点「${rs.node.archive}」覆盖恢复原目录 ${dest} 吗？（共回放 ${rs.replayNames.length} 个归档）`
      : `确定按时间点「${rs.node.archive}」恢复到新目录 ${dest} 吗？（共回放 ${rs.replayNames.length} 个归档）`
  if (!await askConfirm(warn)) return

  busyKey.value = `restore:${rs.chain.id}`
  try {
    const res = await apiFetch<{
      ok: boolean
      report: { dest_dir: string; archives_used: string[]; files_written: number; files_deleted: number }
    }>(`/api/backups/chains/${encodeURIComponent(rs.chain.id)}/restore`, {
      method: 'POST',
      body: JSON.stringify({
        archive: rs.node.archive,
        dest_dir: dest,
        apply_deletes: rs.applyDeletes,
        clean_extra: rs.cleanExtra,
        storage_id: rs.node.storage_id || rs.chain.storage_id || 0,
      }),
    })
    const r = res.report
    emit(
      'toast',
      `恢复成功！已回放 ${r.archives_used.length} 个归档至 ${r.dest_dir}（写入 ${r.files_written} 文件，删除 ${r.files_deleted} 文件）`,
    )
    restoreState.value = null
  } catch (e: any) {
    emit('toast', e.message || '恢复失败', 'err')
  } finally {
    busyKey.value = ''
  }
}

async function deleteOlderArchive(node: SnapshotRecord) {
  if (!await askConfirm(`确定删除本地历史归档「${node.archive}」吗？`)) return
  try {
    await apiFetch(`/api/databases/backups?file=${encodeURIComponent(node.file)}`, { method: 'DELETE' })
    emit('toast', `已删除 ${node.archive}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message || '删除失败', 'err')
  }
}

async function removeChain(chain: SnapshotChain) {
  if (!await askConfirm(`确定移除目录「${chain.target_path}」的增量快照追踪记录吗？（不会删除原目录和关联的计划任务，下次执行将重打全量基线）`)) return
  const purge = await askConfirm('是否同时删除该目录保存在服务器本地的归档文件？（点击「取消」仅清除追踪清单，保留本地归档）')
  try {
    await apiFetch(`/api/backups/chains/${encodeURIComponent(chain.id)}?purge=${purge ? '1' : '0'}`, { method: 'DELETE' })
    emit('toast', '已移除增量快照链记录')
    await load()
  } catch (e: any) {
    emit('toast', e.message || '操作失败', 'err')
  }
}

function downloadHref(chain: SnapshotChain, node: SnapshotRecord) {
  if (node.local_exists) {
    return apiUrl(`/api/databases/backups/download?file=${encodeURIComponent(node.file)}`)
  }
  const stId = node.storage_id || chain.storage_id || 0
  if (stId > 0) {
    return apiUrl(`/api/storage/${stId}/objects/download?key=${encodeURIComponent(node.file)}`)
  }
  return ''
}

function fmtSize(sz: number) {
  if (!sz || sz <= 0) return '0 B'
  if (sz < 1024) return `${sz} B`
  if (sz < 1024 * 1024) return `${(sz / 1024).toFixed(1)} KB`
  return `${(sz / 1024 / 1024).toFixed(2)} MB`
}

function fmtTime(ts: number) {
  if (!ts) return '-'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="cards" :rows="3" />
  <div v-else class="space-y-5">
    <!-- KPI Row -->
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-[11px] font-medium text-slate-500">已托管目录链</div>
        <div class="mt-1 text-2xl font-bold text-slate-900">{{ chains.length }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-[11px] font-medium text-slate-500">活跃快照节点</div>
        <div class="mt-1 text-2xl font-bold text-violet-600">{{ totalActiveNodes }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-[11px] font-medium text-slate-500">本地归档占用</div>
        <div class="mt-1 text-2xl font-bold text-slate-900">{{ fmtSize(totalLocalBytes) }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-[11px] font-medium text-slate-500">待建首份基线</div>
        <div class="mt-1 text-2xl font-bold" :class="pendingJobs.length > 0 ? 'text-amber-600' : 'text-slate-400'">
          {{ pendingJobs.length }}
        </div>
      </div>
    </div>

    <!-- Action bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <p class="text-xs text-slate-500">
        支持检查当前待变更文件（Dry-Run）、查看任意快照的目录/类型统计与文件明细、按需提取单个文件，以及按时间点一键链式回放恢复。
      </p>
      <div class="flex flex-wrap items-center gap-2">
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/cron')"
        >
          <Clock class="h-3.5 w-3.5" /> 计划任务
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="load"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
          @click="router.push({ path: '/cron/new', query: { type: 'dir_backup', mode: 'incremental' } })"
        >
          <Plus class="h-4 w-4" /> 新建增量备份任务
        </button>
      </div>
    </div>

    <!-- Pending dir_backup jobs -->
    <div v-if="pendingJobs.length > 0" class="rounded-2xl border border-amber-200 bg-amber-50/70 p-4">
      <div class="mb-2.5 flex items-center gap-2 text-xs font-semibold text-amber-900">
        <Sparkles class="h-4 w-4 text-amber-600" /> 以下目录备份任务尚未运行首次备份（点击即可立即建立首个全量基线）
      </div>
      <div class="space-y-2">
        <div
          v-for="pj in pendingJobs"
          :key="pj.id"
          class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200/80 bg-white px-4 py-2.5"
        >
          <div class="min-w-0">
            <div class="flex items-center gap-2">
              <span class="text-xs font-semibold text-slate-900">{{ pj.name }}</span>
              <span class="rounded bg-violet-50 px-1.5 py-0.5 text-[10px] font-semibold text-violet-700">
                {{ pj.backup_mode === 'incremental' ? '增量模式' : '全量模式' }}
              </span>
              <span class="font-mono text-[11px] text-slate-400">{{ pj.schedule }}</span>
            </div>
            <div class="mt-0.5 truncate font-mono text-[11px] text-slate-600">{{ pj.target }}</div>
          </div>
          <button
            :disabled="busyKey === 'job:' + pj.id"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="runPendingJob(pj)"
          >
            <Play class="h-3 w-3" /> {{ busyKey === 'job:' + pj.id ? '建基线中...' : '立即建立首个基线' }}
          </button>
        </div>
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-if="chains.length === 0 && pendingJobs.length === 0"
      class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center"
    >
      <Archive class="mx-auto h-9 w-9 text-slate-300" />
      <p class="mt-3 text-sm font-semibold text-slate-700">还没有目录增量备份快照链</p>
      <p class="mx-auto mt-1 max-w-md text-xs text-slate-500">
        创建一个「指定目录备份（增量模式）」计划任务并运行一次后，这里就会展示完整的基线全量 + 增量时间轴、文件统计分布、单文件提取与按时间点一键恢复。
      </p>
      <button
        class="mt-5 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
        @click="router.push({ path: '/cron/new', query: { type: 'dir_backup', mode: 'incremental' } })"
      >
        <Plus class="h-4 w-4" /> 创建第一个增量备份任务
      </button>
    </div>

    <!-- Chain Cards -->
    <div v-for="chain in chains" :key="chain.id" class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <!-- Chain Header -->
      <div class="flex flex-col justify-between gap-4 border-b border-slate-100 bg-slate-50/60 px-5 py-4 lg:flex-row lg:items-center">
        <div class="min-w-0 space-y-1.5">
          <div class="flex flex-wrap items-center gap-2">
            <FolderOpen class="h-4 w-4 shrink-0 text-slate-700" />
            <span class="truncate font-mono text-sm font-semibold text-slate-900">{{ chain.target_path }}</span>
            <span v-if="chain.job_name" class="rounded-md bg-slate-200/70 px-2 py-0.5 text-[10px] font-medium text-slate-700">
              任务：{{ chain.job_name }}
            </span>
            <span
              v-if="chain.storage_name"
              class="inline-flex items-center gap-1 rounded-md bg-sky-50 px-2 py-0.5 text-[10px] font-medium text-sky-700"
            >
              <Cloud class="h-3 w-3" /> {{ chain.storage_name }} ({{ (chain.storage_provider || '').toUpperCase() }})
            </span>
          </div>
          <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-500">
            <span>监控文件：{{ chain.total_files }} 个</span>
            <span>活跃链长度：{{ chain.active_chain.length }} / {{ chain.keep_count || 7 }}</span>
            <span>本地占用：{{ fmtSize(chain.local_bytes) }}</span>
            <span v-if="chain.exclude_patterns" class="truncate">排除：{{ chain.exclude_patterns }}</span>
            <span>最近快照：{{ fmtTime(chain.updated_at) }}</span>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <button
            class="inline-flex items-center gap-1 rounded-xl border border-sky-200 bg-sky-50 px-3 py-1.5 text-xs font-medium text-sky-800 hover:bg-sky-100"
            @click="runDryRun(chain)"
          >
            <Search class="h-3.5 w-3.5" /> {{ dryRunChainId === chain.id ? '收起待变更' : '检查待变更' }}
          </button>
          <button
            :disabled="busyKey === `${chain.id}:inc`"
            class="inline-flex items-center gap-1 rounded-xl bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="runSnapshot(chain, false)"
          >
            <Play class="h-3 w-3" /> {{ busyKey === `${chain.id}:inc` ? '扫描中...' : '立即增量快照' }}
          </button>
          <button
            :disabled="busyKey === `${chain.id}:full`"
            class="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50"
            @click="runSnapshot(chain, true)"
          >
            <Layers class="h-3.5 w-3.5" /> {{ busyKey === `${chain.id}:full` ? '打包中...' : '重打全量基线' }}
          </button>
          <button
            class="rounded-xl border border-slate-200 bg-white p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600"
            title="移除追踪记录"
            @click="removeChain(chain)"
          >
            <Trash2 class="h-4 w-4" />
          </button>
        </div>
      </div>

      <!-- Inline Dry-Run Pending Changes Panel -->
      <div v-if="dryRunChainId === chain.id" class="border-b border-sky-200 bg-sky-50/70 px-5 py-4 text-xs">
        <div v-if="dryRunLoading" class="text-sky-700">正在对比当前磁盘目录与最新快照清单...</div>
        <div v-else-if="dryRunReport" class="space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-semibold text-sky-950">待备份变更预览（Dry-Run）</span>
              <span
                v-if="dryRunReport.will_force_full"
                class="rounded-md bg-amber-100 px-2 py-0.5 text-[10px] font-semibold text-amber-800"
              >
                已达保留上限，下次将自动新建全量基线
              </span>
              <span class="rounded-md bg-white px-2 py-0.5 text-[11px] text-slate-700">
                当前目录：{{ dryRunReport.total_files }} 文件 · {{ fmtSize(dryRunReport.total_bytes) }}
              </span>
              <span
                v-if="dryRunReport.added_count + dryRunReport.modified_count + dryRunReport.deleted_count > 0 || dryRunReport.will_force_full"
                class="rounded-md bg-sky-100 px-2 py-0.5 font-semibold text-sky-900"
              >
                预计打包原文件：{{ fmtSize(dryRunReport.estimated_bytes) }}
              </span>
            </div>
            <div class="flex items-center gap-2">
              <button
                v-if="dryRunReport.added_count + dryRunReport.modified_count + dryRunReport.deleted_count > 0 || dryRunReport.will_force_full"
                :disabled="busyKey === `${chain.id}:inc`"
                class="inline-flex items-center gap-1 rounded-lg bg-slate-900 px-3 py-1 text-[11px] font-medium text-white hover:bg-slate-800 disabled:opacity-50"
                @click="runSnapshot(chain, false)"
              >
                <Play class="h-3 w-3" /> 立即备份这些变更
              </button>
              <button class="text-sky-700 hover:text-sky-950" @click="dryRunChainId = ''">
                <X class="h-4 w-4" />
              </button>
            </div>
          </div>

          <div
            v-if="dryRunReport.added_count === 0 && dryRunReport.modified_count === 0 && dryRunReport.deleted_count === 0 && !dryRunReport.will_force_full"
            class="flex items-center gap-2 rounded-xl border border-emerald-200 bg-white px-3.5 py-2.5 text-emerald-700"
          >
            <CheckCircle2 class="h-4 w-4 shrink-0" />
            当前目录与最新快照完全一致，暂无新增、修改或删除文件（执行增量将自动跳过）。
          </div>

          <div v-else class="grid grid-cols-1 gap-3 md:grid-cols-3">
            <div class="rounded-xl border border-emerald-200/80 bg-white p-3">
              <div class="mb-1.5 text-[11px] font-semibold text-emerald-700">待新增 ({{ dryRunReport.added_count }})</div>
              <div v-if="!dryRunReport.added?.length" class="text-[11px] text-slate-400">无</div>
              <ul v-else class="max-h-36 space-y-0.5 overflow-auto font-mono text-[10px] text-slate-700">
                <li v-for="f in dryRunReport.added" :key="f.path" class="flex justify-between gap-2">
                  <span class="truncate" :title="f.path">+ {{ f.path }}</span>
                  <span class="shrink-0 text-slate-400">{{ fmtSize(f.size) }}</span>
                </li>
              </ul>
            </div>
            <div class="rounded-xl border border-amber-200/80 bg-white p-3">
              <div class="mb-1.5 text-[11px] font-semibold text-amber-700">待修改 ({{ dryRunReport.modified_count }})</div>
              <div v-if="!dryRunReport.modified?.length" class="text-[11px] text-slate-400">无</div>
              <ul v-else class="max-h-36 space-y-0.5 overflow-auto font-mono text-[10px] text-slate-700">
                <li v-for="f in dryRunReport.modified" :key="f.path" class="flex justify-between gap-2">
                  <span class="truncate" :title="f.path">~ {{ f.path }}</span>
                  <span class="shrink-0 text-slate-400">{{ fmtSize(f.size) }}</span>
                </li>
              </ul>
            </div>
            <div class="rounded-xl border border-red-200/80 bg-white p-3">
              <div class="mb-1.5 text-[11px] font-semibold text-red-700">待记录删除 ({{ dryRunReport.deleted_count }})</div>
              <div v-if="!dryRunReport.deleted?.length" class="text-[11px] text-slate-400">无</div>
              <ul v-else class="max-h-36 space-y-0.5 overflow-auto font-mono text-[10px] text-slate-700">
                <li v-for="f in dryRunReport.deleted" :key="f" class="truncate" :title="f">- {{ f }}</li>
              </ul>
            </div>
          </div>
        </div>
      </div>

      <!-- Inline Point-in-Time Restore Bar -->
      <div
        v-if="restoreState && restoreState.chain.id === chain.id"
        class="border-b border-amber-200 bg-amber-50/80 px-5 py-4"
      >
        <div class="flex items-start justify-between gap-3">
          <div class="space-y-2.5 text-xs">
            <div class="flex items-center gap-2 font-semibold text-amber-950">
              <RotateCcw class="h-4 w-4 text-amber-700" />
              按时间点链式恢复至：
              <span class="font-mono">{{ restoreState.node.archive }}</span>
            </div>
            <div class="flex flex-wrap items-center gap-1 text-[11px] text-amber-900">
              <span class="font-medium">回放顺序（{{ restoreState.replayNames.length }} 步）：</span>
              <template v-for="(name, i) in restoreState.replayNames" :key="name">
                <span v-if="i > 0" class="text-amber-500">→</span>
                <span class="rounded bg-white/90 px-1.5 py-0.5 font-mono text-[10px] text-slate-800">{{ name }}</span>
              </template>
            </div>

            <div class="flex flex-wrap items-center gap-4 pt-1">
              <label class="flex cursor-pointer items-center gap-1.5 text-amber-950">
                <input v-model="restoreState.destMode" type="radio" value="new" />
                恢复到新目录（推荐，安全对比不覆盖线上）
              </label>
              <label class="flex cursor-pointer items-center gap-1.5 text-amber-950">
                <input v-model="restoreState.destMode" type="radio" value="original" />
                直接覆盖恢复原目录
              </label>
            </div>

            <div v-if="restoreState.destMode === 'new'" class="max-w-lg">
              <input
                v-model="restoreState.destDir"
                placeholder="/path/to/restore-dir"
                class="w-full rounded-xl border border-amber-300 bg-white px-3 py-1.5 font-mono text-xs text-slate-900 focus:border-amber-600 focus:outline-none"
              />
            </div>

            <div class="flex flex-wrap items-center gap-4 pt-1">
              <div class="flex cursor-pointer items-center gap-2 text-[11px] text-amber-900" @click="restoreState.cleanExtra = !restoreState.cleanExtra">
                <UiCheckbox v-model="restoreState.cleanExtra" tone="amber" />
                <span>严格还原该时间点状态（自动清理此节点之后新增的多余文件；排除规则内的文件不受影响）</span>
              </div>
              <div class="flex cursor-pointer items-center gap-2 text-[11px] text-amber-900" @click="restoreState.applyDeletes = !restoreState.applyDeletes">
                <UiCheckbox v-model="restoreState.applyDeletes" tone="amber" />
                <span>同步应用增量删除清单</span>
              </div>
              <button
                :disabled="busyKey === `restore:${chain.id}`"
                class="inline-flex items-center gap-1.5 rounded-xl bg-amber-700 px-4 py-1.5 text-xs font-medium text-white hover:bg-amber-800 disabled:opacity-50"
                @click="confirmRestore"
              >
                <CheckCircle2 class="h-3.5 w-3.5" /> {{ busyKey === `restore:${chain.id}` ? '正在回放恢复...' : '确认开始链式恢复' }}
              </button>
            </div>
          </div>
          <button class="text-amber-700 hover:text-amber-950" @click="restoreState = null">
            <X class="h-4 w-4" />
          </button>
        </div>
      </div>

      <!-- Active Snapshot Chain Timeline -->
      <div class="p-5">
        <div v-if="chain.active_chain.length === 0" class="py-6 text-center text-xs text-slate-400">
          当前链已重置，点击右上角「立即增量快照」或等待定时调度自动生成新的基线全量包。
        </div>

        <div v-else class="relative space-y-3 pl-5 before:absolute before:bottom-3 before:left-2 before:top-3 before:w-0.5 before:bg-slate-200">
          <div v-for="(node, idx) in chain.active_chain" :key="node.archive" class="relative">
            <span
              class="absolute -left-5 top-3.5 flex h-4 w-4 items-center justify-center rounded-full ring-4 ring-white"
              :class="node.mode === 'full' ? 'bg-slate-900' : 'bg-violet-500'"
            />

            <div class="rounded-xl border border-slate-200/80 bg-white p-3.5 transition hover:border-slate-300">
              <div class="flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
                <div class="min-w-0 space-y-1">
                  <div class="flex flex-wrap items-center gap-2">
                    <span
                      class="rounded-md px-2 py-0.5 text-[10px] font-semibold"
                      :class="node.mode === 'full' ? 'bg-slate-900 text-white' : 'bg-violet-50 text-violet-700'"
                    >
                      {{ node.mode === 'full' ? '基线全量' : `增量 #${idx}` }}
                    </span>
                    <span class="truncate font-mono text-xs font-medium text-slate-900">{{ node.archive }}</span>
                    <span class="font-mono text-[11px] text-slate-500">{{ fmtSize(node.size) }}</span>
                    <span
                      v-if="node.local_exists && (node.storage_id || chain.storage_id)"
                      class="inline-flex items-center gap-1 rounded bg-emerald-50 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700"
                    >
                      <Cloud class="h-2.5 w-2.5" /> 本地 + 远程
                    </span>
                    <span
                      v-else-if="node.local_exists"
                      class="inline-flex items-center gap-1 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] text-slate-600"
                    >
                      <HardDrive class="h-2.5 w-2.5" /> 本地
                    </span>
                    <span
                      v-else
                      class="inline-flex items-center gap-1 rounded bg-sky-50 px-1.5 py-0.5 text-[10px] font-medium text-sky-700"
                    >
                      <Cloud class="h-2.5 w-2.5" /> 仅远程（恢复自动拉取）
                    </span>
                  </div>

                  <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-slate-500">
                    <span>{{ fmtTime(node.created_at) }}</span>
                    <template v-if="node.mode === 'full'">
                      <span v-if="node.total_files > 0" class="font-medium text-slate-700">完整打包 {{ node.total_files }} 个文件</span>
                    </template>
                    <template v-else>
                      <span class="font-medium text-emerald-700">+{{ node.added_count }} 新增</span>
                      <span class="font-medium text-amber-700">~{{ node.modified_count }} 修改</span>
                      <span class="font-medium text-red-600">-{{ node.deleted_count }} 删除</span>
                    </template>
                  </div>
                </div>

                <div class="flex flex-wrap items-center gap-1.5">
                  <button
                    class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                    @click="toggleInspect(chain, node)"
                  >
                    <Eye class="h-3 w-3" /> {{ inspectKey === `${chain.id}::${node.archive}` ? '收起内容' : '内容与明细' }}
                  </button>
                  <a
                    v-if="downloadHref(chain, node)"
                    :href="downloadHref(chain, node)"
                    class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                  >
                    <Download class="h-3 w-3" /> 下载
                  </a>
                  <button
                    class="inline-flex items-center gap-1 rounded-lg border border-amber-200 bg-amber-50 px-2.5 py-1 text-[11px] font-medium text-amber-800 hover:bg-amber-100"
                    @click="openRestore(chain, node)"
                  >
                    <RotateCcw class="h-3 w-3" /> 恢复到此节点
                  </button>
                </div>
              </div>

              <!-- Rich Inline Diff & Content Inspector -->
              <div
                v-if="inspectKey === `${chain.id}::${node.archive}`"
                class="mt-3 rounded-xl border border-slate-200 bg-slate-50/80 p-3.5 text-xs"
              >
                <div v-if="inspectLoading" class="text-slate-400">正在解析归档内容与目录分布...</div>
                <div v-else-if="inspectData" class="space-y-3">
                  <!-- Summary Stats Bar -->
                  <div class="flex flex-wrap items-center justify-between gap-2">
                    <div class="flex flex-wrap items-center gap-2 text-[11px]">
                      <span class="rounded-md bg-slate-900 px-2 py-0.5 font-semibold text-white">
                        共 {{ inspectData.total_entries }} 个归档文件
                      </span>
                      <span class="rounded-md bg-white px-2 py-0.5 text-slate-700">
                        原体积 {{ fmtSize(inspectData.uncompressed_bytes) }}
                        <template v-if="inspectData.compressed_bytes"> → 归档 {{ fmtSize(inspectData.compressed_bytes) }}</template>
                      </span>
                      <span
                        v-if="compressionSavedPct(inspectData)"
                        class="rounded-md bg-emerald-50 px-2 py-0.5 font-semibold text-emerald-700"
                      >
                        {{ compressionSavedPct(inspectData) }}
                      </span>
                      <span class="text-slate-500">
                        来源：{{ inspectSource === 'remote' ? '远程流式读取' : '本地磁盘' }}
                      </span>
                    </div>

                    <!-- Live Search Box -->
                    <div class="relative w-full sm:w-56">
                      <Search class="pointer-events-none absolute left-2.5 top-2 h-3 w-3 text-slate-400" />
                      <input
                        v-model="inspectQuery"
                        placeholder="搜索归档内的文件名..."
                        class="w-full rounded-lg border border-slate-200 bg-white py-1 pl-7 pr-2.5 text-[11px] focus:border-slate-900 focus:outline-none"
                      />
                    </div>
                  </div>

                  <!-- Subdir & Extension Distribution Pills -->
                  <div v-if="inspectData.top_dirs?.length || inspectData.top_exts?.length" class="space-y-1.5 rounded-lg border border-slate-200/70 bg-white p-2.5">
                    <div v-if="inspectData.top_dirs?.length" class="flex flex-wrap items-center gap-1.5">
                      <span class="text-[10px] font-semibold text-slate-500">目录分布：</span>
                      <span
                        v-for="d in inspectData.top_dirs"
                        :key="d.name"
                        class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-700"
                      >
                        {{ d.name }} ({{ d.count }} · {{ fmtSize(d.bytes) }})
                      </span>
                    </div>
                    <div v-if="inspectData.top_exts?.length" class="flex flex-wrap items-center gap-1.5">
                      <span class="text-[10px] font-semibold text-slate-500">文件类型：</span>
                      <span
                        v-for="e in inspectData.top_exts"
                        :key="e.name"
                        class="rounded bg-sky-50 px-1.5 py-0.5 font-mono text-[10px] text-sky-800"
                      >
                        {{ e.name }} ({{ e.count }})
                      </span>
                    </div>
                  </div>

                  <!-- Incremental Diff 3-Column View (with Single-File Extract!) -->
                  <template v-if="inspectData.mode === 'incremental'">
                    <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
                      <div class="rounded-lg border border-emerald-200/70 bg-white p-2.5">
                        <div class="mb-1.5 text-[11px] font-semibold text-emerald-700">
                          新增文件 ({{ filteredAdded.length }})
                        </div>
                        <div v-if="!filteredAdded.length" class="text-[11px] text-slate-400">无匹配</div>
                        <ul v-else class="max-h-44 space-y-1 overflow-auto font-mono text-[10px] text-slate-700">
                          <li v-for="f in filteredAdded" :key="f" class="flex items-center justify-between gap-1.5">
                            <span class="truncate" :title="f">+ {{ f }}</span>
                            <a
                              :href="extractFileHref(chain, node, f)"
                              class="shrink-0 rounded bg-emerald-50 px-1.5 py-0.5 font-sans text-[10px] text-emerald-700 hover:bg-emerald-100"
                              title="单独下载此文件"
                            >
                              提取
                            </a>
                          </li>
                        </ul>
                      </div>
                      <div class="rounded-lg border border-amber-200/70 bg-white p-2.5">
                        <div class="mb-1.5 text-[11px] font-semibold text-amber-700">
                          修改文件 ({{ filteredModified.length }})
                        </div>
                        <div v-if="!filteredModified.length" class="text-[11px] text-slate-400">无匹配</div>
                        <ul v-else class="max-h-44 space-y-1 overflow-auto font-mono text-[10px] text-slate-700">
                          <li v-for="f in filteredModified" :key="f" class="flex items-center justify-between gap-1.5">
                            <span class="truncate" :title="f">~ {{ f }}</span>
                            <a
                              :href="extractFileHref(chain, node, f)"
                              class="shrink-0 rounded bg-amber-50 px-1.5 py-0.5 font-sans text-[10px] text-amber-800 hover:bg-amber-100"
                              title="单独下载此文件"
                            >
                              提取
                            </a>
                          </li>
                        </ul>
                      </div>
                      <div class="rounded-lg border border-red-200/70 bg-white p-2.5">
                        <div class="mb-1.5 text-[11px] font-semibold text-red-700">
                          删除记录 ({{ filteredDeleted.length }})
                        </div>
                        <div v-if="!filteredDeleted.length" class="text-[11px] text-slate-400">无匹配</div>
                        <ul v-else class="max-h-44 space-y-1 overflow-auto font-mono text-[10px] text-slate-700">
                          <li v-for="f in filteredDeleted" :key="f" class="truncate" :title="f">- {{ f }}</li>
                        </ul>
                      </div>
                    </div>
                  </template>

                  <!-- Full Archive File Browser (searchable + single-file extract!) -->
                  <template v-else>
                    <div class="max-h-56 overflow-auto rounded-lg border border-slate-200 bg-white">
                      <div v-if="!filteredEntries.length" class="py-6 text-center text-[11px] text-slate-400">没有匹配的文件</div>
                      <ul v-else class="divide-y divide-slate-100 font-mono text-[10px] text-slate-700">
                        <li
                          v-for="entry in filteredEntries"
                          :key="entry.path"
                          class="flex items-center justify-between gap-2 px-3 py-1.5 hover:bg-slate-50"
                        >
                          <span class="truncate" :title="entry.path">{{ entry.path }}</span>
                          <div class="flex shrink-0 items-center gap-2">
                            <span class="text-slate-400">{{ fmtSize(entry.size) }}</span>
                            <a
                              :href="extractFileHref(chain, node, entry.path)"
                              class="inline-flex items-center gap-0.5 rounded bg-slate-100 px-1.5 py-0.5 font-sans text-[10px] font-medium text-slate-700 hover:bg-slate-900 hover:text-white"
                              title="单独提取下载此文件"
                            >
                              <Download class="h-2.5 w-2.5" /> 提取
                            </a>
                          </div>
                        </li>
                      </ul>
                      <div v-if="inspectData.truncated" class="border-t border-slate-100 bg-slate-50 px-3 py-1.5 text-[10px] text-slate-400">
                        已展示前 1000 条文件（归档共 {{ inspectData.total_entries }} 项）
                      </div>
                    </div>
                  </template>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Older Rotated Archives -->
        <div v-if="chain.older_snapshots.length > 0" class="mt-4 border-t border-slate-100 pt-3">
          <button
            class="inline-flex items-center gap-1 text-xs font-medium text-slate-500 hover:text-slate-900"
            @click="olderOpen[chain.id] = !olderOpen[chain.id]"
          >
            <ChevronDown v-if="olderOpen[chain.id]" class="h-3.5 w-3.5" />
            <ChevronRight v-else class="h-3.5 w-3.5" />
            历史轮转归档（{{ chain.older_snapshots.length }} 份，可单独查看、下载或清理）
          </button>

          <div v-if="olderOpen[chain.id]" class="mt-2.5 divide-y divide-slate-100 rounded-xl border border-slate-200/70">
            <div
              v-for="old in chain.older_snapshots"
              :key="old.archive"
              class="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2 text-xs hover:bg-slate-50"
            >
              <div class="flex flex-wrap items-center gap-2">
                <span
                  class="rounded px-1.5 py-0.5 text-[10px] font-medium"
                  :class="old.mode === 'full' ? 'bg-slate-100 text-slate-700' : 'bg-violet-50 text-violet-700'"
                >
                  {{ old.mode === 'full' ? '历史全量' : '历史增量' }}
                </span>
                <span class="font-mono text-slate-800">{{ old.archive }}</span>
                <span class="font-mono text-[11px] text-slate-400">{{ fmtSize(old.size) }}</span>
                <span class="text-[11px] text-slate-400">{{ fmtTime(old.created_at) }}</span>
              </div>
              <div class="flex items-center gap-1.5">
                <a
                  v-if="downloadHref(chain, old)"
                  :href="downloadHref(chain, old)"
                  class="rounded-lg border border-slate-200 bg-white px-2 py-0.5 text-[11px] text-slate-700 hover:bg-slate-100"
                >
                  下载
                </a>
                <button
                  class="rounded-lg border border-amber-200 bg-amber-50 px-2 py-0.5 text-[11px] text-amber-800 hover:bg-amber-100"
                  @click="openRestore(chain, old)"
                >
                  恢复
                </button>
                <button
                  v-if="old.local_exists"
                  class="rounded-lg p-1 text-slate-400 hover:bg-red-50 hover:text-red-600"
                  title="删除本地归档"
                  @click="deleteOlderArchive(old)"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
