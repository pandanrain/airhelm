import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import SourceInboxDrawer from '@agent/components/tasks/SourceInboxDrawer.vue'
import type { SourcePluginDescriptor } from '@agent/api/agent'

const mocks = vi.hoisted(() => ({
  getAgentSourceUI: vi.fn(),
  getAgentSourceItems: vi.fn(),
  getAgentSourceDetail: vi.fn(),
}))

vi.mock('@agent/api/agent', () => ({
  getAgentSourceUI: mocks.getAgentSourceUI,
  getAgentSourceItems: mocks.getAgentSourceItems,
  getAgentSourceDetail: mocks.getAgentSourceDetail,
}))

vi.mock('@agent/utils/toast', () => ({
  toast: {
    success: vi.fn(),
    warning: vi.fn(),
    error: vi.fn(),
  },
}))

const fallbackPlugin: SourcePluginDescriptor = {
  id: 'linear',
  name: 'Linear',
  icon: '📋',
  hasUI: false,
  hasDetail: true,
  supportsQuery: true,
  queryPlaceholder: 'Search Linear...',
}

const customUIPlugin: SourcePluginDescriptor = {
  id: 'feishu',
  name: 'Feishu',
  icon: '💬',
  hasUI: true,
}

describe('SourceInboxDrawer', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
  })

  it('renders bottom-sheet drag handle, lists fallback items, and dispatches selection', async () => {
    mocks.getAgentSourceItems.mockResolvedValueOnce({
      pluginId: 'linear',
      items: [
        { id: 'LIN-1', title: 'Fix crash on login', summary: 'Null pointer', author: 'alice', status: 'open' },
        { id: 'LIN-2', title: 'Slow query in feed', summary: 'Missing index', author: 'bob', status: 'open' },
      ],
    })

    const wrapper = mount(SourceInboxDrawer, {
      props: {
        visible: false,
        plugins: [fallbackPlugin, customUIPlugin],
        initialPluginId: 'linear',
        deviceId: 'dev-1',
      },
      global: {
        stubs: {
          Teleport: true,
        },
      },
    })
    await wrapper.setProps({ visible: true })
    await flushPromises()

    expect(wrapper.find('.sheet-drag-handle').exists()).toBe(true)
    const cards = wrapper.findAll('.source-item-card')
    expect(cards).toHaveLength(2)

    // Select first item via checkbox and dispatch from footer
    await cards[0].find('input[type="checkbox"]').setValue(true)
    const footerBtn = wrapper.find('.source-drawer-footer .source-btn-primary')
    expect(footerBtn.text()).toContain('Send 1 to Agent')
    await footerBtn.trigger('click')

    const dispatched = wrapper.emitted('dispatch')?.[0]?.[0] as any
    expect(dispatched.plugin.id).toBe('linear')
    expect(dispatched.items).toHaveLength(1)
    expect(dispatched.items[0].id).toBe('LIN-1')
    expect(wrapper.emitted('update:visible')?.[0]).toEqual([false])

    // Switch tab to custom UI plugin -> mounts PluginUiSandbox
    mocks.getAgentSourceUI.mockResolvedValueOnce({
      pluginId: 'feishu',
      html: '<html><body>Custom</body></html>',
      hash: 'h1',
    })
    const tabs = wrapper.findAll('.source-plugin-tab')
    await tabs[1].trigger('click')
    await flushPromises()
    expect(mocks.getAgentSourceUI).toHaveBeenCalledWith('feishu', 'dev-1')
    expect(wrapper.find('iframe.plugin-ui-iframe').exists()).toBe(true)
  })
})
