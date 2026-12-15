<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import {
  Globe,
  Layers,
  Box,
  ShieldCheck,
  GitBranch,
  History,
  ArrowRight,
  RefreshCw,
  Cpu,
  HardDrive,
  Database,
  Archive,
  Flame,
  Activity,
  AlertTriangle,
  CheckCircle2,
  Terminal,
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, type AuditLog } from '../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const loading = ref(false)
const ready = ref(false)
const autoRefresh = ref(true)
const overview = ref<any>(null)
const metrics = ref<any>(null)
const monitorStatus = ref<any>(null)
const stacksCount = ref(0)
const runningStacks = ref(0)
const audits = ref<AuditLog[]>([])

const cpuHistory = ref<number[]>([])
const memHistory = ref<number[]>([])
const MAX_POINTS = 24
let timer: any = null

function pushSample(m: any) {
  if (!m?.supported) return
  cpuHistory.value.push(Number(m.cpu_percent || 0))
  memHistory.value.push(Number(m.mem_percent || 0))
  if (cpuHistory.value.length > MAX_POINTS) cpuHistory.value.shift()
  if (memHistory.value.length > MAX_POINTS) memHistory.value.shift()
}

function buildSparkline(values: number[], w = 120, h = 28) {
  const pts = values.length >= 2 ? values : [values[0] ?? 0, values[0] ?? 0]
  const step = w / Math.max(1, pts.length - 1)
  const coords = pts.map((v, i) => {
    const clamped = Math.max(2, Math.min(98, v))
    const x = +(i * step).toFixed(1)
    const y = +(h - (clamped / 100) * (h - 4) - 2).toFixed(1)
    return `${x},${y}`
  })
  const line = coords.join(' ')
  const area = `0,${h} ${line} ${w},${h}`
  return { line, area }
}

const cpuSpark = computed(() => buildSparkline(cpuHistory.value))
const memSpark = computed(() => buildSparkline(memHistory.value))
const activeAlerts = computed(() => monitorStatus.value?.active_alerts || [])

async function load() {
  loading.value = true
  try {
    const [ov, mt, st, au, mon] = await Promise.all([
      apiFetch<any>('/api/overview'),
      apiFetch<any>('/api/system/metrics').catch(() => null),
      apiFetch<{ stacks: any[] }>('/api/stacks').catch(() => ({ stacks: [] })),
      apiFetch<{ audits: AuditLog[] }>('/api/audits?limit=6').catch(() => ({ audits: [] })),
      apiFetch<any>('/api/monitor/status').catch(() => null),
    ])
    overview.value = ov
    metrics.value = mt
    monitorStatus.value = mon
    pushSample(mt)
    const list = st.stacks || []
    stacksCount.value = list.length
    runningStacks.value = list.filter((x: any) => x.running_count > 0).length
    audits.value = au.audits || []
  } catch (e: any) {
    emit('toast', e.message || '加载概览失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

async function pollMetricsOnly() {
  if (!autoRefresh.value) return
  try {
    const mt = await apiFetch<any>('/api/system/metrics')
    metrics.value = mt
    pushSample(mt)
  } catch {
    // ignore transient poll error
  }
}

onMounted(() => {
  load()
  timer = setInterval(pollMetricsOnly, 5000)
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})

function barColor(pct: number) {
  if (pct >= 85) return 'bg-red-500'
  if (pct >= 70) return 'bg-amber-500'
  return 'yp-accent-bg'
}

function strokeColor(pct: number) {
  if (pct >= 85) return '#ef4444'
  if (pct >= 70) return '#f59e0b'
  return '#0f172a'
}

function fmtUptime(sec: number) {
  if (!sec) return '-'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  if (d > 0) return `${d}天 ${h}小时`
  if (h > 0) return `${h}小时 ${m}分`
  return `${m}分钟`
}

function fmtTime(ts: number) {
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="overview" />
  <div v-else class="space-y-6">
    <!-- Active Watchdog Alert Banner -->
    <div
      v-if="activeAlerts.length"
      class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-200 bg-amber-50/90 px-5 py-3.5"
    >
      <div class="flex items-center gap-3">
        <div class="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-amber-100 text-amber-700">
          <AlertTriangle class="h-4 w-4" />
        </div>
        <div>
          <div class="text-xs font-semibold text-amber-950">
            自动巡检发现 {{ activeAlerts.length }} 项异常：{{ activeAlerts[0].title }}
          </div>
          <div class="text-[11px] text-amber-800">{{ activeAlerts[0].message }}</div>
        </div>
      </div>
      <button
        class="inline-flex items-center gap-1 rounded-xl bg-amber-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-amber-800"
        @click="router.push('/settings/notifications')"
      >
        查看与配置 <ArrowRight class="h-3.5 w-3.5" />
      </button>
    </div>

    <!-- Top KPI Row -->
    <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <button
        class="group rounded-2xl border border-slate-200/80 bg-white p-4 text-left shadow-2xs transition duration-200 hover:-translate-y-0.5 hover:border-slate-300 hover:shadow-md"
        @click="router.push('/sites')"
      >
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium text-slate-500">站点总数 / 启用</span>
          <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-sky-50 text-sky-600 transition group-hover:bg-sky-600 group-hover:text-white">
            <Globe class="h-4 w-4" />
          </div>
        </div>
        <div class="mt-2.5 flex items-baseline gap-1.5 tabular-nums">
          <span class="text-2xl font-bold tracking-tight text-slate-900">{{ overview?.sites_total ?? 0 }}</span>
          <span class="text-xs font-medium text-emerald-600">/ {{ overview?.sites_enabled ?? 0 }} 运行中</span>
        </div>
      </button>

      <button
        class="group rounded-2xl border border-slate-200/80 bg-white p-4 text-left shadow-2xs transition duration-200 hover:-translate-y-0.5 hover:border-slate-300 hover:shadow-md"
        @click="router.push('/stacks')"
      >
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium text-slate-500">环境栈 / 活跃</span>
          <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-violet-50 text-violet-600 transition group-hover:bg-violet-600 group-hover:text-white">
            <Layers class="h-4 w-4" />
          </div>
        </div>
        <div class="mt-2.5 flex items-baseline gap-1.5 tabular-nums">
          <span class="text-2xl font-bold tracking-tight text-slate-900">{{ stacksCount }}</span>
          <span class="text-xs font-medium text-emerald-600">/ {{ runningStacks }} 已启动</span>
        </div>
      </button>

      <button
        class="group rounded-2xl border border-slate-200/80 bg-white p-4 text-left shadow-2xs transition duration-200 hover:-translate-y-0.5 hover:border-slate-300 hover:shadow-md"
        @click="router.push('/containers')"
      >
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium text-slate-500">Docker 容器</span>
          <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-emerald-50 text-emerald-600 transition group-hover:bg-emerald-600 group-hover:text-white">
            <Box class="h-4 w-4" />
          </div>
        </div>
        <div class="mt-3 flex items-center gap-2 tabular-nums">
          <span
            class="h-2.5 w-2.5 rounded-full"
            :class="overview?.docker?.available ? 'bg-emerald-500 ring-4 ring-emerald-500/15' : 'bg-slate-300'"
          />
          <span class="text-sm font-semibold text-slate-900">
            {{ overview?.docker?.available ? `${overview.docker.running} / ${overview.docker.containers} 运行中` : '未连接 Docker' }}
          </span>
        </div>
      </button>

      <button
        class="group rounded-2xl border border-slate-200/80 bg-white p-4 text-left shadow-2xs transition duration-200 hover:-translate-y-0.5 hover:border-slate-300 hover:shadow-md"
        @click="router.push('/certs')"
      >
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium text-slate-500">Caddy 核心 & 证书</span>
          <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-amber-50 text-amber-600 transition group-hover:bg-amber-600 group-hover:text-white">
            <ShieldCheck class="h-4 w-4" />
          </div>
        </div>
        <div class="mt-3 flex items-center gap-2">
          <span
            class="h-2.5 w-2.5 rounded-full"
            :class="overview?.caddy?.reachable ? 'bg-emerald-500 ring-4 ring-emerald-500/15' : 'bg-amber-400'"
          />
          <span class="text-sm font-semibold text-slate-900">
            {{ overview?.caddy?.reachable ? 'Caddy 在线' : 'Caddy 离线' }}
          </span>
          <span class="ml-auto font-mono text-[11px] text-slate-400 tabular-nums">
            {{ overview?.certs_total ?? 0 }} 证书
          </span>
        </div>
      </button>
    </div>

    <!-- Real-time Host Resource Monitor with Live Sparklines -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2">
          <Cpu class="h-4 w-4 text-slate-700" />
          <h2 class="text-sm font-semibold text-slate-900">宿主机实时监控</h2>
          <span v-if="metrics?.hostname" class="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-[11px] text-slate-600">
            {{ metrics.hostname }} · {{ metrics.os }}/{{ metrics.arch }}
          </span>
          <span
            v-if="!activeAlerts.length && monitorStatus?.config?.enabled"
            class="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700"
          >
            <CheckCircle2 class="h-3 w-3" /> 巡检守护正常
          </span>
        </div>

        <div class="flex items-center gap-3">
          <span v-if="metrics?.uptime_seconds" class="hidden font-mono text-[11px] text-slate-400 sm:inline tabular-nums">
            已运行 {{ fmtUptime(metrics.uptime_seconds) }}
          </span>
          <label class="flex cursor-pointer items-center gap-1.5 text-[11px] text-slate-500">
            <input v-model="autoRefresh" type="checkbox" class="rounded border-slate-300 accent-slate-900" />
            5s 自动刷新
          </label>
          <button
            class="rounded-lg p-1.5 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700"
            title="立即刷新"
            @click="load"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
          </button>
        </div>
      </div>

      <div v-if="metrics?.supported" class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <!-- CPU with Sparkline -->
        <div class="rounded-xl border border-slate-100 bg-slate-50/80 p-3.5">
          <div class="flex items-baseline justify-between">
            <span class="text-xs font-medium text-slate-600">CPU 占用</span>
            <span class="font-mono text-sm font-bold text-slate-900 tabular-nums">{{ metrics.cpu_percent }}%</span>
          </div>
          <svg viewBox="0 0 120 28" class="mt-2 h-7 w-full overflow-visible" preserveAspectRatio="none">
            <defs>
              <linearGradient id="cpuGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" :stop-color="strokeColor(metrics.cpu_percent)" stop-opacity="0.22" />
                <stop offset="100%" :stop-color="strokeColor(metrics.cpu_percent)" stop-opacity="0.01" />
              </linearGradient>
            </defs>
            <polygon :points="cpuSpark.area" fill="url(#cpuGrad)" />
            <polyline :points="cpuSpark.line" fill="none" :stroke="strokeColor(metrics.cpu_percent)" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <div class="mt-1.5 font-mono text-[10px] text-slate-400 tabular-nums">
            {{ metrics.cpus }} 核 · Load {{ metrics.load1.toFixed(2) }} / {{ metrics.load5.toFixed(2) }}
          </div>
        </div>

        <!-- RAM with Sparkline -->
        <div class="rounded-xl border border-slate-100 bg-slate-50/80 p-3.5">
          <div class="flex items-baseline justify-between">
            <span class="text-xs font-medium text-slate-600">内存占用</span>
            <span class="font-mono text-sm font-bold text-slate-900 tabular-nums">{{ metrics.mem_percent }}%</span>
          </div>
          <svg viewBox="0 0 120 28" class="mt-2 h-7 w-full overflow-visible" preserveAspectRatio="none">
            <defs>
              <linearGradient id="memGrad" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" :stop-color="strokeColor(metrics.mem_percent)" stop-opacity="0.22" />
                <stop offset="100%" :stop-color="strokeColor(metrics.mem_percent)" stop-opacity="0.01" />
              </linearGradient>
            </defs>
            <polygon :points="memSpark.area" fill="url(#memGrad)" />
            <polyline :points="memSpark.line" fill="none" :stroke="strokeColor(metrics.mem_percent)" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
          <div class="mt-1.5 font-mono text-[10px] text-slate-400 tabular-nums">
            {{ metrics.mem_used_mb }} / {{ metrics.mem_total_mb }} MB
          </div>
        </div>

        <!-- Swap -->
        <div class="flex flex-col justify-between rounded-xl border border-slate-100 bg-slate-50/80 p-3.5">
          <div class="flex items-baseline justify-between">
            <span class="text-xs font-medium text-slate-600">Swap 交换分区</span>
            <span class="font-mono text-sm font-bold text-slate-900 tabular-nums">
              {{ metrics.swap_total_mb > 0 ? metrics.swap_percent + '%' : '未开启' }}
            </span>
          </div>
          <div class="my-2.5 h-2 overflow-hidden rounded-full bg-slate-200/80">
            <div
              class="h-full rounded-full transition-all duration-500"
              :class="barColor(metrics.swap_percent)"
              :style="{ width: (metrics.swap_total_mb > 0 ? Math.min(100, metrics.swap_percent) : 0) + '%' }"
            />
          </div>
          <div class="font-mono text-[10px] text-slate-400 tabular-nums">
            {{ metrics.swap_total_mb > 0 ? `${metrics.swap_used_mb} / ${metrics.swap_total_mb} MB` : '小内存 VPS 建议开启 1-2GB Swap' }}
          </div>
        </div>

        <!-- Disk -->
        <div class="flex flex-col justify-between rounded-xl border border-slate-100 bg-slate-50/80 p-3.5">
          <div class="flex items-baseline justify-between">
            <span class="flex items-center gap-1 text-xs font-medium text-slate-600"><HardDrive class="h-3 w-3" /> 磁盘空间</span>
            <span class="font-mono text-sm font-bold text-slate-900 tabular-nums">{{ metrics.disk_percent }}%</span>
          </div>
          <div class="my-2.5 h-2 overflow-hidden rounded-full bg-slate-200/80">
            <div
              class="h-full rounded-full transition-all duration-500"
              :class="barColor(metrics.disk_percent)"
              :style="{ width: Math.min(100, metrics.disk_percent) + '%' }"
            />
          </div>
          <div class="font-mono text-[10px] text-slate-400 tabular-nums">
            {{ metrics.disk_used_gb }} / {{ metrics.disk_total_gb }} GB ({{ metrics.disk_path }})
          </div>
        </div>
      </div>

      <div v-else class="rounded-xl bg-slate-50 px-4 py-3 text-xs text-slate-500">
        当前宿主机非 Linux 环境，仅展示静态内核数（{{ metrics?.cpus || '-' }} vCPU）。部署到 Linux VPS 后自动开启实时资源监控。
      </div>
    </div>

    <!-- Quick Workflow Cards -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
      <div class="mb-3.5 flex items-center justify-between">
        <h2 class="text-sm font-semibold text-slate-900">快捷工作流</h2>
        <span class="hidden font-mono text-[11px] text-slate-400 sm:inline">提示：随时按 Ctrl+K 快速搜索跳转</span>
      </div>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <button
          class="group flex items-start justify-between rounded-xl border border-slate-200/90 p-3.5 text-left transition hover:-translate-y-0.5 hover:border-slate-900 hover:shadow-sm"
          @click="router.push('/stacks/new')"
        >
          <div>
            <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
              <Layers class="h-4 w-4 text-violet-600" /> 创建环境组合
            </div>
            <p class="mt-1 text-[11px] text-slate-500">多版本 PHP / MySQL / Redis / Node / Python 一键编排</p>
          </div>
          <ArrowRight class="h-4 w-4 shrink-0 text-slate-300 transition group-hover:translate-x-0.5 group-hover:text-slate-900" />
        </button>

        <button
          class="group flex items-start justify-between rounded-xl border border-slate-200/90 p-3.5 text-left transition hover:-translate-y-0.5 hover:border-slate-900 hover:shadow-sm"
          @click="router.push('/sites/new')"
        >
          <div>
            <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
              <Globe class="h-4 w-4 text-sky-600" /> 新建网站 / 反代
            </div>
            <p class="mt-1 text-[11px] text-slate-500">自动签发 HTTPS、绑定环境栈或高阶路径反代</p>
          </div>
          <ArrowRight class="h-4 w-4 shrink-0 text-slate-300 transition group-hover:translate-x-0.5 group-hover:text-slate-900" />
        </button>

        <button
          class="group flex items-start justify-between rounded-xl border border-slate-200/90 p-3.5 text-left transition hover:-translate-y-0.5 hover:border-slate-900 hover:shadow-sm"
          @click="router.push('/deploy/new')"
        >
          <div>
            <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
              <GitBranch class="h-4 w-4 text-emerald-600" /> 导入 Git 仓库
            </div>
            <p class="mt-1 text-[11px] text-slate-500">授权 GitHub，Push 即自动构建与零停机切换</p>
          </div>
          <ArrowRight class="h-4 w-4 shrink-0 text-slate-300 transition group-hover:translate-x-0.5 group-hover:text-slate-900" />
        </button>

        <button
          class="group flex items-start justify-between rounded-xl border border-slate-200/90 p-3.5 text-left transition hover:-translate-y-0.5 hover:border-slate-900 hover:shadow-sm"
          @click="router.push('/databases/new')"
        >
          <div>
            <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
              <Database class="h-4 w-4 text-amber-600" /> 新建业务数据库
            </div>
            <p class="mt-1 text-[11px] text-slate-500">在已有 MySQL / PostgreSQL 实例中创建独立隔离库与账号</p>
          </div>
          <ArrowRight class="h-4 w-4 shrink-0 text-slate-300 transition group-hover:translate-x-0.5 group-hover:text-slate-900" />
        </button>

        <button
          class="group flex items-start justify-between rounded-xl border border-slate-200/90 p-3.5 text-left transition hover:-translate-y-0.5 hover:border-slate-900 hover:shadow-sm"
          @click="router.push('/backups/incremental')"
        >
          <div>
            <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
              <Archive class="h-4 w-4 text-indigo-600" /> 增量备份快照链
            </div>
            <p class="mt-1 text-[11px] text-slate-500">查看变更明细、单文件提取与按时间点精确镜像回滚</p>
          </div>
          <ArrowRight class="h-4 w-4 shrink-0 text-slate-300 transition group-hover:translate-x-0.5 group-hover:text-slate-900" />
        </button>

        <button
          class="group flex items-start justify-between rounded-xl border border-slate-200/90 p-3.5 text-left transition hover:-translate-y-0.5 hover:border-slate-900 hover:shadow-sm"
          @click="router.push('/firewall')"
        >
          <div>
            <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
              <Flame class="h-4 w-4 text-rose-600" /> 防火墙与端口视图
            </div>
            <p class="mt-1 text-[11px] text-slate-500">审计公网暴露端口、管理 UFW / firewalld 入站规则</p>
          </div>
          <ArrowRight class="h-4 w-4 shrink-0 text-slate-300 transition group-hover:translate-x-0.5 group-hover:text-slate-900" />
        </button>
      </div>
    </div>

    <!-- Recent Audit Activity -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
      <div class="mb-3.5 flex items-center justify-between">
        <div class="flex items-center gap-2">
          <History class="h-4 w-4 text-slate-700" />
          <h2 class="text-sm font-semibold text-slate-900">最近操作动态</h2>
        </div>
        <button
          class="inline-flex items-center gap-1 text-xs font-medium text-slate-500 transition hover:text-slate-900"
          @click="router.push('/audit')"
        >
          查看全部 <ArrowRight class="h-3.5 w-3.5" />
        </button>
      </div>

      <div v-if="!audits.length" class="py-8 text-center text-xs text-slate-400">暂无操作记录</div>
      <div v-else class="divide-y divide-slate-100">
        <div v-for="a in audits" :key="a.id" class="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
          <div class="flex min-w-0 items-center gap-2.5">
            <span
              class="h-2 w-2 shrink-0 rounded-full"
              :class="a.status === 'ok' ? 'bg-emerald-500' : 'bg-red-500'"
            />
            <span class="rounded-md bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-700">{{ a.action }}</span>
            <span class="truncate font-medium text-slate-800">{{ a.target }}</span>
            <span class="hidden truncate text-slate-500 sm:inline">{{ a.detail }}</span>
          </div>
          <span class="shrink-0 font-mono text-[11px] text-slate-400 tabular-nums">{{ fmtTime(a.created_at) }}</span>
        </div>
      </div>
    </div>
  </div>
</template>
