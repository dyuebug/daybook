import { cn, date, diff } from '../../shared/dates.js'
import { esc, icon } from '../../shared/ui.js'
import { clock, firstDay, lastDay, minute } from './calendar-time.js'
import { segment } from '../calendar/layout.js'

const weekdays = '日一二三四五六'
const priorities = ['无优先级','低优先级','中优先级','高优先级']
const percent = n => (100*n/1440)+'%'
const valid = day => day >= firstDay && day <= lastDay

// 保留原首段键。跨日续段仍指向同一块，其他执行段按独立 ID 查找。
export const calendarKey = t => t.preview ? 'p'+t.sourceId+'-'+t.ordinal :
  t.execution ? 'b'+t.id+(t.blockId && !t.primaryBlock ? '-'+t.blockId : '') : String(t.id)

// 同时填写了两个日期时，缺失的起止时刻分别按当天开始、当天结束处理。
// 与后端 Schedule.Normalize 一致，同日零长度的历史数据仍作为单时刻展示。
function singlePoint(t) {
  return !t.startDate || !t.dueDate ||
    (t.startDate === t.dueDate && (t.startTime || '00:00') === t.dueTime)
}

// 时钟来自任务个人时区。按钟面分钟切片，全天日期包含最后一天，时间段不含结束时刻。
export function spans(t,day) {
  const first = t.startDate || t.dueDate
  const last = t.dueDate || t.startDate
  if (!first || first > day || day > last) return null
  if (!t.startTime && !t.dueTime) return {allDay:true}
  if (singlePoint(t)) {
    // 单时刻仅用估时占位，没有估时则按一小时绘制。保持任务本身的单端点语义。
    const start = minute(t.startTime || t.dueTime)
    return {allDay:false,start,end:Math.min(1440,start+(t.estimateMinutes || 60))}
  }
  const start = day === first && t.startTime ? minute(t.startTime) : 0
  const end = day === last && t.dueTime ? minute(t.dueTime) : 1440
  return end > start ? {allDay:false,start,end} : null
}

function segmentLabel({task:t,day,allDay,start,end}) {
  if (t.execution) {
    const offsets = t.blockStart.slice(19)!==t.blockEnd.slice(19)
    const before = day > t.blockStart.slice(0,10)
    return (before?'续 · ':'')+clock(start)+(offsets ? ' '+t.blockStart.slice(19) : '')+'–'+clock(end)+(offsets ? ' '+t.blockEnd.slice(19) : '')
  }
  const before = t.startDate && t.startDate < day
  const after = t.dueDate && t.dueDate > day && !(diff(t.dueDate,day) === 1 && t.dueTime === '00:00')
  let label = '全天'
  if (!allDay) {
    label = singlePoint(t) ? clock(start)+(t.dueTime ? ' 截止' : ' 开始') : clock(start)+'–'+clock(end)
  }
  return (before ? '续 · ' : '')+label+(after ? ' · 跨天' : '')
}

function groupedDays(items,days,lists,blocks) {
  const catalog = new Map(lists.map(l => [l.id,l]))
  const groups = days.map(day => ({day,events:[]}))
  for (const task of items) {
    const first = task.startDate || task.dueDate
    const last = task.dueDate || task.startDate
    if (!first || first > days.at(-1) || last < days[0] || task.archivedAt || task.deletedAt) continue
    const list = catalog.get(task.listId)
    for (let i = first <= days[0] ? 0 : diff(first,days[0]); i < days.length && days[i] <= last; i++) {
      const day = days[i]
      const part = spans(task,day)
      if (part) groups[i].events.push({task,day,list,...part})
    }
  }
  // 执行区间由服务器换算到任务时区。独立切段，不能改写任务原始开始或截止。
  for (const task of blocks) {
    const span = {start:task.blockStart,end:task.blockEnd}
    const list = catalog.get(task.listId)
    for (const group of groups) {
      const part = segment(span,group.day)
      if (part) group.events.push({task,list,day:group.day,start:part.start,end:part.end,after:part.after})
    }
  }
  for (const {events} of groups) events.sort((a,b) =>
    Number(b.allDay)-Number(a.allDay) || a.start-b.start || b.end-a.end ||
    b.task.priority-a.task.priority || a.task.id-b.task.id)
  return groups
}

// 左闭右开扫描，累加有安排的分钟数。相邻但不相交的任务不计为冲突。
function summary(events) {
  let total = 0, last
  for (const e of events) {
    if (e.task.status === 'done') continue
    if (last && last.end > e.start) last.conflict = e.conflict = true
    total += Math.max(0,e.end-Math.max(e.start,last?.end || 0))
    if (!last || e.end > last.end) last = e
  }
  return {total,conflicts:events.filter(e=>e.conflict).length}
}

// 按显示高度分配列，短记录的最小可点击区域也不会互相遮挡。每个连通组独立平分宽度。
function arrange(events) {
  for (const e of events) {
    e.top = Math.min(e.start,1420)
    e.bottom = Math.max(e.top+20,e.end)
  }
  const endings = [...events].sort((a,b)=>a.bottom-b.bottom)
  const free = []
  let index = 0, group, widest = 1
  for (const [i,e] of events.entries()) {
    while (index < i && endings[index].bottom <= e.top) free.push(endings[index++].lane)
    if (index === i) {
      group = {width:0}
      free.length = 0
    }
    e.group = group
    e.lane = free.length ? free.pop() : group.width++
    widest = Math.max(widest,group.width)
  }
  return widest
}

function eventHTML(e,kind) {
  const {task:t,list,day} = e
  const name = t.title || '未命名任务'
  const timed = kind === 'block'
  const agenda = kind === 'entry'
  const done = t.status === 'done'
  const label = segmentLabel(e)
  const listColor = /^#[0-9a-f]{6}$/i.test(list?.color) ? list.color : 'var(--green)'
  const description = [t.execution && '计划执行',t.preview && '重复预览', done && '已完成', name, label,
    e.conflict && '时间冲突',list?.name,priorities[t.priority]].filter(Boolean).join('，')
  const style = timed ? `;top:${percent(e.top)};height:${percent(e.bottom-e.top)};left:${100*e.lane/e.group.width}%;width:${100/e.group.width}%` : ''
  const short = timed && e.bottom-e.top < 40
  const classes = ['tc-event','tc-'+kind,t.preview && 'tc-preview',done && 'tc-done',
    short && 'tc-short',e.conflict && 'tc-overlap'].filter(Boolean).join(' ')
  const editable = !t.preview && !(t.execution && done)
  const resize = timed && editable && (t.execution ? !e.after : !t.dueDate || t.dueDate === day ||
    (t.dueTime === '00:00' && diff(t.dueDate,day) === 1))
  const action = t.execution ? '调整执行时间' : '调整开始和截止'
  const text = `<span class="tc-when">${esc(label)}</span>
      <span class="tc-name">${t.execution ? '<b>执行</b>' : t.preview ? '<b>预览</b>' : t.repeating ? icon('repeat-2',12) : ''}${esc(name)}</span>`
  return `<div class="${classes}" data-cal-key="${calendarKey(t)}"${t.execution?' data-cal-block':''} data-p="${t.priority || 0}" style="--tc-list:${listColor}${style}">
    <button type="button" data-cal-open ${editable ? 'data-cal-drag' : ''} aria-label="${esc(description)}" title="${esc(description)}">
      ${timed ? '<span class="tc-caption">'+text+'</span>' : text}
      ${agenda && list ? '<span class="tc-list">'+esc(list.name)+'</span>' : ''}
    </button>
    ${editable ? `<button type="button" data-cal-plan aria-label="${action} ${esc(name)}" title="${action}">${icon('calendar-clock',15)}</button>` : ''}
    ${resize ? '<span data-cal-resize aria-hidden="true"></span>' : ''}
  </div>`
}

function dateButton(day,ctx,month = false) {
  const weekday = weekdays[date(day).getUTCDay()]
  const label = month ? '' : '<span>周'+weekday+'</span>'
  return `<button type="button" data-cal-date="${day}" aria-label="${cn(day)}"
    ${day === ctx.today ? 'aria-current="date"' : ''} ${day === ctx.date ? 'class="tc-picked"' : ''}>
    ${label}<b>${+day.slice(-2)}</b></button>`
}

function monthGrid(groups,ctx) {
  const start = date(groups[0].day).getUTCDay()
  const headers = groups.slice(0,7).map((_,i)=>'<div>周'+weekdays[(start+i)%7]+'</div>').join('')
  const cells = groups.map(({day,events})=>{
    if (!valid(day)) return '<div class="tc-cell tc-out"></div>'
    const outside = day.slice(0,7) !== ctx.date.slice(0,7)
    const counts = [1,2,3].map(n=>events.length > n ? `<span class="tc-count${n}">+${events.length-n}</span>` : '').join('')
    const more = counts ? `<button type="button" class="tc-more${Math.min(4,events.length)}" data-cal-more="${day}" aria-label="查看 ${day} 的全部 ${events.length} 项">${counts}</button>` : ''
    const visible = events.filter(e=>e.task.status !== 'done')
    if (visible.length < 3) visible.push(...events.filter(e=>e.task.status === 'done').slice(0,3))
    return `<div class="tc-cell${outside ? ' tc-out' : ''}" data-cal-day="${day}">
      ${dateButton(day,ctx,true)}
      ${visible.slice(0,3).map(e=>eventHTML(e,'chip')).join('')}
      ${more}
    </div>`
  }).join('')
  return `<div class="tc-month"><div class="tc-weekdays">${headers}</div><div class="tc-cells">${cells}</div></div>`
}

function agendaRows(groups,ctx) {
  return '<div class="tc-agenda">'+groups.filter(g=>valid(g.day)).map(({day,events})=>{
    const label = day === ctx.today ? '今天' : +day.slice(5,7)+'月'
    return `<div class="tc-group" data-cal-day="${day}">
      <div class="tc-heading">${dateButton(day,ctx)}<strong>${label}</strong><span>${events.length} 项</span>
        <button type="button" data-cal-day="${day}" aria-label="添加 ${day} 的任务">${icon('plus',18)}</button>
      </div>
      ${events.map(e=>eventHTML(e,'entry')).join('')}
    </div>`
  }).join('')+'</div>'
}

const axis = Array.from({length:24},(_,hour)=>'<span>'+clock(hour*60)+'</span>').join('')

function timeline(groups,ctx) {
  const single = ctx.mode === 'day'
  const dates = [], allDay = [], columns = [], widths = []
  let summaryHTML = '', rows = 0
  for (const {day,events} of groups) {
    if (!valid(day)) continue
    const blocks = events.filter(e=>!e.allDay)
    rows = Math.max(rows,events.length-blocks.length)
    const legacy = summary(blocks.filter(e=>!e.task.execution))
    const planned = summary(blocks.filter(e=>e.task.execution))
    const conflicts = legacy.conflicts+planned.conflicts
    const widest = arrange(blocks)
    widths.push(Math.max(single ? 140 : 108,widest*102))
    const current = day === ctx.today
    const now = current && ctx.now ? `<div class="tc-now" style="top:${percent(minute(ctx.now))}" aria-label="现在 ${ctx.now}"></div>` : ''
    if (single) {
      const duration = total => total >= 60 ? Math.floor(total/60)+' 小时'+(total%60 ? ' '+total%60+' 分' : '') : total+' 分钟'
      const summaryText = planned.total ? '计划执行 '+duration(planned.total) : '已排 '+duration(legacy.total)
      summaryHTML = `<span class="tc-total" title="${planned.total?'未完成执行计划按钟面合并重叠区间':'未完成任务起止的估算，单时刻按估时或 60 分钟计算'}">${summaryText}</span>`+
        (conflicts ? `<strong class="tc-conflict">${conflicts} 项时间冲突</strong>` : '')
    }
    dates.push(`<div class="tc-day">${dateButton(day,ctx)}${summaryHTML}</div>`)
    allDay.push(`<div data-cal-day="${day}">${events.filter(e=>e.allDay).map(e=>eventHTML(e,'chip')).join('')}</div>`)
    columns.push(`<div data-cal-time="${day}"${current ? ' class="tc-today"' : ''}>
      ${blocks.map(e=>eventHTML(e,'block')).join('')}${now}</div>`)
  }
  const tracks = widths.map(n=>'minmax('+n+'px,1fr)').join(' ')
  return `<div class="tc-timeline" tabindex="0" aria-label="${single ? '单日' : '一周'}时间轴">
    <div class="tc-track" style="--tc-tracks:${tracks};--tc-rows:${rows};--tc-min:${widths.reduce((a,b)=>a+b,0)}px">
      <div class="tc-head">
        <div class="tc-dates"><div class="tc-axis">${icon('clock-3',16)}</div>${dates.join('')}</div>
        <div class="tc-allday"><div class="tc-axis">全天</div><div class="tc-allday-items">${allDay.join('')}</div></div>
      </div>
      <div class="tc-hours"><div class="tc-axis">${axis}</div>${columns.join('')}</div>
    </div>
  </div>`
}

export function renderCalendar(ctx) {
  const groups = groupedDays(ctx.items,ctx.days,ctx.lists || [],ctx.blocks || [])
  if (ctx.mode === 'month') return monthGrid(groups,ctx)
  if (ctx.mode === 'agenda') return agendaRows(groups,ctx)
  return timeline(groups,ctx)
}
