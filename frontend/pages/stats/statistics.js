import { groupBy, kinds, label, meta, s } from '../../shared/state.js'
import { add } from '../../shared/dates.js'
import { btn, icon, num, total } from '../../shared/ui.js'

export function stats(metrics) {
  const tracked = ['task', 'habit', 'med']
  const value = (k, rows) =>
    tracked.includes(k)
      ? total(rows, 'done')
      : k === 'weight'
        ? num(total(rows) / (total(rows, 'n') || 1))
        : total(rows, ['water', 'sport', 'expense', 'income'].includes(k) ? 'amount' : 'n')
  const unit = (k) => ({ water: 'mL', weight: 'kg', sport: '分钟', count: '个', note: '篇', expense: '元', income: '元' })[k] || '次'
  const k = s.chart
  const byKind = groupBy(metrics, 'kind')
  const byDay = groupBy(byKind(k), 'date')
  const days = Array.from({ length: s.span }, (_, i) => add(s.today, i + 1 - s.span))
  const values = days.map((day) => value(k, byDay(day)))
  const max = Math.max(1, ...values)
  const sport = byKind('sport')
  return `<section><div class="section-title"><h2>${days[0]} 至 ${s.today}</h2>${[7, 30, 90].map((n) => btn('span:' + n, n + ' 天', n === s.span ? 'soft' : 'plain')).join('')}</div>
 <div class="totals">${kinds
   .map((t) => {
     const rows = byKind(t)
     const postfix = tracked.includes(t) ? '/ ' + total(rows, 'n') : unit(t)
     return btn(
       'chart:' + t,
       `${icon(meta[t][1], 19)}${{ weight: '平均体重', task: '完成待办', med: '已用药', habit: '习惯打卡' }[t] || label(t)}<b>${!rows.length && t === 'weight' ? '—' : value(t, rows)} <small>${postfix}</small></b>`,
       t + (k === t ? ' chosen' : ''),
     )
   })
   .join('')}</div></section>
 <section><div class="section-title"><h2>${label(k)}趋势 · ${unit(k)}</h2></div>
 <div class="bars ${k}">${values.map((v, i) => `<div title="${days[i]} · ${v} ${unit(k)}"><i style="height:${(v / max) * 85}%">${s.span === 7 ? `<b>${v}</b>` : ''}</i></div>`).join('')}</div>
 <div class="axis">${(s.span === 7 ? days : [days[0], days.at(-1)]).map((d) => `<small>${d.slice(5)}</small>`).join('')}</div>
 <p>运动 ${total(sport, 'n')} 次 · 共 ${total(sport)} 分钟 · ${total(sport, 'distance')} km · ${total(sport, 'kcal')} kcal</p></section>`
}
