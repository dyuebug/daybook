// 仅安装公开页面资源。发布新页面依赖时递增版本，完整安装后才替换旧缓存。
const prefix = 'daybook-habit-shell-'
const version = prefix + '33'
const images = new Set([
  '/journal.svg', '/brand.svg', '/icons.svg', '/landscape.svg', '/pages/tasks/habit-hills.svg',
  '/habit.webmanifest', '/habit-192.png', '/habit-512.png',
])
const entries = ['/app/appearance.js', '/app/main.js', '/pages/tasks/efficiency.js', '/pages/health/page.js',
  '/pages/notifications/center.js', '/pages/links/page.js', '/pages/links/convert.js', '/pages/links/relations.js']

function isStatic(url) {
  return url.origin === self.location.origin && !url.search && (
    images.has(url.pathname) || /^\/(?:app|shared|pages)\/[\w/-]+\.(?:js|css)$/.test(url.pathname)
  )
}

async function installShell() {
  const fresh = !await caches.has(version)
  const cache = await caches.open(version)
  const seen = new Set()
  // 跟随入口样式、原生模块的静态 import 和样式的 @import。动态入口在 entries 显式列出。
  async function save(path, base = self.location.origin) {
    const url = new URL(path, base)
    if (url.href !== self.location.origin + '/' && !isStatic(url)) throw new Error('离线资源路径无效')
    if (seen.has(url.href)) return
    seen.add(url.href)
    const request = new Request(url, { credentials: 'omit', redirect: 'error', cache: 'no-store' })
    const response = await fetch(request)
    if (response.status !== 200 || response.type !== 'basic') throw new Error('离线资源不可用')
    // 部分静态服务会用状态码 200 返回 HTML 错误页。此时保持旧版本可用。
    const mime = response.headers.get('Content-Type')?.split(';')[0].trim().toLowerCase()
    if ((url.pathname === '/' && mime !== 'text/html') ||
        (url.pathname.endsWith('.js') && !['application/javascript', 'text/javascript'].includes(mime)) ||
        (url.pathname.endsWith('.css') && mime !== 'text/css') ||
        (url.pathname.endsWith('.png') && mime !== 'image/png') ||
        (url.pathname.endsWith('.svg') && mime !== 'image/svg+xml')) {
      throw new Error('离线资源类型不匹配')
    }
    if (/\bprivate\b/i.test(response.headers.get('Cache-Control')) ||
        /\b(?:Authorization|Cookie|X-Daybook)\b/i.test(response.headers.get('Vary'))) {
      throw new Error('不能离线保存私有资源')
    }
    // 静态服务按扩展名设置类型时，HTML 错误页也可能带有清单的 MIME。
    if (url.pathname === '/habit.webmanifest') {
      const manifest = await response.clone().json()
      if (!manifest?.start_url || !Array.isArray(manifest.icons) || !manifest.icons.length) {
        throw new Error('离线应用清单不完整')
      }
    }
    const dependencies = []
    if (!images.has(url.pathname)) {
      const text = await response.clone().text()
      let imports = /<link rel="stylesheet" href="([^"]+\.css)"/g
      if (url.pathname.endsWith('.js')) imports = /^(?:import|export)\s+(?:(?:\{[^}]*\}|[^\n'"]+)\s+from\s+)?['"]([^'"]+\.js)['"]/gm
      if (url.pathname.endsWith('.css')) imports = /^@import\s+['"]([^'"]+\.css)['"]/gm
      for (const match of text.matchAll(imports)) dependencies.push(save(match[1], url))
    }
    await Promise.all([cache.put(request, response), ...dependencies])
  }
  try {
    await Promise.all(['/', ...entries, ...images].map(path => save(path)))
  } catch (error) {
    if (fresh) await caches.delete(version)
    throw error
  }
  await self.skipWaiting()
}

self.addEventListener('install', event => event.waitUntil(installShell()))
self.addEventListener('activate', event => event.waitUntil((async () => {
  await self.clients.claim()
  const keys = await caches.keys()
  // 只淘汰本应用以前的静态外壳。待同步记录和草稿独立保存，不随版本清理。
  await Promise.all(keys.filter(k => k.startsWith(prefix) && /^\d+$/.test(k.slice(prefix.length)) &&
    k !== version).map(k => caches.delete(k)))
})()))

self.addEventListener('fetch', event => {
  const { request } = event
  if (request.method !== 'GET' || request.headers.has('Authorization') || request.headers.has('X-Daybook')) return
  const url = new URL(request.url)
  // 导航请求不携带 hash。仅回退站点根文档，由页面入口决定哪些路由可离线打开。
  const root = request.mode === 'navigate' && url.origin === self.location.origin && url.pathname === '/' && !url.search
  if (!root && !isStatic(url)) return
  event.respondWith(fetch(request).catch(async error => {
    const cached = await caches.match(request, { cacheName: version })
    if (!cached) throw error
    return cached
  }))
})
