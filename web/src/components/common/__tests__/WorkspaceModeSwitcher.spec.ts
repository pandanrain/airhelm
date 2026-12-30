import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import WorkspaceModeSwitcher from '@agent/components/common/WorkspaceModeSwitcher.vue'
import {
  WORKSPACE_MODE_SESSION_KEY,
  getWorkspaceModePreference,
  saveWorkspaceModePreference,
  shouldRedirectRootToRooms,
} from '@agent/utils/workspaceMode'

function mockViewport({ width, coarse = false, fine = true }: { width: number; coarse?: boolean; fine?: boolean }) {
  Object.defineProperty(window, 'innerWidth', { value: width, configurable: true })
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    value: vi.fn((query: string) => ({
      matches:
        query === '(min-width: 768px)'
          ? width >= 768
          : query === '(pointer: coarse)'
            ? coarse
            : query === '(pointer: fine)'
              ? fine
              : false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  })
}

async function makeRouter(initialPath: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'agent-tasks', component: { template: '<div>console</div>' } },
      { path: '/rooms', name: 'agent-rooms', component: { template: '<div>rooms</div>' } },
    ],
  })
  await router.push(initialPath)
  await router.isReady()
  return router
}

describe('workspaceMode helpers', () => {
  beforeEach(() => {
    window.sessionStorage.clear()
  })

  afterEach(() => {
    window.sessionStorage.clear()
  })

  it('redirects authenticated desktop users on first root visit to rooms', () => {
    mockViewport({ width: 1280, coarse: false, fine: true })
    expect(shouldRedirectRootToRooms({ authenticated: true, query: {} })).toBe(true)
  })

  it('does not redirect on mobile or coarse-only touch viewports', () => {
    mockViewport({ width: 390, coarse: true, fine: false })
    expect(shouldRedirectRootToRooms({ authenticated: true, query: {} })).toBe(false)

    mockViewport({ width: 820, coarse: true, fine: false })
    expect(shouldRedirectRootToRooms({ authenticated: true, query: {} })).toBe(false)
  })

  it('respects explicit session preference and targeted root queries', () => {
    mockViewport({ width: 1280, coarse: false, fine: true })
    expect(shouldRedirectRootToRooms({ authenticated: false, query: {} })).toBe(false)
    expect(shouldRedirectRootToRooms({ authenticated: true, query: { pair: 'ABCD1234' } })).toBe(false)
    expect(shouldRedirectRootToRooms({ authenticated: true, query: { repo: 'airhelm' } })).toBe(false)
    expect(shouldRedirectRootToRooms({ authenticated: true, query: { focus: '1' } })).toBe(false)

    saveWorkspaceModePreference('console')
    expect(getWorkspaceModePreference()).toBe('console')
    expect(shouldRedirectRootToRooms({ authenticated: true, query: {} })).toBe(false)
  })
})

describe('WorkspaceModeSwitcher', () => {
  beforeEach(() => {
    window.sessionStorage.clear()
  })

  it('switches from console to rooms and persists session preference', async () => {
    const router = await makeRouter('/')
    const wrapper = mount(WorkspaceModeSwitcher, {
      props: { activeMode: 'console' },
      global: { plugins: [router] },
    })

    const segButtons = wrapper.findAll('.ws-mode-seg-btn')
    expect(segButtons).toHaveLength(2)
    expect(segButtons[0].classes()).toContain('is-active')
    expect(segButtons[1].classes()).not.toContain('is-active')

    await segButtons[1].trigger('click')
    await flushPromises()

    expect(window.sessionStorage.getItem(WORKSPACE_MODE_SESSION_KEY)).toBe('rooms')
    expect(router.currentRoute.value.path).toBe('/rooms')
  })

  it('switches from rooms back to console via mobile pill and remembers console preference', async () => {
    const router = await makeRouter('/rooms')
    const wrapper = mount(WorkspaceModeSwitcher, {
      props: { activeMode: 'rooms' },
      global: { plugins: [router] },
    })

    const mobilePill = wrapper.find('.ws-mode-pill')
    expect(mobilePill.exists()).toBe(true)

    await mobilePill.trigger('click')
    await flushPromises()

    expect(window.sessionStorage.getItem(WORKSPACE_MODE_SESSION_KEY)).toBe('console')
    expect(router.currentRoute.value.path).toBe('/')
  })
})
