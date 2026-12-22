import { describe, it, expect, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { locale, setLocale, toggleLocale, t, getLocaleMessages, formatRelativeTime } from '../index'
import AgentLocaleToggle from '@agent/components/common/AgentLocaleToggle.vue'

function extractPlaceholders(value: string): string[] {
  const matches = value.match(/\{[a-zA-Z0-9_]+\}/g) || []
  return Array.from(new Set(matches)).sort()
}

describe('i18n', () => {
  beforeEach(() => {
    setLocale('en')
  })

  it('switches locale, updates documentElement.lang, and translates keys between en and zh', () => {
    expect(locale.value).toBe('en')
    expect(document.documentElement.lang).toBe('en')
    expect(t('settings.language')).toBe('Language')
    expect(t('env.prodReadLabel')).toBe('Prod Read')
    expect(t('env.prodReadDesc')).toBe('Allow prod read-only')
    expect(t('rooms.title')).toBe('Agent Rooms')

    toggleLocale()
    expect(locale.value).toBe('zh')
    expect(document.documentElement.lang).toBe('zh-CN')
    expect(t('settings.language')).toBe('界面语言')
    expect(t('env.prodReadDesc')).toBe('允许只读生产数据')
    expect(t('rooms.title')).toBe('Agent 群聊')
  })

  it('interpolates template parameters and falls back cleanly for unknown keys', () => {
    setLocale('en')
    expect(t('composer.workOn', { repo: 'airhelm' })).toBe('Work on airhelm...')
    expect(t('section.more', { count: 4 })).toBe('More (4)')

    setLocale('zh')
    expect(t('composer.workOn', { repo: 'airhelm' })).toBe('在 airhelm 中开始...')
    expect(t('section.more', { count: 4 })).toBe('展开更多 (4)')

    expect(t('nonexistent.key')).toBe('nonexistent.key')
  })

  it('maintains 100% key and placeholder parity between zh and en dictionaries', () => {
    const zh = getLocaleMessages('zh')
    const en = getLocaleMessages('en')
    const zhKeys = Object.keys(zh).sort()
    const enKeys = Object.keys(en).sort()

    expect(zhKeys).toEqual(enKeys)

    for (const key of zhKeys) {
      expect(zh[key].trim().length, `zh key "${key}" should be non-empty`).toBeGreaterThan(0)
      expect(en[key].trim().length, `en key "${key}" should be non-empty`).toBeGreaterThan(0)
      expect(extractPlaceholders(zh[key]), `placeholders mismatch for "${key}"`).toEqual(
        extractPlaceholders(en[key])
      )
    }
  })

  it('formats relative timestamps according to active locale', () => {
    const twoMinutesAgo = new Date(Date.now() - 2 * 60 * 1000).toISOString()

    setLocale('en')
    expect(formatRelativeTime(twoMinutesAgo)).toBe('2m ago')

    setLocale('zh')
    expect(formatRelativeTime(twoMinutesAgo)).toBe('2分钟前')
  })

  it('AgentLocaleToggle toggles between en and zh reactively', async () => {
    setLocale('en')
    const wrapper = mount(AgentLocaleToggle)
    expect(wrapper.text()).toBe('中')

    await wrapper.trigger('click')
    expect(locale.value).toBe('zh')
    expect(wrapper.text()).toBe('EN')
  })
})
