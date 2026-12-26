import { esc, icon } from '../../shared/ui.js'
import { api, download, attachmentBlob } from '../../shared/api.js'
import { toast } from '../../app/dialog.js'
import { gallery } from './gallery.js'

export const attachmentID = (path) => /^assets\/([a-f0-9]{32})\.[a-z0-9]+$/.exec(path)?.[1]
export const contentPath = (id) => 'knowledge/attachments/file?id=' + id
export const fileSize = (size) =>
  size < 1024 ? size + ' B' : size < 1048576 ? (size / 1024).toFixed(1) + ' KB' : (size / 1048576).toFixed(1) + ' MB'
const message = (error) => (error.message === 'PAIR' ? '配对已失效，请重新配对' : '加载失败，请重试')

function action(key, glyph, label) {
  return `<button type="button" data-file="${key}" title="${label}" aria-label="${label}">${icon(glyph, 17)}</button>`
}

export async function copy(text, feedback = true) {
  try {
    await navigator.clipboard.writeText(text)
    if (feedback) toast('已复制附件引用')
    return true
  } catch {
    window.prompt('请手动复制', text)
  }
}

// 同一段引用也可能出现在代码块里。无法唯一定位时保留正文，避免误删示例或后续编辑。
function removeReference(source, markdown, references, node) {
  if (source.value !== markdown || source.closest('[inert]')) return toast('内容已变化，请刷新预览后再试')
  const raw = node.dataset.ref
  const same = references.filter((other) => other.dataset.ref === raw)
  const offsets = []
  for (let i = 0; raw && (i = markdown.indexOf(raw, i)) !== -1; i += raw.length) {
    if (raw.startsWith('!') || markdown[i - 1] !== '!') offsets.push(i)
  }
  const offset = offsets[same.indexOf(node)]
  if (offset === undefined || offsets.length !== same.length) return toast('请在 Markdown 源码中核对并删除该引用')
  if (!confirm('只移除这处引用？附件文件仍会保留。')) return
  source.setRangeText('', offset, offset + raw.length, 'preserve')
  source.dispatchEvent(new Event('input', { bubbles: true }))
  return true
}

// 仅给当前文档挂载已授权的离线图片，跟随阅读页面释放。
const offlinePages = new WeakMap()
export function useOfflineImages(root, page) {
  if (page) offlinePages.set(root, page)
  else offlinePages.delete(root)
}

function resource(path, root) {
  const id = attachmentID(path)
  const controller = new AbortController()
  const { signal } = controller
  let meta, pending, url
  const local = () => offlinePages.get(root)?.images[path]
  function info() {
    if (local()) return Promise.resolve(local().meta)
    return (meta ??= api('knowledge/attachment?id=' + id, null, undefined, signal)
      .then((file) => {
        if (file.path !== path) throw new Error('附件路径不匹配')
        return file
      })
      .catch((e) => {
        meta = null
        throw e
      }))
  }
  async function load(image) {
    const file = await info()
    if (image ? !/^image\/(png|gif|jpeg|webp)$/.test(file.mime) : file.mime !== 'application/pdf')
      throw new Error('该附件不支持预览')
    return (pending ??= (local() ? Promise.resolve(local().blob) : attachmentBlob(contentPath(id), signal))
      .then((blob) => {
        if (signal.aborted || blob.type !== file.mime) throw new Error('文件类型不匹配')
        url = URL.createObjectURL(blob)
        return url
      })
      .catch((e) => {
        pending = null
        throw e
      }))
  }
  async function save() {
    try {
      const file = await info()
      if (local()) {
        const link = document.createElement('a')
        link.download = file.name
        link.href = URL.createObjectURL(local().blob)
        link.click()
        setTimeout(() => URL.revokeObjectURL(link.href), 60000)
        return
      }
      await download(contentPath(id), file.name)
    } catch (e) {
      if (!signal.aborted) toast(message(e))
    }
  }
  function reset() {
    if (url) URL.revokeObjectURL(url)
    url = pending = null
  }
  function release() {
    controller.abort()
    reset()
  }
  return { info, load, save, release, reset }
}

function fileCard(node, file, remove) {
  const card = document.createElement('span')
  const name = node.textContent
  card.className = 'kb-asset'
  const ext = node.dataset.file.split('.').pop()
  const glyph = { zip: 'folder', xls: 'table', xlsx: 'table', pdf: 'book-open', md: 'code', markdown: 'code' }[ext]
  card.innerHTML = `${icon(glyph || 'file-text', 22)}<span><bdi>${esc(name)}</bdi><small>读取附件信息…</small></span>
    <button type="button" data-file="retry" hidden>重试</button>
    <button type="button" data-file="pdf" hidden>预览 PDF</button>
    ${action('download', 'download', '下载附件')}
    ${action('copy', 'copy', '复制附件引用')}
    ${remove ? action('remove', 'trash-2', '移除附件引用') : ''}`
  node.replaceWith(card)
  const find = (key) => card.querySelector('[data-file=' + key + ']')
  const detail = card.querySelector('small')
  async function read() {
    find('retry').hidden = true
    try {
      const meta = await file.info()
      card.querySelector('bdi').textContent = meta.name
      detail.textContent = meta.ext.toUpperCase() + ' · ' + fileSize(meta.size)
      find('pdf').hidden = meta.mime !== 'application/pdf' || navigator.pdfViewerEnabled === false
    } catch (e) {
      detail.textContent = message(e)
      find('retry').hidden = false
    }
  }
  find('retry').onclick = read
  find('pdf').onclick = async () => {
    const tab = window.open('about:blank', '_blank')
    if (!tab) return toast('无法打开预览，请下载 PDF')
    tab.opener = null
    try {
      tab.location.replace(await file.load(false))
    } catch (e) {
      tab.close()
      toast(message(e))
    }
  }
  find('download').onclick = file.save
  find('copy').onclick = () => copy(node.dataset.ref)
  if (remove) find('remove').onclick = remove
  return { target: card, read }
}

function photo(img, file, open) {
  const frame = document.createElement('span')
  frame.className = 'kb-photo'
  const status = document.createElement('button')
  status.type = 'button'
  const caption = document.createElement('small')
  caption.textContent = img.alt
  img.replaceWith(frame)
  frame.append(img, status, caption)
  img.hidden = true
  img.tabIndex = 0
  img.setAttribute('role', 'button')
  img.setAttribute('aria-label', img.alt ? '放大查看 ' + img.alt : '放大查看图片')
  img.onclick = open
  img.onkeydown = (e) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault()
      open(e)
    }
  }
  status.disabled = true
  status.textContent = '图片加载中…'
  img.onload = () => {
    img.hidden = false
    status.hidden = true
  }
  img.onerror = () => {
    file.reset()
    status.hidden = status.disabled = false
    status.textContent = '图片加载失败，点击重试'
  }
  async function read() {
    status.disabled = true
    status.textContent = '图片加载中…'
    try {
      img.src = await file.load(true)
    } catch (e) {
      img.onerror()
      if (e.message === 'PAIR') status.textContent = message(e)
    }
  }
  status.onclick = read
  return { target: frame, read }
}

// 只在同一篇打开的文档内共享认证结果。分屏更新时保留仍在使用的 URL。
export function attachmentView(root, overlay, signal) {
  const source = root.querySelector('.kb-source')
  const cache = new Map()
  const reads = new WeakMap()
  const observer =
    window.IntersectionObserver &&
    new IntersectionObserver(
      (entries) => {
        for (const { target, isIntersecting } of entries) {
          if (!isIntersecting || !target.isConnected) continue
          observer.unobserve(target)
          reads.get(target)()
        }
      },
      { root: root.querySelector('.kb-preview'), rootMargin: '300px' },
    )
  signal.addEventListener(
    'abort',
    () => {
      observer?.disconnect()
      for (const file of cache.values()) file.release()
      cache.clear()
    },
    { once: true },
  )
  return (body, markdown) => {
    observer?.disconnect()
    const images = []
    const active = new Set()
    const references = Array.from(body.querySelectorAll('[data-ref]'))
    for (const node of references) {
      const path = node.dataset.image || node.dataset.file
      if (!attachmentID(path)) continue
      active.add(path)
      if (!cache.has(path)) cache.set(path, resource(path, root))
      const file = cache.get(path)
      const remove = source && (() => removeReference(source, markdown, references, node))
      let view
      if (node.tagName === 'IMG') {
        const index = images.length
        images.push({
          label: node.alt,
          url: () => file.load(true),
          download: file.save,
          copy: () => copy(path, false),
          remove,
          reset: file.reset,
        })
        view = photo(node, file, (e) => {
          e.preventDefault()
          gallery(overlay, images, index)
        })
      } else {
        view = fileCard(node, file, remove)
      }
      if (observer) {
        reads.set(view.target, view.read)
        observer.observe(view.target)
      } else view.read()
    }
    for (const [path, file] of cache) {
      if (active.has(path)) continue
      file.release()
      cache.delete(path)
    }
  }
}
