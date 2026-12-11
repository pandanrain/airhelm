/**
 * 统一资源与图片 URL 解析器：
 * 1. 优先使用 key 走平台代理端点 /api/agent/assets/view，避免带签名直连 URL 过期后破图；
 * 2. 若无 key 但为腾讯云 COS 域名 URL，逆向提取 key 走代理端点；
 * 3. 自动带上当前已登录的 token，杜绝 <img> 标签请求触发 401 拦截；
 * 4. 过滤本地绝对路径 (/Users/... 或 C:\...)，避免无效加载。
 */
export function resolveAssetUrl(att: any): string {
  if (!att) return ''
  let key = att.key || ''
  let rawUrl = att.previewUrl || att.url || att.downloadUrl || ''

  // 若未显式传入 key，尝试从已有的直连 URL 中逆向提取 COS 对象 Key
  if (!key && rawUrl && typeof rawUrl === 'string') {
    if (rawUrl.includes('myqcloud.com/')) {
      try {
        const u = new URL(rawUrl, typeof window !== 'undefined' ? window.location.origin : 'http://localhost')
        key = decodeURIComponent(u.pathname.replace(/^\/+/, ''))
      } catch {
        const idx = rawUrl.indexOf('.myqcloud.com/')
        if (idx >= 0) {
          const pathPart = rawUrl.slice(idx + '.myqcloud.com/'.length).split('?')[0]
          if (pathPart) key = decodeURIComponent(pathPart)
        }
      }
    }
  }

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
