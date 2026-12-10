<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Play, RotateCw, Square, Terminal, FileCode, Trash2, Plus, FileCode2, RefreshCw, Layers, Globe } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, type Site, type StackBindTarget } from '../api'
import StackTerminalModal from '../components/StackTerminalModal.vue'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const stacks = ref<any[]>([])
const sites = ref<Site[]>([])
const dockerInfo = ref<any>(null)
const loading = ref(false)
const ready = ref(false)

// Live terminal modal (streaming compose up/restart/down/logs)
const termModal = ref({ open: false, stackName: '', mode: 'action' as 'action' | 'logs', op: 'up' })

async function load() {
  loading.value = true
  try {
    const [stRes, rtRes, siteRes] = await Promise.all([
      apiFetch<{ stacks: any[] }>('/api/stacks'),
      apiFetch<any>('/api/runtimes').catch(() => ({ docker: null })),
      apiFetch<{ sites: Site[] }>('/api/sites').catch(() => ({ sites: [] })),
    ])
    stacks.value = stRes.stacks || []
    dockerInfo.value = rtRes.docker
    sites.value = siteRes.sites || []
  } catch (e: any) {
    emit('toast', e.message || '加载环境栈失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

function consumeRunQuery() {
  const runName = String(route.query.run || '').trim()
  if (!runName) return
  const op = String(route.query.op || 'up').trim()
  openStackOp(runName, op)
  router.replace({ path: '/stacks' })
}

onMounted(() => {
  load()
  consumeRunQuery()
})
watch(() => route.query.run, (v) => { if (v) consumeRunQuery() })

function boundSitesFor(stackName: string): Site[] {
  return sites.value.filter(s => s.config?.stack_name === stackName)
}

function bindSite(target: StackBindTarget) {
  router.push({
    path: '/sites/new',
    query: { bindStack: target.stack_name, container: target.container },
  })
}

function openStackOp(name: string, op: string) {
  termModal.value = { open: true, stackName: name, mode: 'action', op }
}

function openStackLogs(name: string) {
  termModal.value = { open: true, stackName: name, mode: 'logs', op: '' }
}

function openEditStack(name: string) {
  router.push(`/stacks/${encodeURIComponent(name)}/edit`)
}

async function deleteStack(name: string) {
  if (!await askConfirm(`确定停止并移除环境栈「${name}」吗？（数据库命名卷默认保留，防止误删数据）`)) return
  try {
    await apiFetch(`/api/stacks/${encodeURIComponent(name)}`, { method: 'DELETE' })
    emit('toast', `已移除环境栈 ${name}`)
    load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="cards" :rows="2" />
  <div v-else class="space-y-5">
    <!-- Toolbar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="text-xs text-slate-500">
        共 <span class="font-semibold text-slate-900">{{ stacks.length }}</span> 套环境栈
        <span v-if="dockerInfo?.available" class="ml-2 text-slate-400">
          · 宿主机 {{ dockerInfo.cpus }} vCPU / {{ dockerInfo.mem_total_mb }} MB
        </span>
      </div>
      <div class="flex items-center gap-2">
        <button
          :disabled="loading"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="load"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="router.push('/stacks/import')"
        >
          <FileCode2 class="h-4 w-4 text-sky-600" /> 导入 Compose
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
          @click="router.push('/stacks/new')"
        >
          <Plus class="h-4 w-4" /> 创建环境组合
        </button>
      </div>
    </div>

    <!-- Docker offline warning -->
    <div v-if="dockerInfo && !dockerInfo.available" class="rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-800">
      当前未检测到本机 Docker Socket。你仍可先勾选组件生成并预览标准 <code class="font-mono">docker-compose.yml</code>，部署到 Linux 服务器后即可一键拉起。
    </div>

    <!-- Empty state -->
    <div v-if="stacks.length === 0" class="rounded-2xl border border-dashed border-slate-300 bg-white py-14 text-center">
      <Layers class="mx-auto h-9 w-9 text-slate-300" />
      <p class="mt-3 text-sm font-semibold text-slate-800">还没有创建环境组合</p>
      <p class="mx-auto mt-1 max-w-md text-xs text-slate-500">
        自由勾选 PHP、MySQL、Redis、MongoDB、PostgreSQL、Node.js 或 Python，面板自动按宿主机内存生成防 OOM 的标准 Docker Compose 并一键拉起。
      </p>
      <button
        class="mt-4 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
        @click="router.push('/stacks/new')"
      >
        <Plus class="h-4 w-4" /> 创建第一个环境组合
      </button>
    </div>

    <!-- Stack cards -->
    <div v-else class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <div v-for="st in stacks" :key="st.name" class="flex flex-col justify-between rounded-2xl border border-slate-200/80 bg-white p-5">
        <div>
          <div class="flex items-start justify-between gap-2">
            <div>
              <div class="flex items-center gap-2">
                <Layers class="h-4 w-4 text-slate-700" />
                <h3 class="font-mono text-sm font-semibold text-slate-900">{{ st.name }}</h3>
              </div>
              <div class="mt-0.5 font-mono text-[11px] text-slate-400">{{ st.dir }}</div>
            </div>
            <span
              class="rounded-full px-2.5 py-0.5 text-[11px] font-medium"
              :class="st.running_count > 0 && st.running_count === st.total_count ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-600'"
            >
              {{ st.running_count }} / {{ st.total_count }} 运行中
            </span>
          </div>

          <div class="mt-3.5 space-y-1.5">
            <div v-for="svc in st.services" :key="svc.container" class="flex items-center justify-between rounded-lg bg-slate-50 px-3 py-1.5 text-xs">
              <div class="flex items-center gap-2">
                <span class="h-2 w-2 rounded-full" :class="svc.running ? 'bg-emerald-500' : 'bg-slate-300'" />
                <span class="font-mono text-slate-800">{{ svc.container }}</span>
              </div>
              <span class="text-[11px] text-slate-500">{{ svc.status }}</span>
            </div>
          </div>

          <!-- Bound sites -->
          <div v-if="boundSitesFor(st.name).length > 0" class="mt-3 flex flex-wrap items-center gap-1.5">
            <span class="text-[11px] text-slate-400">已绑定站点:</span>
            <button
              v-for="bs in boundSitesFor(st.name)"
              :key="bs.id"
              type="button"
              class="inline-flex items-center gap-1 rounded-md bg-sky-50 px-2 py-0.5 text-[11px] font-medium text-sky-700 hover:bg-sky-100"
              @click="router.push('/sites')"
            >
              <Globe class="h-3 w-3" />
              {{ bs.name }} ({{ bs.domains[0] }})
            </button>
          </div>
        </div>

        <div class="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 pt-3.5">
          <div class="flex flex-wrap items-center gap-1.5">
            <button class="inline-flex items-center gap-1 rounded-lg bg-slate-900 px-2.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800" @click="openStackOp(st.name, 'up')">
              <Play class="h-3 w-3" /> 拉取/启动
            </button>
            <button
              v-if="st.bind_targets && st.bind_targets.length > 0"
              class="inline-flex items-center gap-1 rounded-lg border border-emerald-200 bg-emerald-50 px-2.5 py-1.5 text-xs font-medium text-emerald-700 hover:bg-emerald-100"
              @click="bindSite(st.bind_targets[0])"
            >
              <Globe class="h-3 w-3" /> 绑定站点
            </button>
            <button class="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs text-slate-700 hover:bg-slate-50" @click="openStackOp(st.name, 'restart')">
              <RotateCw class="h-3 w-3" /> 重启
            </button>
            <button class="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs text-slate-700 hover:bg-slate-50" @click="openStackOp(st.name, 'down')">
              <Square class="h-3 w-3" /> 停止
            </button>
          </div>
          <div class="flex items-center gap-1">
            <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900" title="编辑 docker-compose.yml / .env" @click="openEditStack(st.name)">
              <FileCode class="h-4 w-4" />
            </button>
            <button class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900" title="实时容器日志" @click="openStackLogs(st.name)">
              <Terminal class="h-4 w-4" />
            </button>
            <button class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600" title="删除环境栈" @click="deleteStack(st.name)">
              <Trash2 class="h-4 w-4" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <StackTerminalModal
      :open="termModal.open"
      :stack-name="termModal.stackName"
      :mode="termModal.mode"
      :op="termModal.op"
      @close="termModal.open = false"
      @done="load"
    />
  </div>
</template>
