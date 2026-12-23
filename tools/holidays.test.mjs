import assert from 'node:assert/strict'
import { covered, holiday, nextHoliday } from '../frontend/pages/calendar/holidays.js'

const expected = [
  [2025, 28, ['01-26', '02-08', '04-27', '09-28', '10-11']],
  [2026, 33, ['01-04', '02-14', '02-28', '05-09', '09-20', '10-10']],
  [2027, 29, ['01-31', '02-14', '05-08', '09-26', '10-09']],
]
for (const [year, restDays, workDates] of expected) {
  let rest = 0
  const work = []
  for (let t = Date.UTC(year, 0, 1); t < Date.UTC(year + 1, 0, 1); t += 86400000) {
    const day = new Date(t).toISOString().slice(0, 10)
    assert.equal(covered(day), true)
    const next = nextHoliday(day)
    if (next) assert.ok(next.start > day && next.type === 'rest')
    const h = holiday(day)
    if (!h) continue
    if (h.type === 'rest') {
      rest++
      assert.ok(h.start <= day && day <= h.end)
    } else {
      work.push(day.slice(5))
      assert.ok(day < h.start || day > h.end)
      assert.deepEqual(holiday(h.start), { ...h, type: 'rest' })
    }
  }
  assert.equal(rest, restDays, String(year))
  assert.deepEqual(work, workDates, String(year))
}

assert.deepEqual(holiday('2027-01-31'), {
  name: '春节', type: 'work', start: '2027-02-05', end: '2027-02-13',
})
assert.equal(holiday('2025-02-01').name, '春节')
assert.equal(holiday('2025-10-06').name, '国庆节、中秋节')
assert.equal(holiday('2026-02-15').end, '2026-02-23')
assert.equal(holiday('2026-02-23').start, '2026-02-15')
assert.equal(holiday('2026-02-24'), null)
assert.equal(holiday('2026-12-20'), null)
assert.equal(nextHoliday('2026-12-31').start, '2027-01-01')
assert.equal(nextHoliday('2027-01-01').start, '2027-02-05')
assert.equal(nextHoliday('2027-02-06').start, '2027-04-03')
assert.equal(nextHoliday('2027-10-01'), null)
for (const day of ['2024-12-31', '2028-01-01']) {
  assert.equal(covered(day), false)
  assert.equal(holiday(day), null)
}
assert.equal(nextHoliday('2028-01-01'), null)
console.log('Holiday tests passed: 2025–2027, 90 days off, 16 make-up workdays')
