import { query } from './tree.js'

export async function userZone(request) {
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || ''
  const { settings } = await request(query('daily', { zone }))
  return settings.timezone || zone
}

export function templateValues({ zone, title = '', book = '', folder = '根目录' } = {}, now = new Date()) {
  const parts = new Intl.DateTimeFormat('zh-CN', {
    timeZone: zone || undefined,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
    weekday: 'long',
  }).formatToParts(now)
  const { year, month, day, weekday, hour, minute, second } = Object.fromEntries(parts.map((p) => [p.type, p.value]))
  const date = [year, month, day].join('-')
  const time = [hour, minute, second].join(':')
  return { date, time, datetime: date + ' ' + time, year, month, day, weekday, title, book, folder }
}

// 只展开一次，防止标题或目录名中的花括号、美元符号变成二次指令。
export function expandTemplate(markdown, context, now) {
  const values = templateValues(context, now)
  let length = markdown.length
  return markdown.replace(/\{\{(date|time|datetime|year|month|day|weekday|title|book|folder)\}\}/g, (raw, key) => {
    length += values[key].length - raw.length
    if (length > 2 * 1024 * 1024) throw new Error('展开后的模板超过正文大小限制')
    return values[key]
  })
}
