<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import {
  ShieldAlert,
  ShieldCheck,
  RefreshCw,
  Ban,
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
} from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'
import { askConfirm } from '../composables/confirm'

const router = useRouter()
const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

type ToneMode = 'normal' | 'humorous' | 'tense'

const mode = ref<ToneMode>((localStorage.getItem('ypanel_threat_mode') as ToneMode) || 'normal')
const demoMode = ref(false)
const loading = ref(false)
const ready = ref(false)
const blockingIP = ref('')
const report = ref<any>(null)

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

async function blockIP(ip: string) {
  if (demoMode.value) {
    emit('toast', `当前为演练模式，未实际封禁模拟 IP ${ip}`, 'err')
    return
  }
  if (!(await askConfirm(`确定在宿主机防火墙中永久封禁来源 IP「${ip}」的所有入站连接吗？`))) return
  blockingIP.value = ip
  try {
    await apiFetch('/api/firewall/block-ip', {
      method: 'POST',
      body: JSON.stringify({ ip, comment: 'ypanel-threat-block' }),
    })
    emit('toast', `已通过防火墙封禁 IP ${ip}`)
  } catch (e: any) {
    emit('toast', e.message || '封禁失败', 'err')
  } finally {
    blockingIP.value = ''
  }
}

function fmtGenTime(ts: number) {
  if (!ts) return '-'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="overview" />
  <div v-else-if="report" class="space-y-5">
    <!-- Top Control Bar: 3-Mode Narrative Switcher + Demo Toggle + Refresh -->
    <div class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200/80 bg-white px-5 py-3.5 shadow-2xs">
      <div class="flex flex-wrap items-center gap-2">
        <span class="text-xs font-semibold text-slate-700">播报风格：</span>
        <div class="inline-flex rounded-xl border border-slate-200 bg-slate-50 p-1 text-xs">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium transition"
            :class="mode === 'normal' ? 'bg-slate-900 text-white shadow-2xs' : 'text-slate-600 hover:text-slate-900'"
            @click="setMode('normal')"
          >
            <FileText class="h-3.5 w-3.5" /> 正常模式
          </button>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium transition"
            :class="mode === 'humorous' ? 'bg-amber-500 text-white shadow-2xs' : 'text-slate-600 hover:text-slate-900'"
            @click="setMode('humorous')"
          >
            <Smile class="h-3.5 w-3.5" /> 幽默模式
          </button>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 font-medium transition"
            :class="mode === 'tense' ? 'bg-red-600 text-white shadow-2xs' : 'text-slate-600 hover:text-slate-900'"
            @click="setMode('tense')"
          >
            <Siren class="h-3.5 w-3.5" /> 紧张模式
          </button>
        </div>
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
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="load(demoMode)"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 重新扫描分析
        </button>
      </div>
    </div>

    <!-- Dynamic Rule-Engine Narrative Card (visual style morphs with mode!) -->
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
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="flex items-center gap-2.5">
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
            <span
              v-if="mode === 'tense'"
              class="h-2 w-2 animate-pulse rounded-full bg-red-500"
            />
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

        <span
          class="font-mono text-[11px]"
          :class="mode === 'tense' ? 'text-slate-400' : 'text-slate-400'"
        >
          纯本地规则引擎 · {{ fmtGenTime(report.generated_at) }}
        </span>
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
        <span
          v-if="report.sources_scanned?.length"
          class="font-mono text-[10px] opacity-70"
        >
          已扫描：{{ report.sources_scanned.join(' · ') }}
        </span>
      </div>
    </div>

    <!-- 4 Key Telemetry KPIs -->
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

      <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs">
        <div class="flex items-center justify-between text-xs text-slate-500">
          <span>SSH 认证失败</span>
          <Terminal class="h-4 w-4 text-slate-400" />
        </div>
        <div class="mt-2 font-mono text-2xl font-bold text-slate-900 tabular-nums">
          {{ report.ssh_failed_total }}
        </div>
        <div class="mt-1 text-[11px] text-slate-400">
          来自 {{ report.ssh_unique_ips }} 个 IP · 正常登录 {{ report.ssh_accepted_total }} 次
        </div>
      </div>

      <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs">
        <div class="flex items-center justify-between text-xs text-slate-500">
          <span>Web 漏洞与敏感探测</span>
          <Globe class="h-4 w-4 text-slate-400" />
        </div>
        <div class="mt-2 font-mono text-2xl font-bold text-slate-900 tabular-nums">
          {{ report.web_probe_total }}
        </div>
        <div class="mt-1 text-[11px] text-slate-400">
          来自 {{ report.web_unique_ips }} 个扫描源 · 403 硬拦截 {{ report.web_blocked_403 }} 次
        </div>
      </div>

      <div class="rounded-2xl border border-slate-200/80 bg-white p-4 shadow-2xs">
        <div class="flex items-center justify-between text-xs text-slate-500">
          <span>面板爆破拦截</span>
          <ShieldAlert class="h-4 w-4 text-slate-400" />
        </div>
        <div class="mt-2 font-mono text-2xl font-bold text-slate-900 tabular-nums">
          {{ report.panel_audit?.panel_failed_logins || 0 }}
        </div>
        <div class="mt-1 text-[11px] text-slate-400">
          总截获可疑行为 {{ totalAttacks }} 次
        </div>
      </div>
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

    <!-- Two Columns: SSH Attackers & Web Scanners -->
    <div class="grid grid-cols-1 gap-5 lg:grid-cols-2">
      <!-- Left: SSH Top Attackers + Top Usernames -->
      <div class="space-y-5">
        <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white shadow-2xs">
          <div class="flex items-center justify-between border-b border-slate-100 px-5 py-3.5">
            <h3 class="text-sm font-semibold text-slate-900">SSH 高频攻击源 IP Top 10</h3>
            <span class="text-[11px] text-slate-400">支持一键联动防火墙封禁</span>
          </div>
          <div v-if="!report.top_ssh_attackers?.length" class="py-10 text-center text-xs text-slate-400">
            未检测到 SSH 暴力破解来源 IP
          </div>
          <div v-else class="divide-y divide-slate-100">
            <div
              v-for="item in report.top_ssh_attackers"
              :key="item.ip"
              class="flex items-center justify-between gap-3 px-5 py-3 hover:bg-slate-50/70"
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
                </div>
                <div class="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-slate-400">
                  <span v-if="item.targets?.length">试探账号：{{ item.targets.join(', ') }}</span>
                  <span v-if="item.last_seen">· {{ item.last_seen }}</span>
                </div>
              </div>
              <div class="flex shrink-0 items-center gap-2.5">
                <span class="font-mono text-xs font-bold text-slate-800 tabular-nums">{{ item.count }} 次</span>
                <button
                  type="button"
                  :disabled="blockingIP === item.ip"
                  class="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-red-50 px-2.5 py-1 text-[11px] font-medium text-red-700 transition hover:bg-red-600 hover:text-white disabled:opacity-50"
                  @click="blockIP(item.ip)"
                >
                  <Ban class="h-3 w-3" /> {{ blockingIP === item.ip ? '封禁中' : '封禁' }}
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Top Targeted SSH Users -->
        <div v-if="report.top_ssh_users?.length" class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs">
          <h3 class="mb-3 text-xs font-semibold text-slate-800">被猜解最多的 SSH 用户名</h3>
          <div class="flex flex-wrap gap-2">
            <span
              v-for="u in report.top_ssh_users"
              :key="u.key"
              class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-slate-50 px-3 py-1.5 font-mono text-xs text-slate-700"
            >
              <strong class="text-slate-900">{{ u.key }}</strong>
              <span class="text-[11px] text-slate-400">{{ u.count }}</span>
            </span>
          </div>
        </div>
      </div>

      <!-- Right: Web Scanners + Categories & Probed Paths -->
      <div class="space-y-5">
        <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white shadow-2xs">
          <div class="flex items-center justify-between border-b border-slate-100 px-5 py-3.5">
            <h3 class="text-sm font-semibold text-slate-900">Web / Caddy 恶意扫描源</h3>
            <span class="text-[11px] text-slate-400">自动识别 CF-Connecting-IP 真实源</span>
          </div>
          <div v-if="!report.top_web_scanners?.length" class="py-10 text-center text-xs text-slate-400">
            站点访问日志中未检测到恶意探测源
          </div>
          <div v-else class="divide-y divide-slate-100">
            <div
              v-for="item in report.top_web_scanners"
              :key="item.ip"
              class="flex items-center justify-between gap-3 px-5 py-3 hover:bg-slate-50/70"
            >
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <code class="font-mono text-xs font-semibold text-slate-900">{{ item.ip }}</code>
                  <span class="rounded-full bg-amber-50 px-2 py-0.5 text-[10px] font-medium text-amber-800">
                    {{ item.tag }}
                  </span>
                </div>
                <div v-if="item.targets?.length" class="mt-1 truncate font-mono text-[11px] text-slate-400" :title="item.targets.join(', ')">
                  {{ item.targets.join(' · ') }}
                </div>
              </div>
              <div class="flex shrink-0 items-center gap-2.5">
                <span class="font-mono text-xs font-bold text-slate-800 tabular-nums">{{ item.count }} 次</span>
                <button
                  type="button"
                  :disabled="blockingIP === item.ip"
                  class="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-red-50 px-2.5 py-1 text-[11px] font-medium text-red-700 transition hover:bg-red-600 hover:text-white disabled:opacity-50"
                  @click="blockIP(item.ip)"
                >
                  <Ban class="h-3 w-3" /> 封禁
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Attack Categories + Top Probed Paths -->
        <div
          v-if="report.web_categories?.length || report.top_web_paths?.length"
          class="rounded-2xl border border-slate-200/80 bg-white p-5 shadow-2xs"
        >
          <div v-if="report.web_categories?.length" class="mb-4">
            <h3 class="mb-2.5 text-xs font-semibold text-slate-800">Web 攻击类型分布</h3>
            <div class="space-y-2">
              <div v-for="c in report.web_categories" :key="c.key" class="flex items-center justify-between text-xs">
                <span class="text-slate-600">{{ c.label || c.key }}</span>
                <span class="font-mono font-semibold text-slate-900 tabular-nums">{{ c.count }} 次</span>
              </div>
            </div>
          </div>

          <div v-if="report.top_web_paths?.length" class="border-t border-slate-100 pt-4">
            <h3 class="mb-2.5 text-xs font-semibold text-slate-800">高频被扫描路径</h3>
            <div class="flex flex-wrap gap-1.5">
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
  </div>
</template>
