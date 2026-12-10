import { ref } from 'vue'

type AgentTheme = 'light' | 'dark'

const themeKey = 'airhelm_theme'
const systemTheme = window.matchMedia('(prefers-color-scheme: dark)')
let preference: AgentTheme | null = null

export const agentTheme = ref<AgentTheme>('light')

function normalizeTheme(value: string | null): AgentTheme | null {
  return value === 'dark' || value === 'light' ? value : null
}

function applyTheme() {
  const theme = preference || (systemTheme.matches ? 'dark' : 'light')
  agentTheme.value = theme
  document.documentElement.dataset.agentTheme = theme
  document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')?.setAttribute(
    'content', theme === 'dark' ? '#171e29' : '#ffffff'
  )
}

export function initializeAgentTheme() {
  try { preference = normalizeTheme(localStorage.getItem(themeKey)) } catch {}
  applyTheme()
  systemTheme.addEventListener('change', applyTheme)
  window.addEventListener('storage', event => {
    if (event.key !== themeKey && event.key !== null) return
    preference = normalizeTheme(event.newValue)
    applyTheme()
  })
}

export function toggleAgentTheme() {
  preference = agentTheme.value === 'dark' ? 'light' : 'dark'
  try { localStorage.setItem(themeKey, preference) } catch {}
  applyTheme()
}
