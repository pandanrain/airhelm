import { describe, it, expect, beforeEach } from 'vitest'
import { locale, setLocale, toggleLocale, t } from '../index'

describe('i18n', () => {
  beforeEach(() => {
    setLocale('en')
  })

  it('switches locale and translates keys between en and zh', () => {
    expect(locale.value).toBe('en')
    expect(t('settings.language')).toBe('Language')
    expect(t('env.prodReadLabel')).toBe('Prod Read')
    expect(t('env.prodReadDesc')).toBe('Allow prod read-only')

    toggleLocale()
    expect(locale.value).toBe('zh')
    expect(t('settings.language')).toBe('界面语言')
    expect(t('env.prodReadDesc')).toBe('允许只读生产数据')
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
})
