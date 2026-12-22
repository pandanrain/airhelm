import { ref, watch, nextTick, type ComputedRef } from 'vue'

export interface UseDetailScrollOptions {
  isWorking: ComputedRef<boolean>
  isContentLoading: ComputedRef<boolean>
  onLoadEarlier: () => void
  onCollapseEmptyInput?: () => void
  getMountTimestamp: () => number
  onInitialScrolled?: () => void
}

export function useDetailScroll(options: UseDetailScrollOptions) {
  const showScrollBottom = ref(false)
  const chatScrollRef = ref<HTMLElement | null>(null)
  const messagesWrapperRef = ref<HTMLElement | null>(null)
  const earlierSentinelRef = ref<HTMLElement | null>(null)
  const isInitialScrolled = ref(false)
  const isUserScrolledUp = ref(false)
  const isUserTouching = ref(false)

  let messagesResizeObserver: ResizeObserver | null = null
  let earlierIntersectionObserver: IntersectionObserver | null = null
  let scrollRafId: number | null = null
  let autoScrollRafId: number | null = null
  let lastScrollTop = 0
  let programmaticScrollCount = 0

  function cancelPendingAutoScroll() {
    if (autoScrollRafId !== null) {
      cancelAnimationFrame(autoScrollRafId)
      autoScrollRafId = null
    }
  }

  function handleWheel(e: WheelEvent) {
    if (e.deltaY < 0 && isInitialScrolled.value) {
      cancelPendingAutoScroll()
      isUserScrolledUp.value = true
    }
  }

  function handleTouchStart() {
    isUserTouching.value = true
    cancelPendingAutoScroll()
  }

  function handleTouchEnd() {
    isUserTouching.value = false
    if (chatScrollRef.value) {
      const { scrollTop, scrollHeight, clientHeight } = chatScrollRef.value
      lastScrollTop = scrollTop
      const distanceFromBottom = scrollHeight - (scrollTop + clientHeight)
      if (distanceFromBottom <= 12) {
        isUserScrolledUp.value = false
      } else if (distanceFromBottom > 35) {
        isUserScrolledUp.value = true
      }
    }
  }

  function runProgrammaticScroll(fn: () => void) {
    programmaticScrollCount++
    try {
      fn()
      if (chatScrollRef.value) {
        lastScrollTop = chatScrollRef.value.scrollTop
      }
    } finally {
      requestAnimationFrame(() => {
        if (chatScrollRef.value) {
          lastScrollTop = chatScrollRef.value.scrollTop
        }
        programmaticScrollCount = Math.max(0, programmaticScrollCount - 1)
      })
    }
  }

  function pinInitialScrollToBottom() {
    const el = chatScrollRef.value
    if (!el) return
    isUserScrolledUp.value = false
    showScrollBottom.value = false
    runProgrammaticScroll(() => {
      el.scrollTop = el.scrollHeight
    })
    // 同步置底并立即解除隐藏，避免等待下一帧先绘出白屏再闪现
    isInitialScrolled.value = true
    options.onInitialScrolled?.()
    requestAnimationFrame(() => {
      const currentEl = chatScrollRef.value
      if (currentEl && !isUserScrolledUp.value && !isUserTouching.value) {
        const diff = currentEl.scrollHeight - (currentEl.scrollTop + currentEl.clientHeight)
        if (diff > 2) {
          runProgrammaticScroll(() => {
            currentEl.scrollTop = currentEl.scrollHeight
          })
        }
      }
    })
  }

  function scheduleScrollToBottom() {
    if (autoScrollRafId !== null) return
    if (isUserScrolledUp.value || isUserTouching.value || !chatScrollRef.value) return
    autoScrollRafId = requestAnimationFrame(() => {
      autoScrollRafId = null
      const scrollEl = chatScrollRef.value
      if (!scrollEl || !isInitialScrolled.value || isUserScrolledUp.value || isUserTouching.value) {
        return
      }
      const diff = scrollEl.scrollHeight - (scrollEl.scrollTop + scrollEl.clientHeight)
      if (diff > 2) {
        runProgrammaticScroll(() => {
          scrollEl.scrollTop = scrollEl.scrollHeight
        })
      }
    })
  }

  watch(messagesWrapperRef, (el) => {
    if (messagesResizeObserver) {
      messagesResizeObserver.disconnect()
      messagesResizeObserver = null
    }
    if (!el || typeof ResizeObserver === 'undefined') return
    messagesResizeObserver = new ResizeObserver(() => {
      if (!isInitialScrolled.value || isUserScrolledUp.value || isUserTouching.value) {
        return
      }
      const mountTs = options.getMountTimestamp()
      const inSettleWindow = mountTs > 0 && (Date.now() - mountTs) < 2500
      if (!inSettleWindow && !options.isWorking.value) {
        return
      }
      scheduleScrollToBottom()
    })
    messagesResizeObserver.observe(el)
  })

  watch([earlierSentinelRef, chatScrollRef], ([sentinel, scrollEl]) => {
    if (earlierIntersectionObserver) {
      earlierIntersectionObserver.disconnect()
      earlierIntersectionObserver = null
    }
    if (!sentinel || !scrollEl || typeof IntersectionObserver === 'undefined') return
    earlierIntersectionObserver = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (!entry.isIntersecting || !isInitialScrolled.value || options.isContentLoading.value) continue
          options.onLoadEarlier()
        }
      },
      { root: scrollEl, rootMargin: '80px 0px 0px 0px', threshold: 0 }
    )
    earlierIntersectionObserver.observe(sentinel)
  })

  function onChatScroll() {
    options.onCollapseEmptyInput?.()
    if (chatScrollRef.value && isInitialScrolled.value && programmaticScrollCount === 0) {
      const currentTop = chatScrollRef.value.scrollTop
      if (currentTop < lastScrollTop - 1) {
        cancelPendingAutoScroll()
        isUserScrolledUp.value = true
      }
      lastScrollTop = currentTop
    }
    if (scrollRafId !== null) return
    scrollRafId = requestAnimationFrame(() => {
      scrollRafId = null
      if (!chatScrollRef.value || !isInitialScrolled.value || programmaticScrollCount > 0) return
      const { scrollTop, scrollHeight, clientHeight } = chatScrollRef.value
      lastScrollTop = scrollTop
      const distanceFromBottom = scrollHeight - (scrollTop + clientHeight)

      if (distanceFromBottom <= 12) {
        isUserScrolledUp.value = false
      } else if (distanceFromBottom > 35) {
        isUserScrolledUp.value = true
      }
      showScrollBottom.value = distanceFromBottom > 60
    })
  }

  function handleScrollToBottomClick() {
    isUserScrolledUp.value = false
    showScrollBottom.value = false
    scrollToBottom(true, true)
  }

  function scrollToBottom(smooth = false, force = false) {
    // 当用户主动上滑阅读，或手指正在屏幕上触摸滑动时，坚决不自动置底，把控制权 100% 交还给用户
    if ((isUserScrolledUp.value || isUserTouching.value) && !force) {
      return
    }
    nextTick(() => {
      if (chatScrollRef.value) {
        runProgrammaticScroll(() => {
          if (!chatScrollRef.value) return
          if (smooth) {
            chatScrollRef.value.scrollTo({
              top: chatScrollRef.value.scrollHeight,
              behavior: 'smooth'
            })
          } else {
            chatScrollRef.value.scrollTop = chatScrollRef.value.scrollHeight
          }
        })
        // 仅非 smooth 模式在第二帧校准高度，避免打断平滑滚动动画
        if (!smooth) {
          requestAnimationFrame(() => {
            if (chatScrollRef.value && (!isUserScrolledUp.value || force)) {
              runProgrammaticScroll(() => {
                if (chatScrollRef.value) {
                  chatScrollRef.value.scrollTop = chatScrollRef.value.scrollHeight
                }
              })
            }
          })
        }
      }
    })
  }

  function resetScrollState() {
    cancelPendingAutoScroll()
    isInitialScrolled.value = false
    isUserScrolledUp.value = false
    isUserTouching.value = false
    showScrollBottom.value = false
    lastScrollTop = 0
  }

  function cleanupScroll() {
    if (messagesResizeObserver) {
      messagesResizeObserver.disconnect()
      messagesResizeObserver = null
    }
    if (earlierIntersectionObserver) {
      earlierIntersectionObserver.disconnect()
      earlierIntersectionObserver = null
    }
    if (scrollRafId !== null) {
      cancelAnimationFrame(scrollRafId)
      scrollRafId = null
    }
    cancelPendingAutoScroll()
  }

  return {
    showScrollBottom,
    chatScrollRef,
    messagesWrapperRef,
    earlierSentinelRef,
    isInitialScrolled,
    isUserScrolledUp,
    isUserTouching,
    runProgrammaticScroll,
    pinInitialScrollToBottom,
    scheduleScrollToBottom,
    scrollToBottom,
    onChatScroll,
    handleWheel,
    handleTouchStart,
    handleTouchEnd,
    handleScrollToBottomClick,
    resetScrollState,
    cleanupScroll,
  }
}
