import { add } from '../../shared/dates.js'
import { periodProgress } from './dates.js'

const maxCells = 366
const monthIndex = (day) => +day.slice(0, 4) * 12 + +day.slice(5, 7) - 1

function grouping(start, last, total) {
  if (total <= maxCells) return { unit: 'day', step: 1 }
  if (total <= maxCells * 7) return { unit: 'week', step: 1 }
  const months = monthIndex(last) - monthIndex(start) + 1
  return { unit: 'month', step: Math.ceil(months / maxCells) }
}

// 从当前格直接跳到下一个分组边界。最后一格截断，避免越过可表示的年份。
function cellEnd(start, last, unit, step) {
  if (unit === 'day') return start
  if (unit === 'week') {
    const end = add(start, 6)
    return end < last ? end : last
  }
  const next = monthIndex(start) + step
  if (next > monthIndex(last)) return last
  return new Date(Date.UTC(Math.floor(next / 12), next % 12, 0)).toISOString().slice(0, 10)
}

// 起始日是第一格，目标日是周期结束的边界。分组只改变视图，统计始终以自然日为准。
export function timeGrid(startDate, targetDate, today) {
  const progress = periodProgress(startDate, targetDate, today)
  if (!progress) return null
  const last = add(targetDate, -1)
  const { unit, step } = grouping(startDate, last, progress.total)
  const cells = []
  let start = startDate
  while (start < targetDate) {
    const end = cellEnd(start, last, unit, step)
    const state = end < today ? 'past' : start > today ? 'future' : 'today'
    cells.push({ start, end, state })
    start = add(end, 1)
  }
  return { progress, unit, step, cells }
}
