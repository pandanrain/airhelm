import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { defineComponent } from 'vue'
import { mount } from '@vue/test-utils'
import { setLocale } from '@agent/i18n'
import { useVoiceInput } from '@agent/composables/useVoiceInput'

class MockSpeechRecognition {
  lang = ''
  continuous = false
  interimResults = false
  maxAlternatives = 1
  onstart: (() => void) | null = null
  onend: (() => void) | null = null
  onerror: ((e: any) => void) | null = null
  onresult: ((e: any) => void) | null = null
  started = false
  stopped = false

  start() {
    this.started = true
    this.onstart?.()
  }

  stop() {
    this.stopped = true
    this.onend?.()
  }

  abort() {
    this.stopped = true
    this.onend?.()
  }
}

describe('useVoiceInput', () => {
  let lastInstance: MockSpeechRecognition | null = null

  beforeEach(() => {
    lastInstance = null
    localStorage.clear()
    setLocale('en')
    ;(window as any).SpeechRecognition = class extends MockSpeechRecognition {
      constructor() {
        super()
        lastInstance = this
      }
    }
    delete (window as any).webkitSpeechRecognition
  })

  afterEach(() => {
    vi.restoreAllMocks()
    delete (window as any).SpeechRecognition
    delete (window as any).webkitSpeechRecognition
  })

  it('captures interim and final transcripts via Web Speech API and stops cleanly', async () => {
    const finals: string[] = []
    const Harness = defineComponent({
      setup() {
        return useVoiceInput({
          lang: 'zh-CN',
          onTranscript: (text) => finals.push(text),
        })
      },
      template: '<div />',
    })

    const wrapper = mount(Harness)
    const vm = wrapper.vm as any
    expect(vm.isSupported).toBe(true)
    expect(vm.isListening).toBe(false)

    await vm.start()
    expect(vm.isListening).toBe(true)
    expect(lastInstance?.lang).toBe('zh-CN')

    lastInstance?.onresult?.({
      resultIndex: 0,
      results: [
        Object.assign([{ transcript: '请帮我修复' }], { isFinal: false }),
      ],
    })
    expect(vm.interimTranscript).toBe('请帮我修复')
    expect(finals).toEqual([])

    lastInstance?.onresult?.({
      resultIndex: 0,
      results: [
        Object.assign([{ transcript: '请帮我修复登录鉴权问题' }], { isFinal: true }),
      ],
    })
    expect(finals).toEqual(['请帮我修复登录鉴权问题'])
    expect(vm.interimTranscript).toBe('')

    vm.stop()
    expect(vm.isListening).toBe(false)
    wrapper.unmount()
  })

  it('supports customTranscriber hook even without Web Speech API', async () => {
    delete (window as any).SpeechRecognition
    const finals: string[] = []
    const stopSpy = vi.fn()
    const startSpy = vi.fn(({ onInterim, onFinal, onEnd }) => {
      onInterim('本地转写中')
      onFinal('本地 Whisper 转写结果')
      onEnd()
    })

    const Harness = defineComponent({
      setup() {
        return useVoiceInput({
          customTranscriber: {
            start: startSpy,
            stop: stopSpy,
          },
          onTranscript: (text) => finals.push(text),
        })
      },
      template: '<div />',
    })

    const wrapper = mount(Harness)
    const vm = wrapper.vm as any
    expect(vm.isSupported).toBe(true)

    await vm.start()
    expect(startSpy).toHaveBeenCalledTimes(1)
    expect(finals).toEqual(['本地 Whisper 转写结果'])
    expect(vm.isListening).toBe(false)
    wrapper.unmount()
  })

  it('defaults to zh-CN for Chinese browser languages even under English UI and supports live toggle', async () => {
    vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['en-US', 'zh-CN'])

    const Harness = defineComponent({
      setup() {
        return useVoiceInput()
      },
      template: '<div />',
    })

    const wrapper = mount(Harness)
    const vm = wrapper.vm as any
    expect(vm.voiceLang).toBe('zh-CN')

    await vm.start()
    expect(lastInstance?.lang).toBe('zh-CN')

    vm.toggleVoiceLang()
    await Promise.resolve()
    expect(vm.voiceLang).toBe('en-US')
    expect(localStorage.getItem('airhelm_voice_lang')).toBe('en-US')
    expect(lastInstance?.lang).toBe('en-US')
    expect(vm.isListening).toBe(true)

    wrapper.unmount()
  })
})
