import { onUnmounted, ref } from 'vue'
import { locale, t } from '@agent/i18n'

export type VoiceRecognitionLang = 'zh-CN' | 'en-US'

const VOICE_LANG_STORAGE_KEY = 'airhelm_voice_lang'
const ZH_TIMEZONES = new Set([
  'Asia/Shanghai',
  'Asia/Chongqing',
  'Asia/Harbin',
  'Asia/Urumqi',
  'Asia/Hong_Kong',
  'Asia/Macau',
  'Asia/Taipei',
])

export function normalizeVoiceLang(raw?: string | null): VoiceRecognitionLang | null {
  if (!raw) return null
  const lower = raw.trim().toLowerCase()
  if (lower.startsWith('zh')) return 'zh-CN'
  if (lower.startsWith('en')) return 'en-US'
  return null
}

/**
 * Resolve initial speech recognition language, keeping Chinese support available
 * even when the UI or browser locale is English (e.g. zh-CN users on en-US macOS/Chrome).
 */
export function detectDefaultVoiceLang(): VoiceRecognitionLang {
  try {
    const saved = typeof localStorage !== 'undefined' ? localStorage.getItem(VOICE_LANG_STORAGE_KEY) : null
    const parsed = normalizeVoiceLang(saved)
    if (parsed) return parsed
  } catch {}
  if (locale.value === 'zh') return 'zh-CN'
  try {
    if (typeof navigator !== 'undefined') {
      const langs = Array.isArray(navigator.languages) && navigator.languages.length > 0
        ? navigator.languages
        : (navigator.language ? [navigator.language] : [])
      if (langs.some((item) => String(item).toLowerCase().startsWith('zh'))) {
        return 'zh-CN'
      }
    }
  } catch {}
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (tz && ZH_TIMEZONES.has(tz)) {
      return 'zh-CN'
    }
  } catch {}
  return 'en-US'
}

export interface VoiceInputOptions {
  lang?: string
  onTranscript?: (finalText: string) => void
  onError?: (message: string) => void
  /**
   * 可选扩展钩子：未来接入本地 Whisper / 服务端转写时可覆盖默认浏览器 Web Speech API。
   */
  customTranscriber?: {
    start: (callbacks: {
      onInterim: (text: string) => void
      onFinal: (text: string) => void
      onError: (msg: string) => void
      onEnd: () => void
    }) => void | Promise<void>
    stop: () => void
  }
}

interface SpeechRecognitionAlternativeLike {
  transcript: string
}

interface SpeechRecognitionResultLike {
  isFinal: boolean
  0: SpeechRecognitionAlternativeLike
}

interface SpeechRecognitionEventLike {
  resultIndex: number
  results: {
    length: number
    [index: number]: SpeechRecognitionResultLike
  }
}

interface SpeechRecognitionErrorEventLike {
  error?: string
  message?: string
}

interface SpeechRecognitionLike {
  lang: string
  continuous: boolean
  interimResults: boolean
  maxAlternatives: number
  onstart: (() => void) | null
  onresult: ((event: SpeechRecognitionEventLike) => void) | null
  onerror: ((event: SpeechRecognitionErrorEventLike) => void) | null
  onend: (() => void) | null
  start: () => void
  stop: () => void
  abort: () => void
}

type SpeechRecognitionCtor = new () => SpeechRecognitionLike

function getSpeechRecognitionCtor(): SpeechRecognitionCtor | null {
  if (typeof window === 'undefined') return null
  const w = window as unknown as {
    SpeechRecognition?: SpeechRecognitionCtor
    webkitSpeechRecognition?: SpeechRecognitionCtor
  }
  return w.SpeechRecognition || w.webkitSpeechRecognition || null
}

function mapSpeechErrorMessage(code?: string): string {
  switch ((code || '').toLowerCase()) {
    case 'not-allowed':
    case 'service-not-allowed':
      return t('voice.permDenied')
    case 'no-speech':
      return t('voice.noSpeech')
    case 'audio-capture':
      return t('voice.noMic')
    case 'network':
      return t('voice.networkErr')
    case 'aborted':
      return ''
    default:
      return code ? t('voice.failedWithCode', { code }) : t('voice.failed')
  }
}

export function useVoiceInput(options: VoiceInputOptions = {}) {
  const isSupported = ref(Boolean(options.customTranscriber || getSpeechRecognitionCtor()))
  const isListening = ref(false)
  const interimTranscript = ref('')
  const errorMessage = ref('')
  const explicitLangOverride = normalizeVoiceLang(options.lang) ? null : options.lang
  const voiceLang = ref<VoiceRecognitionLang>(
    normalizeVoiceLang(options.lang) || detectDefaultVoiceLang()
  )

  let recognition: SpeechRecognitionLike | null = null
  let manualStop = false

  const abortCurrentRecognition = () => {
    const current = recognition
    recognition = null
    if (current) {
      manualStop = true
      try {
        current.abort()
      } catch {
        try {
          current.stop()
        } catch {}
      }
    }
  }

  const stop = () => {
    manualStop = true
    interimTranscript.value = ''
    if (options.customTranscriber) {
      try {
        options.customTranscriber.stop()
      } catch {}
      isListening.value = false
      return
    }
    if (recognition) {
      try {
        recognition.stop()
      } catch {}
    }
    isListening.value = false
  }

  const start = async () => {
    errorMessage.value = ''
    if (isListening.value) {
      stop()
      return
    }

    if (options.customTranscriber) {
      manualStop = false
      isListening.value = true
      interimTranscript.value = ''
      try {
        await options.customTranscriber.start({
          onInterim: (text) => {
            interimTranscript.value = text
          },
          onFinal: (text) => {
            interimTranscript.value = ''
            const clean = text.trim()
            if (clean) options.onTranscript?.(clean)
          },
          onError: (msg) => {
            errorMessage.value = msg
            options.onError?.(msg)
          },
          onEnd: () => {
            isListening.value = false
            interimTranscript.value = ''
          },
        })
      } catch (err: any) {
        isListening.value = false
        const msg = err?.message || t('voice.startFailed')
        errorMessage.value = msg
        options.onError?.(msg)
      }
      return
    }

    const Ctor = getSpeechRecognitionCtor()
    if (!Ctor) {
      isSupported.value = false
      const msg = t('voice.unsupported')
      errorMessage.value = msg
      options.onError?.(msg)
      return
    }

    manualStop = false
    const rec = new Ctor()
    rec.lang = explicitLangOverride || voiceLang.value
    rec.continuous = false
    rec.interimResults = true
    rec.maxAlternatives = 1

    rec.onstart = () => {
      if (recognition !== rec) return
      isListening.value = true
      interimTranscript.value = ''
    }

    rec.onresult = (event) => {
      if (recognition !== rec) return
      let interim = ''
      let finalChunk = ''
      for (let i = event.resultIndex; i < event.results.length; i++) {
        const res = event.results[i]
        const text = res?.[0]?.transcript || ''
        if (res?.isFinal) {
          finalChunk += text
        } else {
          interim += text
        }
      }
      interimTranscript.value = interim.trim()
      const cleanFinal = finalChunk.trim()
      if (cleanFinal) {
        options.onTranscript?.(cleanFinal)
      }
    }

    rec.onerror = (event) => {
      if (recognition !== rec) return
      const msg = mapSpeechErrorMessage(event?.error)
      if (msg && !manualStop) {
        errorMessage.value = msg
        options.onError?.(msg)
      }
      isListening.value = false
      interimTranscript.value = ''
    }

    rec.onend = () => {
      if (recognition !== rec) return
      isListening.value = false
      interimTranscript.value = ''
      recognition = null
    }

    recognition = rec
    try {
      rec.start()
    } catch (err: any) {
      if (recognition === rec) recognition = null
      isListening.value = false
      const msg = err?.message || t('voice.cannotStart')
      errorMessage.value = msg
      options.onError?.(msg)
    }
  }

  const setVoiceLang = (next: VoiceRecognitionLang) => {
    voiceLang.value = next
    try {
      if (typeof localStorage !== 'undefined') {
        localStorage.setItem(VOICE_LANG_STORAGE_KEY, next)
      }
    } catch {}
    if (isListening.value && !options.customTranscriber) {
      abortCurrentRecognition()
      isListening.value = false
      interimTranscript.value = ''
      void start()
    }
  }

  const toggleVoiceLang = () => {
    setVoiceLang(voiceLang.value === 'zh-CN' ? 'en-US' : 'zh-CN')
  }

  const toggle = () => {
    if (isListening.value) {
      stop()
    } else {
      void start()
    }
  }

  onUnmounted(() => {
    if (recognition) {
      try {
        recognition.abort()
      } catch {}
      recognition = null
    }
    if (options.customTranscriber && isListening.value) {
      try {
        options.customTranscriber.stop()
      } catch {}
    }
  })

  return {
    isSupported,
    isListening,
    interimTranscript,
    errorMessage,
    voiceLang,
    setVoiceLang,
    toggleVoiceLang,
    start,
    stop,
    toggle,
  }
}
