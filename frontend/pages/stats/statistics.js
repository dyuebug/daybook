import { groupBy, kinds, label, meta, s } from '../../shared/state.js'
import { add } from '../../shared/dates.js'
import { btn, icon, num, total } from '../../shared/ui.js'
import { projectedMoney, projectedPrivacy, projectedTotal } from '../ledger/api.js'
import { decimal } from '../ledger/periods.js'

export function stats(metrics) {
  const tracked = ['task', 'habit', 'med']
  const financial = k => k === 'expense' || k === 'income'
  const display = (kind, rows) => financial(kind) ? projectedMoney(projectedTotal(rows)).replace('¥','') : value(kind,rows)
  const value = (k, rows) =>
    tracked.includes(k)
      ? total(rows, 'done')
      : k === 'weight'
        ? num(total(rows) / (total(rows, 'n') || 1))
        : financial(k) ? Number(decimal(projectedTotal(rows))) : total(rows, ['water', 'sport'].includes(k) ? 'amount' : 'n')
  const unit = (k) => ({ water: 'mL', weight: 'kg', sport: '分钟', count: '个', note: '篇', expense: '元', income: '元' })[k] || '次'
  const k = s.chart
  const byKind = groupBy(metrics, 'kind')
  const byDay = groupBy(byKind(k), 'date')
  const days = Array.from({ length: s.span }, (_, i) => add(s.today, i + 1 - s.span))
  const values = days.map((day) => value(k, byDay(day)))
  const max = Math.max(1, ...values.map(Math.abs))
  const sport = byKind('sport')
  return `<div class="section-title"><h2>日常记录</h2>${btn('go:insights',icon('chart-no-axes-combined',17)+'效率复盘'+icon('arrow-right',15),'soft')}</div>
 <a class="hr-open" href="#habit-stats">${icon('target',18)}习惯统计与成就${icon('chevron-right',16)}</a>
 <section><div class="section-title"><h2>${days[0]} 至 ${s.today}</h2>${[7, 30, 90].map((n) => btn('span:' + n, n + ' 天', n === s.span ? 'soft' : 'plain')).join('')}</div>
 <div class="totals">${kinds
   .map((t) => {
     const rows = byKind(t)
     const postfix = tracked.includes(t) ? '/ ' + total(rows, 'n') : unit(t)
     return btn(
       'chart:' + t,
       `${icon(meta[t][1], 19)}${{ weight: '平均体重', task: '完成待办', med: '已用药', habit: '习惯打卡' }[t] || label(t)}<b>${!rows.length && t === 'weight' ? '—' : display(t, rows)} <small>${postfix}</small></b>`,
       t + (k === t ? ' chosen' : ''),
     )
   })
   .join('')}</div></section>
 <section><div class="section-title"><h2>${label(k)}趋势 · ${unit(k)}</h2></div>
 ${financial(k) && projectedPrivacy() ? '<p>隐私模式已隐藏金额趋势</p>' : `<div class="bars ${k}">${values.map((v, i) => {
    const text = display(k,byDay(days[i]))
    return `<div title="${days[i]} · ${text} ${unit(k)}"><i style="height:${(Math.abs(v) / max) * 85}%;${v < 0 ? 'opacity:.5' : ''}">${s.span === 7 ? `<b>${text}</b>` : ''}</i></div>`
  }).join('')}</div>`}
 <div class="axis">${(s.span === 7 ? days : [days[0], days.at(-1)]).map((d) => `<small>${d.slice(5)}</small>`).join('')}</div>
 <p>运动 ${total(sport, 'n')} 次 · 共 ${total(sport)} 分钟 · ${total(sport, 'distance')} km · ${total(sport, 'kcal')} kcal</p></section>`
}
