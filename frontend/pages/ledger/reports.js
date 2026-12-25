import { add, diff } from '../../shared/dates.js'
import { cents as fen, divide, monthDay } from './periods.js'

function contribution(item) {
  switch (item.type) {
    case 'expense':
      return ['expense', fen(item.amount)]
    case 'income':
      return ['income', fen(item.amount)]
    case 'refund':
      return ['expense', -fen(item.amount)]
    case 'transfer':
      return ['expense', fen(item.fee || '0'), '手续费']
    case 'repay':
      return ['expense', fen(item.interest || '0'), '利息支出']
    case 'collect':
      return ['income', fen(item.interest || '0'), '利息收入']
    default:
      return []
  }
}

export function summary(items, categories, range) {
  const byId = new Map(categories.map((c) => [c.id, c]))
  const groups = { expense: new Map(), income: new Map() }
  const stats = { income: 0n, expense: 0n, gross: 0n, fixed: 0n, count: 0, days: new Map(), largest: [] }
  for (const item of items) {
    if (item.date < range.from || item.date > range.to || item.deleted) continue
    const [kind, value, other] = contribution(item)
    if (!value || (!other && !item.includeInStats)) continue
    stats[kind] += value
    const day = stats.days.get(item.date) || { income: 0n, expense: 0n }
    day[kind] += value
    stats.days.set(item.date, day)
    const category = byId.get(item.categoryId)
    const parent = byId.get(category?.parentId) || category
    const key = other || parent?.id || '未分类'
    const group = groups[kind].get(key) || {
      id: other ? 0 : parent?.id,
      name: other || parent?.name || '未分类',
      amount: 0n,
      count: 0,
      color: parent?.color,
      type: other ? item.type : kind,
    }
    group.amount += value
    group.count++
    groups[kind].set(key, group)
    if (kind === 'expense' && value > 0n) {
      stats.count++
      stats.gross += value
      if (item.source === 'schedule' || item.subscriptionId) stats.fixed += value
      stats.largest.push({ ...item, amountFen: value, name: other || item.title || group.name })
      stats.largest.sort(descending('amountFen'))
      if (stats.largest.length > 3) stats.largest.pop()
    }
  }
  stats.balance = stats.income - stats.expense
  stats.average = stats.count ? divide(stats.gross, stats.count) : null
  stats.groups = {}
  for (const kind of ['expense', 'income'])
    stats.groups[kind] = [...groups[kind].values()].sort(descending('amount'))
  return stats
}

function descending(key) {
  return (a, b) => (a[key] > b[key] ? -1 : a[key] < b[key] ? 1 : 0)
}

// 以服务端的期末净资产倒推。应收、应付只记录本金，避免把借款当成收入。
export function netChanges(report) {
  const accounts = new Map(report.accounts.filter((a) => a.includeInAssets).map((a) => [a.id, a]))
  const changes = new Map()
  const update = (day, delta) => changes.set(day, (changes.get(day) || 0n) + delta)
  for (const account of accounts.values()) {
    update(account.openingDate, fen(account.openingBalance) * (account.nature === 'liability' ? -1n : 1n))
  }
  for (const t of report.items) {
    if (t.deleted) continue
    for (const e of t.entries || []) if (accounts.has(e.accountId)) update(t.date, fen(e.delta))
    if (t.type === 'lend' || t.type === 'repay') update(t.date, fen(t.amount))
    if (t.type === 'borrow' || t.type === 'collect') update(t.date, -fen(t.amount))
  }
  return changes
}

export function netChange(report, from, to) {
  let total = 0n
  for (const [day, value] of netChanges(report)) {
    if (day >= from && day <= to) total += value
  }
  return total
}

export function series(stats, range, unit, report) {
  const bins = []
  const months = (day) => Number(day.slice(0, 4)) * 12 + Number(day.slice(5, 7))
  const monthly = unit === 'month'
  const distance = monthly ? (day) => months(day) - months(range.from) : (day) => diff(day, range.from)
  const step = Math.max(1, Math.ceil((distance(range.to) + 1) / 31))
  let from = range.from
  while (from <= range.to) {
    const end = distance(range.to) - distance(from) < step
    const next = end ? null : monthly ? monthDay(from, step, 1) : add(from, step)
    const to = end ? range.to : add(next, -1)
    bins.push({
      from,
      to,
      label: monthly ? from.slice(0, 7) : from.slice(5),
      income: 0n,
      expense: 0n,
      balance: 0n,
    })
    if (end) break
    from = next
  }
  const index = (day) => Math.floor(distance(day) / step)
  for (const [day, values] of stats.days) {
    if (day < range.from || day > range.to) continue
    const bin = bins[index(day)]
    bin.income += values.income
    bin.expense += values.expense
    bin.balance += values.income - values.expense
  }
  if (report) {
    const changes = bins.map(() => 0n)
    for (const [day, delta] of netChanges(report)) {
      if (day >= range.from && day <= range.to) changes[index(day)] += delta
    }
    let amount = fen(report.net)
    for (let i = bins.length - 1; i >= 0; i--) {
      bins[i].net = amount
      amount -= changes[i]
    }
  }
  return bins
}

export function distribution(report, asOf) {
  const assets = report.accounts
    .filter((a) => a.includeInAssets && a.openingDate <= asOf && fen(a.balance) > 0n)
    .map((a) => ({ id: a.id, name: a.name, color: a.color, amount: fen(a.balance) }))
  const remaining = fen(report.assets) - assets.reduce((n, a) => n + a.amount, 0n)
  if (remaining > 0n) assets.push({ name: '应收款', amount: remaining })
  return assets.sort(descending('amount'))
}
