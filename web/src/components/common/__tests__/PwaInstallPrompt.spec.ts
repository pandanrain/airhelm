import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import PwaInstallPrompt from '@agent/components/common/PwaInstallPrompt.vue'
import {
  PAIRED_SUCCESS_EVENT,
  initPwaInstallListeners,
  resetPwaInstallStateForTests
} from '@agent/composables/usePwaInstall'

function setEnv(opts: {
  ua: string
  platform?: string
  maxTouchPoints?: number
  standalone?: boolean
  desktopApp?: boolean
}) {
  Object.defineProperty(window.navigator, 'userAgent', {
    value: opts.ua,
    configurable: true
  })
  Object.defineProperty(window.navigator, 'platform', {
    value: opts.platform ?? '',
    configurable: true
  })
  Object.defineProperty(window.navigator, 'maxTouchPoints', {
    value: opts.maxTouchPoints ?? 0,
    configurable: true
  })
  Object.defineProperty(window.navigator, 'standalone', {
    value: Boolean(opts.standalone),
    configurable: true
  })
  Object.defineProperty(window, 'matchMedia', {
    value: vi.fn().mockImplementation((query: string) => ({
      matches: query === '(display-mode: standalone)' ? Boolean(opts.standalone) : false,
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn()
    })),
    configurable: true
  })
  if (opts.desktopApp) {
    ;(window as unknown as { airhelmDesktop?: unknown }).airhelmDesktop = { platform: 'darwin' }
  } else {
    delete (window as unknown as { airhelmDesktop?: unknown }).airhelmDesktop
  }
}

describe('PwaInstallPrompt', () => {
  beforeEach(() => {
    localStorage.clear()
    resetPwaInstallStateForTests()
    initPwaInstallListeners()
  })

  afterEach(() => {
    delete (window as unknown as { airhelmDesktop?: unknown }).airhelmDesktop
  })

  it('stays hidden on desktop browsers even after pairing succeeds', async () => {
    setEnv({ ua: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/125.0.0.0 Safari/537.36' })
    const wrapper = mount(PwaInstallPrompt)
    window.dispatchEvent(new CustomEvent(PAIRED_SUCCESS_EVENT))
    await nextTick()
    expect(wrapper.find('.pwa-install-card').exists()).toBe(false)
  })

  it('stays hidden inside Desktop App and standalone PWA mode', async () => {
    setEnv({
      ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1',
      desktopApp: true
    })
    const w1 = mount(PwaInstallPrompt)
    window.dispatchEvent(new CustomEvent(PAIRED_SUCCESS_EVENT))
    await nextTick()
    expect(w1.find('.pwa-install-card').exists()).toBe(false)

    setEnv({
      ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1',
      standalone: true
    })
    const w2 = mount(PwaInstallPrompt)
    window.dispatchEvent(new CustomEvent(PAIRED_SUCCESS_EVENT))
    await nextTick()
    expect(w2.find('.pwa-install-card').exists()).toBe(false)
  })

  it('triggers native 1-tap install on Android when beforeinstallprompt is captured', async () => {
    setEnv({
      ua: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Chrome/125.0.0.0 Mobile Safari/537.36'
    })
    const promptMock = vi.fn().mockResolvedValue(undefined)
    const bipEvent = new Event('beforeinstallprompt', { cancelable: true }) as Event & {
      prompt: () => Promise<void>
      userChoice: Promise<{ outcome: 'accepted' | 'dismissed'; platform: string }>
    }
    bipEvent.prompt = promptMock
    bipEvent.userChoice = Promise.resolve({ outcome: 'accepted', platform: 'web' })
    window.dispatchEvent(bipEvent)
    expect(bipEvent.defaultPrevented).toBe(true)

    const wrapper = mount(PwaInstallPrompt)
    window.dispatchEvent(new CustomEvent(PAIRED_SUCCESS_EVENT))
    await nextTick()

    expect(wrapper.find('.pwa-install-card').exists()).toBe(true)
    const installBtn = wrapper.find('.pwa-btn-primary')
    expect(installBtn.exists()).toBe(true)

    await installBtn.trigger('click')
    await nextTick()
    expect(promptMock).toHaveBeenCalledTimes(1)
    expect(wrapper.find('.pwa-install-card').exists()).toBe(false)
  })

  it('shows 2-step guide and storage note on iOS Safari and respects permanent dismiss', async () => {
    setEnv({
      ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1'
    })
    const wrapper = mount(PwaInstallPrompt)
    window.dispatchEvent(new CustomEvent(PAIRED_SUCCESS_EVENT))
    await nextTick()

    expect(wrapper.find('.pwa-ios-steps').exists()).toBe(true)
    expect(wrapper.find('.pwa-ios-note').exists()).toBe(true)

    await wrapper.find('.pwa-btn-link').trigger('click')
    await nextTick()
    expect(wrapper.find('.pwa-install-card').exists()).toBe(false)
    expect(localStorage.getItem('airhelm_pwa_install_dismissed')).toBe('1')

    // Subsequent pairing events stay suppressed
    window.dispatchEvent(new CustomEvent(PAIRED_SUCCESS_EVENT))
    await nextTick()
    expect(wrapper.find('.pwa-install-card').exists()).toBe(false)
  })

  it('guides WeChat in-app browser users to open in system browser', async () => {
    setEnv({
      ua: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 MicroMessenger/8.0.47'
    })
    const wrapper = mount(PwaInstallPrompt)
    window.dispatchEvent(new CustomEvent(PAIRED_SUCCESS_EVENT))
    await nextTick()

    expect(wrapper.find('.pwa-install-card').exists()).toBe(true)
    expect(wrapper.find('.pwa-ios-steps').exists()).toBe(false)
    expect(wrapper.find('.pwa-btn-primary').exists()).toBe(false)
  })
})
