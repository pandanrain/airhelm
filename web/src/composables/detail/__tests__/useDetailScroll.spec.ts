import { computed, ref } from 'vue'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useDetailScroll } from '../useDetailScroll'

function makeScrollElement(scrollHeight = 1000, clientHeight = 400, scrollTop = 600) {
  const el = document.createElement('div')
  Object.defineProperty(el, 'scrollHeight', { value: scrollHeight, configurable: true, writable: true })
  Object.defineProperty(el, 'clientHeight', { value: clientHeight, configurable: true, writable: true })
  el.scrollTop = scrollTop
  el.scrollTo = vi.fn((opts: any) => {
    if (typeof opts === 'object' && opts && typeof opts.top === 'number') {
      el.scrollTop = opts.top
    }
  }) as any
  return el
}

describe('useDetailScroll', () => {
  let rafQueue: FrameRequestCallback[] = []
  let origRaf: typeof window.requestAnimationFrame
  let origCaf: typeof window.cancelAnimationFrame

  beforeEach(() => {
    rafQueue = []
    origRaf = window.requestAnimationFrame
    origCaf = window.cancelAnimationFrame
    let nextId = 1
    const active = new Map<number, FrameRequestCallback>()
    window.requestAnimationFrame = vi.fn((cb: FrameRequestCallback) => {
      const id = nextId++
      active.set(id, cb)
      rafQueue.push((ts) => {
        if (active.delete(id)) cb(ts)
      })
      return id
    })
    window.cancelAnimationFrame = vi.fn((id: number) => {
      active.delete(id)
    })
  })

  afterEach(() => {
    window.requestAnimationFrame = origRaf
    window.cancelAnimationFrame = origCaf
  })

  function flushRaf() {
    const batch = rafQueue.splice(0, rafQueue.length)
    batch.forEach((cb) => cb(performance.now()))
  }

  it('locks auto-scroll immediately on upward wheel once initially scrolled', () => {
    const scroll = useDetailScroll({
      isWorking: computed(() => true),
      isContentLoading: computed(() => false),
      onLoadEarlier: vi.fn(),
      getMountTimestamp: () => 0,
    })

    const el = makeScrollElement(1000, 400, 0)
    scroll.chatScrollRef.value = el
    scroll.pinInitialScrollToBottom()
    flushRaf()

    expect(scroll.isInitialScrolled.value).toBe(true)
    expect(scroll.isUserScrolledUp.value).toBe(false)

    scroll.handleWheel({ deltaY: -40 } as WheelEvent)
    expect(scroll.isUserScrolledUp.value).toBe(true)

    // Subsequent scheduled scroll must not yank user back to bottom
    el.scrollTop = 300
    scroll.scheduleScrollToBottom()
    flushRaf()
    expect(el.scrollTop).toBe(300)
  })

  it('locks synchronously when scrollTop decreases and unlocks only within 12px of bottom', () => {
    const scroll = useDetailScroll({
      isWorking: computed(() => false),
      isContentLoading: computed(() => false),
      onLoadEarlier: vi.fn(),
      getMountTimestamp: () => 0,
    })

    const el = makeScrollElement(1000, 400, 0)
    scroll.chatScrollRef.value = el
    scroll.pinInitialScrollToBottom()
    flushRaf()
    expect(el.scrollTop).toBe(1000)

    // Simulate user scrolling up to 520 (distance from bottom = 1000 - (520 + 400) = 80 > 60)
    el.scrollTop = 520
    scroll.onChatScroll()
    expect(scroll.isUserScrolledUp.value).toBe(true)

    flushRaf()
    expect(scroll.showScrollBottom.value).toBe(true)

    // Move to 25px from bottom (within hysteresis deadzone 12..35): stays locked
    el.scrollTop = 575
    scroll.onChatScroll()
    flushRaf()
    expect(scroll.isUserScrolledUp.value).toBe(true)
    expect(scroll.showScrollBottom.value).toBe(false)

    // Move within 12px of bottom (scrollTop = 592 -> distance = 8): unlocks
    el.scrollTop = 592
    scroll.onChatScroll()
    flushRaf()
    expect(scroll.isUserScrolledUp.value).toBe(false)
  })

  it('ignores programmatic scrollTop changes during runProgrammaticScroll', () => {
    const scroll = useDetailScroll({
      isWorking: computed(() => false),
      isContentLoading: computed(() => false),
      onLoadEarlier: vi.fn(),
      getMountTimestamp: () => 0,
    })

    const el = makeScrollElement(1000, 400, 0)
    scroll.chatScrollRef.value = el
    scroll.pinInitialScrollToBottom()
    flushRaf()

    scroll.runProgrammaticScroll(() => {
      el.scrollTop = 450
      scroll.onChatScroll()
    })
    expect(scroll.isUserScrolledUp.value).toBe(false)
    flushRaf()
    expect(scroll.isUserScrolledUp.value).toBe(false)
  })
})
