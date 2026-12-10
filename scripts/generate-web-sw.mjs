import { createHash } from 'node:crypto'
import { readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const projectRoot = fileURLToPath(new URL('../', import.meta.url))
const apps = {
  agent: {
    dist: 'web/dist',
    base: '/',
    cachePrefix: 'airhelm-shell-',
    publicFiles: ['app.webmanifest', 'icon-192.png', 'icon-512.png', 'touch-icon.png'],
  },
}
const app = apps[process.argv[2]]
if (!app) throw new Error('Specify a web application: governance or agent')

const distDir = path.resolve(projectRoot, app.dist)
const templatePath = path.resolve(projectRoot, 'scripts/web-sw.js')
const swPath = path.join(distDir, 'sw.js')

// Vite puts the entry script, static module preloads, and entry stylesheet in
// index.html. Route chunks are cached by the worker when a page uses them.
const indexHTML = await readFile(path.join(distDir, 'index.html'), 'utf8')
const shellAssets = new Set()
for (const [, url] of indexHTML.matchAll(/\b(?:src|href)="([^"]+)"/g)) {
  if (!url.startsWith(`${app.base}assets/`)) continue
  shellAssets.add(url.slice(app.base.length))
}
if (shellAssets.size === 0) throw new Error('No entry assets found in index.html')
const assets = [...app.publicFiles, ...[...shellAssets].sort()]
const versionHash = createHash('sha256')
const workerTemplate = await readFile(templatePath, 'utf8')
for (const marker of ['__APP_ROOT__', '__CACHE_PREFIX__', '__CACHE_VERSION__', '/* __PRECACHE_ASSETS__ */']) {
  if (!workerTemplate.includes(marker)) throw new Error(`Service worker template is missing ${marker}`)
}
versionHash.update(workerTemplate)
versionHash.update(indexHTML)
for (const file of assets) {
  versionHash.update(file)
  versionHash.update(await readFile(path.join(distDir, file)))
}
const version = versionHash.digest('hex').slice(0, 12)
const generatedAssets = assets.map((file) => `  ${JSON.stringify(app.base + file)},`).join('\n')
const source = workerTemplate
  .replace('__APP_ROOT__', app.base)
  .replace('__CACHE_PREFIX__', app.cachePrefix)
  .replace('__CACHE_VERSION__', version)
  .replace('  /* __PRECACHE_ASSETS__ */', generatedAssets)

await writeFile(swPath, source)
console.log(`service worker: ${assets.length} assets precached (${version})`)
