import { add, date, diff } from '../../shared/dates.js'
import { lunarStarts, solarDays } from '../calendar/calendar-data.js'
import { countWorkdays, defaultCalendar } from './workdays.js'

const pad = (n) => String(n).padStart(2, '0')
const inRange = (day) => day >= '1900-01-01' && day <= '9998-12-31'

// 仅在获取今天时读取设备时区。后续运算复用日历页的无时区日期工具。
export function localDay(now = new Date()) {
  return `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
}

export function validDay(day) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day) || !inRange(day)) return false
  const d = date(day)
  return Number.isFinite(+d) && d.toISOString().slice(0, 10) === day
}

export function shiftDay(day, offset) {
  if (!validDay(day) || !Number.isInteger(offset) || Math.abs(offset) > 3000000) return ''
  const result = add(day, offset)
  return validDay(result) ? result : ''
}

const monthOf = (day) => +day.slice(0, 4) * 12 + +day.slice(5, 7) - 1

// 每次回到原始日号，短月截断不影响之后的周期。
function anchoredMonth(origin, monthIndex) {
  const year = Math.floor(monthIndex / 12)
  if (year > 9998) return ''
  const month = (monthIndex % 12) + 1
  const last = new Date(Date.UTC(year, month, 0)).getUTCDate()
  return `${year}-${pad(month)}-${pad(Math.min(last, +origin.slice(8)))}`
}

export function anniversaryDate(origin, years) {
  return anchoredMonth(origin, monthOf(origin) + years * 12)
}

function calendarRepeat(origin, today, step) {
  const start = monthOf(origin)
  const current = start + Math.floor((monthOf(today) - start) / step) * step
  const candidate = anchoredMonth(origin, current)
  return candidate >= today ? candidate : anchoredMonth(origin, current + step)
}

// 负月序为闰月。闰月出生者保留原日，之后只在普通同名月过一次生日。
function lunarRepeat(origin, today) {
  if (!solarDays[origin.slice(0, 4)] || !solarDays[today.slice(0, 4)]) return null
  let index = 0
  while (lunarStarts[index + 1]?.[0] <= origin) index++
  const [first, month] = lunarStarts[index]
  const offset = diff(origin, first)
  let years = 0
  for (let i = index + 1; i < lunarStarts.length; i++) {
    const [start, number] = lunarStarts[i]
    if (number !== Math.abs(month)) continue
    years++
    const after = lunarStarts[i + 1]?.[0]
    const target = add(start, after ? Math.min(offset, diff(after, start) - 1) : offset)
    if (target >= today && solarDays[target.slice(0, 4)]) return { target, years }
  }
  return null
}

function occurrence(event, today) {
  const { date: origin, repeatType, repeatInterval } = event
  if (!validDay(origin) || !validDay(today)) return ''
  if (repeatType === 'lunar' && !solarDays[origin.slice(0, 4)]) return ''
  if (origin >= today) return origin
  switch (repeatType) {
    case 'weekly':
    case 'interval': {
      const days = repeatType === 'weekly' ? 7 : repeatInterval
      if (!Number.isInteger(days) || days < 1) return ''
      return shiftDay(origin, Math.ceil(diff(today, origin) / days) * days)
    }
    case 'monthly':
      return calendarRepeat(origin, today, 1)
    case 'yearly':
      return calendarRepeat(origin, today, 12)
    case 'lunar':
      return lunarRepeat(origin, today)?.target || ''
    default:
      return origin
  }
}

function reminderEnabled({ archived, remind, reminderDays = 0 }) {
  return !archived && remind && Number.isInteger(reminderDays) && reminderDays >= 0 && reminderDays <= 3650
}

// 只展开日历所见的 42 天。每次重新用原日锚定，投影不参与保存。
export function calendarCounts(events, start, selected) {
  const end = add(start, 41)
  const totals = new Map()
  const rows = []
  for (const event of events) {
    if (event.archived) continue
    let cursor = start < '1900-01-01' ? '1900-01-01' : start
    while (cursor && cursor <= end) {
      const day = occurrence(event, cursor)
      if (!day || day < cursor || day > end) break
      totals.set(day, (totals.get(day) || 0) + 1)
      if (day === selected) rows.push({ ...event, occurrenceDate: day })
      cursor = shiftDay(day, 1)
    }
  }
  return { rows, metrics: Array.from(totals, ([date, n]) => ({ kind: 'count', date, n })) }
}

// 提前天数可能超过一个周期。检查对应发生日，不能只比较最近一次的提醒时间。
export function reminderOn(event, today = localDay()) {
  if (!reminderEnabled(event)) return ''
  const target = shiftDay(today, event.reminderDays ?? 0)
  return target && occurrence(event, target) === target ? target : ''
}

function calendarInterval(a, b) {
  const [start, end] = a < b ? [a, b] : [b, a]
  let month = monthOf(end)
  if (anchoredMonth(start, month) > end) month--
  const months = month - monthOf(start)
  const days = diff(end, anchoredMonth(start, month))
  return { years: Math.floor(months / 12), months: months % 12, days }
}

function spanText({ years, months, days }) {
  return `${years} 年 ${months} 个月 ${days} 天`
}

// 计时区间包含起始日，目标日到达时耗时 100%。详情格子和首页进度条共用。
export function periodProgress(startDate, date, today) {
  if (!validDay(startDate) || !validDay(date) || !validDay(today) || startDate >= date) return null
  const total = diff(date, startDate)
  const elapsed = Math.max(0, Math.min(total, diff(today, startDate)))
  // 长周期只在舍入会误报未开始或已完成时增加精度。
  let percent = Math.round((elapsed * 1000) / total) / 10
  if (elapsed > 0 && elapsed < total) {
    for (let digits = 2; digits <= 5 && (percent === 0 || percent === 100); digits++) {
      percent = Number(((elapsed * 100) / total).toFixed(digits))
    }
  }
  return {
    total,
    elapsed,
    remaining: total - elapsed,
    percent,
    state: today < startDate ? '尚未开始' : today >= date ? '已到期' : '时间进度',
  }
}

// 周岁和累计时间始终从公历原日计算。年度纪念点独立于日历与提醒的重复设置。
function milestone({ eventType, date, repeatType }, today) {
  if (eventType !== 'birthday' && eventType !== 'anniversary') return null
  if (!validDay(date) || !validDay(today) || date > today) return null
  const elapsed = calendarInterval(date, today)
  let nextDate, ordinal
  if (repeatType === 'lunar') {
    const cycle = lunarRepeat(date, today)
    nextDate = cycle?.target || ''
    ordinal = cycle?.years
  } else {
    // 原始日是起点，满一年才是第一个周年。以后的周年当天保留 0 天。
    nextDate = date === today ? anniversaryDate(date, 1) : calendarRepeat(date, today, 12)
    if (nextDate) ordinal = +nextDate.slice(0, 4) - +date.slice(0, 4)
  }
  return {
    age: eventType === 'birthday' ? elapsed.years : null,
    elapsedDays: diff(today, date),
    elapsedSpan: spanText(elapsed),
    nextDate,
    remainingDays: nextDate ? diff(nextDate, today) : null,
    ordinal: ordinal ?? null,
  }
}

function dayLabel(delta) {
  if (delta === 0) return '就是今天'
  if (delta === 1) return '明天'
  if (delta === -1) return '昨天'
  return delta > 0 ? '还有' : '已经'
}

export function describe(event, today = localDay(), calendar = event.workCalendar || defaultCalendar) {
  const next = occurrence(event, today)
  const delta = next ? diff(next, today) : null
  // 到期状态与排序始终看自然日期。剩余 0 个工作日不代表已到期。
  const naturalDays = next ? Math.abs(delta) + (event.includeStartDay && delta !== 0 ? 1 : 0) : null
  const mode = event.counting?.mode
  const byWorkday = mode === 'workday' || mode === 'custom'
  const weekdays = mode === 'custom' ? event.counting.weekdays : calendar.weekdays
  const workDays = next ? countWorkdays(today, next, event.includeStartDay, weekdays, calendar) : null
  const missing = event.repeatType === 'lunar' ? '暂无农历资料' : '超出日期范围'
  return {
    next,
    delta,
    days: byWorkday ? workDays : naturalDays,
    naturalDays,
    workDays,
    byWorkday,
    label: next ? dayLabel(delta) : missing,
    span: next ? spanText(calendarInterval(next, today)) : '—',
    progress: event.showProgress ? periodProgress(event.startDate, event.date, today) : null,
    reminderDate: next && reminderEnabled(event) ? shiftDay(next, -(event.reminderDays ?? 0)) : '',
    milestone: milestone(event, today),
  }
}

const nameOrder = new Intl.Collator('zh-CN', { numeric: true })
const nearest = (row) => (row.delta === null ? Infinity : Math.abs(row.delta))
const smartGroup = (row) => (row.delta === null ? 3 : row.delta === 0 ? 0 : row.delta > 0 ? 1 : 2)
const manual = (a, b) => (a.sortOrder ?? 0) - (b.sortOrder ?? 0)
const orders = {
  smart: (a, b) => smartGroup(a) - smartGroup(b) || nearest(a) - nearest(b),
  nearest: (a, b) => nearest(a) - nearest(b),
  date: (a, b) => (a.delta ?? Infinity) - (b.delta ?? Infinity),
  name: (a, b) => nameOrder.compare(a.title, b.title),
  created: (a, b) => (b.created ?? 0) - (a.created ?? 0),
  manual,
}

export function selectEvents(events, filters = {}, today = localDay(), calendar) {
  const { q = '', categoryId = '', eventType, status, sort } = filters
  const query = q.trim().toLowerCase()
  const order = Object.hasOwn(orders, sort) ? orders[sort] : orders.smart
  return events
    .filter((event) => {
      if (!!event.archived !== (status === 'archived') || (status === 'pinned' && !event.pinned)) return false
      if (categoryId !== '' && +categoryId !== (event.categoryId ?? 0)) return false
      if (eventType && eventType !== event.eventType) return false
      return !query || [event.title, event.body].some((text) => text?.toLowerCase().includes(query))
    })
    .map((event) => ({ ...event, ...describe(event, today, calendar) }))
    .filter(({ delta }) => {
      if (status === 'future') return delta > 0
      if (status === 'past') return delta < 0
      if (status === 'today') return delta === 0
      return true
    })
    .sort((a, b) => Number(!!b.pinned) - Number(!!a.pinned) || order(a, b) || manual(a, b) || a.id - b.id)
}
