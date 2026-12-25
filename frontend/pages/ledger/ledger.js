import { btn, empty, esc, icon, money, pager } from '../../shared/ui.js'
import { row } from '../../shared/record-row.js'
import { label, s } from '../../shared/state.js'
import { cn } from '../../shared/dates.js'

function overview({ balance, expense, income, byTag }) {
  const count = byTag.reduce((n, item) => n + item.count, 0)
  const month = `${s.month.slice(0, 4)} 年 ${+s.month.slice(5, 7)} 月`
  return `<section class="ledger-overview">
    <div class="ledger-date">
      ${btn('prev', icon('chevron-left'), 'mini', '上个月')}
      ${btn('jump', month + icon('chevron-down', 16), 'ledger-month', '跳转到指定日期')}
      ${btn('next', icon('chevron-right'), 'mini', '下个月')}
      ${s.month.slice(0, 7) === s.today.slice(0, 7) ? '' : btn('today', '本月', 'soft')}
    </div>
    <div class="ledger-totals">
      <div><small>月结余 · ${count} 笔</small><strong>${money(balance)}</strong></div>
      <div class="income"><small>${icon('arrow-down-left', 16)} 月收入</small><strong>${money(income)}</strong></div>
      <div class="expense"><small>${icon('arrow-up-right', 16)} 月支出</small><strong>${money(expense)}</strong></div>
    </div>
  </section>`
}

function categories(summary) {
  const groups = ['expense', 'income'].map((kind) => {
    const items = summary.byTag.filter((x) => x.kind === kind)
    if (!items.length) return ''
    return `<div class="ledger-group ${kind}"><small>${label(kind)}分类</small>${items.map(({ tag, amount, count }) => {
      const selected = s.direction === kind && s.ledgerTag === tag
      const filter = selected ? '' : kind + ':' + encodeURIComponent(tag)
      const width = amount / summary[kind] * 100
      return btn('ledger-filter:' + filter,
        `<span>${esc(tag)} <small>${count} 笔</small></span><b>${money(amount)}</b>
        <span class="ledger-track"><i style="width:${width}%"></i></span>`,
        'ledger-category' + (selected ? ' active' : ''))
    }).join('')}</div>`
  }).join('')
  return `<section class="ledger-breakdown"><h2>分类汇总</h2>${groups || '<p>记账后，这里会显示各分类的金额和占比。</p>'}</section>`
}

function transactions(more) {
  const filters = ['', 'expense', 'income'].map((kind) =>
    btn('ledger-filter:' + kind, label(kind) || '全部', s.direction === kind ? 'active' : ''),
  ).join('')
  const tag = s.ledgerTag ? btn('ledger-filter:' + s.direction, esc(s.ledgerTag) + icon('x', 14), 'soft ledger-filter', '取消分类筛选') : ''
  let day = ''
  const items = s.rows.map((item) => {
    const heading = day === item.date ? '' : `<small class="ledger-day">${cn(item.date)}</small>`
    day = item.date
    return heading + row(item, true)
  }).join('')
  const filtered = s.direction || s.ledgerTag
  return `<section class="ledger-list"><div class="section-title"><h2>收支明细</h2><div class="ledger-tabs">${filters}</div></div>
    ${tag}${items || empty('ledger', filtered ? '没有符合筛选条件的账目' : '这个月还没有账目',
      filtered ? btn('ledger-filter:', '查看全部', 'line') : btn('new:expense', '记录第一笔支出', 'soft'))}
    ${pager(more)}</section>`
}

export function ledger(summary, more) {
  const agent = s.local ? `<section class="ledger-agent"><h2>${icon('headset')} 一句话记账</h2>
    <p>试着对助手说「午饭花了25元」或「工资到账8000元」。</p>
    ${btn('ledger-chat', '打开 Agent 对话' + icon('arrow-right', 16), 'soft')}</section>` : ''
  return `${overview(summary)}<div class="ledger-columns">${transactions(more)}<div>${categories(summary)}${agent}</div></div>`
}
