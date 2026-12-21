import { onUnmounted, ref } from 'vue'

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
      return '麦克风权限未开启，请在浏览器设置中允许语音输入'
    case 'no-speech':
      return '未检测到语音输入，请重试'
    case 'audio-capture':
      return '未找到可用麦克风设备'
    case 'network':
      return '语音识别网络异常，请检查连接'
    case 'aborted':
      return ''
    default:
      return code ? `语音识别失败 (${code})` : '语音识别失败'
  }
}

export function useVoiceInput(options: VoiceInputOptions = {}) {
  const isSupported = ref(Boolean(options.customTranscriber || getSpeechRecognitionCtor()))
  const isListening = ref(false)
  const interimTranscript = ref('')
  const errorMessage = ref('')

  let recognition: SpeechRecognitionLike | null = null
  let manualStop = false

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
        const msg = err?.message || '语音输入启动失败'
        errorMessage.value = msg
        options.onError?.(msg)
      }
      return
    }

    const Ctor = getSpeechRecognitionCtor()
    if (!Ctor) {
      isSupported.value = false
      const msg = '当前浏览器暂不支持 Web Speech 语音输入'
      errorMessage.value = msg
      options.onError?.(msg)
      return
    }

    manualStop = false
    const rec = new Ctor()
    rec.lang = options.lang || (typeof navigator !== 'undefined' && navigator.language ? navigator.language : 'zh-CN')
    rec.continuous = false
    rec.interimResults = true
    rec.maxAlternatives = 1

    rec.onstart = () => {
      isListening.value = true
      interimTranscript.value = ''
    }

    rec.onresult = (event) => {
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
      const msg = mapSpeechErrorMessage(event?.error)
      if (msg && !manualStop) {
        errorMessage.value = msg
        options.onError?.(msg)
      }
      isListening.value = false
      interimTranscript.value = ''
    }

    rec.onend = () => {
      isListening.value = false
      interimTranscript.value = ''
      if (recognition === rec) {
        recognition = null
      }
    }

    recognition = rec
    try {
      rec.start()
    } catch (err: any) {
      recognition = null
      isListening.value = false
      const msg = err?.message || '无法启动语音识别'
      errorMessage.value = msg
      options.onError?.(msg)
    }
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
    start,
    stop,
    toggle,
  }
}
