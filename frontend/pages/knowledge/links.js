import { esc, icon } from '../../shared/ui.js'
import { toast } from '../../app/dialog.js'
import { download } from '../../shared/api.js'
import { query, button } from './tree.js'
import { copy } from './viewer.js'
import { bindPicker, internalRef } from './links-picker.js'

// 章节和回链位置仅传递给下一次匹配目标的文档，不占用应用 hash 路由。
let destination
const pathOf = (item) => [item.book, item.path].filter(Boolean).join(' / ')
const tooltip = (item) =>
  [item.title, item.section && '§ ' + item.section, pathOf(item), item.summary].filter(Boolean).join('\n')
const brokenReason = (item) => item.reason || (item.id ? '目标已删除' : '未找到唯一目标，请用 [[ 重新选择文档')

function occurrence(item) {
  const prefix = item.line ? '第 ' + item.line + ' 行 · ' : ''
  const content = item.context || item.reason || item.summary
  return prefix + (content || '').replace(/\[\[id:[^|\]]+\|([^\]]+)\]\]/g, '$1')
}

function groupRows(title, direction, items, rows) {
  if (!items.length) return ''
  const groups = new Map()
  for (const item of items) {
    const key = item.id || item.raw
    if (!groups.has(key)) groups.set(key, [])
    groups.get(key).push(item)
  }
  const body = []
  for (const group of groups.values()) {
    const item = group[0]
    const count = group.length > 1 ? ' · ' + group.length + ' 次' : ''
    const title = item.title || item.label || item.raw
    const start = rows.length
    const occurrences = new Map()
    const details = group
      .map((entry) => {
        const occurrenceIndex = occurrences.get(entry.raw) || 0
        occurrences.set(entry.raw, occurrenceIndex + 1)
        const index = rows.push({ item: entry, direction, incoming: direction === 'incoming', occurrenceIndex }) - 1
        const text = esc(occurrence(entry))
        if (entry.broken || direction === 'related') return '<small>' + text + '</small>'
        return `<button type="button" data-links="open" data-index="${index}" class="kb-link-context" title="${esc(tooltip(entry))}">${text}</button>`
      })
      .join('')
    const action = item.broken
      ? `<strong>${esc(title + count)}</strong><small>${esc(brokenReason(item))}</small>`
      : `<button type="button" data-links="open" data-index="${start}" title="${esc(tooltip(item))}"><bdi>${esc(title + count)}</bdi></button>
      <button type="button" data-links="preview" data-index="${start}" aria-label="预览${esc(title)}">${icon('eye', 15)}预览</button>`
    body.push(`<div class="kb-link-row"><div>${action}</div>
      ${pathOf(item) ? '<small>' + esc(pathOf(item)) + '</small>' : ''}${details}</div>`)
  }
  return `<div class="kb-link-group" data-links-group="${direction}"><h3>${title} <small>${items.length}</small></h3>${body.join('')}</div>`
}

export function bindLinks(options) {
  const { reader, current, signal, request, overlay, sections, visit, pending } = options
  const body = reader.querySelector('.kb-body')
  const panel = reader.querySelector('.kb-related')
  const picks = new Map()
  const dismiss = bindPicker(options, (raw, item) => picks.set(raw, item))
  let rows = [],
    saved = new Map(),
    seq = 0
  const arrival = destination?.id === current().id ? destination : null
  destination = null

  function position(target) {
    if (target.incoming) {
      const link = Array.from(body.querySelectorAll('[data-wiki]')).filter(
        (node) => !node.closest('a,code,pre') && node.dataset.wiki === target.raw,
      )[target.occurrenceIndex]
      if (!sections.jumpTo(link)) toast('引用位置已变化，请在正文中查看')
    } else if (target.section && !sections.section(target.section))
      toast('未找到章节「' + target.section + '」，已打开文档')
  }
  function open({ item, incoming = false, occurrenceIndex = 0 }) {
    if (!item || item.broken || !item.id || !item.bookId) return
    const target = { id: item.id, section: item.section, raw: item.raw, incoming, occurrenceIndex }
    if (item.id === current().id) {
      if (overlay.dialog.open) overlay.close(false, () => position(target))
      else position(target)
      return
    }
    destination = target
    visit(item.bookId + '/' + item.id)
  }
  function preview(row) {
    const { item } = row
    overlay.show(`<div class="kb-link-preview"><div class="kb-heading"><h2>文档预览</h2>${button('cancel', 'x', '关闭预览')}</div>
      <h3>${esc(item.title)}</h3><small>${esc(pathOf(item))}</small><p>${esc(item.summary || '这篇文档还没有正文。')}</p>
      <button type="button" class="primary" data-links="open">打开文档</button></div>`)
    overlay.dialog.querySelector('[data-links=open]').onclick = () => open(row)
  }

  function decorate() {
    for (const placeholder of body.querySelectorAll('[data-wiki]')) {
      const raw = placeholder.dataset.wiki
      if (placeholder.closest('a,code,pre')) continue
      const item = saved.get(raw) || picks.get(raw)
      const label = item?.label || item?.title || raw.slice(2, -2).split('|').at(-1)
      if (!item) {
        placeholder.className = ''
        placeholder.textContent = raw
        placeholder.removeAttribute('role')
        placeholder.removeAttribute('tabindex')
        placeholder.removeAttribute('title')
        continue
      }
      placeholder.className = 'kb-wiki' + (item.broken ? ' kb-wiki-broken' : '')
      placeholder.title = item.broken ? brokenReason(item) : tooltip(item)
      placeholder.textContent = label + (item.section ? ' § ' + item.section : '') + (item.broken ? '（失效）' : '')
      placeholder.setAttribute('role', 'link')
      placeholder.setAttribute('aria-disabled', String(!!item.broken))
      placeholder.tabIndex = item.broken ? -1 : 0
    }
  }
  function follow(event) {
    const link = event.target.closest('.kb-wiki')
    if (!link) return
    const item = saved.get(link.dataset.wiki) || picks.get(link.dataset.wiki)
    if (item?.broken) return toast(brokenReason(item))
    if (item) open({ item })
  }
  body.addEventListener('click', follow, { signal })
  body.addEventListener(
    'keydown',
    (e) => {
      if (e.key === 'Enter') follow(e)
    },
    { signal },
  )
  reader.querySelector('[data-links=copy]').onclick = async () => {
    if (await copy(internalRef(current()), false)) toast('已复制内部链接')
  }
  async function exportLinked(control) {
    if (pending()) return toast('请先保存当前文档')
    if (!confirm('将打包当前文档、直接引用的可用文档及这些文档中的附件。分享 ZIP 前请检查其中的私人内容。确认导出？'))
      return
    const doc = current()
    control.disabled = true
    try {
      await download(query('knowledge/documents/export', { id: doc.id, linked: '1' }), doc.title + '（含引用）.zip', signal)
    } catch (e) {
      if (!signal.aborted) toast(e.message === 'PAIR' ? '请重新配对' : e.message)
    } finally {
      control.disabled = false
    }
  }
  panel.onclick = (e) => {
    const action = e.target.closest('[data-links]')
    if (!action) return
    if (action.dataset.links === 'refresh') return refresh()
    if (action.dataset.links === 'export') return exportLinked(action)
    const row = rows[+action.dataset.index]
    if (!row) return
    if (action.dataset.links === 'preview') preview(row)
    else open(row)
  }
  const heading = `<div class="kb-link-heading"><b>${icon('link-2', 16)}知识关联</b><button type="button" data-links="refresh">${icon('refresh-cw', 14)}刷新关联</button></div>`
  async function refresh() {
    const epoch = ++seq
    const doc = current()
    try {
      const data = await request(query('links', { id: doc.id }))
      if (epoch !== seq || signal.aborted) return
      if (data.sourceRevision && data.sourceRevision !== doc.revision) {
        sections.relations([], open)
        panel.innerHTML = heading + '<small>文档已在其他位置更改，请重新打开后查看关联。</small>'
        return
      }
      const { outgoing, incoming, related } = data
      saved = new Map(outgoing.map((item) => [item.raw, item]))
      for (const raw of saved.keys()) picks.delete(raw)
      rows = []
      const html =
        groupRows(
          '失效链接',
          'broken',
          outgoing.filter((item) => item.broken),
          rows,
        ) +
        groupRows(
          '引用文档',
          'outgoing',
          outgoing.filter((item) => !item.broken),
          rows,
        ) +
        groupRows('反向引用', 'incoming', incoming, rows) +
        groupRows('相关文档', 'related', related, rows)
      panel.innerHTML = heading + (html || '<small>暂无关联。在正文中输入 [[ 选择要引用的文档。</small>')
      sections.relations([
        ['引用文档', rows.filter((row) => row.direction === 'outgoing')],
        ['反向引用', rows.filter((row) => row.direction === 'incoming')],
        ['相关文档', rows.filter((row) => row.direction === 'related')],
      ], open)
      if (outgoing.some((item) => !item.broken))
        panel.insertAdjacentHTML(
          'beforeend',
          `<button type="button" data-links="export">${icon('download', 15)}导出含引用的 ZIP</button>`,
        )
      decorate()
    } catch (e) {
      if (epoch === seq && !signal.aborted) {
        sections.relations([], open)
        panel.innerHTML = heading + '<small>无法加载关联，请重试。</small>'
      }
    }
  }
  let first = true
  function draw() {
    decorate()
    if (first && arrival) position(arrival)
    first = false
  }
  refresh()
  return { draw, dismiss, refresh }
}
