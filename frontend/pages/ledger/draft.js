import { modal, show } from '../../app/dialog.js'
import { field, dialog } from '../../shared/forms.js'
import { esc, icon } from '../../shared/ui.js'
import {
  activeAccounts, byId, categoryName, catOptions, currency, enabledCategories,
  finance, itemOptions, requestId, select, types,
} from './api.js'
import { cents } from './periods.js'

const labels = {
  type: '类型', title: '事项', amount: '金额', categoryId: '分类', accountId: '账户',
  date: '日期', time: '时间', merchant: '商家', note: '备注', tags: '标签',
}
const example = '昨天早上微信买早餐12元，中午支付宝吃饭25元，晚上打车花了30元，今天银行卡收到工资8000元。'

export function action(cmd, ctx, text = '') {
  if (cmd !== 'open') return
  const policy = ctx.local && ctx.base.settings.allowModel
    ? '已授权模型解析，输入的内容可能发送至已配置的模型服务。'
    : '仅在本机解析，内容不会发给外部模型。'
  show(dialog('AI 记账', `<form id="draft-input">
    <label>描述一笔或多笔收支<textarea name="text" rows="5" required autofocus autocomplete="off"
      placeholder="${esc(example)}" spellcheck="false">${esc(text)}</textarea></label>
    <small>每笔写明事项和金额，用逗号或换行分隔。确认前不会入账。</small>
    <p class="draft-policy">${icon('shield-check', 16)}${policy}</p>
    <div class="actions">
      <button type="button" class="line">手动记账</button>
      <button type="submit" class="primary">生成预览</button>
    </div></form>`))
  const form = modal.querySelector('#draft-input')
  if (text) form.dataset.dirty = '1'
  form.querySelector('.line').onclick = () => {
    if (form.dataset.saving) return
    if (!form.elements.text.value.trim() || confirm('放弃这段描述，改为手动记账？'))
      ctx.openEditor({ type: ctx.base.settings.defaultType })
  }
  modal.scrollTop = 0
}

function category(base, type, id) {
  const options = catOptions(base, enabledCategories(base, type))
  return select('categoryId', '分类', id, [['', '请选择分类'], ...options], 'required')
}

function rowFields(t, base) {
  return `<div class="draft-fields" hidden>
    ${select('type', '类型', t.type, [['expense', '支出'], ['income', '收入']], 'required')}
    ${field('amount', '金额（元）', t.amount, 'text', 'required inputmode="decimal" maxlength="16"')}
    ${field('title', '事项', t.title, 'text', 'required maxlength="120"')}
    ${category(base, t.type, t.categoryId)}
    ${select('accountId', '账户', t.accountId, [['', '请选择账户'], ...itemOptions(activeAccounts(base))], 'required')}
    ${field('date', '日期', t.date, 'date', 'required min="1900-01-01" max="9998-12-31"')}
    ${field('time', '时间', t.time, 'time', 'required')}
    ${field('merchant', '商家', t.merchant, 'text', 'maxlength="120"')}
    ${field('tags', '标签（逗号分隔）', (t.tags || []).join('，'))}
    <label>备注<textarea name="note" rows="2" maxlength="18000">${esc(t.note)}</textarea></label>
  </div>`
}

// 从当前表单重建收支，只传入可编辑的业务字段。
function read(row) {
  const value = (name) => row.querySelector('[name="' + name + '"]').value.trim()
  const type = value('type')
  return {
    type, amount: value('amount'), title: value('title'),
    accountId: +value('accountId'), categoryId: +value('categoryId'),
    date: value('date'), time: value('time'), merchant: value('merchant'), note: value('note'),
    tags: [...new Set(value('tags').split(/[,，\s]+/).filter(Boolean))],
    includeInStats: true, includeInBudget: type === 'expense',
  }
}

function summary(row, ctx, inferred) {
  const t = read(row)
  const { base, privacy } = ctx
  const details = [
    categoryName(base, t.categoryId) || '待选分类', byId(base.accounts, t.accountId)?.name || '待选账户',
    t.date, t.time,
  ].join(' · ')
  const extras = [t.merchant, t.note, ...t.tags.map((tag) => '#' + tag)].filter(Boolean)
  const guessed = [...inferred].filter((name) => Object.hasOwn(labels, name)).map((name) => labels[name])
  const amount = /^\d+(\.\d{1,2})?$/.test(t.amount) ? currency(t.amount, { privacy, precision: 2 }) : '待核对'
  row.querySelector('.draft-info').innerHTML = `
    <div><strong>${esc(t.title) || '待填事项'}</strong>
      <b class="draft-${t.type}">${types[t.type]} ${amount}</b></div>
    <small>${esc(details)}</small>
    ${extras.length ? '<small>' + esc(extras.join(' · ')) + '</small>' : ''}
    ${guessed.length ? '<span class="draft-inferred">推断 · ' + guessed.join('、') + '</span>' : ''}`
}

function bindRow(row, ctx, item, remove) {
  const inferred = new Set(item.inferred)
  const fields = row.querySelector('.draft-fields')
  const edit = row.querySelector('.draft-edit')
  const expand = (open) => {
    fields.hidden = !open
    edit.textContent = open ? '收起' : '编辑'
    edit.setAttribute('aria-expanded', String(open))
  }
  edit.onclick = () => expand(fields.hidden)
  row.querySelector('.draft-delete').onclick = () => remove(row)
  row.addEventListener('invalid', () => expand(true), true)
  row.oninput = ({ target }) => {
    inferred.delete(target.name)
    if (target.name === 'type') {
      row.querySelector('[name=categoryId]').closest('label').outerHTML = category(ctx.base, target.value, '')
      inferred.delete('categoryId')
    }
    summary(row, ctx, inferred)
  }
  summary(row, ctx, inferred)
}

function preview(result, ctx, text) {
  const { items, method, notice } = result
  if (!items?.length) throw new Error(notice || '没有识别到收支，请补充事项和金额，或改用手动记账。')
  const rows = items.map(({ transaction, source }) => `<div class="draft-row">
    <div class="draft-info"></div>
    <div class="draft-tools">
      <small>${ctx.privacy ? '' : esc(source)}</small>
      <button type="button" class="draft-edit soft" aria-expanded="false">编辑</button>
      <button type="button" class="draft-delete danger" aria-label="删除这笔">${icon('trash-2', 16)}删除</button>
    </div>
    ${rowFields(transaction, ctx.base)}
    </div>`).join('')
  show(dialog('核对账单', `<form id="draft-preview" autocomplete="off">
    <p class="draft-tip">${method === 'model' ? '模型解析' : '本地解析'} · 未入账，请核对标有「推断」的字段。</p>
    ${notice ? '<p class="draft-notice">' + esc(notice) + '</p>' : ''}
    ${ctx.privacy ? '<small>已隐藏金额，展开编辑时会显示原值。</small>' : ''}
    ${rows}
    <div class="actions">
      <output role="alert"></output>
      <button type="button" class="line">修改原文</button>
      <button type="submit" class="primary">确认入账（${items.length} 笔）</button>
    </div></form>`))
  const form = modal.querySelector('#draft-preview')
  form.dataset.requestId = requestId()
  form.dataset.dirty = '1'
  form.onkeydown = (event) => {
    if (event.key === 'Enter' && event.target.matches('input')) event.preventDefault()
  }
  const back = () => action('open', ctx, text)
  form.querySelector('.line').onclick = () => {
    if (confirm('返回原文会放弃本次预览中的修改，继续？')) back()
  }
  const remove = (row) => {
    row.remove()
    const count = form.querySelectorAll('.draft-row').length
    if (!count) return back()
    form.querySelector('.primary').textContent = '确认入账（' + count + ' 笔）'
  }
  form.querySelectorAll('.draft-row').forEach((row, i) => bindRow(row, ctx, items[i], remove))
  modal.scrollTop = 0
}

function checked(row) {
  const t = read(row)
  if (!t.title || !/^\d+(\.\d{1,2})?$/.test(t.amount) || cents(t.amount) <= 0n) {
    if (row.querySelector('.draft-fields').hidden) row.querySelector('.draft-edit').click()
    row.querySelector(t.title ? '[name=amount]' : '[name=title]').focus()
    throw new Error(t.title ? '金额应大于 0，最多保留两位小数' : '请填写交易事项')
  }
  return t
}

export async function submit(form, ctx, submitter) {
  if (!submitter || submitter.type !== 'submit') return
  const parse = form.id === 'draft-input'
  const label = submitter.textContent
  const error = form.querySelector('output')
  if (error) error.textContent = ''
  submitter.textContent = parse ? '正在解析…' : '正在入账…'
  try {
    if (parse) {
      const text = form.elements.text.value.trim()
      if (!text) throw new Error('请填写收支描述')
      form.elements.text.readOnly = true
      const result = await finance('parse', { text })
      if (form.isConnected && modal.open) preview(result, ctx, text)
      return
    }
    const items = Array.from(form.querySelectorAll('.draft-row'), checked)
    if (!items.length) throw new Error('没有可入账的交易')
    form.inert = true
    const { count } = await finance('confirm', { confirm: true, requestId: form.dataset.requestId, items })
    return await ctx.saved('已入账 ' + count + ' 笔')
  } finally {
    submitter.textContent = label
    if (parse) form.elements.text.readOnly = false
    form.inert = false
  }
}
