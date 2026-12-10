<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import {
  Cloud,
  Plus,
  RefreshCw,
  FolderOpen,
  PlugZap,
  Star,
  Pencil,
  Trash2,
  Bell,
  CheckCircle2,
  AlertCircle,
  HardDrive,
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'

interface StorageConfig {
  base_path?: string
  endpoint?: string
  region?: string
  bucket?: string
  access_key?: string
  path_style?: boolean
  url?: string
  username?: string
  host?: string
  port?: number
  insecure_skip_verify?: boolean
}

interface StorageTarget {
  id: number
  name: string
  provider: string
  is_default: boolean
  config: StorageConfig
  last_status: string
  last_error: string
  last_check_at: number
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const targets = ref<StorageTarget[]>([])
const loading = ref(false)
const ready = ref(false)
const testingId = ref(0)

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<{ targets: StorageTarget[] }>('/api/storage')
    targets.value = res.targets || []
  } catch (e: any) {
    emit('toast', e.message || '加载远程存储失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

const okCount = computed(() => targets.value.filter((t) => t.last_status === 'ok').length)
const failCount = computed(() => targets.value.filter((t) => t.last_status === 'fail').length)
const defaultTarget = computed(() => targets.value.find((t) => t.is_default))

function providerMeta(p: string) {
  const m: Record<string, { label: string; cls: string }> = {
    s3: { label: 'S3 对象存储', cls: 'bg-sky-50 text-sky-700 border-sky-200' },
    webdav: { label: 'WebDAV', cls: 'bg-indigo-50 text-indigo-700 border-indigo-200' },
    sftp: { label: 'SFTP / SSH', cls: 'bg-amber-50 text-amber-700 border-amber-200' },
    local: { label: '本地挂载目录', cls: 'bg-slate-100 text-slate-700 border-slate-200' },
  }
  return m[p] || { label: p.toUpperCase(), cls: 'bg-slate-100 text-slate-700 border-slate-200' }
}

function endpointSummary(t: StorageTarget): string {
  const c = t.config || {}
  if (t.provider === 's3') {
    return `${c.endpoint || ''} · Bucket: ${c.bucket || '-'}${c.base_path ? ` / ${c.base_path}` : ''}`
  }
  if (t.provider === 'webdav') {
    return `${c.url || ''}${c.base_path ? ` · 目录: ${c.base_path}` : ''}`
  }
  if (t.provider === 'sftp') {
    return `${c.username || ''}@${c.host || ''}:${c.port || 22}${c.base_path ? `:${c.base_path}` : ''}`
  }
  return c.base_path || '-'
}

async function testConn(t: StorageTarget) {
  testingId.value = t.id
  try {
    await apiFetch(`/api/storage/${t.id}/test`, { method: 'POST' })
    emit('toast', `「${t.name}」连接测试通过`)
  } catch (e: any) {
    emit('toast', `「${t.name}」连接失败：${e.message}`, 'err')
  } finally {
    testingId.value = 0
    await load()
  }
}

async function setDefault(t: StorageTarget) {
  const nextId = t.is_default ? 0 : t.id
  try {
    await apiFetch(`/api/storage/${nextId}/default`, { method: 'POST' })
    emit('toast', nextId ? `已将「${t.name}」设为默认远程存储` : '已取消默认远程存储')
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function removeTarget(t: StorageTarget) {
  if (!await askConfirm(`确定删除远程存储「${t.name}」吗？（不会删除远端已有文件；关联的定时任务将回退为仅本地备份）`)) return
  try {
    await apiFetch(`/api/storage/${t.id}`, { method: 'DELETE' })
    emit('toast', `已删除远程存储「${t.name}」`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

function fmtTime(ts: number) {
  if (!ts) return '未检测'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="cards" :rows="3" />
  <div v-else class="space-y-5">
    <!-- KPI Row -->
    <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-[11px] font-medium text-slate-500">已配置存储源</div>
        <div class="mt-1 text-2xl font-bold text-slate-900">{{ targets.length }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-[11px] font-medium text-slate-500">默认备份目标</div>
        <div class="mt-1 truncate text-sm font-semibold text-slate-900">
          {{ defaultTarget ? defaultTarget.name : '未指定（仅本地）' }}
        </div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-[11px] font-medium text-slate-500">最近连通正常</div>
        <div class="mt-1 text-2xl font-bold text-emerald-600">{{ okCount }}</div>
      </div>
      <div class="rounded-2xl border border-slate-200/80 bg-white p-4">
        <div class="text-[11px] font-medium text-slate-500">异常待排查</div>
        <div class="mt-1 text-2xl font-bold" :class="failCount > 0 ? 'text-red-600' : 'text-slate-400'">
          {{ failCount }}
        </div>
      </div>
    </div>

    <!-- Action Bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <p class="text-xs text-slate-500">
        所有密钥与密码均采用 AES-256-GCM 静态加密存储；连接或备份同步异常时将自动触发告警 Webhook。
      </p>
      <div class="flex flex-wrap items-center gap-2">
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/settings/notifications')"
        >
          <Bell class="h-3.5 w-3.5 text-amber-500" /> 告警 Webhook
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="load"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
          @click="router.push('/storage/new')"
        >
          <Plus class="h-4 w-4" /> 添加远程存储
        </button>
      </div>
    </div>

    <!-- Empty State -->
    <div v-if="targets.length === 0" class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center">
      <Cloud class="mx-auto h-9 w-9 text-slate-300" />
      <p class="mt-3 text-sm font-semibold text-slate-700">尚未添加远程存储</p>
      <p class="mx-auto mt-1 max-w-md text-xs text-slate-500">
        支持 S3 兼容对象存储（Cloudflare R2 / AWS S3 / MinIO / 阿里云 OSS / 腾讯云 COS）、WebDAV（Nextcloud / AList / 群晖 / 坚果云）、SFTP 与本地挂载盘。配置后可在数据库备份和计划任务中直接指定异地灾备目标。
      </p>
      <button
        class="mt-5 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
        @click="router.push('/storage/new')"
      >
        <Plus class="h-4 w-4" /> 添加第一个远程存储
      </button>
    </div>

    <!-- Storage List -->
    <div v-else class="grid grid-cols-1 gap-4">
      <div
        v-for="t in targets"
        :key="t.id"
        class="rounded-2xl border border-slate-200/80 bg-white p-5 transition hover:border-slate-300"
      >
        <div class="flex flex-col justify-between gap-4 lg:flex-row lg:items-center">
          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex flex-wrap items-center gap-2">
              <component :is="t.provider === 'local' ? HardDrive : Cloud" class="h-4 w-4 text-slate-700" />
              <span class="text-sm font-semibold text-slate-900">{{ t.name }}</span>
              <span class="rounded-full border px-2 py-0.5 text-[10px] font-medium" :class="providerMeta(t.provider).cls">
                {{ providerMeta(t.provider).label }}
              </span>
              <span
                v-if="t.is_default"
                class="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 text-[10px] font-semibold text-amber-800"
              >
                <Star class="h-2.5 w-2.5 fill-amber-500 text-amber-500" /> 默认备份目标
              </span>
              <span
                v-if="t.last_status === 'ok'"
                class="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700"
              >
                <CheckCircle2 class="h-3 w-3" /> 连通正常
              </span>
              <span
                v-else-if="t.last_status === 'fail'"
                class="inline-flex items-center gap-1 rounded-full bg-red-50 px-2 py-0.5 text-[10px] font-medium text-red-700"
              >
                <AlertCircle class="h-3 w-3" /> 连接异常
              </span>
            </div>

            <div class="truncate font-mono text-xs text-slate-600">
              {{ endpointSummary(t) }}
            </div>

            <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-400">
              <span>上次检测：{{ fmtTime(t.last_check_at) }}</span>
              <span v-if="t.config?.region && t.provider === 's3'">Region: {{ t.config.region }}</span>
              <span v-if="t.provider === 's3'">{{ t.config?.path_style ? 'Path-Style' : 'Virtual-Hosted' }}</span>
            </div>

            <div
              v-if="t.last_status === 'fail' && t.last_error"
              class="mt-2 rounded-xl border border-red-200 bg-red-50 px-3 py-2 font-mono text-[11px] text-red-700"
            >
              {{ t.last_error }}
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              :disabled="testingId === t.id"
              class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
              @click="testConn(t)"
            >
              <PlugZap class="h-3.5 w-3.5 text-emerald-600" :class="{ 'animate-pulse': testingId === t.id }" />
              {{ testingId === t.id ? '检测中...' : '测试连接' }}
            </button>
            <button
              class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3 py-2 text-xs font-medium text-white hover:bg-slate-800"
              @click="router.push(`/storage/${t.id}/files`)"
            >
              <FolderOpen class="h-3.5 w-3.5" /> 浏览文件
            </button>
            <button
              class="rounded-xl border border-slate-200 p-2 text-slate-500 hover:bg-amber-50 hover:text-amber-600"
              :title="t.is_default ? '取消默认' : '设为默认备份存储'"
              @click="setDefault(t)"
            >
              <Star class="h-4 w-4" :class="{ 'fill-amber-400 text-amber-500': t.is_default }" />
            </button>
            <button
              class="rounded-xl border border-slate-200 p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
              title="编辑"
              @click="router.push(`/storage/${t.id}/edit`)"
            >
              <Pencil class="h-4 w-4" />
            </button>
            <button
              class="rounded-xl border border-slate-200 p-2 text-slate-400 hover:bg-red-50 hover:text-red-600"
              title="删除"
              @click="removeTarget(t)"
            >
              <Trash2 class="h-4 w-4" />
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
