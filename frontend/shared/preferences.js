// 本地偏好只参与展示和新建默认值，不改接口参数的日期格式或业务时区。
const key = 'daybook.general.v1'
const choices = {
  start: ['home', 'recent', 'calendar', 'task', 'task/inbox', 'inbox', 'projects', 'goals', 'tags', 'focus', 'habit', 'health', 'count', 'note', 'knowledge', 'ledger', 'stats'],
  date: ['original', 'iso', 'slash', 'cn'],
  time: ['24', '12'],
  week: ['mon', 'sun'],
  shortcut: ['on', 'off'],
  create: ['choose', 'task', 'note', 'water', 'weight'],
}
function normalize(raw) {
  return Object.fromEntries(Object.entries(choices).map(([name, values]) =>
    [name, values.includes(raw?.[name]) ? raw[name] : values[0]]))
}
function read() {
  try { return normalize(JSON.parse(localStorage.getItem(key))) }
  catch { return normalize() }
}
export let general = read()
export function saveGeneral(patch) {
  const next = normalize(patch ? { ...read(), ...patch } : {})
  localStorage.setItem(key, JSON.stringify(next))
  general = next
}
export function startup(instance) {
  if (general.start !== 'recent') return general.start
  try {
    const page = localStorage.getItem('daybook.last.' + instance)
    if (page !== 'recent' && choices.start.includes(page)) return page
  } catch { /* 禁用存储时仍能进入首页 */ }
  return 'home'
}
export function rememberPage(page, instance) {
  if (!instance || page === 'recent' || !choices.start.includes(page)) return
  try {
    const key = 'daybook.last.' + instance
    if (localStorage.getItem(key) !== page) localStorage.setItem(key, page)
  } catch { /* 不影响路由 */ }
}
export function defaultList(instance, lists) {
  try {
    const entry = listMemory(instance)
    if (entry?.enabled && lists.some(item => item.id === +entry.value && !item.archivedAt)) return +entry.value
  } catch { /* 不可读取时回到收集箱 */ }
  return 1
}
// 沿用设置中心的历史数字值，禁用时保留 ID，老版本也会安全回到收集箱。
export function listMemory(instance) {
  const saved = localStorage.getItem('daybook.defaultList.' + instance)
  const match = /^(off:)?([1-9]\d*)$/.exec(saved)
  return match && {value:match[2], enabled:!match[1]}
}
export function saveList(instance, id, enabled = true) {
  const name = 'daybook.defaultList.' + instance
  if (id == null) localStorage.removeItem(name)
  else localStorage.setItem(name, (enabled ? '' : 'off:') + String(id))
}
export const weekNames = () => general.week === 'sun' ? '日一二三四五六' : '一二三四五六日'
export const weekStart = () => general.week === 'sun' ? 0 : 1
export function displayDate(day, fallback = day) {
  if (!/^\d{4}-\d\d-\d\d$/.test(day)) return fallback
  if (general.date === 'cn') return day.slice(0, 4) + '年' + +day.slice(5, 7) + '月' + +day.slice(8) + '日'
  if (general.date === 'slash') return day.replaceAll('-', '/')
  return general.date === 'iso' ? day : fallback
}
export function displayTime(time) {
  if (general.time !== '12' || !/^\d\d:\d\d$/.test(time)) return time
  const hour = +time.slice(0, 2)
  return (hour < 12 ? '上午 ' : '下午 ') + (hour % 12 || 12) + time.slice(2)
}
