import { add, date, diff } from '../../shared/dates.js'
import { field } from '../../shared/forms.js'
import { clock, firstDay, lastDay, minute } from '../tasks/calendar-time.js'
import { clockZone } from './layout.js'

export function wallOffsets(zone, day, time) {
  const clock = clockZone(zone)
  const stamp = Date.parse(day + 'T' + time + 'Z')
  if (!clock || !Number.isFinite(stamp)) return []
  return clock.nearby(stamp).filter(o => clock.offset(stamp - o) === o)
    .sort((a, b) => b - a).map(ms => ms / 1000)
}

// 保存后的定位采用工作区日期，跨时区时不能直接使用事件所在时区的日期。
export function displayDay(event, zone) {
  if (event.allDay || zone === event.timezone) return event.startDate
  const display = clockZone(zone)
  if (!display) return event.startDate
  const offset = event.startOffset ?? wallOffsets(event.timezone, event.startDate, event.startTime)[0]
  if (offset == null) return event.startDate
  const start = Date.parse(event.startDate + 'T' + event.startTime + 'Z') - offset * 1000
  const day = new Date(start + display.offset(start)).toISOString().slice(0, 10)
  return day < firstDay ? firstDay : day > lastDay ? lastDay : day
}

const weekday = day => date(day).getUTCDay() || 7
const days = '一二三四五六日'
const units = { daily: '天', weekly: '周', monthly: '月', yearly: '年' }
const select = (name, label, value, choices) =>
  `<label>${label}<select name="${name}">` + Object.entries(choices).map(([key, text]) =>
    `<option value="${key}"${value === key ? ' selected' : ''}>${text}</option>`).join('') + '</select></label>'

export function describeRule(rule) {
  if (!units[rule.frequency]) return '不重复'
  const interval = rule.interval > 1 ? '隔 ' + rule.interval + ' ' : ''
  const weekly = rule.weekdays?.map(n => '周' + days[n - 1]).join('、')
  const end = rule.count ? '共 ' + rule.count + ' 次' : rule.until ? '截至 ' + rule.until : '无截止日期'
  return ['每' + interval + units[rule.frequency], weekly, end].filter(Boolean).join(' · ')
}

export function ruleFields({ startDate, rule = {} }) {
  const frequency = rule.frequency || 'none'
  const weekdays = rule.weekdays || [weekday(startDate)]
  const ends = rule.count ? 'count' : rule.until ? 'until' : 'never'
  return select('frequency', '重复', frequency, {
    none: '不重复', daily: '按天', weekly: '按周', monthly: '按月', yearly: '按年',
  }) + '<div data-rule>' +
    '<div class="cwe-pair">' + field('interval', '每隔', rule.interval || 1, 'number', 'required min="1" max="999"') +
    select('ends', '结束条件', ends, { never: '永不结束', count: '指定次数', until: '指定日期' }) + '</div>' +
    '<div class="cwe-week" role="group" aria-label="重复星期">' + [...days].map((text, i) =>
      `<label><input type="checkbox" name="weekdays" value="${i + 1}" aria-label="周${text}"` +
      (weekdays.includes(i + 1) ? ' checked' : '') + `><span>${text}</span></label>`).join('') + '</div>' +
    field('count', '重复次数（含首次）', rule.count || 2, 'number', 'required min="1" max="1000"') +
    field('until', '截止日期（含当天）', rule.until || startDate, 'date',
      `required min="${firstDay}" max="${lastDay}"`) +
    '<small data-rule-hint></small></div>'
}

export function showRule(fields, previousStart) {
  if (!fields.frequency) return
  const frequency = fields.frequency.value
  const active = frequency !== 'none'
  const group = fields.frequency.parentElement.nextElementSibling
  group.hidden = !active
  fields.interval.disabled = fields.ends.disabled = !active
  for (const key of ['count', 'until']) {
    const control = fields[key]
    control.parentElement.hidden = control.disabled = !active || fields.ends.value !== key
  }
  const start = fields.startDate.value
  const day = weekday(start)
  if (previousStart && fields.until.value === previousStart) fields.until.value = start
  fields.until.min = start || firstDay
  group.querySelector('.cwe-week').hidden = frequency !== 'weekly'
  for (const box of fields.weekdays) {
    if (previousStart && +box.value === weekday(previousStart)) box.checked = false
    if (+box.value === day) box.checked = true
    box.disabled = frequency !== 'weekly' || +box.value === day
  }
  const hint = frequency === 'weekly' ? '开始日所在的星期必选。' :
    frequency === 'monthly' || frequency === 'yearly' ? '跳过没有对应日期的月份或年份。' : ''
  group.querySelector('[data-rule-hint]').textContent = active ? '间隔单位为' + units[frequency] + '。' + hint : ''
}

export function readRule(fields) {
  const frequency = fields.frequency?.value || 'none'
  const rule = { frequency }
  if (frequency === 'none') return rule
  rule.interval = +fields.interval.value
  if (frequency === 'weekly') rule.weekdays = Array.from(fields.weekdays).filter(b => b.checked).map(b => +b.value)
  if (fields.ends.value === 'count') rule.count = +fields.count.value
  if (fields.ends.value === 'until') rule.until = fields.until.value
  return rule
}

// 在原日程的钟面上移动母项两端，不能让所选实例的日期或回拨偏移覆盖母项。
function shiftEndpoint(parent, selected, change, side) {
  const day = side + 'Date', time = side + 'Time', offset = side + 'Offset'
  const delta = diff(change[day], selected[day])
  const minutes = minute(parent[time]) + minute(change[time]) - minute(selected[time])
  const nextDay = add(parent[day], delta + Math.floor(minutes / 1440))
  const result = { [day]: nextDay }
  if (!parent.allDay) {
    result[time] = clock((minutes + 1440) % 1440)
    if (nextDay === change[day] && result[time] === change[time]) result[offset] = change[offset]
    else if (nextDay === parent[day] && result[time] === parent[time]) result[offset] = parent[offset]
  }
  return result
}

export function scopedEvent(parent, occurrenceId, scope, change) {
  const selected = parent.occurrence || parent
  const recurring = parent.rule.frequency !== 'none'
  const source = scope === 'series' ? parent : selected
  const event = { ...source, id: parent.id, version: parent.version, scope }
  if (recurring) event.occurrenceId = occurrenceId
  if (change) {
    for (const key of ['startOffset', 'endOffset', 'startTime', 'endTime', 'timezone']) delete event[key]
    if (scope !== 'series') Object.assign(event, change)
    else {
      if (parent.allDay !== selected.allDay || parent.allDay !== change.allDay ||
        parent.timezone !== selected.timezone || parent.timezone !== change.timezone)
        throw new Error('本次与系列的时间类型或时区不同，请通过编辑器修改整个系列。')
      event.timezone = parent.timezone
      for (const side of ['start', 'end']) Object.assign(event, shiftEndpoint(parent, selected, change, side))
    }
  }
  const rule = event.rule = scope === 'one' ? { frequency: 'none' } : { ...parent.rule }
  if (scope === 'following' && rule.count) rule.count -= parent.ordinal - 1
  const origin = scope === 'following' ? occurrenceId : parent.startDate
  const offset = diff(event.startDate, origin)
  if (offset && rule.weekdays) rule.weekdays = rule.weekdays
    .map(n => ((n - 1 + offset) % 7 + 7) % 7 + 1).sort((a, b) => a - b)
  if (offset && rule.until) rule.until = add(rule.until, offset)
  if (event.startDate < firstDay || event.startDate > lastDay || event.endDate > add(lastDay, 1) ||
      rule.until && (rule.until < firstDay || rule.until > lastDay))
    throw new Error('变更后的系列日期超出支持范围，请调整范围。')
  return event
}
