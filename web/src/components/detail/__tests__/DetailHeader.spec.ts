import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import DetailHeader from '@agent/components/detail/DetailHeader.vue'

describe('DetailHeader', () => {
  it('shows Running instead of Completed when isBusy is true on a finished task snapshot', () => {
    const wrapper = mount(DetailHeader, {
      props: {
        task: {
          id: 'agy:sess-1',
          title: 'Test Session',
          status: 'FINISHED',
        } as any,
        isPinned: false,
        isClientOnline: true,
        lastSyncTime: new Date(),
        isBusy: true,
      },
      global: {
        stubs: {
          AgentThemeToggle: true,
        },
      },
    })

    expect(wrapper.find('.sub-status-pill').text()).toBe('Running')
    expect(wrapper.find('.sub-status-pill').classes()).toContain('status-running')
  })

  it('shows Completed when not busy and task status is FINISHED', () => {
    const wrapper = mount(DetailHeader, {
      props: {
        task: {
          id: 'agy:sess-1',
          title: 'Test Session',
          status: 'FINISHED',
        } as any,
        isPinned: false,
        isClientOnline: true,
        lastSyncTime: new Date(),
        isBusy: false,
      },
    })

    expect(wrapper.find('.sub-status-pill').text()).toBe('Completed')
    expect(wrapper.find('.sub-status-pill').classes()).toContain('status-completed')
    expect(wrapper.find('.theme-toggle-btn').exists()).toBe(false)
  })

  it('exposes theme toggle inside the header action menu', async () => {
    const wrapper = mount(DetailHeader, {
      props: {
        task: {
          id: 'agy:sess-1',
          title: 'Test Session',
          status: 'FINISHED',
        } as any,
        isPinned: false,
        isClientOnline: true,
        lastSyncTime: new Date(),
        isBusy: false,
        showActionMenu: true,
      },
    })

    const themeBtn = wrapper.find('button[data-action="toggleTheme"]')
    expect(themeBtn.exists()).toBe(true)
    const beforeText = themeBtn.text()
    await themeBtn.trigger('click')
    expect(wrapper.emitted('toggleMenu')).toBeTruthy()
    expect(wrapper.find('button[data-action="toggleTheme"]').text()).not.toBe(beforeText)
  })
})
