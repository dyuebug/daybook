import { knowledgeScope } from '../../shared/api.js'
import { esc, icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { button, query } from './tree.js'
import { fileSize, useOfflineImages } from './viewer.js'
import { listCache, removeCache, saveCache, cacheImages, readCache, checkOwner } from './offline-store.js'
import { documentDrafts, syncDraft, copyDraft, discard, resumeDrafts } from './offline-sync.js'
import { readLatest } from './recovery.js'

const stamp = (ms) => new Date(ms).toLocaleString('zh-CN', { hour12: false })
const heading = (title) => '<div class="kb-heading"><h2>' + title + '</h2>' + button('cancel', 'x', '关闭') + '</div>'
const action = (key, label, cls = '') =>
  '<button type="button" data-local="' + key + '" class="' + cls + '">' + label + '</button>'
const explain = (e) =>
  e.message === 'PAIR' ? '配对已失效，请重新连接' : e instanceof TypeError ? '网络不可用，联网后重试。' : e.message
const count = (rows) => new Set(rows.map((d) => d.docId)).size
export const disconnected = (e) => e instanceof TypeError || e?.network

export async function rememberPage(root, doc, book, signal) {
  try {
    const info = await saveCache(doc, book)
    if (signal.aborted || !info) return
    if (info.images) {
      const page = await readCache(doc, doc.id)
      if (!signal.aborted && page?.doc.revision === doc.revision) useOfflineImages(root, page)
    }
    const btn = root.querySelector('.kb-meta [data-kb=cache]')
    if (btn) btn.textContent = info.pinned ? '离线设置' : '加入离线阅读'
  } catch {
    if (!signal.aborted) toast('无法保存离线阅读缓存，请检查浏览器存储空间和权限。')
  }
}

export function cacheDialog({ root, doc, book, overlay, signal }) {
  checkOwner(doc)
  overlay.show(
    heading('加入离线阅读') +
      `<div class="kb-local-dialog"><strong>${esc(doc.title)}</strong>
    <p>保留此文档的已保存版本。只在当前浏览器有效，清除站点数据会丢失缓存和草稿。</p>
    <label><input type="checkbox" name="images"> 同时下载文内知识库图片</label>
    <output role="status"></output><div class="actions">${button('cancel', 'x', '取消', '', true)}${action('pin', '保存到本机', 'primary')}</div></div>`,
  )
  const box = overlay.dialog.querySelector('.kb-local-dialog')
  const status = box.querySelector('output')
  const control = box.querySelector('[data-local=pin]')
  control.onclick = async () => {
    if (control.disabled) return
    control.disabled = true
    status.textContent = '正在保存…'
    try {
      const images = box.querySelector('input').checked ? await cacheImages(doc, signal) : undefined
      if (!box.isConnected || signal.aborted) return
      const info = await saveCache(doc, book, { pinned: true, images })
      if (!info) throw new Error('已有更新的缓存，请刷新文档。')
      const page = await readCache(doc, doc.id)
      if (!box.isConnected || signal.aborted) return
      useOfflineImages(root, page)
      const btn = root.querySelector('.kb-meta [data-kb=cache]')
      if (btn) btn.textContent = '离线设置'
      overlay.close(true, () => toast('已加入离线阅读 · ' + fileSize(info.bytes)))
    } catch (e) {
      status.textContent = explain(e)
    } finally {
      control.disabled = false
    }
  }
}

export function bindNetwork({ root, signal, request, docId, refresh }) {
  const update = async () => {
    const scope = knowledgeScope()
    const offline = navigator.onLine === false
    root.classList.toggle('kb-disconnected', offline)
    let rows
    try {
      if (scope) rows = await documentDrafts(scope)
    } catch {}
    if (signal.aborted) return
    const text = [offline ? '已离线' : '', rows?.length ? count(rows) + ' 篇未同步' : ''].filter(Boolean).join(' · ')
    for (const btn of root.querySelectorAll('[data-kb=offline] .kb-local-state'))
      btn.textContent = text ? ' · ' + text : ''
    const entry = root.querySelector('.kb-data-nav [data-kb=offline]')
    if (entry) entry.textContent = '离线阅读' + (text ? ' · ' + text : '')
  }
  async function online() {
    const scope = knowledgeScope()
    if (scope) {
      try {
        const n = await resumeDrafts(scope, request, signal, docId)
        if (signal.aborted) return
        if (n) toast('已同步 ' + n + ' 篇离线文档')
      } catch {}
    }
    update()
    refresh()
  }
  window.addEventListener('online', online, { signal })
  window.addEventListener('offline', update, { signal })
  window.addEventListener('focus', update, { signal })
  update()
  return update
}

export async function offlinePage({ root, request, signal, overlay, visit }) {
  const scope = knowledgeScope() || (await request('scope'))
  checkOwner(scope)
  const panel = document.createElement('section')
  panel.className = 'kb-local'
  if (signal.aborted) return
  root.querySelector('.kb-content').replaceChildren(panel)
  const active = () => panel.isConnected && !signal.aborted
  let cache = [],
    drafts = [],
    busy = false
  const item = (title, info, actions, idx) =>
    `<li data-index="${idx}"><div><bdi>${esc(title || '无标题')}</bdi><small>${esc(info)}</small></div><div>${actions}</div></li>`
  async function draw(message = '') {
    const [pages, rows] = await Promise.all([listCache(scope), documentDrafts(scope)])
    if (!active()) return
    cache = pages
    drafts = rows
    const size = pages.reduce((n, row) => n + row.bytes, 0)
    panel.innerHTML = `<div class="kb-local-head"><h2>${icon('book-open', 21)} 离线阅读</h2>
      ${action('sync', '重新同步', 'line')}</div>
      <p>${navigator.onLine === false ? '已离线 · ' : ''}${pages.length} 篇缓存 · 约 ${fileSize(size)} · ${count(rows)} 篇文档未同步</p>
      <small>仅本浏览器可用。离线时请保持页面打开，重新启动需联网。附件需联网上传。</small>
      <output role="status">${esc(message)}</output>
      ${rows.length ? '<h3>待同步草稿</h3><ul>' + rows.map((r, i) => item(r.title, stamp(r.updatedAt) + ' · 基于版本 ' + r.revision, action('inspect', '查看与处理'), i)).join('') + '</ul>' : ''}
      <div class="kb-local-head"><h3>本机阅读缓存</h3>${pages.length ? action('clear', '清空缓存', 'danger') : ''}</div>
      <small>自动保留最近 15 篇。主动加入的文档长期保留，删除缓存不会删除草稿。占用量按标题、正文和图片估算。</small>
      <ul>${
        pages
          .map((r, i) =>
            item(
              r.title,
              (r.pinned ? '已加入' : '最近阅读') +
                ' · ' +
                r.book +
                ' · ' +
                stamp(r.cachedAt) +
                ' · ' +
                fileSize(r.bytes) +
                ' · 图片 ' +
                r.images +
                '/' +
                r.available,
              action('open', '阅读') +
                action('refresh', '刷新') +
                (r.available ? action('pictures', '缓存图片') : '') +
                action('remove', '删除', 'danger'),
              i,
            ),
          )
          .join('') || '<li>暂无缓存。联网打开一篇文档后会自动保存正文。</li>'
      }</ul>`
  }
  async function inspect(row) {
    checkOwner(scope)
    overlay.show(
      heading('核对未同步草稿') +
        `<div class="kb-local-dialog"><strong>本地 · ${esc(row.title)}</strong>
    <pre>${esc(row.body)}</pre><section></section><output role="status">正在检查服务器…</output>
    <div class="actions">${action('discard', '放弃草稿', 'danger')}${action('copy', '另存副本', 'line')}</div></div>`,
    )
    const box = overlay.dialog.querySelector('.kb-local-dialog')
    const status = box.querySelector('output')
    const area = box.querySelector('section')
    let remote
    try {
      remote = await readLatest(request, { ...row, id: row.docId })
      const conflict = remote.revision !== row.revision
      status.textContent = conflict ? '版本冲突。请选择保留副本或核对后替换。' : '版本一致，可以提交。'
      area.innerHTML = `<strong>服务端 · ${esc(remote.title)} · 版本 ${remote.revision}</strong><pre>${esc(remote.body)}</pre>`
      box
        .querySelector('.actions')
        .insertAdjacentHTML('beforeend', action('submit', conflict ? '用本地内容替换' : '提交修改', 'primary'))
    } catch (e) {
      status.textContent = e.status === 404 ? '服务端文档已删除，可另存为新文档。' : explain(e)
    }
    if (!box.isConnected) return
    box.onclick = async (event) => {
      const btn = event.target.closest('[data-local]')
      if (!btn || box.inert) return
      box.inert = true
      try {
        switch (btn.dataset.local) {
          case 'discard':
            if (!confirm('永久放弃此份本地草稿？')) return
            await discard(row)
            break
          case 'submit':
            if (remote.revision !== row.revision && !confirm('确认替换所查看的服务端版本？')) return
            await syncDraft(request, row, remote.revision)
            break
          case 'copy': {
            const books = await request('books')
            if (!books.length) throw new Error('请先新建或恢复一个知识库。')
            area.innerHTML = '<label>另存到知识库根目录<select></select></label>'
            const select = area.querySelector('select')
            for (const b of books) select.add(new Option(b.name, b.id, false, b.id === row.bookId))
            btn.dataset.local = 'create'
            btn.textContent = '确认另存'
            return
          }
          case 'create': {
            const saved = await copyDraft(request, row, area.querySelector('select').value)
            if (box.isConnected) visit(saved.bookId + '/' + saved.id)
            return
          }
          default:
            return
        }
        if (box.isConnected) overlay.close(false, () => draw('草稿已处理').catch((e) => toast(explain(e))))
      } catch (e) {
        status.textContent = explain(e)
      } finally {
        box.inert = false
      }
    }
  }
  async function act(key, i) {
    checkOwner(scope)
    const row = cache[i]
    if (key === 'open') return visit(row.bookId + '/' + row.id + '/local')
    if (key === 'inspect') return inspect(drafts[i])
    if (key === 'clear' || key === 'remove') {
      if (
        !confirm(
          (key === 'clear' ? '清空当前知识库实例的全部阅读缓存？' : '删除这篇阅读缓存？') + ' 未同步草稿不受影响。',
        )
      )
        return
      await removeCache(scope, key === 'clear' ? undefined : row.id)
      return draw('阅读缓存已删除，草稿已保留。')
    }
    if (key === 'sync') {
      let saved = 0
      const seen = new Set()
      for (const d of drafts) {
        if (!active()) return
        if (seen.has(d.docId)) continue
        seen.add(d.docId)
        if (drafts.some((r) => r !== d && r.docId === d.docId)) continue
        try {
          await syncDraft(request, d)
          saved++
        } catch (e) {
          if (!e.status && !(e instanceof TypeError) && !e.message.includes('版本冲突')) throw e
        }
      }
      return draw(
        saved === seen.size
          ? '同步完成 · ' + saved + ' 篇'
          : '已同步 ' + saved + ' 篇。剩余草稿请联网后逐条查看，处理版本冲突、多个草稿或已删除文档。',
      )
    }
    const doc = await readLatest(request, { ...scope, id: row.id })
    const book = await request(query('book', { id: doc.bookId }))
    const images = key === 'pictures' || row.images ? await cacheImages(doc, signal) : undefined
    if (!(await saveCache(doc, book, { images, pinned: key === 'pictures' || row.pinned })))
      throw new Error('文档已变化，请重新刷新。')
    return draw('已刷新缓存')
  }
  panel.onclick = async (e) => {
    const btn = e.target.closest('[data-local]')
    if (!btn || busy) return
    busy = true
    const output = panel.querySelector('output')
    output.textContent = '正在处理…'
    try {
      await act(btn.dataset.local, Number(btn.closest('li')?.dataset.index))
      output.textContent = ''
    } catch (e) {
      output.textContent = e.status === 404 ? '服务端文档已删除，已保留本机内容。' : explain(e)
    } finally {
      busy = false
    }
  }
  await draw()
}
