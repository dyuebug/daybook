import { add, date } from '../../shared/dates.js'
import { btn, esc } from '../../shared/ui.js'
import { colors, currency } from './api.js'
import { percent } from './periods.js'

const palette = ['#20785c', '#cc8450', '#5974b3', '#9c6994', '#4c8c99', '#ae9748', '#a15f50', '#62924f']
const labels = { expense: '支出', income: '收入', balance: '结余', net: '净资产' }
const skip = '<div class="fa-blank">这个时段还没有可展示的数据</div>'

export function ring(items, settings, action, name, ranked = false) {
  const visible = items.filter((i) => i.amount > 0n)
  const total = visible.reduce((n, i) => n + i.amount, 0n)
  if (!items.length) return skip
  const negative = items.some((i) => i.amount < 0n)
  const fmt = (n) => currency(n, settings)
  let offset = 0
  let chart = ''
  const list = items
    .map((item, i) => {
      const { amount } = item
      const color = colors(item.color, palette[i % palette.length])
      const share = amount > 0n ? Number((amount * 1000000n) / total) / 10000 : 0
      const caption = amount < 0n ? '净退款' : percent(amount, total)
      const target = action(item)
      const title = esc(item.name + ' ' + fmt(amount) + ' ' + caption)
      if (share && !ranked) {
        chart += `<circle cx="60" cy="60" r="50" pathLength="100" fill="none" stroke="${color}" stroke-width="16" stroke-linecap="butt" stroke-dasharray="${share} ${100 - share}" stroke-dashoffset="${-offset}" data-act="${target}"><title>${title}</title></circle>`
        offset += share
      }
      return btn(
        target,
        `<i style="background:${color}"></i><span>${esc(item.name)}</span><small>${caption}</small><b>${fmt(amount)}</b>
    ${ranked ? `<span class="fa-rank"><i style="width:${share}%;background:${color}"></i></span>` : ''}`,
        'fa-key ledger-category',
        title,
      )
    })
    .join('')
  const donut =
    total && !ranked
      ? `<div class="fa-donut"><svg viewBox="0 0 120 120" aria-hidden="true">${chart}</svg>
    <div><small>${negative ? '正支出合计' : name}</small><b>${fmt(total)}</b></div></div>`
      : ''
  return `<div class="fa-ring">${donut}<div class="fa-keys">${list}</div></div>${negative ? '<small>占比按正支出计算，净退款单列。</small>' : ''}`
}

export function bars(bins, keys, settings, action, netLabel = '净资产') {
  const names = { ...labels, net: netLabel }
  const series = {
    expense: colors(settings.expenseColor, '#c55d50'),
    income: colors(settings.incomeColor, '#27835d'),
    balance: '#6479ab',
    net: '#27857d',
  }
  let high = 0n,
    low = 0n
  for (const b of bins)
    for (const k of keys) {
      if (b[k] > high) high = b[k]
      if (b[k] < low) low = b[k]
    }
  if (high === low && keys[0] !== 'net') return skip
  const fmt = (n) => currency(n, settings)
  const scale = (n) => Number((n * 10000n) / (high - low || 1n)) / 100
  const zero = scale(-low)
  const legend = keys.map((k) => `<span><i style="background:${series[k]}"></i>${names[k]}</span>`).join('')
  const columns = bins
    .map((bin, i) => {
      const detail = bin.from === bin.to ? bin.from : bin.from + ' 至 ' + bin.to
      const title = detail + keys.map((k) => ' · ' + names[k] + ' ' + fmt(bin[k])).join('')
      const parts = keys
        .map((k, index) => {
          const n = scale(bin[k])
          return `<i style="background:${series[k]};left:${5 + (index * 90) / keys.length}%;width:${88 / keys.length}%;bottom:${zero + Math.min(n, 0)}%;height:${Math.abs(n)}%;min-height:${bin[k] ? 1 : 0}px"></i>`
        })
        .join('')
      const label = bins.length <= 5 || i === 0 || i === bins.length - 1 || i === Math.floor(bins.length / 2)
      return btn(action(bin), parts + (label ? `<small>${bin.label}</small>` : ''), 'fa-column', title)
    })
    .join('')
  return `<div class="fa-legend">${legend}</div><div class="fa-plot"><small>${fmt(high)}</small>
    <div class="fa-columns"><span style="bottom:${zero}%"></span>${columns}</div><small>${fmt(low)}</small></div>`
}

export function heatmap(stats, range, settings, action) {
  let peak = 0n
  let hasData = false
  for (const [d, day] of stats.days) {
    if (d < range.from || d > range.to) continue
    hasData = true
    if (day.expense > peak) peak = day.expense
  }
  if (!hasData) return skip
  const offset = (date(range.from).getUTCDay() + 7 - settings.weekStart) % 7
  let cells = '<span></span>'.repeat(offset)
  for (let d = range.from; d <= range.to; d = add(d, 1)) {
    const daily = stats.days.get(d)
    const cost = daily?.expense || 0n
    const title =
      d + ' · 支出 ' + currency(cost, settings) + ' · 收入 ' + currency(daily?.income || 0n, settings)
    const shade = cost < 0n ? 'refund' : !cost ? 0 : Number((cost * 4n) / peak) + 1
    cells += btn(
      action({ from: d, to: d }),
      `<span>${d.slice(8) === '01' ? +d.slice(5, 7) + '月' : +d.slice(8)}</span>`,
      'fa-shade-' + shade,
      title,
    )
  }
  const heads = Array.from(
    { length: 7 },
    (_, i) => '<small>' + '日一二三四五六'[(i + settings.weekStart) % 7] + '</small>',
  ).join('')
  return `<div class="fa-heat-head">${heads}</div><div class="fa-heat">${cells}</div><div class="fa-legend">支出少 <i class="fa-shade-1"></i><i class="fa-shade-3"></i><i class="fa-shade-5"></i> 多 <i class="fa-shade-refund"></i>净退款</div>`
}
