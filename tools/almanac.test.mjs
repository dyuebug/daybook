import assert from 'node:assert/strict'
import { almanac, fortune, yearProgress } from '../frontend/pages/calendar/almanac.js'
import { lunarStarts, solarDays } from '../frontend/pages/calendar/calendar-data.js'
import { add, diff } from '../frontend/shared/dates.js'

assert.deepEqual(almanac('2026-02-16').events, ['除夕'])
assert.equal(almanac('2026-02-16').moon.date, '腊月廿九')
assert.equal(almanac('2026-02-17').moon.year, '丙午马年')
assert.equal(almanac('2026-02-17').moon.date, '正月初一')
assert.equal(almanac('2027-02-05').moon.year, '丙午马年')
assert.equal(almanac('2027-02-06').moon.year, '丁未羊年')
assert.deepEqual(almanac('2025-10-06').events, ['中秋节'])
assert.deepEqual(almanac('2026-12-22').events, ['冬至'])
assert.deepEqual(almanac('2026-04-05').events, ['清明节'])
assert.deepEqual(almanac('2026-05-10').events, ['母亲节'])
assert.deepEqual(almanac('2026-06-21').events, ['父亲节', '夏至'])
assert.equal(almanac('2025-07-25').moon.date, '闰六月初一')
assert.equal(almanac('2033-12-22').moon.date, '闰冬月初一')
assert.equal(almanac('2028-01-01').schedule, null)
assert.equal(almanac('2023-12-31').moon, null)
assert.equal(almanac('2036-01-01').moon, null)
assert.deepEqual(almanac('2036-01-01').events, ['元旦'])
assert.deepEqual(yearProgress('2024-12-31'), { ordinal: 366, length: 366, percent: 100 })
assert.deepEqual(yearProgress('2025-01-01'), { ordinal: 1, length: 365, percent: 0 })

for (let i = 1; i < lunarStarts.length; i++) {
  const [start, month] = lunarStarts[i]
  const [prior, prevMonth] = lunarStarts[i - 1]
  assert.ok([29, 30].includes(diff(start, prior)))
  assert.ok([(Math.abs(prevMonth) % 12) + 1, -Math.abs(prevMonth)].includes(month))
  assert.ok(almanac(start).moon.date.endsWith('初一'))
  assert.ok(almanac(add(start, -1)).moon.date.endsWith(diff(start, prior) === 29 ? '廿九' : '三十'))
}
let count = 0
for (const [year, terms] of Object.entries(solarDays)) {
  assert.equal(terms.length, 24)
  const events = []
  let previous
  for (let day = year + '-01-01'; day <= year + '-12-31'; day = add(day, 1)) {
    const info = almanac(day)
    assert.ok(info.moon.date && !info.moon.date.includes('undefined'), day)
    assert.notEqual(previous, info.moon.date)
    previous = info.moon.date
    events.push(...info.events)
    const reading = fortune(day)
    assert.deepEqual(reading, fortune(day))
    assert.notDeepEqual(reading, fortune(add(day, 1)))
    assert.ok(reading.number >= 1 && reading.number <= 99)
    count++
  }
  for (const name of ['春节', '除夕', '端午节', '中秋节', '清明节', '冬至']) {
    assert.equal(events.filter((x) => x === name).length, 1, year + name)
  }
}
console.log('Almanac tests passed:', count, 'days')
