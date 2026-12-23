import { computed, ref } from 'vue'

export interface BeforeInstallPromptEvent extends Event {
  readonly platforms: string[]
  readonly userChoice: Promise<{ outcome: 'accepted' | 'dismissed'; platform: string }>
  prompt(): Promise<void>
}

export type PwaGuideMode = 'native' | 'in-app' | 'ios' | 'android-fallback' | 'none'

const DISMISS_KEY = 'airhelm_pwa_install_dismissed'
export const PAIRED_SUCCESS_EVENT = 'airhelm-paired-success'

const deferredPrompt = ref<BeforeInstallPromptEvent | null>(null)
const promptVisible = ref(false)
const installing = ref(false)
const envTick = ref(0)

let listenersBound = false

export function isDesktopAppEnv(): boolean {
  if (typeof window === 'undefined') return false
  return Boolean((window as unknown as { airhelmDesktop?: unknown }).airhelmDesktop)
}

export function isStandaloneMode(): boolean {
  if (typeof window === 'undefined') return false
  try {
    if (window.matchMedia?.('(display-mode: standalone)')?.matches) return true
  } catch {}
  return Boolean((navigator as unknown as { standalone?: boolean }).standalone === true)
}

export function isInAppBrowserUA(ua = typeof navigator !== 'undefined' ? navigator.userAgent : ''): boolean {
  return /MicroMessenger|WeCom|wxwork|Lark|Feishu|DingTalk|QQ\/|Weibo/i.test(ua || '')
}

export function isIosDevice(
  ua = typeof navigator !== 'undefined' ? navigator.userAgent : '',
  platform = typeof navigator !== 'undefined' ? navigator.platform : '',
  maxTouchPoints = typeof navigator !== 'undefined' ? navigator.maxTouchPoints : 0
): boolean {
  if (/iPhone|iPad|iPod/i.test(ua || '')) return true
  return platform === 'MacIntel' && maxTouchPoints > 1
}

export function isAndroidDevice(ua = typeof navigator !== 'undefined' ? navigator.userAgent : ''): boolean {
  return /Android/i.test(ua || '')
}

export function isMobileDevice(): boolean {
  return isIosDevice() || isAndroidDevice()
}

export function isPwaInstallDismissed(): boolean {
  if (typeof window === 'undefined') return false
  try {
    return localStorage.getItem(DISMISS_KEY) === '1'
  } catch {
    return false
  }
}

export function resolvePwaGuideMode(): PwaGuideMode {
  if (isDesktopAppEnv() || isStandaloneMode()) return 'none'
  if (!isMobileDevice()) return 'none'
  if (isInAppBrowserUA()) return 'in-app'
  if (deferredPrompt.value) return 'native'
  if (isIosDevice()) return 'ios'
  if (isAndroidDevice()) return 'android-fallback'
  return 'none'
}

export function initPwaInstallListeners(): void {
  if (typeof window === 'undefined' || listenersBound) return
  listenersBound = true

  window.addEventListener('beforeinstallprompt', (event: Event) => {
    event.preventDefault()
    deferredPrompt.value = event as BeforeInstallPromptEvent
    envTick.value++
  })

  window.addEventListener('appinstalled', () => {
    deferredPrompt.value = null
    promptVisible.value = false
    envTick.value++
  })

  window.addEventListener(PAIRED_SUCCESS_EVENT, () => {
    envTick.value++
    if (isPwaInstallDismissed()) return
    if (resolvePwaGuideMode() === 'none') return
    promptVisible.value = true
  })
}

export function usePwaInstall() {
  initPwaInstallListeners()

  const guideMode = computed<PwaGuideMode>(() => {
    void envTick.value
    return resolvePwaGuideMode()
  })

  const visible = computed(() => promptVisible.value && guideMode.value !== 'none')

  function dismissForSession() {
    promptVisible.value = false
  }

  function dismissPermanently() {
    promptVisible.value = false
    try {
      localStorage.setItem(DISMISS_KEY, '1')
    } catch {}
  }

  async function triggerNativeInstall(): Promise<'accepted' | 'dismissed' | 'unavailable'> {
    const promptEvent = deferredPrompt.value
    if (!promptEvent) return 'unavailable'
    installing.value = true
    try {
      await promptEvent.prompt()
      const choice = await promptEvent.userChoice
      deferredPrompt.value = null
      envTick.value++
      if (choice?.outcome === 'accepted') {
        promptVisible.value = false
        return 'accepted'
      }
      return 'dismissed'
    } catch {
      return 'unavailable'
    } finally {
      installing.value = false
    }
  }

  return {
    visible,
    guideMode,
    installing,
    triggerNativeInstall,
    dismissForSession,
    dismissPermanently
  }
}

export function resetPwaInstallStateForTests(): void {
  deferredPrompt.value = null
  promptVisible.value = false
  installing.value = false
  envTick.value++
}
