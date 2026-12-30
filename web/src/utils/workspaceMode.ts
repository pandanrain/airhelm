export type WorkspaceMode = 'console' | 'rooms'

export const WORKSPACE_MODE_SESSION_KEY = 'airhelm_workspace_mode_pref'

export function isDesktopViewport(): boolean {
  if (typeof window === 'undefined') return false
  if (typeof window.matchMedia === 'function') {
    const wideEnough = window.matchMedia('(min-width: 768px)').matches
    if (!wideEnough) return false
    const coarseOnly =
      window.matchMedia('(pointer: coarse)').matches &&
      !window.matchMedia('(pointer: fine)').matches
    return !coarseOnly
  }
  return window.innerWidth >= 768
}

export function getWorkspaceModePreference(): WorkspaceMode | null {
  if (typeof window === 'undefined') return null
  try {
    const raw = window.sessionStorage.getItem(WORKSPACE_MODE_SESSION_KEY)
    if (raw === 'console' || raw === 'rooms') return raw
  } catch {}
  return null
}

export function saveWorkspaceModePreference(mode: WorkspaceMode): void {
  if (typeof window === 'undefined') return
  try {
    window.sessionStorage.setItem(WORKSPACE_MODE_SESSION_KEY, mode)
  } catch {}
}

export function shouldRedirectRootToRooms(opts: {
  authenticated: boolean
  query?: Record<string, unknown>
}): boolean {
  if (!opts.authenticated) return false
  if (getWorkspaceModePreference() !== null) return false
  const q = opts.query || {}
  if (q.pair || q.repo || q.focus) return false
  return isDesktopViewport()
}
