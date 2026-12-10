<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Save, ShieldCheck } from 'lucide-vue-next'
import PageSkeleton from '../../components/PageSkeleton.vue'
import { apiFetch } from '../../api'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()
const router = useRouter()

const editId = computed(() => Number(route.params.id || 0))
const isEdit = computed(() => editId.value > 0)

const ready = ref(false)
const saving = ref(false)

const form = ref({
  name: '',
  provider: 'generic',
  url: '',
  url_masked: '',
  secret: '',
  has_secret: false,
  chat_id: '',
  events: ['backup.failed', 'storage.error', 'cron.failed', 'system.disk_high', 'system.mem_high', 'container.down', 'cert.expiring'],
  enabled: true,
})

const providers = [
  { id: 'generic', label: '通用 JSON Webhook', placeholder: 'https://example.com/api/alert', secretHint: '可选 HMAC-SHA256 签名密钥（附带 X-YiPanel-Signature-256 请求头）' },
  { id: 'feishu', label: '飞书群机器人', placeholder: 'https://open.feishu.cn/open-apis/bot/v2/hook/xxxx', secretHint: '可选飞书机器人签名校验密钥' },
  { id: 'dingtalk', label: '钉钉群机器人', placeholder: 'https://oapi.dingtalk.com/robot/send?access_token=xxxx', secretHint: '可选钉钉加签密钥（SEC...）' },
  { id: 'wecom', label: '企业微信机器人', placeholder: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=xxxx', secretHint: '企业微信机器人无需额外密钥' },
  { id: 'slack', label: 'Slack Webhook', placeholder: 'https://hooks.slack.com/services/T.../B.../...', secretHint: '无需额外密钥' },
  { id: 'discord', label: 'Discord Webhook', placeholder: 'https://discord.com/api/webhooks/12345/xxxx', secretHint: '无需额外密钥' },
  { id: 'telegram', label: 'Telegram Bot', placeholder: '输入 Bot Token（或自定义反代 sendMessage URL）', secretHint: '无需额外密钥，请在下方填写 Chat ID' },
]

const allEvents = [
  { id: 'backup.failed', label: '备份失败告警', desc: '手动或定时数据库/站点目录备份出错时立即触发' },
  { id: 'storage.error', label: '远程存储异常', desc: 'S3 / WebDAV / SFTP 上传失败、连接测试失败或远程清理失败时触发' },
  { id: 'cron.failed', label: '计划任务失败', desc: '任意计划任务（含 URL / Shell / 备份 / 清理）运行失败时触发' },
  { id: 'backup.success', label: '备份成功通知', desc: '每次备份顺利完成并同步后发送确认消息（可选）' },
  { id: 'deploy.failed', label: 'Git 自动部署失败', desc: 'GitHub 自动拉取或构建流水线失败时触发（可选）' },
]

const currentProvider = computed(() => providers.find((p) => p.id === form.value.provider) || providers[0])

function toggleEvent(evId: string) {
  const idx = form.value.events.indexOf(evId)
  if (idx >= 0) {
    form.value.events.splice(idx, 1)
  } else {
    form.value.events.push(evId)
  }
}

onMounted(async () => {
  if (isEdit.value) {
    try {
      const res = await apiFetch<{ webhook: any }>(`/api/notifications/webhooks/${editId.value}`)
      const wh = res.webhook
      form.value.name = wh.name
      form.value.provider = wh.provider
      form.value.url_masked = wh.url_masked || ''
      form.value.has_secret = Boolean(wh.has_secret)
      form.value.chat_id = wh.chat_id || ''
      form.value.events = Array.isArray(wh.events) ? [...wh.events] : []
      form.value.enabled = Boolean(wh.enabled)
    } catch (e: any) {
      emit('toast', e.message || '加载通道失败', 'err')
      router.push('/settings/notifications')
      return
    }
  }
  ready.value = true
})

async function save() {
  if (!form.value.name.trim()) {
    emit('toast', '请填写通道名称', 'err')
    return
  }
  if (!isEdit.value && !form.value.url.trim()) {
    emit('toast', '请填写 Webhook URL 或 Bot Token', 'err')
    return
  }
  if (form.value.events.length === 0) {
    emit('toast', '请至少订阅一个触发事件', 'err')
    return
  }
  saving.value = true
  try {
    const payload = {
      name: form.value.name.trim(),
      provider: form.value.provider,
      url: form.value.url.trim(),
      secret: form.value.secret.trim(),
      chat_id: form.value.chat_id.trim(),
      events: form.value.events,
      enabled: form.value.enabled,
    }
    if (isEdit.value) {
      await apiFetch(`/api/notifications/webhooks/${editId.value}`, {
        method: 'PUT',
        body: JSON.stringify(payload),
      })
      emit('toast', '告警通道已更新')
    } else {
      await apiFetch('/api/notifications/webhooks', {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      emit('toast', '告警通道已创建')
    }
    router.push('/settings/notifications')
  } catch (e: any) {
    emit('toast', e.message || '保存失败', 'err')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <PageSkeleton v-if="!ready" variant="settings" />
  <div v-else class="space-y-4">
    <div class="flex items-center justify-between">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 text-xs font-medium text-slate-600 hover:text-slate-900"
        @click="router.push('/settings/notifications')"
      >
        <ArrowLeft class="h-4 w-4" /> 返回告警与 Webhook 列表
      </button>
      <span class="inline-flex items-center gap-1 text-[11px] text-emerald-700">
        <ShieldCheck class="h-3.5 w-3.5" /> URL 与签名密钥均加密存储
      </span>
    </div>

    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="space-y-5 p-6">
        <div class="grid grid-cols-1 gap-4 sm:grid-cols-2">
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">通道名称 *</label>
            <input
              v-model="form.name"
              placeholder="例如：运维飞书告警群"
              class="w-full rounded-xl border border-slate-200 px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700">推送平台 / 格式</label>
            <select
              v-model="form.provider"
              class="w-full rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
            >
              <option v-for="p in providers" :key="p.id" :value="p.id">{{ p.label }}</option>
            </select>
          </div>
        </div>

        <div>
          <label class="mb-1 block text-xs font-medium text-slate-700">
            {{ form.provider === 'telegram' ? 'Bot Token 或完整 sendMessage URL' : 'Webhook 接收地址 URL' }}
            {{ isEdit ? '（留空保持原有地址不变）' : '*' }}
          </label>
          <input
            v-model="form.url"
            :placeholder="isEdit && form.url_masked ? `当前：${form.url_masked}` : currentProvider.placeholder"
            class="w-full rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div v-if="form.provider === 'telegram'">
          <label class="mb-1 block text-xs font-medium text-slate-700">Telegram Chat ID *</label>
          <input
            v-model="form.chat_id"
            placeholder="例如：123456789 或 -1001234567890"
            class="w-full max-w-sm rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div v-if="['generic', 'feishu', 'dingtalk'].includes(form.provider)">
          <label class="mb-1 block text-xs font-medium text-slate-700">
            加签密钥 Secret {{ form.has_secret ? '（已加密保存，留空不修改）' : '（可选）' }}
          </label>
          <input
            v-model="form.secret"
            type="password"
            :placeholder="form.has_secret ? '••••••••••••••••' : currentProvider.secretHint"
            class="w-full rounded-xl border border-slate-200 px-3.5 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
          />
          <p class="mt-1 text-[11px] text-slate-400">{{ currentProvider.secretHint }}</p>
        </div>

        <!-- Event Subscriptions -->
        <div>
          <label class="mb-2 block text-xs font-semibold text-slate-800">订阅触发事件 *</label>
          <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
            <label
              v-for="ev in allEvents"
              :key="ev.id"
              class="flex cursor-pointer items-start gap-2.5 rounded-xl border p-3 transition"
              :class="
                form.events.includes(ev.id)
                  ? 'border-slate-900 bg-slate-50'
                  : 'border-slate-200 hover:border-slate-300'
              "
            >
              <input
                type="checkbox"
                :checked="form.events.includes(ev.id)"
                class="mt-0.5 rounded border-slate-300"
                @change="toggleEvent(ev.id)"
              />
              <div>
                <div class="text-xs font-semibold text-slate-900">{{ ev.label }}</div>
                <div class="mt-0.5 text-[11px] text-slate-500">{{ ev.desc }}</div>
              </div>
            </label>
          </div>
        </div>
      </div>

      <div class="flex items-center justify-between border-t border-slate-200 bg-slate-50 px-6 py-4">
        <label class="flex cursor-pointer items-center gap-2 text-xs text-slate-700">
          <input v-model="form.enabled" type="checkbox" class="rounded border-slate-300" />
          保存后立即启用告警推送
        </label>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-100"
            @click="router.push('/settings/notifications')"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="saving"
            class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-5 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            @click="save"
          >
            <Save class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存告警通道' }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
