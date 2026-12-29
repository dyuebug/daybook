import { add, diff } from '../../shared/dates.js'
import { firstDay, lastDay, slot } from '../tasks/calendar-time.js'
import { clockZone, minuteOf } from './layout.js'

const boundary = add(lastDay, 1)
const snap = minutes => Math.round(minutes / 15) * 15
const wall = (day, minutes) => Date.parse(day + 'T00:00Z') + minutes * 60000
const iso = ms => new Date(ms).toISOString().slice(0, 16)
const rangeError = '日期超出支持范围'

// 卡身以原起点吸附，其余按鼠标所在钟点吸附。预览与松开使用同一落点。
export function snapTarget({item,from,edge},to) {
  if (to.minute == null) return null
  if (!item || edge) return snap(to.minute)
  return snap(minuteOf(item.start.slice(11)) + to.minute - from.minute)
}

export function canDrag(item, zone, edge) {
  if (!item?.capabilities?.edit) return false
  if (item.source !== 'event' && !(item.source === 'task' && item.occurrenceId === 'block' &&
    item.timeKind === 'planned' && item.status !== 'done' && !item.allDay)) return false
  if (!(edge ? item.capabilities.resize : item.capabilities.move)) return false
  return !!(item.allDay || (clockZone(zone) && clockZone(item.timezone)))
}

// 待安排任务不使用截止日期作为默认起点。估时只用于初始提案，不回写估时。
export function taskProposal(task,to,zone,defaultMinutes) {
  const at = Math.min(1425,Math.max(0,snap(to.minute)))
  const minutes = Math.min(task.estimateMinutes || defaultMinutes || 60,1440)
  const v = slot(to.day,at,minutes)
  const start = to.day+'T'+v.time
  const options = {task,day:to.day,time:v.time}
  if (!clockZone(zone)) {
    checkRange(start,v.endDate+'T'+v.endTime)
    return {preview:{start,end:v.endDate+'T'+v.endTime},options}
  }
  const a = resolve(wall(to.day,at),zone)
  const b = a + minutes*60000
  options.timeBlock = {startAt:a/1000,endAt:b/1000,timezone:zone}
  const end = iso(b + clockZone(zone).offset(b))
  checkRange(start,end)
  return {preview:{start,end},options}
}

// 钟面到绝对时刻须回验。回拨时优先保留所拖端点的偏移，新增默认第一次。
function resolve(value, zone, original) {
  const { offset, nearby } = clockZone(zone)
  const choices = nearby(value).filter(o => offset(value - o) === o)
  if (!choices.length) throw Error('该时区跳过了所选时间')
  const preferred = original && offset(Date.parse(original))
  return value - (choices.includes(preferred) ? preferred : Math.max(...choices))
}

function timing(start, end, zone) {
  const { offset } = clockZone(zone)
  const a = offset(start), b = offset(end)
  if ((start + a) % 60000 || (end + b) % 60000) throw Error('历史时区含秒偏移，请手动调整')
  const from = iso(start + a), to = iso(end + b)
  checkRange(from, to)
  return { allDay:false, startDate:from.slice(0,10), startTime:from.slice(11),
    endDate:to.slice(0,10), endTime:to.slice(11), timezone:zone, startOffset:a/1000, endOffset:b/1000 }
}

function checkRange(start, end) {
  if (start < firstDay || start >= boundary || end > boundary + 'T00:00' || end.startsWith('+')) throw Error(rangeError)
}

function days(item, from, to, edge) {
  let startDate, endDate
  if (!item) {
    startDate = from.day < to.day ? from.day : to.day
    endDate = add(from.day > to.day ? from.day : to.day, 1)
  } else if (edge) {
    startDate = edge === 'start' ? to.day : item.startDate
    endDate = edge === 'end' ? add(to.day, 1) : item.endDate
  } else {
    const delta = diff(to.day, from.day)
    startDate = add(item.startDate, delta)
    endDate = add(item.endDate, delta)
  }
  checkRange(startDate, endDate)
  if (startDate >= endDate) throw Error('结束日期不能早于开始日期')
  if (item && startDate === item.startDate && endDate === item.endDate) return
  const change = { allDay:true, startDate, endDate }
  return { preview:change, options:item ? { item, day:to.day, change } : { day:startDate, endDate } }
}

function select(from, to, zone, at) {
  const a = wall(from.day, Math.floor(from.minute / 15) * 15)
  const b = wall(to.day, at)
  const start = Math.min(a,b), end = a === b ? a + 900000 : Math.max(a,b)
  if (clockZone(zone)) {
    resolve(start,zone)
    resolve(end,zone)
  }
  const first = iso(start), last = iso(end)
  checkRange(first,last)
  return { preview:{ start:first, end:last },
    options:{ day:first.slice(0,10), time:first.slice(11), endDate:last.slice(0,10), endTime:last.slice(11) } }
}

// from / to 是工作区内的落点。月格只换日期，时间轴保留抓取偏移，卡身移动保持实际时长。
export function proposal({ item, from, edge }, to, zone) {
  if (item && !canDrag(item,zone,edge)) throw Error('请使用编辑器调整时间')
  if (item?.allDay || (!item && from.minute == null)) return days(item,from,to,edge)
  const at = snapTarget({item,from,edge},to)
  if (!item) return select(from,to,zone,at)
  const oldStart = Date.parse(item.start), oldEnd = Date.parse(item.end)
  let start = oldStart, end = oldEnd
  if (edge) {
    const value = resolve(wall(to.day,at), zone, item[edge])
    if (edge === 'start') start = value
    else end = value
  } else {
    const day = add(item.start.slice(0,10), diff(to.day,from.day))
    if (day.startsWith('+')) throw Error(rangeError)
    start = resolve(wall(day,at ?? minuteOf(item.start.slice(11))),zone,item.start)
    end = start + (oldEnd - oldStart)
  }
  if (start >= end) throw Error('结束时刻必须晚于开始时刻')
  if (start === oldStart && end === oldEnd) return
  const { offset } = clockZone(zone)
  const preview = { start:iso(start + offset(start)), end:iso(end + offset(end)) }
  const change = timing(start,end,item.timezone)
  return { preview, options:{ item, day:to.day, change } }
}
