<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { askConfirm } from '../composables/confirm'
import { Shield, RefreshCw, Plus, Trash2, Globe, Lock, AlertCircle, Power, Copy, ShieldCheck, Ban, ShieldAlert, ArrowRight } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import UiSelect from '../components/ui/UiSelect.vue'
import { apiFetch } from '../api'

const router = useRouter()
const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

const ready = ref(false)
const loading = ref(false)
const toggling = ref(false)
const quickBusy = ref('')
const data = ref<{
  backend: string
  active: boolean
  message?: string
  rules: { id: string; to: string; action: string; from: string; comment?: string }[]
  blocked_ips?: { ip: string; rule_id?: string; comment?: string; backend?: string }[]
  listening_ports: { port: number; proto: string; bind: string; process: string; exposed: boolean; label?: string }[]
}>({
  backend: 'none',
  active: false,
  rules: [],
  blocked_ips: [],
  listening_ports: [],
})

const ruleForm = ref({ port: '', proto: 'tcp', action: 'allow', comment: '' })
const adding = ref(false)
const deletingId = ref('')
const ufwInstallCmd = 'apt update && apt install -y ufw'

async function load() {
  loading.value = true
  try {
    data.value = await apiFetch('/api/firewall')
  } catch (e: any) {
    emit('toast', e.message || '加载防火墙状态失败', 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

onMounted(load)

async function toggleFirewall() {
  const enable = !data.value.active
  const ok = await askConfirm({
    title: enable ? '启用宿主机防火墙' : '停用宿主机防火墙',
    message: enable
      ? '启用 UFW 前，系统会自动放行 SSH (22)、Caddy (80/443)、YiPanel 面板端口及 Docker 容器回源网段 (172.16.0.0/12)。\n\n如果服务器上还有其他需要公网访问的业务端口，请先在下方列表点击「放行」后再启用，避免误阻断。确定立即启用吗？'
      : '停用防火墙后宿主机将不再拦截入站端口流量。确定停用吗？',
    confirmText: enable ? '确认启用' : '确认停用',
    danger: !enable,
  })
  if (!ok) return
  toggling.value = true
  try {
    data.value = await apiFetch('/api/firewall/toggle', {
      method: 'POST',
      body: JSON.stringify({ enabled: enable }),
    })
    emit('toast', enable ? '防火墙已安全启用（核心端口与 Docker 回源已自动放行）' : '防火墙已停用')
  } catch (e: any) {
    emit('toast', e.message || '切换防火墙状态失败', 'err')
  } finally {
    toggling.value = false
  }
}

async function addRule() {
  if (!ruleForm.value.port.trim()) return
  adding.value = true
  try {
    data.value = await apiFetch('/api/firewall/rules', {
      method: 'POST',
      body: JSON.stringify(ruleForm.value),
    })
    ruleForm.value = { port: '', proto: 'tcp', action: 'allow', comment: '' }
    emit('toast', '防火墙规则已添加')
  } catch (e: any) {
    emit('toast', e.message || '添加规则失败', 'err')
  } finally {
    adding.value = false
  }
}

async function quickRule(port: number, proto: string, action: 'allow' | 'deny', label?: string) {
  const key = `${action}-${port}-${proto}`
  if (action === 'deny') {
    const ok = await askConfirm({
      title: `封禁端口 ${port}/${proto}`,
      message: `确定添加入站封禁规则（DENY ${port}/${proto}）吗？`,
      confirmText: '确认封禁',
      danger: true,
    })
    if (!ok) return
  }
  quickBusy.value = key
  try {
    data.value = await apiFetch('/api/firewall/rules', {
      method: 'POST',
      body: JSON.stringify({
        port: String(port),
        proto,
        action,
        comment: (label || '').replace(/["'\r\n]/g, '').slice(0, 32),
      }),
    })
    emit('toast', `已${action === 'allow' ? '放行' : '封禁'}端口 ${port}/${proto}`)
  } catch (e: any) {
    emit('toast', e.message || '操作失败', 'err')
  } finally {
    quickBusy.value = ''
  }
}

async function delRule(id: string) {
  if (!await askConfirm(`确定删除防火墙规则 #${id} 吗？`)) return
  deletingId.value = id
  try {
    data.value = await apiFetch(`/api/firewall/rules/${encodeURIComponent(id)}`, { method: 'DELETE' })
    emit('toast', '防火墙规则已删除')
  } catch (e: any) {
    emit('toast', e.message || '删除规则失败', 'err')
  } finally {
    deletingId.value = ''
  }
}

function copyInstallCmd() {
  navigator.clipboard?.writeText(ufwInstallCmd).then(
    () => emit('toast', '已复制 UFW 安装命令'),
    () => emit('toast', '复制失败，请手动复制', 'err'),
  )
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="table" :rows="6" />
  <div v-else class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200/80 bg-white p-5">
      <div class="flex items-center gap-3">
        <div
          class="flex h-10 w-10 items-center justify-center rounded-xl"
          :class="data.active ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-600'"
        >
          <Shield class="h-5 w-5" />
        </div>
        <div>
          <div class="flex flex-wrap items-center gap-2 text-sm font-semibold text-slate-900">
            <span>宿主机防火墙</span>
            <span class="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-[11px] uppercase text-slate-600">
              {{ data.backend }}
            </span>
            <span
              class="rounded-full px-2 py-0.5 text-[11px] font-medium"
              :class="data.active ? 'bg-emerald-50 text-emerald-700' : 'bg-amber-50 text-amber-700'"
            >
              {{ data.active ? '已启用' : '未启用 / 仅监听视图' }}
            </span>
          </div>
          <p class="mt-0.5 text-xs text-slate-500">
            {{ data.message || '内置防锁死保护：禁止封禁 SSH (22) 与面板端口，启用时自动放行 80/443 及 Docker 容器回源网段。' }}
          </p>
        </div>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          v-if="data.backend !== 'none'"
          :disabled="toggling"
          class="inline-flex items-center gap-1.5 rounded-xl px-3.5 py-2 text-xs font-medium transition disabled:opacity-50"
          :class="data.active ? 'border border-amber-200 bg-amber-50 text-amber-800 hover:bg-amber-100' : 'bg-emerald-600 text-white hover:bg-emerald-700'"
          @click="toggleFirewall"
        >
          <Power class="h-3.5 w-3.5" />
          {{ toggling ? '切换中...' : data.active ? '停用防火墙' : '启用防火墙' }}
        </button>
        <button
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
          @click="load"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新检测
        </button>
      </div>
    </div>

    <!-- Install hint when UFW/firewalld not installed -->
    <div v-if="data.backend === 'none'" class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-200/80 bg-slate-50 px-5 py-4">
      <div class="text-xs text-slate-600">
        <div class="font-semibold text-slate-900">在宿主机安装 UFW 后即可在此直接增删入站端口规则</div>
        <code class="mt-1 inline-block rounded-lg bg-white px-2.5 py-1 font-mono text-[11px] text-slate-800 border border-slate-200">{{ ufwInstallCmd }}</code>
      </div>
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
        @click="copyInstallCmd"
      >
        <Copy class="h-3.5 w-3.5" /> 复制安装命令
      </button>
    </div>

    <!-- Firewall Rules -->
    <div v-if="data.backend !== 'none'" class="rounded-2xl border border-slate-200/80 bg-white p-5">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <h3 class="text-sm font-semibold text-slate-900">防火墙端口与入站规则（{{ data.rules.length }}）</h3>
        <button
          v-if="(data.blocked_ips?.length || 0) > 0"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border border-red-200/80 bg-red-50/70 px-3 py-1 text-xs font-medium text-red-700 transition hover:bg-red-100"
          @click="router.push({ path: '/security/threats', query: { tab: 'blocked' } })"
        >
          <ShieldAlert class="h-3.5 w-3.5" />
          已封禁恶意 IP ({{ data.blocked_ips?.length }}) · 前往黑名单管理
          <ArrowRight class="h-3 w-3" />
        </button>
      </div>

      <form class="mb-4 flex flex-wrap items-center gap-2 rounded-xl bg-slate-50 p-3" @submit.prevent="addRule">
        <input
          v-model="ruleForm.port"
          required
          placeholder="端口或范围（如 443 或 8000:8100）"
          class="w-52 rounded-xl border border-slate-200 bg-white px-3 py-1.5 font-mono text-xs focus:border-slate-900 focus:outline-none"
        />
        <div class="w-32">
          <UiSelect
            v-model="ruleForm.proto"
            size="sm"
            :options="[
              { value: 'tcp', label: 'TCP' },
              { value: 'udp', label: 'UDP' },
              { value: 'any', label: 'TCP + UDP' },
            ]"
          />
        </div>
        <div class="w-36">
          <UiSelect
            v-model="ruleForm.action"
            size="sm"
            :options="[
              { value: 'allow', label: '放行 (ALLOW)' },
              { value: 'deny', label: '封禁 (DENY)' },
            ]"
          />
        </div>
        <input
          v-model="ruleForm.comment"
          placeholder="备注（可选）"
          class="w-40 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs focus:border-slate-900 focus:outline-none"
        />
        <button
          type="submit"
          :disabled="adding"
          class="inline-flex items-center gap-1 rounded-xl bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
        >
          <Plus class="h-3.5 w-3.5" /> {{ adding ? '应用中...' : '添加规则' }}
        </button>
      </form>

      <div v-if="!data.rules.length" class="py-6 text-center text-xs text-slate-400">
        {{ data.active ? '暂无自定义入站规则' : '防火墙尚未启用；可先在下表快捷放行所需端口，核对无误后再点击上方「启用防火墙」' }}
      </div>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-100 text-[11px] text-slate-500">
            <tr>
              <th class="px-3 py-2">#</th>
              <th class="px-3 py-2">目标端口</th>
              <th class="px-3 py-2">动作</th>
              <th class="px-3 py-2">来源</th>
              <th class="px-3 py-2">备注</th>
              <th class="px-3 py-2 text-right">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="r in data.rules" :key="r.id">
              <td class="px-3 py-2.5 font-mono text-slate-400">{{ r.id }}</td>
              <td class="px-3 py-2.5 font-mono font-medium text-slate-900">{{ r.to }}</td>
              <td class="px-3 py-2.5">
                <span
                  class="rounded-md px-2 py-0.5 text-[11px] font-medium"
                  :class="r.action === 'allow' ? 'bg-emerald-50 text-emerald-700' : 'bg-red-50 text-red-700'"
                >
                  {{ r.action === 'allow' ? '放行' : '拒绝' }}
                </span>
              </td>
              <td class="px-3 py-2.5 font-mono text-slate-600">{{ r.from }}</td>
              <td class="px-3 py-2.5 text-slate-500">{{ r.comment || '-' }}</td>
              <td class="px-3 py-2.5 text-right">
                <button
                  :disabled="deletingId === r.id"
                  class="inline-flex items-center gap-1 rounded-lg border border-red-200 px-2 py-1 text-[11px] text-red-600 hover:bg-red-50"
                  @click="delRule(r.id)"
                >
                  <Trash2 class="h-3 w-3" /> 删除
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Real-time Listening Ports with 1-Click Allow / Deny -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="border-b border-slate-100 px-5 py-4">
        <h3 class="text-sm font-semibold text-slate-900">宿主机实时监听端口（{{ data.listening_ports.length }}）</h3>
        <p class="mt-0.5 text-xs text-slate-500">自动识别公网监听与仅本机回环监听，并关联 YiPanel 站点自定义反代端口。</p>
      </div>

      <div v-if="!data.listening_ports.length" class="flex items-center justify-center gap-2 py-10 text-xs text-slate-400">
        <AlertCircle class="h-4 w-4" /> 未读取到监听端口信息
      </div>
      <div v-else class="overflow-x-auto">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-100 bg-slate-50/70 text-[11px] text-slate-500">
            <tr>
              <th class="px-5 py-3">端口</th>
              <th class="px-4 py-3">协议</th>
              <th class="px-4 py-3">监听地址</th>
              <th class="px-4 py-3">暴露范围</th>
              <th class="px-4 py-3">进程</th>
              <th class="px-4 py-3">YiPanel 业务标注</th>
              <th v-if="data.backend !== 'none'" class="px-4 py-3 text-right">快捷规则</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-for="p in data.listening_ports" :key="`${p.proto}-${p.port}-${p.bind}`" class="hover:bg-slate-50/50">
              <td class="px-5 py-3 font-mono font-semibold text-slate-900 tabular-nums">{{ p.port }}</td>
              <td class="px-4 py-3 font-mono uppercase text-slate-500">{{ p.proto }}</td>
              <td class="px-4 py-3 font-mono text-slate-600">{{ p.bind }}</td>
              <td class="px-4 py-3">
                <span
                  class="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium"
                  :class="p.exposed ? 'bg-amber-50 text-amber-800' : 'bg-emerald-50 text-emerald-700'"
                >
                  <Globe v-if="p.exposed" class="h-3 w-3" />
                  <Lock v-else class="h-3 w-3" />
                  {{ p.exposed ? '对外监听' : '仅本机回环' }}
                </span>
              </td>
              <td class="px-4 py-3 font-mono text-slate-600">{{ p.process || '-' }}</td>
              <td class="px-4 py-3">
                <span v-if="p.label" class="rounded-md bg-indigo-50 px-2 py-0.5 text-[11px] font-medium text-indigo-700">
                  {{ p.label }}
                </span>
                <span v-else class="text-slate-400">-</span>
              </td>
              <td v-if="data.backend !== 'none'" class="px-4 py-3 text-right">
                <div v-if="p.exposed" class="inline-flex items-center gap-1.5">
                  <button
                    :disabled="quickBusy === `allow-${p.port}-${p.proto}`"
                    class="inline-flex items-center gap-1 rounded-lg border border-emerald-200 bg-emerald-50/60 px-2 py-1 text-[11px] font-medium text-emerald-700 hover:bg-emerald-100 disabled:opacity-50"
                    @click="quickRule(p.port, p.proto, 'allow', p.label || p.process)"
                  >
                    <ShieldCheck class="h-3 w-3" /> 放行
                  </button>
                  <button
                    v-if="p.port !== 22"
                    :disabled="quickBusy === `deny-${p.port}-${p.proto}`"
                    class="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-white px-2 py-1 text-[11px] font-medium text-red-600 hover:bg-red-50 disabled:opacity-50"
                    @click="quickRule(p.port, p.proto, 'deny', p.label || p.process)"
                  >
                    <Ban class="h-3 w-3" /> 封禁
                  </button>
                </div>
                <span v-else class="text-[11px] text-slate-400">仅本机</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
  </div>
</template>
