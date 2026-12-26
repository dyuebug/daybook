import { esc, icon } from '../../shared/ui.js'
import { cn } from '../../shared/dates.js'
import { almanac } from '../calendar/almanac.js'
import { describe } from './dates.js'
import { specialDates } from './milestones.js'
import { defaultCalendar } from './workdays.js'
import { gridSummary } from './time-grid-view.js'

export const countingModes = { natural: '自然日', workday: '工作日', custom: '自定义星期规则' }
export function weekdayText(days) {
  if (days.length === 7) return '每天'
  const labels = days.map((day) => '周' + '一二三四五六日'[day - 1])
  if (days.length >= 3 && days.at(-1) - days[0] === days.length - 1) return labels[0] + '至' + labels.at(-1)
  return labels.join('、')
}

export const types = {
  normal: '普通事件',
  birthday: '生日',
  anniversary: '纪念日',
  exam: '考试',
  holiday: '节假日',
  travel: '旅行',
  goal: '目标计划',
  custom: '自定义事件',
}
export const repeats = {
  none: '不重复',
  weekly: '每周',
  monthly: '每月',
  yearly: '每年',
  interval: '自定义间隔',
  lunar: '每年（农历）',
}
export const backgrounds = { landscape: '远山', soft: '柔色', solid: '纯色', image: '自定义图片' }
export const color = (value) => (/^#[0-9a-f]{6}$/i.test(value) ? value : '#147457')
export const categoryName = (categories, id) => categories.find((c) => c.id === id)?.name || '未分类'
export const options = (items, value) =>
  Object.entries(items)
    .map(
      ([key, text]) =>
        `<option value="${esc(key)}" ${String(value) === key ? 'selected' : ''}>${esc(text)}</option>`,
    )
    .join('')
export function control(action, text, symbol = '', cls = 'plain', compact = false) {
  return `<button type="button" class="${cls}" data-cd="${action}" title="${text}" aria-label="${text}">${symbol ? icon(symbol, 18) : ''}${compact ? '' : text}</button>`
}
export const repeatText = (e) =>
  e.repeatType === 'interval' ? '每 ' + e.repeatInterval + ' 天' : repeats[e.repeatType]
export function reminderText(e) {
  if (!e.remind) return '不提醒'
  const timing = e.reminderDays ? '提前 ' + e.reminderDays + ' 天' : '当天'
  return timing + ' ' + e.time + (e.archived ? '（归档暂停）' : '')
}

function image(e, large) {
  return e.background === 'image' && e.hasImage
    ? `<img alt="" class="cd-image" data-picture="id=${e.id}${large ? '' : '&amp;thumb=1'}">`
    : ''
}
function marks(e) {
  return (
    (e.pinned ? '<span title="置顶" aria-label="置顶">' + icon('pin', 15) + '</span>' : '') +
    (e.repeatType !== 'none'
      ? '<span title="' + repeatText(e) + '">' + icon('repeat-2', 16) + '</span>'
      : '') +
    (e.remind && !e.archived
      ? '<span title="' + esc(reminderText(e)) + '">' + icon('bell', 15) + '</span>'
      : '')
  )
}
function milestoneName(e) {
  const calendar = e.repeatType === 'lunar' ? '农历' : ''
  return calendar + (e.eventType === 'birthday' ? '生日' : `第 ${e.milestone.ordinal} 周年`)
}

// 不重复的历史事件已经用主数字显示累计天数。
const showsElapsed = (e) => !e.byWorkday && e.milestone && e.delta < 0 && e.days === e.milestone.elapsedDays

function milestoneInfo(e) {
  const m = e.milestone
  if (!m) return ''
  const total = showsElapsed(e) ? '' : `<span>累计 ${m.elapsedDays} 天</span>`
  const history =
    m.age === null ? total + `<span>${m.elapsedSpan}</span>` : `<span>${m.age} 周岁</span>` + total
  let extra = ''
  if (!m.nextDate) {
    extra = e.repeatType === 'lunar' ? '下次日期超出农历资料范围' : '下次日期超出可计算范围'
  } else if (m.nextDate !== e.next) {
    const name = milestoneName(e)
    const when = m.remainingDays ? `距${name}还有 ${m.remainingDays} 天` : `${name}就是今天`
    extra = `<span>${when}</span><time>${m.nextDate}</time>`
  } else if (m.remainingDays !== e.naturalDays || (e.byWorkday && e.delta)) {
    extra = `实际相隔 ${m.remainingDays} 天`
  }
  return `<span class="cd-milestone">${history}${extra ? '<span class="cd-next">' + extra + '</span>' : ''}</span>`
}

function number(e) {
  if (e.delta === null) return '<span class="cd-missing">' + esc(e.label) + '</span>'
  const state = e.delta === 0 ? 'now' : e.delta < 0 ? 'past' : e.delta <= 7 ? 'near' : 'later'
  let label = showsElapsed(e) ? '累计' : e.label
  if (e.milestone && e.milestone.nextDate === e.next) {
    const name = milestoneName(e)
    label = e.delta === 0 ? `${name}就是今天` : `距${name}还有`
  }
  if (e.byWorkday && !e.days && Math.abs(e.delta) > 1 && !e.milestone)
    label = `${Math.abs(e.delta)} 天${e.delta > 0 ? '后' : '前'}`
  return `<span class="cd-number ${state}${e.byWorkday ? ' cd-working' : ''}" style="--digits:${String(e.days).length}">
    <span class="cd-state">${label}${e.includeStartDay && e.delta ? '<small>含起始日</small>' : ''}</span>
    <span class="cd-value"><strong>${e.days}</strong><span class="cd-unit">${e.byWorkday ? '工作日' : '天'}</span></span></span>`
}

export function comparison(e) {
  if (!e.next) return ''
  const when = e.delta < 0 ? '已过' : e.delta > 0 ? '还有' : '今天'
  return `${when} ${e.naturalDays} 个自然日 · ${e.workDays} 个工作日`
}
function progress(p, detail) {
  if (!p) return ''
  return `<span class="cd-progress">
    <progress aria-label="时间进度" max="100" value="${p.percent}"></progress>
    <span>${p.state === '时间进度' ? '' : p.state + ' · '}${p.percent}%</span>
    ${detail ? '<small>已过 ' + p.elapsed + ' 天 · 剩余 ' + p.remaining + ' 天</small>' : ''}</span>`
}
const symbol = (e) => (e.icon ? esc(e.icon) : icon('calendar-days', 22))
export function feature(e, categories, detail = false) {
  const tag = detail ? 'div' : 'button'
  return `<${tag} class="cd-feature cd-${e.background}" style="--tone:${color(e.color)}" ${detail ? '' : 'type="button" data-cd="detail:' + e.id + '"'}>
    ${image(e, true)}
    <span class="cd-info"><span>${symbol(e)}</span><b>${esc(e.title)}</b></span>
    ${number(e)}
    <span class="cd-meta">${cn(e.next || e.date).replace(/\s+/, ' · ')}<span> · ${esc(categoryName(categories, e.categoryId))}</span></span>
    ${detail && e.next ? `<span class="cd-comparison">${comparison(e)}</span>` : ''}
    ${milestoneInfo(e)}
    ${progress(e.progress, detail)}
  </${tag}>`
}

export function card(e, categories, manual, due) {
  const up = manual && control('up:' + e.id, '上移', 'chevron-up', 'plain', true)
  const down = manual && control('down:' + e.id, '下移', 'chevron-down', 'plain', true)
  return `<article class="cd-card cd-${e.background}" style="--tone:${color(e.color)}">
    ${image(e, false)}
    <button type="button" class="cd-open" data-cd="detail:${e.id}">
      <span class="cd-name"><span>${symbol(e)}</span><b>${esc(e.title)}</b></span>
      <span class="cd-date">${e.next || e.date}<span> · ${esc(categoryName(categories, e.categoryId))}</span></span>
      ${number(e)}
      ${milestoneInfo(e)}
      <span class="cd-marks">${due ? '<span>今日提醒</span>' : ''}${marks(e)}</span>
    </button>
    <div class="cd-more">${up || ''}${down || ''}${control('more:' + e.id, '更多操作', 'ellipsis', 'plain', true)}</div>
  </article>`
}

function specialHTML(e, today) {
  if (e.milestones?.enabled === false)
    return control('milestones', '特殊里程碑已关闭 · 设置', 'flag', 'cd-tool')
  const { reached, upcoming } = specialDates(e, today)
  function row(item, past) {
    const name = past ? '最近达成' : '下一次'
    const empty = past ? '尚未达成' : '暂无后续里程碑'
    const status = !item ? '' : !item.days ? '今天达成' : past ? `${item.days} 天前` : `还有 ${item.days} 天`
    return `<div class="${past ? 'cd-reached' : 'cd-upcoming'}">
      <span>${name}</span>
      <span>${item ? `<b>${item.labels.map((label) => `<span>${esc(label)}</span>`).join(' ')}</b><time>${item.date}</time>` : empty}</span>
      <strong>${status}</strong></div>`
  }
  const reminder = e.milestones?.remind
    ? `<small>${icon('bell', 14)} 里程碑当天 ${esc(e.milestones.time)} 提醒${e.archived ? '（归档暂停）' : ''}</small>`
    : ''
  return `<section class="cd-special" aria-label="特殊里程碑">
    <div><h3>特殊里程碑</h3>${control('milestones', '设置', 'settings', 'cd-tool')}</div>
    ${row(reached, true)}${row(upcoming, false)}${reminder}</section>`
}

export function detailHTML(event, categories, today, milestonesEnabled, calendar = defaultCalendar) {
  const e = { ...event, ...describe(event, today, calendar) }
  const custom = e.counting?.mode === 'custom'
  const weekdays = custom ? e.counting.weekdays : calendar.weekdays
  const lunar = e.repeatType === 'lunar' ? ' · 农历' + (almanac(e.date).moon?.date || '资料不足') : ''
  const fields = [
    [e.eventType === 'birthday' ? '出生日期' : '原始日期', cn(e.date) + lunar],
    ['类型与分类', types[e.eventType] + ' · ' + categoryName(categories, e.categoryId)],
    ['重复', repeatText(e)],
    ['下次发生', e.repeatType !== 'none' && (e.next ? cn(e.next) : '超出可计算范围')],
    [
      '相隔',
      e.delta !== null &&
        e.naturalDays +
          ' 天 · ' +
          Math.floor(e.naturalDays / 7) +
          ' 周 ' +
          (e.naturalDays % 7) +
          ' 天' +
          (e.includeStartDay ? '（含起始日）' : ''),
    ],
    [
      '工作日规则',
      (custom ? '自定义 · ' : '') +
        weekdayText(weekdays) +
        (calendar.restDays.length || calendar.workDays.length
          ? '，手动休息与补班优先'
          : '，未自动计入法定节假日'),
    ],
    [e.milestone && e.next !== e.date ? '距下次发生' : '自然间隔', e.span],
    ['时间跨度', e.progress && e.startDate + ' 起，共 ' + e.progress.total + ' 天（仅表示时间消耗）'],
    [milestonesEnabled && e.milestones?.remind ? '事件提醒' : '提醒', reminderText(e)],
    ['提醒日期', e.reminderDate],
    ['创建时间', e.created ? new Date(e.created * 1000).toLocaleString('zh-CN') : '旧记录未保存创建时间'],
    ['备注', e.body],
  ]
  return (
    feature(e, categories, true) +
    gridSummary(e, today) +
    (milestonesEnabled ? specialHTML(e, today) : '') +
    '<dl class="cd-facts">' +
    fields
      .filter(([, v]) => v)
      .map(([k, v]) => `<dt>${k}</dt><dd>${esc(v)}</dd>`)
      .join('') +
    '</dl>'
  )
}

export function actions(e) {
  return `<div class="cd-actions">${control('edit', '编辑', 'square-pen', 'primary')}
    ${control('pin', e.pinned ? '取消置顶' : '置顶', e.pinned ? 'pin-off' : 'pin', 'line')}
    ${control('copy', '复制', 'copy', 'line')}
    ${control('archive', e.archived ? '取消归档' : '归档', e.archived ? 'undo-2' : 'folder', 'line')}
    ${control('delete', '永久删除', 'trash-2', 'danger')}</div>`
}
