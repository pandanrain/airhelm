import { ref } from 'vue'

export interface AgentToastItem {
  id: number
  type: 'success' | 'error' | 'warning' | 'info'
  message: string
  duration: number
}

let nextId = 1
export const agentToastList = ref<AgentToastItem[]>([])
const toastTimers = new Map<number, ReturnType<typeof setTimeout>>()

function scheduleRemoval(id: number, duration: number) {
  const prev = toastTimers.get(id)
  if (prev) clearTimeout(prev)
  if (duration <= 0) return
  toastTimers.set(id, setTimeout(() => removeAgentToast(id), duration))
}

export function showAgentToast(
  message: string,
  type: 'success' | 'error' | 'warning' | 'info' = 'info',
  duration = 3000
): number {
  if (typeof window !== 'undefined' && typeof (window as any).__govShowToast === 'function') {
    return (window as any).__govShowToast(message, type, duration)
  }

  const dup = agentToastList.value.find((item) => item.type === type && item.message === message)
  if (dup) {
    dup.duration = duration
    scheduleRemoval(dup.id, duration)
    return dup.id
  }

  const id = nextId++
  agentToastList.value = [{ id, type, message, duration }]
  scheduleRemoval(id, duration)
  return id
}

export function removeAgentToast(id: number) {
  const timer = toastTimers.get(id)
  if (timer) clearTimeout(timer)
  toastTimers.delete(id)
  const idx = agentToastList.value.findIndex((t) => t.id === id)
  if (idx !== -1) {
    agentToastList.value.splice(idx, 1)
  }
}

export const toast = {
  success(msg: string, duration = 2500) {
    return showAgentToast(msg, 'success', duration)
  },
  error(msg: string, duration = 3500) {
    return showAgentToast(msg, 'error', duration)
  },
  warning(msg: string, duration = 3000) {
    return showAgentToast(msg, 'warning', duration)
  },
  info(msg: string, duration = 2500) {
    return showAgentToast(msg, 'info', duration)
  },
}
