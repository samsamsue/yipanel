<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft,
  Folder,
  FileArchive,
  File,
  RefreshCw,
  Upload,
  Download,
  Trash2,
  RotateCcw,
  ChevronRight,
  Database,
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, apiUrl } from '../api'

interface ObjectInfo {
  key: string
  name: string
  size: number
  mod_time: number
  is_dir: boolean
}

interface DBInst {
  id: string
  stack: string
  type: string
  database?: string
  running: boolean
  backup_supported: boolean
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const storageId = computed(() => Number(route.params.id || 0))
const target = ref<any>(null)
const prefix = ref('')
const objects = ref<ObjectInfo[]>([])
const databases = ref<DBInst[]>([])
const loading = ref(false)
const ready = ref(false)
const uploading = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)

// Inline remote DB restore bar state
const restoreObj = ref<ObjectInfo | null>(null)
const restoreDbId = ref('')
const restoring = ref(false)

const breadcrumbs = computed(() => {
  if (!prefix.value) return []
  const parts = prefix.value.split('/').filter(Boolean)
  return parts.map((label, idx) => ({
    label,
    path: parts.slice(0, idx + 1).join('/'),
  }))
})

async function load(nextPrefix = prefix.value) {
  loading.value = true
  try {
    const res = await apiFetch<{ target: any; prefix: string; objects: ObjectInfo[] }>(
      `/api/storage/${storageId.value}/objects?prefix=${encodeURIComponent(nextPrefix)}`,
    )
    target.value = res.target
    prefix.value = res.prefix || ''
    objects.value = res.objects || []
  } catch (e: any) {
    emit('toast', e.message || '读取远程目录失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

async function loadDatabases() {
  try {
    const res = await apiFetch<{ databases: DBInst[] }>('/api/databases')
    databases.value = (res.databases || []).filter((d) => d.backup_supported)
  } catch {
    // non-fatal
  }
}

onMounted(() => {
  load('')
  loadDatabases()
})

function openDir(key: string) {
  restoreObj.value = null
  load(key)
}

function isRestorableBackup(name: string) {
  const l = name.toLowerCase()
  return l.endsWith('.sql') || l.endsWith('.sql.gz') || l.endsWith('.archive.gz')
}

function startRestore(obj: ObjectInfo) {
  restoreObj.value = obj
  // Auto-guess matching database from filename <stack>-<type>-...
  const m = obj.name.match(/^(.+?)-(mysql|postgres|mongodb)-/)
  if (m) {
    const guess = `${m[1]}:${m[2]}`
    if (databases.value.some((d) => d.id === guess)) {
      restoreDbId.value = guess
      return
    }
  }
  restoreDbId.value = databases.value[0]?.id || ''
}

async function confirmRestore() {
  if (!restoreObj.value || !restoreDbId.value) {
    emit('toast', '请选择目标数据库', 'err')
    return
  }
  const [stack, dbType] = restoreDbId.value.split(':')
  if (!await askConfirm(`确定直接从远程存储拉取「${restoreObj.value.name}」并覆盖恢复到 ${stack} (${dbType}) 吗？`)) return
  restoring.value = true
  try {
    await apiFetch(`/api/storage/${storageId.value}/objects/restore-db`, {
      method: 'POST',
      body: JSON.stringify({
        key: restoreObj.value.key,
        stack,
        db_type: dbType,
      }),
    })
    emit('toast', `已从远程存储成功恢复 ${restoreObj.value.name} 到 ${stack}:${dbType}`)
    restoreObj.value = null
  } catch (e: any) {
    emit('toast', e.message || '远程恢复失败', 'err')
  } finally {
    restoring.value = false
  }
}

async function onUploadSelected(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  if (!f) return
  uploading.value = true
  try {
    const fd = new FormData()
    fd.append('file', f)
    fd.append('prefix', prefix.value)
    const resp = await fetch(apiUrl(`/api/storage/${storageId.value}/objects/upload`), {
      method: 'POST',
      credentials: 'same-origin',
      body: fd,
    })
    const data = await resp.json().catch(() => ({}))
    if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`)
    emit('toast', `已上传 ${f.name} 至远程存储`)
    await load(prefix.value)
  } catch (e: any) {
    emit('toast', e.message || '上传失败', 'err')
  } finally {
    uploading.value = false
    input.value = ''
  }
}

async function removeObject(obj: ObjectInfo) {
  if (!await askConfirm(`确定从远程存储永久删除「${obj.key}」吗？`)) return
  try {
    await apiFetch(`/api/storage/${storageId.value}/objects?key=${encodeURIComponent(obj.key)}`, {
      method: 'DELETE',
    })
    emit('toast', `已删除 ${obj.name}`)
    await load(prefix.value)
  } catch (e: any) {
    emit('toast', e.message || '删除失败', 'err')
  }
}

function fmtSize(sz: number) {
  if (sz <= 0) return '-'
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
  <PageSkeleton v-if="!ready" variant="table" :rows="5" />
  <div v-else class="space-y-4">
    <input ref="fileInput" type="file" class="hidden" @change="onUploadSelected" />

    <!-- Top bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-3">
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/storage')"
        >
          <ArrowLeft class="h-3.5 w-3.5" /> 返回列表
        </button>
        <div>
          <div class="text-sm font-semibold text-slate-900">
            {{ target?.name || '远程存储' }}
            <span class="ml-1.5 rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-medium uppercase text-slate-600">
              {{ target?.provider }}
            </span>
          </div>
          <div class="text-[11px] text-slate-500">支持浏览、上传、下载、删除与流式直接恢复数据库</div>
        </div>
      </div>

      <div class="flex items-center gap-2">
        <button
          :disabled="uploading"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="fileInput?.click()"
        >
          <Upload class="h-3.5 w-3.5" /> {{ uploading ? '上传中...' : '上传文件' }}
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="load(prefix)"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
        </button>
      </div>
    </div>

    <!-- Breadcrumb -->
    <div class="flex flex-wrap items-center gap-1 rounded-xl border border-slate-200/80 bg-white px-4 py-2.5 text-xs">
      <button class="font-medium text-slate-700 hover:text-slate-950" @click="openDir('')">根目录</button>
      <template v-for="bc in breadcrumbs" :key="bc.path">
        <ChevronRight class="h-3.5 w-3.5 text-slate-400" />
        <button class="font-mono font-medium text-slate-700 hover:text-slate-950" @click="openDir(bc.path)">
          {{ bc.label }}
        </button>
      </template>
    </div>

    <!-- Inline Remote DB Restore Panel -->
    <div
      v-if="restoreObj"
      class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-200 bg-amber-50/80 px-5 py-3.5"
    >
      <div class="flex items-center gap-2.5 text-xs text-amber-950">
        <Database class="h-4 w-4 shrink-0 text-amber-700" />
        <div>
          <span class="font-semibold">从远程备份流式恢复数据库：</span>
          <span class="font-mono">{{ restoreObj.key }}</span>
        </div>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <div class="w-64">
          <UiSelect
            v-model="restoreDbId"
            size="sm"
            mono
            :options="
              databases.map((d) => ({
                value: d.id,
                label: `${d.stack} (${d.type}${d.database ? ' / ' + d.database : ''})${d.running ? '' : ' [已停止]'}`,
              }))
            "
          />
        </div>
        <button
          :disabled="restoring || !restoreDbId"
          class="inline-flex items-center gap-1.5 rounded-xl bg-amber-700 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-amber-800 disabled:opacity-50"
          @click="confirmRestore"
        >
          <RotateCcw class="h-3.5 w-3.5" /> {{ restoring ? '恢复中...' : '确认覆盖恢复' }}
        </button>
        <button
          class="rounded-xl border border-amber-300 bg-white px-3 py-1.5 text-xs text-amber-900 hover:bg-amber-100"
          @click="restoreObj = null"
        >
          取消
        </button>
      </div>
    </div>

    <!-- Object Table -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div v-if="objects.length === 0" class="py-14 text-center text-xs text-slate-400">
        当前远程目录下暂无文件
      </div>
      <table v-else class="w-full text-left text-xs">
        <thead class="border-b border-slate-100 bg-slate-50/80 text-[11px] font-semibold text-slate-500">
          <tr>
            <th class="px-5 py-3">名称</th>
            <th class="px-4 py-3">大小</th>
            <th class="px-4 py-3">修改时间</th>
            <th class="px-5 py-3 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100">
          <tr v-for="obj in objects" :key="obj.key" class="hover:bg-slate-50/70">
            <td class="px-5 py-3">
              <button
                v-if="obj.is_dir"
                class="inline-flex items-center gap-2 font-medium text-slate-800 hover:text-blue-600"
                @click="openDir(obj.key)"
              >
                <Folder class="h-4 w-4 text-amber-500" /> {{ obj.name }}/
              </button>
              <div v-else class="inline-flex items-center gap-2 font-mono text-slate-800">
                <FileArchive v-if="obj.name.endsWith('.gz') || obj.name.endsWith('.zip')" class="h-4 w-4 text-indigo-500" />
                <File v-else class="h-4 w-4 text-slate-400" />
                {{ obj.name }}
              </div>
            </td>
            <td class="px-4 py-3 font-mono text-slate-500">{{ obj.is_dir ? '-' : fmtSize(obj.size) }}</td>
            <td class="px-4 py-3 text-slate-500">{{ fmtTime(obj.mod_time) }}</td>
            <td class="px-5 py-3 text-right">
              <div v-if="!obj.is_dir" class="inline-flex items-center gap-1.5">
                <button
                  v-if="isRestorableBackup(obj.name) && databases.length > 0"
                  class="inline-flex items-center gap-1 rounded-lg border border-amber-200 bg-amber-50 px-2.5 py-1 text-[11px] font-medium text-amber-800 hover:bg-amber-100"
                  @click="startRestore(obj)"
                >
                  <RotateCcw class="h-3 w-3" /> 恢复到库
                </button>
                <a
                  :href="apiUrl(`/api/storage/${storageId}/objects/download?key=${encodeURIComponent(obj.key)}`)"
                  class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                >
                  <Download class="h-3 w-3" /> 下载
                </a>
                <button
                  class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600"
                  title="删除"
                  @click="removeObject(obj)"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
