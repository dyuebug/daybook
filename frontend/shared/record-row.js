import { s } from './state.js'
import { diff } from './dates.js'
import { badge, btn, esc, icon, money } from './ui.js'

const remain = (d) => {
  const n = diff(d, s.today)
  return n === 0 ? '就是今天' : n < 0 ? `已过 ${-n} 天` : `还有 ${n} 天`
}
export const habitIcon = (t) =>
  /读|书/.test(t)
    ? 'book-open'
    : /跑|步/.test(t)
      ? 'footprints'
      : /睡/.test(t)
        ? 'moon'
        : /冥想/.test(t)
          ? 'flower-2'
          : /学/.test(t)
            ? 'brain'
            : 'sprout'
export function row(r, compact = false) {
  const k = r.kind,
    check = k === 'task' || k === 'med'
  const detail = [
    compact ? '' : r.date,
    r.time,
    k === 'habit' ? '每天' : '',
    r.tag,
    k === 'sport' ? `${r.amount} 分钟 · ${r.distance} km · ${r.kcal} kcal` : '',
    !compact ? r.body : '',
  ].filter(Boolean)
  const title = k === 'weight' ? r.amount + ' kg' : k === 'water' ? r.amount + ' mL' : r.title
  const tick = btn(
    'mark:' + r.id,
    r.done ? icon('check', 15) : '',
    `tick ${r.done ? 'on' : ''}`,
    r.done ? '撤销完成' : '标记完成',
  )
  return `<div class="row ${k} ${r.done ? 'done' : ''}">${check ? tick : badge(k, k === 'habit' ? habitIcon(r.title) : undefined)}
 ${btn('edit:' + r.id, `<b>${esc(title)}</b>${detail.length ? `<small>${esc(detail.join('  ·  '))}</small>` : ''}`, 'rowbody')}
 ${r.remind ? icon('bell', 15) : ''}
 ${k === 'expense' || k === 'income' ? `<strong aria-label="${k === 'expense' ? '支出' : '收入'} ${r.amount} 元">${k === 'expense' ? '−' : '+'}${money(r.amount)}</strong>` : ''}
 ${k === 'habit' ? btn('mark:' + r.id, icon(r.done ? 'check' : 'plus', 15) + (r.done ? '已打卡' : '打卡'), r.done ? 'muted' : 'soft') : ''}
 ${k === 'count' ? `<strong>${remain(r.date)}</strong>` : ''}
 ${k === 'task' && r.tag === '重要' ? icon('flag', 16) : ''}${compact ? '' : btn('edit:' + r.id, icon('square-pen', 16), 'plain', '编辑记录')}</div>`
}
