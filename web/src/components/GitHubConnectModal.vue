<script setup lang="ts">
import { ref, watch, onUnmounted } from 'vue'
import { X, ExternalLink, Copy, Check, Loader2, KeyRound, ShieldCheck, ChevronDown } from 'lucide-vue-next'
import { apiFetch, type GitHubUser } from '../api'

const props = defineProps<{
  open: boolean
  savedClientId: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'connected', user: GitHubUser): void
}>()

const mode = ref<'device' | 'pat'>('device')
const clientId = ref('')
const patToken = ref('')
const showGuide = ref(false)
const busy = ref(false)
const errMsg = ref('')

// Device flow active state
const deviceCode = ref('')
const userCode = ref('')
const verifyURI = ref('https://github.com/login/device')
const polling = ref(false)
const copied = ref(false)
let pollTimer: any = null
let pollIntervalMs = 5000

function stopPolling() {
  if (pollTimer) {
    clearTimeout(pollTimer)
    pollTimer = null
  }
  polling.value = false
}

watch(() => props.open, (isOpen) => {
  if (isOpen) {
    clientId.value = props.savedClientId || ''
    patToken.value = ''
    errMsg.value = ''
    deviceCode.value = ''
    userCode.value = ''
    showGuide.value = !props.savedClientId
    stopPolling()
  } else {
    stopPolling()
  }
})

onUnmounted(stopPolling)

async function startDeviceFlow() {
  busy.value = true
  errMsg.value = ''
  try {
    const res = await apiFetch<{
      device_code: string
      user_code: string
      verification_uri: string
      interval: number
    }>('/api/github/device/start', {
      method: 'POST',
      body: JSON.stringify({ client_id: clientId.value.trim() }),
    })
    deviceCode.value = res.device_code
    userCode.value = res.user_code
    verifyURI.value = res.verification_uri || 'https://github.com/login/device'
    pollIntervalMs = Math.max(5, res.interval || 5) * 1000
    polling.value = true
    schedulePoll()
  } catch (e: any) {
    errMsg.value = e.message || '启动 Device Flow 失败'
  } finally {
    busy.value = false
  }
}

function schedulePoll() {
  if (!polling.value || !deviceCode.value) return
  pollTimer = setTimeout(async () => {
    try {
      const res = await apiFetch<{
        status: string
        user?: GitHubUser
        interval?: number
        error_description?: string
      }>('/api/github/device/poll', {
        method: 'POST',
        body: JSON.stringify({ device_code: deviceCode.value }),
      })
      if (res.status === 'authorized' && res.user) {
        stopPolling()
        emit('connected', res.user)
        emit('close')
        return
      }
      if (res.status === 'slow_down' && res.interval) {
        pollIntervalMs = (res.interval + 1) * 1000
      } else if (res.status === 'expired' || res.status === 'denied') {
        stopPolling()
        errMsg.value = res.error_description || '授权已取消或超时，请重试'
        deviceCode.value = ''
        userCode.value = ''
        return
      }
      schedulePoll()
    } catch (e: any) {
      stopPolling()
      errMsg.value = e.message || '轮询授权失败'
    }
  }, pollIntervalMs)
}

async function copyAndOpen() {
  if (userCode.value) {
    try { await navigator.clipboard.writeText(userCode.value) } catch {}
    copied.value = true
    setTimeout(() => { copied.value = false }, 2000)
  }
  window.open(verifyURI.value, '_blank', 'noopener')
}

async function connectWithPAT() {
  busy.value = true
  errMsg.value = ''
  try {
    const res = await apiFetch<{ user: GitHubUser }>('/api/github/connect-token', {
      method: 'POST',
      body: JSON.stringify({ token: patToken.value.trim() }),
    })
    emit('connected', res.user)
    emit('close')
  } catch (e: any) {
    errMsg.value = e.message || 'Token 验证失败'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="open" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-[1px]" @click.self="emit('close')">
    <div class="w-full max-w-lg overflow-hidden rounded-2xl bg-white shadow-2xl">
      <!-- Header -->
      <div class="flex items-center justify-between border-b border-slate-200 px-6 py-4">
        <div>
          <h3 class="text-sm font-semibold text-slate-900">授权连接 GitHub 账号</h3>
          <p class="text-[11px] text-slate-500">授权后可直接搜索勾选公开/私有仓库、拉取分支列表并自动安装 Webhook</p>
        </div>
        <button class="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700" @click="emit('close')">
          <X class="h-4 w-4" />
        </button>
      </div>

      <!-- Tabs -->
      <div class="flex gap-1 border-b border-slate-200 bg-slate-50/70 px-6 pt-2">
        <button
          class="border-b-2 px-3 py-2 text-xs font-medium transition"
          :class="mode === 'device' ? 'border-slate-900 text-slate-900' : 'border-transparent text-slate-500 hover:text-slate-800'"
          @click="mode = 'device'; errMsg = ''"
        >
          OAuth 设备流授权（推荐，免回调域名）
        </button>
        <button
          class="border-b-2 px-3 py-2 text-xs font-medium transition"
          :class="mode === 'pat' ? 'border-slate-900 text-slate-900' : 'border-transparent text-slate-500 hover:text-slate-800'"
          @click="mode = 'pat'; errMsg = ''; stopPolling()"
        >
          直接粘贴 Token (PAT)
        </button>
      </div>

      <div class="space-y-4 p-6">
        <div v-if="errMsg" class="rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700">
          {{ errMsg }}
        </div>

        <!-- MODE 1: DEVICE FLOW -->
        <template v-if="mode === 'device'">
          <!-- Step A: Enter Client ID -->
          <div v-if="!userCode" class="space-y-3.5">
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">GitHub OAuth App Client ID（仅需填一次，自动记住）</label>
              <input
                v-model="clientId"
                placeholder="Ov23liXXXXXXXXXXXXXX"
                class="w-full rounded-xl border border-slate-200 px-3.5 py-2.5 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>

            <!-- 3-step helper -->
            <div class="rounded-xl border border-slate-200 bg-slate-50/80">
              <button
                type="button"
                class="flex w-full items-center justify-between px-3.5 py-2.5 text-xs font-medium text-slate-700"
                @click="showGuide = !showGuide"
              >
                <span>如何 30 秒免费拿到自己的 Client ID？（无需公网域名与 Secret）</span>
                <ChevronDown class="h-4 w-4 transition" :class="{ 'rotate-180': showGuide }" />
              </button>
              <ol v-if="showGuide" class="list-decimal space-y-1.5 border-t border-slate-200/80 px-7 py-3 text-[11px] leading-relaxed text-slate-600">
                <li>
                  打开
                  <a href="https://github.com/settings/applications/new" target="_blank" rel="noopener" class="inline-flex items-center gap-0.5 font-medium text-slate-900 underline">
                    GitHub 新建 OAuth App <ExternalLink class="h-3 w-3" />
                  </a>
                </li>
                <li>名称填 <code class="rounded bg-white px-1">YiPanel</code>，Homepage URL 与 Callback URL 均随便填 <code class="rounded bg-white px-1">http://127.0.0.1</code>，点击 Register。</li>
                <li>在详情页勾选 <strong>Enable Device Flow</strong> 并保存，复制顶部的 <strong>Client ID</strong> 粘贴到上方即可！</li>
              </ol>
            </div>

            <button
              :disabled="busy || !clientId.trim()"
              class="w-full rounded-xl bg-slate-900 py-2.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
              @click="startDeviceFlow"
            >
              {{ busy ? '正在向 GitHub 请求授权码...' : '获取 8 位授权码并连接 GitHub' }}
            </button>
          </div>

          <!-- Step B: Show 8-char code & auto-poll -->
          <div v-else class="space-y-4 text-center">
            <div class="rounded-2xl border border-slate-200 bg-slate-50 px-6 py-5">
              <div class="text-xs text-slate-500">你的 GitHub 设备授权码</div>
              <div class="mt-2 select-all font-mono text-3xl font-bold tracking-[0.2em] text-slate-900">{{ userCode }}</div>
              <button
                class="mt-4 inline-flex items-center gap-2 rounded-xl bg-slate-900 px-5 py-2.5 text-xs font-medium text-white hover:bg-slate-800"
                @click="copyAndOpen"
              >
                <Check v-if="copied" class="h-4 w-4 text-emerald-400" />
                <Copy v-else class="h-4 w-4" />
                {{ copied ? '已复制！正在打开 GitHub...' : '复制验证码并前往 GitHub 授权' }}
                <ExternalLink class="h-3.5 w-3.5 opacity-75" />
              </button>
            </div>

            <div class="flex items-center justify-center gap-2 text-xs text-slate-600">
              <Loader2 class="h-4 w-4 animate-spin text-slate-900" />
              <span>等待你在 GitHub 页面粘贴验证码并点击 <strong>Authorize</strong>（完成后自动连接）...</span>
            </div>
          </div>
        </template>

        <!-- MODE 2: PAT -->
        <template v-else>
          <div class="space-y-3.5">
            <div>
              <label class="mb-1 flex items-center gap-1 text-xs font-medium text-slate-700">
                <KeyRound class="h-3.5 w-3.5" /> GitHub Personal Access Token (classic)
              </label>
              <input
                v-model="patToken"
                type="password"
                placeholder="ghp_xxxxxxxxxxxxxxxxxxxx"
                class="w-full rounded-xl border border-slate-200 px-3.5 py-2.5 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
              <p class="mt-1.5 text-[11px] text-slate-500">
                前往
                <a href="https://github.com/settings/tokens/new?scopes=repo,admin:repo_hook,read:user&description=YiPanel" target="_blank" rel="noopener" class="font-medium text-slate-900 underline">
                  GitHub 生成 Token
                </a>
                （已预选 <code class="font-mono">repo</code> + <code class="font-mono">admin:repo_hook</code> 权限）。
              </p>
            </div>
            <button
              :disabled="busy || !patToken.trim()"
              class="w-full rounded-xl bg-slate-900 py-2.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
              @click="connectWithPAT"
            >
              {{ busy ? '正在校验 Token...' : '验证并连接 GitHub' }}
            </button>
          </div>
        </template>

        <div class="flex items-center justify-center gap-1.5 pt-1 text-[11px] text-slate-400">
          <ShieldCheck class="h-3.5 w-3.5" /> 授权 Token 仅存储在你本机 SQLite 中，不经过任何第三方中转服务器
        </div>
      </div>
    </div>
  </div>
</template>
