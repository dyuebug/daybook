import { esc, icon } from '../../shared/ui.js'
import { cn } from '../../shared/dates.js'
import { almanac } from '../calendar/almanac.js'
import { describe, reminderOn } from './dates.js'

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
function number(e) {
  if (e.delta === null) return '<span class="cd-missing">' + esc(e.label) + '</span>'
  const state = e.delta === 0 ? 'now' : e.delta < 0 ? 'past' : e.delta <= 7 ? 'near' : 'later'
  return `<span class="cd-number ${state}" style="--digits:${String(e.days).length}">
    <span class="cd-state">${e.label}${e.includeStartDay && e.delta ? '<small>含起始日</small>' : ''}</span>
    <span class="cd-value"><strong>${e.days}</strong><span class="cd-unit">天</span></span></span>`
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
    ${progress(e.progress, detail)}
  </${tag}>`
}

export function card(e, categories, manual, today) {
  const due = e.remind && reminderOn(e, today)
  const up = manual && control('up:' + e.id, '上移', 'chevron-up', 'plain', true)
  const down = manual && control('down:' + e.id, '下移', 'chevron-down', 'plain', true)
  return `<article class="cd-card cd-${e.background}" style="--tone:${color(e.color)}">
    ${image(e, false)}
    <button type="button" class="cd-open" data-cd="detail:${e.id}">
      <span class="cd-name"><span>${symbol(e)}</span><b>${esc(e.title)}</b></span>
      <span class="cd-date">${e.next || e.date}<span> · ${esc(categoryName(categories, e.categoryId))}</span></span>
      ${number(e)}
      <span class="cd-marks">${due ? '<span>今日提醒</span>' : ''}${marks(e)}</span>
    </button>
    <div class="cd-more">${up || ''}${down || ''}${control('more:' + e.id, '更多操作', 'ellipsis', 'plain', true)}</div>
  </article>`
}

export function detailHTML(event, categories, today) {
  const e = { ...event, ...describe(event, today) }
  const lunar = e.repeatType === 'lunar' ? ' · 农历' + (almanac(e.date).moon?.date || '资料不足') : ''
  const fields = [
    ['原始日期', cn(e.date) + lunar],
    ['类型与分类', types[e.eventType] + ' · ' + categoryName(categories, e.categoryId)],
    ['重复', repeatText(e)],
    ['下次发生', e.repeatType !== 'none' && (e.next ? cn(e.next) : '超出可计算范围')],
    [
      '相隔',
      e.delta !== null &&
        e.days +
          ' 天 · ' +
          Math.floor(e.days / 7) +
          ' 周 ' +
          (e.days % 7) +
          ' 天' +
          (e.includeStartDay ? '（含起始日）' : ''),
    ],
    ['自然间隔', e.span],
    ['纪念信息', e.anniversary],
    ['时间跨度', e.progress && e.startDate + ' 起，共 ' + e.progress.total + ' 天（仅表示时间消耗）'],
    ['提醒', reminderText(e)],
    ['提醒日期', e.reminderDate],
    ['创建时间', e.created ? new Date(e.created * 1000).toLocaleString('zh-CN') : '旧记录未保存创建时间'],
    ['备注', e.body],
  ]
  return (
    feature(e, categories, true) +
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
