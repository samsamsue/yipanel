<script setup lang="ts">
import { useRoute, RouterLink, RouterView } from 'vue-router'
import { Sliders, Palette, Key, Bell, Shield, AlertTriangle } from 'lucide-vue-next'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()
const route = useRoute()

const tabs = [
  { to: '/settings/general', label: '常规与镜像源', desc: '加速源、ACME 邮箱与运行目录', icon: Sliders },
  { to: '/settings/appearance', label: '外观与主题', desc: '服务器配色、侧栏风格与识别名', icon: Palette },
  { to: '/settings/credentials', label: '第三方凭据', desc: 'DNS-01 凭据与 GitHub 私有授权', icon: Key },
  { to: '/settings/notifications', label: '告警与监控', desc: '资源巡检阈值与 7 通道 Webhook', icon: Bell },
  { to: '/settings/security', label: '安全与账号', desc: '面板 HTTPS、2FA 验证与密码', icon: Shield },
  { to: '/settings/danger', label: '升级与维护', desc: '在线升级、配置迁移与一键卸载', icon: AlertTriangle, danger: true },
]
</script>

<template>
  <div class="grid grid-cols-1 gap-6 lg:grid-cols-12">
    <aside class="lg:col-span-3">
      <nav class="sticky top-20 flex flex-row gap-1.5 overflow-x-auto rounded-2xl border border-slate-200/80 bg-white p-2 shadow-2xs lg:flex-col">
        <RouterLink
          v-for="t in tabs"
          :key="t.to"
          :to="t.to"
          class="flex shrink-0 items-start gap-2.5 rounded-xl px-3 py-2.5 text-left transition"
          :class="
            (route.path === t.to || route.path.startsWith(t.to + '/'))
              ? t.danger
                ? 'bg-red-600 text-white shadow-xs'
                : 'bg-slate-900 text-white shadow-xs'
              : t.danger
                ? 'text-red-700 hover:bg-red-50'
                : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'
          "
        >
          <component :is="t.icon" class="mt-0.5 h-4 w-4 shrink-0" />
          <div class="min-w-0">
            <div class="text-xs font-semibold">{{ t.label }}</div>
            <div class="hidden text-[10px] opacity-75 lg:block">{{ t.desc }}</div>
          </div>
        </RouterLink>
      </nav>
    </aside>

    <section class="min-w-0 lg:col-span-9">
      <RouterView @toast="(m, k) => emit('toast', m, k)" />
    </section>
  </div>
</template>
