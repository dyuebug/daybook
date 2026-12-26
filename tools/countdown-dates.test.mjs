import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import test from 'node:test'
import {
  calendarCounts,
  describe,
  localDay,
  reminderOn,
  selectEvents,
  shiftDay,
  validDay,
} from '../frontend/pages/countdown/dates.js'

const today = '2026-12-31'
test('六周日历仅投影发生日，月末回退不会污染原始日期', () => {
  const event = { date: '2024-01-31', repeatType: 'monthly' }
  const { rows, metrics } = calendarCounts([event, { ...event, archived: true }], '2027-02-22', '2027-02-28')
  assert.deepEqual(rows, [{ ...event, occurrenceDate: '2027-02-28' }])
  assert.deepEqual(
    metrics.map((m) => [m.date, m.n]),
    [
      ['2027-02-28', 1],
      ['2027-03-31', 1],
    ],
  )
  assert.equal(event.date, '2024-01-31')
})
const next = (date, repeatType, day, repeatInterval) =>
  describe({ date, repeatType, repeatInterval }, day).next

test('本地跨年午夜和夏令时分别按设备日期计算', () => {
  assert.equal(localDay(new Date(2026, 11, 31, 23, 59, 59)), today)
  assert.equal(localDay(new Date(2027, 0, 1)), '2027-01-01')
  const url = new URL('../frontend/pages/countdown/dates.js', import.meta.url)
  for (const [TZ, expected] of [
    ['America/New_York', today],
    ['Asia/Shanghai', '2027-01-01'],
  ]) {
    const output = execFileSync(
      process.execPath,
      [
        '--input-type=module',
        '-e',
        `
      import { localDay, describe } from "${url.href}"
      const day = localDay(new Date('2027-01-01T03:30:00Z'))
      const spring = describe({ date: '2026-03-09' }, localDay(new Date(2026, 2, 7)))
      const fall = describe({ date: '2026-11-02' }, localDay(new Date(2026, 9, 31)))
      console.log(day, spring.days, fall.days)
    `,
      ],
      { env: { ...process.env, TZ }, encoding: 'utf8' },
    )
    assert.equal(output.trim(), expected + ' 2 2')
  }
})

test('同日为零，非零可含起始日，状态与间隔保持自然日', () => {
  const cases = [
    ['2026-12-29', -2, '已经'],
    ['2026-12-30', -1, '昨天'],
    [today, 0, '就是今天'],
    ['2027-01-01', 1, '明天'],
    ['2027-01-02', 2, '还有'],
  ]
  for (const [date, delta, label] of cases) {
    for (const includeStartDay of [false, true]) {
      const result = describe({ date, includeStartDay }, today)
      assert.equal(result.delta, delta)
      assert.equal(result.label, label)
      assert.equal(result.days, Math.abs(delta) + Number(includeStartDay && delta !== 0))
    }
  }
  assert.equal(describe({ date: '2024-01-31' }, '2024-02-29').span, '0 年 1 个月 0 天')
  assert.equal(describe({ date: '2020-02-29' }, '2021-03-01').span, '1 年 0 个月 1 天')
  assert.equal(describe({ date: '2021-03-01' }, '2020-02-29').span, '1 年 0 个月 1 天')
})

test('纯日期校验、历史日期、远期日期与安全边界', () => {
  for (const day of ['2023-02-29', '2024-04-31', '2024-13-01', '1900-02-29', '2026-8-1', '9999-01-01', '']) {
    assert.equal(validDay(day), false, day)
    assert.equal(shiftDay(day, 1), '')
  }
  assert.equal(shiftDay('2000-02-28', 1), '2000-02-29')
  assert.equal(shiftDay('1900-03-01', -1), '1900-02-28')
  assert.equal(shiftDay('1900-01-01', -1), '')
  assert.equal(shiftDay('9998-12-31', 1), '')
  assert.equal(shiftDay(today, 1.5), '')
  assert.equal(shiftDay(today, Number.MAX_SAFE_INTEGER), '')
  const range = describe({ date: '9998-12-31' }, '1900-01-01')
  assert.equal(range.span, '8098 年 11 个月 30 天')
  assert.equal(shiftDay('1900-01-01', range.days), '9998-12-31')
  assert.equal(shiftDay('9998-12-31', -range.days), '1900-01-01')
  assert.equal(next('1999-01-01', 'yearly', '9998-12-31'), '')
  assert.equal(next('9998-12-29', 'weekly', '9998-12-31'), '')
})

test('重复从首次日期锚定，长时间未访问可直达本周期', () => {
  for (const rule of ['weekly', 'monthly', 'yearly', 'interval', 'lunar']) {
    assert.equal(next('2027-01-01', rule, today, 20), '2027-01-01')
    assert.equal(next(today, rule, today, 20), today)
  }
  assert.equal(next('1900-01-01', 'weekly', '2026-12-31'), '2027-01-04')
  assert.equal(next('2026-12-24', 'weekly', today), today)
  assert.equal(next('2026-12-11', 'interval', today, 10), today)
  assert.equal(next('2026-12-11', 'interval', '2027-01-01', 10), '2027-01-10')
  assert.equal(next('2026-12-11', 'interval', today, 0), '')
  for (const d of [29, 30, 31]) {
    const event = Object.freeze({ date: '2020-01-' + d, repeatType: 'monthly' })
    assert.equal(describe(event, '2023-02-01').next, '2023-02-28')
    assert.equal(describe(event, '2024-02-01').next, '2024-02-29')
    assert.equal(describe(event, '2024-03-01').next, '2024-03-' + d)
  }
  assert.equal(next('2023-01-31', 'monthly', '2026-04-30'), '2026-04-30')
  assert.equal(next('2023-01-31', 'monthly', '2027-01-01'), '2027-01-31')
  assert.equal(next('2000-02-29', 'yearly', '2027-02-28'), '2027-02-28')
  assert.equal(next('2000-02-29', 'yearly', '2027-03-01'), '2028-02-29')
  assert.equal(next('2000-02-29', 'yearly', '2100-02-01'), '2100-02-28')
})

test('农历年按普通同名月重复，小月截断，超出表范围不外推', () => {
  assert.equal(next('2024-02-10', 'lunar', '2026-02-17'), '2026-02-17')
  assert.equal(next('2024-02-10', 'lunar', '2026-02-18'), '2027-02-06')
  assert.equal(next('2025-07-25', 'lunar', '2025-07-26'), '2026-07-14')
  assert.equal(next('2024-07-06', 'lunar', '2025-06-26'), '2026-07-14')
  assert.equal(next('2024-04-08', 'lunar', '2025-03-01'), '2025-03-28')
  assert.equal(next('2025-02-27', 'lunar', '2027-02-07'), '2027-03-07')
  assert.equal(next('2025-02-27', 'lunar', '2028-01-01'), '2028-02-24')
  assert.equal(next('2024-12-31', 'lunar', '2035-06-01'), '2035-12-29')
  assert.equal(next('2024-02-10', 'lunar', '2036-01-01'), '')
  assert.equal(next('2023-01-22', 'lunar', today), '')
  const missing = describe({ date: '2024-02-10', repeatType: 'lunar', remind: true }, '2035-12-01')
  assert.equal(missing.days, null)
  assert.equal(missing.delta, null)
  assert.equal(missing.reminderDate, '')
})

test('纪念日按原始日期累计，闰日周年回退后仍锚定 29 日', () => {
  const event = { date: '2024-02-29', eventType: 'anniversary' }
  assert.deepEqual(describe(event, '2025-02-27').milestone, {
    age: null,
    elapsedDays: 364,
    elapsedSpan: '0 年 11 个月 29 天',
    nextDate: '2025-02-28',
    remainingDays: 1,
    ordinal: 1,
  })
  const first = describe(event, '2025-02-28').milestone
  assert.equal(first.ordinal, 1)
  assert.equal(first.remainingDays, 0)
  assert.equal(first.elapsedSpan, '1 年 0 个月 0 天')
  const after = describe({ ...event, eventType: 'birthday' }, '2027-03-01').milestone
  assert.equal(after.age, 3)
  assert.equal(after.ordinal, 4)
  assert.equal(after.nextDate, '2028-02-29')
  assert.equal(describe({ ...event, eventType: 'birthday' }, '2025-02-28').milestone.age, 1)
})

test('农历按实际发生次数计周年，周岁按公历，资料结束后保留已知信息', () => {
  const lunar = { date: '2024-12-31', repeatType: 'lunar', eventType: 'birthday' }
  // 2035 年 1 月仍属农历 2034 年，12 月才到农历 2035 年腊月。
  for (const [day, ordinal] of [
    ['2035-01-09', 10],
    ['2035-12-29', 11],
  ]) {
    const m = describe(lunar, day).milestone
    assert.equal(m.remainingDays, 0)
    assert.equal(m.ordinal, ordinal)
    assert.equal(m.age, 10)
  }
  const missing = describe(lunar, '2036-01-01').milestone
  assert.equal(missing.age, 11)
  assert.equal(missing.remainingDays, null)
  assert.equal(missing.nextDate, '')
  assert.equal(missing.ordinal, null)
})

test('未来日期隐藏累计信息，起始当天显示 0 和下一年的首次周年', () => {
  for (const eventType of ['birthday', 'anniversary']) {
    const event = Object.freeze({ eventType, date: '2024-02-29', repeatType: 'yearly' })
    assert.equal(describe(event, '2023-12-30').milestone, null)
    const now = describe(event, event.date)
    assert.equal(now.days, 0)
    assert.deepEqual(now.milestone, {
      age: eventType === 'birthday' ? 0 : null,
      elapsedDays: 0,
      elapsedSpan: '0 年 0 个月 0 天',
      nextDate: '2025-02-28',
      remainingDays: 365,
      ordinal: 1,
    })
  }
  assert.equal(describe({ eventType: 'normal', date: today }, today).milestone, null)
  assert.equal(describe({ eventType: 'birthday', date: '2025-02-29' }, today).milestone, null)
})

test('年龄与累计天数独立于重复、含起始日和时间进度', () => {
  const birthday = Object.freeze({
    date: '2000-01-01',
    eventType: 'birthday',
    includeStartDay: true,
    startDate: '1999-12-01',
    showProgress: true,
  })
  for (const repeatType of ['none', 'weekly', 'monthly', 'yearly']) {
    const event = { ...birthday, repeatType }
    const before = describe(event, today)
    assert.deepEqual(before.milestone, {
      age: 26,
      elapsedDays: 9861,
      elapsedSpan: '26 年 11 个月 30 天',
      nextDate: '2027-01-01',
      remainingDays: 1,
      ordinal: 27,
    })
    if (repeatType === 'none') assert.equal(before.next, birthday.date)
    if (repeatType === 'yearly') assert.equal(before.days, 2)
    assert.equal(describe(event, '2027-01-01').milestone.age, 27)
    assert.equal(describe(event, '2027-01-02').milestone.remainingDays, 364)
  }
})

test('提前提醒支持长于周期、跨年、闰日、归档和关闭提醒', () => {
  const event = { date: '2026-12-24', repeatType: 'weekly', remind: true, reminderDays: 14 }
  assert.equal(describe(event, today).reminderDate, '2026-12-17')
  assert.equal(reminderOn(event, today), '2027-01-14')
  assert.equal(reminderOn(event, '2027-01-01'), '')
  assert.equal(reminderOn({ ...event, archived: true }, today), '')
  assert.equal(reminderOn({ ...event, remind: false }, today), '')
  assert.equal(reminderOn({ ...event, reminderDays: 0 }, today), today)
  for (const reminderDays of [-7, 3654, 1.5]) {
    assert.equal(reminderOn({ ...event, reminderDays }, today), '')
    assert.equal(describe({ ...event, reminderDays }, today).reminderDate, '')
  }
  assert.equal(reminderOn({ date: '2027-01-03', remind: true, reminderDays: 3 }, today), '2027-01-03')
  const leap = { date: '2000-02-29', repeatType: 'yearly', remind: true, reminderDays: 1 }
  assert.equal(reminderOn(leap, '2027-02-27'), '2027-02-28')
  assert.equal(reminderOn(leap, '2028-02-28'), '2028-02-29')
})

test('进度仅按原始日期计算，限制在 0 到 100，忽略无效周期', () => {
  const event = { date: '2027-01-01', startDate: '2026-01-01', showProgress: true, repeatType: 'yearly' }
  const progress = (day) => describe(event, day).progress
  assert.deepEqual(progress('2026-09-23'), {
    total: 365,
    elapsed: 265,
    remaining: 100,
    percent: 72.6,
    state: '时间进度',
  })
  assert.deepEqual(progress('2025-01-01'), {
    total: 365,
    elapsed: 0,
    remaining: 365,
    percent: 0,
    state: '尚未开始',
  })
  assert.deepEqual(progress('2027-01-02'), {
    total: 365,
    elapsed: 365,
    remaining: 0,
    percent: 100,
    state: '已到期',
  })
  assert.equal(progress(event.date).percent, 100)
  assert.equal(progress(event.startDate).percent, 0)
  for (const startDate of ['', '2027-01-01', '2027-01-02', '2026-02-29']) {
    assert.equal(describe({ ...event, startDate }, today).progress, null)
  }
  assert.equal(describe({ ...event, showProgress: false }, today).progress, null)
})

test('组合筛选与稳定排序，归档默认隐藏，重复按发生日，计数选项不影响顺序', () => {
  const events = Object.freeze([
    { id: 1, title: 'C', date: '2027-04-01', sortOrder: 1, created: 2, eventType: 'travel', categoryId: 1 },
    { id: 2, title: 'B', date: '2026-12-30', sortOrder: 2, created: 4, includeStartDay: true },
    { id: 3, title: 'A', date: '2025-12-31', sortOrder: 3, created: 1, repeatType: 'yearly', categoryId: 1 },
    {
      id: 4,
      title: 'D',
      date: '2027-01-02',
      sortOrder: 0,
      created: 3,
      body: '🚅 To Shanghai',
      eventType: 'travel',
      categoryId: 1,
    },
    { id: 5, title: 'E', date: '2020-01-01', pinned: true },
    { id: 6, title: 'F', date: today, archived: true, pinned: true },
  ])
  const ids = (filters) => selectEvents(events, filters, today).map((e) => e.id)
  assert.deepEqual(ids(), [5, 3, 4, 1, 2])
  assert.deepEqual(ids({ sort: 'nearest' }), [5, 3, 2, 4, 1])
  assert.deepEqual(ids({ sort: 'date' }), [5, 2, 3, 4, 1])
  assert.deepEqual(ids({ sort: 'manual' }), [5, 4, 1, 2, 3])
  assert.deepEqual(ids({ sort: 'name' }), [5, 3, 2, 1, 4])
  assert.deepEqual(ids({ sort: 'created' }), [5, 2, 4, 1, 3])
  assert.deepEqual(ids({ status: 'future', categoryId: '1', eventType: 'travel', q: ' shanghai ' }), [4])
  assert.deepEqual(ids({ status: 'future', categoryId: '1', eventType: 'travel', q: 'c' }), [1])
  assert.deepEqual(ids({ status: 'pinned' }), [5])
  assert.deepEqual(ids({ status: 'archived' }), [6])
  assert.deepEqual(ids({ status: 'today' }), [3])
  assert.deepEqual(ids({ status: 'past', categoryId: 0 }), [5, 2])
  assert.deepEqual(ids({ status: 'future', categoryId: 0 }), [])
  assert.deepEqual(
    selectEvents(
      [
        { id: 2, date: today },
        { id: 1, date: today },
      ],
      {},
      today,
    ).map((e) => e.id),
    [1, 2],
  )
})
