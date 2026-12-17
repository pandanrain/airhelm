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
      global: {
        stubs: {
          AgentThemeToggle: true,
        },
      },
    })

    expect(wrapper.find('.sub-status-pill').text()).toBe('Completed')
    expect(wrapper.find('.sub-status-pill').classes()).toContain('status-completed')
  })
})
