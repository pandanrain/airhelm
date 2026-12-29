import { describe, it, expect, beforeEach } from 'vitest'
import { ensureLocaleLoaded, setLocale } from '@agent/i18n'
import {
  localizeEngineBalance,
  localizeEngineQuotaNote,
  localizeModelLabel,
  localizeQuotaWindowLabel,
} from '../engineI18n'

describe('engineI18n', () => {
  beforeEach(async () => {
    await Promise.all([ensureLocaleLoaded('en'), ensureLocaleLoaded('zh')])
    setLocale('en')
  })

  it('localizes Hunyuan model labels when locale is en', () => {
    expect(localizeModelLabel('混元 4 Standard')).toBe('Hunyuan 4 Standard')
    expect(localizeModelLabel('混元 T1 (Thinking)')).toBe('Hunyuan T1 (Thinking)')
    expect(localizeModelLabel('Claude Sonnet 4.6')).toBe('Claude Sonnet 4.6')

    setLocale('zh')
    expect(localizeModelLabel('混元 4 Standard')).toBe('混元 4 Standard')
  })

  it('localizes engine balances, quota windows, and diagnostic notes in en', () => {
    expect(localizeEngineBalance('待检测')).toBe('Pending check')
    expect(localizeEngineBalance('插件已就绪')).toBe('Plugin ready')
    expect(localizeEngineBalance('未配置 API Key')).toBe('API key not set')
    expect(localizeEngineBalance('Gemini 最低 85%')).toBe('Gemini min 85%')
    expect(localizeEngineBalance('API 余额 ¥33.84')).toBe('API Balance ¥33.84')
    expect(localizeEngineBalance('5 小时 83% · 每周 95%')).toBe('5h 83% · Weekly 95%')
    expect(localizeEngineBalance('Gemini.app 任务模式就绪')).toBe('Gemini.app Task Mode ready')

    expect(localizeQuotaWindowLabel('Gemini Pro · 每周')).toBe('Gemini Pro · Weekly')
    expect(localizeQuotaWindowLabel('5 小时')).toBe('5h')
    expect(localizeQuotaWindowLabel('主要周期')).toBe('Primary window')

    expect(localizeEngineQuotaNote('可在本机 Antigravity CLI 中运行 /usage 查看。')).toBe(
      'Run /usage in your local Antigravity CLI to inspect quota.'
    )
    expect(localizeEngineQuotaNote('通过本机 /Applications/Gemini.app 任务模式执行（受单实例串行锁保护）。')).toBe(
      'Runs via local /Applications/Gemini.app Task Mode (protected by a single-instance serial lock).'
    )
  })
})
