import { esc, icon } from '../../shared/ui.js'
import { s } from '../../shared/state.js'
import { knowledgeScope } from '../../shared/api.js'
import { form } from './forms.js'
import { shelf, star } from './shelf.js'
import { fileSize } from './viewer.js'

const sections = {
  recent: ['继续阅读', '打开文档后，可在这里接着读。'],
  edited: ['最近编辑', '尚未编辑过文档。'],
  pinned: ['置顶文档', '在文档标题下方点击「置顶」，方便随时打开。'],
  favorites: ['我的收藏', '点击星标，收藏常看的知识库和文档。'],
}
const pin = `<svg width="16" height="16" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round">
  <path d="M8 3h8l-1 8 4 4v1H5v-1l4-4zM12 16v6"/></svg>`
const date = (at) => new Date(at).toLocaleString('zh-CN', { dateStyle: 'short', timeStyle: 'short', hour12: false })

function tagChip(tag, inDocument = false) {
  const color = /^#[a-f0-9]{6}$/i.test(tag.color) ? tag.color : 'currentColor'
  const action = inDocument ? 'data-personal="tag"' : 'data-home="tag"'
  return `<button type="button" ${action} data-id="${esc(tag.id)}" class="kb-home-tag" title="${esc(tag.name)}">
    <i style="background:${color}"></i><bdi>${esc(tag.name)}</bdi>${inDocument ? '' : `<small>${tag.count}</small>`}</button>`
}

function entry(row, index, list, length) {
  const isBook = row.kind === 'book'
  const id = esc(row.id)
  const name = esc(row.title)
  const action = (key, label, glyph, disabled = false) =>
    `<button type="button" data-home="${key}" data-id="${id}" title="${label}" aria-label="${label}「${name}」" ${disabled ? 'disabled' : ''}>${glyph}</button>`
  const detail =
    list === 'recent'
      ? `访问于 ${date(row.visitedAt)} · 已读 ${Math.round(row.position * 100)}%`
      : list === 'edited'
        ? `编辑于 ${date(row.updatedAt)}`
        : ''
  return `<li>
    <button type="button" data-home="open" data-id="${id}" title="${name}">
      ${icon(isBook ? 'book-open' : 'file-text', 17)}
      <div><bdi>${name}</bdi><small>${isBook ? '知识库' : esc(row.book)}</small></div>
      ${detail ? `<time>${detail}</time>` : ''}
    </button>
    ${list === 'favorites' ? action('unfavorite', '取消收藏', star) : ''}
    ${
      list === 'pinned'
        ? action('up', '上移', icon('chevron-up', 18), !index) +
          action('down', '下移', icon('chevron-down', 18), index === length - 1) +
          action('unpin', '取消置顶', pin)
        : ''
    }
  </li>`
}

export function quickCreate({ books, overlay, request, visit, problem }, record) {
  const options = books.map((b) => `<option value="${esc(b.id)}">${esc(b.name)}</option>`).join('')
  const fields = `<label>保存到知识库根目录<select name="bookId">${options}</select></label>
    <label>标题<input name="title" maxlength="200" ${record ? 'placeholder="留空时使用正文首行"' : 'required autofocus'}></label>
    ${record ? '<label>正文<textarea autofocus required rows="6" name="body" placeholder="写下想法，支持 Markdown"></textarea></label>' : ''}`
  overlay.show(form(record ? '快速记录' : '新建文档', fields, record ? '保存并打开' : '创建并打开'))
  const dialog = overlay.dialog
  const editor = dialog.querySelector('form')
  editor.onsubmit = async (event) => {
    event.preventDefault()
    event.stopPropagation()
    if (dialog.inert) return
    const { bookId, title, body = '' } = Object.fromEntries(new FormData(editor))
    const fallback = body.trim().split('\n', 1)[0].replace(/\s+/g, ' ')
    const heading = title.trim() || Array.from(fallback).slice(0, 48).join('')
    if (record && !body.trim()) return problem(new Error('请输入正文'))
    if (!heading) return problem(new Error('请输入标题'))
    dialog.inert = true
    editor.querySelector('output').textContent = '正在保存…'
    try {
      const doc = await request('documents/create', { bookId, title: heading, body })
      if (editor.isConnected) visit(doc.bookId + '/' + doc.id)
    } catch (e) {
      if (editor.isConnected) problem(e)
    } finally {
      dialog.inert = false
    }
  }
}

// 请求超时也可能已经写入成功。回读完成前不再根据旧按钮状态提交操作。
function writer(container, refresh, problem) {
  let busy = false
  return async (send) => {
    if (busy || !container.isConnected) return
    busy = true
    try {
      try {
        await send()
      } catch (e) {
        if (container.isConnected) problem(e)
        if (e.message === 'PAIR') return
      }
      if (container.isConnected) await refresh()
    } finally {
      busy = false
    }
  }
}

export function home(options) {
  const { root, request, signal, problem, visit, search, tags, books } = options
  const panel = document.createElement('div')
  panel.className = 'kb-home'
  panel.innerHTML = '<div class="kb-status" role="status">正在读取知识库…</div>'
  root.querySelector('.kb-content').replaceChildren(panel)
  const write = writer(panel, refresh, problem)
  let data,
    list,
    seq = 0,
    limit = 5

  function showList() {
    const target = panel.querySelector('.kb-home-list')
    if (!target) return
    const rows = data[list]
    for (const button of panel.querySelectorAll('[data-list]'))
      button.setAttribute('aria-pressed', String(list === button.dataset.list))
    target.innerHTML = rows.length
      ? `<ul>${rows
          .slice(0, limit)
          .map((row, index) => entry(row, index, list, rows.length))
          .join('')}</ul>
          <div>${rows.length > limit ? '<button type="button" data-home="more">显示更多</button>' : ''}
          ${list === 'recent' ? '<button type="button" data-home="clear">清空最近访问</button>' : ''}</div>`
      : `<p>${sections[list][1]}</p>`
  }

  async function refresh() {
    const generation = ++seq
    const [summary, labels] = await Promise.all([request('home'), request('tags')])
    if (signal.aborted || !panel.isConnected || generation !== seq) return
    data = summary
    list ??= data.recent.length || !data.edited.length ? 'recent' : 'edited'
    const favorites = new Set(data.favorites.filter((x) => x.kind === 'book').map((x) => x.id))
    const common = labels.filter((t) => t.count).slice(0, 8)
    const focus = panel.contains(document.activeElement) ? document.activeElement.dataset : null
    const archivedOpen = panel.querySelector('.kb-archived')?.open
    const tabs = Object.entries(sections)
      .map(([key, [title]]) => `<button type="button" data-home="list" data-list="${key}">${title}</button>`)
      .join('')
    panel.innerHTML = `<div class="kb-library">
      <div class="kb-home-actions">
      <small>${books.length} 个知识库 · ${data.count} 篇文档 · 附件 ${fileSize(data.bytes)}</small>
      ${
        books.length
          ? `<button type="button" data-home="record">${icon('square-pen', 16)}写入文档</button>
        <button type="button" data-home="new" class="primary">${icon('file-plus', 16)}新建文档</button>`
          : ''
      }
      </div>
      <nav class="kb-journal" aria-label="笔记">
      <div><button data-kb="notes">${icon('sticky-note', 18)}快速笔记</button>
        <button data-kb="capture" title="新建快速笔记 (Alt+N)">${icon('plus', 16)}写一条</button></div>
      <div><button data-kb="daily">${icon('calendar-days', 18)}每日笔记</button>
        <button data-kb="today">打开今天${icon('chevron-right', 16)}</button></div>
    </nav>
      ${
        books.length
          ? `<div class="kb-home-panel">
        <div class="kb-home-tabs" role="group" aria-label="常用列表">${tabs}</div>
        <div class="kb-home-list" aria-live="polite"></div>
      </div>`
          : ''
      }
      ${shelf(books, false, favorites)}
      </div>
      <aside class="kb-library-aside" aria-label="知识库工具">
      <div class="kb-home-labels"><h2>标签</h2>
        <button type="button" data-home="tags">${icon('tag', 16)}标签管理</button>
        ${common.length ? `<div>${common.map((t) => tagChip(t)).join('')}</div>` : ''}
      </div>
      <nav class="kb-data-nav" aria-label="探索与创作">
        <h2>探索与创作</h2>
        <button data-kb="graph">${icon('link-2', 16)}知识图谱</button>
        <button data-kb="stats">${icon('chart-no-axes-combined', 16)}知识统计</button>
        <button data-kb="templates">${icon('copy', 16)}模板中心</button>
        ${
          s.local
            ? `<button data-kb="qa">${icon('brain', 16)}AI 知识助手</button>
        <button data-kb="ai">${icon('settings', 16)}AI 设置</button>`
            : ''
        }
      </nav>
      <nav class="kb-data-nav" aria-label="数据管理">
        <h2>数据管理</h2>
        <button data-kb="attachments">${icon('file-text', 16)}附件管理</button>
        <button data-kb="offline">${icon('smartphone', 16)}<span>离线阅读<span class="kb-local-state"></span></span></button>
        <button data-kb="import">${icon('upload', 16)}导入</button>
        <button data-kb="export">${icon('download', 16)}导出</button>
        <button data-kb="recycle">${icon('trash-2', 16)}回收站</button>
        <button data-kb="backups">${icon('clock-3', 16)}备份与恢复</button>
        <button data-kb="deleted">${icon('trash-2', 16)}已删除的知识库</button>
      </nav></aside>`
    showList()
    if (archivedOpen) panel.querySelector('.kb-archived')?.setAttribute('open', '')
    if (focus?.home) {
      const match = [...panel.querySelectorAll('[data-home]')].find(
        (b) =>
          b.dataset.home === focus.home && b.dataset.id === focus.id && b.dataset.list === focus.list && !b.disabled,
      )
      ;(match || panel.querySelector('[data-list][aria-pressed=true]'))?.focus({ preventScroll: true })
    }
  }

  async function act(button) {
    const { home: action, id } = button.dataset
    const item = data[list].find((row) => row.id === id)
    switch (action) {
      case 'new':
      case 'record':
        return quickCreate(options, action === 'record')
      case 'tags':
        return tags()
      case 'tag':
        return search(id)
      case 'open':
        return visit(item.kind === 'book' ? id : item.bookId + '/' + id)
      case 'list':
        list = button.dataset.list
        limit = 5
        return showList()
      case 'more':
        limit += 10
        return showList()
      case 'book-favorite':
        return write(() =>
          request('favorites/set', { id, kind: 'book', enabled: button.getAttribute('aria-pressed') !== 'true' }),
        )
      case 'unfavorite':
        return write(() => request('favorites/set', { id, kind: item.kind, enabled: false }))
      case 'unpin':
        return write(() => request('pins/set', { id, enabled: false }))
      case 'up':
      case 'down': {
        const ids = data.pinned.map((row) => row.id)
        const index = ids.indexOf(id)
        const next = index + (action === 'up' ? -1 : 1)
        if (index < 0 || next < 0 || next >= ids.length) return
        ids[index] = ids[next]
        ids[next] = id
        limit = Math.max(limit, next + 1)
        return write(() => request('pins/reorder', { ids }))
      }
      case 'clear':
        if (!confirm('清空所有最近访问记录和阅读进度？文档、收藏和置顶都会保留。')) return
        return write(async () => {
          const scope = knowledgeScope()
          await request('recent/clear', {})
          // 清空后再次打开文档时，不能把旧的本机进度当作首次访问位置提交。
          if (!scope) return
          const prefix = ['daybook.kb.progress', scope.instanceId, scope.userId, ''].join('.')
          try {
            for (const key of Object.keys(localStorage)) {
              if (key.startsWith(prefix)) localStorage.removeItem(key)
            }
          } catch {
            throw new Error('服务端记录已清空，但浏览器未允许清理本机阅读进度。')
          }
        })
    }
  }
  panel.onclick = (event) => {
    const button = event.target.closest('[data-home]')
    if (button) act(button).catch(problem)
  }
  panel.onkeydown = (event) => {
    const { key, target } = event
    if (!target.dataset.list || event.altKey || event.ctrlKey || event.metaKey) return
    const tabs = [...panel.querySelectorAll('[data-list]')]
    const index = tabs.indexOf(target)
    const next = { ArrowRight: index + 1, ArrowLeft: index - 1, Home: 0, End: tabs.length - 1 }[key]
    if (next === undefined) return
    event.preventDefault()
    const selected = tabs[(next + tabs.length) % tabs.length]
    selected.focus()
    selected.click()
  }
  return { refresh }
}

// 只更新文档元数据工具区；保留正文、选区、撤销栈和正在写入的草稿。
export function docTools({ root, request, signal, problem, tags, doc, onFavorite }) {
  const tools = document.createElement('div')
  tools.className = 'kb-personal'
  root.querySelector('.kb-meta').append(tools)
  const id = doc.id
  const params = encodeURIComponent(id)
  const write = writer(tools, refresh, problem)
  let seq = 0
  async function refresh() {
    const generation = ++seq
    try {
      const [state, labels] = await Promise.all([
        request('personal?id=' + params),
        request('tags?documentId=' + params),
      ])
      if (!tools.isConnected || signal.aborted || generation !== seq) return
      const selected = labels.filter((t) => t.assigned)
      onFavorite?.(state.favorite)
      tools.innerHTML = `${state.day ? '<button type="button" data-kb="daily" data-id="' + esc(state.day) + '">' + icon('calendar-days', 16) + esc(state.day) + '</button>' : ''}
        <button type="button" data-personal="favorite" aria-pressed="${state.favorite}">${star}${state.favorite ? '取消收藏' : '收藏'}</button>
        <button type="button" data-personal="pin" aria-pressed="${state.pinned}">${pin}${state.pinned ? '取消置顶' : '置顶'}</button>
        <button type="button" data-personal="tags">${icon('tag', 16)}标签${selected.length ? ' · ' + selected.length : ''}</button>
        ${selected
          .slice(0, 3)
          .map((tag) => tagChip(tag, true))
          .join('')}`
      tools.dispatchEvent(new CustomEvent('kb-tags-updated', { bubbles: true, detail: selected.map((t) => t.name) }))
    } catch (e) {
      if (!tools.isConnected || signal.aborted || generation !== seq) return
      tools.innerHTML = '<button type="button" data-personal="retry">重试加载收藏和标签</button>'
      problem(e)
    }
  }
  async function act(button) {
    const action = button.dataset.personal
    if (action === 'tags' || action === 'tag') return tags(id)
    if (action === 'retry') return refresh()
    const enabled = button.getAttribute('aria-pressed') !== 'true'
    if (action === 'pin') return write(() => request('pins/set', { id, enabled }))
    return write(() => request('favorites/set', { id, kind: 'document', enabled }))
  }
  tools.onclick = (event) => {
    const button = event.target.closest('[data-personal]')
    if (button) act(button).catch(problem)
  }
  return { refresh }
}
