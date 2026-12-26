import { api, attachmentBlob, knowledgeScope } from '../../shared/api.js'

// 独立数据库，清理阅读副本永远不碰草稿。浏览器按来源隔离，同源内再区分数据实例和用户。
const recentLimit = 15
const imageLimit = 48 * 1024 * 1024
const prefix = ({ instanceId, userId }) => [instanceId, userId]
const key = (scope, id) => [...prefix(scope), id]
const range = (scope) => IDBKeyRange.bound(prefix(scope), key(scope, []), false, true)
let opening
function openCache() {
  if (!opening)
    opening = new Promise((resolve, reject) => {
      const req = indexedDB.open('daybook-knowledge-reading', 1)
      req.onupgradeneeded = () => {
        req.result.createObjectStore('index')
        req.result.createObjectStore('pages')
      }
      req.onerror = () => reject(req.error)
      req.onblocked = () => reject(new Error('离线数据库被占用'))
      req.onsuccess = () => {
        const db = req.result
        db.onversionchange = () => {
          db.close()
          opening = null
        }
        db.onclose = () => {
          opening = null
        }
        resolve(db)
      }
    }).catch((e) => {
      opening = null
      throw e
    })
  return opening
}

export function checkOwner(scope) {
  const current = knowledgeScope()
  if (!current || current.instanceId !== scope?.instanceId || current.userId !== scope?.userId)
    throw new Error('请先联网验证当前知识库身份。')
}

async function access(scope, mode, run) {
  checkOwner(scope)
  const db = await openCache()
  checkOwner(scope)
  return new Promise((resolve, reject) => {
    const tx = db.transaction(['index', 'pages'], mode)
    let value
    tx.oncomplete = () => {
      try {
        checkOwner(scope)
        resolve(value)
      } catch (e) {
        reject(e)
      }
    }
    tx.onabort = () => reject(new Error('离线存储失败，请检查浏览器权限和剩余空间。'))
    run(tx.objectStore('index'), tx.objectStore('pages'), (result) => {
      value = result
    })
  })
}

export function hasCache(scope) {
  return access(scope, 'readonly', (index, _, done) => {
    const r = index.openKeyCursor(range(scope))
    r.onsuccess = () => done(!!r.result)
  })
}

export function listCache(scope) {
  return access(scope, 'readonly', (index, _, done) => {
    const r = index.getAll(range(scope))
    r.onsuccess = () => done(r.result.sort((a, b) => b.cachedAt - a.cachedAt))
  })
}

export function readCache(scope, id) {
  return access(scope, 'readonly', (_, pages, done) => {
    const r = pages.get(key(scope, id))
    r.onsuccess = () => done(r.result)
  })
}

export function removeCache(scope, id) {
  return access(scope, 'readwrite', (index, pages) => {
    const target = id ? key(scope, id) : range(scope)
    index.delete(target)
    pages.delete(target)
  })
}

function imagePaths(body) {
  return new Set(body.match(/assets\/[a-f0-9]{32}\.(?:png|jpe?g|gif|webp)\b/g) || [])
}

// 图片通过现有认证接口逐张下载，不访问外部资源。所有下载完成后才一起替换旧缓存。
export async function cacheImages(doc, signal) {
  const images = {}
  let bytes = 0
  const paths = imagePaths(doc.body)
  if (paths.size > 80) throw new Error('图片超过 80 张，请只保存正文。')
  for (const path of paths) {
    checkOwner(doc)
    const id = path.slice(7, 39)
    const meta = await api('knowledge/attachment?id=' + id, null, undefined, signal)
    if (meta.path !== path || !/^image\/(png|jpeg|gif|webp)$/.test(meta.mime)) throw new Error('图片信息不匹配')
    bytes += meta.size
    if (bytes > imageLimit) throw new Error('图片超过 48 MiB，请只保存正文。')
    const blob = await attachmentBlob('knowledge/attachments/file?id=' + id, signal)
    if (blob.size !== meta.size || blob.type !== meta.mime) throw new Error('图片下载不完整')
    images[path] = { meta, blob }
  }
  return images
}

export async function saveCache(doc, book, options = {}) {
  const target = key(doc, doc.id)
  const bytes = new Blob([doc.title, doc.body]).size
  const paths = imagePaths(doc.body)
  const cachedAt = Date.now()
  return access(doc, 'readwrite', (index, pages, done) => {
    const read = pages.get(target)
    read.onsuccess = () => {
      const old = read.result
      if (old?.doc.revision > doc.revision) return done(false)
      const images = options.images ?? old?.images ?? {}
      for (const path in images) if (!paths.has(path)) delete images[path]
      const pinned = options.pinned ?? old?.pinned ?? false
      const info = {
        id: doc.id,
        bookId: doc.bookId,
        title: doc.title,
        book: book.name,
        cachedAt,
        pinned,
        revision: doc.revision,
        images: Object.keys(images).length,
        available: paths.size,
        bytes: bytes + Object.values(images).reduce((n, v) => n + v.blob.size, 0),
      }
      pages.put({ doc, book: { id: doc.bookId, name: book.name }, images, pinned, cachedAt }, target)
      index.put(info, target)
      const list = index.getAll(range(doc))
      list.onsuccess = () => {
        const recent = list.result.filter((v) => !v.pinned).sort((a, b) => b.cachedAt - a.cachedAt)
        for (const row of recent.slice(recentLimit)) {
          const k = key(doc, row.id)
          index.delete(k)
          pages.delete(k)
        }
        done(info)
      }
    }
  })
}
