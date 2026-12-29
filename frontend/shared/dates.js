import { displayDate } from './preferences.js'
// 日程采用无时区的日期字符串。统一按 UTC 正午加减整日，避免夏令时跨日偏差。
export const date = (d) => new Date(d + 'T12:00:00Z')
export const add = (d, n) => new Date(+date(d) + 86400000 * n).toISOString().slice(0, 10)
export const diff = (a, b) => Math.round((date(a) - date(b)) / 86400000)
export const cn = (d) =>
  displayDate(d, `${+d.slice(0, 4)}年${+d.slice(5, 7)}月${+d.slice(8)}日`) + `  星期${'日一二三四五六'[date(d).getUTCDay()]}`
export const monthStart = (d) => d.slice(0, 7) + '-01'
