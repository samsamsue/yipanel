<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { Globe, Zap, Mail, FolderCog, Save } from 'lucide-vue-next'
import PageSkeleton from '../../components/PageSkeleton.vue'
import { apiFetch } from '../../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

const form = ref({
  mirror_mode: 'global' as 'global' | 'cn',
  acme_email: '',
  data_dir: '',
  caddy_admin: '',
})
const ready = ref(false)
const saving = ref(false)

async function load() {
  try {
    const res = await apiFetch<any>('/api/settings')
    form.value = {
      mirror_mode: res.mirror_mode === 'cn' ? 'cn' : 'global',
      acme_email: res.acme_email || '',
      data_dir: res.data_dir || '',
      caddy_admin: res.caddy_admin || '',
    }
  } catch (e: any) {
    emit('toast', e.message || '加载设置失败', 'err')
  } finally {
    ready.value = true
  }
}

onMounted(load)

async function save() {
  saving.value = true
  try {
    await apiFetch('/api/settings', {
      method: 'PUT',
      body: JSON.stringify({
        mirror_mode: form.value.mirror_mode,
        acme_email: form.value.acme_email,
      }),
    })
    emit('toast', '常规与镜像源设置已保存')
  } catch (e: any) {
    emit('toast', e.message || '保存失败', 'err')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="settings" />
  <div v-else class="space-y-5">
    <!-- Mirror Mode -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <h2 class="text-sm font-semibold text-slate-900">软件源与依赖镜像模式</h2>
      <p class="mt-1 text-xs text-slate-500">影响「环境工坊」构建容器与「Git 自动部署」安装依赖时使用的软件源。</p>

      <div class="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-2">
        <button
          type="button"
          class="flex flex-col items-start rounded-xl border p-4 text-left transition"
          :class="form.mirror_mode === 'global' ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400'"
          @click="form.mirror_mode = 'global'"
        >
          <div class="flex items-center gap-2 text-xs font-semibold">
            <Globe class="h-4 w-4" /> 海外直连（官方源）
          </div>
          <p class="mt-1.5 text-[11px] opacity-75">使用 Alpine 官方、npmjs、PyPI 官方源，适合香港 / 新加坡 / 美国 / 欧洲 VPS。</p>
        </button>

        <button
          type="button"
          class="flex flex-col items-start rounded-xl border p-4 text-left transition"
          :class="form.mirror_mode === 'cn' ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400'"
          @click="form.mirror_mode = 'cn'"
        >
          <div class="flex items-center gap-2 text-xs font-semibold">
            <Zap class="h-4 w-4" /> 国内加速镜像
          </div>
          <p class="mt-1.5 text-[11px] opacity-75">自动切换阿里云 APK + npmmirror + 清华 PyPI 源，适合中国大陆服务器与本地 WSL。</p>
        </button>
      </div>

      <!-- ACME Email -->
      <div class="mt-5 border-t border-slate-100 pt-5">
        <label class="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-slate-700">
          <Mail class="h-3.5 w-3.5 text-slate-400" /> ACME 通知邮箱（Let's Encrypt 证书续签提醒）
        </label>
        <input
          v-model="form.acme_email"
          placeholder="admin@example.com"
          class="w-full max-w-md rounded-xl border border-slate-200 px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
        />
      </div>

      <div class="mt-5">
        <button
          :disabled="saving"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="save"
        >
          <Save class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存常规设置' }}
        </button>
      </div>
    </div>

    <!-- System Runtime Paths (Read-only) -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-3 flex items-center gap-2">
        <FolderCog class="h-4 w-4 text-slate-600" />
        <h2 class="text-sm font-semibold text-slate-900">运行路径信息</h2>
      </div>
      <dl class="space-y-2 text-xs">
        <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-slate-50 px-3.5 py-2.5">
          <dt class="text-slate-500">面板数据根目录</dt>
          <dd class="font-mono text-slate-800">{{ form.data_dir || '-' }}</dd>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-slate-50 px-3.5 py-2.5">
          <dt class="text-slate-500">Caddy Admin API</dt>
          <dd class="font-mono text-slate-800">{{ form.caddy_admin || '-' }}</dd>
        </div>
      </dl>
    </div>
  </div>
</template>
