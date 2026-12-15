import { reactive } from 'vue'

export type PanelThemeId =
  | 'slate'
  | 'indigo'
  | 'emerald'
  | 'sky'
  | 'violet'
  | 'amber'
  | 'rose'
  | 'teal'

export type SidebarStyleId = 'light' | 'tinted' | 'dark'

export interface PanelThemePreset {
  id: PanelThemeId
  name: string
  hint: string
  accent: string
  accentHover: string
  soft: string
  border: string
  text: string
  darkSidebar: string
  darkActive: string
}

export const PANEL_THEMES: PanelThemePreset[] = [
  {
    id: 'slate',
    name: '极简墨黑',
    hint: '经典默认风格',
    accent: '#0f172a',
    accentHover: '#1e293b',
    soft: '#f1f5f9',
    border: '#cbd5e1',
    text: '#0f172a',
    darkSidebar: '#0f172a',
    darkActive: '#334155',
  },
  {
    id: 'indigo',
    name: '深海靛蓝',
    hint: '适合主力生产机',
    accent: '#4f46e5',
    accentHover: '#4338ca',
    soft: '#eef2ff',
    border: '#c7d2fe',
    text: '#3730a3',
    darkSidebar: '#1e1b4b',
    darkActive: '#4f46e5',
  },
  {
    id: 'emerald',
    name: '翡翠青绿',
    hint: '适合内容 / 工具站',
    accent: '#059669',
    accentHover: '#047857',
    soft: '#ecfdf5',
    border: '#a7f3d0',
    text: '#065f46',
    darkSidebar: '#064e3b',
    darkActive: '#10b981',
  },
  {
    id: 'sky',
    name: '晴空蔚蓝',
    hint: '适合边缘 / 节点机',
    accent: '#0284c7',
    accentHover: '#0369a1',
    soft: '#f0f9ff',
    border: '#bae6fd',
    text: '#075985',
    darkSidebar: '#0c4a6e',
    darkActive: '#0ea5e9',
  },
  {
    id: 'violet',
    name: '星云紫罗兰',
    hint: '适合测试 / 预发机',
    accent: '#7c3aed',
    accentHover: '#6d28d9',
    soft: '#f5f3ff',
    border: '#ddd6fe',
    text: '#5b21b6',
    darkSidebar: '#2e1065',
    darkActive: '#7c3aed',
  },
  {
    id: 'amber',
    name: '暖阳琥珀',
    hint: '适合备用 / 中转机',
    accent: '#d97706',
    accentHover: '#b45309',
    soft: '#fffbeb',
    border: '#fde68a',
    text: '#92400e',
    darkSidebar: '#451a03',
    darkActive: '#d97706',
  },
  {
    id: 'rose',
    name: '绯红玫瑰',
    hint: '醒目标注高危生产库',
    accent: '#e11d48',
    accentHover: '#be123c',
    soft: '#fff1f2',
    border: '#fecdd3',
    text: '#9f1239',
    darkSidebar: '#4c0519',
    darkActive: '#e11d48',
  },
  {
    id: 'teal',
    name: '松石青碧',
    hint: '适合海外 / 容器机',
    accent: '#0d9488',
    accentHover: '#0f766e',
    soft: '#f0fdfa',
    border: '#99f6e4',
    text: '#115e59',
    darkSidebar: '#134e4a',
    darkActive: '#14b8a6',
  },
]

export const SIDEBAR_STYLES: Array<{ id: SidebarStyleId; name: string; desc: string }> = [
  { id: 'light', name: '纯净浅色', desc: '白色侧栏 + 主题色高亮选中项，简洁通透' },
  { id: 'tinted', name: '主题微染', desc: '侧栏叠加柔和主题浅底色，一眼区分不同机器' },
  { id: 'dark', name: '深色主题栏', desc: '深邃主题色调侧栏 + 亮色文字，反差最强烈' },
]

export interface PanelAppearance {
  theme: PanelThemeId
  sidebarStyle: SidebarStyleId
  title: string
}

const VALID_THEMES = new Set<string>(PANEL_THEMES.map((t) => t.id))
const VALID_SIDEBARS = new Set<string>(SIDEBAR_STYLES.map((s) => s.id))

export function normalizeTheme(val?: string | null): PanelThemeId {
  const v = (val || '').trim().toLowerCase()
  return VALID_THEMES.has(v) ? (v as PanelThemeId) : 'slate'
}

export function normalizeSidebarStyle(val?: string | null): SidebarStyleId {
  const v = (val || '').trim().toLowerCase()
  return VALID_SIDEBARS.has(v) ? (v as SidebarStyleId) : 'light'
}

export function getThemePreset(id: PanelThemeId): PanelThemePreset {
  return PANEL_THEMES.find((t) => t.id === id) || PANEL_THEMES[0]
}

const CACHE_KEY = `ypanel_appearance_${typeof window !== 'undefined' ? window.location.origin + window.location.pathname : 'default'}`

let currentRouteTitle = 'YiPanel'

export const themeState = reactive<{
  theme: PanelThemeId
  sidebarStyle: SidebarStyleId
  title: string
  saved: PanelAppearance
}>({
  theme: 'slate',
  sidebarStyle: 'light',
  title: '',
  saved: {
    theme: 'slate',
    sidebarStyle: 'light',
    title: '',
  },
})

function updateFavicon(hexColor: string) {
  if (typeof document === 'undefined') return
  const encoded = encodeURIComponent(hexColor)
  const href = `data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 32 32'%3E%3Crect width='32' height='32' rx='8' fill='${encoded}'/%3E%3Cpath d='M16 7l9 4.5-9 4.5-9-4.5L16 7zm-9 9l9 4.5 9-4.5M7 20.5L16 25l9-4.5' stroke='%23ffffff' stroke-width='2.1' stroke-linecap='round' stroke-linejoin='round' fill='none'/%3E%3C/svg%3E`
  let link = document.querySelector<HTMLLinkElement>("link[rel='icon']")
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    link.type = 'image/svg+xml'
    document.head.appendChild(link)
  }
  link.href = href
}

export function syncDocumentTitle(routeTitle?: string) {
  if (routeTitle) {
    currentRouteTitle = routeTitle
  }
  if (typeof document === 'undefined') return
  const prefix = themeState.title.trim() ? `[${themeState.title.trim()}] ` : ''
  document.title = `${prefix}${currentRouteTitle} · YiPanel`
}

export function applyAppearanceToDOM(appearance?: Partial<PanelAppearance>) {
  if (appearance?.theme !== undefined) {
    themeState.theme = normalizeTheme(appearance.theme)
  }
  if (appearance?.sidebarStyle !== undefined) {
    themeState.sidebarStyle = normalizeSidebarStyle(appearance.sidebarStyle)
  }
  if (appearance?.title !== undefined) {
    themeState.title = appearance.title.trim()
  }

  if (typeof document !== 'undefined') {
    const root = document.documentElement
    root.dataset.ypTheme = themeState.theme
    root.dataset.ypSidebar = themeState.sidebarStyle
  }
  const preset = getThemePreset(themeState.theme)
  updateFavicon(preset.accent)
  syncDocumentTitle()
}

export function commitSavedAppearance(raw: {
  panel_theme?: string
  panel_sidebar_style?: string
  panel_title?: string
}) {
  const next: PanelAppearance = {
    theme: normalizeTheme(raw.panel_theme),
    sidebarStyle: normalizeSidebarStyle(raw.panel_sidebar_style),
    title: (raw.panel_title || '').trim(),
  }
  themeState.saved = { ...next }
  applyAppearanceToDOM(next)
  try {
    localStorage.setItem(CACHE_KEY, JSON.stringify(next))
  } catch {
    // ignore storage errors
  }
}

export function revertPreviewAppearance() {
  applyAppearanceToDOM(themeState.saved)
}

export function restoreCachedAppearance() {
  try {
    const raw = localStorage.getItem(CACHE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw)
      const next: PanelAppearance = {
        theme: normalizeTheme(parsed.theme),
        sidebarStyle: normalizeSidebarStyle(parsed.sidebarStyle),
        title: typeof parsed.title === 'string' ? parsed.title.trim() : '',
      }
      themeState.saved = { ...next }
      applyAppearanceToDOM(next)
      return
    }
  } catch {
    // ignore
  }
  applyAppearanceToDOM(themeState.saved)
}
