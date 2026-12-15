<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import {
  Search,
  LayoutDashboard,
  Globe,
  GitBranch,
  ShieldCheck,
  ShieldAlert,
  Layers,
  Box,
  HardDrive,
  Database,
  Archive,
  Cloud,
  FolderOpen,
  Clock,
  Flame,
  History,
  Settings,
  Palette,
  Plus,
  SquareTerminal,
  CornerDownLeft,
} from 'lucide-vue-next'
import { apiFetch } from '../api'

const props = defineProps<{ open: boolean }>()
const emit = defineEmits<{ (e: 'close'): void }>()
const router = useRouter()

interface CmdItem {
  id: string
  group: string
  label: string
  hint?: string
  keywords: string
  to: string
  icon: any
}

const staticItems: CmdItem[] = [
  { id: 'nav-ov', group: '页面导航', label: '仪表盘', hint: '宿主机监控与概览', keywords: 'overview dashboard 仪表盘 首页 监控', to: '/overview', icon: LayoutDashboard },
  { id: 'nav-sites', group: '页面导航', label: '站点管理', hint: '反代、静态站与环境栈绑定', keywords: 'sites domain caddy 站点 域名 反代', to: '/sites', icon: Globe },
  { id: 'nav-deploy', group: '页面导航', label: 'Git 自动部署', hint: 'GitHub 仓库自动构建', keywords: 'git github deploy 自动部署', to: '/deploy', icon: GitBranch },
  { id: 'nav-certs', group: '页面导航', label: 'SSL 证书', hint: 'ACME 自动与自定义上传证书', keywords: 'ssl tls cert https 证书', to: '/certs', icon: ShieldCheck },
  { id: 'nav-stacks', group: '页面导航', label: '环境工坊', hint: 'PHP / MySQL / Redis / Node / Python', keywords: 'stacks docker compose 环境工坊 php mysql', to: '/stacks', icon: Layers },
  { id: 'nav-ctrs', group: '页面导航', label: '容器与引擎', hint: '管理运行中容器与实时日志', keywords: 'containers docker 容器', to: '/containers', icon: Box },
  { id: 'nav-imgs', group: '页面导航', label: '镜像管理', hint: '拉取与清理本地镜像', keywords: 'images docker 镜像', to: '/images', icon: HardDrive },
  { id: 'nav-dbs', group: '页面导航', label: '数据库与备份', hint: '发现数据库、多库管理与备份', keywords: 'database mysql postgres redis mongodb 数据库', to: '/databases', icon: Database },
  { id: 'nav-inc', group: '页面导航', label: '增量备份管理', hint: '目录快照链与按节点回滚', keywords: 'backup incremental snapshot 增量 备份 快照', to: '/backups/incremental', icon: Archive },
  { id: 'nav-st', group: '页面导航', label: '远程存储', hint: 'S3 / WebDAV / SFTP 异地灾备', keywords: 'storage s3 webdav sftp 远程存储 对象存储', to: '/storage', icon: Cloud },
  { id: 'nav-files', group: '页面导航', label: '文件管理', hint: '在线编辑与安全解压', keywords: 'files editor 文件', to: '/files', icon: FolderOpen },
  { id: 'nav-cron', group: '页面导航', label: '计划任务', hint: '定时备份与脚本调度', keywords: 'cron schedule 计划任务 定时', to: '/cron', icon: Clock },
  { id: 'nav-fw', group: '页面导航', label: '防火墙与端口', hint: 'UFW / firewalld 与监听端口', keywords: 'firewall ufw port 防火墙 端口', to: '/firewall', icon: Flame },
  { id: 'nav-threats', group: '页面导航', label: '入侵与攻击分析', hint: '正常 / 幽默 / 紧张三模式攻击日志分析与一键封禁', keywords: 'security attack intrusion ssh brute threat 入侵 攻击 安全 幽默 紧张 爆破 封禁', to: '/security/threats', icon: ShieldAlert },
  { id: 'nav-audit', group: '页面导航', label: '审计日志', hint: '操作与安全登录时间线', keywords: 'audit log 审计 日志', to: '/audit', icon: History },
  { id: 'nav-theme', group: '系统设置', label: '外观与主题（服务器配色与标识）', hint: '为不同服务器设置不同主题色、侧栏风格与标签名', keywords: 'theme color appearance palette skin 主题 配色 皮肤 外观 服务器标识', to: '/settings/appearance', icon: Palette },
  { id: 'nav-sec', group: '系统设置', label: '安全与账号（2FA / 面板 HTTPS）', hint: 'TOTP 二次验证、面板域名、隐藏入口', keywords: 'security 2fa totp https password 安全 密码 域名', to: '/settings/security', icon: Settings },
  { id: 'nav-noti', group: '系统设置', label: '告警与自动巡检', hint: '磁盘/内存/容器/证书监控与 Webhook', keywords: 'notify webhook monitor alert 告警 监控 通知 飞书 钉钉', to: '/settings/notifications', icon: Settings },
  { id: 'nav-mig', group: '系统设置', label: '配置迁移备份与卸载', hint: '导出/恢复配置快照、安全退场', keywords: 'migration export restore uninstall 迁移 导出 恢复 卸载', to: '/settings/danger', icon: Settings },

  { id: 'act-site', group: '快捷操作', label: '新建站点', hint: '创建反代、静态或环境栈站点', keywords: 'new create site 新建 站点', to: '/sites/new', icon: Plus },
  { id: 'act-stack', group: '快捷操作', label: '创建环境组合', hint: '勾选多版本组件生成 Compose', keywords: 'new stack compose 创建 环境组合', to: '/stacks/new', icon: Plus },
  { id: 'act-imp', group: '快捷操作', label: '导入自定义 Compose', hint: '直接粘贴 docker-compose.yml', keywords: 'import compose 导入', to: '/stacks/import', icon: Plus },
  { id: 'act-db', group: '快捷操作', label: '新建业务数据库', hint: '创建独立库与专属授权账号', keywords: 'new database create 新建 数据库', to: '/databases/new', icon: Plus },
  { id: 'act-cert', group: '快捷操作', label: '上传自定义 SSL 证书', hint: '校验并保存 PEM/KEY 供复用', keywords: 'upload cert ssl pem 上传 证书', to: '/certs/upload', icon: Plus },
  { id: 'act-storage', group: '快捷操作', label: '添加远程存储目标', hint: '接入 S3 / R2 / OSS / WebDAV / SFTP', keywords: 'add storage 添加 远程存储', to: '/storage/new', icon: Plus },
]

const dynamicItems = ref<CmdItem[]>([])
const query = ref('')
const activeIdx = ref(0)
const inputEl = ref<HTMLInputElement | null>(null)
let dynamicLoaded = false

async function loadLiveTargets() {
  if (dynamicLoaded) return
  dynamicLoaded = true
  try {
    const [sitesRes, ctrsRes, stacksRes] = await Promise.all([
      apiFetch<{ sites: any[] }>('/api/sites').catch(() => ({ sites: [] })),
      apiFetch<{ containers: any[] }>('/api/docker/containers').catch(() => ({ containers: [] })),
      apiFetch<{ stacks: any[] }>('/api/stacks').catch(() => ({ stacks: [] })),
    ])
    const items: CmdItem[] = []
    for (const s of sitesRes.sites || []) {
      items.push({
        id: `live-site-${s.id}`,
        group: '实时站点',
        label: `编辑站点：${s.name}`,
        hint: (s.domains || []).join(', '),
        keywords: `site 站点 ${s.name} ${(s.domains || []).join(' ')}`,
        to: `/sites/${s.id}/edit`,
        icon: Globe,
      })
    }
    for (const st of stacksRes.stacks || []) {
      items.push({
        id: `live-stack-${st.name}`,
        group: '实时环境栈',
        label: `编辑环境栈：${st.name}`,
        hint: `${st.running_count || 0} 个运行中服务`,
        keywords: `stack 环境栈 ${st.name}`,
        to: `/stacks/${encodeURIComponent(st.name)}/edit`,
        icon: Layers,
      })
    }
    for (const c of ctrsRes.containers || []) {
      if (c.state === 'running') {
        const cname = String(c.name || '').replace(/^\//, '')
        items.push({
          id: `live-term-${c.id}`,
          group: '容器终端直达',
          label: `打开终端：${cname}`,
          hint: c.image,
          keywords: `terminal exec shell 容器 终端 ${cname} ${c.image}`,
          to: `/containers/${encodeURIComponent(cname)}/terminal`,
          icon: SquareTerminal,
        })
      }
    }
    dynamicItems.value = items
  } catch {
    dynamicLoaded = false
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      query.value = ''
      activeIdx.value = 0
      loadLiveTargets()
      nextTick(() => inputEl.value?.focus())
    }
  },
)

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  const all = [...staticItems, ...dynamicItems.value]
  if (!q) return all.slice(0, 14)
  return all
    .filter((it) => it.label.toLowerCase().includes(q) || (it.hint || '').toLowerCase().includes(q) || it.keywords.toLowerCase().includes(q))
    .slice(0, 16)
})

watch(filtered, () => {
  activeIdx.value = 0
})

function pick(it: CmdItem) {
  emit('close')
  router.push(it.to)
}

function onKey(e: KeyboardEvent) {
  if (!props.open) return
  if (e.key === 'Escape') {
    e.preventDefault()
    emit('close')
  } else if (e.key === 'ArrowDown') {
    e.preventDefault()
    if (filtered.value.length) activeIdx.value = (activeIdx.value + 1) % filtered.value.length
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    if (filtered.value.length) activeIdx.value = (activeIdx.value - 1 + filtered.value.length) % filtered.value.length
  } else if (e.key === 'Enter') {
    const target = filtered.value[activeIdx.value]
    if (target) {
      e.preventDefault()
      pick(target)
    }
  }
}

onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <Transition name="yp-fade">
    <div
      v-if="open"
      class="fixed inset-0 z-[65] flex items-start justify-center bg-slate-900/40 px-4 pt-[12vh] backdrop-blur-[2px]"
      @click.self="emit('close')"
    >
      <div class="w-full max-w-xl overflow-hidden rounded-2xl border border-slate-200/90 bg-white shadow-2xl">
        <div class="flex items-center gap-3 border-b border-slate-100 px-4 py-3.5">
          <Search class="h-4 w-4 shrink-0 text-slate-400" />
          <input
            ref="inputEl"
            v-model="query"
            placeholder="快速跳转页面、新建操作、编辑站点或打开容器终端..."
            class="flex-1 bg-transparent text-sm text-slate-900 placeholder-slate-400 focus:outline-none"
          />
          <kbd class="rounded-md border border-slate-200 bg-slate-50 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">ESC</kbd>
        </div>

        <div class="max-h-[380px] overflow-y-auto p-2">
          <div v-if="!filtered.length" class="py-10 text-center text-xs text-slate-400">
            没有匹配「{{ query }}」的页面或资源
          </div>
          <button
            v-for="(it, idx) in filtered"
            :key="it.id"
            type="button"
            class="flex w-full items-center justify-between gap-3 rounded-xl px-3 py-2.5 text-left transition"
            :class="idx === activeIdx ? 'bg-slate-900 text-white' : 'text-slate-700 hover:bg-slate-100'"
            @mouseenter="activeIdx = idx"
            @click="pick(it)"
          >
            <div class="flex min-w-0 items-center gap-3">
              <div
                class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg"
                :class="idx === activeIdx ? 'bg-white/15 text-white' : 'bg-slate-100 text-slate-500'"
              >
                <component :is="it.icon" class="h-3.5 w-3.5" />
              </div>
              <div class="min-w-0">
                <div class="truncate text-xs font-medium">{{ it.label }}</div>
                <div v-if="it.hint" class="truncate text-[11px]" :class="idx === activeIdx ? 'text-slate-300' : 'text-slate-400'">
                  {{ it.hint }}
                </div>
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <span
                class="rounded-md px-1.5 py-0.5 text-[10px]"
                :class="idx === activeIdx ? 'bg-white/15 text-slate-200' : 'bg-slate-100 text-slate-400'"
              >
                {{ it.group }}
              </span>
              <CornerDownLeft v-if="idx === activeIdx" class="h-3.5 w-3.5 text-slate-300" />
            </div>
          </button>
        </div>

        <div class="flex items-center justify-between border-t border-slate-100 bg-slate-50/80 px-4 py-2 text-[11px] text-slate-400">
          <span>↑↓ 选择 · Enter 跳转</span>
          <span class="font-mono">⌘K / Ctrl+K</span>
        </div>
      </div>
    </div>
  </Transition>
</template>
