<script setup lang="ts">
import { askConfirm } from '../../composables/confirm'
import { ref } from 'vue'
import { AlertTriangle, Trash2, X, Download, Upload, ArchiveRestore, ArrowUpCircle, RefreshCw, Copy, ExternalLink, CheckCircle2 } from 'lucide-vue-next'
import { apiFetch, apiUrl } from '../../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

const uninstallModal = ref(false)
const uninstallMode = ref<'keep' | 'purge'>('keep')
const uninstallForm = ref({ password: '', confirm: '' })
const uninstallBusy = ref(false)
const uninstallErr = ref('')
const uninstallDoneMsg = ref('')

function openUninstall(mode: 'keep' | 'purge') {
  uninstallMode.value = mode
  uninstallForm.value = { password: '', confirm: '' }
  uninstallErr.value = ''
  uninstallModal.value = true
}

async function submitUninstall() {
  uninstallBusy.value = true
  uninstallErr.value = ''
  try {
    const res = await apiFetch<{ message: string }>('/api/system/uninstall', {
      method: 'POST',
      body: JSON.stringify({
        mode: uninstallMode.value,
        password: uninstallForm.value.password,
        confirm: uninstallForm.value.confirm,
      }),
    })
    uninstallModal.value = false
    uninstallDoneMsg.value = res.message || '卸载任务已启动，服务即将停止。'
  } catch (e: any) {
    uninstallErr.value = e.message || '卸载触发失败'
  } finally {
    uninstallBusy.value = false
  }
}

const restoreFile = ref<File | null>(null)
const restorePassword = ref('')
const restoreBusy = ref(false)

function onPickRestoreFile(ev: Event) {
  const input = ev.target as HTMLInputElement
  restoreFile.value = input.files?.[0] || null
}

function downloadPanelBackup() {
  window.open(apiUrl('/api/system/backup/export'), '_blank')
  emit('toast', '正在导出面板配置迁移快照 (.tar.gz)...')
}

async function handleRestorePanel() {
  if (!restoreFile.value || !restorePassword.value) {
    emit('toast', '请先选择备份文件并输入当前管理员密码', 'err')
    return
  }
  if (!await askConfirm('恢复快照将覆盖当前面板数据库、站点设置、自定义证书与环境栈编排文件（恢复前会自动生成安全回滚快照）。确定继续吗？')) return
  restoreBusy.value = true
  try {
    const fd = new FormData()
    fd.append('file', restoreFile.value)
    fd.append('password', restorePassword.value)
    const resp = await fetch(apiUrl('/api/system/backup/restore'), {
      method: 'POST',
      credentials: 'same-origin',
      body: fd,
    })
    const data = await resp.json()
    if (!resp.ok) throw new Error(data?.error || `HTTP ${resp.status}`)
    restoreFile.value = null
    restorePassword.value = ''
    emit('toast', `配置快照已恢复（共 ${data.restored_files} 个文件，恢复前快照已留存于 ${data.safety_backup}），正在刷新页面...`)
    setTimeout(() => window.location.reload(), 1200)
  } catch (e: any) {
    emit('toast', e.message || '恢复面板配置失败', 'err')
  } finally {
    restoreBusy.value = false
  }
}


const updateInfo = ref<any>(null)
const checkingUpdate = ref(false)
const upgrading = ref(false)
const reconnecting = ref(false)
const downloadProxy = ref('')
const sshUpgradeCmd = 'curl -fsSL https://raw.githubusercontent.com/samsamsue/yipanel/main/deploy/get.sh | sudo bash'

async function checkForUpdates() {
  checkingUpdate.value = true
  try {
    updateInfo.value = await apiFetch<any>('/api/system/update/check')
    if (updateInfo.value?.has_update) {
      emit('toast', `发现新版本 ${updateInfo.value.latest_tag}，支持一键在线升级`)
    } else if (updateInfo.value?.message) {
      emit('toast', updateInfo.value.message)
    } else {
      emit('toast', `当前已是最新版本 v${updateInfo.value?.current_version}`)
    }
  } catch (e: any) {
    emit('toast', e.message || '检查更新失败', 'err')
  } finally {
    checkingUpdate.value = false
  }
}

async function applySelfUpgrade() {
  if (!updateInfo.value?.latest_tag) return
  const ok = await askConfirm({
    title: `升级到 ${updateInfo.value.latest_tag}`,
    message: `确定从 v${updateInfo.value.current_version} 在线升级到 ${updateInfo.value.latest_tag} 吗？\n\n升级前会自动热备数据库并留存旧版二进制（启动失败自动回滚），网站与业务容器零中断。`,
    confirmText: '立即升级',
    danger: false,
  })
  if (!ok) return
  upgrading.value = true
  try {
    const res = await apiFetch<any>('/api/system/update/apply', {
      method: 'POST',
      body: JSON.stringify({
        target_version: updateInfo.value.latest_version,
        download_proxy: downloadProxy.value.trim(),
      }),
    })
    emit('toast', res.message || '升级包已就绪')
    if (res.restarting) {
      reconnecting.value = true
      const pollStart = Date.now()
      const poll = async () => {
        if (Date.now() - pollStart > 45000) {
          reconnecting.value = false
          emit('toast', '等待重连超时，请手动刷新浏览器页面', 'err')
          return
        }
        try {
          const st = await apiFetch<any>('/api/auth/status')
          if (st?.version && st.version === res.to_version) {
            window.location.reload()
            return
          }
        } catch {
          // restarting
        }
        setTimeout(poll, 1500)
      }
      setTimeout(poll, 2500)
    }
  } catch (e: any) {
    emit('toast', e.message || '在线升级失败', 'err')
  } finally {
    upgrading.value = false
  }
}

function copySshCmd() {
  navigator.clipboard?.writeText(sshUpgradeCmd).then(
    () => emit('toast', '已复制一键升级命令'),
    () => emit('toast', '复制失败，请手动选中复制', 'err'),
  )
}

</script>

<template>
  <div class="space-y-5">
    <div v-if="uninstallDoneMsg" class="rounded-2xl border border-amber-300 bg-amber-50 p-5 text-sm text-amber-900">
      <div class="font-semibold">正在后台执行卸载</div>
      <p class="mt-1 text-xs">{{ uninstallDoneMsg }}</p>
      <p class="mt-1 text-[11px] text-amber-700">卸载日志会记录在服务器 <code class="font-mono">/tmp/ypanel-uninstall.log</code>，当前页面即将断开连接。</p>
    </div>

        <!-- One-Click Self Update -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-3 flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-2 text-slate-900">
          <ArrowUpCircle class="h-4 w-4 text-indigo-600" />
          <h2 class="text-sm font-semibold">版本检查与一键在线升级</h2>
        </div>
        <button
          type="button"
          :disabled="checkingUpdate || upgrading || reconnecting"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="checkForUpdates"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': checkingUpdate }" />
          {{ checkingUpdate ? '检查中...' : '检查 GitHub 新版本' }}
        </button>
      </div>
      <p class="text-xs leading-relaxed text-slate-500">
        升级仅替换面板单二进制并重启 <code class="font-mono">ypanel.service</code>（自动热备数据库、严格校验 <code class="font-mono">SHA256SUMS</code>、启动失败自动回滚旧版），<strong>不会触碰 Caddy 与任何业务容器，网站零中断</strong>。
      </p>

      <div v-if="reconnecting" class="mt-4 flex items-center gap-2.5 rounded-xl border border-indigo-200 bg-indigo-50 px-4 py-3 text-xs font-medium text-indigo-900">
        <RefreshCw class="h-4 w-4 animate-spin text-indigo-600" />
        <span>新版二进制已就位，正在平滑重启面板进程并自动重连刷新...</span>
      </div>

      <div v-if="updateInfo" class="mt-4 rounded-xl border border-slate-200 bg-slate-50/70 p-4 space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2 text-xs">
            <span class="rounded-md bg-white px-2 py-0.5 font-mono text-slate-700 border border-slate-200">当前 v{{ updateInfo.current_version }}</span>
            <span class="text-slate-400">→</span>
            <span
              class="rounded-md px-2 py-0.5 font-mono font-semibold"
              :class="updateInfo.has_update ? 'bg-indigo-600 text-white' : 'bg-emerald-50 text-emerald-700'"
            >
              最新 v{{ updateInfo.latest_version }}
            </span>
            <span class="font-mono text-[11px] text-slate-400">{{ updateInfo.os }}/{{ updateInfo.arch }}</span>
          </div>
          <a
            v-if="updateInfo.html_url"
            :href="updateInfo.html_url"
            target="_blank"
            rel="noopener"
            class="inline-flex items-center gap-1 text-[11px] font-medium text-indigo-600 hover:underline"
          >
            Release 说明 <ExternalLink class="h-3 w-3" />
          </a>
        </div>

        <div v-if="updateInfo.message" class="text-xs text-slate-500">{{ updateInfo.message }}</div>
        <pre v-if="updateInfo.release_notes" class="max-h-36 overflow-y-auto rounded-lg border border-slate-200 bg-white p-3 font-mono text-[11px] whitespace-pre-wrap text-slate-600">{{ updateInfo.release_notes }}</pre>

        <div v-if="updateInfo.has_update && updateInfo.can_self_upgrade" class="flex flex-wrap items-center gap-2 pt-1">
          <input
            v-model="downloadProxy"
            placeholder="可选 GitHub 加速前缀（海外 VPS 留空，国内可填如 https://ghfast.top/）"
            class="min-w-[260px] flex-1 rounded-xl border border-slate-200 bg-white px-3 py-1.5 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
          <button
            type="button"
            :disabled="upgrading || reconnecting"
            class="inline-flex items-center gap-1.5 rounded-xl bg-indigo-600 px-4 py-2 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
            @click="applySelfUpgrade"
          >
            <ArrowUpCircle class="h-3.5 w-3.5" /> {{ upgrading ? '下载校验中...' : `一键升级到 ${updateInfo.latest_tag}` }}
          </button>
        </div>
        <div v-else-if="!updateInfo.has_update" class="flex items-center gap-1.5 text-xs font-medium text-emerald-700">
          <CheckCircle2 class="h-4 w-4" /> 当前运行版本已是最新。
        </div>
      </div>

      <!-- SSH One-Line Fallback -->
      <div class="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-200/80 bg-slate-50/70 px-3.5 py-2.5">
        <div class="min-w-0 flex-1">
          <div class="text-[11px] font-medium text-slate-500">SSH 命令行一键升级（同样支持断点保护与自动回滚）</div>
          <code class="mt-0.5 block truncate font-mono text-[11px] text-slate-800">{{ sshUpgradeCmd }}</code>
        </div>
        <button
          type="button"
          class="inline-flex shrink-0 items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
          @click="copySshCmd"
        >
          <Copy class="h-3 w-3" /> 复制命令
        </button>
      </div>
    </div>

    <!-- Panel Config Migration Backup & Restore -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="mb-3 flex items-center gap-2 text-slate-900">
        <ArchiveRestore class="h-4 w-4 text-slate-700" />
        <h2 class="text-sm font-semibold">面板配置迁移备份与一键恢复</h2>
      </div>
      <p class="mb-4 text-xs leading-relaxed text-slate-500">
        导出包含 SQLite 热快照（站点、计划任务、Webhook、远程存储与加密密钥）、Caddy 配置、自定义证书与环境栈 <code class="font-mono">docker-compose.yml / .env</code> 的轻量级归档（通常仅数十 KB），换机迁移时可直接在新 VPS 一键恢复。
      </p>

      <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
        <div class="flex flex-col justify-between rounded-xl border border-slate-200 bg-slate-50/60 p-4">
          <div>
            <div class="text-xs font-semibold text-slate-900">导出面板迁移快照</div>
            <p class="mt-1 text-[11px] leading-relaxed text-slate-500">
              使用 SQLite <code class="font-mono">VACUUM INTO</code> 在线一致热备，不影响面板运行；不包含站点业务大文件与 Docker 数据卷。
            </p>
          </div>
          <button
            type="button"
            class="mt-4 inline-flex w-fit items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
            @click="downloadPanelBackup"
          >
            <Download class="h-3.5 w-3.5" /> 导出 .tar.gz 快照
          </button>
        </div>

        <div class="space-y-3 rounded-xl border border-slate-200 bg-slate-50/60 p-4">
          <div class="text-xs font-semibold text-slate-900">从迁移快照恢复面板</div>
          <input
            type="file"
            accept=".tar.gz,.tgz"
            class="block w-full text-xs text-slate-600 file:mr-2.5 file:rounded-lg file:border-0 file:bg-slate-200 file:px-3 file:py-1.5 file:text-xs file:font-medium file:text-slate-800 hover:file:bg-slate-300"
            @change="onPickRestoreFile"
          />
          <div class="flex items-center gap-2">
            <input
              v-model="restorePassword"
              type="password"
              placeholder="输入当前管理员密码确认"
              class="flex-1 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs focus:border-slate-900 focus:outline-none"
            />
            <button
              type="button"
              :disabled="restoreBusy || !restoreFile"
              class="inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-indigo-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-indigo-500 disabled:opacity-50"
              @click="handleRestorePanel"
            >
              <Upload class="h-3.5 w-3.5" /> {{ restoreBusy ? '恢复中...' : '校验并恢复' }}
            </button>
          </div>
        </div>
      </div>
    </div>

    <div class="rounded-2xl border border-red-200/80 bg-white p-6">
      <div class="mb-3 flex items-center gap-2 text-red-700">
        <AlertTriangle class="h-4 w-4" />
        <h2 class="text-sm font-semibold">危险操作 · 一键卸载 YiPanel</h2>
      </div>
      <p class="mb-5 text-xs leading-relaxed text-slate-600">
        YiPanel 采用完全可逆的文件即配置架构（标准 Caddyfile + 标准 Docker Compose），支持安全退场或彻底零残留清除，不会劫持你的服务器。
      </p>

      <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
        <div class="flex flex-col justify-between rounded-xl border border-slate-200 bg-slate-50/60 p-4">
          <div>
            <div class="text-xs font-semibold text-slate-900">安全退场（仅卸载面板）</div>
            <p class="mt-1.5 text-[11px] leading-relaxed text-slate-500">
              移除面板程序与 systemd 服务，完整保留 <code class="font-mono">www/</code>、<code class="font-mono">stacks/</code>、<code class="font-mono">caddy/</code> 及运行中容器，网站业务零中断。
            </p>
          </div>
          <button
            class="mt-4 inline-flex w-fit items-center gap-1.5 rounded-lg border border-red-200 bg-white px-3.5 py-1.5 text-xs font-medium text-red-700 hover:bg-red-50"
            @click="openUninstall('keep')"
          >
            <Trash2 class="h-3.5 w-3.5" /> 仅卸载面板
          </button>
        </div>

        <div class="flex flex-col justify-between rounded-xl border border-red-200 bg-red-50/40 p-4">
          <div>
            <div class="text-xs font-semibold text-red-800">彻底卸载（零残留清除）</div>
            <p class="mt-1.5 text-[11px] leading-relaxed text-red-700/80">
              停止并移除 <code class="font-mono">ypanel-caddy</code> / <code class="font-mono">ypanel-php*</code> 容器及整个 <code class="font-mono">/opt/ypanel</code> 目录（不会触碰你其他外部容器）。
            </p>
          </div>
          <button
            class="mt-4 inline-flex w-fit items-center gap-1.5 rounded-lg bg-red-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-red-700"
            @click="openUninstall('purge')"
          >
            <Trash2 class="h-3.5 w-3.5" /> 彻底清除全部数据
          </button>
        </div>
      </div>
    </div>

    <!-- Confirm Modal -->
    <div v-if="uninstallModal" class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4" @click.self="uninstallModal = false">
      <div class="w-full max-w-md rounded-2xl bg-white p-6 shadow-2xl">
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-2 text-red-700">
            <AlertTriangle class="h-4 w-4" />
            <h3 class="text-sm font-semibold">
              {{ uninstallMode === 'purge' ? '确认彻底清除 YiPanel 及全部数据？' : '确认卸载 YiPanel 面板程序？' }}
            </h3>
          </div>
          <button class="rounded p-1 text-slate-400 hover:text-slate-700" @click="uninstallModal = false">
            <X class="h-4 w-4" />
          </button>
        </div>

        <p class="mt-2.5 text-xs leading-relaxed text-slate-600">
          {{
            uninstallMode === 'purge'
              ? '此操作不可撤销！将移除 ypanel-caddy、ypanel-php* 容器、ypanel-net 网络以及数据目录下所有网站代码与证书。'
              : '将停止并移除 YiPanel 面板程序本身；你的网站目录、Caddy 配置文件与运行中容器将全部保留并继续提供服务。'
          }}
        </p>

        <div v-if="uninstallErr" class="mt-3 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
          {{ uninstallErr }}
        </div>

        <div class="mt-4 space-y-3">
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">管理员密码（安全校验）</label>
            <input v-model="uninstallForm.password" type="password" placeholder="请输入当前管理员密码" class="w-full rounded-xl border border-slate-200 px-3 py-2 text-xs focus:border-red-500 focus:outline-none" />
          </div>
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">
              请输入确认词 <code class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-red-600">{{ uninstallMode === 'purge' ? 'DELETE' : 'UNINSTALL' }}</code>
            </label>
            <input
              v-model="uninstallForm.confirm"
              :placeholder="uninstallMode === 'purge' ? 'DELETE' : 'UNINSTALL'"
              class="w-full rounded-xl border border-slate-200 px-3 py-2 font-mono text-xs focus:border-red-500 focus:outline-none"
            />
          </div>
        </div>

        <div class="mt-5 flex justify-end gap-2">
          <button class="rounded-xl border border-slate-200 px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50" @click="uninstallModal = false">
            取消
          </button>
          <button
            :disabled="uninstallBusy"
            class="rounded-xl bg-red-600 px-4 py-2 text-xs font-medium text-white hover:bg-red-700 disabled:opacity-50"
            @click="submitUninstall"
          >
            {{ uninstallBusy ? '提交中...' : '确认执行卸载' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
