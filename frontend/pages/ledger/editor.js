import { btn, esc, icon } from '../../shared/ui.js'
import { field, check, dialog } from '../../shared/forms.js'
import { base64 } from '../../shared/images.js'
import { s, selectDay } from '../../shared/state.js'
import { modal, show, error } from '../../app/dialog.js'
import { calculate } from './calculator.js'
import { cents } from './periods.js'
import {
  activeAccounts,
  byId,
  categoryName,
  enabledCategories,
  finance,
  itemOptions,
  requestId,
  select,
  symbol,
  types,
} from './api.js'

let original,
  image,
  uploading,
  key,
  generation = 0
const regular = (k) => k === 'income' || k === 'expense'
const amountField = (name, title, val) =>
  field(name, title, val, 'text', 'inputmode="decimal" maxlength="100" placeholder="0.00"')
const historyKey = (type, id) => 'ledger-account-' + type + '-' + id
function previous(base, type) {
  const fallback = type === 'income' ? base.settings.incomeAccountId : base.settings.defaultAccountId
  const previousId = Number(localStorage.getItem(historyKey(type, fallback)))
  return byId(activeAccounts(base), previousId)?.id || fallback
}

function categorySelector(base, type, categoryId) {
  const list = enabledCategories(base, type)
  const parent = byId(base.categories, categoryId)?.parentId || categoryId
  const common =
    localStorage
      .getItem('ledger-categories-' + type)
      ?.split(',')
      .map(Number) || []
  const favs = common.map((id) => byId(list, id)).filter(Boolean)
  const roots = list.filter((c) => !c.parentId)
  const option = (c) =>
    btn(
      'trade:category:' + c.id,
      symbol(c) + esc(c.name),
      (categoryId === c.id || c.id === parent ? 'chosen ' : '') + 'trade-chip',
    )
  const children = list.filter((c) => c.parentId === parent)
  return `<div class="trade-categories">
    ${favs.length ? '<small>常用</small><div class="book-actions">' + favs.map(option).join('') + '</div>' : ''}
    <div class="trade-grid">${roots.map(option).join('')}</div>
    ${children.length ? '<div class="book-actions">' + children.map(option).join('') + '</div>' : ''}
    ${field('tag', '分类', categoryName(base, categoryId), 'text', 'list="book-options" autocomplete="off" placeholder="选择或新建分类" maxlength="120"')}
    <datalist id="book-options">${list.map((c) => `<option>${esc(categoryName(base, c.id))}</option>`).join('')}</datalist>
  </div>`
}

function specialFields(t, ctx) {
  const { base, money } = ctx
  if (regular(t.type)) return categorySelector(base, t.type, t.categoryId)
  if (t.type === 'transfer')
    return `<div class="pair">${select(
      'toAccountId',
      '转入账户',
      t.toAccountId,
      [['', '请选择'], ...itemOptions(activeAccounts(base))],
      'required',
    )}${amountField('fee', '手续费（另计支出）', t.fee || '')}</div>
    <small>信用卡还款请选择转入信用账户。本金不计收支。</small>`
  if (t.type === 'refund')
    return `<div class="book-refund">
    ${field('refundQuery', '搜索原消费', '', 'search', 'placeholder="按事项查找支出"')}
    ${btn('trade:search', '搜索', 'line')}</div>
    <div id="refund-list"></div><small>按退款日冲减原消费分类和预算。</small>`
  if (['lend', 'borrow'].includes(t.type))
    return `<div class="pair">
    ${field('party', '借贷对象', t.party, 'text', 'required maxlength="120"')}
    ${field('dueDate', '预计到期日', t.dueDate, 'date')}</div><small>本金不计入日常收支。</small>`
  const loans = base.loans.filter(
    (l) => l.type === (t.type === 'repay' ? 'borrow' : 'lend') && (cents(l.remaining) > 0n || l.id === t.loanId),
  )
  if (!loans.length) return '<p>没有可关联的借贷，请先记录借入或借出。</p>'
  return `<div class="pair">${select(
    'loanId',
    '关联借贷',
    t.loanId,
    [['', '请选择'], ...loans.map((l) => [l.id, l.party + ' · ' + l.date + ' · 余 ' + money(l.remaining)])],
    'required',
  )}
    ${amountField('interest', t.type === 'repay' ? '另付利息' : '另收利息', t.interest || '')}</div>`
}

function formHTML(t, ctx) {
  const { base } = ctx
  const type = t.type
  const list = base.accounts.filter((a) => (!a.archived && a.kind !== 'history') || a.id === original.accountId)
  const controls = ['expense', 'income', 'transfer']
    .map((k) => btn('trade:type:' + k, types[k], k === type ? 'active' : ''))
    .join('')
  const moreTypes = Object.keys(types).slice(3, -1)
  const typePicker = `<div class="book-tabs">${controls}<select id="trade-more" aria-label="更多交易类型">
    <option value="">更多</option>${moreTypes.map((k) => `<option value="${k}" ${k === type ? 'selected' : ''}>${types[k]}</option>`).join('')}</select></div>`
  const accountLabel =
    { transfer: '转出账户', income: '收款账户', refund: '退回账户', borrow: '收款账户', collect: '收款账户' }[
      type
    ] || '支付账户'
  const more = `<details class="trade-options" ${t.note || t.tags?.length || image ? 'open' : ''}>
    <summary>更多选项 · 备注、标签、图片</summary>
    <div class="pair">${field('merchant', '商家', t.merchant, 'text', 'maxlength="120"')}${field('tags', '标签（逗号分隔）', (t.tags || []).join('，'))}</div>
    <label>备注<textarea name="body" rows="2" maxlength="18000">${esc(t.note)}</textarea></label>
    <label>图片附件（不超过 2 MB）<input type="file" id="book-file" accept="image/png,image/jpeg,image/webp"></label>
    <div class="trade-photo" ${image ? '' : 'hidden'}><canvas></canvas>${btn('trade:clear', '移除图片', 'danger')}</div>
    ${regular(type) ? check('includeInStats', '计入收支统计', t.includeInStats ?? true) : ''}
    ${type === 'expense' ? check('includeInBudget', '计入预算', t.includeInBudget ?? true) : ''}
    ${regular(type) ? field('ruleKeyword', '以后包含以下关键词时也这样分类（留空不保存规则）', t.ruleKeyword, 'text', 'maxlength="50" placeholder="如 瑞幸"') : ''}
  </details>`
  const tools = t.id
    ? btn('trade:delete', icon('trash-2', 16) + '删除', 'danger') +
      btn('trade:copy', '复制', 'line') +
      (type === 'expense' ? btn('trade:refund', '退款', 'line') : '')
    : btn('trade:continue', '保存并继续', 'line')
  const html =
    typePicker +
    `<div class="trade-amount"><span>¥</span>
    <input aria-label="金额" name="amount" type="text" required inputmode="decimal" autocomplete="off" maxlength="100" autofocus value="${esc(t.amount)}" placeholder="0.00">
    ${btn('trade:calculate', '=', 'soft', '计算金额')}</div>
    <div class="book-actions trade-keys">${['10', '20', '50', '100', '+', '−', '×', '÷'].map((n) => btn('trade:key:' + n, n, 'muted')).join('')}</div>
    <div class="pair">${field('title', '事项', t.title, 'text', 'maxlength="120" placeholder="可自动填入分类"')}
    ${select('accountId', accountLabel, t.accountId || previous(base, type), [['', '选择账户'], ...itemOptions(list)], 'required')}</div>
    ${specialFields(t, ctx)}
    <div class="pair">${field('date', '日期', t.date || ctx.today, 'date', 'required min="1900-01-01" max="9998-12-31"')}${field('time', '时间', t.time || ctx.clock, 'time', 'required')}</div>
    ${more}`
  return dialog(t.id ? '编辑账单 · ' + types[type] : '记一笔', html, 'editor', t.id ? '保存' : '确认记账', tools)
}

function formData(form) {
  const v = Object.fromEntries(new FormData(form))
  return {
    id: original.id || 0,
    version: original.version || 0,
    type: form.dataset.type,
    accountId: +v.accountId,
    toAccountId: +v.toAccountId || 0,
    title: v.title.trim(),
    amount: v.amount.trim(),
    date: v.date,
    time: v.time,
    merchant: v.merchant.trim(),
    note: v.body.trim(),
    tags: [...new Set(v.tags.split(/[,，\s]+/).filter(Boolean))],
    includeInStats: !!v.includeInStats,
    includeInBudget: !!v.includeInBudget,
    originalTransactionId: +v.originalTransactionId || 0,
    loanId: +v.loanId || 0,
    party: v.party?.trim(),
    dueDate: v.dueDate,
    fee: v.fee || '',
    interest: v.interest || '',
    ruleKeyword: v.ruleKeyword?.trim(),
    attachment: image,
    hasAttachment: !!image,
  }
}

async function paint(data) {
  const target = modal.querySelector('.trade-photo')
  if (!data || !target) return
  const bytes = Uint8Array.from(atob(data.split(',')[1]), (c) => c.charCodeAt(0))
  const bitmap = await createImageBitmap(new Blob([bytes]))
  try {
    const canvas = target.querySelector('canvas')
    const scale = Math.min(1, 1200 / Math.max(bitmap.width, bitmap.height))
    canvas.width = bitmap.width * scale
    canvas.height = bitmap.height * scale
    canvas.getContext('2d').drawImage(bitmap, 0, 0, canvas.width, canvas.height)
    target.hidden = false
  } finally {
    bitmap.close()
  }
}
async function loadAttachment(input) {
  const file = input.files[0]
  if (!file) return
  if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type) || file.size > 2 * 1024 * 1024)
    throw new Error('请选择 2 MB 以内的 JPG、PNG 或 WebP 图片')
  const data = 'data:' + file.type + ';base64,' + base64(new Uint8Array(await file.arrayBuffer()))
  if (!input.isConnected) return
  await paint(data)
  if (input.isConnected) image = data
}

async function refundList(id, ctx) {
  const target = modal.querySelector('#refund-list')
  const q = modal.querySelector('[name=refundQuery]').value
  const { items } = await finance(
    'transactions?' +
      new URLSearchParams({ type: 'expense', q, limit: 100, from: '1900-01-01', to: '9998-12-31' }),
  )
  if (id && !byId(items, id)) items.unshift(await finance('transaction?id=' + id))
  if (!target.isConnected) return
  target.innerHTML = select(
    'originalTransactionId',
    '原消费账单',
    id,
    [
      ['', items.length ? '请选择原消费' : '未找到消费'],
      ...items.map((x) => [x.id, x.date + ' · ' + x.title + ' · ' + ctx.money(x.amount)]),
    ],
    'required',
  )
  target.querySelector('select').onchange = (event) => {
    const linked = byId(items, event.target.value)
    if (linked) modal.querySelector('[name=accountId]').value = linked.accountId
  }
}

function present(t, ctx, dirty = false) {
  show(formHTML(t, ctx))
  const form = modal.querySelector('#editor')
  form.dataset.trade = '1'
  form.dataset.type = t.type
  if (dirty) form.dataset.dirty = '1'
  form.querySelector('#trade-more').onchange = (e) => {
    if (e.target.value) switchType(e.target.value, form, ctx)
  }
  modal.scrollTop = 0
  if (image) paint(image).catch(error)
  if (t.type === 'refund') refundList(t.originalTransactionId, ctx).catch(error)
}

export function open(t, ctx) {
  original = t
  image = t.attachment || ''
  uploading = null
  generation++
  key = requestId()
  present({ ...t, type: t.type || ctx.base.settings.defaultType }, ctx)
}
function switchType(type, form, ctx) {
  if (uploading || form.dataset.saving) return
  const draft = formData(form)
  present(
    {
      ...draft,
      type,
      accountId: previous(ctx.base, type),
      includeInStats: true,
      includeInBudget: true,
      ruleKeyword: '',
    },
    ctx,
    true,
  )
}
export function changed(event) {
  const target = event.target
  if (target.id !== 'book-file' || event.type !== 'change') return
  const id = generation
  uploading = loadAttachment(target)
    .catch((e) => {
      target.value = ''
      if (id === generation) error(e)
    })
    .finally(() => {
      if (id === generation) uploading = null
    })
}

export async function action(act, ctx) {
  const [cmd, arg] = act.split(':')
  const form = modal.querySelector('#editor')
  if (!form || form.dataset.saving || uploading) return
  const input = form.elements.amount
  switch (cmd) {
    case 'continue':
      return form.requestSubmit()
    case 'search':
      return refundList(0, ctx)
    case 'key':
      input.value = /^\d/.test(arg) ? arg : input.value + arg.replace('−', '-')
      input.focus()
      break
    case 'calculate':
      input.value = calculate(input.value)
      break
    case 'category':
      form.querySelector('.trade-categories').outerHTML = categorySelector(ctx.base, form.dataset.type, +arg)
      break
    case 'type':
      return switchType(arg, form, ctx)
    case 'clear':
      image = ''
      form.querySelector('.trade-photo').hidden = true
      form.querySelector('#book-file').value = ''
      break
    case 'copy':
    case 'refund':
      if (form.dataset.dirty && !confirm('放弃当前修改，使用原账单？')) return
      return open(
        cmd === 'copy'
          ? { ...original, id: 0, version: 0, date: ctx.today, time: ctx.clock, ruleKeyword: '' }
          : {
              type: 'refund',
              title: original.title + '退款',
              accountId: original.accountId,
              originalTransactionId: original.id,
            },
        ctx,
      )
    case 'delete':
      if (!confirm('确定将这笔账单移入回收站？账户余额和统计将同步更新。')) return
      await finance('delete', { id: original.id, version: original.version })
      return ctx.saved('已移入回收站')
  }
  form.dataset.dirty = '1'
}
async function resolveCategory(base, type, name) {
  const list = enabledCategories(base, type)
  if (!name) return list.find((c) => c.name === (type === 'expense' ? '其他' : '其他收入'))?.id || 0
  const exact = list.find((c) => categoryName(base, c.id) === name)
  if (exact) return exact.id
  const matches = list.filter((c) => c.name === name)
  if (matches.length === 1) return matches[0].id
  if (matches.length > 1) throw new Error('请选择带有一级分类的完整名称')
  if (!confirm('将「' + name + '」新建为一级' + types[type] + '分类？')) return
  await finance('category/save', { name, direction: type, enabled: true })
  base.categories = (await finance('state')).categories
  const category = enabledCategories(base, type).find((c) => !c.parentId && c.name === name)
  if (!category) throw new Error('分类不可用，请检查分类设置')
  return category.id
}

export async function submit(form, ctx, submitter) {
  if (uploading) throw new Error('图片正在载入，请稍后保存')
  const draft = formData(form)
  const t = { ...draft, requestId: key, amount: calculate(draft.amount) }
  if (draft.fee) t.fee = cents(draft.fee) === 0n ? '' : calculate(draft.fee)
  if (draft.interest) t.interest = cents(draft.interest) === 0n ? '' : calculate(draft.interest)
  if (regular(t.type)) {
    t.categoryId = await resolveCategory(ctx.base, t.type, form.elements.tag.value.trim())
    if (t.categoryId === undefined) return
    if (!t.categoryId) throw new Error('请选择分类')
  }
  if (t.type === 'transfer' && t.accountId === t.toAccountId) throw new Error('转出与转入账户不能相同')
  if (t.type === 'refund' && !t.originalTransactionId) throw new Error('请选择原消费账单')
  if (['repay', 'collect'].includes(t.type) && !t.loanId) throw new Error('请选择关联借贷')
  if (!t.title) t.title = byId(ctx.base.categories, t.categoryId)?.name || types[t.type]
  if (/[*÷×/+\-]/.test(draft.amount) && !confirm('计算结果为 ¥' + t.amount + '，确认记账？')) return
  await finance('save', t)
  const settings = ctx.base.settings
  localStorage.setItem(
    historyKey(t.type, t.type === 'income' ? settings.incomeAccountId : settings.defaultAccountId),
    t.accountId,
  )
  if (regular(t.type)) {
    const name = 'ledger-categories-' + t.type
    const ids = (localStorage.getItem(name) || '').split(',').filter(Boolean)
    localStorage.setItem(name, [...new Set([String(t.categoryId), ...ids])].slice(0, 4).join(','))
  }
  if (['ledger', 'calendar'].includes(s.page)) selectDay(t.date)
  await ctx.saved('账单已保存')
  if (!submitter && !t.id) open({ type: t.type, accountId: t.accountId, date: t.date }, ctx)
}
