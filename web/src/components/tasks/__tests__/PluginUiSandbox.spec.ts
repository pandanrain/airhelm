import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import PluginUiSandbox from '@agent/components/tasks/PluginUiSandbox.vue'
import type { SourcePluginDescriptor } from '@agent/api/agent'

const mocks = vi.hoisted(() => ({
  getAgentSourceUI: vi.fn(),
  getAgentSourceItems: vi.fn(),
  getAgentSourceDetail: vi.fn(),
  toastSuccess: vi.fn(),
  toastWarning: vi.fn(),
  toastError: vi.fn(),
}))

vi.mock('@agent/api/agent', () => ({
  getAgentSourceUI: mocks.getAgentSourceUI,
  getAgentSourceItems: mocks.getAgentSourceItems,
  getAgentSourceDetail: mocks.getAgentSourceDetail,
}))

vi.mock('@agent/utils/toast', () => ({
  toast: {
    success: mocks.toastSuccess,
    warning: mocks.toastWarning,
    error: mocks.toastError,
  },
}))

const demoPlugin: SourcePluginDescriptor = {
  id: 'feishu',
  name: 'Feishu Chat',
  icon: '💬',
  hasUI: true,
  promptTemplate: 'Fix #{{id}}: {{title}}\n{{body}}',
}

function extractChannelToken(srcdoc: string): string {
  const m = srcdoc.match(/var INIT=(\{[\s\S]*?\});\nvar TOK=INIT\.token/)
  if (!m) throw new Error('Could not extract INIT token from srcdoc')
  const parsed = JSON.parse(m[1])
  return parsed.token
}

describe('PluginUiSandbox', () => {
  const origFetch = globalThis.fetch
  const origOpen = window.open

  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    mocks.getAgentSourceUI.mockResolvedValue({
      pluginId: 'feishu',
      html: '<!doctype html><html><head></head><body><div>Plugin</div></body></html>',
      hash: 'abc12345',
    })
  })

  afterEach(() => {
    globalThis.fetch = origFetch
    window.open = origOpen
  })

  it('injects strict sandbox & CSP and verifies postMessage source and token', async () => {
    const wrapper = mount(PluginUiSandbox, {
      props: {
        plugin: demoPlugin,
        deviceId: 'dev-1',
        renderPrompt: (plugin, items) => plugin.promptTemplate!
          .replace('{{id}}', items[0].id)
          .replace('{{title}}', items[0].title)
          .replace('{{body}}', items[0].body || ''),
      },
    })
    await flushPromises()

    const iframe = wrapper.find('iframe')
    expect(iframe.exists()).toBe(true)
    expect(iframe.attributes('sandbox')).toBe('allow-scripts')
    expect(iframe.attributes('src')).toBe('/plugin-sandbox.html')
    expect(iframe.attributes('srcdoc')).toBeUndefined()

    const postSpy = vi.fn()
    const fakeWin = { postMessage: postSpy } as unknown as Window
    Object.defineProperty(iframe.element, 'contentWindow', {
      value: fakeWin,
      configurable: true,
    })

    // Sandbox shell handshake delivers wrapped plugin HTML via postMessage
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: { source: 'airhelm-plugin-sandbox', type: 'ready' },
    }))
    await flushPromises()
    expect(postSpy).toHaveBeenCalledTimes(1)
    const mountPayload = postSpy.mock.calls[0][0]
    expect(mountPayload.source).toBe('airhelm-plugin-host')
    expect(mountPayload.type).toBe('mount')
    const srcdoc = String(mountPayload.html || '')
    expect(srcdoc).toContain("default-src 'none'")
    expect(srcdoc).toContain("connect-src 'none'")
    expect(srcdoc).toContain("img-src blob: data:")

    const token = extractChannelToken(srcdoc)
    postSpy.mockClear()

    // 1. Reject forged source or wrong token
    window.dispatchEvent(new MessageEvent('message', {
      source: window,
      data: { source: 'airhelm-plugin-ui', token, id: 'req_bad1', method: 'list', params: {} },
    }))
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: { source: 'airhelm-plugin-ui', token: 'wrong-token', id: 'req_bad2', method: 'list', params: {} },
    }))
    await flushPromises()
    expect(mocks.getAgentSourceItems).not.toHaveBeenCalled()
    expect(postSpy).not.toHaveBeenCalled()

    // 2. Valid list bridge call returns items + meta
    mocks.getAgentSourceItems.mockResolvedValueOnce({
      pluginId: 'feishu',
      items: [{ id: '42', title: 'Timeout bug', body: 'Stack trace' }],
      meta: { chatName: 'BUG反馈群', hasMore: true },
      cached: false,
    })
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: {
        source: 'airhelm-plugin-ui',
        token,
        id: 'req_1',
        method: 'list',
        params: { params: { chatId: 'oc_123' }, limit: 10, refresh: true },
      },
    }))
    await flushPromises()
    expect(mocks.getAgentSourceItems).toHaveBeenCalledWith('feishu', {
      query: undefined,
      params: { chatId: 'oc_123' },
      limit: 10,
      refresh: true,
      deviceId: 'dev-1',
    })
    expect(postSpy).toHaveBeenCalledWith(
      {
        token,
        type: 'reply',
        id: 'req_1',
        result: {
          items: [{ id: '42', title: 'Timeout bug', body: 'Stack trace' }],
          meta: { chatName: 'BUG反馈群', hasMore: true },
          cached: false,
        },
      },
      '*'
    )

    // 3. Asset bridge transfers ArrayBuffer without exposing token to iframe
    const imgBytes = new Uint8Array([137, 80, 78, 71]).buffer
    globalThis.fetch = vi.fn().mockResolvedValue({
      ok: true,
      headers: { get: () => 'image/png' },
      arrayBuffer: async () => imgBytes,
    }) as any
    postSpy.mockClear()
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: {
        source: 'airhelm-plugin-ui',
        token,
        id: 'req_2',
        method: 'asset',
        params: { attachment: { key: 'img/a.png', type: 'image/png' } },
      },
    }))
    await flushPromises()
    expect(postSpy).toHaveBeenCalledWith(
      { token, type: 'reply', id: 'req_2', result: { buffer: imgBytes, mime: 'image/png' } },
      '*',
      [imgBytes]
    )

    // 3b. Asset bridge rejects arbitrary same-origin API paths (e.g. /api/agent/tasks)
    const fetchSpy = globalThis.fetch as any
    fetchSpy.mockClear()
    postSpy.mockClear()
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: {
        source: 'airhelm-plugin-ui',
        token,
        id: 'req_2b',
        method: 'asset',
        params: { attachment: { url: '/api/agent/tasks' } },
      },
    }))
    await flushPromises()
    expect(fetchSpy).not.toHaveBeenCalled()
    expect(postSpy).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'reply', id: 'req_2b', error: expect.stringContaining('/api/agent/assets/view') }),
      '*'
    )

    // 4. Scoped plugin state persistence
    postSpy.mockClear()
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: { source: 'airhelm-plugin-ui', token, id: 'req_3', method: 'setState', params: { key: 'operator', value: 'muyu' } },
    }))
    await flushPromises()
    expect(localStorage.getItem('airhelm_plugin_state::feishu::operator')).toBe('"muyu"')

    // 5. openUrl permits https and rejects javascript:
    const openSpy = vi.fn()
    window.open = openSpy
    postSpy.mockClear()
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: { source: 'airhelm-plugin-ui', token, id: 'req_4', method: 'openUrl', params: { url: 'javascript:alert(1)' } },
    }))
    await flushPromises()
    expect(openSpy).not.toHaveBeenCalled()
    expect(postSpy).toHaveBeenCalledWith(
      expect.objectContaining({ type: 'reply', id: 'req_4', error: 'Only http/https URLs are allowed' }),
      '*'
    )

    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: { source: 'airhelm-plugin-ui', token, id: 'req_5', method: 'openUrl', params: { url: 'https://github.com/pandanrain/airhelm' } },
    }))
    await flushPromises()
    expect(openSpy).toHaveBeenCalledWith('https://github.com/pandanrain/airhelm', '_blank', 'noopener,noreferrer')

    // 6. dispatch renders template and emits dispatch + close
    window.dispatchEvent(new MessageEvent('message', {
      source: fakeWin,
      data: {
        source: 'airhelm-plugin-ui',
        token,
        id: 'req_6',
        method: 'dispatch',
        params: { items: [{ id: '42', title: 'Timeout bug', body: 'Stack trace' }] },
      },
    }))
    await flushPromises()
    expect(wrapper.emitted('dispatch')?.[0]?.[0]).toEqual({
      plugin: demoPlugin,
      items: [{ id: '42', title: 'Timeout bug', body: 'Stack trace' }],
      prompt: 'Fix #42: Timeout bug\nStack trace',
    })
    expect(wrapper.emitted('close')).toHaveLength(1)

    // 7. Refresh with identical hash sends event instead of remounting iframe
    postSpy.mockClear()
    await (wrapper.vm as any).refresh()
    await flushPromises()
    expect(postSpy).toHaveBeenCalledWith({ token, type: 'event', event: 'refresh' }, '*')
  })
})
