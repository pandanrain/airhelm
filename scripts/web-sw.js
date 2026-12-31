const APP_ROOT = '__APP_ROOT__'
const CACHE_PREFIX = '__CACHE_PREFIX__'
const CACHE_NAME = `${CACHE_PREFIX}__CACHE_VERSION__`
const APP_SHELL = [
  APP_ROOT,
  /* __PRECACHE_ASSETS__ */
]

function ownsPath(path) {
  if (APP_ROOT !== '/') return path.startsWith(APP_ROOT) || path.startsWith(new URL(self.registration.scope).pathname)
  return !path.startsWith('/api/')
    && path !== '/admin'
    && !path.startsWith('/admin/')
    && !path.startsWith('/downloads/')
    && path !== '/install.sh'
    && path !== '/healthz'
    && path !== '/readyz'
}

async function matchCached(request) {
  // Same-origin app assets and HTML do not vary with the request's Origin.
  const options = { ignoreVary: true }
  const current = await caches.open(CACHE_NAME)
  const hit = await current.match(request, options)
  if (hit) return hit

  const older = (await caches.keys())
    .filter((key) => key.startsWith(CACHE_PREFIX) && key !== CACHE_NAME)
    .reverse()
  for (const cacheName of older) {
    const cache = await caches.open(cacheName)
    const previous = await cache.match(request, options)
    if (previous) return previous
  }
}

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(CACHE_NAME)
      .then((cache) => cache.addAll(APP_SHELL))
      .then(() => self.skipWaiting()),
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then(async (keys) => {
        const staleCaches = keys.filter(
          (key) => key.startsWith(CACHE_PREFIX) && key !== CACHE_NAME,
        )
        await self.clients.claim()

        // Never force-navigate a running client from activate. iOS Home Screen
        // can activate a worker while the standalone window is still mounting;
        // client.navigate() at that point may leave a painted but non-interactive
        // document. Hashed assets make it safe for the current document to keep
        // running, and the next normal navigation will use the new shell.
        // Retain the immediately previous cache for lazy chunks still referenced
        // by that document and remove only older generations.
        const obsoleteCaches = staleCaches.slice(0, -1)
        await Promise.all(obsoleteCaches.map((key) => caches.delete(key)))
      }),
  )
})

self.addEventListener('fetch', (event) => {
  const request = event.request
  if (request.method !== 'GET') return

  const url = new URL(request.url)
  if (url.origin !== self.location.origin || !ownsPath(url.pathname)) return

  if (request.mode === 'navigate') {
    event.respondWith((async () => {
      const current = await caches.open(CACHE_NAME)
      const cached = await current.match(APP_ROOT, { ignoreVary: true })

      const revalidate = fetch(request, { cache: 'no-store' })
        .then(async (response) => {
          if (!response.ok || !ownsPath(new URL(response.url).pathname)) return response
          const contentType = (response.headers.get('content-type') || '').toLowerCase()
          if (!contentType.includes('text/html')) return response
          const copy = response.clone()
          let changed = false
          if (cached) {
            try {
              const [oldHtml, newHtml] = await Promise.all([
                cached.clone().text(),
                response.clone().text(),
              ])
              changed = oldHtml !== newHtml
            } catch {}
          }
          await current.put(APP_ROOT, copy)
          if (changed && self.registration && typeof self.registration.update === 'function') {
            void self.registration.update().catch(() => {})
          }
          return response
        })

      if (cached) {
        event.waitUntil(revalidate.catch(() => {}))
        return cached
      }

      return revalidate.catch(async () => (await matchCached(APP_ROOT)) || Response.error())
    })())
    return
  }

  if (url.pathname.startsWith(`${APP_ROOT}assets/`) || /\.(?:png|jpg|jpeg|svg|webp|woff2?|webmanifest)$/.test(url.pathname)) {
    event.respondWith(
      matchCached(request).then((cached) => {
        if (cached) return cached

        return fetch(request).then((response) => {
          if (response.ok) {
            const copy = response.clone()
            caches.open(CACHE_NAME)
              .then((cache) => cache.put(request, copy))
              .catch(() => {})
          }
          return response
        })
      }),
    )
  }
})

self.addEventListener('push', (event) => {
  let payload = {
    title: 'Airhelm',
    body: 'Task update received.',
    tag: 'airhelm-push',
    url: APP_ROOT,
    requireInteraction: false,
  }
  if (event.data) {
    try {
      const parsed = event.data.json()
      if (parsed && typeof parsed === 'object') {
        payload = {
          title: typeof parsed.title === 'string' && parsed.title.trim() ? parsed.title.trim() : payload.title,
          body: typeof parsed.body === 'string' ? parsed.body : payload.body,
          tag: typeof parsed.tag === 'string' && parsed.tag.trim() ? parsed.tag.trim() : payload.tag,
          url: typeof parsed.url === 'string' && parsed.url.trim() ? parsed.url.trim() : payload.url,
          requireInteraction: Boolean(parsed.requireInteraction),
        }
      }
    } catch {
      try {
        const text = event.data.text()
        if (text) payload.body = text
      } catch {}
    }
  }

  event.waitUntil(
    self.registration.showNotification(payload.title, {
      body: payload.body,
      icon: `${APP_ROOT}icon-192.png`,
      badge: `${APP_ROOT}icon-192.png`,
      tag: payload.tag,
      renotify: true,
      requireInteraction: payload.requireInteraction,
      data: { url: payload.url },
    }),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  const rawUrl = (event.notification && event.notification.data && event.notification.data.url) || APP_ROOT
  let resolvedUrl
  try {
    resolvedUrl = new URL(rawUrl, self.location.origin)
  } catch {
    resolvedUrl = new URL(APP_ROOT, self.location.origin)
  }
  const targetUrl = resolvedUrl.origin === self.location.origin
    ? resolvedUrl.href
    : new URL(APP_ROOT, self.location.origin).href

  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then(async (clientList) => {
      for (const client of clientList) {
        if (client.url && new URL(client.url).origin === self.location.origin) {
          try {
            if (client.url !== targetUrl && 'navigate' in client && typeof client.navigate === 'function') {
              await client.navigate(targetUrl)
            }
            if ('focus' in client && typeof client.focus === 'function') {
              return client.focus()
            }
          } catch {}
        }
      }
      if (self.clients.openWindow) {
        return self.clients.openWindow(targetUrl)
      }
      return undefined
    }),
  )
})
