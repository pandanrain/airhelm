const PENDING_ROOM_JOIN_KEY = 'airhelm_pending_room_join'

export function normalizeRoomJoinCode(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  return raw.trim().toUpperCase().replace(/[^A-Z0-9-]/g, '').slice(0, 32)
}

export function savePendingRoomJoin(code: unknown): string {
  const clean = normalizeRoomJoinCode(code)
  if (!clean) return ''
  try {
    sessionStorage.setItem(PENDING_ROOM_JOIN_KEY, clean)
  } catch {
    // ignore storage errors in restricted contexts
  }
  return clean
}

export function getPendingRoomJoin(): string {
  try {
    return normalizeRoomJoinCode(sessionStorage.getItem(PENDING_ROOM_JOIN_KEY))
  } catch {
    return ''
  }
}

export function clearPendingRoomJoin(): void {
  try {
    sessionStorage.removeItem(PENDING_ROOM_JOIN_KEY)
  } catch {
    // ignore storage errors
  }
}
