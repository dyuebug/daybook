import { meta, pageSize, s } from './state.js'

export const $ = (sel) => document.querySelector(sel)
export const icon = (name, size = 19) =>
  `<svg width="${esc(size)}" height="${esc(size)}" aria-hidden="true"><use href="/icons.svg#${esc(name)}"/></svg>`
export const esc = (x) =>
  String(x ?? '').replace(
    /[&<>"']/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c],
  )
// body 和 action 是组合图标、按钮的可信 HTML 槽，动态文本由调用方先 esc。
export const btn = (act, body, cls = '', title = '') =>
  `<button type="button" data-act="${esc(act)}" class="${esc(cls)}"${title ? ` title="${esc(title)}" aria-label="${esc(title)}"` : ''}>${body}</button>`
export const badge = (k, i = meta[k]?.[1]) => `<span class="symbol ${esc(k)}">${icon(i, 21)}</span>`
export const num = (n) => Math.round(n * 100) / 100
const yuan = new Intl.NumberFormat('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
export const money = (amount) => (amount < 0 ? '−¥' : '¥') + yuan.format(Math.abs(amount))
export const total = (list, key = 'amount') => num(list.reduce((a, r) => a + r[key], 0))
export const empty = (k, msg, action) =>
  `<div class="empty">${badge(k)}<span role="status">${esc(msg)}</span>${action || ''}</div>`
export function pager(more) {
  if (!s.offset && !more) return '<div class="pager"></div>'
  return `<div class="pager" role="navigation" aria-label="记录分页">
    ${s.offset ? btn('back', '上一页', 'line') : ''}
    <span aria-current="page">第 ${Math.floor(s.offset / pageSize) + 1} 页</span>
    ${more ? btn('more', '下一页', 'line') : ''}
  </div>`
}
