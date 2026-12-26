import { esc, icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { query } from './tree.js'
import { renderMarkdown } from './markdown.js'
import { attachmentView, copy } from './viewer.js'
import { noteEditor, convertDialog } from './notes-editor.js'

const format = new Intl.DateTimeFormat('zh-CN', { day: 'numeric', month: 'long', year: 'numeric' })
const clock = new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
const action = (key, label) => `<button type="button" data-note="${key}">${label}</button>`
const tagsMarkup = (labels) => labels.map((t) => `<option value="${esc(t.id)}">${esc(t.name)}</option>`).join('')

function renderCard(note, labels) {
  const card = document.createElement('article')
  card.className = 'kb-note-card'
  card.dataset.id = note.id
  const chip = (id) => {
    const tag = labels.find((t) => t.id === id)
    if (!tag) return ''
    const color = /^#[\da-f]{6}$/i.test(tag.color) ? tag.color : 'currentColor'
    return `<button type="button" data-note="filter" data-label="${esc(id)}"><i style="background:${color}"></i>${esc(tag.name)}</button>`
  }
  card.innerHTML = `<div class="kb-note-date">
    <time>${format.format(note.createdAt)}　${clock.format(note.createdAt)}</time>
    ${note.pinned ? '<b>已置顶</b>' : ''}
    ${note.updatedAt > note.createdAt ? '<small>已编辑</small>' : ''}
    </div>
    <div class="kb-body"></div>
    ${note.truncated ? action('expand', '展开全文') : ''}
    <div class="kb-note-chips">${note.tagIds.map(chip).join('')}</div>
    <div class="kb-note-controls" role="group" aria-label="${format.format(note.createdAt)} ${clock.format(note.createdAt)} 的笔记操作">
      ${action('copy', '复制')}
      ${
        note.deletedAt
          ? action('restore', '恢复笔记')
          : action('edit', '编辑') +
            action('pin', note.pinned ? '取消置顶' : '置顶') +
            (note.documentId ? action('document', '打开文档') : action('convert', '转为正式文档')) +
            action('delete', '删除')
      }
    </div>`
  return card
}

export async function notes(options) {
  const { root, overlay, request, signal, problem, visit, quick, id } = options
  const panel = document.createElement('div')
  panel.className = 'kb-notes'
  root.querySelector('.kb-content').replaceChildren(panel)
  panel.innerHTML = `<div class="kb-notes-head">
    <h2>时间线</h2>
    ${action('trash', '回收站')}
    <button type="button" data-note="new" title="新增笔记 · Alt+N" aria-keyshortcuts="Alt+n" class="primary">${icon('plus', 17)}新增笔记</button>
    </div>
    <div class="kb-notes-filters" role="search" aria-label="筛选快速笔记">
      <input type="search" name="q" aria-label="搜索笔记" placeholder="搜索笔记内容" maxlength="200">
      <input type="date" name="date" aria-label="记录日期" min="1970-01-01">
      <select name="tagId" aria-label="按标签筛选"></select>
      ${action('reset', '重置')}
    </div>
    <div class="kb-notes-feed"></div>
    <div class="kb-notes-status" role="status">正在加载笔记…</div>`
  const find = (s) => panel.querySelector(s)
  const feed = find('.kb-notes-feed')
  const input = find('[name=q]')
  const date = find('[name=date]')
  const tag = find('[name=tagId]')
  const status = find('.kb-notes-status')
  const trash = find('[data-note=trash]')
  const fresh = find('[data-note=new]')
  fresh.disabled = true
  const valid = () => !signal.aborted && panel.isConnected
  let controller,
    labels = [],
    items = [],
    scope,
    deleted = false,
    timer,
    generation = 0,
    busy = false,
    focused = id && !quick ? id : ''
  const redrawTags = () => {
    const selected = tag.value
    tag.innerHTML = '<option value="">全部标签</option>' + tagsMarkup(labels)
    if (labels.some((t) => t.id === selected)) tag.value = selected
  }
  function card(note) {
    const entry = renderCard(note, labels)
    const body = entry.querySelector('.kb-body')
    try {
      const headings = renderMarkdown(body, note.body)
      // 时间线没有文档预览的独立滚动容器，锚点只定位同一条笔记。
      const anchors = new Map(headings.map((heading) => [heading.id, heading]))
      for (const heading of headings) heading.id = note.id + '-' + heading.id
      for (const link of body.querySelectorAll('a[href^="#"]')) {
        const target = anchors.get(decodeURIComponent(link.hash.slice(1)))
        if (!target) continue
        link.href = '#' + encodeURIComponent(target.id)
        link.onclick = (event) => {
          event.preventDefault()
          target.scrollIntoView({ block: 'center' })
        }
      }
      attachmentView(entry, overlay, controller.signal)(body, note.body)
    } catch {
      body.textContent = note.body
    }
    return entry
  }
  function params(offset) {
    const from = date.value ? new Date(date.value + 'T00:00:00') : null
    const to = from ? new Date(from) : null
    if (to) to.setDate(to.getDate() + 1)
    return {
      q: input.value.trim(),
      from: from?.getTime() ?? '',
      to: to?.getTime() ?? '',
      tagId: tag.value,
      offset,
      deleted: deleted ? 1 : 0,
    }
  }
  function reset(showDeleted = false) {
    focused = ''
    input.value = date.value = tag.value = ''
    deleted = showDeleted
    return refresh()
  }
  async function refresh(append = false) {
    clearTimeout(timer)
    const turn = ++generation
    const offset = append ? items.length : 0
    status.textContent = '正在加载笔记…'
    try {
      const [page, tags, current] = await Promise.all([
        request(query('notes', params(offset))),
        append ? labels : request('tags'),
        focused ? request(query('note', { id: focused })) : null,
      ])
      if (turn !== generation || !valid()) return
      scope = { instanceId: page.instanceId, userId: page.userId }
      labels = tags
      redrawTags()
      fresh.disabled = false
      if (!append) {
        controller?.abort()
        controller = new AbortController()
        items = []
        feed.replaceChildren()
      }
      if (current) deleted = !!current.deletedAt
      trash.textContent = deleted ? '返回笔记' : '回收站'
      trash.setAttribute('aria-pressed', String(deleted))
      find('h2').textContent = deleted ? '笔记回收站' : '时间线'
      if (current) feed.append(document.createRange().createContextualFragment(action('reset', '查看全部笔记')))
      for (const row of current ? [current] : page.items) {
        if (items.some((n) => n.id === row.id)) continue
        items.push(row)
        feed.append(card(row))
      }
      status.innerHTML = !items.length
        ? input.value || date.value || tag.value
          ? '没有符合条件的笔记 ' + action('clear-filters', '清除筛选')
          : deleted
            ? '回收站为空'
            : '还没有笔记，点击「新增笔记」记录第一个想法。'
        : !current && page.more
          ? action('more', '加载更多')
          : ''
    } catch (e) {
      if (turn !== generation || !valid()) return
      status.innerHTML = '加载失败 ' + action(append ? 'more' : 'retry', '重试') + action('reset', '查看全部')
      problem(e)
    }
  }
  signal.addEventListener(
    'abort',
    () => {
      controller?.abort()
      clearTimeout(timer)
    },
    { once: true },
  )
  function showEditor(note) {
    noteEditor(
      {
        ...options,
        scope,
        labels,
        saved: () => {
          if (!valid()) return
          toast('笔记已保存')
          if (note && focused) refresh()
          else reset()
        },
      },
      note,
    )
  }
  function filter(delay = 0) {
    clearTimeout(timer)
    ++generation
    focused = ''
    timer = setTimeout(() => refresh(), delay)
  }
  input.oninput = (e) => {
    if (!e.isComposing) filter(220)
  }
  input.oncompositionend = () => filter(220)
  date.onchange = tag.onchange = () => filter()
  async function act(control) {
    const key = control.dataset.note
    if (busy) return
    if (key === 'new') return showEditor()
    if (key === 'clear-filters' || (key === 'reset' && control.closest('.kb-notes-filters'))) {
      input.focus()
      return reset(deleted)
    }
    if (key === 'reset') return reset()
    if (key === 'trash') return reset(!deleted)
    if (key === 'more' || key === 'retry') return refresh(key === 'more')
    if (key === 'filter') {
      tag.value = control.dataset.label
      return filter()
    }
    const entry = control.closest('.kb-note-card')
    const note = items.find((n) => n.id === entry?.dataset.id)
    if (!note) return
    const ref = { id: note.id, revision: note.revision }
    if (key === 'delete' && !confirm('将这条笔记移入回收站？之后可以恢复。')) return
    busy = true
    try {
      if (['pin', 'delete', 'restore'].includes(key)) {
        await request('notes/' + key, ref)
        if (!valid()) return
        toast(
          key === 'pin'
            ? note.pinned
              ? '已取消置顶'
              : '笔记已置顶'
            : key === 'delete'
              ? '笔记已移到回收站，可在笔记回收站恢复'
              : '笔记已恢复',
        )
        if (key !== 'pin') focused = ''
        return await refresh()
      }
      if (key === 'document') {
        const doc = await request(query('node', { id: note.documentId }))
        if (valid()) visit(doc.bookId + '/' + doc.id)
        return
      }
      const full = note.truncated ? await request(query('note', { id: note.id })) : note
      if (!entry.isConnected || overlay.dialog.open) return
      if (key === 'copy') {
        if (await copy(full.body, false)) toast('已复制笔记内容')
      } else if (key === 'expand') {
        entry.replaceWith(card(full))
        items[items.indexOf(note)] = full
      } else if (key === 'edit') showEditor(full)
      else if (key === 'convert') {
        // 时间线可长时间保持打开。转换前读取最新库列表，避免跨页面增删后选错位置。
        const books = await request('books')
        if (entry.isConnected && !overlay.dialog.open) convertDialog({ ...options, books }, full)
      }
    } catch (e) {
      if (valid()) {
        problem(e)
        if (e.status === 409) await refresh()
      }
    } finally {
      busy = false
    }
  }
  panel.onclick = (e) => {
    const control = e.target.closest('[data-note]')
    if (control) act(control).catch(problem)
  }
  await refresh()
  if (quick && valid() && scope && !overlay.dialog.open) showEditor()
}
