/**
 * 统一资源与图片 URL 解析器：
 * 1. 优先使用 key 走平台代理端点 /api/agent/assets/view，避免带签名直连 URL 过期后破图；
 * 2. 自动带上当前已登录的 token，杜绝 <img> 标签请求触发 401 拦截；
 * 3. 过滤本地绝对路径 (/Users/... 或 C:\...)，避免无效加载。
 */
export function resolveAssetUrl(att: any): string {
  if (!att) return ''
  const key = att.key || ''
  const rawUrl = att.previewUrl || att.url || att.downloadUrl || ''

  let finalUrl = ''
  if (key) {
    finalUrl = `/api/agent/assets/view?key=${encodeURIComponent(key)}`
  } else if (rawUrl && typeof rawUrl === 'string') {
    if (!rawUrl.startsWith('/Users/') && !rawUrl.startsWith('/home/') && !/^[a-zA-Z]:[/\\]/.test(rawUrl)) {
      finalUrl = rawUrl
    }
  }

  if (finalUrl && finalUrl.includes('/api/agent/assets/view')) {
    const token = typeof window !== 'undefined'
      ? (localStorage.getItem('airhelm_session_token') || sessionStorage.getItem('airhelm_session_token') || '')
      : ''
    if (token && !finalUrl.includes('token=')) {
      const sep = finalUrl.includes('?') ? '&' : '?'
      finalUrl += `${sep}token=${encodeURIComponent(token)}`
    }
  }

  return finalUrl
}
