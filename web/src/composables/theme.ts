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
  | 'custom'

export type SidebarStyleId = 'light' | 'tinted' | 'dark'

export interface PanelThemePreset {
  id: Exclude<PanelThemeId, 'custom'>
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

export interface ResolvedPalette {
  accent: string
  accentHover: string
  soft: string
  border: string
  text: string
  tintedSbBg: string
  tintedSbBorder: string
  tintedSbHover: string
  darkSidebar: string
  darkActive: string
  authGlowA: string
  authGlowB: string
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
  customColor: string
}

const VALID_THEMES = new Set<string>([...PANEL_THEMES.map((t) => t.id), 'custom'])
const VALID_SIDEBARS = new Set<string>(SIDEBAR_STYLES.map((s) => s.id))
const HEX_RE = /^#[0-9a-fA-F]{6}$/

export function normalizeHexColor(val?: string | null, fallback = '#4f46e5'): string {
  const v = (val || '').trim().toLowerCase()
  return HEX_RE.test(v) ? v : fallback
}

export function normalizeTheme(val?: string | null): PanelThemeId {
  const v = (val || '').trim().toLowerCase()
  return VALID_THEMES.has(v) ? (v as PanelThemeId) : 'slate'
}

export function normalizeSidebarStyle(val?: string | null): SidebarStyleId {
  const v = (val || '').trim().toLowerCase()
  return VALID_SIDEBARS.has(v) ? (v as SidebarStyleId) : 'light'
}

// --- Pure RGB <-> HSL palette derivation for arbitrary custom hex colors ---
function hexToRgb(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

function rgbToHsl(r: number, g: number, b: number): [number, number, number] {
  r /= 255
  g /= 255
  b /= 255
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  const l = (max + min) / 2
  let h = 0
  let s = 0
  if (max !== min) {
    const d = max - min
    s = l > 0.5 ? d / (2 - max - min) : d / (max + min)
    switch (max) {
      case r:
        h = (g - b) / d + (g < b ? 6 : 0)
        break
      case g:
        h = (b - r) / d + 2
        break
      case b:
        h = (r - g) / d + 4
        break
    }
    h /= 6
  }
  return [Math.round(h * 360), Math.round(s * 100), Math.round(l * 100)]
}

function hslToHex(h: number, s: number, l: number): string {
  const sn = Math.max(0, Math.min(100, s)) / 100
  const ln = Math.max(0, Math.min(100, l)) / 100
  const c = (1 - Math.abs(2 * ln - 1)) * sn
  const x = c * (1 - Math.abs(((h / 60) % 2) - 1))
  const m = ln - c / 2
  let r = 0
  let g = 0
  let b = 0
  if (h < 60) [r, g, b] = [c, x, 0]
  else if (h < 120) [r, g, b] = [x, c, 0]
  else if (h < 180) [r, g, b] = [0, c, x]
  else if (h < 240) [r, g, b] = [0, x, c]
  else if (h < 300) [r, g, b] = [x, 0, c]
  else [r, g, b] = [c, 0, x]
  const toHex = (v: number) =>
    Math.round((v + m) * 255)
      .toString(16)
      .padStart(2, '0')
  return `#${toHex(r)}${toHex(g)}${toHex(b)}`
}

export function derivePaletteFromHex(rawHex: string): ResolvedPalette {
  const accent = normalizeHexColor(rawHex)
  const [r, g, b] = hexToRgb(accent)
  const [h, s, l] = rgbToHsl(r, g, b)
  const tintS = s < 8 ? s : Math.max(35, Math.min(85, s))
  const darkS = s < 8 ? s : Math.max(28, Math.min(62, s))
  const hoverL = Math.max(12, l - 7)
  const activeDarkL = Math.max(38, Math.min(54, l))

  return {
    accent,
    accentHover: hslToHex(h, s, hoverL),
    soft: hslToHex(h, tintS, 96),
    border: hslToHex(h, tintS, 85),
    text: hslToHex(h, Math.min(85, Math.max(s, 30)), 27),
    tintedSbBg: hslToHex(h, tintS, 97),
    tintedSbBorder: hslToHex(h, tintS, 89),
    tintedSbHover: hslToHex(h, tintS, 93),
    darkSidebar: hslToHex(h, darkS, 15),
    darkActive: hslToHex(h, Math.min(90, Math.max(s, 20)), activeDarkL),
    authGlowA: `rgba(${r}, ${g}, ${b}, 0.14)`,
    authGlowB: `rgba(${r}, ${g}, ${b}, 0.07)`,
  }
}

export function resolvePalette(theme: PanelThemeId, customColor: string): ResolvedPalette {
  if (theme === 'custom') {
    return derivePaletteFromHex(customColor)
  }
  const preset = PANEL_THEMES.find((t) => t.id === theme) || PANEL_THEMES[0]
  return {
    accent: preset.accent,
    accentHover: preset.accentHover,
    soft: preset.soft,
    border: preset.border,
    text: preset.text,
    tintedSbBg: preset.soft,
    tintedSbBorder: preset.border,
    tintedSbHover: preset.soft,
    darkSidebar: preset.darkSidebar,
    darkActive: preset.darkActive,
    authGlowA: 'rgba(99, 102, 241, 0.08)',
    authGlowB: 'rgba(15, 23, 42, 0.06)',
  }
}

const CUSTOM_CSS_VARS = [
  '--yp-accent',
  '--yp-accent-hover',
  '--yp-accent-soft',
  '--yp-accent-border',
  '--yp-accent-text',
  '--yp-tinted-sb-bg',
  '--yp-tinted-sb-border',
  '--yp-tinted-sb-hover',
  '--yp-dark-sb-bg',
  '--yp-dark-sb-active',
  '--yp-auth-glow-a',
  '--yp-auth-glow-b',
]

const CACHE_KEY = `ypanel_appearance_${typeof window !== 'undefined' ? window.location.origin + window.location.pathname : 'default'}`

let currentRouteTitle = '仪表盘'

export const themeState = reactive<{
  theme: PanelThemeId
  sidebarStyle: SidebarStyleId
  title: string
  customColor: string
  saved: PanelAppearance
}>({
  theme: 'slate',
  sidebarStyle: 'light',
  title: '',
  customColor: '#4f46e5',
  saved: {
    theme: 'slate',
    sidebarStyle: 'light',
    title: '',
    customColor: '#4f46e5',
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
  const brand = themeState.title.trim()
  if (brand) {
    document.title = `${brand} · ${currentRouteTitle}`
  } else {
    document.title = `${currentRouteTitle} · YiPanel`
  }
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
  if (appearance?.customColor !== undefined) {
    themeState.customColor = normalizeHexColor(appearance.customColor, themeState.customColor)
  }

  const palette = resolvePalette(themeState.theme, themeState.customColor)

  if (typeof document !== 'undefined') {
    const root = document.documentElement
    root.dataset.ypTheme = themeState.theme
    root.dataset.ypSidebar = themeState.sidebarStyle

    if (themeState.theme === 'custom') {
      root.style.setProperty('--yp-accent', palette.accent)
      root.style.setProperty('--yp-accent-hover', palette.accentHover)
      root.style.setProperty('--yp-accent-soft', palette.soft)
      root.style.setProperty('--yp-accent-border', palette.border)
      root.style.setProperty('--yp-accent-text', palette.text)
      root.style.setProperty('--yp-tinted-sb-bg', palette.tintedSbBg)
      root.style.setProperty('--yp-tinted-sb-border', palette.tintedSbBorder)
      root.style.setProperty('--yp-tinted-sb-hover', palette.tintedSbHover)
      root.style.setProperty('--yp-dark-sb-bg', palette.darkSidebar)
      root.style.setProperty('--yp-dark-sb-active', palette.darkActive)
      root.style.setProperty('--yp-auth-glow-a', palette.authGlowA)
      root.style.setProperty('--yp-auth-glow-b', palette.authGlowB)
    } else {
      for (const v of CUSTOM_CSS_VARS) {
        root.style.removeProperty(v)
      }
    }
  }

  updateFavicon(palette.accent)
  syncDocumentTitle()
}

export function commitSavedAppearance(raw: {
  panel_theme?: string
  panel_sidebar_style?: string
  panel_title?: string
  panel_custom_color?: string
}) {
  const next: PanelAppearance = {
    theme: normalizeTheme(raw.panel_theme),
    sidebarStyle: normalizeSidebarStyle(raw.panel_sidebar_style),
    title: (raw.panel_title || '').trim(),
    customColor: normalizeHexColor(raw.panel_custom_color, themeState.saved.customColor),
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
        customColor: normalizeHexColor(parsed.customColor),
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
