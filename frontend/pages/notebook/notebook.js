import { s } from '../../shared/state.js'
import { cn } from '../../shared/dates.js'
import { btn, esc, icon, pager } from '../../shared/ui.js'

export function notebook(more) {
  const cards = s.rows.map((r) => {
    const preview = r.body.slice(0, 220).trim()
    return btn(
      'edit:' + r.id,
      `<small>${icon('notebook-pen', 16)}${r.date} ${r.time}</small>
      <b>${esc(r.title)}</b><span>${esc(preview) || '暂无正文'}</span>`,
      'note-card',
    )
  })
  const heading = `<div class="notebook-cover"><small>${icon('book-open', 18)} ${cn(s.today)}</small>
    <h2>写下此刻的想法</h2>
    ${btn('new:note', icon('pencil-line', 17) + '写笔记', 'primary')}</div>`
  return (
    heading +
    (cards.length
      ? `<div class="note-grid">${cards.join('')}</div>`
      : '<p class="notebook-empty">还没有笔记，写下第一篇吧。</p>') +
    pager(more)
  )
}
