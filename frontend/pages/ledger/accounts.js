import { show, modal } from '../../app/dialog.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { dialog, field, check } from '../../shared/forms.js'
import { byId, finance, iconField, requestId, select, symbol } from './api.js'
import { cents } from './periods.js'
import { bars, ring } from './charts.js'
import { distribution, series } from './reports.js'

const kinds = {
  cash: '现金',
  bank: '银行储蓄卡',
  wechat: '微信零钱',
  alipay: '支付宝',
  saving: '储蓄账户',
  investment: '投资理财',
  other: '其他资产',
  credit: '信用卡',
  huabei: '花呗',
  baitiao: '白条',
  loan: '贷款',
  liability: '其他负债',
  history: '历史未分配',
}
const liability = (kind) => ['credit', 'huabei', 'baitiao', 'loan', 'liability'].includes(kind)
const credit = (kind) => ['credit', 'huabei', 'baitiao'].includes(kind)
let focus
function accountForm(ctx, item = {}) {
  const kind = item.kind || 'cash'
  const content =
    field('name', '账户名称', item.name, 'text', 'required autofocus maxlength="50"') +
    select(
      'kind',
      '账户类型',
      kind,
      Object.entries(kinds).filter(([k]) => k !== 'history'),
    ) +
    '<div class="pair">' +
    field('openingBalance', '期初余额（元）', item.openingBalance || '0', 'text', 'inputmode="decimal" required') +
    field('openingDate', '期初日期', item.openingDate || ctx.today, 'date', 'required') +
    '</div>' +
    '<div id="credit-fields">' +
    field('creditLimit', '信用额度（元）', item.creditLimit || '0', 'text', 'inputmode="decimal"') +
    '<div class="pair">' +
    field('billingDay', '账单日', item.billingDay || '', 'number', 'min="1" max="31"') +
    field('repaymentDay', '还款日', item.repaymentDay || '', 'number', 'min="1" max="31"') +
    '</div></div>' +
    iconField(item) +
    field('sortOrder', '排序', item.sortOrder || 0, 'number', 'required') +
    field('note', '备注', item.note, 'text', 'maxlength="160"') +
    check('includeInAssets', '计入资产或负债', item.includeInAssets !== false) +
    (item.id ? check('archived', '归档账户（保留历史流水）', item.archived) : '')
  show(dialog(item.id ? '编辑账户' : '新增账户', content, 'accounts-account'), () => {
    const form = modal.querySelector('form')
    form.dataset.id = item.id || 0
    changed(form)
  })
}
export function changed(form) {
  const kind = form.elements.kind.value
  form.elements.openingBalance.closest('label').firstChild.textContent = liability(kind)
    ? '期初欠款（元）'
    : '期初余额（元）'
  form.querySelector('#credit-fields').hidden = !credit(kind)
}

function card(a, ctx, fund) {
  const debt = a.nature === 'liability',
    bal = cents(a.balance),
    limit = cents(a.creditLimit || '0'),
    used = bal < 0n ? -bal : 0n
  const { settings } = ctx.base
  const special = [
    a.id === settings.defaultAccountId ? '默认支出' : '',
    a.id === settings.incomeAccountId ? '默认收入' : '',
    a.archived ? '已归档' : '',
  ].filter(Boolean)
  const desc = [kinds[a.kind], a.includeInAssets ? '计入净资产' : '不计入净资产', ...special].join(' · ')
  const line = credit(a.kind)
    ? '<small>额度 ' +
      ctx.money(limit) +
      ' · 已用 ' +
      ctx.money(used) +
      ' · 可用 ' +
      ctx.money(limit - used) +
      '</small>' +
      '<small>待还 ' +
      ctx.money(used) +
      ' · 账单日 ' +
      (a.billingDay || '未设') +
      ' · 还款日 ' +
      (a.repaymentDay || '未设') +
      '</small>'
    : ''
  const edit =
    a.kind === 'history' ? '' : btn('accounts:edit:' + a.id, icon('square-pen', 16), 'plain', '编辑账户')
  const tools =
    a.archived || a.kind === 'history'
      ? ''
      : btn('accounts:adjust:' + a.id, a.kind === 'investment' ? '更新估值' : '余额校准', 'line') +
        btn('accounts:transfer:' + a.id, debt ? '还款' : '转账', 'line')
  return (
    '<article class="fp-panel ledger-account"><div class="section-title">' +
    symbol(a) +
    '<h2>' +
    esc(a.name) +
    '</h2>' +
    edit +
    '</div>' +
    '<small>' +
    desc +
    '</small><strong class="account-balance">' +
    ctx.money(bal) +
    '</strong>' +
    line +
    (fund && cents(fund.reserved) > 0n
      ? '<small>储蓄已分配 ' + ctx.money(fund.reserved) + ' · 可用 ' + ctx.money(fund.available) + '</small>'
      : '') +
    '<small>' +
    esc(a.note) +
    '</small><div class="fp-tools">' +
    btn('accounts:filter:' + a.id, '流水', 'soft') +
    btn('accounts:trend:' + a.id, '趋势', 'soft') +
    tools +
    '</div></article>'
  )
}

export async function view(ctx) {
  const { base, from, to, money } = ctx
  const all = [...base.accounts].sort(
    (a, b) => a.archived - b.archived || a.sortOrder - b.sortOrder || a.id - b.id,
  )
  const [report, savings] = await Promise.all([
    finance('report?' + new URLSearchParams({ from, to })),
    ctx.privacy ? { funds: [] } : finance('savings'),
  ])
  const funds = new Map(savings.funds.map((f) => [f.accountId, f]))
  const selected =
    byId(report.accounts, focus) || byId(report.accounts, base.settings.defaultAccountId) || report.accounts[0]
  const end = cents(selected.balance)
  const change = {
    ...report,
    accounts: [{ ...selected, includeInAssets: true }],
    net: selected.balance,
    items: report.items.map((item) => ({ date: item.date, entries: item.entries })),
  }
  const trend = series({ days: new Map() }, ctx, 'day', change)
  const title =
    '<div class="section-title"><h2>账户与资产</h2>' + btn('accounts:new', '新增账户', 'primary') + '</div>'
  const graphs = ctx.privacy
    ? ''
    : '<div class="book-columns"><section id="account-trend"><h2>' +
      esc(selected.name) +
      ' · 余额趋势</h2><small>期末 ' +
      money(end) +
      '</small>' +
      bars(trend, ['net'], base.settings, (b) => 'accounts:date:' + selected.id + ':' + b.from, '余额') +
      '</section>' +
      '<section><h2>资产占比</h2>' +
      ring(
        distribution(report, to),
        base.settings,
        (i) => (i.id ? 'accounts:filter:' + i.id : 'book:loans'),
        '总资产',
      ) +
      '</section></div>'
  return (
    '<section>' +
    title +
    '<small>截至 ' +
    to +
    ' · 含应收、应付</small><div class="account-totals">' +
    [
      ['总资产', report.assets],
      ['总负债', report.liabilities],
      ['净资产', report.net],
    ]
      .map(([k, v]) => '<div><small>' + k + '</small><strong>' + money(v) + '</strong></div>')
      .join('') +
    '</div></section>' +
    graphs +
    '<section><div class="section-title"><h2>当前余额</h2>' +
    btn('book:settings', '默认账户设置', 'line') +
    '</div>' +
    '<small>欠款显示为负数。归档后保留流水和资产统计设置。</small><div class="fp-grid">' +
    all.map((a) => card(a, ctx, funds.get(a.id))).join('') +
    '</div></section>'
  )
}
export async function action(act, ctx) {
  const [cmd, arg, day] = act.split(':')
  if (cmd === 'new') return accountForm(ctx)
  const a = byId(ctx.base.accounts, arg)
  if (!a) throw new Error('账户不存在')
  if (cmd === 'edit') return accountForm(ctx, a)
  if (cmd === 'filter') return ctx.filter({ accountId: a.id })
  if (cmd === 'date') return ctx.filter({ accountId: a.id, from: day, to: day })
  if (cmd === 'trend') {
    focus = a.id
    await ctx.render()
    document.getElementById('account-trend')?.scrollIntoView({ block: 'center' })
  }
  if (cmd === 'transfer')
    return ctx.openEditor({
      type: 'transfer',
      ...(a.nature === 'liability' ? { toAccountId: a.id } : { accountId: a.id }),
    })
  if (cmd === 'adjust') {
    const content =
      field(
        'amount',
        '校准后的余额（欠款请填负数）',
        a.balance,
        'text',
        'inputmode="decimal" required autofocus',
      ) +
      field('date', '日期', ctx.today, 'date', 'required') +
      field('note', '备注', '余额校准', 'text', 'maxlength="160"') +
      '<small>生成一笔可追溯的余额调整，不计入收支和预算。</small>'
    show(dialog('余额校准 · ' + esc(a.name), content, 'accounts-adjust'), () => {
      const form = modal.querySelector('form')
      form.dataset.accountId = a.id
      form.dataset.request = requestId()
    })
  }
}
export async function submit(form, ctx) {
  const v = Object.fromEntries(new FormData(form))
  if (form.id === 'accounts-adjust') {
    cents(v.amount)
    await finance('account/adjust', {
      accountId: +form.dataset.accountId,
      amount: v.amount,
      date: v.date,
      note: v.note,
      requestId: form.dataset.request,
    })
    return ctx.saved('余额校准已记录')
  }
  const id = +form.dataset.id
  const before = byId(ctx.base.accounts, id)
  const payload = {
    ...v,
    id,
    includeInAssets: !!v.includeInAssets,
    archived: !!v.archived,
    sortOrder: +v.sortOrder,
    creditLimit: credit(v.kind) ? v.creditLimit : '0',
    billingDay: credit(v.kind) ? +v.billingDay : 0,
    repaymentDay: credit(v.kind) ? +v.repaymentDay : 0,
  }
  if (
    before &&
    (before.archived !== payload.archived ||
      cents(before.openingBalance) !== cents(payload.openingBalance) ||
      before.openingDate !== payload.openingDate) &&
    !confirm('修改归档状态或期初数据会影响账户可用性或历史余额，确认继续？')
  )
    return
  await finance('account/save', payload)
  return ctx.saved('账户已保存')
}
