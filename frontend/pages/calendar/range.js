import { weekStart } from '../../shared/preferences.js'
import { add, date, monthStart } from '../../shared/dates.js'
import { clampDay, period } from '../tasks/calendar-time.js'
import { segment } from './layout.js'

export const modes = { month:'月', week:'周', day:'日', '3day':'三日', '4day':'四日', year:'年', agenda:'日程列表' }
const lengths = { day:1, '3day':3, '4day':4, week:7, agenda:28 }
export const validDay = day => typeof day === 'string' && /^\d{4}-\d\d-\d\d$/.test(day) &&
  clampDay(day) === day && !isNaN(date(day)) && add(day,0) === day

export function routeFor(path, saved, today) {
  const [,mode,day,...extra] = path.split('/')
  if (extra.length === 4 && extra[0] === 'event' && mode === 'day' && validDay(day)) {
    const [, instance, id, occurrence] = extra
    if (/^[0-9a-f]{32}$/.test(instance) && /^[1-9]\d{0,18}$/.test(id) &&
        (id.length < 19 || id <= '9223372036854775807') && (occurrence === 'single' || validDay(occurrence))) {
      return { mode, day, eventRef: { instance, key: 'event:' + id + ':' + occurrence } }
    }
  }
  const positive = id => /^[1-9]\d*$/.test(id) && Number.isSafeInteger(+id)
  if (extra[0] === 'task' && positive(extra[1]) && mode === 'day' && validDay(day)) {
    if (extra.length === 2) return {mode,day,taskId:+extra[1]}
    if (extra.length === 4 && extra[2] === 'block' && positive(extra[3]))
      return {mode,day,taskId:+extra[1],blockId:+extra[3]}
  }
  if (!extra.length && Object.hasOwn(modes,mode) && validDay(day)) return {mode,day}
  return {mode:Object.hasOwn(modes,saved?.mode) ? saved.mode : 'month',day:validDay(saved?.day) ? saved.day : today}
}

export function locateTaskBlock(items,taskId,blockId) {
  for (const item of items) {
    if (item.source==='task' && +item.sourceId===taskId && item.timeKind==='planned' &&
        (blockId == null || item.blockId===blockId)) return item
  }
}

// 同一任务的开始、截止与多个执行段只对应一个写入目标。
export function editableTasks(items) {
  const unique=new Map()
  for (const item of items || []) {
    const id=Number(item.sourceId)
    if (item.source!=='task' || item.timeKind==='preview' || item.status==='done' || !item.capabilities?.edit ||
        !Number.isSafeInteger(id) || id<=0 || !Number.isSafeInteger(item.version) || item.version<1) continue
    if (!unique.has(id)) unique.set(id,item)
  }
  return [...unique.values()]
}

// 日程深链接只允许打开当前日视图已返回且可见的实例，不用 URL 直接查询日程详情。
export function visibleEvent(model, ref) {
  if (ref.instance !== model.instance) return
  const item = model.itemsByKey.get(ref.key)
  if (item?.source === 'event' && item.capabilities?.view && !model.hidden.includes(item.calendarId)) return item
}

export function viewDays(mode, day) {
  const days = mode === 'month' || mode === 'week' ? period(mode,day,weekStart()) :
    Array.from({length:lengths[mode] || 1}, (_,i) => add(day,i))
  return days.map(d => d === clampDay(d) ? d : '')
}
export const monthDays = day => viewDays('month', day)

export function step(mode,day,n,desired = +day.slice(8)) {
  if (mode !== 'month' && mode !== 'year') return clampDay(add(day,n*lengths[mode]))
  const first = mode === 'month' ? monthStart(add(monthStart(day),n < 0 ? -1 : 32)) :
    (+day.slice(0,4)+n) + day.slice(4,8)+'01'
  if (first !== clampDay(first)) return clampDay(first)
  const last = add(monthStart(add(first,32)),-1)
  return first.slice(0,8)+String(Math.min(desired,+last.slice(8))).padStart(2,'0')
}

export function windowFor(days) {
  const valid = days.filter(Boolean)
  return {from:valid[0], until:add(valid.at(-1),1)}
}

// 仅索引可见窗口。同一实例可以在多个日期出现，每天只保留一次。
export function indexItems(days,items) {
  const byDay = new Map(days.filter(Boolean).map(day => [day,[]]))
  const itemsByKey = new Map(items.map(item => [item.key,item]))
  for (const item of itemsByKey.values()) {
    for (const [day,group] of byDay) if (segment(item,day)) group.push(item)
  }
  return {byDay,itemsByKey}
}
