import { api, knowledgeScope } from '../../shared/api.js'
import { displayTime } from '../../shared/preferences.js'
import { esc } from '../../shared/ui.js'
import { clockZone, segment } from '../calendar/layout.js'
import { validDay, windowFor } from '../calendar/range.js'

const labels = {
  event: '日程', task: '待办', focus: '实际专注', habit: '习惯', count: '倒数日',
  note: '备忘录', knowledge: '知识库', health: '健康', financeSummary: '账本',
}

function selection(instance) {
  let saved
  try { saved = JSON.parse(localStorage.getItem('daybook.calendar.v2.' + instance)) } catch {}
  const layers = Array.isArray(saved?.layers) ? saved.layers : ['task', 'habit', 'count', 'note', 'focus']
  const hidden = new Set(Array.isArray(saved?.hidden) ? saved.hidden : [])
  const sources = Object.keys(labels).filter(key =>
    key === 'event' || layers.includes(key === 'financeSummary' ? 'finance' : key))
  return { sources, hidden }
}

async function readScope(signal) {
  if (!knowledgeScope()) await api('knowledge/scope', undefined, undefined, signal)
  return knowledgeScope()
}

// 省略 zone 时范围接口在同一个读事务中使用用户日历时区。只有隐藏日历时才需要查可见 ID。
export async function loadTimeline({ day, instance, signal, scope = readScope }) {
  signal?.throwIfAborted()
  if (!instance || !validDay(day)) throw new Error('缺少有效的日历实例或日期')
  const { sources, hidden } = selection(instance)
  const params = { ...windowFor([day]), instance }
  async function get(path, query) {
    signal?.throwIfAborted()
    const result = await api('calendar/' + path + '?' + new URLSearchParams(query), undefined, undefined, signal)
    if (result?.instance !== instance) {
      throw Object.assign(new Error('日历实例已改变，请刷新页面'), { code: 'INSTANCE_CONFLICT' })
    }
    return result
  }
  if (hidden.size) {
    const { calendars } = await get('calendars', { instance })
    params.calendarIds = calendars.map(c => c.id).filter(id => !hidden.has(id)).join(',')
  }
  const read = names => get('range', { ...params, sources: names.join(',') })
  let page, owner
  if (sources.includes('knowledge')) {
    try {
      owner = await scope(signal)
      if (owner?.instanceId && knowledgeScope() === owner) page = await read(sources)
    } catch (e) {
      if (signal?.aborted || e.message === 'PAIR' || e.code === 'INSTANCE_CONFLICT') throw e
    }
  }
  if (!page) page = await read(sources.filter(key => key !== 'knowledge'))
  if (!Array.isArray(page.items) || !page.zone || !Number.isFinite(Date.parse(page.now))) {
    throw new Error('日历时间轴数据不完整')
  }
  const failed = new Set(sources.filter(key => page.layers?.[key] !== 'ok'))
  if (sources.includes('knowledge') && (!owner || knowledgeScope() !== owner ||
      page.items.some(i => i.source === 'knowledge' && i.knowledge?.instanceId !== owner.instanceId))) {
    failed.add('knowledge')
  }
  const unique = new Map()
  for (const item of page.items) {
    if (!sources.includes(item.source) || failed.has(item.source) || hidden.has(item.calendarId)) continue
    const part = segment(item, day)
    if (part && item.key) unique.set(item.key, part)
  }
  const timed = [], marks = []
  for (const part of unique.values()) (part.item.allDay ? marks : timed).push(part)
  timed.sort((a, b) => Date.parse(a.item.start) - Date.parse(b.item.start))
  // 未完成的截止标记优先，开始与截止是任务时区的日期，不与日历时区的时间块混排。
  const rank = i => i.status === 'done' ? 4 : i.timeKind === 'deadline' ? 0 : i.source === 'event' ? 1 : 2
  marks.sort(({ item: a }, { item: b }) =>
    rank(a) - rank(b) || (a.clock || '24:00').localeCompare(b.clock || '24:00'))
  const unavailable = [...failed].map(key => labels[key])
  if (!page.complete && !failed.size) unavailable.push('部分')
  return { day, instance, timed, marks, unavailable, owner, zone: page.zoneName || page.zone, now: page.now, at: performance.now() }
}

function timeAt(now, zone, at) {
  const time = Date.parse(now) + Math.floor((performance.now() - at) / 1000) * 1000
  // Local 是服务器本地时间，不能回退到设备时区。
  const offset = clockZone(zone)?.offset(time) ?? (Date.parse(now.slice(0, 19) + 'Z') - Date.parse(now))
  const wall = new Date(time + offset).toISOString()
  return { time, day: wall.slice(0, 10), clock: displayTime(wall.slice(11, 16)) }
}

function entry({ item, day, before, after, end }, next, instance) {
  const task = item.source === 'task'
  const role = task ? ({ planned: '计划执行', deadline: '截止', target: '开始', preview: '预览' })[item.timeKind]
    : item.source === 'event' ? '日程' : labels[item.source]
  const target = item.source === 'event' ? '/event/' + [instance, item.sourceId, item.occurrenceId].map(encodeURIComponent).join('/')
    : task && /^[1-9]\d*$/.test(item.sourceId) ? '/task/' + item.sourceId : ''
  const start = item.allDay ? item.clock || '全天' : before ? '00:00' : item.start.slice(11, 16)
  const until = !item.allDay && item.end ? end === 1440 ? '24:00' : displayTime(item.end.slice(11, 16)) : ''
  const zone = task && item.clock ? ' · ' + (item.timezone === 'Local' ? '服务器本地时间' : item.timezone) : ''
  const span = before && after ? ' · 跨日延续' : before ? ' · 从上日延续' : after ? ' · 延续至次日' : ''
  const title = item.source === 'focus' ? item.focus?.taskTitle || '自由专注' : item.title
  return `<a class="ht-entry ht-${esc(item.timeKind)}" href="#calendar/day/${esc(day + target)}">
    <span class="ht-clock">${esc(displayTime(start))}${until ? '<small>' + esc(until) + '</small>' : ''}</span>
    <span class="ht-title"><span>${esc(title)}</span><small>${next ? '<b>下一项 · </b>' : ''}${esc(role + zone + span)}${item.status === 'done' ? ' · 已完成' : ''}</small></span>
  </a>`
}

export function renderTimeline({ day, instance, timed, marks, unavailable, owner, zone, now, at }) {
  if (owner && owner !== knowledgeScope() && !unavailable.includes(labels.knowledge)) {
    timed = timed.filter(p => p.item.source !== 'knowledge')
    marks = marks.filter(p => p.item.source !== 'knowledge')
    unavailable = [...unavailable, labels.knowledge]
  }
  const current = timeAt(now, zone, at)
  const today = day === current.day
  const next = today && timed.find(({ item }) => item.timeKind === 'planned' &&
    item.status !== 'done' && Date.parse(item.start) > current.time)
  const pivot = today ? timed.filter(p => Date.parse(p.item.start) <= current.time).length : 0
  const first = Math.max(0, Math.min(pivot - 2, timed.length - 5))
  const visible = timed.slice(first, first + 5)
  if (next && !visible.includes(next)) visible[visible.length - 1] = next
  const rows = visible.map(p => entry(p, p === next, instance))
  if (today) rows.splice(pivot - first, 0,
    `<div class="ht-now" aria-current="time">${esc(current.clock)} 现在</div>`)
  const points = marks.slice(0, Math.max(3, 6 - visible.length))
  if (points.length && rows.length) {
    const heading = points.some(p => p.item.timeKind === 'deadline') ? '截止与全天事项' : '全天与其他事项'
    rows.push(`<div class="ht-marks">${heading}</div>`)
  }
  const more = timed.length - visible.length + marks.length - points.length
  const warning = unavailable.length ? `<div class="ht-warning" role="status">${esc(unavailable.join('、'))}图层暂不可用
    <button type="button" class="line" data-home-refresh="timeline">重试</button></div>` : ''
  const empty = !unavailable.length && !timed.length && !marks.length ? '<p>这一天暂无安排</p>' : ''
  return `<div class="home-timeline">${warning}${rows.join('')}${points.map(p => entry(p, false, instance)).join('')}${empty}
    <a class="ht-more" href="#calendar/day/${esc(day)}"><span>${esc(zone === 'Local' ? '服务器本地时间' : zone)}</span>
    <b>${more ? '另有 ' + more + ' 项 · ' : ''}查看日历 ›</b></a></div>`
}
