<script setup lang="ts">
import { askConfirm } from '../composables/confirm'
import { ref, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Plus, GitBranch, Rocket, Terminal, Pencil, Trash2, ExternalLink, RefreshCw, CheckCircle2, XCircle, Loader2, Link2, Unlink } from 'lucide-vue-next'
import PageSkeleton from '../components/PageSkeleton.vue'
import { apiFetch, type GitProject, type GitHubUser } from '../api'
import DeployLogModal from '../components/DeployLogModal.vue'
import GitHubConnectModal from '../components/GitHubConnectModal.vue'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const projects = ref<GitProject[]>([])
const loading = ref(false)
const ready = ref(false)
const logOpen = ref(false)
const logProject = ref<GitProject | null>(null)
const logInitialDeployId = ref<number>(0)

// GitHub OAuth connection state
const ghConnected = ref(false)
const ghUser = ref<GitHubUser | null>(null)
const ghClientId = ref('')
const savedPublicUrl = ref('')
const connectModalOpen = ref(false)

async function refresh() {
  loading.value = true
  try {
    const [pRes, ghRes] = await Promise.all([
      apiFetch<{ projects: GitProject[] }>('/api/git/projects'),
      apiFetch<{ connected: boolean; client_id: string; user: GitHubUser | null; panel_public_url: string }>('/api/github/status'),
    ])
    projects.value = pRes.projects || []
    ghConnected.value = !!ghRes.connected
    ghUser.value = ghRes.user || null
    ghClientId.value = ghRes.client_id || ''
    savedPublicUrl.value = ghRes.panel_public_url || ''
  } catch (e: any) {
    emit('toast', e.message, 'err')
  } finally {
    loading.value = false
    ready.value = true
  }
}

function consumeOpenLogQuery() {
  const pid = Number(route.query.openLog || 0)
  if (!pid) return
  const did = Number(route.query.deployId || 0)
  const found = projects.value.find(x => x.id === pid)
  if (found) {
    openLogs(found, did)
    router.replace({ path: '/deploy' })
  }
}

onMounted(async () => {
  await refresh()
  consumeOpenLogQuery()
})
watch(() => route.query.openLog, (v) => { if (v) consumeOpenLogQuery() })

function onGitHubConnected(u: GitHubUser) {
  ghConnected.value = true
  ghUser.value = u
  emit('toast', `已授权连接 GitHub 账号 @${u.login}`)
  refresh()
}

async function disconnectGitHub() {
  if (!await askConfirm('确定断开当前 GitHub 授权吗？已导入的项目不会受影响。')) return
  try {
    await apiFetch('/api/github/disconnect', { method: 'POST' })
    ghConnected.value = false
    ghUser.value = null
    emit('toast', '已断开 GitHub 授权')
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

function openCreate() {
  router.push('/deploy/new')
}

function openEdit(p: GitProject) {
  router.push(`/deploy/${p.id}/edit`)
}

function openLogs(p: GitProject, deployId = 0) {
  logProject.value = p
  logInitialDeployId.value = deployId
  logOpen.value = true
}

async function deployNow(p: GitProject) {
  try {
    const res = await apiFetch<{ deployment: { id: number } }>(`/api/git/projects/${p.id}/deploy`, { method: 'POST' })
    emit('toast', `已触发 ${p.name} 部署 #${res.deployment.id}`)
    await refresh()
    openLogs(p, res.deployment.id)
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

async function removeProject(p: GitProject) {
  if (!await askConfirm(`确定删除 Git 项目「${p.name}」及关联的 Caddy 站点吗？`)) return
  try {
    await apiFetch(`/api/git/projects/${p.id}?delete_site=1`, { method: 'DELETE' })
    emit('toast', `已删除项目 ${p.name}`)
    refresh()
  } catch (e: any) {
    emit('toast', e.message, 'err')
  }
}

function onProjectSaved(msg: string, deployId?: number, proj?: GitProject) {
  emit('toast', msg)
  refresh().then(() => {
    if (deployId && proj) {
      const fresh = projects.value.find(x => x.id === proj.id) || proj
      openLogs(fresh, deployId)
    }
  })
}

function shortRepo(url: string) {
  return url.replace(/^https?:\/\/(www\.)?/, '').replace(/\.git$/, '')
}

function fwLabel(fw: string) {
  const map: Record<string, string> = {
    auto: '自动识别',
    node_server: 'Node 后端',
    node_static: 'Node 前端',
    php: 'PHP',
    docker: 'Docker 蓝绿',
    static: '纯静态',
  }
  return map[fw] || fw
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="deploy" :rows="3" />
  <div v-else class="space-y-6">
    <!-- GitHub OAuth Connection Bar -->
    <div class="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-slate-200/80 bg-white px-5 py-4">
      <div v-if="ghConnected && ghUser" class="flex items-center gap-3">
        <img :src="ghUser.avatar_url" :alt="ghUser.login" class="h-9 w-9 rounded-full border border-slate-200" />
        <div>
          <div class="flex items-center gap-2">
            <span class="text-sm font-semibold text-slate-900">{{ ghUser.name || ghUser.login }}</span>
            <span class="font-mono text-xs text-slate-500">@{{ ghUser.login }}</span>
            <span class="inline-flex items-center gap-1 rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-medium text-emerald-700">
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-500" /> GitHub 已授权
            </span>
          </div>
          <p class="text-[11px] text-slate-500">导入项目时可直接搜索勾选公开/私有仓库、自动拉取分支并一键安装 Webhook</p>
        </div>
      </div>

      <div v-else class="flex items-center gap-3">
        <div class="flex h-9 w-9 items-center justify-center rounded-xl bg-slate-900 text-white">
          <Link2 class="h-4 w-4" />
        </div>
        <div>
          <div class="text-sm font-semibold text-slate-900">连接 GitHub 账号（类 Vercel 体验）</div>
          <p class="text-[11px] text-slate-500">通过官方 OAuth Device Flow 授权，无需回调域名即可直接搜索勾选私有仓库并自动配置 Webhook</p>
        </div>
      </div>

      <div class="flex items-center gap-2">
        <template v-if="ghConnected">
          <button
            class="inline-flex items-center gap-1 rounded-xl border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50 hover:text-red-600"
            @click="disconnectGitHub"
          >
            <Unlink class="h-3.5 w-3.5" /> 断开授权
          </button>
        </template>
        <button
          v-else
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white shadow-sm hover:bg-slate-800"
          @click="connectModalOpen = true"
        >
          <Link2 class="h-3.5 w-3.5" /> 授权连接 GitHub
        </button>
      </div>
    </div>

    <!-- Toolbar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="text-xs text-slate-500">
        支持串行防 OOM 构建队列、前端/PHP 原子软链与 Dockerfile 蓝绿零停机切流。
      </div>
      <div class="flex items-center gap-2">
        <button class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50" @click="refresh">
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" /> 刷新
        </button>
        <button class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white shadow-sm hover:bg-slate-800" @click="openCreate">
          <Plus class="h-4 w-4" /> {{ ghConnected ? '从 GitHub 导入项目' : '导入 Git 仓库' }}
        </button>
      </div>
    </div>

    <!-- Empty state -->
    <div v-if="!loading && projects.length === 0" class="rounded-2xl border border-dashed border-slate-300 bg-white px-6 py-16 text-center">
      <GitBranch class="mx-auto h-8 w-8 text-slate-300" />
      <p class="mt-3 text-sm font-medium text-slate-700">还没有接入 Git 自动部署项目</p>
      <p class="mt-1 text-xs text-slate-500">
        {{ ghConnected ? '已连接 GitHub，点击下方按钮即可搜索勾选你的公开或私有仓库一键部署。' : '可先点击上方“授权连接 GitHub”直接选仓库，或直接手动填入仓库地址导入。' }}
      </p>
      <button class="mt-4 inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800" @click="openCreate">
        <Plus class="h-4 w-4" /> 导入第一个仓库
      </button>
    </div>

    <!-- Project Cards -->
    <div v-else class="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <div v-for="p in projects" :key="p.id" class="flex flex-col justify-between rounded-2xl border border-slate-200/80 bg-white p-5 transition hover:border-slate-300">
        <div class="space-y-3">
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <h3 class="truncate text-sm font-semibold text-slate-900">{{ p.name }}</h3>
                <span class="rounded-md bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-700">
                  {{ fwLabel(p.latest_deploy?.detected_type || p.framework) }}
                </span>
              </div>
              <div class="mt-1 flex items-center gap-1.5 font-mono text-[11px] text-slate-500">
                <GitBranch class="h-3 w-3 shrink-0" />
                <span class="truncate">{{ shortRepo(p.repo_url) }}</span>
                <span class="rounded bg-slate-100 px-1.5 py-0.2 text-slate-700">{{ p.branch }}</span>
              </div>
            </div>

            <span
              v-if="p.latest_deploy"
              class="inline-flex shrink-0 items-center gap-1 rounded-full px-2.5 py-0.5 text-[11px] font-medium"
              :class="{
                'bg-emerald-50 text-emerald-700': p.latest_deploy.status === 'ready',
                'bg-amber-50 text-amber-700': p.latest_deploy.status === 'building' || p.latest_deploy.status === 'queued',
                'bg-red-50 text-red-700': p.latest_deploy.status === 'failed',
              }"
            >
              <CheckCircle2 v-if="p.latest_deploy.status === 'ready'" class="h-3 w-3" />
              <XCircle v-else-if="p.latest_deploy.status === 'failed'" class="h-3 w-3" />
              <Loader2 v-else class="h-3 w-3 animate-spin" />
              {{ p.latest_deploy.status === 'ready' ? '已上线' : p.latest_deploy.status === 'failed' ? '构建失败' : '构建中' }}
            </span>
            <span v-else class="rounded-full bg-slate-100 px-2.5 py-0.5 text-[11px] text-slate-500">未部署</span>
          </div>

          <div v-if="p.site && p.site.domains.length > 0" class="flex flex-wrap gap-2">
            <a
              v-for="d in p.site.domains"
              :key="d"
              :href="(p.site.tls_mode === 'off' ? 'http://' : 'https://') + d"
              target="_blank"
              rel="noopener"
              class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 font-mono text-[11px] text-slate-700 hover:border-slate-900 hover:text-slate-950"
            >
              {{ d }} <ExternalLink class="h-3 w-3 opacity-60" />
            </a>
          </div>

          <div v-if="p.latest_deploy" class="rounded-xl bg-slate-50 px-3 py-2 text-[11px] text-slate-600">
            <span v-if="p.latest_deploy.commit_sha" class="mr-1.5 font-mono font-semibold text-slate-800">{{ p.latest_deploy.commit_sha }}</span>
            <span>{{ p.latest_deploy.commit_msg || p.latest_deploy.error_msg || '就绪' }}</span>
          </div>
        </div>

        <div class="mt-4 flex items-center justify-between border-t border-slate-100 pt-3.5">
          <div class="flex items-center gap-1.5">
            <button
              class="inline-flex items-center gap-1 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800"
              @click="deployNow(p)"
            >
              <Rocket class="h-3.5 w-3.5" /> 立即部署
            </button>
            <button
              class="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
              @click="openLogs(p)"
            >
              <Terminal class="h-3.5 w-3.5" /> 日志 / 回滚 / Webhook
            </button>
          </div>
          <div class="flex items-center gap-1">
            <button class="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-800" title="编辑配置" @click="openEdit(p)">
              <Pencil class="h-4 w-4" />
            </button>
            <button class="rounded-lg p-1.5 text-slate-400 hover:bg-red-50 hover:text-red-600" title="删除项目" @click="removeProject(p)">
              <Trash2 class="h-4 w-4" />
            </button>
          </div>
        </div>
      </div>
    </div>

    <GitHubConnectModal :open="connectModalOpen" :saved-client-id="ghClientId" @close="connectModalOpen = false" @connected="onGitHubConnected" />
    <DeployLogModal
      :open="logOpen"
      :project="logProject"
      :initial-deploy-id="logInitialDeployId"
      :github-connected="ghConnected"
      :saved-public-url="savedPublicUrl"
      @close="logOpen = false"
      @toast="(m, k) => emit('toast', m, k)"
      @updated="refresh"
    />
  </div>
</template>
