import { s, selectDay } from '../../shared/state.js'
import { btn, icon } from '../../shared/ui.js'
import { modal, toast } from '../../app/dialog.js'
import { colors, currency, finance } from './api.js'
import { period } from './periods.js'
import * as entries from './transactions.js'
import * as accounts from './accounts.js'
import * as categories from './categories.js'
import * as editor from './editor.js'

const pages = {
  overview: '概览',
  transactions: '账单',
  accounts: '账户',
  stats: '统计',
  budgets: '预算',
  savings: '储蓄',
  subscriptions: '订阅',
  advisor: '财务助手',
  categories: '分类管理',
  rules: '自动分类',
  loans: '借贷管理',
  schedules: '周期记账',
  templates: '记账模板',
  data: '数据管理',
  trash: '回收站',
  settings: '记账设置',
}
const primary = Object.keys(pages).slice(0, 8)
const modules = {
  savings: () => import('./savings.js'),
  subscriptions: () => import('./subscriptions.js'),
  advisor: () => import('./advisor.js'),
  analytics: () => import('./analytics.js'),
  planning: () => import('./planning.js'),
  data: () => import('./data.js'),
  accounts: () => accounts,
  categories: () => categories,
  entries: () => entries,
  trade: () => editor,
  draft: () => import('./draft.js'),
}
const moduleName = (page) => {
  if (['advisor', 'savings', 'subscriptions'].includes(page)) return page
  if (['overview', 'stats'].includes(page)) return 'analytics'
  if (['data', 'settings'].includes(page)) return 'data'
  if (['transactions', 'trash'].includes(page)) return 'entries'
  if (['categories', 'rules'].includes(page)) return 'categories'
  return page === 'accounts' ? 'accounts' : 'planning'
}
let context,
  tab = 'overview',
  refresh
const go = (page) => {
  const hash = '#ledger' + (page === 'overview' ? '' : '/' + page)
  if (location.hash === hash) return refresh()
  location.hash = hash
}
export function setLedgerPage(page) {
  tab = Object.hasOwn(pages, page) ? page : 'overview'
}
function filter(query = {}) {
  entries.setFilters(query)
  return go('transactions')
}

function navigation(ctx) {
  const { page, from, to, base } = ctx
  const tabs = primary.map((key) => btn('book:' + key, pages[key], page === key ? 'active' : '')).join('')
  const more = Object.keys(pages).slice(primary.length)
  const caption = primary.includes(page) ? '更多' : pages[page]
  const submenu = more.map((k) => btn('book:' + k, pages[k], page === k ? 'active' : '')).join('')
  const range =
    base.settings.monthStart > 1 ? from + ' – ' + to : from.slice(0, 4) + '年' + +from.slice(5, 7) + '月'
  const selector = ['overview', 'transactions', 'accounts'].includes(page)
    ? `<div class="book-period">${btn('book-prev', icon('chevron-left', 17), 'plain', '上个账期')}
       ${btn('jump', range + icon('chevron-down', 14), 'book-month', '跳转到指定日期')}
       ${btn('book-next', icon('chevron-right', 17), 'plain', '下个账期')}
       ${ctx.today < from || ctx.today > to ? btn('today', '本期', 'soft') : ''}</div>`
    : ''
  return `<nav class="book-nav" aria-label="个人记账">
    <div class="book-tabs">${tabs}<details class="book-more"><summary class="${primary.includes(page) ? '' : 'active'}">${caption}${icon('chevron-down', 14)}</summary><div>${submenu}</div></details></div>
    ${selector}<div class="book-actions">${btn('draft:open', icon('sparkle', 16) + 'AI 记账', 'soft')}
    ${btn('book-private', icon(ctx.privacy ? 'eye-off' : 'eye', 18), 'plain', ctx.privacy ? '显示金额' : '隐藏金额')}</div>
  </nav>`
}

function makeContext(base, page, render) {
  const { settings } = base
  const ctx = {
    base,
    page,
    today: base.today,
    clock: base.clock,
    render,
    filter,
    go,
    local: s.local,
    privacy: settings.privacy,
    ...period(s.day === s.today ? base.today : s.day, 'month', settings.monthStart, settings.weekStart),
    money: (value) => currency(value, settings),
    openEditor: (draft = {}) => editor.open(draft, ctx),
    async saved(message) {
      modal.close()
      try {
        await render()
      } catch (e) {
        if (e.message === 'PAIR') throw e
        return toast(message + '，页面刷新失败，请重新加载')
      }
      toast(message)
    },
  }
  return ctx
}

// 仅在本次导航仍然有效时切换操作上下文，避免迟到的请求改写当前页面。
export async function ledger(render) {
  const page = tab
  const [base, mod] = await Promise.all([
    finance('state').catch((e) => {
      if (e.message.includes('旧账待迁移')) return null
      throw e
    }),
    modules[moduleName(page)](),
  ])
  if (!base)
    return () => {
      refresh = render
      return (
        '<section><h2>旧账待迁移</h2><p>个人记账启用前需升级本机账库。系统会先预演并备份整个数据库，再迁移已有收支至「历史未分配」，保留原始记录。该账户默认不计入资产。</p>' +
        (s.local ? btn('book-migrate', '备份并迁移旧账', 'primary') : '<small>请在电脑端确认后重试。</small>') +
        '</section>'
      )
    }
  if (!s.local && sessionStorage.getItem('ledger-private') !== null)
    base.settings.privacy = sessionStorage.getItem('ledger-private') === '1'
  const ctx = makeContext(base, page, render)
  const [content, recent] = await Promise.all([mod.view(ctx), page === 'overview' ? entries.recent(ctx) : ''])
  const colorsCSS = `--expense:${colors(base.settings.expenseColor, '#bd5145')};--income:${colors(base.settings.incomeColor)}`
  return () => {
    s.ledgerPrivacy = base.settings.privacy
    s.ledgerPrecision = base.settings.precision
    context = ctx
    refresh = render
    return `<div class="book" style="${colorsCSS}">${navigation(ctx)}${content}${recent}</div>`
  }
}

export async function openMoney(kind, row, render) {
  const base = await finance('state')
  if (row?.id && !row.financeId) throw new Error('请刷新页面后重试')
  const tx = row?.financeId ? await finance('transaction?id=' + row.financeId) : null
  const ctx = makeContext(base, tab, render)
  context = ctx
  refresh = render
  return ctx.openEditor(
    tx || { type: kind || base.settings.defaultType, date: s.day === s.today ? base.today : s.day },
  )
}
export const financialForm = (form) =>
  !!form?.matches(
    '#editor[data-trade], [id^="accounts-"], [id^="categories-"], [id^="entries-"], [id^="analytics-"], [id^="planning-"], [id^="savings-"], [id^="subscriptions-"], [id^="data-"], [id^="draft-"], #advisor-query',
  )
export const bookAction = (act) => act.startsWith('book') || Object.hasOwn(modules, act.split(':')[0])
export function dirty() {
  return financialForm(modal.querySelector('form')) && modal.open && !!modal.querySelector('form').dataset.dirty
}
export function canLeave() {
  if (modal.open && modal.querySelector('form[data-saving]')) return false
  return !dirty() || confirm('尚有未保存的内容，确定放弃修改？')
}
export function edited(event) {
  const form = event.target.form
  if (!financialForm(form)) return
  form.dataset.dirty = '1'
  if (event.type === 'change' && form.id === 'accounts-account') accounts.changed(form)
  if (form.id === 'editor') editor.changed(event)
}
export async function ledgerAction(act) {
  const [prefix, ...parts] = act.split(':')
  if (prefix === 'book-migrate') {
    if (!confirm('将在本机数据库中创建财务表，并迁移已有收支。备份将保存在数据库目录，确认继续？')) return
    await finance('migrate', { confirm: true })
    return refresh()
  }
  if (prefix === 'book') {
    entries.setFilters()
    return go(parts[0])
  }
  if (prefix === 'book-private') {
    if (s.local) await finance('settings', { ...context.base.settings, privacy: !context.privacy })
    else sessionStorage.setItem('ledger-private', context.privacy ? '0' : '1')
    return refresh()
  }
  if (prefix === 'book-prev' || prefix === 'book-next') {
    const { monthStart, weekStart } = context.base.settings
    const next = period(context.from, 'month', monthStart, weekStart, prefix === 'book-prev' ? -1 : 1)
    if (next.from < '1900-01-01' || next.to > '9998-12-31') throw new Error('日期超出范围')
    selectDay(next.from <= context.today && next.to >= context.today ? s.today : next.from)
    entries.changeMonth()
    return refresh()
  }
  const module = await modules[prefix]()
  return module.action(parts.join(':'), context)
}
export async function ledgerSubmit(form, submitter) {
  if (form.dataset.saving) return
  form.dataset.saving = '1'
  try {
    const module = await modules[form.id === 'editor' ? 'trade' : form.id.split('-')[0]]()
    return await module.submit(form, context, submitter)
  } finally {
    delete form.dataset.saving
  }
}
export const changeMonth = entries.changeMonth
