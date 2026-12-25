import { test } from 'node:test'
import assert from 'node:assert/strict'
import { distribution, netChange, series, summary } from '../frontend/pages/ledger/reports.js'
import { bars, heatmap, ring } from '../frontend/pages/ledger/charts.js'

const range = { from: '2024-02-01', to: '2024-02-29' }
const categories = [
  { id: 1, name: '餐饮' },
  { id: 2, name: '午餐', parentId: 1 },
  { id: 3, name: '购物' },
  { id: 4, name: '工资' },
]
const tx = (day, type, amount, entries, extra = {}) => ({
  type,
  amount,
  date: '2024-02-' + String(day).padStart(2, '0'),
  includeInStats: true,
  entries: entries.map(([accountId, delta]) => ({ accountId, delta })),
  ...extra,
})
const account = (id, openingBalance, balance, nature = 'asset') => ({
  id,
  nature,
  openingBalance,
  balance,
  openingDate: '2024-01-01',
  includeInAssets: true,
})
test('指定六笔流水按原分类冲减退款，转账和信用卡还款不重复记支出', () => {
  const items = [
    tx(1, 'income', '5000', [[1, '5000']], { categoryId: 4 }),
    tx(2, 'expense', '100', [[2, '-100']], { categoryId: 2 }),
    tx(3, 'transfer', '1000', [
      [1, '-1000'],
      [2, '1000'],
    ]),
    tx(4, 'expense', '300', [[3, '-300']], { categoryId: 3 }),
    tx(5, 'transfer', '200', [
      [1, '-200'],
      [3, '200'],
    ]),
    tx(6, 'refund', '20', [[2, '20']], { categoryId: 2 }),
  ]
  const accounts = [
    account(1, '10000', '13800'),
    account(2, '500', '1420'),
    account(3, '0', '-100', 'liability'),
  ]
  const data = summary(items, categories, range)
  const report = { items, accounts, net: '15120', assets: '15220', liabilities: '100' }
  assert.deepEqual(
    [data.income, data.expense, data.balance, data.gross, data.count, data.average],
    [500000n, 38000n, 462000n, 40000n, 2, 20000n],
  )
  assert.deepEqual(
    data.groups.expense.map((g) => [g.name, g.amount]),
    [
      ['购物', 30000n],
      ['餐饮', 8000n],
    ],
  )
  assert.equal(netChange(report, range.from, range.to), 462000n)
  assert.deepEqual(
    distribution(report, range.to).map((a) => a.amount),
    [1380000n, 142000n],
  )
  const daily = series(data, range, 'day', report)
  assert.equal(daily.length, 29)
  assert.deepEqual(
    daily.slice(0, 6).map((b) => b.net),
    [1550000n, 1540000n, 1540000n, 1510000n, 1510000n, 1512000n],
  )
  assert.equal(daily[28].net, 1512000n)
})
test('借贷本金和归还互抵，手续费、利息独立计入收支，停用统计的支出只改变资产', () => {
  const items = [
    tx(1, 'borrow', '99.99', [[1, '99.99']]),
    tx(2, 'lend', '49.99', [[1, '-49.99']]),
    tx(3, 'repay', '50', [[1, '-50.11']], { interest: '0.11', includeInStats: false }),
    tx(4, 'collect', '20', [[1, '20.13']], { interest: '0.13', includeInStats: false }),
    tx(
      5,
      'transfer',
      '5',
      [
        [1, '-5.05'],
        [2, '5'],
      ],
      { fee: '0.05', includeInStats: false },
    ),
    tx(7, 'expense', '1', [[2, '-1']], { includeInStats: false }),
    tx(9, 'expense', '500', [[1, '-500']], { deleted: true }),
  ]
  const data = summary(items, categories, range)
  assert.deepEqual([data.income, data.expense, data.balance, data.count], [13n, 16n, -3n, 2])
  const report = { items, accounts: [account(1, '0', '14.97'), account(2, '0', '4')], assets: '48.96' }
  assert.equal(netChange(report, range.from, range.to), -103n)
  assert.equal(distribution(report, range.to).find((x) => x.name === '应收款').amount, 2999n)
})
test('跨月退款只影响退款当月，环图不显示负数扇区，热力图标记净退款', () => {
  const items = [tx(29, 'refund', '9.99', [[1, '9.99']], { categoryId: 2 })]
  const data = summary(items, categories, range)
  assert.equal(data.expense, -999n)
  assert.equal(data.count, 0)
  assert.equal(data.average, null)
  const chart = ring(data.groups.expense, {}, () => '', '支出')
  assert.match(chart, /净退款/)
  assert.doesNotMatch(chart, /<circle/)
  assert.match(
    heatmap(data, range, { weekStart: 7 }, () => ''),
    /fa-shade-refund/,
  )
  assert.equal(summary(items, categories, { from: '2024-03-01', to: '2024-03-31' }).expense, 0n)
})
test('按月聚合跨闰日与跨年，净资产包括期初负债，长时段限制柱数', () => {
  const items = [
    tx(29, 'expense', '8.88', [[1, '-8.88']], { source: 'schedule' }),
    { ...tx(15, 'income', '5.20', [[1, '5.20']]), date: '2024-03-15' },
  ]
  const accounts = [
    account(1, '10', '6.32'),
    { ...account(2, '3', '-3', 'liability'), openingDate: '2024-02-14' },
  ]
  const report = { items, accounts, net: '3.32' }
  const year = { from: '2023-12-15', to: '2024-11-14' }
  const stats = summary(items, categories, year)
  const monthly = series(stats, year, 'month', report)
  assert.equal(monthly.length, 12)
  assert.equal(stats.fixed, 888n)
  assert.equal(monthly[2].to, '2024-02-29')
  assert.deepEqual(
    monthly.slice(0, 4).map((b) => b.net),
    [0n, 1000n, -188n, 332n],
  )
  const huge = series(stats, { from: '1900-01-01', to: '9998-12-31' }, 'month')
  assert.ok(huge.length <= 31)
  assert.equal(
    huge.reduce((n, b) => n + b.balance, 0n),
    -368n,
  )
})
test('图表对标题转义，并列柱不重叠', () => {
  const chart = ring([{ name: '<意外>"', amount: 3210n, color: 'red"' }], {}, () => 'safe', '支出')
  assert.doesNotMatch(chart, /<意外>|red"/)
  const graph = bars(
    [{ ...range, label: '02', income: 500n, expense: 200n }],
    ['income', 'expense'],
    {},
    () => 'safe',
  )
  assert.match(graph, /left:5%/)
  assert.match(graph, /left:50%/)
})
