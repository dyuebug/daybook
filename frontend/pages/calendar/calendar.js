import { weekNames } from '../../shared/preferences.js'
import { groupBy, kinds, label, s } from '../../shared/state.js'
import { add, cn, date, diff } from '../../shared/dates.js'
import { btn, empty, icon } from '../../shared/ui.js'
import { row } from '../../shared/record-row.js'
import { almanac, fortune, yearProgress } from './almanac.js'
import { covered, nextHoliday } from './holidays.js'

const shortDate = (d) => `${+d.slice(5, 7)}月${+d.slice(8)}日`
function marker(schedule) {
  if (!schedule) return ''
  return schedule.type === 'rest' ? '<span class="rest">休</span>' : '<span class="work">班</span>'
}

function cell(day, info, metrics) {
  const { moon, events, schedule } = info
  const today = day === s.today
  const classes = [
    day === s.day && 'chosen',
    today && 'now',
    day.slice(0, 7) !== s.month.slice(0, 7) && 'out',
    events.length && 'festival',
    [6, 0].includes(date(day).getUTCDay()) && 'weekend',
  ]
    .filter(Boolean)
    .join(' ')
  const dots = metrics.map((m) => `<i class="${m.kind}" title="${label(m.kind)} ${m.n}"></i>`).join('')
  const title = [
    cn(day),
    today && '今天',
    moon?.date,
    ...events,
    schedule && schedule.name + (schedule.type === 'rest' ? '放假' : '补班'),
    ...metrics.map((m) => label(m.kind) + ' ' + m.n),
  ]
    .filter(Boolean)
    .join('，')
  return `<button type="button" data-act="day:${day}" class="${classes}" title="${title}"
      aria-label="${title}" aria-pressed="${day === s.day}" ${today ? 'aria-current="date"' : ''}>
      <b>${+day.slice(8)}</b>${marker(schedule)}
      <span class="day-caption">${events[0] || moon?.short || ''}</span>
      <div>${dots}</div></button>`
}

function holidayInfo(day, schedule) {
  if (!covered(day)) return '<small>本年度放假调休安排暂未收录</small>'
  if (schedule) {
    const { start, end, type, name } = schedule
    const range = shortDate(start) + (start === end ? '' : '至' + shortDate(end))
    const text = type === 'rest' ? `${name}放假 · 共 ${diff(end, start) + 1} 天` : `${name}调休 · 补班日`
    return `<div class="holiday-line">${marker(schedule)}<b>${text}</b></div>
      <small>假期为 ${range}</small>`
  }
  const next = nextHoliday(day)
  if (!next) return '<small>本年度已收录假期已结束</small>'
  return btn(
    'day:' + next.start,
    icon('calendar-clock', 17) +
      `距${next.name}假期还有 <b>${diff(next.start, day)} 天</b>` +
      icon('chevron-right', 16),
    'holiday-line',
    '查看' + next.name + '假期 · ' + next.start,
  )
}

export function details(day, { moon, events, schedule }, today = s.today) {
  const { ordinal, length, percent } = yearProgress(day)
  const { theme, message, good, avoid, color, hex, number } = fortune(day)
  const heading = day === today ? '今日运势' : '当日运势'
  return `<section class="almanac" aria-live="polite">
    <div class="date-leaf">
      <strong>${+day.slice(8)}</strong>
      <div><h2>${+day.slice(5, 7)}月 · 星期${'日一二三四五六'[date(day).getUTCDay()]}</h2>
      <small>${moon ? '农历' + moon.date + ' · ' + moon.year : '此日期暂无农历资料'}</small></div>
    </div>
    <div class="day-info">
      ${events.length ? `<div class="festivals">${events.map((name) => `<b>${name}</b>`).join('')}</div>` : ''}
      ${holidayInfo(day, schedule)}
      <div class="year-detail"><small>本年第 ${ordinal} / ${length} 天</small><small>全年 ${percent}%</small></div>
      <div class="progress"><i style="width:${percent}%"></i></div>
    </div>
    <div class="fortune">
      <div class="section-title">${icon('sparkle', 20)}<h2>${heading}</h2><small>仅供娱乐</small></div>
      <strong>${theme}</strong><p>${message}</p>
      <div class="suggestions"><b>宜</b>${good}<b>忌</b>${avoid}</div>
      <div class="luck">幸运色 <i style="background:${hex}"></i>${color}<span>幸运数字 <b>${number}</b></span></div>
    </div>
  </section>`
}

export function calendar(metrics, start) {
  const byDay = groupBy(metrics, 'date')
  const days = Array.from({ length: 42 }, (_, i) => add(start, i))
  const info = new Map(days.map((d) => [d, almanac(d)]))
  return `<div class="month-layout">
    <section class="calendar"><div class="section-title"><h2>${btn('jump', s.month.slice(0,4) + '年' + +s.month.slice(5,7) + '月' + icon('chevron-down', 16), 'jump', '跳转到指定日期')}</h2>
    ${btn('prev', icon('chevron-left'), 'line', '上个月')}${btn('today', '今天', 'line')}${btn('next', icon('chevron-right'), 'line', '下个月')}</div>
    <div class="grid">${[...weekNames()].map((x) => `<small class="${'六日'.includes(x) ? 'weekend' : ''}">${x}</small>`).join('')}
      ${days.map((d) => cell(d, info.get(d), byDay(d))).join('')}
    </div>
    <div class="legend">${kinds.map((k) => `<span><i class="${k}"></i>${label(k)}</span>`).join('')}</div></section>
    ${details(s.day, info.get(s.day))}
    </div>
    <section class="agenda"><div class="section-title"><h2>${cn(s.day)}</h2>${btn('new:choose', icon('plus') + '新增', 'soft')}</div>
    ${s.rows.map((r) => row(r)).join('') || empty('calendar', '这一天还没有安排')}</section>`
}
