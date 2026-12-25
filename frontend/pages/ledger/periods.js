import { add, date, diff, monthStart } from '../../shared/dates.js'

// 账期锚定原始日号，短月落在最后一天，下月恢复原日号。
export function monthDay(day, shift = 0, anchor = +day.slice(8)) {
  const start = date(monthStart(day))
  start.setUTCMonth(start.getUTCMonth() + shift + 1)
  start.setUTCDate(0)
  start.setUTCDate(Math.min(anchor, start.getUTCDate()))
  return start.toISOString().slice(0, 10)
}

export function period(day, type, startDay = 1, weekDay = 1, shift = 0) {
  if (type === 'day') {
    const from = add(day, shift)
    return { from, to: from }
  }
  if (type === 'week') {
    const from = add(day, shift * 7 - ((date(day).getUTCDay() + 7 - weekDay) % 7))
    return { from, to: add(from, 6) }
  }
  if (type === 'month') {
    const offset = shift - Number(day < monthDay(day, 0, startDay))
    return { from: monthDay(day, offset, startDay), to: add(monthDay(day, offset + 1, startDay), -1) }
  }
  const span = type === 'quarter' ? 3 : 12
  const from = monthDay(day, shift * span - (date(day).getUTCMonth() % span), 1)
  return { from, to: add(monthDay(from, span), -1) }
}

export function adjacent(range, type, shift, startDay, weekDay) {
  if (type !== 'custom') return period(range.from, type, startDay, weekDay, shift)
  const distance = (diff(range.to, range.from) + 1) * shift
  return { from: add(range.from, distance), to: add(range.to, distance) }
}

export function cents(raw) {
  const text = String(raw ?? '0')
  if (!/^-?\d+(\.\d{1,2})?$/.test(text)) throw new Error('金额格式不正确，最多两位小数')
  const [yuan, jiao = ''] = text.replace(/^-/, '').split('.')
  return BigInt(yuan + jiao.padEnd(2, '0')) * (text.startsWith('-') ? -1n : 1n)
}

export function decimal(value) {
  const digits = String(value < 0n ? -value : value).padStart(3, '0')
  return (value < 0n ? '-' : '') + digits.slice(0, -2) + '.' + digits.slice(-2)
}

// 仅在最终显示时四舍五入，金额及比例计算全程使用整数。
export function divide(value, count) {
  const n = BigInt(count)
  if (n <= 0n) throw new Error('无效的计算基数')
  return (value + (value < 0n ? -1n : 1n) * (n / 2n)) / n
}

export function percent(value, total) {
  if (total <= 0n) return '—'
  const units = divide(value * 1000n, total)
  const abs = units < 0n ? -units : units
  const fraction = abs % 10n
  return (units < 0n ? '−' : '') + abs / 10n + (fraction ? '.' + fraction : '') + '%'
}

// 同比沿用原账期锚点，避免丢掉闰年的 2 月 29 日。
export function priorYear(range, type, startDay = 1) {
  if (type === 'month') return period(range.from, type, startDay, 1, -12)
  return { from: monthDay(range.from, -12), to: monthDay(range.to, -12) }
}
