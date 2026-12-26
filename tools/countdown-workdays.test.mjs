import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import test from 'node:test'
import { countWorkdays, defaultCalendar } from '../frontend/pages/countdown/workdays.js'
import { describe, reminderOn, selectEvents } from '../frontend/pages/countdown/dates.js'
import { specialDates } from '../frontend/pages/countdown/milestones.js'

test('只改变主数字，周末的零工作日仍属于未来，包含起始日时只加符合条件的一天', () => {
  const friday = '2026-01-02'
  const event = { date: '2026-01-04', counting: { mode: 'workday' }, title: '出发' }
  const [future] = selectEvents([event], { status: 'future' }, friday)
  assert.equal(future.days, 0)
  assert.equal(future.naturalDays, 2)
  assert.equal(future.delta, 2)
  assert.equal(selectEvents([event], { status: 'today' }, friday).length, 0)
  const inclusive = { ...event, includeStartDay: true }
  assert.equal(describe(inclusive, friday).days, 1)
  assert.equal(describe(inclusive, '2026-01-03').days, 0)
  assert.equal(describe(inclusive, event.date).days, 0)
  assert.equal(describe(inclusive, '2026-01-05').days, 1)
  const calendar = { weekdays: [1], restDays: [], workDays: ['2026-01-04'] }
  const [row] = selectEvents([event], {}, friday, calendar)
  assert.equal(row.days, 1)
  const natural = describe({ ...event, counting: undefined }, friday, calendar)
  assert.equal(natural.days, 2)
  assert.equal(natural.workDays, 1)
})

test('重复与年龄、周年、进度、里程碑、提醒始终依据自然日期', () => {
  const today = '2026-01-02'
  const birthday = {
    date: '2000-01-04',
    eventType: 'birthday',
    repeatType: 'yearly',
    remind: true,
    reminderDays: 2,
  }
  const counting = { mode: 'custom', weekdays: [3] }
  const custom = { ...birthday, counting }
  const before = describe(birthday, today)
  const result = describe(custom, today)
  assert.equal(result.next, '2026-01-04')
  assert.equal(result.days, 0)
  assert.equal(result.milestone.age, 25)
  assert.equal(result.milestone.remainingDays, 2)
  assert.deepEqual(result.milestone, before.milestone)
  assert.deepEqual(specialDates(custom, today), specialDates(birthday, today))
  assert.equal(reminderOn(custom, today), result.next)
  assert.equal(result.reminderDate, today)
  const goal = { date: '2026-01-04', startDate: '2025-12-31', showProgress: true, counting }
  assert.equal(describe(goal, today).progress.percent, 50)
  assert.equal(describe({ ...goal, repeatType: 'weekly' }, '2026-01-05').days, 1)
})

test('默认周一至周五，周末目标可剩 0 个工作日，未设置的假期不自动扣除', () => {
  assert.deepEqual(defaultCalendar, { weekdays: [1, 2, 3, 4, 5], restDays: [], workDays: [] })
  assert.equal(countWorkdays('2025-12-31', '2026-01-01'), 1)
  assert.equal(countWorkdays('2026-01-02', '2026-01-04'), 0)
  assert.equal(countWorkdays('2026-01-02', '2026-01-04', true), 1)
  assert.equal(countWorkdays('2026-01-03', '2026-01-05', true), 1)
  assert.equal(countWorkdays('2026-01-05', '2026-01-02'), 1)
  assert.equal(countWorkdays('2026-01-05', '2026-01-02', true), 2)
  assert.equal(countWorkdays('2026-01-05', '2026-01-05', true), 0)
})

test('手动休息和补班覆盖任意星期规则，同状态不重复计数，起止日遵从区间选择', () => {
  const calendar = {
    restDays: ['2026-01-05', '2026-01-04', '2026-01-01'],
    workDays: ['2026-01-06', '2026-01-03', '2026-01-02'],
  }
  const count = (week, include = false) => countWorkdays('2026-01-02', '2026-01-05', include, week, calendar)
  assert.equal(count(defaultCalendar.weekdays), 1)
  assert.equal(count(defaultCalendar.weekdays, true), 2)
  assert.equal(count([6, 7]), 1)
  assert.equal(count([6, 7], true), 2)
  assert.equal(count([2]), 1)
  // 手动修改例外后，同一对象也应立即按最新规则计算。
  calendar.restDays.pop()
  calendar.restDays.shift()
  assert.equal(count(defaultCalendar.weekdays), 2)
})

test('闰日、跨年和跨度超过八千年的完整区间', () => {
  assert.equal(countWorkdays('2024-02-28', '2024-03-01'), 2)
  assert.equal(countWorkdays('2024-02-28', '2024-03-01', false, [4]), 1)
  assert.equal(countWorkdays('2025-12-31', '2026-01-07'), 5)
  assert.equal(countWorkdays('1900-01-01', '9998-12-31'), 2112928)
  assert.equal(countWorkdays('9998-12-31', '1900-01-01', true), 2112929)
})

// 独立按 UTC 零点逐日遍历短区间，验证整周算法及余数在每个星期位置上的表现。
function bruteForce(start, end, include, weekdays, calendar) {
  if (start === end) return 0
  let count = 0
  const cursor = new Date(start)
  if (!include) cursor.setUTCDate(cursor.getUTCDate() + 1)
  while (cursor <= Date.parse(end)) {
    const day = cursor.toISOString().slice(0, 10)
    const normal = weekdays.includes(cursor.getUTCDay() || 7)
    if (calendar.workDays.includes(day) || (normal && !calendar.restDays.includes(day))) count++
    cursor.setUTCDate(cursor.getUTCDate() + 1)
  }
  return count
}

test('127 种星期组合与逐日算法一致，涵盖全部起始星期及余数', () => {
  const calendar = { restDays: ['2024-02-29', '2024-03-04'], workDays: ['2024-03-02', '2024-03-06'] }
  const day = (i) => new Date(Date.UTC(2024, 1, 25 + i)).toISOString().slice(0, 10)
  for (let mask = 1; mask < 128; mask++) {
    const week = [1, 2, 3, 4, 5, 6, 7].filter((_, i) => mask & (1 << i))
    for (let i = 0; i < 7; i++) {
      for (let length = 0; length < 15; length++) {
        const start = day(i)
        const end = day(i + length)
        for (const include of [false, true]) {
          const expected = bruteForce(start, end, include, week, calendar)
          assert.equal(countWorkdays(start, end, include, week, calendar), expected)
          assert.equal(countWorkdays(end, start, include, week, calendar), expected)
        }
      }
    }
  }
})

test('跨夏令时按日历星期计算，设备时区不改变已经确定的区间', () => {
  const url = new URL('../frontend/pages/countdown/workdays.js', import.meta.url)
  const script = `
    import { countWorkdays } from "${url.href}"
    console.log(countWorkdays('2026-03-06', '2026-03-09'), countWorkdays('2026-10-30', '2026-11-02', false, [7]))
  `
  for (const TZ of ['America/New_York', 'Asia/Shanghai', 'Pacific/Kiritimati']) {
    const result = execFileSync(process.execPath, ['--input-type=module', '-e', script], {
      env: { ...process.env, TZ },
      encoding: 'utf8',
    })
    assert.equal(result.trim(), '1 1', TZ)
  }
})
