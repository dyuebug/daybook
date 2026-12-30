import { weekNames } from '../../shared/preferences.js'
import { cn, date } from '../../shared/dates.js'
import { esc, icon } from '../../shared/ui.js'
import { financeLabel } from './finance.js'
import { reading } from '../health/trend.js'
import { almanac } from './almanac.js'
import { canDrag } from './gesture-time.js'
import { clockChanges, clockLayout, dayParts, minuteOf, weekBands } from './layout.js'
import { monthDays } from './range.js'

const weekdays = () => [...weekNames()].map(name => `<span class="${'六日'.includes(name) ? 'cv-weekend' : ''}">${name}</span>`).join('')
const hours = Array.from({ length: 24 }, (_, h) => String(h).padStart(2, '0'))
const percent = minute => (minute / 1440) * 100 + '%'
const color = item => item.source === 'task' ? 'var(--cw-task-color)' :
  /^#[a-f0-9]{6}$/i.test(item.color) ? item.color : 'var(--green)'
const hint = text => `title="${esc(text)}" aria-label="${esc(text)}"`
const state = (m, day) => `aria-pressed="${m.day === day}"${m.today === day ? ' aria-current="date"' : ''}`

export function healthValue(item) {
  const h=item.health
  if (h.metric==='med') return item.status==='done'?'已服用':'待服用'
  return reading(h.value,h.secondary)+' '+h.unit
}

function when({ item, before, after, fold }) {
  if (item.finance) return financeLabel(item)
  if (item.countdown) return [item.countdown.repeatType === 'lunar' ? '农历' : '公历', item.countdown.milestone].filter(Boolean).join(' · ')
  if (item.health) return [item.clock,healthValue(item)].filter(Boolean).join(' ')
  if (item.habit) {
    const {goal,progress,periodDone,daily} = item.habit.day
    const weekly = goal.kind === 'weekly'
    const target = (['limit','quit'].includes(goal.recordType) ? '≤' : '') + goal.target + (goal.unit || '')
    if (item.status === 'future') return (weekly ? '周目标 ' : '目标 ') + target
    return (weekly ? '今日 '+daily+' · 本周 ' : '') + progress + '/' + target + (periodDone ? ' 达标' : '')
  }
  if (item.source === 'task' && item.allDay) {
    const role = {deadline:'截止',target:'开始',preview:'预览'}[item.timeKind]
    return [item.clock,role].filter(Boolean).join(' ')
  }
  if (item.source !== 'event' && item.source !== 'task' && item.source !== 'focus') {
    const kind = { deadline: '截止', target: '目标', business: '记录' }[item.timeKind]
    return [item.clock, kind].filter(Boolean).join(' ')
  }
  if (item.allDay) return '全天'
  const start = before ? '00:00' : item.start.slice(11, 16)
  if (!item.end) return start
  const end = after || item.end.slice(11, 16) === '00:00' ? '24:00' : item.end.slice(11, 16)
  const offset = fold || item.start.slice(19) !== item.end.slice(19)
  return offset ? start + ' ' + item.start.slice(19) + '–' + end + ' ' + item.end.slice(19) : start + '–' + end
}

export function card(m, part, kind, style = '', continues = part.after, row = 0) {
  const { item, day, before } = part
  const task = item.source === 'task'
  const source = item.finance ? '账本' : task ? (item.timeKind === 'planned' ? '计划执行' : '待办') : m.labels[item.source] || item.source
  const done = item.habit ? item.habit.day.state === 'done' : item.status === 'done'
  const priority = task && item.priority ? ['','低','中','高'][item.priority] : ''
  const name = item.title || source
  const time = when(part)
  const description = [source, priority && priority+'优先级', name, before && '延续', time, continues && '跨天',
    item.recurring && '重复', done && '已完成'].filter(Boolean).join('，')
  const compact = kind === 'strip'
  const move = kind !== 'entry' && canDrag(item, m.zone)
  const resize = (kind === 'block' || (compact && item.allDay)) && canDrag(item, m.zone, true)
  const handle = edge => resize ? `<span aria-hidden="true" data-cv-resize="${edge}"></span>` : ''
  const help = move ? '，可拖动改期或点击编辑' : kind !== 'entry' && item.source === 'event' &&
    item.capabilities?.move ? '，请设置具名日历时区以启用拖动，或点击编辑' : ''
  const brief = item.finance ? (item.timeKind==='planned'?'计划':'实际') : item.allDay ? (task ? time : item.countdown?.repeatType === 'lunar' ? '农历' : item.clock) : !before && item.start.slice(11, 16)
  const label = compact ? brief : time
  const shortRole = compact && task && item.allDay ? time.split(' ').at(-1) : ''
  const short = kind === 'block' && part.bottom - part.top < 40
  // 时间轴跨日标识与钟点同行，避免占用短时段的标题行。
  const startMarker = before ? '‹ ' : ''
  const endMarker = continues ? ' ›' : ''
  const clock = kind === 'block' ? startMarker + label + endMarker : label
  const shortMarker = short && (before || continues) ? (before ? '‹ ' : '› ') : ''
  return `<button type="button" class="cv-card cv-${kind}${done ? ' cv-done' : ''}${short ? ' cv-short' : ''}"
    data-cw-open="${esc(item.key)}" data-cw-date="${day}" ${hint(description + help)} style="--cv-color:${color(item)};${style}"
    ${move ? 'data-cv-move' : ''}
    ${compact ? `data-cv-row="${row + 1}"` : ''}>
    ${before && kind !== 'block' ? '<span>‹</span>' : ''}
    ${clock ? `<span class="cv-when">${esc(clock)}</span>` : ''}
    ${shortRole ? `<span class="ct-role">${esc(shortRole)}</span>` : ''}
    ${kind === 'block' ? `<span class="cv-start">${startMarker}${esc(time.slice(0, 5))}${endMarker}</span>` : ''}
    <span class="cv-name">${shortMarker}${(task || item.habit?.day.state === 'done') && done ? icon('check',12) : ''}${item.recurring ? icon('repeat-2', 12) : ''}${priority ? `<span class="ct-priority">${priority} · </span>` : ''}${esc(name)}</span>
    ${continues && kind !== 'block' ? '<span>›</span>' : ''}
    ${kind === 'entry' ? `<small>${esc(source)}</small>` : ''}
    ${before ? '' : handle('start')}${continues ? '' : handle('end')}
  </button>`
}

function bands(m, groups, max) {
  const placed = weekBands(groups, max)
  const strips = placed.map(({ part, from, to, row, continues }) =>
    card(m, part, 'strip', `grid-area:${row + 1}/${from + 1}/${row + 2}/${to + 2}`, continues, row)).join('')
  const overflow = groups.map((parts, i) => {
    if (!parts.length) return ''
    const day = parts[0].day
    const rows = placed.filter(span => span.from <= i && span.to >= i)
    const counts = Array.from({ length: max }, (_, row) => {
      const hidden = parts.length - rows.filter(slot => slot.row <= row).length
      return hidden ? `<span class="cv-count-${row + 1}">+${hidden} 项</span>` : ''
    }).join('')
    return `<button type="button" class="cv-more" data-cw-day="${day}" style="grid-column:${i + 1}"
      ${hint(cn(day) + '，查看全部 ' + parts.length + ' 项')}><span class="cv-total">${parts.length} 项</span>${counts}</button>`
  }).join('')
  return `<div class="cv-strips">${strips}</div><div class="cv-overflow">${overflow}</div>`
}

function dayInfo(m, day, parts) {
  const { moon, events, schedule } = almanac(day)
  const counts = new Map()
  for (const { item } of parts) counts.set(item.source, (counts.get(item.source) || 0) + 1)
  const tally = [...counts].map(([key, n]) => (m.labels[key] || key) + ' ' + n)
  const rest = schedule?.type === 'rest'
  const description = [cn(day), day === m.today && '今天', moon?.date, ...events,
    schedule && schedule.name + (rest ? '放假' : '补班'), ...tally].filter(Boolean).join('，')
  const marker = schedule ? `<small class="${rest ? 'cv-rest' : 'cv-work'}">${rest ? '休' : '班'}</small>` : ''
  const caption = `<span class="cv-lunar${events.length ? ' cv-festival' : ''}">${esc(events[0] || moon?.short)}</span>`
  return { description, marker, caption }
}

function create(m, day, time = '', change, tabStop) {
  if (change === 'gap') return `<span class="cv-gap" style="grid-row:${1 + minuteOf(time) / 30}">跳时</span>`
  if (!m.canCreate) return ''
  const fold = change === 'fold'
  const label = cn(day) + (time ? ' ' + time : ' 全天') + '，新建日程' +
    (fold ? '，重复钟点默认采用较早时刻' : '')
  return `<button type="button" class="cv-create" data-cw-create="${day}"
    ${time ? `data-cw-time="${time}" tabindex="${tabStop ? 0 : -1}"` : ''} aria-label="${label}">${fold ? '回拨 · 较早' : ''}</button>`
}

function monthCell(m, day, parts) {
  if (!day) return '<div class="cv-cell"></div>'
  const { description, marker, caption } = dayInfo(m, day, parts)
  const outside = m.day.slice(0, 7) !== day.slice(0, 7)
  return `<div class="cv-cell${[0,6].includes(date(day).getUTCDay()) ? ' cv-weekend' : ''}${outside ? ' cv-out' : ''}${day === m.day ? ' cv-selected' : ''}" data-cv-day="${day}">
    <button type="button" class="cv-date" data-cw-day="${day}" ${hint(description)} ${state(m, day)}>
      <b>${+day.slice(8)}</b>${marker}${caption}
    </button>
    ${create(m, day)}
  </div>`
}

function month(m) {
  const weeks = Array.from({ length: 6 }, (_, i) => {
    const days = m.days.slice(i * 7, i * 7 + 7)
    const groups = days.map(day => dayParts(day, m.byDay))
    return `<div class="cv-week">
      ${days.map((day, j) => monthCell(m, day, groups[j])).join('')}
      ${bands(m, groups, 4)}
    </div>`
  }).join('')
  return `<div data-cw-scroll class="cv-month"><div class="cv-weekdays">${weekdays()}</div>${weeks}</div>`
}

function clockHeading(m, day, parts) {
  if (!day) return '<div></div>'
  const { description, marker, caption } = dayInfo(m, day, parts)
  return `<button type="button" class="cv-date" data-cw-day="${day}" ${hint(description)} ${state(m, day)}>
    <span>周${'日一二三四五六'[date(day).getUTCDay()]}</span><b>${+day.slice(8)}</b>${marker}${caption}
  </button>`
}

function workHours({ prefs }, day) {
  const bit = (date(day).getUTCDay() + 6) % 7
  if (!(prefs?.workWeek & (1 << bit))) return ''
  return `<div class="cv-office" style="top:${percent(minuteOf(prefs.workStart))};bottom:${percent(1440 - minuteOf(prefs.workEnd))}"></div>`
}

function clockEvents(m, parts, changes) {
  const blocks = clockLayout(parts)
  const max = m.mode === 'day' ? 5 : 2
  return blocks.map(block => {
    const { group, lane, day, top, bottom } = block
    if (group.width > max) {
      if (group.collapsed) return ''
      group.collapsed = true
      return `<button type="button" class="cv-cluster" style="top:${percent(top)}" data-cw-day="${day}"
        ${hint(cn(day) + '，查看 ' + group.size + ' 项重叠安排')}>${group.size} 项安排</button>`
    }
    const style = `top:${percent(top)};height:${percent(bottom - top)};left:${100 * lane / group.width}%;width:${100 / group.width}%`
    block.fold = changes.get(Math.floor(block.start / 30) * 30) === 'fold'
    return card(m, block, 'block', style)
  }).join('')
}

function clockDay(m, day, parts) {
  if (!day) return '<div class="cv-column"></div>'
  const now = day === m.today && m.now ? minuteOf(m.now.slice(11, 16)) : null
  const changes = clockChanges(day, m.zone)
  // 每天只放一个时间格进 Tab 序列，其余格由方向键访问。
  const first = minuteOf(m.prefs?.workStart || '09:00')
  const times = hours.flatMap(h => [h + ':00', h + ':30'])
  const available = times.filter(time => changes.get(minuteOf(time)) !== 'gap')
  const initial = available.find(time => minuteOf(time) >= first) || available.at(-1)
  const slots = times.map(time => create(m, day, time, changes.get(minuteOf(time)), time === initial)).join('')
  return `<div class="cv-column" data-cv-day="${day}">
    ${workHours(m, day)}
    ${slots}
    ${clockEvents(m, parts, changes)}
    ${now !== null ? `<div class="cv-now" style="top:${percent(now)}"></div>` : ''}
  </div>`
}

function timeline(m) {
  const groups = m.days.map(day => dayParts(day, m.byDay))
  const all = groups.map(parts => parts.filter(part => part.item.allDay))
  const height = Math.min(2, Math.max(...all.map(parts => parts.length)))
  return `<div class="cv-clock" data-cw-scroll data-cw-clock style="--cv-days:${m.days.length}">
    <div class="cv-sheet">
      <div class="cv-head">
        <div class="cv-days"><small>日期</small>
          ${m.days.map((day, i) => clockHeading(m, day, groups[i])).join('')}
        </div>
        <div class="cv-full">
          <small>全天</small>
          <div class="cv-belt" style="--cv-rows:${height}">
            ${m.days.map(day => `<div data-cv-day="${day}">${day ? create(m, day) : ''}</div>`).join('')}
            ${bands(m, all, 2)}
          </div>
        </div>
      </div>
      <div class="cv-hours">
        <div class="cv-ticks">${hours.map(h => `<span>${h}:00</span>`).join('')}</div>
        ${m.days.map((day, i) => clockDay(m, day, groups[i])).join('')}
      </div>
    </div>
  </div>`
}

function year(m) {
  const months = Array.from({ length: 12 }, (_, i) => {
    const first = m.day.slice(0, 5) + String(i + 1).padStart(2, '0') + '-01'
    const days = monthDays(first).map(day => {
      if (day.slice(0, 7) !== first.slice(0, 7)) return '<span></span>'
      const count = Number(m.density?.[day]) || 0
      const { events, schedule } = almanac(day)
      const description = [cn(day), ...events, schedule?.name, count && count + ' 项'].filter(Boolean).join('，')
      const level = count > 4 ? 3 : count > 1 ? 2 : count ? 1 : 0
      return `<button type="button" data-cw-mode="day" data-cw-date="${day}" ${state(m, day)}
        class="cv-level-${level}${events.length || schedule ? ' cv-festival' : ''}" ${hint(description)}>${+day.slice(8)}</button>`
    }).join('')
    return `<div><button type="button" class="cv-month-title" data-cw-mode="month" data-cw-date="${first}">
        ${i + 1} 月${icon('chevron-right', 14)}
      </button><div class="cv-year-grid">${weekdays()}${days}</div></div>`
  }).join('')
  return `<div data-cw-scroll class="cv-year">${months}</div>`
}

function agenda(m) {
  const groups = m.days.map(day => {
    const parts = dayParts(day, m.byDay)
    if (!parts.length) return ''
    const { marker, caption, description } = dayInfo(m, day, parts)
    return `<div class="cv-agenda-group">
      <button type="button" class="cv-date" data-cw-day="${day}" ${state(m, day)} ${hint(description)}>
        <b>${+day.slice(8)}</b><span>${+day.slice(5, 7)} 月 · 周${'日一二三四五六'[date(day).getUTCDay()]}</span>${marker}${caption}
      </button>
      <div>${parts.map(part => card(m, part, 'entry')).join('')}</div>
    </div>`
  }).join('')
  return `<div data-cw-scroll class="cv-agenda">${groups ||
    `<div class="cv-empty">${icon('calendar-days', 30)}<b>这段时间没有可显示的条目</b><span>可切换日期或调整日历和图层</span></div>`}</div>`
}

export function renderView(model) {
  switch (model.mode) {
    case 'month': return month(model)
    case 'year': return year(model)
    case 'agenda': return agenda(model)
    default: return timeline(model)
  }
}
