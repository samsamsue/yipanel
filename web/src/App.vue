<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter, RouterLink, RouterView } from 'vue-router'
import {
  LayoutDashboard,
  Globe,
  GitBranch,
  ShieldCheck,
  Flame,
  Layers,
  Box,
  HardDrive,
  Database,
  Archive,
  Cloud,
  FolderOpen,
  Clock,
  History,
  Settings,
  LogOut,
  Menu,
  X,
  Search,
  Bell,
  PanelLeftClose,
  PanelLeftOpen,
  ChevronRight,
  CheckCircle2,
  AlertCircle,
  Eye,
  EyeOff,
  Palette,
} from 'lucide-vue-next'
import { apiFetch } from './api'
import { themeState, commitSavedAppearance } from './composables/theme'
import PageSkeleton from './components/PageSkeleton.vue'
import ConfirmDialog from './components/ConfirmDialog.vue'
import CommandPalette from './components/CommandPalette.vue'

const route = useRoute()
const router = useRouter()

const booting = ref(true)
const initialized = ref(true)
const authenticated = ref(false)
const user = ref<{ username: string } | null>(null)
const devMode = ref(false)
const appVersion = ref('1.0.0')
const mobileMenuOpen = ref(false)
const paletteOpen = ref(false)
const sidebarCollapsed = ref(localStorage.getItem('ypanel_sidebar_collapsed') === '1')
const showPw = ref(false)
const activeAlertCount = ref(0)
let alertTimer: any = null

const authForm = ref({ username: 'admin', password: '', totp_code: '' })
const totpRequired = ref(false)
const authBusy = ref(false)
const authErr = ref('')

interface ToastItem {
  id: number
  msg: string
  kind: 'ok' | 'err'
}
const toasts = ref<ToastItem[]>([])
let nextToastId = 1

function showToast(msg: string, kind: 'ok' | 'err' = 'ok') {
  const id = nextToastId++
  toasts.value.push({ id, msg, kind })
  if (toasts.value.length > 4) {
    toasts.value.shift()
  }
  setTimeout(() => dismissToast(id), kind === 'err' ? 5200 : 3400)
}

function dismissToast(id: number) {
  const idx = toasts.value.findIndex((t) => t.id === id)
  if (idx >= 0) toasts.value.splice(idx, 1)
}

function toggleSidebar() {
  sidebarCollapsed.value = !sidebarCollapsed.value
  try {
    localStorage.setItem('ypanel_sidebar_collapsed', sidebarCollapsed.value ? '1' : '0')
  } catch {
    // ignore
  }
}

const navGroups = [
  {
    label: '概览',
    items: [{ to: '/overview', label: '仪表盘', icon: LayoutDashboard }],
  },
  {
    label: '网站与部署',
    items: [
      { to: '/sites', label: '站点管理', icon: Globe },
      { to: '/deploy', label: 'Git 自动部署', icon: GitBranch },
      { to: '/certs', label: 'SSL 证书', icon: ShieldCheck },
    ],
  },
  {
    label: '容器与数据',
    items: [
      { to: '/stacks', label: '环境工坊', icon: Layers },
      { to: '/containers', label: '容器与引擎', icon: Box },
      { to: '/images', label: '镜像管理', icon: HardDrive },
      { to: '/databases', label: '数据库与备份', icon: Database },
      { to: '/backups/incremental', label: '增量备份', icon: Archive },
      { to: '/storage', label: '远程存储', icon: Cloud },
      { to: '/files', label: '文件管理', icon: FolderOpen },
    ],
  },
  {
    label: '运维与安全',
    items: [
      { to: '/cron', label: '计划任务', icon: Clock },
      { to: '/firewall', label: '防火墙与端口', icon: Flame },
      { to: '/audit', label: '审计日志', icon: History },
      { to: '/settings', label: '系统设置', icon: Settings },
    ],
  },
]

const sectionLabels: Record<string, { label: string; to: string }> = {
  sites: { label: '站点管理', to: '/sites' },
  deploy: { label: 'Git 自动部署', to: '/deploy' },
  certs: { label: 'SSL 证书', to: '/certs' },
  stacks: { label: '环境工坊', to: '/stacks' },
  containers: { label: '容器与引擎', to: '/containers' },
  databases: { label: '数据库与备份', to: '/databases' },
  storage: { label: '远程存储', to: '/storage' },
  files: { label: '文件管理', to: '/files' },
  cron: { label: '计划任务', to: '/cron' },
  settings: { label: '系统设置', to: '/settings/general' },
}

const pageTitle = computed(() => (route.meta?.title as string) || 'YiPanel')
const pageSubtitle = computed(() => (route.meta?.subtitle as string) || '')

const breadcrumbParent = computed(() => {
  const segs = route.path.split('/').filter(Boolean)
  if (segs.length <= 1) return null
  if (segs[0] === 'backups') return null
  const parent = sectionLabels[segs[0]]
  if (!parent || parent.to === route.path) return null
  return parent
})

async function pollAlertCount() {
  if (!authenticated.value) return
  try {
    const res = await apiFetch<{ active_alerts?: any[] }>('/api/monitor/status')
    activeAlertCount.value = (res.active_alerts || []).length
  } catch {
    // ignore
  }
}

async function checkAuth() {
  try {
    const res = await apiFetch<any>('/api/auth/status')
    initialized.value = res.initialized
    authenticated.value = res.authenticated
    user.value = res.user || null
    devMode.value = Boolean(res.dev_mode)
    if (res.version) appVersion.value = res.version
    commitSavedAppearance(res)
    if (authenticated.value) {
      pollAlertCount()
    }
  } catch {
    authenticated.value = false
  } finally {
    booting.value = false
  }
}

function onGlobalKeyDown(e: KeyboardEvent) {
  if (!authenticated.value) return
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    paletteOpen.value = !paletteOpen.value
  }
}

onMounted(() => {
  checkAuth()
  window.addEventListener('keydown', onGlobalKeyDown)
  alertTimer = setInterval(pollAlertCount, 60000)
})

onUnmounted(() => {
  window.removeEventListener('keydown', onGlobalKeyDown)
  if (alertTimer) clearInterval(alertTimer)
})

async function submitAuth() {
  authBusy.value = true
  authErr.value = ''
  try {
    const endpoint = initialized.value ? '/api/auth/login' : '/api/auth/setup'
    const res = await apiFetch<any>(endpoint, {
      method: 'POST',
      body: JSON.stringify(authForm.value),
    })
    if (res.totp_required) {
      totpRequired.value = true
      authErr.value = ''
      return
    }
    authenticated.value = true
    initialized.value = true
    totpRequired.value = false
    user.value = res.user
    authForm.value.password = ''
    authForm.value.totp_code = ''
    showToast(endpoint.endsWith('setup') ? '初始化完成，欢迎使用 YiPanel' : '登录成功')
    pollAlertCount()
  } catch (e: any) {
    authErr.value = e.message || '认证失败'
  } finally {
    authBusy.value = false
  }
}

async function logout() {
  await apiFetch('/api/auth/logout', { method: 'POST' }).catch(() => {})
  authenticated.value = false
  user.value = null
  activeAlertCount.value = 0
}
</script>

<template>
  <!-- Booting Shell Skeleton -->
  <div v-if="booting" class="flex min-h-screen bg-slate-50" aria-busy="true" aria-label="正在加载 YiPanel">
    <aside class="hidden w-56 shrink-0 flex-col border-r border-slate-200/80 bg-white md:flex">
      <div class="flex items-center gap-2.5 border-b border-slate-100 px-5 py-4">
        <div class="sk h-8 w-8 rounded-xl" />
        <div class="space-y-1.5">
          <div class="sk h-3.5 w-16 rounded" />
          <div class="sk h-2.5 w-10 rounded" />
        </div>
      </div>
      <div class="flex-1 space-y-5 p-3">
        <div v-for="g in 3" :key="g" class="space-y-1.5">
          <div class="sk mx-3 h-2.5 w-14 rounded" />
          <div v-for="i in 3" :key="i" class="sk h-8 w-full rounded-xl" />
        </div>
      </div>
    </aside>
    <div class="flex min-w-0 flex-1 flex-col">
      <header class="flex items-center justify-between border-b border-slate-200/80 bg-white px-6 py-4">
        <div class="space-y-2">
          <div class="sk h-4 w-32 rounded" />
          <div class="sk h-3 w-64 rounded" />
        </div>
        <div class="sk hidden h-6 w-24 rounded-lg sm:block" />
      </header>
      <main class="mx-auto w-full max-w-6xl flex-1 p-6">
        <PageSkeleton variant="overview" />
      </main>
    </div>
  </div>

  <!-- Auth Screen (Setup / Login) -->
  <div v-else-if="!authenticated" class="yp-auth-bg flex min-h-screen items-center justify-center p-4">
    <div class="w-full max-w-sm overflow-hidden rounded-3xl border border-slate-200/90 bg-white/95 shadow-xl shadow-slate-900/5 backdrop-blur-sm">
      <div class="yp-topbar-strip h-1 w-full" />
      <div class="p-8">
      <div class="mb-6 flex items-center justify-between">
        <div class="flex items-center gap-3">
          <div class="yp-accent-bg flex h-10 w-10 items-center justify-center rounded-2xl shadow-sm">
            <Layers class="h-5 w-5" />
          </div>
          <div>
            <h1 class="text-base font-bold tracking-tight text-slate-900">YiPanel</h1>
            <p class="text-xs text-slate-500">极简容器化服务器面板</p>
          </div>
        </div>
        <span class="rounded-full bg-slate-100 px-2.5 py-0.5 font-mono text-[10px] font-medium text-slate-500">v{{ appVersion }}</span>
      </div>

      <div
        v-if="themeState.title"
        class="yp-server-badge mb-4 inline-flex max-w-full items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-semibold"
      >
        <span class="yp-server-dot h-2 w-2 shrink-0 rounded-full" />
        <span class="truncate">{{ themeState.title }}</span>
      </div>

      <h2 class="text-sm font-semibold text-slate-900">
        {{ totpRequired ? '二次安全验证 (2FA)' : initialized ? '管理员登录' : '首次启动 · 创建管理员账号' }}
      </h2>
      <p class="mt-1 text-xs text-slate-500">
        {{
          totpRequired
            ? '请输入验证器 App 上的 6 位动态口令或一次性恢复码'
            : initialized
              ? '使用 Argon2id 加密校验与防爆破限流保护'
              : '请设置初始管理员账号（密码至少 8 位）'
        }}
      </p>

      <div v-if="authErr" class="mt-4 flex items-center gap-2 rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700">
        <AlertCircle class="h-4 w-4 shrink-0" />
        <span>{{ authErr }}</span>
      </div>

      <form class="mt-5 space-y-3.5" @submit.prevent="submitAuth">
        <div v-if="!totpRequired">
          <label class="mb-1 block text-xs font-medium text-slate-700">用户名</label>
          <input
            v-model="authForm.username"
            autocomplete="username"
            required
            class="w-full rounded-xl border border-slate-200 bg-slate-50/40 px-3.5 py-2.5 text-xs transition focus:border-slate-900 focus:bg-white focus:outline-none"
          />
        </div>
        <div v-if="!totpRequired">
          <label class="mb-1 block text-xs font-medium text-slate-700">密码</label>
          <div class="relative">
            <input
              v-model="authForm.password"
              :type="showPw ? 'text' : 'password'"
              autocomplete="current-password"
              required
              :placeholder="initialized ? '请输入密码' : '至少 8 位强密码'"
              class="w-full rounded-xl border border-slate-200 bg-slate-50/40 py-2.5 pr-10 pl-3.5 text-xs transition focus:border-slate-900 focus:bg-white focus:outline-none"
            />
            <button
              type="button"
              class="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-lg p-1 text-slate-400 hover:text-slate-700"
              :title="showPw ? '隐藏密码' : '显示密码'"
              @click="showPw = !showPw"
            >
              <EyeOff v-if="showPw" class="h-3.5 w-3.5" />
              <Eye v-else class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
        <div v-if="totpRequired" class="rounded-xl border border-indigo-200 bg-indigo-50/60 p-3.5">
          <label class="mb-1.5 block text-xs font-medium text-indigo-900">二次验证码</label>
          <input
            v-model="authForm.totp_code"
            autocomplete="one-time-code"
            required
            autofocus
            placeholder="例如：123456 或 ABCD-EFGH"
            class="w-full rounded-xl border border-indigo-200 bg-white px-3.5 py-2.5 font-mono text-sm tracking-widest focus:border-slate-900 focus:outline-none"
          />
          <button
            type="button"
            class="mt-2 text-[11px] font-medium text-indigo-700 hover:underline"
            @click="totpRequired = false; authForm.totp_code = ''; authErr = ''"
          >
            ← 返回修改账号密码
          </button>
        </div>
        <button
          type="submit"
          :disabled="authBusy"
          class="w-full rounded-xl bg-slate-900 py-2.5 text-xs font-semibold text-white shadow-sm transition hover:bg-slate-800 disabled:opacity-50"
        >
          {{ authBusy ? '处理中...' : totpRequired ? '验证并登录' : initialized ? '登录面板' : '完成初始化' }}
        </button>
      </form>

      <div class="mt-6 flex items-center justify-center gap-1.5 text-[11px] text-slate-400">
        <ShieldCheck class="h-3.5 w-3.5" /> Argon2id · TOTP 2FA · 文件即配置
      </div>
      </div>
    </div>
  </div>

  <!-- Main Workspace -->
  <div v-else class="flex min-h-screen flex-col bg-slate-50">
    <!-- Global 3px Theme Identity Strip -->
    <div class="yp-topbar-strip sticky top-0 z-30 h-[3px] w-full shrink-0" />

    <div class="flex min-h-0 flex-1">
    <!-- Desktop Collapsible Sidebar -->
    <aside
      class="yp-sidebar sticky top-[3px] hidden h-[calc(100vh-3px)] shrink-0 flex-col border-r transition-all duration-200 md:flex"
      :class="sidebarCollapsed ? 'w-[68px]' : 'w-56'"
    >
      <div class="yp-sb-divider flex items-center justify-between border-b px-3.5 py-4">
        <RouterLink
          to="/overview"
          class="flex min-w-0 items-center gap-2.5"
          :title="sidebarCollapsed && themeState.title ? `YiPanel · ${themeState.title}` : undefined"
        >
          <div class="yp-sb-logo flex h-8 w-8 shrink-0 items-center justify-center rounded-xl shadow-xs">
            <Layers class="h-4 w-4" />
          </div>
          <div v-if="!sidebarCollapsed" class="min-w-0">
            <div class="yp-sb-brand truncate text-sm font-bold tracking-tight">YiPanel</div>
            <div class="yp-sb-muted truncate font-mono text-[10px]">
              {{ themeState.title || `v${appVersion}` }}
            </div>
          </div>
        </RouterLink>
        <button
          v-if="!sidebarCollapsed"
          type="button"
          class="yp-sb-item rounded-lg p-1 transition"
          title="折叠侧边栏"
          @click="toggleSidebar"
        >
          <PanelLeftClose class="h-4 w-4" />
        </button>
      </div>

      <nav class="flex-1 space-y-5 overflow-y-auto p-2.5">
        <div v-for="group in navGroups" :key="group.label">
          <div
            v-if="!sidebarCollapsed"
            class="yp-sb-muted mb-1.5 px-2.5 text-[10px] font-semibold tracking-wider uppercase"
          >
            {{ group.label }}
          </div>
          <div v-else class="yp-sb-line mx-auto my-2 h-px w-6" />
          <div class="space-y-0.5">
            <RouterLink
              v-for="item in group.items"
              :key="item.to"
              :to="item.to"
              :title="sidebarCollapsed ? item.label : undefined"
              class="flex w-full items-center rounded-xl text-xs font-medium transition"
              :class="[
                sidebarCollapsed ? 'justify-center px-0 py-2.5' : 'gap-2.5 px-2.5 py-2',
                (route.path === item.to || route.path.startsWith(item.to + '/'))
                  ? 'yp-sb-item-active shadow-xs'
                  : 'yp-sb-item',
              ]"
            >
              <component :is="item.icon" class="h-4 w-4 shrink-0" />
              <span v-if="!sidebarCollapsed" class="truncate">{{ item.label }}</span>
            </RouterLink>
          </div>
        </div>
      </nav>

      <div class="yp-sb-divider border-t p-2.5">
        <button
          v-if="sidebarCollapsed"
          type="button"
          class="yp-sb-item mb-1.5 flex w-full items-center justify-center rounded-xl py-2 transition"
          title="展开侧边栏"
          @click="toggleSidebar"
        >
          <PanelLeftOpen class="h-4 w-4" />
        </button>
        <div v-if="!sidebarCollapsed" class="yp-sb-muted mb-2 flex items-center justify-between px-2 text-xs">
          <span class="yp-sb-brand truncate font-medium">{{ user?.username }}</span>
          <span v-if="devMode" class="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] font-medium text-amber-800">DEV</span>
          <span v-else class="font-mono text-[10px] opacity-75">v{{ appVersion }}</span>
        </div>
        <button
          class="yp-sb-item flex w-full items-center rounded-xl text-xs transition"
          :class="sidebarCollapsed ? 'justify-center py-2' : 'gap-2 px-2.5 py-2'"
          :title="sidebarCollapsed ? '退出登录' : undefined"
          @click="logout"
        >
          <LogOut class="h-3.5 w-3.5 shrink-0" />
          <span v-if="!sidebarCollapsed">退出登录</span>
        </button>
      </div>
    </aside>

    <!-- Mobile Sidebar Drawer -->
    <Transition name="yp-fade">
      <div v-if="mobileMenuOpen" class="fixed inset-0 z-40 flex md:hidden">
        <div class="fixed inset-0 bg-slate-900/40 backdrop-blur-[1px]" @click="mobileMenuOpen = false" />
        <aside class="yp-sidebar relative z-10 flex w-64 flex-col border-r shadow-2xl">
          <div class="yp-sb-divider flex items-center justify-between border-b px-5 py-4">
            <div class="flex min-w-0 items-center gap-2.5">
              <div class="yp-sb-logo flex h-8 w-8 shrink-0 items-center justify-center rounded-xl">
                <Layers class="h-4 w-4" />
              </div>
              <div class="min-w-0">
                <div class="yp-sb-brand truncate text-sm font-bold">YiPanel</div>
                <div v-if="themeState.title" class="yp-sb-muted truncate text-[10px]">{{ themeState.title }}</div>
              </div>
            </div>
            <button class="yp-sb-item rounded-lg p-1" @click="mobileMenuOpen = false">
              <X class="h-4 w-4" />
            </button>
          </div>
          <nav class="flex-1 space-y-4 overflow-y-auto p-3">
            <div v-for="group in navGroups" :key="group.label">
              <div class="yp-sb-muted mb-1 px-3 text-[10px] font-semibold tracking-wider uppercase">{{ group.label }}</div>
              <div class="space-y-0.5">
                <RouterLink
                  v-for="item in group.items"
                  :key="item.to"
                  :to="item.to"
                  class="flex w-full items-center gap-2.5 rounded-xl px-3 py-2 text-xs font-medium transition"
                  :class="(route.path === item.to || route.path.startsWith(item.to + '/')) ? 'yp-sb-item-active' : 'yp-sb-item'"
                  @click="mobileMenuOpen = false"
                >
                  <component :is="item.icon" class="h-4 w-4" />
                  {{ item.label }}
                </RouterLink>
              </div>
            </div>
          </nav>
          <div class="yp-sb-divider border-t p-3">
            <button class="yp-sb-item flex w-full items-center gap-2 rounded-xl px-3 py-2 text-xs" @click="logout">
              <LogOut class="h-3.5 w-3.5" /> 退出登录
            </button>
          </div>
        </aside>
      </div>
    </Transition>

    <!-- Main Content -->
    <div class="flex min-w-0 flex-1 flex-col">
      <header class="sticky top-[3px] z-20 flex items-center justify-between gap-3 border-b border-slate-200/80 bg-white/85 px-6 py-3.5 backdrop-blur-md">
        <div class="flex min-w-0 items-center gap-3">
          <button
            class="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 md:hidden"
            @click="mobileMenuOpen = true"
          >
            <Menu class="h-5 w-5" />
          </button>
          <div class="min-w-0">
            <div class="flex items-center gap-1.5">
              <template v-if="breadcrumbParent">
                <RouterLink :to="breadcrumbParent.to" class="text-xs font-medium text-slate-400 transition hover:text-slate-700">
                  {{ breadcrumbParent.label }}
                </RouterLink>
                <ChevronRight class="h-3.5 w-3.5 shrink-0 text-slate-300" />
              </template>
              <h1 class="truncate text-[15px] font-semibold text-slate-900">{{ pageTitle }}</h1>
            </div>
            <p class="truncate text-xs text-slate-500">{{ pageSubtitle }}</p>
          </div>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <!-- Server Identity Badge (click to customize theme/name) -->
          <RouterLink
            v-if="themeState.title"
            to="/settings/appearance"
            class="yp-server-badge hidden max-w-[180px] items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-xs font-semibold transition hover:opacity-90 sm:inline-flex"
            title="点击修改服务器主题配色与识别标识"
          >
            <span class="yp-server-dot h-2 w-2 shrink-0 rounded-full" />
            <span class="truncate">{{ themeState.title }}</span>
          </RouterLink>

          <!-- Command Palette Trigger -->
          <button
            type="button"
            class="inline-flex items-center gap-2 rounded-xl border border-slate-200/90 bg-slate-50/80 px-3 py-1.5 text-xs text-slate-500 transition hover:border-slate-300 hover:bg-white hover:text-slate-800"
            title="快速搜索与跳转 (Ctrl+K)"
            @click="paletteOpen = true"
          >
            <Search class="h-3.5 w-3.5" />
            <span class="hidden sm:inline">快速跳转...</span>
            <kbd class="hidden rounded border border-slate-200 bg-white px-1.5 py-0.5 font-mono text-[10px] text-slate-400 md:inline">Ctrl K</kbd>
          </button>

          <!-- Theme Quick Switch -->
          <RouterLink
            to="/settings/appearance"
            class="rounded-xl border border-slate-200/90 bg-white p-2 text-slate-500 transition hover:border-slate-300 hover:text-slate-900"
            title="外观与主题设置"
          >
            <Palette class="h-4 w-4" />
          </RouterLink>

          <!-- Watchdog Alert Bell -->
          <button
            type="button"
            class="relative rounded-xl border border-slate-200/90 bg-white p-2 text-slate-500 transition hover:border-slate-300 hover:text-slate-900"
            :title="activeAlertCount > 0 ? `有 ${activeAlertCount} 项活跃告警，点击查看` : '系统巡检状态正常'"
            @click="router.push('/settings/notifications')"
          >
            <Bell class="h-4 w-4" :class="activeAlertCount > 0 ? 'text-red-600' : ''" />
            <span
              v-if="activeAlertCount > 0"
              class="absolute -top-1 -right-1 flex h-4 min-w-[16px] items-center justify-center rounded-full bg-red-600 px-1 font-mono text-[10px] font-bold text-white shadow-xs"
            >
              {{ activeAlertCount }}
            </span>
          </button>
        </div>
      </header>

      <main class="mx-auto w-full max-w-6xl flex-1 p-5 sm:p-6">
        <RouterView v-slot="{ Component }">
          <Transition name="yp-page" mode="out-in">
            <component :is="Component" @toast="showToast" />
          </Transition>
        </RouterView>
      </main>
    </div>
    </div>
  </div>

  <!-- Global Branded Confirm Dialog & Ctrl+K Command Palette -->
  <ConfirmDialog />
  <CommandPalette :open="paletteOpen" @close="paletteOpen = false" />

  <!-- Stackable Animated Toast Queue -->
  <div class="pointer-events-none fixed right-5 bottom-5 z-[80] flex max-w-sm flex-col items-end gap-2">
    <TransitionGroup name="yp-toast">
      <div
        v-for="t in toasts"
        :key="t.id"
        class="pointer-events-auto flex items-center gap-2.5 rounded-xl border px-3.5 py-2.5 text-xs font-medium shadow-lg backdrop-blur-md"
        :class="
          t.kind === 'err'
            ? 'border-red-500/30 bg-red-600/95 text-white'
            : 'border-slate-700/40 bg-slate-900/95 text-white'
        "
      >
        <AlertCircle v-if="t.kind === 'err'" class="h-4 w-4 shrink-0 text-red-200" />
        <CheckCircle2 v-else class="h-4 w-4 shrink-0 text-emerald-400" />
        <span class="leading-snug">{{ t.msg }}</span>
        <button
          type="button"
          class="ml-1 rounded p-0.5 opacity-60 transition hover:opacity-100"
          @click="dismissToast(t.id)"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
    </TransitionGroup>
  </div>
</template>
