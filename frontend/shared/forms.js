import { btn, esc, icon } from './ui.js'

export const field = (name, title, val = '', type = 'text', attrs = '') =>
  `<label>${title}<input type="${type}" name="${name}" value="${esc(val)}" ${attrs}></label>`
export const check = (name, title, value) =>
  `<label class="toggle"><input type="checkbox" name="${name}" ${value ? 'checked' : ''}>${title}</label>`
export const choose = (name, title, val, opts) =>
  `<label>${title}<select name="${name}">${opts.map((o) => `<option ${o == val ? 'selected' : ''}>${o}</option>`).join('')}</select></label>`
export const dialog = (
  title,
  content,
  form = '',
  submit = '保存',
  remove = '',
) => `<div class="section-title"><h2>${title}</h2>${btn('close', icon('x'), 'plain', '关闭')}</div>
 ${form ? `<form id="${form}">${content}<div class="actions">${remove}${btn('close', '取消', 'line')}<button class="primary">${submit}</button></div></form>` : content}`
export const pairing = () =>
  dialog(
    '连接日序',
    field('code', '电脑端「设置」中的配对码', '', 'password', 'required autofocus') +
      '<small>配对码会保存在此浏览器，请只在自己的设备上使用。</small>',
    'pairing',
    '连接',
  )
