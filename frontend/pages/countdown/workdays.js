import { date, diff } from '../../shared/dates.js'

export const defaultCalendar = { weekdays: [1, 2, 3, 4, 5], restDays: [], workDays: [] }

const weekday = (day) => date(day).getUTCDay() || 7

// 区间按时间先后排列，默认不含起始日，始终包含结束日。同日与自然日展示一致。
export function countWorkdays(
  a,
  b,
  includeStartDay = false,
  weekdays = defaultCalendar.weekdays,
  calendar = defaultCalendar,
) {
  if (a === b) return 0
  const [start, end] = a < b ? [a, b] : [b, a]
  const length = diff(end, start) + Number(includeStartDay)
  const active = new Set(weekdays)
  let count = Math.floor(length / 7) * active.size

  // 从结束日倒推余下的 0–6 天，无须展开完整日期范围。
  const last = weekday(end)
  for (let i = 0; i < length % 7; i++) {
    if (active.has(((last - 1 - i + 7) % 7) + 1)) count++
  }

  // 例外由保存接口保证唯一且互斥。只有区间内实际改变星期规则的日期才调整计数。
  const inside = (day) => day <= end && (day > start || (includeStartDay && day === start))
  for (const day of calendar.restDays ?? []) {
    if (inside(day) && active.has(weekday(day))) count--
  }
  for (const day of calendar.workDays ?? []) {
    if (inside(day) && !active.has(weekday(day))) count++
  }
  return count
}
