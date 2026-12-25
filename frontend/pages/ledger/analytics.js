import { btn, esc, icon } from '../../shared/ui.js'
import { add, diff } from '../../shared/dates.js'
import { dialog, field } from '../../shared/forms.js'
import { show, modal } from '../../app/dialog.js'
import { finance } from './api.js'
import { bars, heatmap, ring } from './charts.js'
import { cents, adjacent, period, divide, percent, monthDay, priorYear } from './periods.js'
import { distribution, netChange, series, summary } from './reports.js'
import { progress } from './planning.js'

const modes = {
  day: '今日',
  week: '本周',
  month: '本月',
  quarter: '本季度',
  year: '本年度',
  custom: '自定义',
}
const spans = { week: '近7天', month: '近30天', year: '近12个月', custom: '自定义' }
const btnAct = (action, label, cls = 'soft', title = '') => btn('analytics:' + action, label, cls, title)
const filterAct = ({ from, to }, more = {}) =>
  'analytics:filter:' + encodeURIComponent(JSON.stringify({ from, to, scope: 'stats', ...more }))
const switches = (op, options, active) =>
  '<div class="fa-switch">' +
  Object.entries(options)
    .map(([key, label]) => btnAct(op + ':' + key, label, key === active ? 'active' : ''))
    .join('') +
  '</div>'
const valid = ({ from, to }) => from && to && from >= '1900-01-01' && to <= '9998-12-31' && from <= to
const load = ({ from, to }) => finance('report?' + new URLSearchParams({ from, to }))
const masked = '<p class="fa-private">金额已隐藏，关闭隐私模式可查看图表与分析。</p>'
const card = (name, value, cls = '') => `<div><small>${name}</small><b class="${cls}">${value}</b></div>`
const dateLabel = (r) => (r.from === r.to ? r.from : r.from + ' 至 ' + r.to)
let mode = 'month',
  selected,
  span = 'week',
  trendRange,
  lastMonth

function current(ctx) {
  return selected || { from: ctx.from, to: ctx.to }
}
function trend(ctx) {
  const to = ctx.today
  if (span === 'custom') return trendRange
  const from = span === 'year' ? monthDay(to, -11, 1) : add(to, span === 'week' ? -6 : -29)
  return { from, to }
}
function totals(stats, ctx) {
  const part = (label, value, cls = '') =>
    `<div><small>${label}</small><strong class="${cls}">${ctx.money(value)}</strong></div>`
  return `<div class="ledger-totals">${part('本月结余', stats.balance)}${part('本月收入', stats.income, 'income-text')}${part('本月支出', stats.expense, 'expense-text')}</div>`
}
function byCategory(data, kind, ctx, range, rank = false) {
  const title = kind === 'income' ? '收入合计' : '净支出'
  return ring(
    data.groups[kind],
    ctx.base.settings,
    (i) => filterAct(range, i.id ? { categoryId: i.id } : { type: i.type }),
    title,
    rank,
  )
}
function plot(stats, range, settings, keys, report) {
  const unit = diff(range.to, range.from) > 90 ? 'month' : 'day'
  return bars(
    series(stats, range, unit, report),
    keys,
    settings,
    report ? (range) => filterAct(range, { scope: undefined }) : filterAct,
  )
}

async function overview(ctx) {
  const { base, today, money, privacy } = ctx
  const { settings, categories, alerts } = base
  const month = { from: ctx.from, to: ctx.to }
  const week = period(today, 'week', 1, settings.weekStart)
  const recent = trend(ctx)
  // 按截止日请求资产，复用覆盖所需区间的流水。
  const covers = ({ from, to }) => month.from <= from && to <= month.to
  const weekly = { from: week.from, to: today }
  const currentReport = load(month)
  const trendReport = covers(recent) || privacy ? currentReport : load(recent)
  const includesWeek = recent.from <= week.from && recent.to >= today && !privacy
  const weeklyReport = covers(weekly) || privacy ? currentReport : includesWeek ? trendReport : load(weekly)
  const [report, recentReport, weekReport] = await Promise.all([currentReport, trendReport, weeklyReport])
  const data = summary(report.items, categories, month)
  const weekData = summary(weekReport.items, categories, weekly)
  const active = base.budgets.filter(
    (b) => b.kind === 'month' && !b.categoryId && b.from === month.from && b.to === month.to,
  )
  const budget = active.map((b) => '<div><b>' + esc(b.name) + '</b>' + progress(b, ctx, true) + '</div>').join('')
  const notice = alerts.length
    ? `<div class="fa-alerts">${privacy ? '有 ' + alerts.length + ' 条记账提醒' : alerts.map(esc).join('　·　')}</div>`
    : ''
  return `<section class="ledger-overview">
    <div class="section-title"><h2>财务概览</h2><small>${dateLabel(month)}</small></div>
    ${totals(data, ctx)}
    <div class="fa-now">今日支出 <b>${money(weekData.days.get(today)?.expense || 0n)}</b>本周支出 <b>${money(weekData.expense)}</b></div>
    ${notice}</section>
    <div class="fa-layout">
      <section><div class="section-title"><h2>资产概况</h2>${btn('book:accounts', '账户', 'soft')}</div>
       <small>账期末余额 · 截至 ${month.to}</small><div class="fa-kpis fa-assets">
       ${card('总资产', money(report.assets))}${card('总负债', money(report.liabilities))}${card('净资产', money(report.net))}</div>
      </section>
      <section><div class="section-title"><h2>本月预算</h2>${btn('book:budgets', '管理预算', 'soft')}</div>
       ${budget || '<p>这个账期还没有月度总预算。</p>' + btn('planning:edit:budget', '设置预算', 'line')}</section>
      <section><div class="section-title"><h2>收支趋势</h2>${switches('trend', spans, span)}</div>
        <small>${dateLabel(recent)}</small>
        ${privacy ? masked : plot(summary(recentReport.items, categories, recent), recent, settings, ['income', 'expense', 'balance'])}
      </section>
      <section class="ledger-breakdown"><div class="section-title"><h2>本月消费分类</h2>${btn('book:stats', '查看统计', 'soft')}</div>
        ${privacy ? masked : byCategory(data, 'expense', ctx, month)}
      </section>
    </div>`
}

function elapsedDays(range, today) {
  return Math.max(0, diff(range.to < today ? range.to : today, range.from) + 1)
}

function insights(data, previous, ctx, range, budgets) {
  if (!data.count) return '<p>没有足够的消费记录，暂不生成消费洞察。</p>'
  const lines = []
  const top = data.groups.expense[0]
  if (top?.amount > 0n) lines.push('净支出最高的分类是 ' + esc(top.name) + '，共 ' + ctx.money(top.amount))
  if (previous.count) {
    const delta = data.expense - previous.expense
    lines.push(
      delta
        ? '比上期' + (delta > 0n ? '多' : '少') + '支出 ' + ctx.money(delta > 0n ? delta : -delta)
        : '净支出与上期持平',
    )
    const before = new Map(previous.groups.expense.map((i) => [i.id || i.name, i.amount]))
    let growth = 0n,
      name
    for (const group of data.groups.expense) {
      const diff = group.amount - (before.get(group.id || group.name) || 0n)
      if (diff > growth) {
        growth = diff
        name = group.name
      }
    }
    if (growth) lines.push('支出增长最多的是 ' + esc(name) + '，增加 ' + ctx.money(growth))
  } else lines.push('上期消费样本不足，暂不比较')
  const days = elapsedDays(range, ctx.today)
  const total = diff(range.to, range.from) + 1
  for (const budget of budgets) {
    if (
      budget.from !== range.from ||
      budget.to !== range.to ||
      days < 3 ||
      days >= total ||
      data.count < 3 ||
      budget.categoryId
    )
      continue
    const used = cents(budget.used),
      amount = cents(budget.amount)
    if (used > amount) lines.push(esc(budget.name) + ' 已超支 ' + ctx.money(used - amount))
    else if (used * BigInt(total) > amount * BigInt(days))
      lines.push('按当前日均用量估算，' + esc(budget.name) + ' 可能超支')
  }
  if (data.count >= 3)
    lines.push('金额最大的三笔支出为 ' + data.largest.map((x) => esc(x.name) + ' ' + ctx.money(x.amountFen)).join('、'))
  return (
    '<ul class="fa-insights">' +
    lines.map((line) => '<li>' + line + '</li>').join('') +
    '</ul><small>固定支出含周期记账和已关联的订阅付款，占比与每笔均值使用退款前金额。</small>'
  )
}

function comparison(data, before, range, label) {
  const change = (key) => (before?.[key] > 0n && data.days.size ? percent(data[key] - before[key], before[key]) : '—')
  return `<div>${label} · 收入 ${change('income')}　支出 ${change('expense')}<small>${dateLabel(range)}</small></div>`
}
function statsCards(data, ctx, range) {
  const days = elapsedDays(range, ctx.today)
  const avg = days ? ctx.money(divide(data.expense, days)) : '—'
  return `<div class="fa-kpis fa-statistics">
    ${card('总收入', ctx.money(data.income), 'income-text')}
    ${card('总支出', ctx.money(data.expense), 'expense-text')}
    ${card('总结余', ctx.money(data.balance))}
    ${card('日均净支出', avg)}
    ${card('消费笔数', data.count)}
    ${card('平均每笔', data.count ? ctx.money(data.average) : '—')}
    ${card('最大单笔支出', data.count ? ctx.money(data.largest[0].amountFen) : '—')}
    ${card('结余率', percent(data.balance, data.income))}
    ${card('固定支出', ctx.money(data.fixed))}
    ${card('固定支出占比', percent(data.fixed, data.gross))}
  </div>`
}

async function stats(ctx) {
  const { base, privacy } = ctx
  const { categories, settings } = base
  const range = current(ctx)
  const prev = adjacent(range, mode, -1, settings.monthStart, settings.weekStart)
  const last = priorYear(range, mode, settings.monthStart)
  const year = period(range.from, 'year')
  const controls = `<section><div class="section-title"><h2>财务统计</h2>${switches('mode', modes, mode)}</div>
    <div class="fa-range">${btnAct('shift:-1', icon('chevron-left', 17), 'plain', '上一周期')}${dateLabel(range)}
    ${btnAct('shift:1', icon('chevron-right', 17), 'plain', '下一周期')}</div>`
  if (privacy) return controls + masked + '</section>'
  const requests = new Map()
  const request = (r) => {
    if (!valid(r)) return null
    const key = dateLabel(r)
    if (!requests.has(key)) requests.set(key, load(r))
    return requests.get(key)
  }
  const within = (a, b) => b.from <= a.from && a.to <= b.to
  const annualSource = within(year, range) ? range : year
  const compareSource = (r) => (within(r, annualSource) ? annualSource : r)
  const [report, previous, prior, annual] = await Promise.all(
    [range, compareSource(prev), compareSource(last), annualSource].map(request),
  )
  const data = summary(report.items, categories, range)
  const before = summary(previous?.items || [], categories, prev)
  const yoy = summary(prior?.items || [], categories, last)
  const assets = distribution(report, range.to)
  const budgets = base.budgets.filter((b) => b.from <= range.to && b.to >= range.from)
  const heat = { from: diff(range.to, range.from) > 365 ? add(range.to, -365) : range.from, to: range.to }
  const yearly = series(summary(annual.items, categories, year), year, 'month')
  return `${controls}${statsCards(data, ctx, range)}
    <div class="fa-comparison">${comparison(data, before, prev, '环比')}${comparison(data, yoy, last, '同比')}</div>
    <small>对比完整区间。缺少记录或基数不为正时显示 —。</small></section>
    <div class="fa-layout">
      <section><h2>收入支出趋势</h2>${plot(data, range, settings, ['income', 'expense'])}</section>
      <section><h2>消费洞察</h2>${insights(data, before, ctx, range, budgets)}</section>
      <section><h2>支出分类</h2>${byCategory(data, 'expense', ctx, range)}</section>
      <section><h2>收入分类</h2>${byCategory(data, 'income', ctx, range)}</section>
      <section><h2>分类消费排行</h2>${byCategory(data, 'expense', ctx, range, true)}</section>
      <section><h2>账户资产分布</h2><small>截至 ${range.to}，包括应收款。</small>${ring(assets, settings, (i) => (i.id ? filterAct(range, { accountId: i.id, scope: undefined }) : 'book:loans'), '总资产')}</section>
      <section><h2>净资产变化趋势</h2><small>变动 ${ctx.money(netChange(report, range.from, range.to))} · 期末 ${ctx.money(report.net)}</small>${plot(data, range, settings, ['net'], report)}</section>
      <section><h2>每月结余</h2>${bars(series(data, range, 'month'), ['balance'], settings, filterAct)}</section>
      <section><h2>每日消费日历</h2>${heat.from !== range.from ? '<small>展示 ' + dateLabel(heat) + '</small>' : ''}${heatmap(data, heat, settings, filterAct)}</section>
      <section><h2>${year.from.slice(0, 4)} 年各月收支对比</h2>${bars(yearly, ['income', 'expense'], settings, filterAct)}</section>
      <section class="fa-wide"><div class="section-title"><h2>预算执行对比</h2>${btn('book:budgets', '管理预算', 'soft')}</div>
       ${budgets.length ? '<div class="fp-grid">' + budgets.map((b) => '<article class="fp-panel">' + btn('planning:detail:' + b.id, esc(b.name), 'soft') + '<small>' + dateLabel(b) + '</small>' + progress(b, ctx, true) + '</article>').join('') + '</div>' : '<p>这个时段还没有预算。</p>'}</section>
    </div>`
}

export function view(ctx) {
  if (lastMonth !== ctx.from) {
    mode = 'month'
    selected = undefined
    lastMonth = ctx.from
  }
  return ctx.page === 'stats' ? stats(ctx) : overview(ctx)
}

export function action(act, ctx) {
  const [op, value] = act.split(':')
  const { monthStart, weekStart } = ctx.base.settings
  if (op === 'filter') return ctx.filter(JSON.parse(decodeURIComponent(value)))
  if (value === 'custom') {
    const range = op === 'mode' ? current(ctx) : trend(ctx)
    const input = (key, label) => field(key, label, range[key], 'date', 'min="1900-01-01" max="9998-12-31" required')
    return show(
      dialog('自定义时间范围', input('from', '开始日期') + input('to', '结束日期'), 'analytics-' + op, '应用'),
    )
  }
  if (op === 'shift') {
    const next = adjacent(current(ctx), mode, +value, monthStart, weekStart)
    if (!valid(next)) throw new Error('日期超出范围')
    selected = next
  } else if (op === 'mode') {
    mode = value
    selected = period(ctx.today, mode, monthStart, weekStart)
  } else if (op === 'trend') span = value
  return ctx.render()
}

export function submit(form, ctx) {
  const range = Object.fromEntries(new FormData(form))
  if (!valid(range)) throw new Error('请选择正确的起止日期')
  if (form.id === 'analytics-mode') {
    mode = 'custom'
    selected = range
  } else {
    span = 'custom'
    trendRange = range
  }
  modal.close()
  return ctx.render()
}
