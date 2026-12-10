<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowLeft, Save, Upload, FileCode2, Sparkles, Network } from 'lucide-vue-next'
import { apiFetch } from '../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const router = useRouter()

const name = ref('')
const composeYaml = ref('')
const envContent = ref('')
const saving = ref(false)
const errMsg = ref('')
const fileInput = ref<HTMLInputElement | null>(null)

const templates = [
  {
    id: 'uptime-kuma',
    label: 'Uptime Kuma 监控',
    name: 'uptime-kuma',
    compose: `services:
  uptime-kuma:
    image: louislam/uptime-kuma:1
    container_name: uptime-kuma
    restart: unless-stopped
    volumes:
      - ./data:/app/data
    networks:
      - ypanel-net

networks:
  ypanel-net:
    external: true
`,
    env: '',
  },
  {
    id: 'openlist',
    label: 'OpenList / AList 网盘',
    name: 'openlist',
    compose: `services:
  openlist:
    image: openlistteam/openlist:latest
    container_name: openlist
    restart: unless-stopped
    environment:
      - PUID=0
      - PGID=0
      - UMASK=022
      - TZ=Asia/Shanghai
    volumes:
      - ./data:/opt/openlist/data
    networks:
      - ypanel-net

networks:
  ypanel-net:
    external: true
`,
    env: '',
  },
  {
    id: 'memos',
    label: 'Memos 轻笔记',
    name: 'memos',
    compose: `services:
  memos:
    image: neosmemo/memos:stable
    container_name: memos
    restart: unless-stopped
    volumes:
      - ./data:/var/opt/memos
    networks:
      - ypanel-net

networks:
  ypanel-net:
    external: true
`,
    env: '',
  },
  {
    id: 'minio',
    label: 'MinIO 对象存储',
    name: 'minio',
    compose: `services:
  minio:
    image: minio/minio:latest
    container_name: minio
    restart: unless-stopped
    command: server /data --console-address ":9001"
    environment:
      - MINIO_ROOT_USER=\${MINIO_ROOT_USER}
      - MINIO_ROOT_PASSWORD=\${MINIO_ROOT_PASSWORD}
    ports:
      - "127.0.0.1:9000:9000"
      - "127.0.0.1:9001:9001"
    volumes:
      - ./data:/data
    networks:
      - ypanel-net

networks:
  ypanel-net:
    external: true
`,
    env: `MINIO_ROOT_USER=admin\nMINIO_ROOT_PASSWORD=ChangeMeStrong123!\n`,
  },
  {
    id: 'vaultwarden',
    label: 'Vaultwarden 密码库',
    name: 'vaultwarden',
    compose: `services:
  vaultwarden:
    image: vaultwarden/server:latest
    container_name: vaultwarden
    restart: unless-stopped
    environment:
      - SIGNUPS_ALLOWED=true
      - TZ=Asia/Shanghai
    volumes:
      - ./vw-data:/data
    networks:
      - ypanel-net

networks:
  ypanel-net:
    external: true
`,
    env: '',
  },
]

function applyTemplate(t: (typeof templates)[number]) {
  name.value = t.name
  composeYaml.value = t.compose
  envContent.value = t.env
  errMsg.value = ''
}

function onFilePicked(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  if (!f) return
  const reader = new FileReader()
  reader.onload = () => {
    composeYaml.value = String(reader.result || '')
    if (!name.value.trim()) {
      const base = f.name.replace(/\.(ya?ml)$/i, '').replace(/[^a-zA-Z0-9_-]/g, '-').toLowerCase()
      name.value = base && base !== 'docker-compose' && base !== 'compose' ? base : 'custom-stack'
    }
  }
  reader.readAsText(f)
  input.value = ''
}

function appendYpanelNetwork() {
  if (composeYaml.value.includes('ypanel-net')) {
    emit('toast', 'Compose 中已包含 ypanel-net 配置')
    return
  }
  const trimmed = composeYaml.value.trimEnd()
  composeYaml.value =
    trimmed +
    `\n\n# 已追加 YiPanel 共享内网（请确保需要的服务下加入 networks: [ypanel-net]）\nnetworks:\n  ypanel-net:\n    external: true\n`
  emit('toast', '已追加 ypanel-net 外部网络声明')
}

async function save() {
  if (!name.value.trim()) {
    errMsg.value = '请填写环境栈名称（小写字母、数字、短横线）'
    return
  }
  if (!composeYaml.value.trim()) {
    errMsg.value = '请粘贴或上传 docker-compose.yml 内容'
    return
  }
  saving.value = true
  errMsg.value = ''
  try {
    const res = await apiFetch<{ ok: boolean; name: string }>('/api/stacks', {
      method: 'POST',
      body: JSON.stringify({
        name: name.value.trim(),
        compose_yaml: composeYaml.value,
        env_content: envContent.value,
        validate_compose: true,
      }),
    })
    emit('toast', `自定义环境栈「${res.name}」已保存，可在列表一键拉起并绑定站点`)
    router.push('/stacks')
  } catch (e: any) {
    errMsg.value = e.message || '导入失败'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="mx-auto max-w-5xl space-y-5">
    <input ref="fileInput" type="file" accept=".yml,.yaml,.txt" class="hidden" @change="onFilePicked" />

    <div class="flex flex-wrap items-center justify-between gap-3">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push('/stacks')"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回环境工坊
      </button>
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="fileInput?.click()"
        >
          <Upload class="h-3.5 w-3.5" /> 从本地导入 .yml 文件
        </button>
        <button
          type="button"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
          @click="appendYpanelNetwork"
        >
          <Network class="h-3.5 w-3.5 text-sky-600" /> 追加 ypanel-net 网络
        </button>
      </div>
    </div>

    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center gap-2.5 border-b border-slate-100 px-6 py-4">
        <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-slate-900 text-white">
          <FileCode2 class="h-4 w-4" />
        </div>
        <div>
          <h2 class="text-sm font-semibold text-slate-900">导入自定义 Docker Compose 建栈</h2>
          <p class="text-xs text-slate-500">直接粘贴任意第三方开源项目的 docker-compose.yml 与 .env，纳入 YiPanel 统一启停、日志、编辑与反代管理</p>
        </div>
      </div>

      <div class="space-y-5 p-6">
        <div v-if="errMsg" class="rounded-xl border border-red-200 bg-red-50 px-4 py-2.5 text-xs text-red-700">
          {{ errMsg }}
        </div>

        <!-- Quick App Templates -->
        <div>
          <div class="mb-2 flex items-center gap-1.5 text-xs font-semibold text-slate-700">
            <Sparkles class="h-3.5 w-3.5 text-amber-500" /> 常见开源应用模板（已预配 ypanel-net，一点即填）
          </div>
          <div class="flex flex-wrap gap-2">
            <button
              v-for="t in templates"
              :key="t.id"
              type="button"
              class="rounded-xl border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:border-slate-900 hover:bg-white hover:text-slate-900"
              @click="applyTemplate(t)"
            >
              {{ t.label }}
            </button>
          </div>
        </div>

        <div>
          <label class="mb-1 block text-xs font-medium text-slate-700">环境栈名称 *</label>
          <input
            v-model="name"
            placeholder="例如：uptime-kuma、openlist、my-app（小写字母、数字、短横线）"
            class="w-full max-w-md rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div>
          <label class="mb-1 block text-xs font-medium text-slate-700">docker-compose.yml *</label>
          <textarea
            v-model="composeYaml"
            rows="14"
            spellcheck="false"
            placeholder="services:&#10;  app:&#10;    image: nginx:alpine&#10;    restart: unless-stopped&#10;    networks:&#10;      - ypanel-net"
            class="w-full rounded-xl border border-slate-200 bg-slate-950 p-4 font-mono text-xs leading-relaxed text-emerald-300 focus:border-slate-900 focus:outline-none"
          />
          <p class="mt-1.5 text-[11px] text-slate-500">
            提示：将服务加入外部网络 <code class="rounded bg-slate-100 px-1 font-mono">ypanel-net</code> 后，无需暴露公网端口，即可直接在「站点管理」里按容器名一键反代并自动签发 HTTPS。
          </p>
        </div>

        <div>
          <label class="mb-1 block text-xs font-medium text-slate-700">.env 环境变量（可选）</label>
          <textarea
            v-model="envContent"
            rows="4"
            spellcheck="false"
            placeholder="KEY=value"
            class="w-full rounded-xl border border-slate-200 bg-slate-50 p-3.5 font-mono text-xs text-slate-800 focus:border-slate-900 focus:outline-none"
          />
        </div>
      </div>

      <div class="flex items-center justify-end gap-2 border-t border-slate-200 bg-slate-50 px-6 py-4">
        <button
          type="button"
          class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100"
          @click="router.push('/stacks')"
        >
          取消
        </button>
        <button
          type="button"
          :disabled="saving"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="save"
        >
          <Save class="h-3.5 w-3.5" /> {{ saving ? '校验并保存中...' : '保存自定义环境栈' }}
        </button>
      </div>
    </div>
  </div>
</template>
