<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { Shield, KeyRound, Save, Globe, Smartphone, Copy, CheckCircle2, ShieldOff } from 'lucide-vue-next'
import QRCode from 'qrcode'
import PageSkeleton from '../../components/PageSkeleton.vue'
import { apiFetch } from '../../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

const ready = ref(false)
const safeEntrance = ref('')
const savingEntrance = ref(false)

const panelDomain = ref('')
const listenAddr = ref('')
const savingDomain = ref(false)

const totpEnabled = ref(false)
const recoveryRemaining = ref(0)
const setupState = ref<{ secret: string; otpauth_uri: string; qrDataUrl: string } | null>(null)
const setupBusy = ref(false)
const enableForm = ref({ code: '', password: '' })
const enabling = ref(false)
const newRecoveryCodes = ref<string[]>([])
const disableForm = ref({ password: '', code: '' })
const disabling = ref(false)

const pwForm = ref({ old_password: '', new_password: '' })
const savingPw = ref(false)

async function load() {
  try {
    const [setRes, faRes] = await Promise.all([
      apiFetch<any>('/api/settings'),
      apiFetch<{ enabled: boolean; recovery_remaining: number }>('/api/auth/2fa/status'),
    ])
    safeEntrance.value = setRes.safe_entrance || ''
    panelDomain.value = setRes.panel_domain || ''
    listenAddr.value = setRes.listen_addr || ''
    totpEnabled.value = Boolean(faRes.enabled)
    recoveryRemaining.value = Number(faRes.recovery_remaining || 0)
  } catch (e: any) {
    emit('toast', e.message || '加载安全设置失败', 'err')
  } finally {
    ready.value = true
  }
}

onMounted(load)

async function savePanelDomain() {
  savingDomain.value = true
  try {
    const res = await apiFetch<any>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify({ panel_domain: panelDomain.value.trim() }),
    })
    panelDomain.value = res.panel_domain || ''
    if (panelDomain.value) {
      emit('toast', `面板 HTTPS 域名已绑定为 https://${panelDomain.value}/（Caddy 自动签发证书）`)
    } else {
      emit('toast', '已解除面板专属 HTTPS 域名绑定')
    }
  } catch (e: any) {
    emit('toast', e.message || '绑定面板域名失败', 'err')
  } finally {
    savingDomain.value = false
  }
}

async function start2FASetup() {
  setupBusy.value = true
  newRecoveryCodes.value = []
  try {
    const res = await apiFetch<{ secret: string; otpauth_uri: string }>('/api/auth/2fa/setup', { method: 'POST' })
    const qrDataUrl = await QRCode.toDataURL(res.otpauth_uri, { width: 192, margin: 1 })
    setupState.value = { secret: res.secret, otpauth_uri: res.otpauth_uri, qrDataUrl }
    enableForm.value = { code: '', password: '' }
  } catch (e: any) {
    emit('toast', e.message || '初始化 2FA 失败', 'err')
  } finally {
    setupBusy.value = false
  }
}

async function confirmEnable2FA() {
  if (!setupState.value) return
  enabling.value = true
  try {
    const res = await apiFetch<{ ok: boolean; recovery_codes: string[] }>('/api/auth/2fa/enable', {
      method: 'POST',
      body: JSON.stringify({
        secret: setupState.value.secret,
        code: enableForm.value.code,
        password: enableForm.value.password,
      }),
    })
    totpEnabled.value = true
    recoveryRemaining.value = (res.recovery_codes || []).length
    newRecoveryCodes.value = res.recovery_codes || []
    setupState.value = null
    emit('toast', 'TOTP 二次验证已开启！请务必妥善保存恢复码')
  } catch (e: any) {
    emit('toast', e.message || '启用 2FA 失败', 'err')
  } finally {
    enabling.value = false
  }
}

async function disable2FA() {
  disabling.value = true
  try {
    await apiFetch('/api/auth/2fa/disable', {
      method: 'POST',
      body: JSON.stringify(disableForm.value),
    })
    totpEnabled.value = false
    recoveryRemaining.value = 0
    newRecoveryCodes.value = []
    disableForm.value = { password: '', code: '' }
    emit('toast', 'TOTP 二次验证已关闭')
  } catch (e: any) {
    emit('toast', e.message || '关闭 2FA 失败', 'err')
  } finally {
    disabling.value = false
  }
}

function copyText(text: string, label: string) {
  navigator.clipboard?.writeText(text).then(
    () => emit('toast', `已复制${label}`),
    () => emit('toast', '复制失败，请手动选中复制', 'err'),
  )
}

async function saveEntrance() {
  savingEntrance.value = true
  try {
    const res = await apiFetch<{ safe_entrance: string }>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify({ safe_entrance: safeEntrance.value }),
    })
    safeEntrance.value = res.safe_entrance || ''
    if (res.safe_entrance && !window.location.pathname.startsWith(res.safe_entrance + '/')) {
      emit('toast', `安全入口已更新为 ${res.safe_entrance}/，请使用新路径访问`)
    } else {
      emit('toast', '安全入口路径已更新')
    }
  } catch (e: any) {
    emit('toast', e.message || '保存失败', 'err')
  } finally {
    savingEntrance.value = false
  }
}

async function changePassword() {
  savingPw.value = true
  try {
    await apiFetch('/api/auth/password', {
      method: 'POST',
      body: JSON.stringify(pwForm.value),
    })
    pwForm.value = { old_password: '', new_password: '' }
    emit('toast', '管理员密码已更新')
  } catch (e: any) {
    emit('toast', e.message || '修改密码失败', 'err')
  } finally {
    savingPw.value = false
  }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="settings" />
  <div v-else class="space-y-5">
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-2 flex items-center gap-2">
        <Globe class="h-4 w-4 text-slate-700" />
        <h2 class="text-sm font-semibold text-slate-900">面板专属 HTTPS 域名绑定</h2>
      </div>
      <p class="text-xs leading-relaxed text-slate-500">
        填写已解析至本机的域名（如 <code class="font-mono">panel.example.com</code>），Caddy 会自动申请 Let's Encrypt 证书并反代至本面板（监听 <code class="font-mono">{{ listenAddr || '0.0.0.0:8090' }}</code>，支持 SSE 实时日志与终端）。留空保存可解除绑定。
      </p>
      <div class="mt-4 flex flex-wrap items-center gap-3">
        <input
          v-model="panelDomain"
          placeholder="panel.example.com（勿含 https://）"
          class="w-full max-w-md rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
        />
        <button
          :disabled="savingDomain"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="savePanelDomain"
        >
          <Save class="h-3.5 w-3.5" /> {{ savingDomain ? '同步 Caddy 中...' : '保存并生效' }}
        </button>
      </div>
    </div>

    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <Smartphone class="h-4 w-4 text-slate-700" />
          <div>
            <h2 class="text-sm font-semibold text-slate-900">二次验证（TOTP 2FA）</h2>
            <p class="text-xs text-slate-500">支持 Google Authenticator / 1Password / Bitwarden / Authy，密钥以 AES-256-GCM 加密存储且二维码完全本地离线生成。</p>
          </div>
        </div>
        <span
          class="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-[11px] font-medium"
          :class="totpEnabled ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-500'"
        >
          <CheckCircle2 v-if="totpEnabled" class="h-3.5 w-3.5" />
          {{ totpEnabled ? `已开启（剩余 ${recoveryRemaining} 个恢复码）` : '未开启' }}
        </span>
      </div>

      <div v-if="newRecoveryCodes.length" class="mb-4 rounded-xl border border-amber-200 bg-amber-50 p-4">
        <div class="flex items-center justify-between">
          <div class="text-xs font-semibold text-amber-900">请立即保存以下 8 个一次性应急恢复码（仅展示这一次）</div>
          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-lg bg-amber-900 px-2.5 py-1 text-[11px] text-white hover:bg-amber-800"
            @click="copyText(newRecoveryCodes.join('\n'), '恢复码')"
          >
            <Copy class="h-3 w-3" /> 复制全部
          </button>
        </div>
        <div class="mt-2.5 grid grid-cols-2 gap-2 sm:grid-cols-4">
          <code v-for="rc in newRecoveryCodes" :key="rc" class="rounded-lg bg-white px-2.5 py-1.5 text-center font-mono text-xs font-semibold text-slate-800">
            {{ rc }}
          </code>
        </div>
      </div>

      <div v-if="!totpEnabled">
        <button
          v-if="!setupState"
          :disabled="setupBusy"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="start2FASetup"
        >
          <Smartphone class="h-3.5 w-3.5" /> {{ setupBusy ? '生成密钥中...' : '开启二次验证' }}
        </button>

        <div v-else class="mt-3 grid grid-cols-1 gap-5 rounded-xl border border-slate-200 bg-slate-50/60 p-4 md:grid-cols-2">
          <div class="flex flex-col items-center justify-center gap-2 rounded-xl bg-white p-4">
            <img :src="setupState.qrDataUrl" alt="2FA QR" class="h-44 w-44 rounded-lg border border-slate-100" />
            <div class="text-[11px] text-slate-500">使用验证器 App 扫描上方二维码</div>
            <div class="flex items-center gap-1.5 rounded-lg bg-slate-100 px-2.5 py-1">
              <code class="font-mono text-[11px] text-slate-700">{{ setupState.secret }}</code>
              <button type="button" class="text-slate-500 hover:text-slate-900" @click="copyText(setupState!.secret, '密钥')">
                <Copy class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <div class="space-y-3">
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">1. 输入当前管理员密码</label>
              <input v-model="enableForm.password" type="password" class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none" />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">2. 输入验证器显示的 6 位动态码</label>
              <input
                v-model="enableForm.code"
                maxlength="8"
                placeholder="例如：123456"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-sm tracking-widest focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div class="flex items-center gap-2 pt-1">
              <button
                :disabled="enabling"
                class="rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
                @click="confirmEnable2FA"
              >
                {{ enabling ? '验证中...' : '验证并开启' }}
              </button>
              <button
                type="button"
                class="rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs text-slate-600 hover:bg-slate-50"
                @click="setupState = null"
              >
                取消
              </button>
            </div>
          </div>
        </div>
      </div>

      <div v-else class="mt-3 max-w-md space-y-3 rounded-xl border border-slate-200 bg-slate-50/50 p-4">
        <div class="text-xs font-medium text-slate-700">关闭二次验证（需核验密码与动态码/恢复码）</div>
        <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          <input v-model="disableForm.password" type="password" placeholder="当前管理员密码" class="rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs focus:border-slate-900 focus:outline-none" />
          <input v-model="disableForm.code" placeholder="6位动态码或恢复码" class="rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none" />
        </div>
        <button
          :disabled="disabling"
          class="inline-flex items-center gap-1.5 rounded-xl border border-red-200 bg-white px-3.5 py-1.5 text-xs font-medium text-red-600 hover:bg-red-50 disabled:opacity-50"
          @click="disable2FA"
        >
          <ShieldOff class="h-3.5 w-3.5" /> {{ disabling ? '关闭中...' : '关闭二次验证' }}
        </button>
      </div>
    </div>

    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-3 flex items-center gap-2">
        <Shield class="h-4 w-4 text-slate-700" />
        <h2 class="text-sm font-semibold text-slate-900">面板安全入口路径</h2>
      </div>
      <p class="text-xs text-slate-500">
        设置后仅允许通过指定前缀访问面板（如 <code class="font-mono">/_yp_9a3f7c/</code>），访问其他路径一律直接返回 404，有效隐藏公网面板。留空表示使用根路径 <code class="font-mono">/</code>。
      </p>
      <div class="mt-4 flex flex-wrap items-center gap-3">
        <input
          v-model="safeEntrance"
          placeholder="/_yp_9a3f7c（留空则为根路径 /）"
          class="w-full max-w-md rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
        />
        <button
          :disabled="savingEntrance"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="saveEntrance"
        >
          <Save class="h-3.5 w-3.5" /> {{ savingEntrance ? '保存中...' : '更新入口' }}
        </button>
      </div>
    </div>

    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-4 flex items-center gap-2">
        <KeyRound class="h-4 w-4 text-slate-700" />
        <div>
          <h2 class="text-sm font-semibold text-slate-900">修改管理员密码</h2>
          <p class="text-xs text-slate-500">使用 Argon2id 慢哈希存储，配合登录防爆破限流。</p>
        </div>
      </div>
      <div class="max-w-md space-y-3.5">
        <div>
          <label class="mb-1 block text-xs font-medium text-slate-700">当前密码</label>
          <input v-model="pwForm.old_password" type="password" class="w-full rounded-xl border border-slate-200 px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none" />
        </div>
        <div>
          <label class="mb-1 block text-xs font-medium text-slate-700">新密码（至少 8 位）</label>
          <input v-model="pwForm.new_password" type="password" class="w-full rounded-xl border border-slate-200 px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none" />
        </div>
        <button
          :disabled="savingPw"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="changePassword"
        >
          <KeyRound class="h-3.5 w-3.5" /> {{ savingPw ? '提交中...' : '更新密码' }}
        </button>
      </div>
    </div>
  </div>
</template>
