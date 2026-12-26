import assert from 'node:assert/strict'
import test from 'node:test'
import {
  customDays,
  defaultMilestones,
  specialDates,
  todayReminders,
} from '../frontend/pages/countdown/milestones.js'

const event = (date, options = {}) => ({
  date,
  milestones: { ...defaultMilestones, ...options },
})

test('同一原日的第 N 天与已满 N 天相差一个自然日，独立于进度起始日及重复规则', () => {
  for (const mode of ['ordinal', 'elapsed']) {
    const e = {
      ...event('2024-01-01', { mode, days: [100], annual: false }),
      startDate: '2020-01-01',
      repeatType: 'weekly',
      includeStartDay: true,
    }
    const target = mode === 'ordinal' ? '2024-04-09' : '2024-04-10'
    const label = mode === 'ordinal' ? '第 100 天' : '已满 100 天'
    assert.deepEqual(specialDates(e, '2024-04-08'), {
      reached: null,
      upcoming: { date: target, labels: [label], days: mode === 'ordinal' ? 1 : 2 },
    })
    assert.deepEqual(specialDates(e, target), {
      reached: { date: target, labels: [label], days: 0 },
      upcoming: null,
    })
  }
})

test('未来起点没有已达成项目，第 1 天是原始日，第 1 周年需满一年', () => {
  const e = event('2025-05-01', { mode: 'ordinal', days: [1] })
  const before = specialDates(e, '2025-04-30')
  assert.equal(before.reached, null)
  assert.equal(before.upcoming.date, e.date)
  const now = specialDates(e, e.date)
  assert.equal(now.reached.days, 0)
  assert.equal(now.upcoming.date, '2026-05-01')
  assert.deepEqual(now.upcoming.labels, ['第 1 周年'])
})

test('默认仅合并同日节点，闰年不把 365 天当作周年', () => {
  const leap = specialDates({ date: '2024-01-01' }, '2024-12-31')
  assert.deepEqual(leap.reached.labels, ['已满 365 天'])
  assert.equal(leap.upcoming.days, 1)
  assert.deepEqual(leap.upcoming.labels, ['第 1 周年'])
  const merged = specialDates({ date: '2024-02-29' }, '2025-02-28')
  assert.deepEqual(merged.reached.labels, ['已满 365 天', '第 1 周年'])
  const next = specialDates(event('2024-02-29', { days: [] }), '2028-02-28')
  assert.equal(next.reached.date, '2027-02-28')
  assert.equal(next.upcoming.date, '2028-02-29')
  assert.deepEqual(next.upcoming.labels, ['第 4 周年'])
})

test('超长跨度、移除最后一个节点、停用及无效日期均有安全的空状态', () => {
  const empty = { reached: null, upcoming: null }
  const far = specialDates({ date: '1900-01-01' }, '9998-12-31')
  assert.deepEqual(far.reached.labels, ['第 8098 周年'])
  assert.equal(far.upcoming, null)
  assert.deepEqual(specialDates({ date: '9998-12-31' }, '9998-12-31'), empty)
  assert.deepEqual(specialDates({ date: '2023-02-29' }, '2024-03-01'), empty)
  assert.deepEqual(specialDates(event('2022-02-28', { enabled: false }), '2026-02-28'), empty)
})

test('未知计数模式与后端一致，不生成周年和当天提醒，缺省模式仍按已满天数计算', () => {
  const today = '2025-02-28'
  const e = event('2024-02-29', { mode: 'unknown', days: [365], remind: true })
  assert.deepEqual(specialDates(e, today), { reached: null, upcoming: null })
  assert.deepEqual(todayReminders([e], today), [])
  delete e.milestones.mode
  assert.deepEqual(specialDates(e, today).reached.labels, ['已满 365 天', '第 1 周年'])
})

test('自定义天数兼容中文标点、空格，拦截非正整数和范围外输入', () => {
  assert.deepEqual(customDays('88，666 888、1314; 520, 12345'), [88, 666, 888, 1314, 520, 12345])
  assert.deepEqual(customDays(''), [])
  for (const input of ['1.5', '-1', '0', '1e2', '3000001', '0x10', '一百'])
    assert.throws(() => customDays(input))
})

test('独立提醒同分钟合并，不同分钟分别提示，暂停或归档后停止', () => {
  const d = '2026-01-01'
  const e = {
    ...event('2025-01-01', { remind: true }),
    id: 1,
    title: '相遇',
    repeatType: 'yearly',
    remind: true,
    time: '09:00',
  }
  const alerts = (options, enabled = true) => todayReminders([{ ...e, ...options }], d, enabled)
  assert.deepEqual(
    alerts({}).map((r) => r.title),
    ['相遇 · 就是今天 · 已满 365 天 · 第 1 周年'],
  )
  assert.deepEqual(
    alerts({ time: '08:30' }).map((r) => r.time),
    ['08:30', '09:00'],
  )
  assert.equal(alerts({ remind: false })[0].time, '09:00')
  assert.equal(alerts({}, false)[0].title, '相遇')
  assert.equal(alerts({ remind: false }, false).length, 0)
  assert.equal(alerts({ archived: true }).length, 0)
  assert.equal(todayReminders([e], '2026-01-02').length, 0)
})
