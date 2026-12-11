<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { Clock, Plus, Play, Pencil, Trash2, RefreshCw, Terminal, X, Cloud, Bell, Archive } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'

interface CronJob {
  id: number
  name: string
  schedule: string
  job_type: string
  target: string
  backup_mode?: string
  exclude_patterns?: string
  keep_count: number
  storage_id: number
  keep_local: boolean
  enabled: boolean
  last_status: string
  last_run_at: number
  last_output: string
  next_run_at?: number
  next_run_text?: string
}

interface StorageTarget {
  id: number
  name: string
  provider: string
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const jobs = ref<CronJob[]>([])
const storages = ref<StorageTarget[]>([])
const schedulerTime = ref('')
const schedulerTz = ref('')
const schedulerOffset = ref('')
const loading = ref(false)
const ready = ref(false)
const runningId = ref(0)
const outputModal = ref<{ open: boolean; title: string; output: string }>({ open: false, title: '', output: '' })

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<{ jobs: CronJob[]; storages?: StorageTarget[]; scheduler_time?: string; scheduler_tz?: string; scheduler_offset?: string }>('/api/cron')
    jobs.value = res.jobs || []
    storages.value = res.storages || []
    schedulerTime.value = res.scheduler_time || ''
    schedulerTz.value = res.scheduler_tz || ''
    schedulerOffset.value = res.scheduler_offset || ''
  } catch (e: any) {
    emit('toast', e.message || '加载计划任务失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

function isBackupJob(t: string) {
  return t === 'db_backup' || t === 'dir_backup' || t === 'site_backup'
}

function isDirJob(t: string) {
  return t === 'dir_backup' || t === 'site_backup'
}

function typeLabel(t: string) {
  const m: Record<string, string> = {
    db_backup: '数据库备份',
    dir_backup: '指定目录备份',
    site_backup: '指定目录备份',
    url: 'HTTP 触发',
    shell: 'Shell 脚本',
    docker_prune: 'Docker 清理',
  }
  return m[t] || t
}

function storageLabel(j: CronJob): string {
  if (!isBackupJob(j.job_type)) return ''
  if (!j.storage_id) return '仅本地'
  const st = storages.value.find((s) => s.id === j.storage_id)
  const name = st ? `${st.name} (${st.provider.toUpperCase()})` : `远程存储 #${j.storage_id}`
  return j.keep_local ? `${name} + 本地` : `仅 ${name}`
}

async function runNow(j: CronJob) {
  runningId.value = j.id
  try {
    const res = await apiFetch<{ ok: boolean; output: string; error?: string }>(`/api/cron/${j.id}/run`, { method: 'POST' })
    emit('toast', res.ok ? `任务「${j.name}」执行成功` : `任务执行失败: ${res.error}`, res.ok ? 'ok' : 'err')
    outputModal.value = { open: true, title: `${j.name} · 执行输出`, output: res.output || '(无输出)' }
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    runningId.value = 0
  }
}

async function toggleEnabled(j: CronJob) {
  try {
    await apiFetch(`/api/cron/${j.id}`, {
      method: 'PUT',
      body: JSON.stringify({ ...j, enabled: !j.enabled }),
    })
    emit('toast', `${j.name} 已${j.enabled ? '暂停' : '启用'}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function removeJob(j: CronJob) {
  if (!await askConfirm(`确定删除计划任务「${j.name}」吗？`)) return
  try {
    await apiFetch(`/api/cron/${j.id}`, { method: 'DELETE' })
    emit('toast', `已删除任务 ${j.name}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

function fmtTime(ts: number) {
  if (!ts) return '尚未运行'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="list" :rows="3" />
  <div v-else class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="text-xs text-slate-500">
        内置极简 Cron 调度器 · 共 <span class="font-semibold text-slate-900">{{ jobs.length }}</span> 项定时任务（支持数据库与指定目录全量/增量备份，失败自动触发 Webhook）
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/backups/incremental')"
        >
          <Archive class="h-3.5 w-3.5 text-violet-600" /> 增量备份管理
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/settings/notifications')"
        >
          <Bell class="h-3.5 w-3.5 text-amber-500" /> 失败告警
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="load"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
          @click="router.push('/cron/new')"
        >
          <Plus class="h-4 w-4" /> 新建计划任务
        </button>
      </div>
    </div>

    <!-- Scheduler Clock & Timezone Banner -->
    <div v-if="schedulerTime" class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-200/80 bg-white px-4 py-2.5 text-xs">
      <div class="flex flex-wrap items-center gap-2 text-slate-600">
        <Clock class="h-3.5 w-3.5 text-slate-400" />
        <span>调度器当前时间：</span>
        <span class="font-mono font-semibold text-slate-900 tabular-nums">{{ schedulerTime }}</span>
        <span class="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-600">
          {{ schedulerTz }} ({{ schedulerOffset }})
        </span>
      </div>
      <button
        type="button"
        class="text-[11px] font-medium text-indigo-600 hover:underline"
        @click="router.push('/settings/general')"
      >
        调整调度时区 →
      </button>
    </div>

    <div v-if="jobs.length === 0" class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center">
      <Clock class="mx-auto h-8 w-8 text-slate-300" />
      <p class="mt-3 text-sm font-medium text-slate-700">还没有配置计划任务</p>
      <p class="mt-1 text-xs text-slate-500">
        支持数据库定时备份、指定任意目录全量/增量备份（可自动同步至 S3 / WebDAV / SFTP 并滚动清理）、定时访问 URL、Shell 脚本与 Docker 镜像清理。
      </p>
      <button
        class="mt-4 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
        @click="router.push('/cron/new')"
      >
        <Plus class="h-4 w-4" /> 创建第一个任务
      </button>
    </div>

    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="divide-y divide-slate-100">
        <div
          v-for="j in jobs"
          :key="j.id"
          class="flex flex-col justify-between gap-4 px-5 py-4 hover:bg-slate-50/70 sm:flex-row sm:items-center"
        >
          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-sm font-semibold text-slate-900">{{ j.name }}</span>
              <span class="rounded-md bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-700">
                {{ typeLabel(j.job_type) }}
              </span>
              <span
                v-if="isDirJob(j.job_type)"
                class="rounded-md px-2 py-0.5 text-[10px] font-semibold"
                :class="j.backup_mode === 'incremental' ? 'bg-violet-50 text-violet-700' : 'bg-slate-100 text-slate-600'"
              >
                {{ j.backup_mode === 'incremental' ? '增量备份' : '全量备份' }}
              </span>
              <span class="rounded-md bg-blue-50 px-2 py-0.5 font-mono text-[11px] font-medium text-blue-700">
                {{ j.schedule }}
              </span>
              <span
                v-if="storageLabel(j)"
                class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[10px] font-medium"
                :class="j.storage_id > 0 ? 'bg-sky-50 text-sky-700' : 'bg-slate-100 text-slate-600'"
              >
                <Cloud v-if="j.storage_id > 0" class="h-3 w-3" /> {{ storageLabel(j) }}
              </span>
              <span
                class="rounded-full px-2 py-0.5 text-[10px] font-semibold"
                :class="j.enabled ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-400'"
              >
                {{ j.enabled ? '运行中' : '已暂停' }}
              </span>
              <span
                v-if="j.last_status"
                class="rounded-full px-2 py-0.5 text-[10px] font-semibold"
                :class="j.last_status === 'ok' ? 'bg-emerald-50 text-emerald-700' : 'bg-red-50 text-red-700'"
              >
                上次：{{ j.last_status === 'ok' ? '成功' : '失败' }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-500">
              <span v-if="j.target" class="max-w-md truncate font-mono text-slate-600">目标：{{ j.target }}</span>
              <span v-if="isBackupJob(j.job_type)">保留 {{ j.keep_count }} 份</span>
              <span v-if="isDirJob(j.job_type) && j.exclude_patterns" class="max-w-xs truncate text-slate-400">
                排除：{{ j.exclude_patterns }}
              </span>
              <span>上次执行：{{ fmtTime(j.last_run_at) }}</span>
              <span v-if="j.enabled && j.next_run_text" class="font-mono text-indigo-600 tabular-nums">下次执行：{{ j.next_run_text }}</span>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              :disabled="runningId === j.id"
              class="inline-flex items-center gap-1 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-40"
              @click="runNow(j)"
            >
              <Play class="h-3 w-3" /> {{ runningId === j.id ? '执行中...' : '立即执行' }}
            </button>
            <button
              v-if="j.last_output"
              class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-700 hover:bg-slate-100"
              @click="outputModal = { open: true, title: `${j.name} · 最近输出`, output: j.last_output }"
            >
              <Terminal class="h-3.5 w-3.5" /> 日志
            </button>
            <button
              class="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs text-slate-700 hover:bg-slate-100"
              @click="toggleEnabled(j)"
            >
              {{ j.enabled ? '暂停' : '启用' }}
            </button>
            <button
              class="rounded-lg p-2 text-slate-400 hover:bg-slate-100 hover:text-slate-900"
              title="编辑"
              @click="router.push(`/cron/${j.id}/edit`)"
            >
              <Pencil class="h-4 w-4" />
            </button>
            <button
              class="rounded-lg p-2 text-slate-400 hover:bg-red-50 hover:text-red-600"
              title="删除"
              @click="removeJob(j)"
            >
              <Trash2 class="h-4 w-4" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Last output viewer modal -->
    <div v-if="outputModal.open" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="outputModal.open = false">
      <div class="w-full max-w-2xl overflow-hidden rounded-2xl bg-slate-950 text-slate-100 shadow-2xl">
        <div class="flex items-center justify-between border-b border-slate-800 px-5 py-3">
          <span class="font-mono text-xs text-slate-300">{{ outputModal.title }}</span>
          <button class="text-slate-400 hover:text-white" @click="outputModal.open = false"><X class="h-4 w-4" /></button>
        </div>
        <pre class="max-h-[65vh] overflow-auto p-5 font-mono text-xs leading-relaxed text-emerald-300">{{ outputModal.output }}</pre>
      </div>
    </div>
  </div>
</template>
