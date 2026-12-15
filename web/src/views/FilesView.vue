<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { askPrompt } from '../composables/prompt'
import { ref, computed, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Folder,
  FileText,
  FolderPlus,
  FilePlus,
  Upload,
  Archive,
  ShieldCheck,
  Pencil,
  Trash2,
  RefreshCw,
  ChevronRight,
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, apiUrl } from '../api'

interface FileEntry {
  name: string
  path: string
  is_dir: boolean
  size: number
  mode: string
  mod_time: number
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const currentPath = ref('www')
const entries = ref<FileEntry[]>([])
const loading = ref(false)
const ready = ref(false)
const uploading = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)

const rootShortcuts = [
  { path: 'www', label: 'www (网站目录)' },
  { path: 'stacks', label: 'stacks (环境栈)' },
  { path: 'apps', label: 'apps (应用目录)' },
  { path: 'backups', label: 'backups (备份)' },
]

const breadcrumbs = computed(() => {
  const parts = currentPath.value.split('/').filter(Boolean)
  const list: { label: string; path: string }[] = []
  let acc = ''
  for (const part of parts) {
    acc = acc ? `${acc}/${part}` : part
    list.push({ label: part, path: acc })
  }
  return list
})

async function load(target?: string) {
  const p = target || String(route.query.path || 'www')
  loading.value = true
  try {
    const res = await apiFetch<{ path: string; entries: FileEntry[] }>(`/api/files/list?path=${encodeURIComponent(p)}`)
    currentPath.value = res.path
    entries.value = res.entries || []
  } catch (e: any) {
    emit('toast', e.message || '读取目录失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(() => load())
watch(() => route.query.path, (p) => {
  if (route.path === '/files') load(String(p || 'www'))
})

function openDir(path: string) {
  router.push({ path: '/files', query: { path } })
}

function openEditor(entry: FileEntry) {
  router.push({ path: '/files/edit', query: { path: entry.path } })
}

async function createFolder() {
  const name = await askPrompt({
    title: '新建目录',
    message: `将在 ${currentPath.value} 下创建子目录`,
    placeholder: '例如：uploads 或 config',
    confirmText: '创建目录',
    mono: true,
  })
  if (!name?.trim()) return
  try {
    await apiFetch('/api/files/mkdir', {
      method: 'POST',
      body: JSON.stringify({ path: `${currentPath.value}/${name.trim()}` }),
    })
    emit('toast', `已创建目录 ${name.trim()}`)
    load(currentPath.value)
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function createFile() {
  const name = await askPrompt({
    title: '新建文件',
    message: `将在 ${currentPath.value} 下创建空白文件并直接打开编辑`,
    placeholder: '例如：.env 或 index.php',
    confirmText: '创建并编辑',
    mono: true,
  })
  if (!name?.trim()) return
  const target = `${currentPath.value}/${name.trim()}`
  try {
    await apiFetch('/api/files/content', {
      method: 'PUT',
      body: JSON.stringify({ path: target, content: '' }),
    })
    router.push({ path: '/files/edit', query: { path: target } })
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function onFileSelected(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  if (!f) return
  uploading.value = true
  try {
    const fd = new FormData()
    fd.append('dir', currentPath.value)
    fd.append('file', f)
    const resp = await fetch(apiUrl('/api/files/upload'), {
      method: 'POST',
      credentials: 'same-origin',
      body: fd,
    })
    const data = await resp.json().catch(() => ({}))
    if (!resp.ok) throw new Error(data.error || `HTTP ${resp.status}`)
    emit('toast', `已上传 ${f.name}`)
    load(currentPath.value)
  } catch (e: any) {
    emit('toast', e.message || '上传失败', 'err')
  } finally {
    uploading.value = false
    input.value = ''
  }
}

async function unzipFile(entry: FileEntry) {
  try {
    const res = await apiFetch<{ count: number }>('/api/files/unzip', {
      method: 'POST',
      body: JSON.stringify({ path: entry.path }),
    })
    emit('toast', `解压完成，共提取 ${res.count} 个文件`)
    load(currentPath.value)
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function makeWebWritable(entry: FileEntry) {
  try {
    await apiFetch('/api/files/chmod', {
      method: 'POST',
      body: JSON.stringify({ path: entry.path, web_writable: true }),
    })
    emit('toast', `已将 ${entry.name} 设为 www-data(82:82) 可写`)
    load(currentPath.value)
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function renameEntry(entry: FileEntry) {
  const next = await askPrompt({
    title: '重命名',
    message: `原名称：${entry.name}`,
    defaultValue: entry.name,
    confirmText: '确认重命名',
    mono: true,
  })
  if (!next?.trim() || next.trim() === entry.name) return
  const parent = entry.path.split('/').slice(0, -1).join('/')
  try {
    await apiFetch('/api/files/rename', {
      method: 'POST',
      body: JSON.stringify({ old_path: entry.path, new_path: `${parent}/${next.trim()}` }),
    })
    emit('toast', '重命名成功')
    load(currentPath.value)
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function deleteEntry(entry: FileEntry) {
  if (!await askConfirm(`确定永久删除「${entry.name}」吗？此操作不可撤销。`)) return
  try {
    await apiFetch(`/api/files?path=${encodeURIComponent(entry.path)}`, { method: 'DELETE' })
    emit('toast', `已删除 ${entry.name}`)
    load(currentPath.value)
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

function fmtSize(sz: number, isDir: boolean) {
  if (isDir) return '-'
  if (sz < 1024) return `${sz} B`
  if (sz < 1024 * 1024) return `${(sz / 1024).toFixed(1)} KB`
  return `${(sz / 1024 / 1024).toFixed(2)} MB`
}

function fmtTime(ts: number) {
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="table" :rows="7" />
  <div v-else class="space-y-4">
    <!-- Root Quick Switch + Actions -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="inline-flex flex-wrap rounded-xl border border-slate-200 bg-white p-1 text-xs">
        <button
          v-for="r in rootShortcuts"
          :key="r.path"
          class="rounded-lg px-3 py-1 font-medium transition"
          :class="currentPath === r.path || currentPath.startsWith(r.path + '/') ? 'bg-slate-900 text-white' : 'text-slate-600 hover:text-slate-900'"
          @click="openDir(r.path)"
        >
          {{ r.label }}
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <input ref="fileInput" type="file" class="hidden" @change="onFileSelected" />
        <button
          :disabled="uploading"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="fileInput?.click()"
        >
          <Upload class="h-3.5 w-3.5" /> {{ uploading ? '上传中...' : '上传文件' }}
        </button>
        <button class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50" @click="createFolder">
          <FolderPlus class="h-3.5 w-3.5" /> 新建目录
        </button>
        <button class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50" @click="createFile">
          <FilePlus class="h-3.5 w-3.5" /> 新建文件
        </button>
        <button class="rounded-xl border border-slate-200 bg-white p-2 text-slate-600 hover:bg-slate-50" title="刷新" @click="load(currentPath)">
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
        </button>
      </div>
    </div>

    <!-- Breadcrumb Bar -->
    <div class="flex flex-wrap items-center gap-1 rounded-xl border border-slate-200/80 bg-white px-4 py-2.5 font-mono text-xs">
      <template v-for="(bc, idx) in breadcrumbs" :key="bc.path">
        <ChevronRight v-if="idx > 0" class="h-3.5 w-3.5 text-slate-300" />
        <button
          class="rounded px-1.5 py-0.5 transition"
          :class="idx === breadcrumbs.length - 1 ? 'font-semibold text-slate-900' : 'text-slate-500 hover:bg-slate-100 hover:text-slate-900'"
          @click="openDir(bc.path)"
        >
          {{ bc.label }}
        </button>
      </template>
    </div>

    <!-- Entries Table -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div v-if="entries.length === 0" class="py-12 text-center text-xs text-slate-400">当前目录为空</div>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] text-slate-500">
            <tr>
              <th class="px-5 py-3 font-medium">名称</th>
              <th class="px-4 py-3 font-medium">大小</th>
              <th class="px-4 py-3 font-medium">权限</th>
              <th class="px-4 py-3 font-medium">修改时间</th>
              <th class="px-5 py-3 text-right font-medium">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="e in entries" :key="e.path" class="hover:bg-slate-50/60">
              <td class="px-5 py-2.5">
                <button
                  class="flex items-center gap-2 font-mono text-left text-slate-800 hover:text-slate-950 hover:underline"
                  @click="e.is_dir ? openDir(e.path) : openEditor(e)"
                >
                  <Folder v-if="e.is_dir" class="h-4 w-4 shrink-0 text-amber-500" />
                  <FileText v-else class="h-4 w-4 shrink-0 text-slate-400" />
                  <span>{{ e.name }}</span>
                </button>
              </td>
              <td class="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-500">{{ fmtSize(e.size, e.is_dir) }}</td>
              <td class="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-500">{{ e.mode }}</td>
              <td class="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-400">{{ fmtTime(e.mod_time) }}</td>
              <td class="whitespace-nowrap px-5 py-2.5 text-right">
                <div class="inline-flex items-center gap-1">
                  <button
                    v-if="!e.is_dir && e.name.toLowerCase().endsWith('.zip')"
                    class="rounded-lg px-2 py-1 text-[11px] font-medium text-indigo-600 hover:bg-indigo-50"
                    title="解压到当前目录"
                    @click="unzipFile(e)"
                  >
                    <Archive class="inline h-3.5 w-3.5" /> 解压
                  </button>
                  <button
                    v-if="!e.is_dir"
                    class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
                    title="在线编辑"
                    @click="openEditor(e)"
                  >
                    <Pencil class="h-3.5 w-3.5" />
                  </button>
                  <button
                    class="rounded-lg p-1.5 text-slate-500 hover:bg-emerald-50 hover:text-emerald-700"
                    title="设为 www-data (82:82) 可写"
                    @click="makeWebWritable(e)"
                  >
                    <ShieldCheck class="h-3.5 w-3.5" />
                  </button>
                  <button
                    class="rounded-lg px-2 py-1 text-[11px] text-slate-500 hover:bg-slate-100 hover:text-slate-900"
                    @click="renameEntry(e)"
                  >
                    重命名
                  </button>
                  <button
                    class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600"
                    title="删除"
                    @click="deleteEntry(e)"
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
  </div>
</template>
