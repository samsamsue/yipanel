<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, ShieldCheck, Upload, Save } from 'lucide-vue-next'
import { apiFetch } from '../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const form = ref({
  name: '',
  cert_pem: '',
  key_pem: '',
})
const saving = ref(false)
const errMsg = ref('')

function readFileInto(field: 'cert_pem' | 'key_pem', ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  if (!f) return
  const reader = new FileReader()
  reader.onload = () => {
    form.value[field] = String(reader.result || '')
  }
  reader.readAsText(f)
  input.value = ''
}

async function submit() {
  saving.value = true
  errMsg.value = ''
  try {
    const res = await apiFetch<{ cert: { name: string; domain: string; days_left: number } }>('/api/certs/custom', {
      method: 'POST',
      body: JSON.stringify(form.value),
    })
    emit('toast', `证书 ${res.cert.name}（${res.cert.domain}，剩余 ${res.cert.days_left} 天）已校验并保存`)
    router.push('/certs')
  } catch (e: any) {
    errMsg.value = e.message || '保存失败'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="mx-auto max-w-3xl space-y-5">
    <div class="flex items-center justify-between">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
        @click="router.push('/certs')"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回 SSL 证书
      </button>
    </div>

    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-4 flex items-center gap-2.5">
        <div class="flex h-9 w-9 items-center justify-center rounded-xl bg-slate-900 text-white">
          <ShieldCheck class="h-4 w-4" />
        </div>
        <div>
          <h2 class="text-sm font-semibold text-slate-900">上传自定义 SSL 证书</h2>
          <p class="text-xs text-slate-500">适用于云厂商免费证书、付费通配符证书或 CDN 回源证书；提交时自动校验公私钥匹配并解析到期时间。</p>
        </div>
      </div>

      <div v-if="errMsg" class="mb-4 rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-xs text-red-700">
        {{ errMsg }}
      </div>

      <form class="space-y-4" @submit.prevent="submit">
        <div>
          <label class="mb-1.5 block text-xs font-medium text-slate-700">证书标识名（选填，留空则按主域名自动生成）</label>
          <input
            v-model="form.name"
            placeholder="例如：wildcard-example 或 cdn-origin"
            class="w-full rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div>
          <div class="mb-1.5 flex items-center justify-between">
            <label class="text-xs font-medium text-slate-700">证书链内容（PEM / CRT，包含完整链）*</label>
            <label class="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-[11px] text-slate-600 hover:bg-slate-50">
              <Upload class="h-3 w-3" /> 选择文件
              <input type="file" accept=".pem,.crt,.cer" class="hidden" @change="readFileInto('cert_pem', $event)" />
            </label>
          </div>
          <textarea
            v-model="form.cert_pem"
            rows="6"
            required
            placeholder="-----BEGIN CERTIFICATE-----&#10;...&#10;-----END CERTIFICATE-----"
            class="w-full rounded-xl border border-slate-200 p-3 font-mono text-[11px] focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div>
          <div class="mb-1.5 flex items-center justify-between">
            <label class="text-xs font-medium text-slate-700">私钥内容（KEY，将以 0600 权限安全落盘）*</label>
            <label class="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-[11px] text-slate-600 hover:bg-slate-50">
              <Upload class="h-3 w-3" /> 选择文件
              <input type="file" accept=".key,.pem" class="hidden" @change="readFileInto('key_pem', $event)" />
            </label>
          </div>
          <textarea
            v-model="form.key_pem"
            rows="6"
            required
            placeholder="-----BEGIN PRIVATE KEY-----&#10;...&#10;-----END PRIVATE KEY-----"
            class="w-full rounded-xl border border-slate-200 p-3 font-mono text-[11px] focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="flex items-center justify-end gap-3 pt-2">
          <button
            type="button"
            class="rounded-xl border border-slate-200 px-4 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50"
            @click="router.push('/certs')"
          >
            取消
          </button>
          <button
            type="submit"
            :disabled="saving"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          >
            <Save class="h-3.5 w-3.5" /> {{ saving ? '校验并保存中...' : '校验并保存证书' }}
          </button>
        </div>
      </form>
    </div>
  </div>
</template>
