import { btn, esc, icon } from './ui.js'

// attrs、control、content 和 remove 仅接收源码模板，用户数据通过参数传入。
export const formField = (title, control) => `<label class="form-field">${esc(title)}${control}</label>`
export const field = (name, title, val = '', type = 'text', attrs = '') =>
  formField(title, `<input type="${esc(type)}" name="${esc(name)}" value="${esc(val)}" ${attrs}>`)
// HTML 解析时会忽略 textarea 开头的第一个换行，先补一行以保留原文。
export const textArea = (name, title, val = '', attrs = '') =>
  formField(title, `<textarea name="${esc(name)}" ${attrs}>\n${esc(val)}</textarea>`)
export const check = (name, title, value) =>
  `<label class="toggle"><input type="checkbox" name="${esc(name)}" ${value ? 'checked' : ''}>${esc(title)}</label>`
export const choose = (name, title, val, opts) =>
  formField(
    title,
    `<select name="${esc(name)}">${opts.map((o) => `<option ${o == val ? 'selected' : ''}>${esc(o)}</option>`).join('')}</select>`,
  )
// 部分旧账本标题已经转义过动态名称。保留其字符实体，禁止标题生成元素。
export const dialog = (
  title,
  content,
  form = '',
  submit = '保存',
  remove = '',
) => `<div class="section-title"><h2>${String(title).replaceAll('<', '&lt;').replaceAll('>', '&gt;')}</h2>${btn('close', icon('x'), 'plain', '关闭')}</div>
 ${form ? `<form id="${esc(form)}">${content}<div class="actions">${remove}${btn('close', '取消', 'line')}<button type="submit" class="primary">${esc(submit)}</button></div></form>` : content}`
export const pairing = () =>
  dialog(
    '连接日序',
    field('code', '电脑端「设置」中的配对码', '', 'password', 'required autofocus') +
      '<small>配对码会保存在此浏览器，请只在自己的设备上使用。</small>',
    'pairing',
    '连接',
  )
