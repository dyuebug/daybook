import { esc } from '../../shared/ui.js'
import { knowledgeScope } from '../../shared/api.js'
import { query, ref } from './tree.js'
import { form } from './forms.js'
import { tagPanel } from './tags.js'
import { chooseDocument } from './relation-picker.js'
import { bindDestination } from './destination.js'
import { sections, overview, trend, calendar, listing } from './stats-display.js'

function actions(ctx, refresh) {
  const { overlay, signal, visit, request, problem } = ctx
  function confirm(title, fields, label, send) {
    overlay.show(form(title, fields, label))
    const box = overlay.dialog.firstElementChild
    const save = box.querySelector('[type=submit]')
    box.onsubmit = async (e) => {
      e.preventDefault()
      e.stopPropagation()
      if (save.disabled || signal.aborted) return
      box.inert = true
      save.disabled = true
      try {
        await send(box.elements)
        if (box.isConnected) overlay.close(false, refresh)
        else if (!signal.aborted) refresh()
      } catch (error) {
        if (box.isConnected) {
          box.inert = false
          save.disabled = false
          problem(error)
        }
      }
    }
    return box
  }
  return async (op, d) => {
    const name = '「' + esc(d.title) + '」'
    switch (op) {
      case 'open':
        return visit(d.id === d.bookId ? d.id : d.bookId + '/' + d.id)
      case 'graph':
        return visit('graph/tag/' + d.id)
      case 'files':
        return visit('attachments/unused')
      case 'tags':
        return tagPanel({ ...ctx, docId: d.id, refresh })
      case 'archive': {
        const label = d.archived ? '取消归档' : '归档'
        return confirm(
          label + '知识库',
          `<p>${name}将移至首页的${d.archived ? '常用' : '已归档'}分组，仍可搜索、访问和编辑。</p>`,
          label,
          () => request('books/archive', { ...ref(d), archived: !d.archived }),
        )
      }
      case 'move': {
        const books = await request('books')
        if (signal.aborted || overlay.dialog.open) return
        const box = confirm(
          '移动文档',
          `<p>${name}将移动到以下位置。</p><label>知识库<select name="bookId">
          ${books.map((b) => `<option value="${esc(b.id)}" ${b.id === d.bookId ? 'selected' : ''}>${esc(b.name)}</option>`).join('')}</select></label>
          <label>目录<select name="parentId"></select></label>`,
          '移动',
          ({ bookId, parentId }) =>
            request('nodes/move', { ...ref(d), bookId: bookId.value, parentId: parentId.value, beforeId: '' }),
        )
        return bindDestination(box, books, request, problem)
      }
      case 'incoming':
      case 'link':
      case 'repair': {
        const repair = op === 'repair'
        const incoming = op === 'incoming'
        const scope = knowledgeScope()
        const label = repair ? '修复链接' : '建立关联'
        return chooseDocument(
          ctx,
          incoming ? '选择引用它的来源文档' : '选择目标文档',
          async (picked) => {
            const picker = overlay.dialog.firstElementChild
            let source = d
            const target = incoming ? d : picked
            if (incoming) {
              picker.inert = true
              try {
                source = await request(query('node', { id: picked.id }))
                if (!picker.isConnected || signal.aborted) return
                if (source.bookId !== picked.bookId || source.title !== picked.title)
                  throw new Error('来源文档已变更，请重新选择。')
              } catch (e) {
                picker.inert = false
                if (picker.isConnected) problem(e)
                return
              }
            }
            const path = (doc) => esc([doc.book, doc.path, doc.title].filter(Boolean).join(' / '))
            const change = repair ? `第 ${d.line} 行的 ${esc(d.raw)} 将改为指向` : '将在文末追加内部链接，指向'
            confirm(
              label,
              `<p>${path(incoming ? picked : d)}</p><p>${change}</p><p><strong>${path(target)}</strong></p>`,
              label,
              () =>
                request('links/organize', {
                  ...scope,
                  ...ref(source),
                  targetId: target.id,
                  offset: repair ? d.offset : undefined,
                }),
            )
          },
          d.id,
        )
      }
    }
  }
}

export async function statsPage(ctx) {
  const { root, signal, problem, request } = ctx
  const content = root.querySelector('.kb-content')
  const entries = Object.entries(sections)
  const tabs = (items) => items.map(([k, label]) => `<button data-part="${k}">${label}</button>`).join('')
  const group = (name, items) =>
    `<optgroup label="${name}">${items.map(([key, title]) => `<option value="${key}">${title}</option>`).join('')}</optgroup>`
  content.innerHTML = `<div class="kb-stats">
    <div class="kb-s-mobile"><select aria-label="统计与整理分类">${group('知识积累', entries.slice(0, 7))}${group('整理助手', entries.slice(7))}</select>
      <button data-kb="graph">知识图谱 →</button></div>
    <nav aria-label="统计分类"><h3>知识积累</h3>${tabs(entries.slice(0, 7))}
      <h3>整理助手</h3>${tabs(entries.slice(7))}
      <button data-kb="graph">知识图谱 →</button></nav>
    <article><header><h2></h2><div></div></header><small role="status"></small><div class="kb-s-results"></div></article></div>`
  const panel = content.firstElementChild
  const status = panel.querySelector('[role=status]'),
    results = panel.querySelector('.kb-s-results')
  const category = panel.querySelector('.kb-s-mobile select')
  category.onchange = () => switchPart(category.value)
  const controls = panel.querySelector('header div')
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || ''
  const today = new Date()
  let month = today.getFullYear() + '-' + String(today.getMonth() + 1).padStart(2, '0')
  let part = 'overview',
    days = 30,
    offset = 0,
    ticket = 0,
    rows = [],
    timer
  const act = actions(ctx, () => load())
  signal.addEventListener('abort', () => clearTimeout(timer), { once: true })

  async function load(continuing = false) {
    clearTimeout(timer)
    if (signal.aborted) return
    const current = ++ticket
    if (!continuing) {
      status.textContent = '正在统计…'
      results.replaceChildren()
      rows = []
    }
    try {
      const data = await request(query('stats', { part, days, month, zone, limit: 20, offset }))
      if (signal.aborted || current !== ticket) return
      status.textContent = ''
      rows = part === 'calendar' ? data : data.items || []
      if (part === 'overview') results.innerHTML = overview(data)
      else if (part === 'trend') results.innerHTML = trend(data)
      else if (part === 'calendar') results.innerHTML = calendar(data, month)
      else if (!data.pending) results.innerHTML = listing(part, data, offset)
      if (data.pending) {
        status.textContent = `正在按批计算正文指标，还剩 ${data.pending} 篇。可随时切换分类。`
        timer = setTimeout(() => load(true), 60)
      }
    } catch (e) {
      if (signal.aborted || current !== ticket) return
      status.textContent = '统计失败 · ' + e.message
      results.innerHTML = '<button data-op="retry">重试</button>'
    }
  }
  function switchPart(next) {
    part = next
    category.value = part
    days = part === 'stale' ? 180 : 30
    offset = 0
    for (const b of panel.querySelectorAll('nav [data-part]'))
      b.setAttribute('aria-pressed', String(b.dataset.part === part))
    panel.querySelector('h2').textContent = sections[part]
    const choices = part === 'trend' ? [7, 30, 90, 365] : part === 'stale' ? [30, 90, 180, 365] : []
    controls.innerHTML = choices.length
      ? `<select aria-label="时间范围">${choices.map((n) => `<option value="${n}" ${days === n ? 'selected' : ''}>${part === 'trend' ? '最近' : '超过'} ${n} 天</option>`).join('')}</select>`
      : part === 'calendar'
        ? `<input type="month" aria-label="笔记月份" value="${month}">`
        : ''
    return load()
  }
  controls.onchange = (e) => {
    if (!e.target.value) return
    if (part === 'calendar') month = e.target.value
    else days = Number(e.target.value)
    offset = 0
    load()
  }
  panel.onclick = (e) => {
    const b = e.target.closest('button')
    if (!b) return
    if (b.dataset.part) return switchPart(b.dataset.part)
    const op = b.dataset.op
    if (!op) return
    if (op === 'retry') return load()
    if (op === 'next' || op === 'prev') {
      offset = Math.max(0, offset + (op === 'next' ? 20 : -20))
      panel.querySelector('header').scrollIntoView({ block: 'nearest' })
      return load()
    }
    const item = rows[Number(b.closest('[data-i]').dataset.i)]
    act(op, item).catch(problem)
  }
  await switchPart(part)
}
