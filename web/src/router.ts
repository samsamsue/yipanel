import { createRouter, createWebHashHistory, type RouteRecordRaw } from 'vue-router'
import { syncDocumentTitle } from './composables/theme'

const routes: RouteRecordRaw[] = [
  { path: '/', redirect: '/overview' },
  {
    path: '/overview',
    name: 'overview',
    component: () => import('./views/OverviewView.vue'),
    meta: { title: '仪表盘', subtitle: '宿主机实时资源监控、容器状态与快捷入口' },
  },
  {
    path: '/sites',
    name: 'sites',
    component: () => import('./views/SitesView.vue'),
    meta: { title: '站点管理', subtitle: '管理反向代理、静态站与环境栈应用站点，自动签发 HTTPS 证书并支持热重载' },
  },
  {
    path: '/sites/new',
    name: 'site-new',
    component: () => import('./views/SiteEditorView.vue'),
    meta: { title: '新建站点', subtitle: '配置域名、反向代理或绑定环境栈，自动校验 Caddyfile 并零停机生效' },
  },
  {
    path: '/sites/:id/edit',
    name: 'site-edit',
    component: () => import('./views/SiteEditorView.vue'),
    meta: { title: '编辑站点', subtitle: '修改域名、路由规则、HTTPS 证书或访问控制，失败自动回滚' },
  },
  {
    path: '/deploy',
    name: 'deploy',
    component: () => import('./views/DeployView.vue'),
    meta: { title: 'Git 自动部署', subtitle: '连接 GitHub 仓库，Push 即自动构建并零停机上线（支持静态站、Node、PHP、Dockerfile）' },
  },
  {
    path: '/deploy/new',
    name: 'deploy-new',
    component: () => import('./views/DeployProjectView.vue'),
    meta: { title: '导入 Git 仓库', subtitle: '从 GitHub 选择仓库或手动输入地址，一键接入自动部署流水线' },
  },
  {
    path: '/deploy/:id/edit',
    name: 'deploy-edit',
    component: () => import('./views/DeployProjectView.vue'),
    meta: { title: '编辑部署项目', subtitle: '调整构建命令、运行端口、持久化卷、内存上限与环境变量' },
  },
  {
    path: '/certs',
    name: 'certs',
    component: () => import('./views/CertsView.vue'),
    meta: { title: 'SSL 证书', subtitle: '集中查看 ACME 自动签发与自定义上传的 TLS 证书到期状态' },
  },
  {
    path: '/certs/upload',
    name: 'certs-upload',
    component: () => import('./views/CertUploadView.vue'),
    meta: { title: '上传自定义证书', subtitle: '上传并校验 PEM 证书链与私钥，供任意站点一键复用' },
  },
  {
    path: '/stacks',
    name: 'stacks',
    component: () => import('./views/StacksView.vue'),
    meta: { title: '环境工坊', subtitle: '自由勾选 PHP、MySQL、Redis、MongoDB、PostgreSQL、Node.js、Python 组合生成标准 Docker Compose 环境栈' },
  },
  {
    path: '/stacks/new',
    name: 'stack-new',
    component: () => import('./views/StackBuilderView.vue'),
    meta: { title: '新建环境组合', subtitle: '按需勾选运行时与数据库多版本，自动计算内存安全预算并生成可编辑的 docker-compose.yml' },
  },
  {
    path: '/stacks/import',
    name: 'stack-import',
    component: () => import('./views/StackImportView.vue'),
    meta: { title: '导入自定义 Compose', subtitle: '粘贴任意 docker-compose.yml 与 .env，自动注入共享网络并纳入环境工坊统一编排' },
  },
  {
    path: '/stacks/:name/edit',
    name: 'stack-edit',
    component: () => import('./views/StackEditorView.vue'),
    meta: { title: '编辑环境栈配置', subtitle: '在线修改 docker-compose.yml、.env、Dockerfile 与 PHP-FPM 配置文件' },
  },
  {
    path: '/containers',
    name: 'containers',
    component: () => import('./views/ContainersView.vue'),
    meta: { title: '容器与引擎', subtitle: 'Caddy 反代核心引擎与宿主机全部 Docker 容器实时运行状态' },
  },
  {
    path: '/containers/:id/terminal',
    name: 'container-terminal',
    component: () => import('./views/ContainerTerminalView.vue'),
    meta: { title: '容器交互终端', subtitle: '在运行中容器内执行命令，支持持久工作目录、快捷指令与实时流式输出' },
  },
  {
    path: '/images',
    name: 'images',
    component: () => import('./views/ImagesView.vue'),
    meta: { title: '镜像管理', subtitle: '本地 Docker 镜像占用统计、关联容器标注、实时拉取与悬空/未使用镜像一键清理' },
  },
  {
    path: '/databases',
    name: 'databases',
    component: () => import('./views/DatabasesView.vue'),
    meta: { title: '数据库与备份', subtitle: '自动发现环境栈数据库、指定本地或远程存储备份、导出下载与 SQL 恢复' },
  },
  {
    path: '/databases/new',
    name: 'database-new',
    component: () => import('./views/DatabaseCreateView.vue'),
    meta: { title: '新建业务数据库', subtitle: '在已有 MySQL / PostgreSQL 实例中快速创建隔离的新库与专属授权账号' },
  },
  {
    path: '/databases/:stack/:type',
    name: 'database-manage',
    component: () => import('./views/DatabaseManageView.vue'),
    meta: { title: '多库与用户管理', subtitle: '同一数据库实例内新建多库隔离、独立授权账号、在线改密与单库备份' },
  },
  {
    path: '/backups/incremental',
    name: 'backups-incremental',
    component: () => import('./views/IncrementalBackupsView.vue'),
    meta: { title: '增量备份管理', subtitle: '可视化目录全量/增量恢复链 · 变更明细审计、重打基线与按时间点一键链式回放恢复' },
  },
  {
    path: '/storage',
    name: 'storage',
    component: () => import('./views/StorageView.vue'),
    meta: { title: '远程存储', subtitle: '统一管理 S3 对象存储（R2/OSS/COS/MinIO）、WebDAV、SFTP 与挂载盘异地灾备目标' },
  },
  {
    path: '/storage/new',
    name: 'storage-new',
    component: () => import('./views/StorageEditorView.vue'),
    meta: { title: '添加远程存储', subtitle: '支持 Cloudflare R2 / AWS S3 / 阿里云 OSS / WebDAV / SFTP / 本地挂载目录' },
  },
  {
    path: '/storage/:id/edit',
    name: 'storage-edit',
    component: () => import('./views/StorageEditorView.vue'),
    meta: { title: '编辑远程存储', subtitle: '调整接入点、路径或更新加密访问凭证' },
  },
  {
    path: '/storage/:id/files',
    name: 'storage-files',
    component: () => import('./views/StorageFilesView.vue'),
    meta: { title: '远程文件浏览', subtitle: '在线浏览、上传、下载、删除远程归档，或直接流式恢复到数据库' },
  },
  {
    path: '/files',
    name: 'files',
    component: () => import('./views/FilesView.vue'),
    meta: { title: '文件管理', subtitle: '受管目录沙箱浏览器 · 支持上传、安全解压、在线编辑与 www-data 权限修正' },
  },
  {
    path: '/files/edit',
    name: 'files-edit',
    component: () => import('./views/FileEditorView.vue'),
    meta: { title: '在线编辑文件', subtitle: '全页代码编辑器 · 支持 Ctrl+S 快捷保存' },
  },
  {
    path: '/cron',
    name: 'cron',
    component: () => import('./views/CronView.vue'),
    meta: { title: '计划任务', subtitle: '定时数据库与指定目录（全量/增量）备份、远程同步、HTTP 触发与 Shell 脚本' },
  },
  {
    path: '/cron/new',
    name: 'cron-new',
    component: () => import('./views/CronEditorView.vue'),
    meta: { title: '新建计划任务', subtitle: '配置 5 段 Cron 表达式与定时执行动作' },
  },
  {
    path: '/cron/:id/edit',
    name: 'cron-edit',
    component: () => import('./views/CronEditorView.vue'),
    meta: { title: '编辑计划任务', subtitle: '调整调度频率、执行目标或保留份数' },
  },
  {
    path: '/firewall',
    name: 'firewall',
    component: () => import('./views/FirewallView.vue'),
    meta: { title: '防火墙与端口', subtitle: '宿主机 UFW / firewalld 规则管理与实时 TCP/UDP 监听端口安全视图' },
  },
  {
    path: '/security/threats',
    name: 'security-threats',
    component: () => import('./views/SecurityThreatsView.vue'),
    meta: { title: '入侵与攻击分析', subtitle: '基于本地规则引擎解析 SSH / Web / 面板日志，支持正常、幽默、紧张三种态势播报与一键封禁 IP' },
  },
  {
    path: '/audit',
    name: 'audit',
    component: () => import('./views/AuditView.vue'),
    meta: { title: '审计日志', subtitle: '面板登录、站点变更、环境栈操作与安全事件完整时间线' },
  },
  {
    path: '/settings',
    component: () => import('./views/SettingsView.vue'),
    redirect: '/settings/general',
    children: [
      {
        path: 'general',
        name: 'settings-general',
        component: () => import('./views/settings/GeneralSettings.vue'),
        meta: { title: '系统设置 · 常规与镜像源', subtitle: '配置海外/国内软件源加速、ACME 邮箱与系统运行路径' },
      },
      {
        path: 'appearance',
        name: 'settings-appearance',
        component: () => import('./views/settings/AppearanceSettings.vue'),
        meta: { title: '系统设置 · 外观与主题', subtitle: '为每台服务器自定义独立配色方案、侧边栏风格与面板识别名称' },
      },
      {
        path: 'credentials',
        name: 'settings-credentials',
        component: () => import('./views/settings/CredentialsSettings.vue'),
        meta: { title: '系统设置 · 第三方凭据', subtitle: '集中管理 DNS-01 凭据与全局 GitHub 私有仓库凭据' },
      },
      {
        path: 'notifications',
        name: 'settings-notifications',
        component: () => import('./views/settings/NotificationsSettings.vue'),
        meta: { title: '系统设置 · 告警与监控', subtitle: '配置宿主机资源/容器/证书异常巡检阈值与 7 通道 Webhook 告警' },
      },
      {
        path: 'notifications/new',
        name: 'settings-notifications-new',
        component: () => import('./views/settings/WebhookEditorView.vue'),
        meta: { title: '添加告警 Webhook', subtitle: '选择通知平台与触发事件（资源告警、容器宕机、证书到期、备份失败等）' },
      },
      {
        path: 'notifications/:id/edit',
        name: 'settings-notifications-edit',
        component: () => import('./views/settings/WebhookEditorView.vue'),
        meta: { title: '编辑告警 Webhook', subtitle: '修改推送通道地址、加签密钥与订阅事件' },
      },
      {
        path: 'security',
        name: 'settings-security',
        component: () => import('./views/settings/SecuritySettings.vue'),
        meta: { title: '系统设置 · 安全与账号', subtitle: '面板 HTTPS 域名绑定、TOTP 二次验证 (2FA)、隐藏安全入口与管理员密码' },
      },
      {
        path: 'danger',
        name: 'settings-danger',
        component: () => import('./views/settings/DangerSettings.vue'),
        meta: { title: '系统设置 · 升级与维护', subtitle: '在线检查并一键升级 YiPanel、导出/恢复迁移快照，或安全退场/彻底卸载' },
      },
    ],
  },
  { path: '/:pathMatch(.*)*', redirect: '/overview' },
]

export const router = createRouter({
  history: createWebHashHistory(),
  routes,
})

router.afterEach((to) => {
  const title = (to.meta?.title as string) || 'YiPanel'
  syncDocumentTitle(title)
})
