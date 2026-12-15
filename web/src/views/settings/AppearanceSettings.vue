<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { Palette, Tag, PanelLeft, Check, RotateCcw, Save, Sparkles, Monitor, Pipette } from 'lucide-vue-next'
import { apiFetch } from '../../api'
import {
  PANEL_THEMES,
  SIDEBAR_STYLES,
  themeState,
  resolvePalette,
  derivePaletteFromHex,
  normalizeHexColor,
  applyAppearanceToDOM,
  commitSavedAppearance,
  revertPreviewAppearance,
  type PanelThemeId,
  type SidebarStyleId,
} from '../../composables/theme'

const emit = defineEmits<{ (e: 'toast', msg: string, kind?: 'ok' | 'err'): void }>()

const loading = ref(true)
const saving = ref(false)
const form = ref<{
  panel_theme: PanelThemeId
  panel_sidebar_style: SidebarStyleId
  panel_title: string
  panel_custom_color: string
}>({
  panel_theme: themeState.saved.theme,
  panel_sidebar_style: themeState.saved.sidebarStyle,
  panel_title: themeState.saved.title,
  panel_custom_color: themeState.saved.customColor,
})

const customHexInput = ref(themeState.saved.customColor)

const currentPalette = computed(() =>
  resolvePalette(form.value.panel_theme, form.value.panel_custom_color),
)
const customPalette = computed(() => derivePaletteFromHex(form.value.panel_custom_color))
const brandLabel = computed(() => form.value.panel_title.trim() || 'YiPanel')

const dirty = computed(
  () =>
    form.value.panel_theme !== themeState.saved.theme ||
    form.value.panel_sidebar_style !== themeState.saved.sidebarStyle ||
    form.value.panel_title.trim() !== themeState.saved.title ||
    (form.value.panel_theme === 'custom' &&
      form.value.panel_custom_color.toLowerCase() !== themeState.saved.customColor.toLowerCase()),
)

function previewLive() {
  applyAppearanceToDOM({
    theme: form.value.panel_theme,
    sidebarStyle: form.value.panel_sidebar_style,
    title: form.value.panel_title,
    customColor: form.value.panel_custom_color,
  })
}

function selectTheme(id: PanelThemeId) {
  form.value.panel_theme = id
  previewLive()
}

function onColorPickerInput(e: Event) {
  const hex = (e.target as HTMLInputElement).value.toLowerCase()
  form.value.panel_custom_color = hex
  customHexInput.value = hex
  form.value.panel_theme = 'custom'
  previewLive()
}

function onHexTextInput() {
  let raw = customHexInput.value.trim()
  if (raw && !raw.startsWith('#')) raw = '#' + raw
  if (/^#[0-9a-fA-F]{6}$/.test(raw)) {
    form.value.panel_custom_color = raw.toLowerCase()
    form.value.panel_theme = 'custom'
    previewLive()
  }
}

function selectSidebar(id: SidebarStyleId) {
  form.value.panel_sidebar_style = id
  previewLive()
}

function resetDefault() {
  form.value.panel_theme = 'slate'
  form.value.panel_sidebar_style = 'light'
  form.value.panel_title = ''
  previewLive()
}

async function load() {
  loading.value = true
  try {
    const res = await apiFetch<any>('/api/settings')
    commitSavedAppearance(res)
    form.value = {
      panel_theme: themeState.saved.theme,
      panel_sidebar_style: themeState.saved.sidebarStyle,
      panel_title: themeState.saved.title,
      panel_custom_color: themeState.saved.customColor,
    }
    customHexInput.value = themeState.saved.customColor
  } catch (e: any) {
    emit('toast', e.message || '加载外观设置失败', 'err')
  } finally {
    loading.value = false
  }
}

async function save() {
  if (form.value.panel_title.trim().length > 32) {
    emit('toast', '服务器识别名称最多 32 个字符', 'err')
    return
  }
  let customColor = normalizeHexColor(form.value.panel_custom_color)
  if (form.value.panel_theme === 'custom') {
    let raw = customHexInput.value.trim()
    if (raw && !raw.startsWith('#')) raw = '#' + raw
    if (!/^#[0-9a-fA-F]{6}$/.test(raw)) {
      emit('toast', '自定义色值格式无效，请输入如 #1677ff 的 6 位十六进制颜色', 'err')
      return
    }
    customColor = raw.toLowerCase()
    form.value.panel_custom_color = customColor
    customHexInput.value = customColor
  }

  saving.value = true
  try {
    const res = await apiFetch<any>('/api/settings', {
      method: 'PUT',
      body: JSON.stringify({
        panel_theme: form.value.panel_theme,
        panel_sidebar_style: form.value.panel_sidebar_style,
        panel_title: form.value.panel_title.trim(),
        panel_custom_color: customColor,
      }),
    })
    commitSavedAppearance(res)
    form.value = {
      panel_theme: themeState.saved.theme,
      panel_sidebar_style: themeState.saved.sidebarStyle,
      panel_title: themeState.saved.title,
      panel_custom_color: themeState.saved.customColor,
    }
    customHexInput.value = themeState.saved.customColor
    emit('toast', '面板主题与名称已保存，对所有浏览器生效')
  } catch (e: any) {
    emit('toast', e.message || '保存失败', 'err')
  } finally {
    saving.value = false
  }
}

onMounted(load)
onUnmounted(() => {
  revertPreviewAppearance()
})
</script>

<template>
  <div class="space-y-5">
    <!-- Live Multi-Server Preview Card -->
    <div class="overflow-hidden rounded-2xl border border-slate-200/80 bg-white">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 px-6 py-4">
        <div class="flex items-center gap-2">
          <Monitor class="h-4 w-4 text-slate-600" />
          <div>
            <h2 class="text-sm font-semibold text-slate-900">多服务器识别实时预览</h2>
            <p class="text-[11px] text-slate-500">
              主题保存在本服务器数据库中；不同机器设置不同配色与名称后，浏览器标签页图标、标题与面板皮肤都会自动区分。
            </p>
          </div>
        </div>
        <span
          v-if="dirty"
          class="inline-flex items-center gap-1 rounded-full bg-amber-50 px-2.5 py-1 text-[11px] font-medium text-amber-700 ring-1 ring-amber-200"
        >
          <Sparkles class="h-3 w-3" /> 预览中（未保存）
        </span>
      </div>

      <!-- Simulated Browser Tab + Mini Workspace -->
      <div class="bg-slate-50/70 p-5">
        <div class="mx-auto max-w-xl overflow-hidden rounded-xl border border-slate-200/90 bg-white shadow-sm">
          <!-- Browser Tab Bar -->
          <div class="flex items-center gap-2 border-b border-slate-200/80 bg-slate-100/90 px-3 pt-2">
            <div class="flex items-center gap-1.5 pb-2">
              <span class="h-2.5 w-2.5 rounded-full bg-slate-300" />
              <span class="h-2.5 w-2.5 rounded-full bg-slate-300" />
              <span class="h-2.5 w-2.5 rounded-full bg-slate-300" />
            </div>
            <div class="flex max-w-[260px] items-center gap-1.5 rounded-t-lg border border-b-0 border-slate-200/90 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700">
              <span
                class="flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded text-[8px] font-bold text-white"
                :style="{ backgroundColor: currentPalette.accent }"
              >
                Y
              </span>
              <span class="truncate">
                {{ form.panel_title.trim() ? `${form.panel_title.trim()} · 仪表盘` : '仪表盘 · YiPanel' }}
              </span>
            </div>
          </div>

          <!-- Mini Shell -->
          <div class="flex h-28">
            <div
              class="flex w-36 shrink-0 flex-col justify-between border-r p-2.5 transition-colors"
              :style="{
                backgroundColor:
                  form.panel_sidebar_style === 'dark'
                    ? currentPalette.darkSidebar
                    : form.panel_sidebar_style === 'tinted'
                      ? currentPalette.tintedSbBg
                      : '#ffffff',
                borderColor:
                  form.panel_sidebar_style === 'dark'
                    ? 'rgba(255,255,255,0.1)'
                    : form.panel_sidebar_style === 'tinted'
                      ? currentPalette.tintedSbBorder
                      : '#e2e8f0',
              }"
            >
              <div class="space-y-1.5">
                <div class="flex items-center gap-1.5">
                  <span
                    class="h-4 w-4 shrink-0 rounded-md"
                    :style="{
                      backgroundColor:
                        form.panel_sidebar_style === 'dark' ? 'rgba(255,255,255,0.2)' : currentPalette.accent,
                    }"
                  />
                  <span
                    class="truncate text-[10px] font-bold"
                    :style="{ color: form.panel_sidebar_style === 'dark' ? '#ffffff' : '#0f172a' }"
                  >
                    {{ brandLabel }}
                  </span>
                </div>
                <div
                  class="rounded-md px-2 py-1 text-[9px] font-medium text-white"
                  :style="{
                    backgroundColor:
                      form.panel_sidebar_style === 'dark' ? currentPalette.darkActive : currentPalette.accent,
                  }"
                >
                  仪表盘
                </div>
                <div
                  class="px-2 py-0.5 text-[9px]"
                  :style="{ color: form.panel_sidebar_style === 'dark' ? 'rgba(255,255,255,0.65)' : '#64748b' }"
                >
                  站点管理
                </div>
              </div>
              <div
                class="h-1.5 w-14 rounded-full opacity-40"
                :style="{ backgroundColor: form.panel_sidebar_style === 'dark' ? '#ffffff' : '#94a3b8' }"
              />
            </div>

            <div class="flex flex-1 flex-col bg-slate-50/70">
              <div class="flex items-center justify-between border-b border-slate-200/70 bg-white px-3 py-2">
                <span class="text-[10px] font-semibold text-slate-800">仪表盘</span>
                <span
                  class="rounded-md px-2 py-0.5 text-[9px] font-medium text-white"
                  :style="{ backgroundColor: currentPalette.accent }"
                >
                  主操作
                </span>
              </div>
              <div class="grid flex-1 grid-cols-3 gap-2 p-3">
                <div class="rounded-lg border border-slate-200/70 bg-white p-2">
                  <div class="h-1.5 w-8 rounded bg-slate-200" />
                  <div class="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-slate-100">
                    <div class="h-full w-2/3 rounded-full" :style="{ backgroundColor: currentPalette.accent }" />
                  </div>
                </div>
                <div class="rounded-lg border border-slate-200/70 bg-white p-2">
                  <div class="h-1.5 w-8 rounded bg-slate-200" />
                  <div class="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-slate-100">
                    <div class="h-full w-1/2 rounded-full" :style="{ backgroundColor: currentPalette.accent }" />
                  </div>
                </div>
                <div class="rounded-lg border border-slate-200/70 bg-white p-2">
                  <div class="h-1.5 w-8 rounded bg-slate-200" />
                  <div class="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-slate-100">
                    <div class="h-full w-3/4 rounded-full" :style="{ backgroundColor: currentPalette.accent }" />
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Server Identity / Brand Name -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="flex items-center gap-2">
        <Tag class="h-4 w-4 text-slate-600" />
        <h2 class="text-sm font-semibold text-slate-900">面板品牌 / 服务器识别名称</h2>
      </div>
      <p class="mt-1 text-xs text-slate-500">
        留空默认显示 <code class="font-mono">YiPanel</code>；填写后将直接替换侧边栏左上角、登录卡片标题以及浏览器标签页名称。
      </p>

      <div class="mt-4 flex flex-wrap items-center gap-2.5">
        <input
          v-model="form.panel_title"
          maxlength="32"
          placeholder="YiPanel（例如：香港 · 6li6 / 广州 · yiuios）"
          class="w-full max-w-md rounded-xl border border-slate-200 px-3.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
          @input="previewLive"
        />
        <span class="font-mono text-[11px] text-slate-400">{{ form.panel_title.trim().length }}/32</span>
      </div>
    </div>

    <!-- Theme Color Palette -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="flex items-center gap-2">
        <Palette class="h-4 w-4 text-slate-600" />
        <h2 class="text-sm font-semibold text-slate-900">主题配色方案</h2>
      </div>
      <p class="mt-1 text-xs text-slate-500">
        可选择预设色板或自定义任意主色，系统会自动派生协调的浅底色、深色侧栏与悬停态并实时预览。
      </p>

      <div class="mt-4 grid grid-cols-2 gap-3 sm:grid-cols-4">
        <button
          v-for="preset in PANEL_THEMES"
          :key="preset.id"
          type="button"
          class="group relative flex flex-col overflow-hidden rounded-xl border text-left transition"
          :class="
            form.panel_theme === preset.id
              ? 'ring-2 ring-offset-1'
              : 'border-slate-200 bg-white hover:border-slate-300 hover:shadow-xs'
          "
          :style="
            form.panel_theme === preset.id
              ? { borderColor: preset.accent, '--tw-ring-color': preset.accent }
              : undefined
          "
          @click="selectTheme(preset.id)"
        >
          <div class="flex h-10 w-full">
            <div class="w-1/3" :style="{ backgroundColor: preset.darkSidebar }" />
            <div class="w-1/3" :style="{ backgroundColor: preset.accent }" />
            <div class="w-1/3" :style="{ backgroundColor: preset.soft }" />
          </div>

          <div class="flex items-center justify-between gap-2 p-3">
            <div class="min-w-0">
              <div class="truncate text-xs font-semibold text-slate-900">{{ preset.name }}</div>
              <div class="mt-0.5 truncate text-[10px] text-slate-500">{{ preset.hint }}</div>
            </div>
            <span
              v-if="form.panel_theme === preset.id"
              class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-white"
              :style="{ backgroundColor: preset.accent }"
            >
              <Check class="h-3 w-3" />
            </span>
          </div>
        </button>
      </div>

      <!-- Custom Hex Theme Color Picker -->
      <div
        class="mt-4 flex flex-wrap items-center justify-between gap-4 rounded-xl border p-4 transition"
        :class="form.panel_theme === 'custom' ? 'ring-2 ring-offset-1' : 'border-slate-200 bg-slate-50/50'"
        :style="
          form.panel_theme === 'custom'
            ? { borderColor: customPalette.accent, backgroundColor: customPalette.soft, '--tw-ring-color': customPalette.accent }
            : undefined
        "
      >
        <div class="flex items-center gap-3">
          <label
            class="relative flex h-10 w-10 shrink-0 cursor-pointer items-center justify-center overflow-hidden rounded-xl border border-black/10 shadow-xs transition hover:scale-105"
            :style="{ backgroundColor: customPalette.accent }"
            title="点击打开取色器"
          >
            <Pipette class="h-4 w-4 text-white drop-shadow-xs" />
            <input
              type="color"
              :value="form.panel_custom_color"
              class="absolute inset-0 h-full w-full cursor-pointer opacity-0"
              @input="onColorPickerInput"
            />
          </label>
          <div>
            <div class="flex items-center gap-2">
              <span class="text-xs font-semibold text-slate-900">自定义配色</span>
              <span
                v-if="form.panel_theme === 'custom'"
                class="rounded-full px-2 py-0.5 text-[10px] font-semibold text-white"
                :style="{ backgroundColor: customPalette.accent }"
              >
                已启用
              </span>
            </div>
            <p class="mt-0.5 text-[11px] text-slate-500">
              点击左侧色块自由取色或输入 Hex 色值，自动生成整套深浅衍生色板
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2.5">
          <!-- Derived 3-shade preview pill -->
          <div class="flex h-8 w-20 overflow-hidden rounded-lg border border-black/10 shadow-2xs" title="自动派生的深色侧栏 / 主色 / 柔和底色">
            <span class="flex-1" :style="{ backgroundColor: customPalette.darkSidebar }" />
            <span class="flex-1" :style="{ backgroundColor: customPalette.accent }" />
            <span class="flex-1" :style="{ backgroundColor: customPalette.soft }" />
          </div>

          <input
            v-model="customHexInput"
            maxlength="7"
            placeholder="#4f46e5"
            class="w-24 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs uppercase focus:border-slate-900 focus:outline-none"
            @input="onHexTextInput"
            @focus="selectTheme('custom')"
          />

          <button
            v-if="form.panel_theme !== 'custom'"
            type="button"
            class="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 transition hover:border-slate-400 hover:text-slate-900"
            @click="selectTheme('custom')"
          >
            使用自定义色
          </button>
        </div>
      </div>
    </div>

    <!-- Sidebar Surface Style -->
    <div class="rounded-2xl border border-slate-200/80 bg-white p-6">
      <div class="flex items-center gap-2">
        <PanelLeft class="h-4 w-4 text-slate-600" />
        <h2 class="text-sm font-semibold text-slate-900">侧边栏视觉风格</h2>
      </div>
      <p class="mt-1 text-xs text-slate-500">搭配不同色板使用，可在视觉上进一步拉大不同服务器面板的辨识度。</p>

      <div class="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-3">
        <button
          v-for="st in SIDEBAR_STYLES"
          :key="st.id"
          type="button"
          class="flex flex-col items-start rounded-xl border p-4 text-left transition"
          :class="
            form.panel_sidebar_style === st.id
              ? 'border-slate-900 bg-slate-900 text-white'
              : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400'
          "
          @click="selectSidebar(st.id)"
        >
          <div class="flex w-full items-center justify-between gap-2 text-xs font-semibold">
            <span>{{ st.name }}</span>
            <Check v-if="form.panel_sidebar_style === st.id" class="h-3.5 w-3.5" />
          </div>
          <p class="mt-1.5 text-[11px] opacity-80">{{ st.desc }}</p>
        </button>
      </div>

      <!-- Save Actions -->
      <div class="mt-6 flex flex-wrap items-center gap-2.5 border-t border-slate-100 pt-5">
        <button
          type="button"
          :disabled="saving || loading"
          class="inline-flex items-center gap-1.5 rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          @click="save"
        >
          <Save class="h-3.5 w-3.5" /> {{ saving ? '保存中...' : '保存主题设置' }}
        </button>

        <button
          type="button"
          :disabled="saving"
          class="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-600 transition hover:bg-slate-50 hover:text-slate-900"
          @click="resetDefault"
        >
          <RotateCcw class="h-3.5 w-3.5" /> 恢复默认极简墨黑
        </button>
      </div>
    </div>
  </div>
</template>
