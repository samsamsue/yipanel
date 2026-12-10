<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, watch, onUnmounted, nextTick, computed } from 'vue'
import { X, RotateCcw, Rocket, Webhook, Copy, Check, Clock } from 'lucide-vue-next'
import { apiFetch, apiUrl, type GitProject, type Deployment } from '../api'

const props = defineProps<{
  open: boolean
  project: GitProject | null
  initialDeployId?: number
  githubConnected?: boolean
  savedPublicUrl?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'toast', msg: string, kind?: 'ok' | 'err'): void
  (e: 'updated'): void
}>()

const deployments = ref<Deployment[]>([])
const selectedId = ref<number>(0)
const lines = ref<string[]>([])
const streaming = ref(false)
const showWebhook = ref(false)
const copiedKey = ref('')
const rollingBack = ref(false)
const installingHook = ref(false)
const publicUrlInput = ref('')
const logBox = ref<HTMLElement | null>(null)
let es: EventSource | null = null

const selectedDeploy = computed(() => deployments.value.find(d => d.id === selectedId.value) || null)
const webhookURL = computed(() => {
  if (!props.project) return ''
  const base = (publicUrlInput.value || window.location.origin).replace(/\/+$/, '')
  return `${base}/api/webhooks/git/${props.project.id}`
})

function disconnect() {
  if (es) {
    es.close()
    es = null
  }
  streaming.value = false
}

async function loadHistory(autoSelectId?: number) {
  if (!props.project) return
  try {
    const res = await apiFetch<{ deployments: Deployment[] }>(`/api/git/projects/${props.project.id}/deployments`)
    deployments.value = res.deployments || []
    const target = autoSelectId || selectedId.value || deployments.value[0]?.id || 0
    if (target) selectDeployment(target)
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

function selectDeployment(deployID: number) {
  disconnect()
  selectedId.value = deployID
  lines.value = []
  streaming.value = true

  es = new EventSource(apiUrl(`/api/deployments/${deployID}/logs/stream`))
  es.onmessage = async (ev) => {
    try {
      const l = JSON.parse(ev.data)
      lines.value.push(l)
      await nextTick()
      if (logBox.value) logBox.value.scrollTop = logBox.value.scrollHeight
    } catch {
      // ignore
    }
  }
  es.addEventListener('done', async (ev: any) => {
    disconnect()
    try {
      const fin = JSON.parse(ev.data) as Deployment
      const idx = deployments.value.findIndex(d => d.id === fin.id)
      if (idx >= 0) deployments.value[idx] = fin
    } catch {
      // ignore
    }
    emit('updated')
  })
  es.onerror = () => {
    disconnect()
  }
}

watch(() => [props.open, props.project?.id, props.initialDeployId], ([isOpen]) => {
  if (isOpen && props.project) {
    showWebhook.value = false
    publicUrlInput.value = props.savedPublicUrl || (!window.location.hostname.match(/^(127\.0\.0\.1|localhost)$/) ? window.location.origin : '')
    selectedId.value = props.initialDeployId || 0
    loadHistory(props.initialDeployId)
  } else {
    disconnect()
  }
})

onUnmounted(disconnect)

async function triggerNow() {
  if (!props.project) return
  try {
    const res = await apiFetch<{ deployment: Deployment }>(`/api/git/projects/${props.project.id}/deploy`, { method: 'POST' })
    emit('toast', `已触发部署 #${res.deployment.id}`)
    await loadHistory(res.deployment.id)
    emit('updated')
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function rollbackTo(dep: Deployment) {
  if (!await askConfirm(`确定立即回滚到部署 #${dep.id} (${dep.commit_sha || '版本'}) 吗？无需重新编译，毫秒级切流。`)) return
  rollingBack.value = true
  try {
    const res = await apiFetch<{ deployment: Deployment }>(`/api/deployments/${dep.id}/rollback`, { method: 'POST' })
    emit('toast', `已回滚至 #${dep.id}`)
    await loadHistory(res.deployment.id)
    emit('updated')
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    rollingBack.value = false
  }
}

async function copyText(key: string, val: string) {
  await navigator.clipboard.writeText(val)
  copiedKey.value = key
  setTimeout(() => { copiedKey.value = '' }, 1800)
}

async function autoInstallWebhook() {
  if (!props.project) return
  installingHook.value = true
  try {
    const res = await apiFetch<{ message: string }>(`/api/git/projects/${props.project.id}/install-webhook`, {
      method: 'POST',
      body: JSON.stringify({ public_url: publicUrlInput.value.trim() }),
    })
    emit('toast', res.message || '已自动安装 Webhook')
  } catch (e: any) {
    emit('toast', e.message || '自动安装 Webhook 失败', 'err')
  } finally {
    installingHook.value = false
  }
}

function fmtDuration(ms: number) {
  if (!ms) return '-'
  if (ms < 1000) return `${ms}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

function fmtTime(ts: number) {
  return new Date(ts * 1000).toLocaleString('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })
}
</script>

<template>
  <div v-if="open && project" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-[1px]" @click.self="emit('close')">
    <div class="flex h-[85vh] w-full max-w-6xl flex-col overflow-hidden rounded-2xl bg-white shadow-2xl">
      <!-- Header -->
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 px-5 py-3.5">
        <div>
          <h3 class="text-sm font-semibold text-slate-900">{{ project.name }} · 部署历史与实时构建日志</h3>
          <p class="font-mono text-[11px] text-slate-500">{{ project.repo_url }} @ {{ project.branch }}</p>
        </div>
        <div class="flex items-center gap-2">
          <button
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
            @click="showWebhook = !showWebhook"
          >
            <Webhook class="h-3.5 w-3.5" /> GitHub Webhook 配置
          </button>
          <button
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800"
            @click="triggerNow"
          >
            <Rocket class="h-3.5 w-3.5" /> 立即重新部署
          </button>
          <button class="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700" @click="emit('close')">
            <X class="h-4 w-4" />
          </button>
        </div>
      </div>

      <!-- Webhook Helper Collapsible -->
      <div v-if="showWebhook" class="space-y-2.5 border-b border-slate-200 bg-slate-50 px-5 py-3.5 text-xs">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="font-semibold text-slate-800">GitHub Push 自动部署 Webhook（Content type 选 <code class="font-mono">application/json</code>）</div>
          <div v-if="githubConnected" class="flex items-center gap-2">
            <input
              v-model="publicUrlInput"
              placeholder="面板公网地址如 https://panel.domain.com"
              class="w-64 rounded-lg border border-slate-200 bg-white px-2.5 py-1 font-mono text-[11px]"
            />
            <button
              :disabled="installingHook"
              class="rounded-lg bg-slate-900 px-3 py-1 text-[11px] font-medium text-white hover:bg-slate-800 disabled:opacity-50"
              @click="autoInstallWebhook"
            >
              {{ installingHook ? '安装中...' : '一键自动安装到 GitHub' }}
            </button>
          </div>
        </div>
        <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <div class="flex items-center justify-between rounded-lg border border-slate-200 bg-white px-3 py-2">
            <div class="min-w-0">
              <div class="text-[10px] text-slate-400">Payload URL</div>
              <div class="truncate font-mono text-slate-800">{{ webhookURL }}</div>
            </div>
            <button class="ml-2 rounded p-1 text-slate-500 hover:bg-slate-100" @click="copyText('url', webhookURL)">
              <Check v-if="copiedKey === 'url'" class="h-3.5 w-3.5 text-emerald-600" />
              <Copy v-else class="h-3.5 w-3.5" />
            </button>
          </div>
          <div class="flex items-center justify-between rounded-lg border border-slate-200 bg-white px-3 py-2">
            <div class="min-w-0">
              <div class="text-[10px] text-slate-400">Secret (HMAC-SHA256)</div>
              <div class="truncate font-mono text-slate-800">{{ project.webhook_secret }}</div>
            </div>
            <button class="ml-2 rounded p-1 text-slate-500 hover:bg-slate-100" @click="copyText('sec', project.webhook_secret)">
              <Check v-if="copiedKey === 'sec'" class="h-3.5 w-3.5 text-emerald-600" />
              <Copy v-else class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>

      <!-- Split Body: History list + Live terminal -->
      <div class="flex min-h-0 flex-1 flex-col md:flex-row">
        <!-- Left: Deployment History -->
        <div class="w-full shrink-0 overflow-y-auto border-b border-slate-200 bg-slate-50/40 md:w-80 md:border-r md:border-b-0">
          <div v-if="deployments.length === 0" class="p-8 text-center text-xs text-slate-400">
            尚无部署记录，点击右上角“立即重新部署”
          </div>
          <div v-else class="divide-y divide-slate-100">
            <div
              v-for="d in deployments"
              :key="d.id"
              class="cursor-pointer px-4 py-3 transition hover:bg-white"
              :class="selectedId === d.id ? 'bg-white ring-1 ring-inset ring-slate-900/10' : ''"
              @click="selectDeployment(d.id)"
            >
              <div class="flex items-center justify-between">
                <div class="flex items-center gap-2">
                  <span
                    class="h-2 w-2 rounded-full"
                    :class="{
                      'bg-emerald-500': d.status === 'ready',
                      'animate-pulse bg-amber-400': d.status === 'building' || d.status === 'queued',
                      'bg-red-500': d.status === 'failed',
                    }"
                  />
                  <span class="font-mono text-xs font-semibold text-slate-900">#{{ d.id }}</span>
                  <span v-if="d.commit_sha" class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-700">{{ d.commit_sha }}</span>
                  <span v-if="d.id === project.active_deploy_id" class="rounded bg-emerald-50 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700">当前线上</span>
                </div>
                <span class="text-[10px] text-slate-400">{{ d.trigger }}</span>
              </div>

              <div class="mt-1 truncate text-xs text-slate-600">{{ d.commit_msg || (d.status === 'building' ? '构建中...' : '手动触发') }}</div>

              <div class="mt-1.5 flex items-center justify-between text-[11px] text-slate-400">
                <span class="inline-flex items-center gap-1"><Clock class="h-3 w-3" /> {{ fmtTime(d.created_at) }} · {{ fmtDuration(d.duration_ms) }}</span>
                <button
                  v-if="d.status === 'ready' && d.id !== project.active_deploy_id && d.release_path"
                  :disabled="rollingBack"
                  class="inline-flex items-center gap-1 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-700 hover:bg-slate-900 hover:text-white"
                  @click.stop="rollbackTo(d)"
                >
                  <RotateCcw class="h-2.5 w-2.5" /> 回滚
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Right: Build Terminal -->
        <div class="flex min-h-0 flex-1 flex-col bg-slate-950 text-slate-100">
          <div class="flex items-center justify-between border-b border-slate-800 px-4 py-2 text-xs">
            <div class="flex items-center gap-2">
              <span class="h-2 w-2 rounded-full" :class="streaming ? 'animate-pulse bg-emerald-400' : 'bg-slate-600'" />
              <span class="font-mono text-slate-300">
                {{ selectedDeploy ? `Build Log #${selectedDeploy.id} (${selectedDeploy.status})` : 'Build Console' }}
              </span>
              <span v-if="selectedDeploy?.detected_type" class="rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-sky-300">
                {{ selectedDeploy.detected_type }}
              </span>
            </div>
            <span v-if="selectedDeploy?.error_msg" class="truncate text-red-400">{{ selectedDeploy.error_msg }}</span>
          </div>

          <div ref="logBox" class="flex-1 overflow-y-auto p-4 font-mono text-[11.5px] leading-relaxed">
            <div v-if="lines.length === 0" class="py-12 text-center text-slate-500">
              {{ selectedId ? '等待构建日志输出...' : '请选择左侧一次部署查看构建日志' }}
            </div>
            <div
              v-for="(l, idx) in lines"
              :key="idx"
              class="break-all py-0.5"
              :class="{
                'text-red-400': l.includes('❌') || l.toLowerCase().includes('error'),
                'text-emerald-300': l.includes('✅') || l.includes('🎉'),
                'text-sky-300': l.includes('📥') || l.includes('🐳') || l.includes('🔍') || l.includes('🚀'),
                'text-slate-200': !l.includes('❌') && !l.includes('✅') && !l.includes('🎉') && !l.includes('📥') && !l.includes('🐳'),
              }"
            >
              {{ l }}
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
