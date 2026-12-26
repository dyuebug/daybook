import assert from 'node:assert/strict'
import test from 'node:test'
import { add, diff } from '../frontend/shared/dates.js'
import { describe } from '../frontend/pages/countdown/dates.js'
import { timeGrid } from '../frontend/pages/countdown/time-grid.js'

function verify(start, target, today) {
  const grid = timeGrid(start, target, today)
  const { progress, cells } = grid
  assert.ok(cells.length > 0 && cells.length <= 366)
  assert.equal(progress.total, diff(target, start))
  assert.equal(progress.elapsed + progress.remaining, progress.total)
  assert.equal(cells.filter((c) => c.state === 'today').length, Number(start <= today && today < target))
  let next = start
  for (const cell of cells) {
    assert.equal(cell.start, next)
    assert.ok(cell.start <= cell.end && cell.end < target)
    assert.equal(cell.state, today < cell.start ? 'future' : today > cell.end ? 'past' : 'today')
    next = add(cell.end, 1)
  }
  assert.equal(next, target)
  return grid
}

test('空日期、无效日期、起始日不早于目标日时不生成格子', () => {
  const day = '2026-03-01'
  for (const bad of ['', '2026-02-29', '1899-12-31', '9999-01-01']) {
    assert.equal(timeGrid(bad, day, day), null)
    assert.equal(timeGrid(day, bad, day), null)
    assert.equal(timeGrid(day, '2026-03-02', bad), null)
  }
  assert.equal(timeGrid(day, day, day), null)
  assert.equal(timeGrid(day, '2026-02-28', day), null)
})

test('单日周期在开始前、起始日和到期时分别显示未来、今天和过去', () => {
  for (const [today, state, percent] of [
    ['2025-12-30', 'future', 0],
    ['2025-12-31', 'today', 0],
    ['2026-01-01', 'past', 100],
    ['2026-01-02', 'past', 100],
  ]) {
    const { progress, cells } = verify('2025-12-31', '2026-01-01', today)
    assert.equal(progress.percent, percent)
    assert.deepEqual(cells, [{ start: '2025-12-31', end: '2025-12-31', state }])
  }
})

test('平年和闰年均逐日显示，统计与原时间进度一致，忽略工作日和含起始日设置', () => {
  const event = {
    date: '2027-01-01',
    startDate: '2026-01-01',
    showProgress: true,
    includeStartDay: true,
    counting: { mode: 'custom', weekdays: [1] },
    repeatType: 'yearly',
  }
  const today = '2026-09-23'
  const grid = verify(event.startDate, event.date, today)
  assert.equal(grid.cells.length, 365)
  assert.equal(grid.cells.filter((c) => c.state === 'past').length, 265)
  assert.equal(grid.progress.remaining, 100)
  assert.equal(grid.progress.percent, 72.6)
  assert.deepEqual(grid.progress, describe(event, today).progress)
  const leap = verify('2024-01-01', '2025-01-01', '2024-02-29')
  assert.equal(leap.unit, 'day')
  assert.equal(leap.step, 1)
  assert.equal(leap.cells.length, 366)
  assert.deepEqual(leap.cells[59], { start: '2024-02-29', end: '2024-02-29', state: 'today' })
})

test('长周期仅在真正到期时显示 100%，开始后不舍入为 0%', () => {
  for (const [start, target] of [
    ['2020-01-01', '2030-01-01'],
    ['1900-01-01', '9998-12-31'],
  ]) {
    const event = { startDate: start, date: target, showProgress: true }
    for (const today of [add(start, 1), add(target, -1)]) {
      const { progress } = verify(start, target, today)
      assert.ok(progress.percent > 0 && progress.percent < 100)
      assert.deepEqual(progress, describe(event, today).progress)
    }
    assert.equal(verify(start, target, start).progress.percent, 0)
    const due = verify(start, target, target).progress
    assert.equal(due.percent, 100)
    assert.equal(due.state, '已到期')
  }
})

test('超过 366 天从起始日按七天聚合，最后不足一周时截断', () => {
  const start = '2024-02-29'
  const week = verify(start, add(start, 367), '2024-03-06')
  assert.equal(week.unit, 'week')
  assert.equal(week.step, 1)
  assert.equal(week.cells.length, 53)
  assert.deepEqual(week.cells[0], { start, end: '2024-03-06', state: 'today' })
  assert.equal(week.progress.elapsed, 6)
  assert.equal(diff(week.cells.at(-1).end, week.cells.at(-1).start), 2)
  const full = verify(start, add(start, 366 * 7), '2024-03-07')
  assert.equal(full.cells.length, 366)
  assert.equal(full.cells[1].state, 'today')
  assert.equal(verify(start, add(start, 366 * 7 + 1), start).unit, 'month')
})

test('按公历月分组，处理闰日、不完整首尾月和目标日在月初的情况', () => {
  const grid = verify('2016-01-31', '2024-03-03', '2024-02-29')
  assert.equal(grid.unit, 'month')
  assert.equal(grid.step, 1)
  assert.deepEqual(grid.cells[0], { start: '2016-01-31', end: '2016-01-31', state: 'past' })
  assert.deepEqual(grid.cells.at(-2), { start: '2024-02-01', end: '2024-02-29', state: 'today' })
  assert.deepEqual(grid.cells.at(-1), { start: '2024-03-01', end: '2024-03-02', state: 'future' })
  const exact = verify('2000-01-28', '2030-07-01', '2026-01-01')
  assert.equal(exact.cells.length, 366)
  assert.equal(exact.step, 1)
  const grouped = verify('2000-01-28', '2030-07-02', '2026-01-01')
  assert.equal(grouped.step, 2)
  assert.equal(grouped.cells.length, 184)
  assert.equal(grouped.cells[0].end, '2000-02-29')
})

test('完整日期范围直接按多月聚合，显示数量受限且时间线无遗漏', () => {
  const grid = verify('1900-01-01', '9998-12-31', '2026-08-19')
  assert.equal(grid.unit, 'month')
  assert.equal(grid.step, Math.ceil((8099 * 12) / 366))
  assert.equal(grid.cells.at(-1).end, '9998-12-30')
  assert.equal(grid.progress.elapsed, diff('2026-08-19', '1900-01-01'))
})
