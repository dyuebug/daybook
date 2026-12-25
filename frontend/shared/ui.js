import { meta, s } from './state.js'

export const $ = (sel) => document.querySelector(sel)
export const icon = (name, size = 19) =>
  `<svg width="${size}" height="${size}" aria-hidden="true"><use href="/icons.svg#${name}"/></svg>`
export const esc = (x) =>
  String(x ?? '').replace(
    /[&<>"']/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c],
  )
export const btn = (act, body, cls = '', title = '') =>
  `<button type="button" data-act="${act}" class="${cls}" ${title ? `title="${title}" aria-label="${title}"` : ''}>${body}</button>`
export const badge = (k, i = meta[k][1]) => `<span class="symbol ${k}">${icon(i, 21)}</span>`
export const num = (n) => Math.round(n * 100) / 100
const yuan = new Intl.NumberFormat('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
export const money = (amount) => (amount < 0 ? '−¥' : '¥') + yuan.format(Math.abs(amount))
export const total = (list, key = 'amount') => num(list.reduce((a, r) => a + r[key], 0))
export const empty = (k, msg, action) =>
  `<div class="empty">${badge(k)}<span>${msg}</span>${action || ''}</div>`
export const pager = (more) =>
  `<div class="pager">${s.offset ? btn('back', '上一页', 'line') : ''}${more ? btn('more', '下一页', 'line') : ''}</div>`
