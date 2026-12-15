<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { askPrompt } from '../composables/prompt'
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft,
  Database,
  Users,
  Plus,
  Trash2,
  KeyRound,
  RefreshCw,
  Archive,
  Copy,
  Dices,
  X,
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'
import UiSelect from '../components/ui/UiSelect.vue'
import UiSwitch from '../components/ui/UiSwitch.vue'

interface SchemaInfo {
  name: string
  charset?: string
  table_count: number
  size_mb: number
  is_primary: boolean
}

interface DBUserInfo {
  username: string
  host: string
  is_admin: boolean
  protected: boolean
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const stack = computed(() => String(route.params.stack || ''))
const dbType = computed(() => String(route.params.type || ''))

const instance = ref<any>(null)
const schemas = ref<SchemaInfo[]>([])
const users = ref<DBUserInfo[]>([])
const loading = ref(false)
const ready = ref(false)
const busyKey = ref('')

// Inline create DB + User form
const createForm = ref({
  db_name: '',
  charset: 'utf8mb4',
  create_user: true,
  username: '',
  password: '',
})
const createdDSN = ref('')

// Inline change password target
const pwTarget = ref<DBUserInfo | null>(null)
const newPassword = ref('')

function genRandomPassword(len = 16) {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789'
  let out = ''
  for (let i = 0; i < len; i++) {
    out += chars[Math.floor(Math.random() * chars.length)]
  }
  return out
}

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<{ instance: any; databases: SchemaInfo[]; users: DBUserInfo[] }>(
      `/api/databases/${encodeURIComponent(stack.value)}/${encodeURIComponent(dbType.value)}/manage`,
    )
    instance.value = res.instance
    schemas.value = res.databases || []
    users.value = res.users || []
  } catch (e: any) {
    emit('toast', e.message || '加载数据库信息失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(() => {
  createForm.value.password = genRandomPassword()
  load()
})

async function createDB() {
  if (!createForm.value.db_name.trim()) {
    emit('toast', '请填写新数据库名称', 'err')
    return
  }
  busyKey.value = 'create'
  createdDSN.value = ''
  try {
    const payload = {
      db_name: createForm.value.db_name.trim(),
      charset: createForm.value.charset,
      username: createForm.value.create_user ? (createForm.value.username.trim() || createForm.value.db_name.trim()) : '',
      password: createForm.value.create_user ? createForm.value.password : '',
    }
    const res = await apiFetch<{ ok: boolean; dsn: string }>(
      `/api/databases/${encodeURIComponent(stack.value)}/${encodeURIComponent(dbType.value)}/schemas`,
      { method: 'POST', body: JSON.stringify(payload) },
    )
    createdDSN.value = res.dsn || ''
    emit('toast', `数据库「${payload.db_name}」创建成功`)
    createForm.value.db_name = ''
    createForm.value.username = ''
    createForm.value.password = genRandomPassword()
    await load()
  } catch (e: any) {
    emit('toast', e.message || '创建失败', 'err')
  } finally {
    busyKey.value = ''
  }
}

async function backupSchema(dbName: string) {
  busyKey.value = 'backup:' + dbName
  try {
    const res = await apiFetch<{ backup: { name: string; size: number } }>(
      `/api/databases/${encodeURIComponent(stack.value)}/${encodeURIComponent(dbType.value)}/schemas/${encodeURIComponent(dbName)}/backup`,
      { method: 'POST', body: JSON.stringify({ keep_count: 7 }) },
    )
    emit('toast', `数据库「${dbName}」已备份：${res.backup.name}`)
  } catch (e: any) {
    emit('toast', e.message || '备份失败', 'err')
  } finally {
    busyKey.value = ''
  }
}

async function dropSchema(s: SchemaInfo) {
  const typed = await askPrompt({
    title: '永久删除数据库',
    message: `此操作将不可撤销地删除数据库「${s.name}」及其全部表数据，请谨慎确认。`,
    matchExact: s.name,
    confirmText: '确认永久删除',
    danger: true,
    mono: true,
  })
  if (typed !== s.name) return
  try {
    await apiFetch(
      `/api/databases/${encodeURIComponent(stack.value)}/${encodeURIComponent(dbType.value)}/schemas/${encodeURIComponent(s.name)}`,
      { method: 'DELETE' },
    )
    emit('toast', `已删除数据库「${s.name}」`)
    await load()
  } catch (e: any) {
    emit('toast', e.message || '删除失败', 'err')
  }
}

function openChangePw(u: DBUserInfo) {
  pwTarget.value = u
  newPassword.value = genRandomPassword()
}

async function submitChangePw() {
  if (!pwTarget.value || newPassword.value.length < 6) {
    emit('toast', '新密码长度至少 6 位', 'err')
    return
  }
  busyKey.value = 'pw'
  try {
    await apiFetch(
      `/api/databases/${encodeURIComponent(stack.value)}/${encodeURIComponent(dbType.value)}/users/password`,
      {
        method: 'POST',
        body: JSON.stringify({
          username: pwTarget.value.username,
          host: pwTarget.value.host,
          password: newPassword.value,
        }),
      },
    )
    await copyText(newPassword.value, `账号 ${pwTarget.value.username} 新密码`)
    pwTarget.value = null
  } catch (e: any) {
    emit('toast', e.message || '改密失败', 'err')
  } finally {
    busyKey.value = ''
  }
}

async function dropUser(u: DBUserInfo) {
  if (!await askConfirm(`确定删除数据库用户「${u.username}@${u.host}」吗？`)) return
  try {
    await apiFetch(
      `/api/databases/${encodeURIComponent(stack.value)}/${encodeURIComponent(dbType.value)}/users?username=${encodeURIComponent(u.username)}&host=${encodeURIComponent(u.host)}`,
      { method: 'DELETE' },
    )
    emit('toast', `已删除用户 ${u.username}@${u.host}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message || '删除失败', 'err')
  }
}

async function copyText(val: string, label: string) {
  try {
    await navigator.clipboard.writeText(val)
    emit('toast', `已复制 ${label}`)
  } catch {
    emit('toast', '复制失败，请手动复制', 'err')
  }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="cards" :rows="2" />
  <div v-else class="space-y-6">
    <!-- Top bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-3">
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/databases')"
        >
          <ArrowLeft class="h-3.5 w-3.5" /> 返回数据库列表
        </button>
        <div>
          <div class="flex items-center gap-2 text-sm font-semibold text-slate-900">
            <span class="font-mono">{{ stack }}</span>
            <span class="rounded bg-slate-100 px-2 py-0.5 text-[10px] uppercase text-slate-700">{{ dbType }}</span>
            <span v-if="instance" class="font-mono text-xs font-normal text-slate-400">({{ instance.host }}:{{ instance.port }})</span>
          </div>
          <div class="text-[11px] text-slate-500">同一数据库容器支持多库隔离、独立授权账号、在线改密与单库备份</div>
        </div>
      </div>

      <button
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="load"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
      </button>
    </div>

    <!-- Create Database + Optional Dedicated User -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-5">
      <div class="mb-3 flex items-center gap-2 text-xs font-semibold text-slate-900">
        <Plus class="h-4 w-4 text-sky-600" /> 新建数据库与授权账号
      </div>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div>
          <label class="mb-1 block text-[11px] font-medium text-slate-600">数据库名 *</label>
          <input
            v-model="createForm.db_name"
            placeholder="例如：blog_db"
            class="w-full rounded-xl border border-slate-200 px-3 py-1.5 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>
        <div v-if="dbType === 'mysql'">
          <label class="mb-1 block text-[11px] font-medium text-slate-600">字符集</label>
          <UiSelect
            v-model="createForm.charset"
            size="sm"
            mono
            :options="[
              { value: 'utf8mb4', label: 'utf8mb4（推荐）' },
              { value: 'utf8', label: 'utf8' },
              { value: 'latin1', label: 'latin1' },
            ]"
          />
        </div>
        <div v-if="createForm.create_user">
          <label class="mb-1 block text-[11px] font-medium text-slate-600">独立用户名（留空同名）</label>
          <input
            v-model="createForm.username"
            placeholder="默认与库名相同"
            class="w-full rounded-xl border border-slate-200 px-3 py-1.5 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>
        <div v-if="createForm.create_user">
          <label class="mb-1 block text-[11px] font-medium text-slate-600">登录密码</label>
          <div class="flex gap-1.5">
            <input
              v-model="createForm.password"
              class="min-w-0 flex-1 rounded-xl border border-slate-200 px-3 py-1.5 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
            <button
              type="button"
              class="rounded-xl border border-slate-200 bg-slate-50 px-2.5 text-slate-600 hover:bg-slate-100"
              title="随机生成强密码"
              @click="createForm.password = genRandomPassword()"
            >
              <Dices class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>

      <div class="mt-3.5 flex flex-wrap items-center justify-between gap-3">
        <div class="flex cursor-pointer items-center gap-2.5 text-xs text-slate-700" @click="createForm.create_user = !createForm.create_user">
          <UiSwitch v-model="createForm.create_user" size="sm" label="同时创建专属账号" />
          <span>同时创建专属账号并授予该库全部权限（推荐，实现多站权限隔离）</span>
        </div>
        <button
          :disabled="busyKey === 'create'"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="createDB"
        >
          <Plus class="h-3.5 w-3.5" /> {{ busyKey === 'create' ? '创建中...' : '立即创建' }}
        </button>
      </div>

      <div v-if="createdDSN" class="mt-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-emerald-200 bg-emerald-50 px-3.5 py-2.5 text-xs">
        <div class="min-w-0">
          <span class="font-semibold text-emerald-800">新建连接 DSN：</span>
          <code class="break-all font-mono text-emerald-900">{{ createdDSN }}</code>
        </div>
        <button
          class="inline-flex shrink-0 items-center gap-1 rounded-lg bg-emerald-700 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-emerald-800"
          @click="copyText(createdDSN, '连接 DSN')"
        >
          <Copy class="h-3 w-3" /> 复制 DSN
        </button>
      </div>
    </div>

    <!-- Schemas Table -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center gap-2 border-b border-slate-100 px-5 py-3.5">
        <Database class="h-4 w-4 text-sky-600" />
        <h3 class="text-xs font-semibold text-slate-900">实例内数据库列表（{{ schemas.length }}）</h3>
      </div>

      <div v-if="schemas.length === 0" class="py-10 text-center text-xs text-slate-400">暂无业务数据库</div>
      <table v-else class="w-full text-left text-xs">
        <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] font-semibold text-slate-500">
          <tr>
            <th class="px-5 py-2.5">数据库名</th>
            <th class="px-4 py-2.5">字符集</th>
            <th v-if="dbType === 'mysql'" class="px-4 py-2.5">数据表数</th>
            <th class="px-4 py-2.5">占用空间</th>
            <th class="px-5 py-2.5 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100">
          <tr v-for="s in schemas" :key="s.name" class="hover:bg-slate-50/60">
            <td class="px-5 py-2.5 font-mono font-medium text-slate-900">
              {{ s.name }}
              <span v-if="s.is_primary" class="ml-1.5 rounded bg-sky-50 px-1.5 py-0.5 font-sans text-[10px] font-medium text-sky-700">默认主库</span>
            </td>
            <td class="px-4 py-2.5 font-mono text-slate-500">{{ s.charset || '-' }}</td>
            <td v-if="dbType === 'mysql'" class="px-4 py-2.5 font-mono text-slate-600">{{ s.table_count }}</td>
            <td class="px-4 py-2.5 font-mono text-slate-600">{{ s.size_mb.toFixed(2) }} MB</td>
            <td class="px-5 py-2.5 text-right">
              <div class="inline-flex items-center gap-1.5">
                <button
                  :disabled="busyKey === 'backup:' + s.name"
                  class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-40"
                  @click="backupSchema(s.name)"
                >
                  <Archive class="h-3 w-3" /> {{ busyKey === 'backup:' + s.name ? '导出中...' : '备份此库' }}
                </button>
                <button
                  class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600"
                  title="删除数据库"
                  @click="dropSchema(s)"
                >
                  <Trash2 class="h-3.5 w-3.5" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Users Table -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center gap-2 border-b border-slate-100 px-5 py-3.5">
        <Users class="h-4 w-4 text-indigo-600" />
        <h3 class="text-xs font-semibold text-slate-900">数据库账号列表（{{ users.length }}）</h3>
      </div>

      <!-- Inline Change Password Bar -->
      <div v-if="pwTarget" class="flex flex-wrap items-center justify-between gap-3 border-b border-amber-200 bg-amber-50/80 px-5 py-3 text-xs">
        <div class="flex items-center gap-2 font-medium text-amber-950">
          <KeyRound class="h-4 w-4 text-amber-700" />
          修改账号 <span class="font-mono font-semibold">{{ pwTarget.username }}@{{ pwTarget.host }}</span> 的密码：
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <input
            v-model="newPassword"
            class="w-56 rounded-xl border border-amber-300 bg-white px-3 py-1.5 font-mono text-xs"
          />
          <button
            type="button"
            class="rounded-xl border border-amber-300 bg-white px-2.5 py-1.5 text-amber-800 hover:bg-amber-100"
            title="随机密码"
            @click="newPassword = genRandomPassword()"
          >
            <Dices class="h-3.5 w-3.5" />
          </button>
          <button
            :disabled="busyKey === 'pw'"
            class="rounded-xl bg-amber-700 px-3.5 py-1.5 font-medium text-white hover:bg-amber-800 disabled:opacity-50"
            @click="submitChangePw"
          >
            {{ busyKey === 'pw' ? '保存中...' : '确认修改并复制' }}
          </button>
          <button class="text-amber-700 hover:text-amber-950" @click="pwTarget = null">
            <X class="h-4 w-4" />
          </button>
        </div>
      </div>

      <table class="w-full text-left text-xs">
        <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] font-semibold text-slate-500">
          <tr>
            <th class="px-5 py-2.5">用户名</th>
            <th class="px-4 py-2.5">允许主机 Host</th>
            <th class="px-4 py-2.5">角色</th>
            <th class="px-5 py-2.5 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100">
          <tr v-for="u in users" :key="u.username + '@' + u.host" class="hover:bg-slate-50/60">
            <td class="px-5 py-2.5 font-mono font-medium text-slate-900">{{ u.username }}</td>
            <td class="px-4 py-2.5 font-mono text-slate-500">{{ u.host }}</td>
            <td class="px-4 py-2.5">
              <span
                class="rounded-md px-2 py-0.5 text-[10px] font-semibold"
                :class="u.is_admin ? 'bg-slate-900 text-white' : u.protected ? 'bg-sky-50 text-sky-700' : 'bg-slate-100 text-slate-600'"
              >
                {{ u.is_admin ? '超级管理员' : u.protected ? '栈主账号' : '独立业务账号' }}
              </span>
            </td>
            <td class="px-5 py-2.5 text-right">
              <div class="inline-flex items-center gap-1.5">
                <button
                  class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                  @click="openChangePw(u)"
                >
                  <KeyRound class="h-3 w-3" /> 改密码
                </button>
                <button
                  v-if="!u.protected"
                  class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600"
                  title="删除账号"
                  @click="dropUser(u)"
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
