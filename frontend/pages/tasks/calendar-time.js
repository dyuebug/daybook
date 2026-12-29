import { add, date, diff, monthStart } from '../../shared/dates.js'

export const firstDay = '1900-01-01', lastDay = '9998-12-31'
export const clampDay = day => day < firstDay ? firstDay : day > lastDay ? lastDay : day
const pad = n => String(n).padStart(2,'0')
export const minute = time => time ? +time.slice(0,2)*60 + +time.slice(3) : 0
export const clock = n => pad(Math.floor(n/60))+':'+pad(n%60)

export function period(mode,day,firstWeekday = 1) {
  const anchor = mode === 'month' ? monthStart(day) : day
  const start = mode === 'month' || mode === 'week' ? add(anchor,-((date(anchor).getUTCDay()+7-firstWeekday)%7)) : anchor
  const length = mode === 'month' ? 42 : mode === 'day' ? 1 : 7
  return Array.from({length},(_,i) => add(start,i))
}

export function advance(mode,day,direction) {
  if (mode !== 'month') return clampDay(add(day,direction*(mode === 'day' ? 1 : 7)))
  const first = monthStart(add(monthStart(day),direction > 0 ? 32 : -1))
  const last = add(monthStart(add(first,32)),-1)
  return clampDay(first.slice(0,8)+pad(Math.min(+last.slice(8),+day.slice(8))))
}

// 日期计算仅使用自然日。时间轴遵循钟面时间，夏令时缺口由服务端拒绝。
export function slot(day,start,length) {
  const end = start+length
  return {date:day,time:clock(start),endDate:add(day,Math.floor(end/1440)),endTime:clock(end%1440),allDay:false}
}

export function dropSchedule(t,day,at,resize,sourceDay) {
  const start = t.startDate || t.dueDate
  const end = t.dueDate || t.startDate
  if (resize) {
    if (at == null || !start) return
    if (at === 1440) { day = add(day,1); at = 0 }
    const time = t.startTime || (t.startDate ? '00:00' : t.dueTime)
    if (day < start || (day === start && minute(time) >= at)) return
    return {date:start,time,endDate:day,endTime:clock(at),allDay:false}
  }
  if (at == null) {
    // 月视图换日保留原时间，拖到全天栏则显式清除时钟。
    const offset = sourceDay && start ? diff(sourceDay,start) : 0
    return {date:add(day,-offset)}
  }
  // 双端日期可只有一端精确到分钟。按任务模型保留完整跨度，缺失的截止时刻覆盖当天。
  const duration = t.startDate && t.dueDate && (t.startTime || t.dueTime)
    ? diff(end,start)*1440+(t.dueTime ? minute(t.dueTime) : 1440)-minute(t.startTime) : 0
  return slot(day,at,duration > 0 ? duration : Math.min(t.estimateMinutes || 60,1440))
}
