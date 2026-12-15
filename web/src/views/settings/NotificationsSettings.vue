<script setup lang="ts">
import { askConfirm } from '../../composables/confirm'
import { ref, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import {
  Bell,
  Activity,
  Save,
  Plus,
  Send,
  Pencil,
  Trash2,
  RefreshCw,
  CheckCircle2,
  AlertCircle,
  History,
} from 'lucide-vue-next'
import PageSkeleton from '../../components/PageSkeleton.vue'
import UiSwitch from '../../components/ui/UiSwitch.vue'
import UiNumberInput from '../../components/ui/UiNumberInput.vue'
import { apiFetch } from '../../api'

interface Webhook {
  id: number
  name: string
  provider: string
  url_masked: string
  has_secret: boolean
  chat_id?: string
  events: string[]
  enabled: boolean
  last_status: string
  last_error: string
  last_sent_at: number
}

interface Delivery {
  id: number
  webhook_id: number
  webhook_name: string
  event: string
  title: string
  status: string
  http_code: number
  duration_ms: number
  error: string
  created_at: number
}

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const webhooks = ref<Webhook[]>([])
const deliveries = ref<Delivery[]>([])
const loading = ref(false)
const ready = ref(false)
const testingId = ref(0)

const providerLabels: Record<string, string> = {
  generic: '通用 JSON',
  feishu: '飞书机器人',
  dingtalk: '钉钉机器人',
  wecom: '企业微信',
  slack: 'Slack',
  discord: 'Discord',
  telegram: 'Telegram Bot',
}

const eventLabels: Record<string, string> = {
  'backup.failed': '备份失败',
  'backup.success': '备份成功',
  'storage.error': '远程存储异常',
  'cron.failed': '计划任务失败',
  'deploy.failed': '部署失败',
  'system.disk_high': '磁盘告警',
  'system.mem_high': '内存告警',
  'container.down': '容器宕机',
  'cert.expiring': '证书到期',
  test: '测试通知',
}

const monCfg = ref({
  enabled: true,
  disk_threshold: 90,
  mem_threshold: 90,
  cert_warn_days: 14,
  watch_containers: true,
  cooldown_minutes: 30,
})
const monActiveAlerts = ref<{ key: string; title: string; message: string; time: number }[]>([])
const monLastCheck = ref(0)
const savingMon = ref(false)
const checkingMon = ref(false)

async function load() {
  loading.value = true
  try {
    const [res, monRes] = await Promise.all([
      apiFetch<{ webhooks: Webhook[]; deliveries: Delivery[] }>('/api/notifications/webhooks'),
      apiFetch<any>('/api/monitor/status').catch(() => null),
    ])
    webhooks.value = res.webhooks || []
    deliveries.value = res.deliveries || []
    if (monRes?.config) {
      monCfg.value = { ...monCfg.value, ...monRes.config }
      monActiveAlerts.value = monRes.active_alerts || []
      monLastCheck.value = Number(monRes.last_check_at || 0)
    }
  } catch (e: any) {
    emit('toast', e.message || '加载告警通道失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

async function sendTest(wh: Webhook) {
  testingId.value = wh.id
  try {
    const res = await apiFetch<{ ok: boolean; delivery: Delivery }>(`/api/notifications/webhooks/${wh.id}/test`, {
      method: 'POST',
    })
    emit('toast', `测试通知发送成功（HTTP ${res.delivery.http_code} · ${res.delivery.duration_ms}ms）`)
  } catch (e: any) {
    emit('toast', `测试发送失败：${e.message}`, 'err')
  } finally {
    testingId.value = 0
    await load()
  }
}

async function toggleEnabled(wh: Webhook) {
  try {
    await apiFetch(`/api/notifications/webhooks/${wh.id}/toggle`, { method: 'POST' })
    emit('toast', `${wh.name} 已${wh.enabled ? '暂停' : '启用'}`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function removeWebhook(wh: Webhook) {
  if (!await askConfirm(`确定删除通知通道「${wh.name}」吗？`)) return
  try {
    await apiFetch(`/api/notifications/webhooks/${wh.id}`, { method: 'DELETE' })
    emit('toast', `已删除通道「${wh.name}」`)
    await load()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function saveMonitorCfg() {
  savingMon.value = true
  try {
    const res = await apiFetch<any>('/api/monitor/config', {
      method: 'PUT',
      body: JSON.stringify(monCfg.value),
    })
    if (res?.config) monCfg.value = { ...monCfg.value, ...res.config }
    emit('toast', '宿主机资源与容器巡检配置已保存')
  } catch (e: any) {
    emit('toast', e.message || '保存监控配置失败', 'err')
  } finally {
    savingMon.value = false
  }
}

async function runMonitorNow() {
  checkingMon.value = true
  try {
    const res = await apiFetch<any>('/api/monitor/check', { method: 'POST' })
    monActiveAlerts.value = res?.active_alerts || []
    monLastCheck.value = Number(res?.last_check_at || 0)
    emit('toast', monActiveAlerts.value.length ? `巡检完成：发现 ${monActiveAlerts.value.length} 项异常告警` : '巡检完成：磁盘、内存、容器与证书均正常')
  } catch (e: any) {
    emit('toast', e.message || '立即巡检失败', 'err')
  } finally {
    checkingMon.value = false
  }
}

function fmtTime(ts: number) {
  if (!ts) return '从未发送'
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false })
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="list" :rows="3" />
  <div v-else class="space-y-6">
    <!-- Watchdog Monitor Card -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-2.5">
          <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-slate-900 text-white">
            <Activity class="h-4 w-4" />
          </div>
          <div>
            <h3 class="text-sm font-semibold text-slate-900">宿主机资源 / 容器宕机 / 证书到期自动巡检</h3>
            <p class="text-xs text-slate-500">
              每 60 秒后台低开销巡检，异常时通过下方已配置的 Webhook 通道自动推送（带冷却去重防刷屏）。
              <span v-if="monLastCheck" class="ml-1 font-mono text-[11px] text-slate-400">上次巡检：{{ fmtTime(monLastCheck) }}</span>
            </p>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <button
            :disabled="checkingMon"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
            @click="runMonitorNow"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': checkingMon }" /> 立即巡检
          </button>
          <button
            :disabled="savingMon"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="saveMonitorCfg"
          >
            <Save class="h-3.5 w-3.5" /> {{ savingMon ? '保存中...' : '保存阈值' }}
          </button>
        </div>
      </div>

      <div v-if="monActiveAlerts.length" class="mb-4 space-y-2 rounded-xl border border-amber-200 bg-amber-50 p-3.5">
        <div class="text-xs font-semibold text-amber-900">当前活跃告警（{{ monActiveAlerts.length }}）</div>
        <div v-for="a in monActiveAlerts" :key="a.key" class="rounded-lg bg-white/80 px-3 py-2 text-xs">
          <div class="font-medium text-red-700">{{ a.title }}</div>
          <div class="mt-0.5 text-[11px] text-slate-600">{{ a.message }}</div>
        </div>
      </div>

      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div
          class="flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-slate-200/80 bg-slate-50/50 px-4 py-3 transition hover:border-slate-300"
          @click="monCfg.enabled = !monCfg.enabled"
        >
          <div>
            <div class="text-xs font-semibold text-slate-800">启用自动巡检</div>
            <div class="mt-0.5 text-[11px] text-slate-500">每 60 秒低开销检测资源占用、容器与证书状态</div>
          </div>
          <UiSwitch v-model="monCfg.enabled" label="启用自动巡检" />
        </div>
        <div
          class="flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-slate-200/80 bg-slate-50/50 px-4 py-3 transition hover:border-slate-300"
          @click="monCfg.watch_containers = !monCfg.watch_containers"
        >
          <div>
            <div class="text-xs font-semibold text-slate-800">监控容器异常停止</div>
            <div class="mt-0.5 text-[11px] text-slate-500">自动忽略面板手动停机，仅告警非预期宕机</div>
          </div>
          <UiSwitch v-model="monCfg.watch_containers" label="监控容器异常停止" />
        </div>
      </div>

      <div class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <div class="rounded-xl border border-slate-200/80 bg-slate-50/40 p-3">
          <label class="mb-2 block text-[11px] font-medium text-slate-600">磁盘告警阈值</label>
          <UiNumberInput v-model="monCfg.disk_threshold" :min="50" :max="99" :step="1" unit="%" size="sm" />
        </div>
        <div class="rounded-xl border border-slate-200/80 bg-slate-50/40 p-3">
          <label class="mb-2 block text-[11px] font-medium text-slate-600">内存告警阈值</label>
          <UiNumberInput v-model="monCfg.mem_threshold" :min="50" :max="99" :step="1" unit="%" size="sm" />
        </div>
        <div class="rounded-xl border border-slate-200/80 bg-slate-50/40 p-3">
          <label class="mb-2 block text-[11px] font-medium text-slate-600">证书到期预警</label>
          <UiNumberInput v-model="monCfg.cert_warn_days" :min="1" :max="90" :step="1" unit="天" size="sm" />
        </div>
        <div class="rounded-xl border border-slate-200/80 bg-slate-50/40 p-3">
          <label class="mb-2 block text-[11px] font-medium text-slate-600">告警冷却去重</label>
          <UiNumberInput v-model="monCfg.cooldown_minutes" :min="1" :max="1440" :step="5" unit="分" size="sm" />
        </div>
      </div>
    </div>

    <!-- Channels Card -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-6 py-4">
        <div>
          <h3 class="text-sm font-semibold text-slate-900">告警与 Webhook 通知通道</h3>
          <p class="mt-0.5 text-xs text-slate-500">
            当数据库/站点备份失败、S3/WebDAV/SFTP 远程存储异常或计划任务出错时，自动推送告警到指定通道。
          </p>
        </div>
        <div class="flex items-center gap-2">
          <button
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
            @click="load"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
          </button>
          <button
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
            @click="router.push('/settings/notifications/new')"
          >
            <Plus class="h-4 w-4" /> 添加告警通道
          </button>
        </div>
      </div>

      <div v-if="webhooks.length === 0" class="py-12 text-center">
        <Bell class="mx-auto h-8 w-8 text-slate-300" />
        <p class="mt-3 text-sm font-medium text-slate-700">尚未配置告警 Webhook</p>
        <p class="mt-1 text-xs text-slate-500">支持通用 JSON（HMAC-SHA256）、飞书、钉钉、企业微信、Slack、Discord 与 Telegram Bot。</p>
        <button
          class="mt-4 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
          @click="router.push('/settings/notifications/new')"
        >
          <Plus class="h-4 w-4" /> 立即添加
        </button>
      </div>

      <div v-else class="divide-y divide-slate-100">
        <div
          v-for="wh in webhooks"
          :key="wh.id"
          class="flex flex-col justify-between gap-4 px-6 py-4 hover:bg-slate-50/70 sm:flex-row sm:items-center"
        >
          <div class="min-w-0 flex-1 space-y-1.5">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-sm font-semibold text-slate-900">{{ wh.name }}</span>
              <span class="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-700">
                {{ providerLabels[wh.provider] || wh.provider }}
              </span>
              <span
                class="rounded-full px-2 py-0.5 text-[10px] font-semibold"
                :class="wh.enabled ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-400'"
              >
                {{ wh.enabled ? '已启用' : '已暂停' }}
              </span>
              <span
                v-if="wh.last_status === 'ok'"
                class="inline-flex items-center gap-1 text-[11px] text-emerald-600"
              >
                <CheckCircle2 class="h-3 w-3" /> 最近送达正常
              </span>
              <span
                v-else-if="wh.last_status === 'fail'"
                class="inline-flex items-center gap-1 text-[11px] text-red-600"
              >
                <AlertCircle class="h-3 w-3" /> 最近投递失败
              </span>
            </div>

            <div class="truncate font-mono text-[11px] text-slate-500">{{ wh.url_masked }}</div>

            <div class="flex flex-wrap items-center gap-1.5 pt-0.5">
              <span
                v-for="ev in wh.events"
                :key="ev"
                class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-[10px] text-slate-600"
              >
                {{ eventLabels[ev] || ev }}
              </span>
            </div>

            <div v-if="wh.last_status === 'fail' && wh.last_error" class="rounded-lg bg-red-50 px-2.5 py-1.5 font-mono text-[11px] text-red-700">
              {{ wh.last_error }}
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <button
              :disabled="testingId === wh.id"
              class="inline-flex items-center gap-1 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50"
              @click="sendTest(wh)"
            >
              <Send class="h-3 w-3 text-blue-600" /> {{ testingId === wh.id ? '发送中...' : '发测试' }}
            </button>
            <button
              class="rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
              @click="toggleEnabled(wh)"
            >
              {{ wh.enabled ? '暂停' : '启用' }}
            </button>
            <button
              class="rounded-xl border border-slate-200 p-2 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
              title="编辑"
              @click="router.push(`/settings/notifications/${wh.id}/edit`)"
            >
              <Pencil class="h-3.5 w-3.5" />
            </button>
            <button
              class="rounded-xl border border-slate-200 p-2 text-slate-400 hover:bg-red-50 hover:text-red-600"
              title="删除"
              @click="removeWebhook(wh)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Recent Delivery Logs -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center gap-2 border-b border-slate-100 px-6 py-3.5">
        <History class="h-4 w-4 text-slate-500" />
        <h3 class="text-xs font-semibold text-slate-800">最近投递记录（保留最新 100 条）</h3>
      </div>

      <div v-if="deliveries.length === 0" class="py-10 text-center text-xs text-slate-400">
        暂无 Webhook 投递记录
      </div>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] font-semibold text-slate-500">
            <tr>
              <th class="px-5 py-2.5">时间</th>
              <th class="px-4 py-2.5">通道</th>
              <th class="px-4 py-2.5">事件 / 标题</th>
              <th class="px-4 py-2.5">状态</th>
              <th class="px-4 py-2.5">耗时</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="d in deliveries" :key="d.id" class="hover:bg-slate-50/60">
              <td class="whitespace-nowrap px-5 py-2.5 text-slate-500">{{ fmtTime(d.created_at) }}</td>
              <td class="whitespace-nowrap px-4 py-2.5 font-medium text-slate-800">{{ d.webhook_name }}</td>
              <td class="px-4 py-2.5">
                <span class="mr-1.5 rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-700">
                  {{ eventLabels[d.event] || d.event }}
                </span>
                <span class="text-slate-700">{{ d.title }}</span>
                <div v-if="d.error" class="mt-0.5 font-mono text-[10px] text-red-600">{{ d.error }}</div>
              </td>
              <td class="whitespace-nowrap px-4 py-2.5">
                <span
                  class="rounded-full px-2 py-0.5 text-[10px] font-semibold"
                  :class="d.status === 'ok' ? 'bg-emerald-50 text-emerald-700' : 'bg-red-50 text-red-700'"
                >
                  {{ d.status === 'ok' ? `HTTP ${d.http_code || 200}` : d.http_code ? `失败 (${d.http_code})` : '失败' }}
                </span>
              </td>
              <td class="whitespace-nowrap px-4 py-2.5 font-mono text-slate-500">{{ d.duration_ms }}ms</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
