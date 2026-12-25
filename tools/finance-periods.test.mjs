import { test } from 'node:test'
import assert from 'node:assert/strict'
import { adjacent, cents, decimal, percent, period, priorYear } from '../frontend/pages/ledger/periods.js'

test('账期按月末结算，并在下一月恢复31日锚点', () => {
  assert.deepEqual(period('2025-02-10', 'month', 31), { from: '2025-01-31', to: '2025-02-27' })
  assert.deepEqual(adjacent(period('2025-02-10', 'month', 31), 'month', 1, 31), {
    from: '2025-02-28',
    to: '2025-03-30',
  })
  assert.deepEqual(adjacent(period('2024-02-10', 'month', 31), 'month', 1, 31), {
    from: '2024-02-29',
    to: '2024-03-30',
  })
  assert.deepEqual(period('2026-12-25', 'quarter'), { from: '2026-10-01', to: '2026-12-31' })
  assert.deepEqual(period('2026-12-25', 'year'), { from: '2026-01-01', to: '2026-12-31' })
})
test('账期支持周起始、周期切换和自定义区间', () => {
  assert.deepEqual(period('2026-12-25', 'week', 1, 7), { from: '2026-12-20', to: '2026-12-26' })
  const range = { from: '2026-12-20', to: '2026-12-26' }
  assert.deepEqual(adjacent(range, 'custom', -1), { from: '2026-12-13', to: '2026-12-19' })
})
test('金额使用整数分并覆盖退款负数及精确比例', () => {
  assert.equal(cents('99999999999.99'), 9999999999999n)
  assert.equal(cents('-0.01'), -1n)
  assert.equal(decimal(-1n), '-0.01')
  assert.equal(percent(-10n, 30n), '−33.3%')
  assert.equal(percent(1n, 0n), '—')
})

test('月度同比保留二月完整账期和自定义账期月末锚点', () => {
  assert.deepEqual(priorYear(period('2025-02-01', 'month'), 'month'), {
    from: '2024-02-01',
    to: '2024-02-29',
  })
  assert.deepEqual(priorYear(period('2025-02-28', 'month', 31), 'month', 31), {
    from: '2024-02-29',
    to: '2024-03-30',
  })
})
