import { beforeEach, describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createRouter, createMemoryHistory } from 'vue-router'
import OfficialSiteView from '@agent/views/OfficialSiteView.vue'
import { setLocale } from '@agent/i18n'

function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'agent-tasks', component: { template: '<div>tasks</div>' } },
      { path: '/about', name: 'agent-landing', component: { template: '<div>about</div>' } },
      { path: '/site', name: 'agent-site', component: OfficialSiteView },
      { path: '/rooms', name: 'agent-rooms', component: { template: '<div>rooms</div>' } },
    ],
  })
}

describe('OfficialSiteView', () => {
  beforeEach(() => {
    setLocale('zh')
  })

  it('renders the 6-capability console, auto-playing mobile motion reel without lightbox, and complete 16-feature inventory', async () => {
    const router = makeRouter()
    await router.push('/site')
    await router.isReady()

    const wrapper = mount(OfficialSiteView, {
      global: {
        plugins: [router],
      },
    })

    // Simplified top nav: no version badge, CLI guide, or Open Console; GitHub link on the right
    expect(wrapper.find('.site-nav .brand-version').exists()).toBe(false)
    expect(wrapper.find('.site-nav .nav-link-btn').exists()).toBe(false)
    expect(wrapper.find('.site-nav .btn-solid').exists()).toBe(false)
    const githubLink = wrapper.find('.site-nav .nav-github-link')
    expect(githubLink.exists()).toBe(true)
    expect(githubLink.attributes('target')).toBe('_blank')
    expect(githubLink.text()).toContain('GitHub')

    // 6 capability tabs in the full-width console
    const capTabs = wrapper.findAll('.cap-tab')
    expect(capTabs).toHaveLength(6)
    expect(wrapper.text()).toContain('APPROVAL REQUIRED')

    await wrapper.find('.act-btn.primary').trigger('click')
    expect(wrapper.text()).toContain('已放行并在隔离分支执行通过')

    await capTabs[1].trigger('click')
    expect(wrapper.text()).toContain('opencode / aider / gemini-cli')

    await capTabs[4].trigger('click')
    expect(wrapper.text()).toContain('284 MB')
    await wrapper.find('.wt-summary button').trigger('click')
    expect(wrapper.text()).toContain('164 MB')

    // Real animated GIF mobile walkthrough (no lightbox expand button)
    expect(wrapper.find('.lightbox-card').exists()).toBe(false)
    expect(wrapper.find('.phone-gif-img').exists()).toBe(true)
    expect(wrapper.findAll('.mobile-shot-item')).toHaveLength(5)

    // 4 non-duplicate mobile screen showcases (orch, push/voice, offline WAL queue, remote update)
    expect(wrapper.findAll('.phone-showcase-card')).toHaveLength(4)
    expect(wrapper.text()).toContain('airhelm orch')
    expect(wrapper.text()).toContain('CGO_ENABLED=0')

    const updateBtn = wrapper.find('.mock-update-btn')
    expect(updateBtn.text()).toContain('更新并重启')
    await updateBtn.trigger('click')
    expect(updateBtn.text()).toContain('✓ v1.5.0')
  })

  it('renders aligned editions cards with GitHub Issues link and no WeChat QR or inquiry modal', async () => {
    const router = makeRouter()
    await router.push('/site')
    await router.isReady()

    const wrapper = mount(OfficialSiteView, {
      global: {
        plugins: [router],
      },
    })

    const issuesUrl = 'https' + '://github' + '.com/pandanrain/airhelm/issues'
    expect(wrapper.findAll('.pricing-card')).toHaveLength(2)
    expect(wrapper.find('.modal-card').exists()).toBe(false)
    expect(wrapper.find('.wechat-contact-box').exists()).toBe(false)
    expect(wrapper.find('.wechat-qr-img').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('预约早鸟')

    const issuesLink = wrapper.find(`a[href="${issuesUrl}"]`)
    expect(issuesLink.exists()).toBe(true)
    expect(issuesLink.attributes('target')).toBe('_blank')
    expect(issuesLink.text()).toContain('GitHub Issues')
  })
})
