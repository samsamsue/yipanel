<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Save, PlugZap, Cloud, Globe, Terminal, HardDrive, ShieldCheck } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch } from '../api'
import UiSwitch from '../components/ui/UiSwitch.vue'
import UiNumberInput from '../components/ui/UiNumberInput.vue'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const editId = computed(() => Number(route.params.id || 0))
const isEdit = computed(() => editId.value > 0)

const ready = ref(false)
const saving = ref(false)
const testing = ref(false)

const form = ref({
  name: '',
  provider: 's3',
  is_default: false,
  config: {
    base_path: 'ypanel-backups',
    insecure_skip_verify: false,
    endpoint: '',
    region: 'auto',
    bucket: '',
    access_key: '',
    secret_key: '',
    path_style: true,
    url: '',
    username: '',
    password: '',
    host: '',
    port: 22,
    private_key: '',
    has_secret_key: false,
    has_password: false,
    has_private_key: false,
  },
})

const providers = [
  { id: 's3', label: 'S3 兼容对象存储', desc: 'R2 / AWS S3 / MinIO / OSS / COS', icon: Cloud },
  { id: 'webdav', label: 'WebDAV', desc: 'Nextcloud / AList / 群晖 / 坚果云', icon: Globe },
  { id: 'sftp', label: 'SFTP / SSH', desc: '远程 Linux 服务器 / Storage Box', icon: Terminal },
  { id: 'local', label: '本地挂载目录', desc: 'NFS / SMB / 外挂数据盘路径', icon: HardDrive },
]

const s3Presets = [
  { label: 'Cloudflare R2', endpoint: 'https://<account_id>.r2.cloudflarestorage.com', region: 'auto', path_style: true },
  { label: 'AWS S3', endpoint: 'https://s3.us-east-1.amazonaws.com', region: 'us-east-1', path_style: false },
  { label: 'MinIO 自建', endpoint: 'http://127.0.0.1:9000', region: 'us-east-1', path_style: true },
  { label: '阿里云 OSS', endpoint: 'https://oss-cn-hangzhou.aliyuncs.com', region: 'oss-cn-hangzhou', path_style: false },
  { label: '腾讯云 COS', endpoint: 'https://cos.ap-guangzhou.myqcloud.com', region: 'ap-guangzhou', path_style: false },
  { label: 'Backblaze B2', endpoint: 'https://s3.us-west-004.backblazeb2.com', region: 'us-west-004', path_style: true },
]

const davPresets = [
  { label: 'AList / OpenList', url: 'https://your-alist.example.com/dav', base_path: 'ypanel-backups' },
  { label: 'Nextcloud', url: 'https://cloud.example.com/remote.php/dav/files/admin', base_path: 'ypanel-backups' },
  { label: '坚果云', url: 'https://dav.jianguoyun.com/dav', base_path: 'ypanel-backups' },
  { label: '群晖 NAS', url: 'https://nas.local:5006', base_path: 'backups/ypanel' },
]

function applyS3Preset(p: (typeof s3Presets)[number]) {
  form.value.config.endpoint = p.endpoint
  form.value.config.region = p.region
  form.value.config.path_style = p.path_style
  if (!form.value.name) form.value.name = p.label
}

function applyDavPreset(p: (typeof davPresets)[number]) {
  form.value.config.url = p.url
  form.value.config.base_path = p.base_path
  if (!form.value.name) form.value.name = p.label + ' WebDAV'
}

onMounted(async () => {
  if (isEdit.value) {
    try {
      const res = await apiFetch<{ target: any }>(`/api/storage/${editId.value}`)
      const t = res.target
      form.value.name = t.name
      form.value.provider = t.provider
      form.value.is_default = Boolean(t.is_default)
      form.value.config = {
        ...form.value.config,
        ...(t.config || {}),
        secret_key: '',
        password: '',
        private_key: '',
      }
    } catch (e: any) {
      emit('toast', e.message || '加载存储配置失败', 'err')
      router.push('/storage')
      return
    }
  }
  ready.value = true
})

async function testCurrent() {
  testing.value = true
  try {
    await apiFetch('/api/storage/test-config', {
      method: 'POST',
      body: JSON.stringify({
        id: editId.value,
        provider: form.value.provider,
        config: form.value.config,
      }),
    })
    emit('toast', '连接测试通过，凭证与目录均有效！')
  } catch (e: any) {
    emit('toast', `连接测试失败：${e.message}`, 'err')
  } finally {
    testing.value = false
  }
}

async function save() {
  if (!form.value.name.trim()) {
    emit('toast', '请填写存储名称', 'err')
    return
  }
  saving.value = true
  try {
    const payload = {
      name: form.value.name.trim(),
      provider: form.value.provider,
      is_default: form.value.is_default,
      config: form.value.config,
    }
    if (isEdit.value) {
      await apiFetch(`/api/storage/${editId.value}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      })
      emit('toast', '远程存储配置已更新')
    } else {
      await apiFetch('/api/storage', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      emit('toast', '远程存储已添加')
    }
    router.push('/storage')
  } catch (e: any) {
    emit('toast', e.message || '保存失败', 'err')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="settings" />
  <div v-else class="mx-auto max-w-4xl space-y-5">
    <div class="flex items-center justify-between">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 text-xs font-medium text-slate-600 hover:text-slate-900"
        @click="router.push('/storage')"
      >
        <ArrowLeft class="h-4 w-4" /> 返回远程存储列表
      </button>
      <span class="inline-flex items-center gap-1 text-[11px] text-emerald-700">
        <ShieldCheck class="h-3.5 w-3.5" /> 密钥使用 AES-256-GCM 加密落盘
      </span>
    </div>

    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="space-y-6 p-6">
        <!-- Provider selector -->
        <div>
          <label class="mb-2 block text-xs font-semibold text-slate-800">存储协议类型</label>
          <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
            <button
              v-for="p in providers"
              :key="p.id"
              type="button"
              class="flex flex-col items-start rounded-xl border p-3.5 text-left transition"
              :class="
                form.provider === p.id
                  ? 'border-slate-900 bg-slate-900 text-white'
                  : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400'
              "
              @click="form.provider = p.id"
            >
              <component :is="p.icon" class="h-4 w-4" />
              <div class="mt-2 text-xs font-semibold">{{ p.label }}</div>
              <div class="mt-0.5 text-[10px] opacity-75">{{ p.desc }}</div>
            </button>
          </div>
        </div>

        <!-- Basic Name + BasePath -->
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">存储名称 *</label>
            <input
              v-model="form.name"
              placeholder="例如：Cloudflare R2 灾备盘"
              class="w-full rounded-xl border border-slate-200 px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">
              {{ form.provider === 'local' ? '宿主机绝对目录路径 *' : '远端基础目录前缀' }}
            </label>
            <input
              v-model="form.config.base_path"
              :placeholder="form.provider === 'local' ? '/mnt/nas/ypanel-backups' : 'ypanel-backups'"
              class="w-full rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <!-- S3 Config -->
        <div v-if="form.provider === 's3'" class="space-y-4 rounded-2xl border border-slate-200 bg-slate-50/60 p-5">
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="mr-1 text-[11px] font-medium text-slate-500">厂商快捷预设：</span>
            <button
              v-for="p in s3Presets"
              :key="p.label"
              type="button"
              class="rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:border-slate-900 hover:text-slate-900"
              @click="applyS3Preset(p)"
            >
              {{ p.label }}
            </button>
          </div>

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div class="sm:col-span-2">
              <label class="mb-1 block text-xs font-medium text-slate-700">Endpoint 接入点 URL *</label>
              <input
                v-model="form.config.endpoint"
                placeholder="https://<account_id>.r2.cloudflarestorage.com"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">Bucket 存储桶名称 *</label>
              <input
                v-model="form.config.bucket"
                placeholder="my-backups"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">Region 区域</label>
              <input
                v-model="form.config.region"
                placeholder="auto / us-east-1"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">Access Key ID *</label>
              <input
                v-model="form.config.access_key"
                placeholder="AKIA..."
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">
                Secret Access Key {{ form.config.has_secret_key ? '（已加密保存，留空则不修改）' : '*' }}
              </label>
              <input
                v-model="form.config.secret_key"
                type="password"
                :placeholder="form.config.has_secret_key ? '••••••••••••••••' : '输入 Secret Key'"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-6 pt-1">
            <div class="flex cursor-pointer items-center gap-2 text-xs text-slate-700" @click="form.config.path_style = !form.config.path_style">
              <UiSwitch v-model="form.config.path_style" size="sm" label="Path-Style 寻址" />
              <span>使用 Path-Style 寻址（R2 / MinIO / B2 推荐开启；OSS / COS / AWS 关闭）</span>
            </div>
            <div class="flex cursor-pointer items-center gap-2 text-xs text-slate-700" @click="form.config.insecure_skip_verify = !form.config.insecure_skip_verify">
              <UiSwitch v-model="form.config.insecure_skip_verify" size="sm" label="忽略自签名 TLS 证书" />
              <span>忽略自签名 TLS 证书</span>
            </div>
          </div>
        </div>

        <!-- WebDAV Config -->
        <div v-else-if="form.provider === 'webdav'" class="space-y-4 rounded-2xl border border-slate-200 bg-slate-50/60 p-5">
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="mr-1 text-[11px] font-medium text-slate-500">服务快捷预设：</span>
            <button
              v-for="p in davPresets"
              :key="p.label"
              type="button"
              class="rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:border-slate-900 hover:text-slate-900"
              @click="applyDavPreset(p)"
            >
              {{ p.label }}
            </button>
          </div>

          <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div class="sm:col-span-2">
              <label class="mb-1 block text-xs font-medium text-slate-700">WebDAV 服务地址 URL *</label>
              <input
                v-model="form.config.url"
                placeholder="https://dav.example.com/dav"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">用户名</label>
              <input
                v-model="form.config.username"
                placeholder="admin"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">
                密码 / 应用专用密码 {{ form.config.has_password ? '（已加密保存，留空不改）' : '' }}
              </label>
              <input
                v-model="form.config.password"
                type="password"
                :placeholder="form.config.has_password ? '••••••••••••••••' : '输入密码'"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div class="flex cursor-pointer items-center gap-2 text-xs text-slate-700" @click="form.config.insecure_skip_verify = !form.config.insecure_skip_verify">
            <UiSwitch v-model="form.config.insecure_skip_verify" size="sm" label="忽略自签名 TLS 证书" />
            <span>忽略自签名 TLS 证书（内网 NAS HTTPS 常用）</span>
          </div>
        </div>

        <!-- SFTP Config -->
        <div v-else-if="form.provider === 'sftp'" class="space-y-4 rounded-2xl border border-slate-200 bg-slate-50/60 p-5">
          <div class="grid grid-cols-1 gap-4 sm:grid-cols-3">
            <div class="sm:col-span-2">
              <label class="mb-1 block text-xs font-medium text-slate-700">主机地址 Host *</label>
              <input
                v-model="form.config.host"
                placeholder="backup.example.com 或 IP"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">SSH 端口</label>
              <UiNumberInput v-model="form.config.port" :min="1" :max="65535" :controls="false" placeholder="22" />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">用户名 *</label>
              <input
                v-model="form.config.username"
                placeholder="root / u123456"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div class="sm:col-span-2">
              <label class="mb-1 block text-xs font-medium text-slate-700">
                密码 {{ form.config.has_password ? '（已加密保存，留空不改）' : '（与私钥二选一）' }}
              </label>
              <input
                v-model="form.config.password"
                type="password"
                :placeholder="form.config.has_password ? '••••••••••••••••' : 'SSH 登录密码'"
                class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div class="sm:col-span-3">
              <label class="mb-1 block text-xs font-medium text-slate-700">
                SSH 私钥 PEM {{ form.config.has_private_key ? '（已加密保存，留空不改）' : '（可选，免密登录推荐）' }}
              </label>
              <textarea
                v-model="form.config.private_key"
                rows="4"
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                class="w-full rounded-xl border border-slate-200 bg-white p-3 font-mono text-[11px] focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>
        </div>

        <!-- Local Mount Config -->
        <div v-else class="rounded-2xl border border-slate-200 bg-slate-50/60 p-4 text-xs text-slate-600">
          适合已通过 NFS / SMB / CIFS 挂载到宿主机本地的 NAS 目录，或额外的独立大容量数据盘（如 <code class="font-mono">/mnt/backup-disk/ypanel</code>）。请在上方「宿主机绝对目录路径」填写目标路径。
        </div>
      </div>

      <!-- Footer -->
      <div class="flex flex-wrap items-center justify-between gap-3 border-t border-slate-200 bg-slate-50 px-6 py-4">
        <div class="flex cursor-pointer items-center gap-2.5 text-xs text-slate-700" @click="form.is_default = !form.is_default">
          <UiSwitch v-model="form.is_default" size="sm" label="设为默认远程备份目标" />
          <span>设为默认远程备份目标</span>
        </div>
        <div class="flex items-center gap-2">
          <button
            type="button"
            :disabled="testing"
            class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50"
            @click="testCurrent"
          >
            <PlugZap class="h-3.5 w-3.5 text-emerald-600" /> {{ testing ? '测试中...' : '测试连接' }}
          </button>
          <button
            type="button"
            :disabled="saving"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="save"
          >
            <Save class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存存储' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
