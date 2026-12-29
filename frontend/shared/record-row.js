import { displayDate, displayTime } from './preferences.js'
import { describe } from '../pages/countdown/dates.js'
import { badge, btn, esc, icon } from './ui.js'
import { projectedMoney } from '../pages/ledger/api.js'

const remain = (event) => {
  const { label, days, delta, byWorkday } = describe(event.occurrenceDate ? { ...event, date: event.occurrenceDate, repeatType: 'none' } : event)
  if (byWorkday && delta) return `${label} ${days} 个工作日`
  return days ? `${label} ${days} 天` : label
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
// action 只接收由共享按钮生成的可信操作模板。
export function row(r, compact = false, action = '') {
  const k = r.kind,
    check = k === 'task' || k === 'med'
  const detail = [
    compact ? '' : displayDate(r.occurrenceDate || r.date),
    displayTime(r.time),
    k === 'habit' ? r.habitManaged ? '按计划打卡' : '每天' : '',
    r.tag,
    k === 'sport' ? `${r.amount} 分钟 · ${r.distance} km · ${r.kcal} kcal` : '',
    !compact ? r.body : '',
  ].filter(Boolean)
  const title = k === 'weight' ? r.amount + ' kg' : k === 'water' ? r.amount + ' mL' : r.title || (k === 'note' ? '无标题' : '')
  const amount = k === 'expense' || k === 'income' ? projectedMoney(Math.abs(r.amount)) : ''
  const sign = k === 'income' ? '+' : r.amount < 0 ? '↩ +' : '−'
  const tick = btn(
    'mark:' + r.id,
    r.done ? icon('check', 15) : '',
    `tick ${r.done ? 'on' : ''}`,
    r.done ? '撤销完成' : '标记完成',
  )
  return `<div class="row ${k} ${r.done ? 'done' : ''}">${check ? tick : badge(k, k === 'habit' ? habitIcon(r.title) : undefined)}
 ${btn('edit:' + r.id, `<b>${esc(title)}</b>${detail.length ? `<small>${esc(detail.join('  ·  '))}</small>` : ''}`, 'rowbody')}
 ${r.remind ? icon('bell', 15) : ''}
 ${amount ? `<strong aria-label="${k === 'income' ? '收入' : r.amount < 0 ? '退款' : '支出'} ${amount}">${sign}${amount}</strong>` : ''}
 ${k === 'habit' ? btn((r.habitManaged ? 'edit:' : 'mark:') + r.id, icon(r.done ? 'check' : 'plus', 15) + (r.done ? '已打卡' : r.habitManaged ? '记录' : '打卡'), r.done ? 'muted' : 'soft') : ''}
 ${k === 'count' ? `<strong>${remain(r)}</strong>` : ''}
 ${k === 'task' && r.tag === '重要' ? icon('flag', 16) : ''}${action}${compact ? '' : btn('edit:' + r.id, icon('square-pen', 16), 'plain', '编辑记录')}</div>`
}
