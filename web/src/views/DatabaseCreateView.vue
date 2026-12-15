<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Database, Plus, Dices, Copy, CheckCircle2, Layers, ArrowRight } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'
import UiSelect from '../components/ui/UiSelect.vue'
import UiSwitch from '../components/ui/UiSwitch.vue'

interface DBInst {
  id: string
  stack: string
  type: string
  container: string
  host: string
  port: string
  host_port?: string
  database?: string
  running: boolean
  schemas?: string[]
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const ready = ref(false)
const saving = ref(false)
const instances = ref<DBInst[]>([])
const selectedId = ref('')
const errMsg = ref('')

const form = ref({
  db_name: '',
  charset: 'utf8mb4',
  create_user: true,
  username: '',
  password: '',
})

const createdResult = ref<{
  stack: string
  type: string
  db_name: string
  username: string
  password: string
  dsn: string
  host: string
  port: string
  host_port?: string
} | null>(null)

function genRandomPassword(len = 16) {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789'
  let out = ''
  for (let i = 0; i < len; i++) {
    out += chars[Math.floor(Math.random() * chars.length)]
  }
  return out
}

const selectedInst = computed(() => instances.value.find((i) => i.id === selectedId.value) || null)

onMounted(async () => {
  form.value.password = genRandomPassword()
  try {
    const res = await apiFetch<{ databases: DBInst[] }>('/api/databases')
    instances.value = (res.databases || []).filter((d) => d.type === 'mysql' || d.type === 'postgres')
    const qInst = String(route.query.instance || '').trim()
    if (qInst && instances.value.some((d) => d.id === qInst)) {
      selectedId.value = qInst
    } else {
      const firstRunning = instances.value.find((d) => d.running) || instances.value[0]
      if (firstRunning) selectedId.value = firstRunning.id
    }
  } catch (e: any) {
    emit('toast', e.message || '加载数据库实例失败', 'err')
  } finally {
    ready.value = true
  }
})

async function submit() {
  const inst = selectedInst.value
  if (!inst) {
    errMsg.value = '请先选择一个目标数据库实例'
    return
  }
  if (!inst.running) {
    errMsg.value = `实例 ${inst.stack} (${inst.type}) 当前未运行，请先到「环境工坊」启动后再建库`
    return
  }
  const dbName = form.value.db_name.trim()
  if (!dbName) {
    errMsg.value = '请填写新数据库名称'
    return
  }
  const username = form.value.create_user ? form.value.username.trim() || dbName : ''
  const password = form.value.create_user ? form.value.password : ''

  saving.value = true
  errMsg.value = ''
  try {
    const res = await apiFetch<{ ok: boolean; dsn: string }>(
      `/api/databases/${encodeURIComponent(inst.stack)}/${encodeURIComponent(inst.type)}/schemas`,
      {
        method: 'POST',
        body: JSON.stringify({
          db_name: dbName,
          charset: form.value.charset,
          username,
          password,
        }),
      },
    )
    createdResult.value = {
      stack: inst.stack,
      type: inst.type,
      db_name: dbName,
      username: username || '(复用实例主账号)',
      password: password || '(复用实例主密码)',
      dsn: res.dsn || '',
      host: inst.host,
      port: inst.port,
      host_port: inst.host_port,
    }
    emit('toast', `数据库「${dbName}」创建成功`)
  } catch (e: any) {
    errMsg.value = e.message || '创建数据库失败'
  } finally {
    saving.value = false
  }
}

function resetForAnother() {
  createdResult.value = null
  form.value.db_name = ''
  form.value.username = ''
  form.value.password = genRandomPassword()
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
  <PageSkeleton v-if="!ready" variant="settings" />
  <div v-else class="mx-auto max-w-4xl space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push('/databases')"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回数据库列表
      </button>
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push({ path: '/stacks/new', query: { preset: 'db-only' } })"
      >
        <Layers class="h-3.5 w-3.5 text-sky-600" /> 需要全新 MySQL / PostgreSQL 容器？去部署实例 →
      </button>
    </div>

    <!-- No DB instances available -->
    <div v-if="instances.length === 0" class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center">
      <Database class="mx-auto h-9 w-9 text-slate-300" />
      <p class="mt-3 text-sm font-semibold text-slate-800">当前宿主机还没有 MySQL 或 PostgreSQL 实例</p>
      <p class="mx-auto mt-1 max-w-md text-xs text-slate-500">
        先部署一个轻量独立数据库容器（MySQL / PostgreSQL / Redis / MongoDB），随后即可在同一实例里无限创建隔离的业务数据库与专属账号。
      </p>
      <button
        class="mt-5 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
        @click="router.push({ path: '/stacks/new', query: { preset: 'db-only' } })"
      >
        <Plus class="h-4 w-4" /> 一键部署独立数据库实例
      </button>
    </div>

    <!-- Created Success Card -->
    <div v-else-if="createdResult" class="overflow-hidden rounded-2xl border border-emerald-200 bg-white">
      <div class="flex items-center gap-2.5 border-b border-emerald-100 bg-emerald-50/70 px-6 py-4">
        <CheckCircle2 class="h-5 w-5 text-emerald-600" />
        <div>
          <h2 class="text-sm font-semibold text-emerald-950">数据库「{{ createdResult.db_name }}」已创建就绪</h2>
          <p class="text-xs text-emerald-800">已自动完成建库与独立权限授权，可直接复制下方连接凭据填入你的应用配置。</p>
        </div>
      </div>

      <div class="space-y-4 p-6 text-xs">
        <dl class="space-y-2 rounded-xl bg-slate-50 p-4">
          <div class="flex items-center justify-between gap-2">
            <dt class="text-slate-500">所属实例</dt>
            <dd class="font-mono font-semibold text-slate-900">{{ createdResult.stack }} ({{ createdResult.type.toUpperCase() }})</dd>
          </div>
          <div class="flex items-center justify-between gap-2">
            <dt class="text-slate-500">Docker 内网地址</dt>
            <dd class="font-mono text-slate-900">{{ createdResult.host }}:{{ createdResult.port }}</dd>
          </div>
          <div v-if="createdResult.host_port" class="flex items-center justify-between gap-2">
            <dt class="text-slate-500">宿主机回环地址</dt>
            <dd class="font-mono text-slate-700">127.0.0.1:{{ createdResult.host_port }}</dd>
          </div>
          <div class="flex items-center justify-between gap-2">
            <dt class="text-slate-500">数据库名</dt>
            <dd class="flex items-center gap-2 font-mono font-semibold text-slate-900">
              {{ createdResult.db_name }}
              <button class="text-slate-400 hover:text-slate-700" @click="copyText(createdResult.db_name, '数据库名')">
                <Copy class="h-3.5 w-3.5" />
              </button>
            </dd>
          </div>
          <div class="flex items-center justify-between gap-2">
            <dt class="text-slate-500">用户名</dt>
            <dd class="flex items-center gap-2 font-mono text-slate-900">
              {{ createdResult.username }}
              <button class="text-slate-400 hover:text-slate-700" @click="copyText(createdResult.username, '用户名')">
                <Copy class="h-3.5 w-3.5" />
              </button>
            </dd>
          </div>
          <div class="flex items-center justify-between gap-2">
            <dt class="text-slate-500">密码</dt>
            <dd class="flex items-center gap-2 font-mono text-slate-900">
              {{ createdResult.password }}
              <button class="text-slate-400 hover:text-slate-700" @click="copyText(createdResult.password, '密码')">
                <Copy class="h-3.5 w-3.5" />
              </button>
            </dd>
          </div>
        </dl>

        <div v-if="createdResult.dsn" class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-200 bg-slate-950 px-4 py-3 text-emerald-300">
          <code class="break-all font-mono text-xs">{{ createdResult.dsn }}</code>
          <button
            class="inline-flex shrink-0 items-center gap-1 rounded-lg bg-emerald-600 px-3 py-1.5 text-[11px] font-medium text-white hover:bg-emerald-500"
            @click="copyText(createdResult.dsn, '连接 DSN')"
          >
            <Copy class="h-3 w-3" /> 复制完整 DSN
          </button>
        </div>

        <div class="flex flex-wrap items-center justify-end gap-2 pt-2">
          <button
            class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
            @click="resetForAnother"
          >
            继续新建下一个库
          </button>
          <button
            class="inline-flex items-center gap-1 rounded-xl border border-indigo-200 bg-indigo-50 px-4 py-2 text-xs font-medium text-indigo-800 hover:bg-indigo-100"
            @click="router.push(`/databases/${encodeURIComponent(createdResult.stack)}/${encodeURIComponent(createdResult.type)}`)"
          >
            进入多库管理 <ArrowRight class="h-3.5 w-3.5" />
          </button>
          <button
            class="rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
            @click="router.push('/databases')"
          >
            完成并返回
          </button>
        </div>
      </div>
    </div>

    <!-- Main Create DB Form -->
    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center gap-2.5 border-b border-slate-100 px-6 py-4">
        <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-slate-900 text-white">
          <Database class="h-4 w-4" />
        </div>
        <div>
          <h2 class="text-sm font-semibold text-slate-900">新建业务数据库</h2>
          <p class="text-xs text-slate-500">在已有数据库容器中快速创建隔离的新库与专属访问账号</p>
        </div>
      </div>

      <div class="space-y-5 p-6">
        <div v-if="errMsg" class="rounded-xl border border-red-200 bg-red-50 px-4 py-2.5 text-xs text-red-700">
          {{ errMsg }}
        </div>

        <!-- Step 1: Select Target DB Instance -->
        <div>
          <label class="mb-2 block text-xs font-semibold text-slate-800">1. 选择目标数据库实例 *</label>
          <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
            <button
              v-for="inst in instances"
              :key="inst.id"
              type="button"
              class="flex flex-col items-start rounded-xl border p-3.5 text-left transition"
              :class="
                selectedId === inst.id
                  ? 'border-slate-900 bg-slate-900 text-white'
                  : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400'
              "
              @click="selectedId = inst.id"
            >
              <div class="flex w-full items-center justify-between gap-2">
                <span class="font-mono text-xs font-semibold">{{ inst.stack }} · {{ inst.type.toUpperCase() }}</span>
                <span
                  class="rounded-full px-2 py-0.5 text-[10px] font-medium"
                  :class="
                    inst.running
                      ? selectedId === inst.id
                        ? 'bg-emerald-500/20 text-emerald-200'
                        : 'bg-emerald-50 text-emerald-700'
                      : 'bg-slate-200 text-slate-500'
                  "
                >
                  {{ inst.running ? '运行中' : '已停止' }}
                </span>
              </div>
              <div class="mt-1 font-mono text-[11px] opacity-75">
                {{ inst.host }}:{{ inst.port }}
                <span v-if="inst.schemas?.length"> · 已有 {{ inst.schemas.length }} 个库</span>
              </div>
            </button>
          </div>
        </div>

        <!-- Step 2: Database & Account Details -->
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">2. 数据库名称 *</label>
            <input
              v-model="form.db_name"
              placeholder="例如：shop_db、blog_prod（字母开头，字母/数字/下划线）"
              class="w-full rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div v-if="selectedInst?.type === 'mysql'">
            <label class="mb-1 block text-xs font-medium text-slate-700">字符集</label>
            <UiSelect
              v-model="form.charset"
              mono
              :options="[
                { value: 'utf8mb4', label: 'utf8mb4', desc: '支持完整 Emoji 与中文，推荐' },
                { value: 'utf8', label: 'utf8' },
                { value: 'latin1', label: 'latin1' },
              ]"
            />
          </div>
        </div>

        <div class="space-y-3 rounded-2xl border border-slate-200 bg-slate-50/60 p-4">
          <div class="flex cursor-pointer items-center gap-2.5 text-xs font-semibold text-slate-800" @click="form.create_user = !form.create_user">
            <UiSwitch v-model="form.create_user" size="sm" label="自动创建独立专属账号" />
            <span>3. 自动创建独立专属账号并仅授予该库权限（推荐，避免多项目共用高权限账号）</span>
          </div>

          <div v-if="form.create_user" class="grid grid-cols-1 gap-4 pt-1 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">用户名（留空自动与数据库同名）</label>
              <input
                v-model="form.username"
                :placeholder="form.db_name.trim() || '例如：shop_user'"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">登录密码 *</label>
              <div class="flex gap-1.5">
                <input
                  v-model="form.password"
                  class="min-w-0 flex-1 rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
                />
                <button
                  type="button"
                  class="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-3 text-xs text-slate-600 hover:bg-slate-100"
                  title="随机生成强密码"
                  @click="form.password = genRandomPassword()"
                >
                  <Dices class="h-3.5 w-3.5" /> 随机
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div class="flex items-center justify-end gap-2 border-t border-slate-200 bg-slate-50 px-6 py-4">
        <button
          type="button"
          class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100"
          @click="router.push('/databases')"
        >
          取消
        </button>
        <button
          type="button"
          :disabled="saving || !selectedInst?.running"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="submit"
        >
          <Plus class="h-4 w-4" /> {{ saving ? '正在创建...' : '创建数据库' }}
        </button>
      </div>
    </div>
  </div>
</template>
