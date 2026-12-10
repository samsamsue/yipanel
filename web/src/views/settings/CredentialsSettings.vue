<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { Key, Cloud, GitBranch, Save, ArrowRight, RotateCw } from 'lucide-vue-next'
import PageSkeleton from '../../components/PageSkeleton.vue'
import { apiFetch } from '../../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const form = ref({
  cf_api_token: '',
  aliyun_access_key_id: '',
  aliyun_access_key_secret: '',
  dnspod_api_token: '',
  github_token: '',
})
const ready = ref(false)
const saving = ref(false)
const recreating = ref(false)

async function load() {
  try {
    const res = await apiFetch<any>('/api/settings')
    form.value = {
      cf_api_token: res.cf_api_token || '',
      aliyun_access_key_id: res.aliyun_access_key_id || '',
      aliyun_access_key_secret: res.aliyun_access_key_secret || '',
      dnspod_api_token: res.dnspod_api_token || '',
      github_token: res.github_token || '',
    }
  } catch (e: any) {
    emit('toast', e.message || '加载凭据失败', 'err')
  } finally {
    ready.value = true
  }
}

onMounted(load)

async function save(recreateCaddy = false) {
  if (recreateCaddy) recreating.value = true
  else saving.value = true
  try {
    await apiFetch('/api/settings', {
      method: 'PUT',
      body: JSON.stringify(form.value),
    })
    if (recreateCaddy) {
      await apiFetch('/api/runtimes/caddy/ensure', {
        method: 'POST',
        body: JSON.stringify({ recreate: true }),
      })
      emit('toast', '第三方凭据已保存，并已重建 Caddy 引擎使 DNS 凭据生效')
    } else {
      emit('toast', '第三方凭据已保存（敏感密钥已加密落库）')
    }
    load()
  } catch (e: any) {
    emit('toast', e.message || '保存失败', 'err')
  } finally {
    saving.value = false
    recreating.value = false
  }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="settings" />
  <div v-else class="space-y-5">
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-4 flex items-center gap-2">
        <Key class="h-4 w-4 text-slate-700" />
        <div>
          <h2 class="text-sm font-semibold text-slate-900">DNS 服务商与第三方凭据</h2>
          <p class="text-xs text-slate-500">敏感凭据使用本地密钥加密存储；保持含 <code class="font-mono">****</code> 的脱敏值不变即可跳过覆盖。</p>
        </div>
      </div>

      <div class="space-y-4">
        <div class="rounded-xl border border-slate-200/80 bg-slate-50/50 p-4">
          <label class="mb-1 flex items-center gap-1.5 text-xs font-semibold text-slate-800">
            <Cloud class="h-3.5 w-3.5 text-amber-600" /> Cloudflare API Token
          </label>
          <p class="mb-2 text-[11px] text-slate-500">用于 DNS-01 泛域名证书自动签发（需 <code class="font-mono">Zone:DNS:Edit</code> 权限）。</p>
          <input
            v-model="form.cf_api_token"
            placeholder="留空或粘贴 Cloudflare API Token"
            class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="rounded-xl border border-slate-200/80 bg-slate-50/50 p-4">
          <label class="mb-1 flex items-center gap-1.5 text-xs font-semibold text-slate-800">
            <Cloud class="h-3.5 w-3.5 text-orange-500" /> 阿里云 DNS（AliDNS）
          </label>
          <p class="mb-2 text-[11px] text-slate-500">用于阿里云托管域名的 DNS-01 泛域名证书签发。</p>
          <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
            <input
              v-model="form.aliyun_access_key_id"
              placeholder="AccessKey ID"
              class="rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
            <input
              v-model="form.aliyun_access_key_secret"
              placeholder="AccessKey Secret"
              class="rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div class="rounded-xl border border-slate-200/80 bg-slate-50/50 p-4">
          <label class="mb-1 flex items-center gap-1.5 text-xs font-semibold text-slate-800">
            <Cloud class="h-3.5 w-3.5 text-sky-600" /> 腾讯云 DNSPod
          </label>
          <p class="mb-2 text-[11px] text-slate-500">填入 <code class="font-mono">ID,Token</code> 格式的 DNSPod API Token。</p>
          <input
            v-model="form.dnspod_api_token"
            placeholder="例如：123456,abcdef1234567890"
            class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="rounded-xl border border-slate-200/80 bg-slate-50/50 p-4">
          <div class="mb-1 flex items-center justify-between gap-2">
            <label class="flex items-center gap-1.5 text-xs font-semibold text-slate-800">
              <GitBranch class="h-3.5 w-3.5 text-slate-700" /> 全局 GitHub PAT（私有仓库兜底）
            </label>
            <button
              type="button"
              class="inline-flex items-center gap-1 text-[11px] font-medium text-slate-600 hover:text-slate-900"
              @click="router.push('/deploy')"
            >
              推荐使用 GitHub OAuth 授权 <ArrowRight class="h-3 w-3" />
            </button>
          </div>
          <p class="mb-2 text-[11px] text-slate-500">项目未通过 OAuth 授权或未单独设置 Token 时，自动使用此 PAT 拉取私有仓库。</p>
          <input
            v-model="form.github_token"
            placeholder="ghp_xxxxxxxxxxxx（可选）"
            class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>
      </div>

      <div class="mt-5 flex flex-wrap items-center gap-2.5">
        <button
          :disabled="saving || recreating"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="save(false)"
        >
          <Save class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存凭据' }}
        </button>
        <button
          :disabled="saving || recreating"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
          @click="save(true)"
        >
          <RotateCw class="h-3.5 w-3.5" :class="{ 'animate-spin': recreating }" /> {{ recreating ? '重建 Caddy 中...' : '保存并重建 Caddy 使 DNS 生效' }}
        </button>
      </div>
    </div>
  </div>
</template>
