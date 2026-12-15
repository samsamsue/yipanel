<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import {
  Database,
  Copy,
  Download,
  Upload,
  RotateCcw,
  Trash2,
  RefreshCw,
  Plus,
  Archive,
  Eye,
  EyeOff,
  Clock,
  Cloud,
  CloudUpload,
  Bell,
  FolderOpen,
  Users,
  Layers,
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import UiSelect from '../components/ui/UiSelect.vue'
import UiSwitch from '../components/ui/UiSwitch.vue'
import UiNumberInput from '../components/ui/UiNumberInput.vue'
import { apiFetch, apiUrl } from '../api'

interface DBInst {
  id: string
  stack: string
  type: string
  container: string
  host: string
  port: string
  host_port?: string
  database?: string
  username?: string
  password?: string
  dsn: string
  running: boolean
  backup_supported: boolean
  schemas?: string[]
}

interface BackupFile {
  file: string
  stack: string
  name: string
  size: number
  created_at: number
}

interface StorageTarget {
  id: number
  name: string
  provider: string
  is_default: boolean
  last_status: string
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const databases = ref<DBInst[]>([])
const backups = ref<BackupFile[]>([])
const storages = ref<StorageTarget[]>([])
const loading = ref(false)
const ready = ref(false)
const busyKey = ref('')
const revealed = ref<Record<string, boolean>>({})
const importTarget = ref<DBInst | null>(null)
const sqlInput = ref<HTMLInputElement | null>(null)

// Backup target preferences
const selectedStorageId = ref<number>(0)
const keepLocal = ref<boolean>(true)
const keepCount = ref<number>(7)
let initializedStorageDefault = false

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<{ databases: DBInst[]; backups: BackupFile[]; storages: StorageTarget[] }>('/api/databases')
    databases.value = res.databases || []
    backups.value = res.backups || []
    storages.value = res.storages || []
    if (!initializedStorageDefault) {
      const def = storages.value.find((s) => s.is_default)
      if (def) selectedStorageId.value = def.id
      initializedStorageDefault = true
    } else if (selectedStorageId.value > 0 && !storages.value.some((s) => s.id === selectedStorageId.value)) {
      selectedStorageId.value = 0
    }
  } catch (e: any) {
    emit('toast', e.message || '加载数据库失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

async function copyText(val: string, label: string) {
  try {
    await navigator.clipboard.writeText(val)
    emit('toast', `已复制 ${label}`)
  } catch {
    emit('toast', '复制失败，请手动复制', 'err')
  }
}

async function backupNow(db: DBInst) {
  busyKey.value = db.id
  try {
    const res = await apiFetch<{ backup: BackupFile; remote_note?: string }>(
      `/api/databases/${encodeURIComponent(db.stack)}/${encodeURIComponent(db.type)}/backup`,
      {
        method: 'POST',
        body: JSON.stringify({
          keep_count: keepCount.value || 7,
          storage_id: selectedStorageId.value,
          keep_local: selectedStorageId.value > 0 ? keepLocal.value : true,
        }),
      },
    )
    const msg = res.remote_note
      ? `备份成功：${res.backup.name}（${fmtSize(res.backup.size)}）· ${res.remote_note}`
      : `备份成功：${res.backup.name}（${fmtSize(res.backup.size)}）`
    emit('toast', msg)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    busyKey.value = ''
  }
}

async function uploadLocalToRemote(bf: BackupFile) {
  const targetId = selectedStorageId.value || storages.value[0]?.id || 0
  if (!targetId) {
    emit('toast', '请先添加远程存储', 'err')
    return
  }
  const st = storages.value.find((s) => s.id === targetId)
  busyKey.value = 'upload:' + bf.file
  try {
    const res = await apiFetch<{ remote_key: string; storage: string }>('/api/databases/backups/upload-remote', {
      method: 'POST',
      body: JSON.stringify({
        file: bf.file,
        storage_id: targetId,
        delete_local: false,
      }),
    })
    emit('toast', `已上传至 ${res.storage || st?.name}：${res.remote_key}`)
  } catch (e: any) {
    emit('toast', `上传远程失败：${e.message}`, 'err')
  } finally {
    busyKey.value = ''
  }
}

function triggerImport(db: DBInst) {
  importTarget.value = db
  sqlInput.value?.click()
}

async function onSqlSelected(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  const db = importTarget.value
  if (!f || !db) return
  if (!await askConfirm(`确定将「${f.name}」导入到 ${db.stack} (${db.database || db.type}) 吗？可能会覆盖现有表数据。`)) {
    input.value = ''
    return
  }
  busyKey.value = db.id + ':import'
  try {
    const fd = new FormData()
    fd.append('file', f)
    const resp = await fetch(apiUrl(`/api/databases/${encodeURIComponent(db.stack)}/${encodeURIComponent(db.type)}/import`), {
      method: 'POST',
      credentials: 'same-origin',
      body: fd,
    })
    const data = await resp.json().catch(() => ({}))
    if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`)
    emit('toast', `已成功导入 ${f.name} 到 ${db.database}`)
  } catch (e: any) {
    emit('toast', e.message || '导入失败', 'err')
  } finally {
    busyKey.value = ''
    input.value = ''
  }
}

function isDbBackupFile(bf: BackupFile) {
  return bf.stack !== 'sites' && !bf.stack?.startsWith('dir:') && /^.+?-(mysql|postgres|mongodb)-/.test(bf.name)
}

async function restoreBackup(bf: BackupFile) {
  const m = bf.name.match(/^.+?-(mysql|postgres|mongodb)-/)
  const dbType = m?.[1]
  if (!dbType || !bf.stack) {
    emit('toast', '无法识别备份文件对应的数据库类型', 'err')
    return
  }
  if (!await askConfirm(`确定将备份「${bf.name}」恢复回环境栈 ${bf.stack} 的 ${dbType} 数据库吗？将覆盖当前数据！`)) return
  busyKey.value = 'restore:' + bf.file
  try {
    await apiFetch(`/api/databases/${encodeURIComponent(bf.stack)}/${encodeURIComponent(dbType)}/restore`, {
      method: 'POST',
      body: JSON.stringify({ file: bf.file }),
    })
    emit('toast', `已成功恢复备份 ${bf.name}`)
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    busyKey.value = ''
  }
}

async function deleteBackup(bf: BackupFile) {
  if (!await askConfirm(`确定删除本地备份文件「${bf.name}」吗？`)) return
  try {
    await apiFetch(`/api/databases/backups?file=${encodeURIComponent(bf.file)}`, { method: 'DELETE' })
    emit('toast', `已删除 ${bf.name}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

function fmtSize(sz: number) {
  if (sz < 1024) return `${sz} B`
  if (sz < 1024 * 1024) return `${(sz / 1024).toFixed(1)} KB`
  return `${(sz / 1024 / 1024).toFixed(2)} MB`
}

function fmtTime(ts: number) {
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="cards" :rows="2" />
  <div v-else class="space-y-6">
    <input ref="sqlInput" type="file" accept=".sql,.gz,.archive" class="hidden" @change="onSqlSelected" />

    <!-- Top bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="text-xs text-slate-500">
        自动发现来自「环境工坊」的 <span class="font-semibold text-slate-900">{{ databases.length }}</span> 个数据库实例
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/backups/incremental')"
        >
          <Archive class="h-3.5 w-3.5 text-violet-600" /> 增量快照管理
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/storage')"
        >
          <Cloud class="h-3.5 w-3.5 text-sky-600" /> 远程存储 ({{ storages.length }})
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
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push({ path: '/stacks/new', query: { preset: 'db-only' } })"
        >
          <Layers class="h-3.5 w-3.5 text-slate-600" /> 部署数据库实例
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-800"
          @click="router.push('/databases/new')"
        >
          <Plus class="h-4 w-4" /> 新建数据库
        </button>
      </div>
    </div>

    <!-- Backup Destination Policy Bar -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
      <div class="flex flex-wrap items-center justify-between gap-4">
        <div class="flex flex-wrap items-center gap-3">
          <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-800">
            <CloudUpload class="h-4 w-4 text-sky-600" /> 手动备份目标
          </div>
          <div class="w-60">
            <UiSelect
              :model-value="selectedStorageId"
              size="sm"
              :options="[
                { value: 0, label: '仅保存到服务器本地' },
                ...storages.map((st) => ({
                  value: st.id,
                  label: `同步至 ${st.name} (${st.provider.toUpperCase()})${st.is_default ? ' · 默认' : ''}`,
                })),
              ]"
              @update:model-value="(v) => (selectedStorageId = Number(v))"
            />
          </div>

          <div
            v-if="selectedStorageId > 0"
            class="flex cursor-pointer items-center gap-2 text-xs text-slate-600"
            @click="keepLocal = !keepLocal"
          >
            <UiSwitch v-model="keepLocal" size="sm" label="同时保留本地副本" />
            <span>同时保留本地副本</span>
          </div>

          <div class="flex items-center gap-2 text-xs text-slate-600">
            <span>保留</span>
            <div class="w-28">
              <UiNumberInput v-model="keepCount" :min="1" :max="100" unit="份" size="sm" />
            </div>
          </div>
        </div>

        <div class="flex items-center gap-2 text-xs">
          <button
            v-if="selectedStorageId > 0"
            class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-[11px] font-medium text-slate-700 hover:bg-slate-50"
            @click="router.push(`/storage/${selectedStorageId}/files`)"
          >
            <FolderOpen class="h-3.5 w-3.5 text-sky-600" /> 浏览远程备份 / 远程恢复
          </button>
          <button
            v-else-if="storages.length === 0"
            class="text-[11px] font-medium text-sky-600 hover:underline"
            @click="router.push('/storage/new')"
          >
            + 配置 S3 / WebDAV / SFTP 异地备份
          </button>
        </div>
      </div>
    </div>

    <!-- Empty -->
    <div v-if="databases.length === 0" class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center">
      <Database class="mx-auto h-8 w-8 text-slate-300" />
      <p class="mt-3 text-sm font-medium text-slate-700">暂未发现受管数据库实例</p>
      <p class="mt-1 text-xs text-slate-500">
        在「环境工坊」勾选 MySQL / PostgreSQL / MongoDB / Redis 创建环境栈后，这里会自动展示连接信息与一键备份恢复。
      </p>
    </div>

    <!-- Instances Grid -->
    <div v-else class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <div
        v-for="db in databases"
        :key="db.id"
        class="flex flex-col justify-between rounded-2xl border border-slate-200/80 bg-white p-5"
      >
        <div>
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <Database class="h-4 w-4 text-sky-600" />
              <span class="font-mono text-sm font-semibold text-slate-900">{{ db.stack }}</span>
              <span class="rounded-md bg-slate-100 px-2 py-0.5 text-[11px] font-medium uppercase text-slate-700">{{ db.type }}</span>
            </div>
            <span
              class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium"
              :class="db.running ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-500'"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="db.running ? 'bg-emerald-500' : 'bg-slate-400'" />
              {{ db.running ? '运行中' : '未运行' }}
            </span>
          </div>

          <dl class="mt-3.5 space-y-1.5 rounded-xl bg-slate-50 p-3 text-xs">
            <div class="flex items-center justify-between gap-2">
              <dt class="text-slate-400">内网地址</dt>
              <dd class="font-mono text-slate-800">{{ db.host }}:{{ db.port }}</dd>
            </div>
            <div v-if="db.host_port" class="flex items-center justify-between gap-2">
              <dt class="text-slate-400">宿主机回环</dt>
              <dd class="font-mono text-slate-700">127.0.0.1:{{ db.host_port }}</dd>
            </div>
            <div v-if="db.database" class="flex items-center justify-between gap-2">
              <dt class="text-slate-400">数据库 / 用户</dt>
              <dd class="font-mono text-slate-800">{{ db.database }} / {{ db.username }}</dd>
            </div>
            <div class="flex items-center justify-between gap-2">
              <dt class="text-slate-400">密码</dt>
              <dd class="flex items-center gap-1.5 font-mono text-slate-800">
                <span>{{ revealed[db.id] ? db.password : '••••••••••••' }}</span>
                <button class="text-slate-400 hover:text-slate-700" @click="revealed[db.id] = !revealed[db.id]">
                  <EyeOff v-if="revealed[db.id]" class="h-3.5 w-3.5" />
                  <Eye v-else class="h-3.5 w-3.5" />
                </button>
                <button class="text-slate-400 hover:text-slate-700" @click="copyText(db.password || '', '密码')">
                  <Copy class="h-3.5 w-3.5" />
                </button>
              </dd>
            </div>
          </dl>

          <!-- Business Schemas Preview Pills -->
          <div v-if="(db.type === 'mysql' || db.type === 'postgres') && db.running" class="mt-3 flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] font-medium text-slate-500">
              业务库 ({{ db.schemas?.length || (db.database ? 1 : 0) }})：
            </span>
            <button
              v-for="sn in (db.schemas?.length ? db.schemas : db.database ? [db.database] : [])"
              :key="sn"
              class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 font-mono text-[11px] text-slate-700 hover:border-slate-900 hover:bg-white"
              @click="router.push(`/databases/${encodeURIComponent(db.stack)}/${encodeURIComponent(db.type)}`)"
            >
              {{ sn }}
            </button>
            <button
              class="inline-flex items-center gap-0.5 rounded-md border border-dashed border-sky-300 bg-sky-50/70 px-2 py-0.5 text-[11px] font-medium text-sky-700 hover:bg-sky-100"
              @click="router.push({ path: '/databases/new', query: { instance: db.id } })"
            >
              <Plus class="h-3 w-3" /> 建库
            </button>
          </div>
        </div>

        <div class="mt-4 flex flex-wrap items-center gap-2 border-t border-slate-100 pt-3.5">
          <button
            class="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
            @click="copyText(db.dsn, '连接 DSN')"
          >
            <Copy class="h-3.5 w-3.5" /> 复制 DSN
          </button>
          <template v-if="db.backup_supported">
            <button
              :disabled="!db.running || busyKey === db.id"
              class="inline-flex items-center gap-1 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-40"
              @click="backupNow(db)"
            >
              <Archive class="h-3.5 w-3.5" />
              {{ busyKey === db.id ? '备份中...' : selectedStorageId > 0 ? '备份并同步远程' : '立即备份' }}
            </button>
            <button
              :disabled="!db.running || busyKey === db.id + ':import'"
              class="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
              @click="triggerImport(db)"
            >
              <Upload class="h-3.5 w-3.5" /> {{ busyKey === db.id + ':import' ? '导入中...' : '导入 SQL' }}
            </button>
            <button
              v-if="db.type === 'mysql' || db.type === 'postgres'"
              :disabled="!db.running"
              class="inline-flex items-center gap-1 rounded-lg border border-indigo-200 bg-indigo-50 px-2.5 py-1.5 text-xs font-medium text-indigo-800 hover:bg-indigo-100 disabled:opacity-40"
              @click="router.push(`/databases/${encodeURIComponent(db.stack)}/${encodeURIComponent(db.type)}`)"
            >
              <Users class="h-3.5 w-3.5" /> 多库与用户
            </button>
            <button
              class="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
              @click="router.push({ path: '/cron/new', query: { type: 'db_backup', target: db.id, name: `定时备份 ${db.stack} (${db.type})` } })"
            >
              <Clock class="h-3.5 w-3.5" /> 定时备份
            </button>
          </template>
        </div>
      </div>
    </div>

    <!-- Local Backups Table -->
    <section class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 px-5 py-3.5">
        <div class="flex items-center gap-2">
          <Archive class="h-4 w-4 text-slate-600" />
          <h3 class="text-xs font-semibold text-slate-900">本地备份归档（{{ backups.length }}）</h3>
        </div>
        <span class="text-[11px] text-slate-400">支持本地直接下载、恢复或一键补传至远程存储</span>
      </div>

      <div v-if="backups.length === 0" class="py-10 text-center text-xs text-slate-400">
        暂无本地备份文件，点击上方「立即备份」生成归档。
      </div>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] font-semibold text-slate-500">
            <tr>
              <th class="px-5 py-2.5">来源 / 栈</th>
              <th class="px-4 py-2.5">文件名</th>
              <th class="px-4 py-2.5">体积</th>
              <th class="px-4 py-2.5">生成时间</th>
              <th class="px-5 py-2.5 text-right">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="bf in backups" :key="bf.file" class="hover:bg-slate-50/60">
              <td class="px-5 py-2.5">
                <span class="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-700">
                  {{ bf.stack?.startsWith('dir:') ? '目录: ' + bf.stack.slice(4) : bf.stack === 'sites' ? '站点目录' : bf.stack || '-' }}
                </span>
              </td>
              <td class="px-4 py-2.5 font-mono text-slate-800">
                <span>{{ bf.name }}</span>
                <span v-if="bf.name.includes('-inc-')" class="ml-1.5 rounded bg-violet-50 px-1.5 py-0.5 font-sans text-[10px] font-semibold text-violet-700">增量</span>
                <span v-else-if="bf.name.includes('-full-')" class="ml-1.5 rounded bg-slate-100 px-1.5 py-0.5 font-sans text-[10px] font-medium text-slate-600">全量</span>
              </td>
              <td class="px-4 py-2.5 font-mono text-slate-500">{{ fmtSize(bf.size) }}</td>
              <td class="px-4 py-2.5 text-slate-500">{{ fmtTime(bf.created_at) }}</td>
              <td class="px-5 py-2.5 text-right">
                <div class="inline-flex items-center gap-1.5">
                  <button
                    v-if="storages.length > 0"
                    :disabled="busyKey === 'upload:' + bf.file"
                    class="inline-flex items-center gap-1 rounded-lg border border-sky-200 bg-sky-50 px-2 py-1 text-[11px] font-medium text-sky-800 hover:bg-sky-100 disabled:opacity-40"
                    @click="uploadLocalToRemote(bf)"
                  >
                    <CloudUpload class="h-3 w-3" /> {{ busyKey === 'upload:' + bf.file ? '上传中...' : '传至远程' }}
                  </button>
                  <a
                    :href="apiUrl(`/api/databases/backups/download?file=${encodeURIComponent(bf.file)}`)"
                    class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                  >
                    <Download class="h-3 w-3" /> 下载
                  </a>
                  <button
                    v-if="isDbBackupFile(bf)"
                    :disabled="busyKey === 'restore:' + bf.file"
                    class="inline-flex items-center gap-1 rounded-lg border border-amber-200 bg-amber-50 px-2 py-1 text-[11px] font-medium text-amber-800 hover:bg-amber-100 disabled:opacity-40"
                    @click="restoreBackup(bf)"
                  >
                    <RotateCcw class="h-3 w-3" /> 恢复
                  </button>
                  <button
                    class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600"
                    title="删除备份"
                    @click="deleteBackup(bf)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
</template>
