import assert from 'node:assert/strict'
import test from 'node:test'
import { displayDay, readRule, scopedEvent, wallOffsets } from '../frontend/pages/calendar/editor-rule.js'

const weekly = {
  id: 'parent', version: 4, title: '周会', calendarId: 'work', allDay: false, timezone: 'Asia/Shanghai',
  startDate: '2028-12-24', startTime: '23:30', endDate: '2028-12-25', endTime: '00:15',
  startOffset: 28800, endOffset: 28800, rule: { frequency: 'weekly', weekdays: [1, 7], interval: 1, count: 6 },
}
const selected = {
  ...weekly, ordinal: 3,
  occurrence: {
    ...weekly, title: '年末周会', calendarId: 'personal', startDate: '2028-12-31', endDate: '2029-01-01',
  },
}
const change = {
  allDay: false, timezone: 'Asia/Shanghai', startDate: '2029-01-01', endDate: '2029-01-01',
  startTime: '00:00', endTime: '00:45', startOffset: 28800, endOffset: 28800,
}

test('规则仅发送使用中的字段，周日为 7，次数和截止日期互斥', () => {
  const fields = {
    frequency: { value:'none' }, interval: { value:'2' },
    weekdays: [1, 2, 7].map(n => ({ value:String(n), checked:n !== 2 })),
    ends: { value:'count' }, count: { value:'3' }, until: { value:'2028-12-31' },
  }
  assert.deepEqual(readRule(fields), { frequency:'none' })
  assert.deepEqual(readRule({}), { frequency:'none' })
  fields.frequency.value = 'weekly'
  assert.deepEqual(readRule(fields), { frequency:'weekly', interval:2, weekdays:[1, 7], count:3 })
  fields.ends.value = 'until'
  fields.frequency.value = 'monthly'
  assert.deepEqual(readRule(fields), { frequency:'monthly', interval:2, until:'2028-12-31' })
  fields.ends.value = 'never'
  assert.deepEqual(readRule(fields), { frequency:'monthly', interval:2 })
})

test('本次编辑保留原始日期键与例外属性，单次编辑不提交实例键', () => {
  const one = scopedEvent(selected, '2028-12-31', 'one', change)
  assert.equal(one.startDate, '2029-01-01')
  assert.equal(one.occurrenceId, '2028-12-31')
  assert.equal(one.title, '年末周会')
  assert.equal(one.calendarId, 'personal')
  assert.equal(one.version, 4)
  assert.deepEqual(one.rule, { frequency: 'none' })
  assert.equal(scopedEvent({ ...weekly, rule:one.rule }, 'single', 'one').occurrenceId, undefined)
})

test('本次及后续按原序号计算剩余次数，平移周规则，不改动母项', () => {
  const next = scopedEvent(selected, '2028-12-31', 'following', change)
  assert.equal(next.startDate, '2029-01-01')
  assert.equal(next.rule.count, 4)
  assert.deepEqual(next.rule.weekdays, [1, 2])
  assert.deepEqual(weekly.rule.weekdays, [1, 7])
  assert.equal(weekly.rule.count, 6)
  assert.equal(scopedEvent({ ...selected, ordinal:6 }, '2028-12-31', 'following').rule.count, 1)
})

test('跨年拖动整组按相对位移更新两端，不把例外的属性、偏移或日期覆盖到母项', () => {
  const series = scopedEvent(selected, '2028-12-31', 'series', change)
  assert.equal(series.startDate, '2028-12-25')
  assert.equal(series.endDate, '2028-12-25')
  assert.equal(series.startTime, '00:00')
  assert.equal(series.endTime, '00:45')
  assert.equal(series.startOffset, undefined)
  assert.equal(series.title, '周会')
  assert.equal(series.calendarId, 'work')
  assert.equal(series.rule.count, 6)
  assert.deepEqual(series.rule.weekdays, [1, 2])
  const resized = scopedEvent(selected, '2028-12-31', 'series', { ...selected.occurrence, endTime:'03:00' })
  assert.equal(resized.startOffset, 28800)
  assert.equal(resized.endOffset, undefined)
  assert.equal(resized.endTime, '03:00')
  assert.throws(() => scopedEvent(selected, '2028-12-31', 'series', { ...change, timezone:'UTC' }), /时区不同/)
})

test('全天系列逆向移动跨到闰日，结束日期排他，截止日期同步平移', () => {
  const parent = {
    ...weekly, timezone:undefined, startTime:undefined, endTime:undefined,
    allDay:true, startDate:'2028-03-01', endDate:'2028-03-03',
    rule:{ frequency:'daily', interval:1, until:'2028-04-01' },
    occurrence:{ allDay:true, startDate:'2028-04-01', endDate:'2028-04-03' },
  }
  const series = scopedEvent(parent, '2028-04-01', 'series', { allDay:true, startDate:'2028-03-31', endDate:'2028-04-02' })
  assert.equal(series.startDate, '2028-02-29')
  assert.equal(series.endDate, '2028-03-02')
  assert.equal(series.rule.until, '2028-03-31')
  assert.equal(series.startTime, undefined)
  assert.equal(series.endOffset, undefined)
})

test('钟面回拨返回按实际时间排序的两个偏移，跳时没有可选偏移', () => {
  assert.deepEqual(wallOffsets('America/New_York', '2028-11-05', '01:30'), [-14400, -18000])
  assert.deepEqual(wallOffsets('America/New_York', '2028-03-12', '02:15'), [])
  assert.deepEqual(wallOffsets('UTC', '2028-01-01', '00:00'), [0])
  assert.deepEqual(wallOffsets('Local', '2028-01-01', '00:00'), [])
})

test('保存后定位显示时区的日期，全天事件保持纯日期，回拨第二次使用指定偏移', () => {
  const input = { timezone:'America/New_York', startDate:'2028-11-05', startTime:'01:30' }
  assert.equal(displayDay(input, 'America/Guatemala'), '2028-11-04')
  assert.equal(displayDay({ ...input, startOffset:-18000 }, 'America/Guatemala'), '2028-11-05')
  assert.equal(displayDay(change, 'UTC'), '2028-12-31')
  assert.equal(displayDay({ ...change, allDay:true }, 'UTC'), '2029-01-01')
})
