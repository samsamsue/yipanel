<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, GitBranch, Plus, Trash2, Sparkles, KeyRound, ClipboardPaste, Search, Lock, Globe, RefreshCw, Webhook, Database } from 'lucide-vue-next'
import { apiFetch, type GitProject, type EnvVar, type GitHubRepo, type StackBindTarget } from '../api'
import PageSkeleton from '../components/PageSkeleton.vue'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const ready = ref(false)
const editingProject = ref<GitProject | null>(null)
const githubConnected = ref(false)
const savedPublicUrl = ref('')

const saving = ref(false)
const errorMsg = ref('')
const showEnvPaste = ref(false)
const envPasteText = ref('')
const dbPresets = ref<{ id: string; label: string; env_vars: EnvVar[] }[]>([])
const phpStacks = ref<StackBindTarget[]>([])
const showDbPicker = ref(false)

// GitHub repo picker state
const usePicker = ref(true)
const repos = ref<GitHubRepo[]>([])
const reposLoading = ref(false)
const repoQuery = ref('')
const branches = ref<string[]>([])
const branchesLoading = ref(false)

const form = ref({
  name: '',
  repo_url: '',
  branch: 'main',
  root_dir: '',
  framework: 'auto' as 'auto' | 'static' | 'node_static' | 'node_server' | 'php' | 'docker',
  install_cmd: '',
  build_cmd: '',
  start_cmd: '',
  output_dir: 'dist',
  container_port: 3000,
  mem_limit_mb: 512,
  volumes: [] as { host_path: string; container_path: string; read_only?: boolean }[],
  php_version: '8.2',
  rewrite_preset: 'default',
  env_vars: [] as EnvVar[],
  git_token: '',
  auto_deploy: true,
  domainsText: '',
  tls_mode: 'auto' as 'auto' | 'dns' | 'off',
  deploy_now: true,
  install_webhook: false,
  public_url: '',
})

const filteredRepos = computed(() => {
  const q = repoQuery.value.trim().toLowerCase()
  if (!q) return repos.value
  return repos.value.filter(r => r.full_name.toLowerCase().includes(q) || (r.description || '').toLowerCase().includes(q))
})

async function loadGitHubRepos() {
  if (!githubConnected.value) return
  reposLoading.value = true
  try {
    const res = await apiFetch<{ repos: GitHubRepo[] }>('/api/github/repos')
    repos.value = res.repos || []
  } catch {
    repos.value = []
  } finally {
    reposLoading.value = false
  }
}

async function selectRepo(r: GitHubRepo) {
  form.value.name = r.name
  form.value.repo_url = r.clone_url
  form.value.branch = r.default_branch || 'main'
  branches.value = [form.value.branch]

  const [owner, repoName] = r.full_name.split('/')
  if (owner && repoName) {
    branchesLoading.value = true
    try {
      const res = await apiFetch<{ branches: string[] }>(`/api/github/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repoName)}/branches`)
      if (res.branches && res.branches.length > 0) {
        branches.value = res.branches
      }
    } catch {
      // keep default branch
    } finally {
      branchesLoading.value = false
    }
  }
}

onMounted(async () => {
  ready.value = false
  errorMsg.value = ''
  showEnvPaste.value = false
  showDbPicker.value = false
  envPasteText.value = ''
  repoQuery.value = ''
  branches.value = []

  const projId = Number(route.params.id || 0)
  const [pRes, tRes, ghRes, listRes] = await Promise.all([
    apiFetch<{ presets: any[] }>('/api/stacks/env-presets').catch(() => ({ presets: [] })),
    apiFetch<{ targets: StackBindTarget[] }>('/api/stacks/targets').catch(() => ({ targets: [] })),
    apiFetch<{ connected: boolean; panel_public_url: string }>('/api/github/status').catch(() => ({ connected: false, panel_public_url: '' })),
    projId > 0 ? apiFetch<{ projects: GitProject[] }>('/api/git/projects').catch(() => ({ projects: [] })) : Promise.resolve({ projects: [] }),
  ])

  dbPresets.value = pRes.presets || []
  phpStacks.value = (tRes.targets || []).filter(t => t.site_type === 'php')
  githubConnected.value = Boolean(ghRes.connected)
  savedPublicUrl.value = ghRes.panel_public_url || ''

  if (projId > 0) {
    const found = (listRes.projects || []).find(x => x.id === projId) || null
    if (!found) {
      emit('toast', `未找到 ID=${projId} 的部署项目`, 'err')
      router.replace('/deploy')
      return
    }
    editingProject.value = found
  }

  const inferredPub = savedPublicUrl.value || (!window.location.hostname.match(/^(127\.0\.0\.1|localhost)$/) ? window.location.origin : '')

  if (editingProject.value) {
    usePicker.value = false
    const p = editingProject.value
    form.value = {
      name: p.name,
      repo_url: p.repo_url,
      branch: p.branch || 'main',
      root_dir: p.root_dir || '',
      framework: p.framework || 'auto',
      install_cmd: p.install_cmd || '',
      build_cmd: p.build_cmd || '',
      start_cmd: p.start_cmd || '',
      output_dir: p.output_dir || 'dist',
      container_port: p.container_port || 3000,
      mem_limit_mb: (p as any).mem_limit_mb || 512,
      volumes: ((p as any).volumes || []).map((v: any) => ({ host_path: v.host_path, container_path: v.container_path, read_only: Boolean(v.read_only) })),
      php_version: p.php_version || '8.2',
      rewrite_preset: p.rewrite_preset || 'default',
      env_vars: (p.env_vars || []).map(e => ({ ...e })),
      git_token: '',
      auto_deploy: p.auto_deploy,
      domainsText: (p.site?.domains || []).join('\n'),
      tls_mode: (p.site?.tls_mode as any) || 'auto',
      deploy_now: false,
      install_webhook: false,
      public_url: inferredPub,
    }
  } else {
    usePicker.value = githubConnected.value
    form.value = {
      name: '',
      repo_url: '',
      branch: 'main',
      root_dir: '',
      framework: 'auto',
      install_cmd: '',
      build_cmd: '',
      start_cmd: '',
      output_dir: 'dist',
      container_port: 3000,
      mem_limit_mb: 512,
      volumes: [],
      php_version: '8.2',
      rewrite_preset: 'default',
      env_vars: [],
      git_token: '',
      auto_deploy: true,
      domainsText: '',
      tls_mode: 'auto',
      deploy_now: true,
      install_webhook: githubConnected.value && !!inferredPub,
      public_url: inferredPub,
    }
    if (githubConnected.value) {
      loadGitHubRepos()
    }
  }
  ready.value = true
})

function applyEnvPaste() {
  const lines = envPasteText.value.split(/\r?\n/)
  for (const raw of lines) {
    const line = raw.trim()
    if (!line || line.startsWith('#')) continue
    const idx = line.indexOf('=')
    if (idx <= 0) continue
    const k = line.slice(0, idx).trim()
    let v = line.slice(idx + 1).trim()
    if ((v.startsWith('"') && v.endsWith('"')) || (v.startsWith("'") && v.endsWith("'"))) {
      v = v.slice(1, -1)
    }
    const existing = form.value.env_vars.find(e => e.key === k)
    if (existing) existing.value = v
    else form.value.env_vars.push({ key: k, value: v })
  }
  envPasteText.value = ''
  showEnvPaste.value = false
}

function applyDbPreset(preset: { env_vars: EnvVar[] }) {
  for (const ev of preset.env_vars) {
    const existing = form.value.env_vars.find(e => e.key === ev.key)
    if (existing) existing.value = ev.value
    else form.value.env_vars.push({ key: ev.key, value: ev.value })
  }
  showDbPicker.value = false
}

async function handleSave() {
  saving.value = true
  errorMsg.value = ''
  try {
    const domains = form.value.domainsText.split(/[\n,\s]+/).map(s => s.trim()).filter(Boolean)
    const payload = {
      name: form.value.name.trim(),
      repo_url: form.value.repo_url.trim(),
      branch: form.value.branch.trim() || 'main',
      root_dir: form.value.root_dir.trim(),
      framework: form.value.framework,
      install_cmd: form.value.install_cmd.trim(),
      build_cmd: form.value.build_cmd.trim(),
      start_cmd: form.value.start_cmd.trim(),
      output_dir: form.value.output_dir.trim() || 'dist',
      container_port: Number(form.value.container_port) || 3000,
      mem_limit_mb: Number(form.value.mem_limit_mb) || 512,
      volumes: form.value.volumes.filter(v => v.host_path.trim() && v.container_path.trim()),
      php_version: form.value.php_version,
      rewrite_preset: form.value.rewrite_preset,
      env_vars: form.value.env_vars.filter(e => e.key.trim()),
      git_token: form.value.git_token.trim(),
      auto_deploy: form.value.auto_deploy,
      domains,
      tls_mode: form.value.tls_mode,
      deploy_now: form.value.deploy_now,
      install_webhook: form.value.install_webhook,
      public_url: form.value.public_url.trim(),
    }
    if (editingProject.value) {
      const res = await apiFetch<{ project: GitProject }>(`/api/git/projects/${editingProject.value.id}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      })
      emit('toast', `项目 ${res.project.name} 已更新`)
      router.push('/deploy')
    } else {
      const res = await apiFetch<{ project: GitProject; deployment?: { id: number }; webhook_message?: string }>('/api/git/projects', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      const baseMsg = res.deployment ? `已导入 ${res.project.name} 并开始首次构建` : `已导入项目 ${res.project.name}`
      const fullMsg = res.webhook_message ? `${baseMsg}（${res.webhook_message}）` : baseMsg
      emit('toast', fullMsg)
      if (res.deployment?.id && res.project?.id) {
        router.push({ path: '/deploy', query: { openLog: String(res.project.id), deployId: String(res.deployment.id) } })
      } else {
        router.push('/deploy')
      }
    }
  } catch (e: any) {
    errorMsg.value = e.message || '保存失败'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <div class="space-y-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
        @click="router.push('/deploy')"
      >
        <ArrowLeft class="h-3.5 w-3.5" /> 返回 Git 自动部署
      </button>
      <span class="text-xs text-slate-400">{{ editingProject ? `编辑项目 #${editingProject.id}` : '导入仓库并配置自动构建' }}</span>
    </div>

    <PageSkeleton v-if="!ready" variant="settings" />

    <div v-else class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex items-center justify-between border-b border-slate-100 px-6 py-4">
        <div class="flex items-center gap-2.5">
          <div class="flex h-8 w-8 items-center justify-center rounded-xl bg-slate-900 text-white">
            <GitBranch class="h-4 w-4" />
          </div>
          <div>
            <h2 class="text-sm font-semibold text-slate-900">{{ editingProject ? `编辑项目 · ${editingProject.name}` : '导入 GitHub 项目' }}</h2>
            <p class="text-xs text-slate-500">像 Vercel 一样选择仓库与分支，自动构建并签发 HTTPS</p>
          </div>
        </div>
      </div>

      <div class="space-y-5 p-6">
        <div v-if="errorMsg" class="rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700">
          {{ errorMsg }}
        </div>

        <!-- Vercel-style GitHub Repo Picker -->
        <div v-if="!editingProject && githubConnected && usePicker" class="rounded-2xl border border-slate-200 bg-slate-50/60 p-4">
          <div class="mb-2.5 flex items-center justify-between">
            <span class="text-xs font-semibold text-slate-800">从你的 GitHub 仓库选择导入</span>
            <div class="flex items-center gap-2">
              <button type="button" class="inline-flex items-center gap-1 text-[11px] text-slate-500 hover:text-slate-900" @click="loadGitHubRepos">
                <RefreshCw class="h-3 w-3" :class="{ 'animate-spin': reposLoading }" /> 刷新
              </button>
              <button type="button" class="text-[11px] font-medium text-slate-600 underline hover:text-slate-900" @click="usePicker = false">
                手动填 URL
              </button>
            </div>
          </div>

          <div class="relative mb-2.5">
            <Search class="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
            <input
              v-model="repoQuery"
              placeholder="搜索你的公开 / 私有仓库..."
              class="w-full rounded-xl border border-slate-200 bg-white py-1.5 pr-3 pl-8 text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>

          <div class="max-h-48 divide-y divide-slate-100 overflow-y-auto rounded-xl border border-slate-200 bg-white">
            <div v-if="reposLoading" class="py-6 text-center text-xs text-slate-400">正在拉取 GitHub 仓库列表...</div>
            <div v-else-if="filteredRepos.length === 0" class="py-6 text-center text-xs text-slate-400">未匹配到仓库</div>
            <div
              v-for="r in filteredRepos"
              :key="r.id"
              class="flex cursor-pointer items-center justify-between px-3 py-2 text-xs transition hover:bg-slate-50"
              :class="form.repo_url === r.clone_url ? 'bg-slate-900/5' : ''"
              @click="selectRepo(r)"
            >
              <div class="min-w-0 flex-1 pr-3">
                <div class="flex items-center gap-1.5">
                  <Lock v-if="r.private" class="h-3 w-3 shrink-0 text-amber-600" />
                  <Globe v-else class="h-3 w-3 shrink-0 text-slate-400" />
                  <span class="truncate font-mono font-medium text-slate-900">{{ r.full_name }}</span>
                  <span v-if="r.language" class="rounded bg-slate-100 px-1.5 py-0.2 text-[10px] text-slate-500">{{ r.language }}</span>
                </div>
                <div v-if="r.description" class="mt-0.5 truncate text-[11px] text-slate-400">{{ r.description }}</div>
              </div>
              <button
                type="button"
                class="shrink-0 rounded-lg px-2.5 py-1 text-[11px] font-medium"
                :class="form.repo_url === r.clone_url ? 'bg-slate-900 text-white' : 'border border-slate-200 bg-white text-slate-700 hover:border-slate-900'"
              >
                {{ form.repo_url === r.clone_url ? '已选择' : '选择' }}
              </button>
            </div>
          </div>
        </div>

        <!-- Repo & Branch -->
        <div class="space-y-3.5 rounded-2xl border border-slate-200 bg-slate-50/50 p-4">
          <div>
            <div class="mb-1 flex items-center justify-between">
              <label class="text-xs font-medium text-slate-700">Git 仓库地址 *</label>
              <button
                v-if="!editingProject && githubConnected && !usePicker"
                type="button"
                class="text-[11px] font-medium text-slate-700 underline"
                @click="usePicker = true; loadGitHubRepos()"
              >
                返回 GitHub 仓库列表选择
              </button>
            </div>
            <input
              v-model="form.repo_url"
              placeholder="https://github.com/username/my-app.git"
              class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>

          <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">项目名称</label>
              <input v-model="form.name" placeholder="留空自动提取" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs focus:border-slate-900 focus:outline-none" />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">
                构建分支 <span v-if="branchesLoading" class="text-[10px] text-slate-400">(拉取中...)</span>
              </label>
              <select
                v-if="branches.length > 0"
                v-model="form.branch"
                class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              >
                <option v-for="b in branches" :key="b" :value="b">{{ b }}</option>
              </select>
              <input v-else v-model="form.branch" placeholder="main" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none" />
            </div>
            <div>
              <label class="mb-1 block text-xs font-medium text-slate-700">子目录（可选）</label>
              <input v-model="form.root_dir" placeholder="如 web 或留空" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none" />
            </div>
          </div>

          <div v-if="!githubConnected">
            <label class="mb-1 flex items-center gap-1 text-xs font-medium text-slate-700">
              <KeyRound class="h-3.5 w-3.5" /> 私有仓库 Token（可选，已授权 GitHub 账号时自动免填）
            </label>
            <input
              v-model="form.git_token"
              type="password"
              :placeholder="editingProject?.has_git_token ? '已配置项目 Token（留空保持不变）' : 'ghp_xxxxxxxxxxxx（公开仓库留空）'"
              class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <!-- Domains & HTTPS -->
        <div class="grid grid-cols-1 gap-3.5 sm:grid-cols-3">
          <div class="sm:col-span-2">
            <label class="mb-1 block text-xs font-medium text-slate-700">绑定域名（自动创建 Caddy 站点与 HTTPS）</label>
            <input
              v-model="form.domainsText"
              placeholder="app.example.com（多个用逗号分隔）"
              class="w-full rounded-xl border border-slate-200 px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">HTTPS 证书</label>
            <select v-model="form.tls_mode" class="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs">
              <option value="auto">自动 HTTPS (推荐)</option>
              <option value="dns">DNS 泛域名</option>
              <option value="off">仅 HTTP</option>
            </select>
          </div>
        </div>

        <!-- Build Preset -->
        <div class="space-y-3.5 rounded-2xl border border-slate-200 bg-slate-50/50 p-4">
          <div class="flex items-center justify-between">
            <label class="flex items-center gap-1.5 text-xs font-semibold text-slate-800">
              <Sparkles class="h-3.5 w-3.5" /> 构建与运行模式
            </label>
            <select v-model="form.framework" class="rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium">
              <option value="auto">自动识别（推荐：Dockerfile / Node 前后端 / PHP / 静态）</option>
              <option value="node_server">Node.js 后端服务（免 Dockerfile：Express / Koa / Nest / Next）</option>
              <option value="node_static">Node 前端静态（Vue / Vite / React / Astro）</option>
              <option value="php">PHP 项目（自动软链 + php-fpm）</option>
              <option value="docker">Dockerfile 容器（蓝绿零停机切流）</option>
              <option value="static">纯静态 HTML（免构建直接发布）</option>
            </select>
          </div>

          <div v-if="form.framework === 'auto' || form.framework === 'node_static' || form.framework === 'node_server'" class="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label class="mb-1 block text-[11px] font-medium text-slate-600">Install 命令（留空自动）</label>
              <input v-model="form.install_cmd" placeholder="npm ci / pnpm install" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
            </div>
            <div>
              <label class="mb-1 block text-[11px] font-medium text-slate-600">Build 命令（后端无构建可留空）</label>
              <input v-model="form.build_cmd" placeholder="npm run build" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
            </div>
            <div v-if="form.framework !== 'node_server'">
              <label class="mb-1 block text-[11px] font-medium text-slate-600">静态输出目录</label>
              <input v-model="form.output_dir" placeholder="dist" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
            </div>
            <div v-else>
              <label class="mb-1 block text-[11px] font-medium text-slate-600">Start 启动命令（留空自动识别）</label>
              <input v-model="form.start_cmd" placeholder="node app.js / npm start" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
            </div>
          </div>

          <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label class="mb-1 block text-[11px] font-medium text-slate-600">Monorepo 子目录（留空为仓库根目录）</label>
              <input v-model="form.root_dir" placeholder="如 apps/web 或 packages/api" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
            </div>
            <div v-if="form.framework === 'auto' || form.framework === 'node_server' || form.framework === 'docker'">
              <label class="mb-1 block text-[11px] font-medium text-slate-600">服务监听端口（Node / Docker）</label>
              <input v-model.number="form.container_port" type="number" min="1" max="65535" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
            </div>
            <div v-if="form.framework === 'auto' || form.framework === 'node_server' || form.framework === 'docker'">
              <label class="mb-1 block text-[11px] font-medium text-slate-600">容器内存上限（MB）</label>
              <div class="flex items-center gap-1.5">
                <input v-model.number="form.mem_limit_mb" type="number" min="64" max="32768" step="64" class="w-24 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
                <button v-for="m in [256, 512, 1024, 2048]" :key="m" type="button" class="rounded border border-slate-200 bg-white px-1.5 py-1 font-mono text-[10px] text-slate-600 hover:border-slate-900" @click="form.mem_limit_mb = m">{{ m >= 1024 ? (m/1024) + 'G' : m + 'M' }}</button>
              </div>
            </div>
          </div>

          <div v-if="form.framework === 'auto'">
            <label class="mb-1 block text-[11px] font-medium text-slate-600">Start 启动命令（Node 后端留空自动识别）</label>
            <input v-model="form.start_cmd" placeholder="如 node app.js 或留空" class="w-full max-w-md rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
          </div>

          <!-- Persistent Volumes for Docker / Node Server deployments -->
          <div v-if="form.framework === 'auto' || form.framework === 'node_server' || form.framework === 'docker'" class="border-t border-slate-200/80 pt-3">
            <div class="mb-1.5 flex items-center justify-between">
              <div>
                <span class="text-[11px] font-semibold text-slate-700">持久化挂载卷（Volumes，发版重建不丢上传文件与本地数据）</span>
              </div>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-700 hover:border-slate-900"
                @click="form.volumes.push({ host_path: 'data', container_path: '/app/data', read_only: false })"
              >
                <Plus class="h-3 w-3" /> 添加挂载卷
              </button>
            </div>
            <div v-if="form.volumes.length === 0" class="text-[11px] text-slate-400">
              未配置挂载卷（填写相对名如 <code class="font-mono">uploads</code> 将自动持久化到 <code class="font-mono">apps/git-ID/uploads</code>，也可填绝对路径）
            </div>
            <div v-for="(vm, idx) in form.volumes" :key="idx" class="mb-2 flex flex-wrap items-center gap-2">
              <input v-model="vm.host_path" placeholder="宿主机路径或相对名 (如 uploads)" class="min-w-[150px] flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
              <span class="text-slate-400">:</span>
              <input v-model="vm.container_path" placeholder="容器内路径 (如 /app/uploads)" class="min-w-[150px] flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs" />
              <label class="flex shrink-0 cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2 py-1.5 text-[11px] text-slate-600">
                <input v-model="vm.read_only" type="checkbox" class="rounded border-slate-300" /> 只读
              </label>
              <button type="button" class="rounded p-1 text-slate-400 hover:text-red-600" @click="form.volumes.splice(idx, 1)">
                <Trash2 class="h-4 w-4" />
              </button>
            </div>
          </div>

          <div v-if="form.framework === 'php' || form.framework === 'auto'" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-[11px] font-medium text-slate-600">PHP 环境栈 / 版本</label>
              <select v-model="form.php_version" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs">
                <optgroup v-if="phpStacks.length > 0" label="环境工坊 PHP 栈（推荐）">
                  <option v-for="t in phpStacks" :key="t.stack_name" :value="'stack:' + t.stack_name">
                    环境栈：{{ t.label }} ({{ t.container }})
                  </option>
                </optgroup>
                <optgroup label="共享 PHP 运行时">
                  <option value="8.2">共享 PHP 8.2</option>
                  <option value="8.3">共享 PHP 8.3</option>
                </optgroup>
              </select>
            </div>
            <div>
              <label class="mb-1 block text-[11px] font-medium text-slate-600">PHP 伪静态预设</label>
              <select v-model="form.rewrite_preset" class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs">
                <option value="default">默认 / Laravel</option>
                <option value="thinkphp">ThinkPHP</option>
                <option value="wordpress">WordPress</option>
              </select>
            </div>
          </div>
        </div>

        <!-- Environment Variables -->
        <div class="rounded-2xl border border-slate-200 p-4">
          <div class="mb-2.5 flex items-center justify-between">
            <div>
              <h3 class="text-xs font-semibold text-slate-800">环境变量 (Environment Variables)</h3>
              <p class="text-[11px] text-slate-500">构建期与运行期自动注入 `.env` 与容器环境</p>
            </div>
            <div class="flex items-center gap-2">
              <button
                v-if="dbPresets.length > 0"
                type="button"
                class="inline-flex items-center gap-1 rounded-lg border border-emerald-200 bg-emerald-50 px-2.5 py-1 text-[11px] font-medium text-emerald-800 hover:bg-emerald-100"
                @click="showDbPicker = !showDbPicker"
              >
                <Database class="h-3 w-3" /> 关联已有数据库 ({{ dbPresets.length }})
              </button>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-[11px] font-medium text-slate-600 hover:border-slate-900 hover:text-slate-900"
                @click="showEnvPaste = !showEnvPaste"
              >
                <ClipboardPaste class="h-3 w-3" /> 粘贴 .env
              </button>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:border-slate-900"
                @click="form.env_vars.push({ key: '', value: '' })"
              >
                <Plus class="h-3 w-3" /> 添加变量
              </button>
            </div>
          </div>

          <div v-if="showDbPicker && dbPresets.length > 0" class="mb-3 flex flex-wrap gap-1.5 rounded-xl border border-emerald-200 bg-emerald-50/50 p-3">
            <span class="w-full text-[11px] font-medium text-emerald-900">点击即可一键注入内网连接地址与随机强密码：</span>
            <button
              v-for="pr in dbPresets"
              :key="pr.id"
              type="button"
              class="rounded-lg border border-emerald-200 bg-white px-2.5 py-1 font-mono text-[11px] text-emerald-800 hover:bg-emerald-600 hover:text-white"
              @click="applyDbPreset(pr)"
            >
              + {{ pr.label }}
            </button>
          </div>

          <div v-if="showEnvPaste" class="mb-3 space-y-2 rounded-xl bg-slate-50 p-3">
            <textarea
              v-model="envPasteText"
              rows="4"
              placeholder="VITE_API_URL=https://api.example.com&#10;NODE_ENV=production"
              class="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-2 font-mono text-xs"
            />
            <button type="button" class="rounded-lg bg-slate-900 px-3 py-1 text-xs font-medium text-white" @click="applyEnvPaste">
              解析并填入
            </button>
          </div>

          <div v-if="form.env_vars.length === 0" class="py-2 text-center text-[11px] text-slate-400">
            暂未配置环境变量
          </div>
          <div v-for="(ev, idx) in form.env_vars" :key="idx" class="mb-2 flex items-center gap-2">
            <input v-model="ev.key" placeholder="KEY" class="w-2/5 rounded-lg border border-slate-200 px-2.5 py-1.5 font-mono text-xs" />
            <input v-model="ev.value" placeholder="VALUE" class="flex-1 rounded-lg border border-slate-200 px-2.5 py-1.5 font-mono text-xs" />
            <button type="button" class="rounded p-1.5 text-slate-400 hover:text-red-600" @click="form.env_vars.splice(idx, 1)">
              <Trash2 class="h-4 w-4" />
            </button>
          </div>
        </div>

        <!-- Auto Webhook Installation -->
        <div class="space-y-2.5 rounded-2xl border border-slate-200 bg-slate-50/40 p-4">
          <label class="flex cursor-pointer items-center gap-2 text-xs font-medium text-slate-800">
            <input v-model="form.auto_deploy" type="checkbox" class="rounded border-slate-300" />
            收到 GitHub Push Webhook 时自动部署（仅匹配当前分支）
          </label>

          <div v-if="!editingProject && githubConnected" class="space-y-2 pt-1">
            <label class="flex cursor-pointer items-center gap-2 text-xs text-slate-700">
              <input v-model="form.install_webhook" type="checkbox" class="rounded border-slate-300" />
              <Webhook class="h-3.5 w-3.5 text-slate-600" />
              导入后自动调用 GitHub API 在仓库中安装 Webhook（免手动配置）
            </label>
            <div v-if="form.install_webhook">
              <input
                v-model="form.public_url"
                placeholder="面板公网地址，如 https://panel.yourdomain.com（GitHub 回调此地址）"
                class="w-full rounded-lg border border-slate-200 bg-white px-3 py-1.5 font-mono text-xs"
              />
            </div>
          </div>
        </div>
      </div>

      <div class="flex items-center justify-between border-t border-slate-200 bg-slate-50 px-6 py-3.5">
        <label v-if="!editingProject" class="flex cursor-pointer items-center gap-2 text-xs text-slate-700">
          <input v-model="form.deploy_now" type="checkbox" class="rounded border-slate-300" />
          保存后立即触发首次部署
        </label>
        <span v-else class="text-xs text-slate-400">保存后可点击“立即部署”生效</span>

        <div class="flex items-center gap-2.5">
          <button type="button" class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100" @click="router.push('/deploy')">
            取消
          </button>
          <button
            type="button"
            :disabled="saving"
            class="rounded-xl bg-slate-900 px-5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="handleSave"
          >
            {{ saving ? '处理中...' : editingProject ? '保存配置' : '导入项目' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
