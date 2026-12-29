import { add } from '../../shared/dates.js'

export const minuteOf = clock => +clock.slice(0, 2) * 60 + +clock.slice(3, 5)
const midnight = /^00:00(?::00(?:\.0+)?)?(?:Z|[+-]|$)/
const instant = value => minuteOf(value.slice(11)) + Number(value.slice(17, 19) || 0) / 60

// Local 是服务端时区，不能拿设备时区替代。缓存近期使用的格式器，避免拖动时反复构造。
const zones = new Map()
export function clockZone(zone) {
  if (!zone || zone === 'Local') return
  if (zones.has(zone)) return zones.get(zone)
  let format
  try {
    format = new Intl.DateTimeFormat('sv-SE', {
      timeZone: zone, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit',
      hour: '2-digit', minute: '2-digit', second: '2-digit',
    })
  } catch { return }
  const offset = time => {
    const p = Object.fromEntries(format.formatToParts(time).map(v => [v.type, +v.value]))
    return Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second) - time
  }
  const nearby = base => [...new Set([-24, 0, 24, 48].map(h => offset(base + h * 3600000)))]
  const result = { offset, nearby }
  if (zones.size >= 16) zones.clear()
  zones.set(zone, result)
  return result
}

// 仅在偏移发生变化的日期逐格回验。
export function clockChanges(day, zone) {
  const changes = new Map()
  const clock = clockZone(zone)
  if (!clock || zone === 'UTC') return changes
  const { offset, nearby } = clock
  const base = Date.parse(day + 'T00:00:00Z')
  const offsets = nearby(base)
  if (offsets.length === 1) return changes
  for (let minute = 0; minute < 1440; minute += 30) {
    const count = offsets.filter(o => offset(base + minute * 60000 - o) === o).length
    if (count !== 1) changes.set(minute, count === 0 ? 'gap' : 'fold')
  }
  return changes
}

// API 已转换到工作区时区。纯日期与时间区间都不包含结束边界，单时刻保持原义。
export function segment(item, day) {
  const first = item.allDay ? item.startDate : item.start?.slice(0, 10)
  const last = item.allDay ? item.endDate : item.end?.slice(0, 10)
  if (!day || !first || day < first || (last ? day > last : day !== first)) return null
  const before = day > first
  if (item.allDay) {
    if (day === last) return null
    return { item, day, before, after: !!last && add(day, 1) < last }
  }
  if (day === last && midnight.test(item.end.slice(11))) return null
  const start = before ? 0 : instant(item.start)
  const end = !last ? null : day === last ? instant(item.end) : 1440
  const after = !!last && day < last && (add(day, 1) < last || !midnight.test(item.end.slice(11)))
  return { item, day, before, after, start, end }
}

export function dayParts(day, byDay) {
  const unique = new Map()
  for (const item of byDay.get(day) || []) {
    if (unique.has(item.key)) continue
    const part = segment(item, day)
    if (part) unique.set(item.key, part)
  }
  return [...unique.values()].sort((a, b) =>
    Number(!!b.item.allDay) - Number(!!a.item.allDay) ||
    (a.item.allDay ? 0 : Date.parse(a.item.start) - Date.parse(b.item.start)) ||
    (a.item.key < b.item.key ? -1 : 1))
}

// 按周切带。把跨日项优先放入贯通的空行，剩余空位再放单日项。
// 超过最大可见行数的项目只保留在每日计数和详情中。
export function weekBands(groups, limit = 4) {
  const spans = []
  let previous = new Map()
  groups.forEach((parts, column) => {
    const current = new Map()
    for (const part of parts) {
      let span = previous.get(part.item.key)
      if (!span) {
        span = { part, from: column, to: column }
        spans.push(span)
      }
      span.to = column
      span.continues = part.after
      current.set(part.item.key, span)
    }
    previous = current
  })
  const filled = Array(limit).fill(0)
  const visible = []
  spans.sort((a, b) => (b.to - b.from) - (a.to - a.from) || a.from - b.from)
  for (const span of spans) {
    const mask = ((1 << (span.to - span.from + 1)) - 1) << span.from
    const row = filled.findIndex(occupied => !(occupied & mask))
    if (row < 0) continue
    filled[row] |= mask
    visible.push({ ...span, row })
  }
  return visible
}

// 视觉占位不改变真实时间。以连通组为单位复用已释放的列并分配宽度。
export function clockLayout(parts) {
  const blocks = parts.filter(part => !part.item.allDay).map(part => {
    const top = Math.min(part.start, 1420)
    return { ...part, top, bottom: Math.max(top + 20, part.end ?? top) }
  }).sort((a, b) => a.top - b.top || b.bottom - a.bottom)
  const endings = [...blocks].sort((a, b) => a.bottom - b.bottom)
  const free = []
  let index = 0, group
  blocks.forEach((block, i) => {
    while (index < i && endings[index].bottom <= block.top) free.push(endings[index++].lane)
    if (index === i) {
      group = { width: 0, size: 0 }
      free.length = 0
    }
    group.size++
    block.group = group
    block.lane = free.length ? free.pop() : group.width++
  })
  return blocks
}
