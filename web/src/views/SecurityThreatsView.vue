<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  ShieldAlert,
  ShieldCheck,
  RefreshCw,
  Ban,
  Undo2,
  Terminal,
  Globe,
  Clock,
  Sparkles,
  FileText,
  Smile,
  Siren,
  ArrowRight,
  CheckCircle2,
  AlertTriangle,
  FlaskConical,
  Plus,
  Search,
  Activity,
  Trash2,
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'
import { askConfirm } from '../composables/confirm'

const route = useRoute()
const router = useRouter()
const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

type ToneMode = 'normal' | 'humorous' | 'tense'
type TabId = 'overview' | 'ssh' | 'web' | 'blocked'

const validTabs: TabId[] = ['overview', 'ssh', 'web', 'blocked']
function parseTab(q: any): TabId {
  const s = String(q || '').toLowerCase()
  return validTabs.includes(s as TabId) ? (s as TabId) : 'overview'
}

const activeTab = ref<TabId>(parseTab(route.query.tab))
const mode = ref<ToneMode>((localStorage.getItem('ypanel_threat_mode') as ToneMode) || 'normal')
const demoMode = ref(false)
const loading = ref(false)
const ready = ref(false)
const busyIP = ref('')
const unblockingAll = ref(false)
const report = ref<any>(null)

// Manual IP block & blacklist search
const manualIP = ref('')
const manualComment = ref('')
const addingIP = ref(false)
const blockSearch = ref('')

watch(
  () => route.query.tab,
  (val) => {
    activeTab.value = parseTab(val)
  },
)

function switchTab(t: TabId) {
  activeTab.value = t
  router.replace({ path: '/security/threats', query: t === 'overview' ? {} : { tab: t } })
}

function setMode(m: ToneMode) {
  mode.value = m
  try {
    localStorage.setItem('ypanel_threat_mode', m)
  } catch {
    // ignore
  }
}

async function load(useDemo = demoMode.value) {
  demoMode.value = useDemo
  loading.value = true
  try {
    const url = useDemo ? '/api/security/threats?demo=1' : '/api/security/threats'
    report.value = await apiFetch<any>(url)
  } catch (e: any) {
    emit('toast', e.message || '加载入侵分析失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(() => load(false))

const narrative = computed(() => {
  if (!report.value?.narratives) return null
  return report.value.narratives[mode.value] || report.value.narratives.normal
})

const maxHourly = computed(() => {
  const arr: number[] = report.value?.hourly_attacks || []
  return Math.max(1, ...arr)
})

const totalAttacks = computed(() => {
  if (!report.value) return 0
  return (
    (report.value.ssh_failed_total || 0) +
    (report.value.web_probe_total || 0) +
    (report.value.panel_audit?.panel_failed_logins || 0)
  )
})

const blockedList = computed<Array<{ ip: string; rule_id?: string; comment?: string; backend?: string }>>(
  () => report.value?.blocked_ips || [],
)

const blockedIPSet = computed(() => new Set(blockedList.value.map((b) => b.ip)))

const filteredBlocked = computed(() => {
  const q = blockSearch.value.trim().toLowerCase()
  if (!q) return blockedList.value
  return blockedList.value.filter(
    (b) => b.ip.toLowerCase().includes(q) || (b.comment || '').toLowerCase().includes(q),
  )
})

const threatLabel = computed(() => {
  const m: Record<string, { text: string; cls: string }> = {
    critical: { text: '疑似沦陷警戒', cls: 'bg-red-100 text-red-700 ring-red-200' },
    high: { text: '高频猛攻', cls: 'bg-orange-100 text-orange-700 ring-orange-200' },
    elevated: { text: '活跃试探', cls: 'bg-amber-100 text-amber-800 ring-amber-200' },
    low: { text: '零星扫描', cls: 'bg-sky-50 text-sky-700 ring-sky-200' },
    safe: { text: '态势安静', cls: 'bg-emerald-50 text-emerald-700 ring-emerald-200' },
  }
  return m[report.value?.threat_level || 'safe'] || m.safe
})

async function blockIP(ip: string, comment = 'ypanel-threat-block') {
  if (demoMode.value) {
    emit('toast', `当前为演练模式，未实际封禁模拟 IP ${ip}`, 'err')
    return
  }
  if (!(await askConfirm(`确定在宿主机防火墙中封禁来源 IP「${ip}」的所有入站连接吗？

封禁后可在「封禁 IP 黑名单」标签随时一键解封。`))) return
  busyIP.value = ip
  try {
    await apiFetch('/api/firewall/block-ip', {
      method: 'POST',
      body: JSON.stringify({ ip, comment }),
    })
    emit('toast', `已封禁 IP ${ip}`)
    await load(false)
  } catch (e: any) {
    emit('toast', e.message || '封禁失败', 'err')
  } finally {
    busyIP.value = ''
  }
}

async function unblockIP(ip: string) {
  if (demoMode.value) {
    emit('toast', `当前为演练模式，未实际解封模拟 IP ${ip}`, 'err')
    return
  }
  if (!(await askConfirm(`确定将 IP「${ip}」移出封禁黑名单并恢复其入站访问吗？`))) return
  busyIP.value = ip
  try {
    await apiFetch('/api/firewall/unblock-ip', {
      method: 'POST',
      body: JSON.stringify({ ip }),
    })
    emit('toast', `已解封 IP ${ip}`)
    await load(false)
  } catch (e: any) {
    emit('toast', e.message || '解封失败', 'err')
  } finally {
    busyIP.value = ''
  }
}

async function submitManualBlock() {
  const ip = manualIP.value.trim()
  if (!ip) return
  if (demoMode.value) {
    emit('toast', '请先退出模拟演练模式，再对真实宿主机添加封禁 IP', 'err')
    return
  }
  addingIP.value = true
  try {
    await apiFetch('/api/firewall/block-ip', {
      method: 'POST',
      body: JSON.stringify({
        ip,
        comment: manualComment.value.trim() || 'ypanel-threat-block',
      }),
    })
    emit('toast', `已将 ${ip} 加入封禁黑名单`)
    manualIP.value = ''
    manualComment.value = ''
    await load(false)
  } catch (e: any) {
    emit('toast', e.message || '封禁失败', 'err')
  } finally {
    addingIP.value = false
  }
}

async function unblockAll() {
  if (demoMode.value) {
    emit('toast', '演练模式下不可执行批量解封', 'err')
    return
  }
  const list = [...blockedList.value]
  if (!list.length) return
  if (!(await askConfirm({
    title: '清空封禁黑名单',
    message: `确定解封全部 ${list.length} 个已封禁 IP 吗？`,
    confirmText: '全部解封',
    danger: true,
  }))) return

  unblockingAll.value = true
  let okCnt = 0
  for (const item of list) {
    try {
      await apiFetch('/api/firewall/unblock-ip', {
        method: 'POST',
        body: JSON.stringify({ ip: item.ip }),
      })
      okCnt++
    } catch {
      // continue best-effort
    }
  }
  unblockingAll.value = false
  emit('toast', `已解封 ${okCnt} / ${list.length} 个 IP`)
  await load(false)
}

function fmtGenTime(ts: number) {
  if (!ts) return '-'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="overview" />
  <div v-else-if="report" class="space-y-5">
    <!-- Multi-Entry Section Navigation Bar + Global Actions -->
    <div class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200/80 bg-white px-4 py-3 shadow-2xs">
      <div class="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold transition"
          :class="activeTab === 'overview' ? 'bg-slate-900 text-white shadow-2xs' : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'"
          @click="switchTab('overview')"
        >
          <Activity class="h-3.5 w-3.5" /> 态势总览
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold transition"
          :class="activeTab === 'ssh' ? 'bg-slate-900 text-white shadow-2xs' : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'"
          @click="switchTab('ssh')"
        >
          <Terminal class="h-3.5 w-3.5" /> SSH 爆破情报
          <span
            class="rounded-full px-1.5 py-0.5 font-mono text-[10px] leading-none"
            :class="activeTab === 'ssh' ? 'bg-white/20 text-white' : 'bg-slate-100 text-slate-600'"
          >
            {{ report.ssh_unique_ips || 0 }}
          </span>
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold transition"
          :class="activeTab === 'web' ? 'bg-slate-900 text-white shadow-2xs' : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'"
          @click="switchTab('web')"
        >
          <Globe class="h-3.5 w-3.5" /> Web 扫描情报
          <span
            class="rounded-full px-1.5 py-0.5 font-mono text-[10px] leading-none"
            :class="activeTab === 'web' ? 'bg-white/20 text-white' : 'bg-slate-100 text-slate-600'"
          >
            {{ report.web_unique_ips || 0 }}
          </span>
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-semibold transition"
          :class="activeTab === 'blocked' ? 'bg-slate-900 text-white shadow-2xs' : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'"
          @click="switchTab('blocked')"
        >
          <Ban class="h-3.5 w-3.5" /> 封禁 IP 黑名单
          <span
            class="rounded-full px-1.5 py-0.5 font-mono text-[10px] leading-none"
            :class="
              activeTab === 'blocked'
                ? 'bg-white/20 text-white'
                : blockedList.length > 0
                  ? 'bg-red-100 text-red-700'
                  : 'bg-slate-100 text-slate-500'
            "
          >
            {{ blockedList.length }}
          </span>
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium transition"
          :class="
            demoMode
              ? 'border-violet-300 bg-violet-50 text-violet-800 hover:bg-violet-100'
              : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50 hover:text-slate-900'
          "
          title="在本地测试环境无公网日志时，可切换查看模拟真实攻击样本的三种播报效果"
          @click="load(!demoMode)"
        >
          <FlaskConical class="h-3.5 w-3.5" /> {{ demoMode ? '退出模拟演练' : '演练样本' }}
        </button>

        <button
          type="button"
          :disabled="loading"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:bg-slate-50 disabled:opacity-50"
          @click="load(demoMode)"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 重新扫描
        </button>
      </div>
    </div>

    <!-- ==================== TAB 1: OVERVIEW ==================== -->
    <template v-if="activeTab === 'overview'">
      <!-- Dynamic Rule-Engine Narrative Card with Inline 3-Mode Switcher -->
      <div
        v-if="narrative"
        class="relative overflow-hidden rounded-2xl border p-6 transition-all duration-300"
        :class="
          mode === 'tense'
            ? 'border-red-900/60 bg-slate-950 text-slate-100 shadow-lg shadow-red-950/20'
            : mode === 'humorous'
              ? 'border-amber-200/90 bg-gradient-to-br from-amber-50/90 via-white to-orange-50/50 text-slate-900'
              : 'border-slate-200/80 bg-white text-slate-900 shadow-2xs'
        "
      >
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-2">
            <span
              class="inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-semibold"
              :class="
                mode === 'tense'
                  ? 'bg-red-500/20 text-red-300 ring-1 ring-red-500/40'
                  : mode === 'humorous'
                    ? 'bg-amber-100 text-amber-900 ring-1 ring-amber-300/80'
                    : 'bg-slate-100 text-slate-800 ring-1 ring-slate-200'
              "
            >
              <span v-if="mode === 'tense'" class="h-2 w-2 animate-pulse rounded-full bg-red-500" />
              <Sparkles v-else-if="mode === 'humorous'" class="h-3.5 w-3.5 text-amber-600" />
              <ShieldCheck v-else class="h-3.5 w-3.5 text-slate-600" />
              {{ narrative.badge }}
            </span>
            <span
              v-if="report.demo_mode"
              class="rounded-full px-2.5 py-0.5 text-[10px] font-semibold"
              :class="mode === 'tense' ? 'bg-violet-500/20 text-violet-300' : 'bg-violet-100 text-violet-700'"
            >
              演练样本数据
            </span>
          </div>

          <!-- 3-Mode Narrative Switcher -->
          <div
            class="inline-flex rounded-xl border p-0.5 text-[11px]"
            :class="mode === 'tense' ? 'border-slate-800 bg-slate-900' : 'border-slate-200 bg-slate-50'"
          >
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 font-medium transition"
              :class="mode === 'normal' ? 'bg-slate-900 text-white shadow-2xs' : mode === 'tense' ? 'text-slate-400 hover:text-white' : 'text-slate-600 hover:text-slate-900'"
              @click="setMode('normal')"
            >
              <FileText class="h-3 w-3" /> 正常模式
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 font-medium transition"
              :class="mode === 'humorous' ? 'bg-amber-500 text-white shadow-2xs' : mode === 'tense' ? 'text-slate-400 hover:text-white' : 'text-slate-600 hover:text-slate-900'"
              @click="setMode('humorous')"
            >
              <Smile class="h-3 w-3" /> 幽默模式
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 font-medium transition"
              :class="mode === 'tense' ? 'bg-red-600 text-white shadow-2xs' : 'text-slate-600 hover:text-slate-900'"
              @click="setMode('tense')"
            >
              <Siren class="h-3 w-3" /> 紧张模式
            </button>
          </div>
        </div>

        <h2
          class="mt-3.5 text-base font-bold leading-snug"
          :class="mode === 'tense' ? 'font-mono text-red-100' : 'text-slate-900'"
        >
          {{ narrative.headline }}
        </h2>

        <div
          class="mt-3.5 space-y-2.5 text-xs leading-relaxed"
          :class="mode === 'tense' ? 'text-slate-300' : 'text-slate-600'"
        >
          <p v-for="(para, idx) in narrative.paragraphs" :key="idx">{{ para }}</p>
        </div>

        <div
          class="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-xl px-4 py-2.5 text-xs font-medium"
          :class="
            mode === 'tense'
              ? 'border border-red-500/30 bg-red-950/50 text-red-200'
              : mode === 'humorous'
                ? 'border border-amber-200/80 bg-white/80 text-amber-950'
                : 'bg-slate-50 text-slate-700'
          "
        >
          <span>{{ narrative.closing_tip }}</span>
          <span class="font-mono text-[10px] opacity-70">
            {{ fmtGenTime(report.generated_at) }}
            <template v-if="report.sources_scanned?.length"> · {{ report.sources_scanned.join(' / ') }}</template>
          </span>
        </div>
      </div>

      <!-- 4 Clickable KPI Entry Cards -->
      <div class="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs">
          <div class="flex items-center justify-between text-xs text-slate-500">
            <span>安全健康评分</span>
            <span class="rounded-full px-2 py-0.5 text-[10px] font-semibold ring-1" :class="threatLabel.cls">
              {{ threatLabel.text }}
            </span>
          </div>
          <div class="mt-2 flex items-baseline gap-1.5">
            <span class="font-mono text-2xl font-bold text-slate-900 tabular-nums">{{ report.safety_score }}</span>
            <span class="text-xs text-slate-400">/ 100</span>
          </div>
          <div class="mt-2 h-1.5 overflow-hidden rounded-full bg-slate-100">
            <div
              class="h-full rounded-full transition-all"
              :class="report.safety_score >= 80 ? 'bg-emerald-500' : report.safety_score >= 60 ? 'bg-amber-500' : 'bg-red-500'"
              :style="{ width: report.safety_score + '%' }"
            />
          </div>
        </div>

        <button
          type="button"
          class="group rounded-2xl border border-slate-200/80 bg-white p-4 text-left shadow-2xs transition hover:border-slate-300 hover:shadow-xs"
          @click="switchTab('ssh')"
        >
          <div class="flex items-center justify-between text-xs text-slate-500">
            <span>SSH 认证失败</span>
            <Terminal class="h-4 w-4 text-slate-400 transition group-hover:text-slate-700" />
          </div>
          <div class="mt-2 font-mono text-2xl font-bold text-slate-900 tabular-nums">
            {{ report.ssh_failed_total }}
          </div>
          <div class="mt-1 flex items-center justify-between text-[11px] text-slate-400">
            <span>{{ report.ssh_unique_ips }} 个来源 IP</span>
            <span class="font-medium text-slate-600 group-hover:translate-x-0.5 transition">详情 →</span>
          </div>
        </button>

        <button
          type="button"
          class="group rounded-2xl border border-slate-200/80 bg-white p-4 text-left shadow-2xs transition hover:border-slate-300 hover:shadow-xs"
          @click="switchTab('web')"
        >
          <div class="flex items-center justify-between text-xs text-slate-500">
            <span>Web 漏洞探测</span>
            <Globe class="h-4 w-4 text-slate-400 transition group-hover:text-slate-700" />
          </div>
          <div class="mt-2 font-mono text-2xl font-bold text-slate-900 tabular-nums">
            {{ report.web_probe_total }}
          </div>
          <div class="mt-1 flex items-center justify-between text-[11px] text-slate-400">
            <span>403 拦截 {{ report.web_blocked_403 }} 次</span>
            <span class="font-medium text-slate-600 group-hover:translate-x-0.5 transition">详情 →</span>
          </div>
        </button>

        <button
          type="button"
          class="group rounded-2xl border border-slate-200/80 bg-white p-4 text-left shadow-2xs transition hover:border-red-200 hover:shadow-xs"
          @click="switchTab('blocked')"
        >
          <div class="flex items-center justify-between text-xs text-slate-500">
            <span>已封禁 IP 黑名单</span>
            <Ban class="h-4 w-4 text-red-400 transition group-hover:text-red-600" />
          </div>
          <div class="mt-2 font-mono text-2xl font-bold text-slate-900 tabular-nums">
            {{ blockedList.length }}
          </div>
          <div class="mt-1 flex items-center justify-between text-[11px] text-slate-400">
            <span>面板拦截 {{ report.panel_audit?.panel_failed_logins || 0 }} · 总异常 {{ totalAttacks }}</span>
            <span class="font-medium text-red-600 group-hover:translate-x-0.5 transition">管理 →</span>
          </div>
        </button>
      </div>

      <!-- 24-Hour Attack Heatmap Bar Chart -->
      <div class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
        <div class="mb-4 flex items-center justify-between">
          <div class="flex items-center gap-2">
            <Clock class="h-4 w-4 text-slate-600" />
            <h3 class="text-sm font-semibold text-slate-900">24 小时攻击波次分布</h3>
          </div>
          <span class="font-mono text-[11px] text-slate-400">SSH + Web 恶意请求按小时聚合</span>
        </div>
        <div class="grid h-28 grid-cols-24 items-end gap-1 pt-2">
          <div
            v-for="(cnt, h) in report.hourly_attacks"
            :key="h"
            class="group relative flex h-full flex-col items-center justify-end"
            :title="`${String(h).padStart(2, '0')}:00 — ${cnt} 次`"
          >
            <div
              class="w-full rounded-t-md transition-all"
              :class="
                cnt === 0
                  ? 'bg-slate-100'
                  : mode === 'tense'
                    ? 'bg-red-500/85 group-hover:bg-red-600'
                    : mode === 'humorous'
                      ? 'bg-amber-400 group-hover:bg-amber-500'
                      : 'yp-accent-bg opacity-85 group-hover:opacity-100'
              "
              :style="{ height: cnt === 0 ? '4px' : Math.max(10, Math.round((cnt / maxHourly) * 100)) + '%' }"
            />
          </div>
        </div>
        <div class="mt-1.5 flex justify-between font-mono text-[10px] text-slate-400">
          <span>00:00</span>
          <span>06:00</span>
          <span>12:00</span>
          <span>18:00</span>
          <span>23:00</span>
        </div>
      </div>

      <!-- Actionable Security Recommendations -->
      <div class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
        <h3 class="mb-3.5 text-sm font-semibold text-slate-900">安全态势评估与加固建议</h3>
        <div class="space-y-2.5">
          <div
            v-for="(rec, idx) in report.recommendations"
            :key="idx"
            class="flex flex-wrap items-center justify-between gap-3 rounded-xl border px-4 py-3"
            :class="
              rec.severity === 'high'
                ? 'border-red-200 bg-red-50/70'
                : rec.severity === 'medium'
                  ? 'border-amber-200 bg-amber-50/60'
                  : rec.severity === 'ok'
                    ? 'border-emerald-200 bg-emerald-50/60'
                    : 'border-slate-200 bg-slate-50/60'
            "
          >
            <div class="flex min-w-0 items-start gap-2.5">
              <CheckCircle2 v-if="rec.severity === 'ok'" class="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />
              <AlertTriangle
                v-else
                class="mt-0.5 h-4 w-4 shrink-0"
                :class="rec.severity === 'high' ? 'text-red-600' : rec.severity === 'medium' ? 'text-amber-600' : 'text-slate-500'"
              />
              <div class="min-w-0">
                <div class="text-xs font-semibold text-slate-900">{{ rec.title }}</div>
                <div class="mt-0.5 text-[11px] text-slate-600">{{ rec.detail }}</div>
              </div>
            </div>
            <button
              v-if="rec.route"
              type="button"
              class="inline-flex shrink-0 items-center gap-1 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:border-slate-400 hover:text-slate-900"
              @click="router.push(rec.route)"
            >
              {{ rec.action || '前往处理' }} <ArrowRight class="h-3 w-3" />
            </button>
          </div>
        </div>
      </div>
    </template>

    <!-- ==================== TAB 2: SSH INTELLIGENCE ==================== -->
    <template v-else-if="activeTab === 'ssh'">
      <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs">
          <div class="text-xs text-slate-500">SSH 认证失败总计</div>
          <div class="mt-1.5 font-mono text-xl font-bold text-slate-900">{{ report.ssh_failed_total }}</div>
          <div class="mt-0.5 text-[11px] text-slate-400">涉及 {{ report.ssh_unique_ips }} 个独立来源 IP</div>
        </div>
        <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs">
          <div class="text-xs text-slate-500">SSH 正常成功登录</div>
          <div class="mt-1.5 font-mono text-xl font-bold text-slate-900">{{ report.ssh_accepted_total }}</div>
          <div class="mt-0.5 text-[11px] text-slate-400">公钥 {{ report.ssh_key_logins }} 次 · 密码 {{ report.ssh_password_logins }} 次</div>
        </div>
        <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs">
          <div class="text-xs text-slate-500">当前 SSH 配置状态</div>
          <div class="mt-1.5 font-mono text-xl font-bold text-slate-900">Port {{ report.posture?.ssh_port || 22 }}</div>
          <div class="mt-0.5 text-[11px] text-slate-400">
            密码登录：{{ report.posture?.ssh_password_auth === 'no' ? '已关闭（安全）' : report.posture?.ssh_password_auth === 'yes' ? '允许（建议关闭）' : '未检出' }}
          </div>
        </div>
      </div>

      <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white shadow-2xs">
        <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 px-5 py-3.5">
          <div>
            <h3 class="text-sm font-semibold text-slate-900">SSH 高频攻击源 IP Top 10</h3>
            <p class="mt-0.5 text-[11px] text-slate-400">封禁后自动归入「封禁 IP 黑名单」，不再混杂在防火墙端口规则表中。</p>
          </div>
          <button
            v-if="blockedList.length > 0"
            type="button"
            class="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
            @click="switchTab('blocked')"
          >
            查看全部已封禁 ({{ blockedList.length }}) <ArrowRight class="h-3 w-3" />
          </button>
        </div>
        <div v-if="!report.top_ssh_attackers?.length" class="py-12 text-center text-xs text-slate-400">
          未检测到 SSH 暴力破解来源 IP
        </div>
        <div v-else class="divide-y divide-slate-100">
          <div
            v-for="item in report.top_ssh_attackers"
            :key="item.ip"
            class="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5 hover:bg-slate-50/70"
          >
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <code class="font-mono text-xs font-semibold text-slate-900">{{ item.ip }}</code>
                <span
                  class="rounded-full px-2 py-0.5 text-[10px] font-medium"
                  :class="item.breached ? 'bg-red-100 text-red-700' : 'bg-slate-100 text-slate-600'"
                >
                  {{ item.tag }}
                </span>
                <span
                  v-if="blockedIPSet.has(item.ip)"
                  class="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 ring-1 ring-emerald-200"
                >
                  <ShieldCheck class="h-3 w-3" /> 已封禁
                </span>
              </div>
              <div class="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-slate-400">
                <span v-if="item.targets?.length">试探账号：{{ item.targets.join(', ') }}</span>
                <span v-if="item.last_seen">· 最近活跃 {{ item.last_seen }}</span>
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-2.5">
              <span class="font-mono text-xs font-bold text-slate-800 tabular-nums">{{ item.count }} 次</span>
              <button
                v-if="blockedIPSet.has(item.ip)"
                type="button"
                :disabled="busyIP === item.ip"
                class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-600 transition hover:border-slate-400 hover:text-slate-900 disabled:opacity-50"
                @click="unblockIP(item.ip)"
              >
                <Undo2 class="h-3 w-3" /> {{ busyIP === item.ip ? '处理中' : '解封' }}
              </button>
              <button
                v-else
                type="button"
                :disabled="busyIP === item.ip"
                class="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-red-50 px-2.5 py-1 text-[11px] font-medium text-red-700 transition hover:bg-red-600 hover:text-white disabled:opacity-50"
                @click="blockIP(item.ip)"
              >
                <Ban class="h-3 w-3" /> {{ busyIP === item.ip ? '封禁中' : '封禁' }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <div v-if="report.top_ssh_users?.length" class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
        <h3 class="mb-3 text-xs font-semibold text-slate-800">被猜解最多的 SSH 用户名</h3>
        <div class="flex flex-wrap gap-2">
          <span
            v-for="u in report.top_ssh_users"
            :key="u.key"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-slate-50 px-3 py-1.5 font-mono text-xs text-slate-700"
          >
            <strong class="text-slate-900">{{ u.key }}</strong>
            <span class="text-[11px] text-slate-400">{{ u.count }} 次</span>
          </span>
        </div>
      </div>
    </template>

    <!-- ==================== TAB 3: WEB SCANNER INTELLIGENCE ==================== -->
    <template v-else-if="activeTab === 'web'">
      <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white shadow-2xs">
        <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 px-5 py-3.5">
          <div>
            <h3 class="text-sm font-semibold text-slate-900">Web / Caddy 恶意扫描源 Top 10</h3>
            <p class="mt-0.5 text-[11px] text-slate-400">优先提取 Cloudflare 真实源头（CF-Connecting-IP / X-Real-IP）。</p>
          </div>
          <span class="font-mono text-xs text-slate-500">总探测 {{ report.web_probe_total }} · 403 硬拦截 {{ report.web_blocked_403 }}</span>
        </div>
        <div v-if="!report.top_web_scanners?.length" class="py-12 text-center text-xs text-slate-400">
          站点访问日志中未检测到恶意探测源
        </div>
        <div v-else class="divide-y divide-slate-100">
          <div
            v-for="item in report.top_web_scanners"
            :key="item.ip"
            class="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5 hover:bg-slate-50/70"
          >
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <code class="font-mono text-xs font-semibold text-slate-900">{{ item.ip }}</code>
                <span class="rounded-full bg-amber-50 px-2 py-0.5 text-[10px] font-medium text-amber-800">
                  {{ item.tag }}
                </span>
                <span
                  v-if="blockedIPSet.has(item.ip)"
                  class="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 ring-1 ring-emerald-200"
                >
                  <ShieldCheck class="h-3 w-3" /> 已封禁
                </span>
              </div>
              <div v-if="item.targets?.length" class="mt-1 truncate font-mono text-[11px] text-slate-400" :title="item.targets.join(', ')">
                {{ item.targets.join(' · ') }}
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-2.5">
              <span class="font-mono text-xs font-bold text-slate-800 tabular-nums">{{ item.count }} 次</span>
              <button
                v-if="blockedIPSet.has(item.ip)"
                type="button"
                :disabled="busyIP === item.ip"
                class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-600 transition hover:border-slate-400 hover:text-slate-900 disabled:opacity-50"
                @click="unblockIP(item.ip)"
              >
                <Undo2 class="h-3 w-3" /> {{ busyIP === item.ip ? '处理中' : '解封' }}
              </button>
              <button
                v-else
                type="button"
                :disabled="busyIP === item.ip"
                class="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-red-50 px-2.5 py-1 text-[11px] font-medium text-red-700 transition hover:bg-red-600 hover:text-white disabled:opacity-50"
                @click="blockIP(item.ip)"
              >
                <Ban class="h-3 w-3" /> {{ busyIP === item.ip ? '封禁中' : '封禁' }}
              </button>
            </div>
          </div>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
        <div class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
          <h3 class="mb-3 text-xs font-semibold text-slate-800">Web 攻击类型分布</h3>
          <div v-if="!report.web_categories?.length" class="py-6 text-center text-xs text-slate-400">暂无分类数据</div>
          <div v-else class="space-y-2.5">
            <div v-for="c in report.web_categories" :key="c.key" class="flex items-center justify-between text-xs">
              <span class="text-slate-600">{{ c.label || c.key }}</span>
              <span class="font-mono font-semibold text-slate-900 tabular-nums">{{ c.count }} 次</span>
            </div>
          </div>
        </div>

        <div class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
          <h3 class="mb-3 text-xs font-semibold text-slate-800">高频被扫描路径</h3>
          <div v-if="!report.top_web_paths?.length" class="py-6 text-center text-xs text-slate-400">暂无扫描路径记录</div>
          <div v-else class="flex flex-wrap gap-1.5">
            <span
              v-for="pt in report.top_web_paths"
              :key="pt.key"
              class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 font-mono text-[11px] text-slate-700"
            >
              <span>{{ pt.key }}</span>
              <span class="text-[10px] text-slate-400">×{{ pt.count }}</span>
            </span>
          </div>
        </div>
      </div>
    </template>

    <!-- ==================== TAB 4: BLOCKED IP BLACKLIST ==================== -->
    <template v-else-if="activeTab === 'blocked'">
      <!-- Warning if firewall is inactive -->
      <div
        v-if="!report.demo_mode && !report.posture?.firewall_active"
        class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-200 bg-amber-50/80 px-5 py-3.5 text-xs text-amber-900"
      >
        <div class="flex items-center gap-2">
          <AlertTriangle class="h-4 w-4 shrink-0 text-amber-600" />
          <span>
            宿主机防火墙（{{ report.posture?.firewall_backend || 'none' }}）当前未启用，封禁规则已写入但需启用防火墙后才会在内核层拦截流量。
          </span>
        </div>
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-xl border border-amber-300 bg-white px-3 py-1.5 text-xs font-medium text-amber-900 hover:bg-amber-100"
          @click="router.push('/firewall')"
        >
          前往启用防火墙 <ArrowRight class="h-3 w-3" />
        </button>
      </div>

      <!-- Manual IP Block Form -->
      <div class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
        <div class="mb-3">
          <h3 class="text-sm font-semibold text-slate-900">手动封禁恶意 IP</h3>
          <p class="mt-0.5 text-xs text-slate-500">支持任意公网 IPv4 / IPv6 地址；自动保护本机回环、内网网段与当前管理员 IP 不被误封。</p>
        </div>

        <form class="flex flex-wrap items-center gap-2.5" @submit.prevent="submitManualBlock">
          <input
            v-model="manualIP"
            required
            placeholder="输入要封禁的公网 IP（如 185.220.101.42）"
            class="w-64 rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
          <input
            v-model="manualComment"
            placeholder="封禁原因备注（可选，默认 ypanel-threat-block）"
            class="min-w-[200px] flex-1 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
          />
          <button
            type="submit"
            :disabled="addingIP || !manualIP.trim()"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          >
            <Plus class="h-3.5 w-3.5" /> {{ addingIP ? '封禁中...' : '立即封禁' }}
          </button>
        </form>
      </div>

      <!-- Active Blocked IPs Table -->
      <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white shadow-2xs">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-5 py-4">
          <div>
            <h3 class="text-sm font-semibold text-slate-900">当前已封禁 IP 黑名单（{{ blockedList.length }}）</h3>
            <p class="mt-0.5 text-xs text-slate-500">直接同步自宿主机 {{ (report.posture?.firewall_backend || 'UFW').toUpperCase() }} 拒绝策略，与防火墙端口规则分离管理。</p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <div v-if="blockedList.length > 0" class="relative">
              <Search class="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                v-model="blockSearch"
                placeholder="筛选 IP 或备注..."
                class="w-44 rounded-xl border border-slate-200 bg-slate-50/70 py-1.5 pr-3 pl-8 text-xs focus:border-slate-900 focus:bg-white focus:outline-none"
              />
            </div>
            <button
              v-if="blockedList.length >= 2"
              type="button"
              :disabled="unblockingAll"
              class="inline-flex items-center gap-1 rounded-xl border border-red-200 bg-red-50 px-3 py-1.5 text-xs font-medium text-red-700 hover:bg-red-100 disabled:opacity-50"
              @click="unblockAll"
            >
              <Trash2 class="h-3.5 w-3.5" /> {{ unblockingAll ? '解封中...' : '全部解封' }}
            </button>
          </div>
        </div>

        <div v-if="!filteredBlocked.length" class="py-12 text-center text-xs text-slate-400">
          {{ blockedList.length === 0 ? '黑名单为空，当前暂无被封禁的来源 IP' : '没有匹配的封禁 IP' }}
        </div>
        <div v-else class="overflow-x-auto">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] text-slate-500">
              <tr>
                <th class="px-5 py-3 font-medium">封禁来源 IP</th>
                <th class="px-4 py-3 font-medium">策略</th>
                <th class="px-4 py-3 font-medium">引擎</th>
                <th class="px-4 py-3 font-medium">备注</th>
                <th class="px-5 py-3 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100">
              <tr v-for="b in filteredBlocked" :key="b.ip" class="hover:bg-slate-50/60">
                <td class="px-5 py-3 font-mono font-semibold text-slate-900">{{ b.ip }}</td>
                <td class="px-4 py-3">
                  <span class="rounded-md bg-red-50 px-2 py-0.5 text-[11px] font-medium text-red-700">拒绝全部入站</span>
                </td>
                <td class="px-4 py-3">
                  <span class="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-[10px] font-medium text-slate-600 uppercase">
                    {{ b.backend || 'ufw' }}
                  </span>
                </td>
                <td class="px-4 py-3 text-slate-500">{{ b.comment || '-' }}</td>
                <td class="px-5 py-3 text-right">
                  <button
                    type="button"
                    :disabled="busyIP === b.ip"
                    class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 transition hover:border-slate-400 hover:text-slate-900 disabled:opacity-50"
                    @click="unblockIP(b.ip)"
                  >
                    <Undo2 class="h-3 w-3" /> {{ busyIP === b.ip ? '解封中...' : '解封' }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>
  </div>
</template>
