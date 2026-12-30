import { btn, icon, empty, esc } from '../../shared/ui.js'
import { s, pageSize } from '../../shared/state.js'
import { openRelated } from '../links/entries.js'
import { cn, add, date, diff } from '../../shared/dates.js'
import { modal, show } from '../../app/dialog.js'
import { field, dialog } from '../../shared/forms.js'
import {
  byId,
  catOptions,
  categoryName,
  enabledCategories,
  exportRows,
  finance,
  itemOptions,
  select,
  symbol,
  types,
} from './api.js'
import { cents } from './periods.js'

let filters = {},
  offset = 0,
  calendar = false,
  selection = [],
  selectedDay = ''
export function setFilters(query = {}) {
  filters = { ...query }
  offset = 0
  calendar = false
  selectedDay = ''
}
export function changeMonth() {
  delete filters.from
  delete filters.to
  selectedDay = ''
  offset = 0
}
function query(ctx) {
  return ctx.page === 'trash'
    ? { deleted: 1, from: '1900-01-01', to: '9998-12-31' }
    : { from: ctx.from, to: ctx.to, ...filters }
}

function row(t, ctx, options = {}) {
  const { base, money } = ctx
  const k = t.type
  const category = byId(base.categories, t.categoryId)
  const label = categoryName(base, t.categoryId)
  const account = (id) => byId(base.accounts, id)?.name || '未分配'
  const right = t.toAccountId ? ' → ' + account(t.toAccountId) : ''
  const extras = [
    t.time,
    types[k],
    label,
    account(t.accountId) + right,
    t.merchant,
    t.note,
    ...(t.tags || []).map((tag) => '#' + tag),
    t.hasAttachment && '图片',
    cents(t.fee || '0') && '手续费 ' + money(t.fee),
    cents(t.interest || '0') && '利息 ' + money(t.interest),
  ].filter(Boolean)
  const sign =
    {
      income: '+',
      expense: '−',
      refund: '↩ +',
      transfer: '⇄ ',
      borrow: '↙ ',
      lend: '↗ ',
      repay: '↗ ',
      collect: '↙ ',
    }[k] || (cents(t.entries?.[0]?.delta || '0') < 0n ? '−' : '+')
  const fallback = { transfer: 'repeat-2', refund: 'refresh-cw', adjustment: 'scale' }[k] || 'wallet'
  const pick = !options.recent && t.source !== 'savings' ? `<input type="checkbox" data-pick="${t.id}" aria-label="勾选${esc(t.title)}">` : ''
  const edit = k !== 'adjustment' && !t.deleted && t.source !== 'savings'
  const action = edit ? 'entries:edit:' + t.id : 'entries:detail:' + t.id
  const extra = t.deleted
    ? btn('entries:restore:' + t.id, '恢复', 'soft')
    : btn('entries:detail:' + t.id, icon('ellipsis'), 'plain', '查看详情')
  return `<div class="row book-row ${k}">
    ${pick}${symbol(category, fallback)}
    ${btn(action, `<b>${esc(t.title || label || types[k])}</b><small>${esc(extras.join(' · '))}</small>`, 'rowbody')}
    <strong>${sign}${money(t.amount)}</strong>${extra}</div>`
}

function rows(data, ctx, recent = false) {
  let last
  const totals = new Map((data.days || []).map((x) => [x.date, x]))
  return data.items
    .map((t) => {
      const daily = totals.get(t.date)
      const summary = !recent && daily && !t.deleted ? daySummary(daily, ctx) : ''
      const heading = last === t.date ? '' : `<div class="book-day"><b>${cn(t.date)}</b>${summary}</div>`
      last = t.date
      return heading + row(t, ctx, { recent })
    })
    .join('')
}
function daySummary(day, ctx) {
  return `<small>收 ${ctx.money(day.income)}　支 ${ctx.money(day.expense)}　余 ${ctx.money(cents(day.income) - cents(day.expense))}</small>`
}
export async function recent(ctx) {
  const data = await finance('transactions?' + new URLSearchParams({ from: ctx.from, to: ctx.to, limit: 10 }))
  const agent = s.local
    ? `<section class="ledger-agent"><h2>${icon('headset')} 一句话记账</h2>
    <p>发送「午饭 25，下班打车 32 元」，Agent 会逐笔分类，等你确认后再入账。</p>
    ${btn('ledger-chat', '打开 Agent 对话' + icon('arrow-right', 16), 'soft')}</section>`
    : ''
  const templates = ctx.base.templates?.length
    ? `<section><div class="section-title"><h2>快捷模板</h2>${btn('book:templates', '管理', 'soft')}</div><div class="book-actions">${ctx.base.templates
        .slice(0, 6)
        .map((t) => btn('entries:template:' + t.id, esc(t.name), 'line'))
        .join('')}</div></section>`
    : ''
  return `<div class="book-columns"><section class="ledger-list"><div class="section-title"><h2>最近账单</h2>${btn('book:transactions', '查看全部' + icon('arrow-right', 16), 'soft')}</div>
    ${rows(data, ctx, true) || empty('ledger', '这个账期还没有账单', btn('new:expense', '记录第一笔支出', 'soft'))}</section>
    <div><section><div class="section-title"><h2>快捷操作</h2></div><div class="book-actions">${btn('new:expense', '支出', 'line')}${btn('new:income', '收入', 'line')}${btn('entries:transfer', '转账', 'line')}${btn('book:templates', '模板', 'line')}</div></section>
    ${templates}${agent}</div></div>`
}

const flows = { income: '统计收入', expense: '净支出', inflow: '账户流入', outflow: '账户流出' }
const scopes = { stats: '计入收支统计', budget: '计入预算' }
function filterForm(ctx) {
  const { base } = ctx
  const f = query(ctx)
  const pair = (a, b) => '<div class="pair">' + a + b + '</div>'
  const html =
    field('q', '关键词', f.q, 'search', 'placeholder="账单事项、商户或备注" autofocus') +
    pair(field('from', '开始日期', f.from, 'date'), field('to', '结束日期', f.to, 'date')) +
    pair(
      select('type', '类型', f.type, [['', '全部'], ...Object.entries(types)]),
      select('accountId', '账户', f.accountId, [['', '全部'], ...itemOptions(base.accounts)]),
    ) +
    select('scope', '统计口径', f.scope, [['', '全部账单'], ...Object.entries(scopes)]) +
    select('categoryId', '分类', f.categoryId, [['', '全部'], ...catOptions(base, base.categories)]) +
    pair(
      field('min', '最低金额', f.min, 'text', 'inputmode="decimal"'),
      field('max', '最高金额', f.max, 'text', 'inputmode="decimal"'),
    ) +
    pair(field('tag', '标签', f.tag), field('merchant', '商户', f.merchant))
  show(dialog('筛选账单', html, 'entries-filter', '应用', btn('entries:reset', '重置', 'soft')))
}
function calendarView(data, ctx) {
  const map = new Map(data.days.map((d) => [d.date, d]))
  const first = (ctx.base.settings.weekStart || 1) % 7
  const lead = (date(ctx.from).getUTCDay() - first + 7) % 7
  const labels = Array.from({ length: 7 }, (_, i) => `<b>${'日一二三四五六'[(i + first) % 7]}</b>`).join('')
  const cells = Array.from({ length: diff(ctx.to, ctx.from) + 1 }, (_, i) => {
    const d = add(ctx.from, i),
      summary = map.get(d)
    const caption = summary ? daySummary(summary, ctx) : ''
    const amounts = summary
      ? `<span>+${ctx.money(summary.income)}</span><span>−${ctx.money(summary.expense)}</span><span>余 ${ctx.money(cents(summary.income) - cents(summary.expense))}</span>`
      : ''
    return btn(
      'entries:day:' + d,
      `<b>${+d.slice(8)}</b>${amounts}`,
      (selectedDay === d ? 'active ' : '') + (summary ? 'filled ' : '') + (d === ctx.today ? 'current' : ''),
      cn(d) + ' ' + caption.replace(/<[^>]+>/g, ''),
    )
  }).join('')
  const day = selectedDay && map.get(selectedDay)
  return `<div class="book-calendar">${labels}${'<i></i>'.repeat(lead)}${cells}</div>
    ${
      selectedDay
        ? `<div class="book-day"><b>${cn(selectedDay)}</b>${day ? daySummary(day, ctx) : '<small>当日暂无收支</small>'}
      ${btn('entries:add:' + selectedDay, '当日记账', 'soft')}</div>`
        : '<small>选择日期查看明细或为当天记账</small>'
    }`
}

export async function view(ctx) {
  const trash = ctx.page === 'trash'
  const useCalendar = !trash && calendar
  const f = query(ctx)
  const listParams = { ...f, offset, limit: pageSize }
  if (useCalendar && selectedDay) listParams.from = listParams.to = selectedDay
  const data = await finance('transactions?' + new URLSearchParams(listParams))
  if (!data.items.length && offset) {
    offset = 0
    return view(ctx)
  }
  ctx.items = data.items
  const summary =
    useCalendar && selectedDay ? await finance('transactions?' + new URLSearchParams({ ...f, limit: 1 })) : data
  const tabs = ['', 'expense', 'income', 'transfer']
    .map((k) => btn('entries:type:' + k, types[k] || '全部', (f.type || '') === k ? 'active' : ''))
    .join('')
  const buttons = trash
    ? ''
    : `<div class="book-tabs">${tabs}</div>${btn('entries:filter', icon('search', 15) + '筛选', 'line')}${btn('entries:calendar', icon(useCalendar ? 'list-checks' : 'calendar', 15) + (useCalendar ? '列表' : '日历'), 'line')}`
  const tags = Object.keys(filters)
    .map((k) => {
      const val = filters[k]
      if (k === 'scope') return `<span>${scopes[val]}</span>`
      if (k === 'flow') return `<span>${flows[val]}</span>`
      if (k === 'ids') return `<span>助手选中 ${val.split(',').length} 笔</span>`
      const labels = {
        from: '从 ',
        to: '至 ',
        min: '最低 ¥',
        max: '最高 ¥',
        q: '搜索 ',
        tag: '#',
        merchant: '商户 ',
      }
      const caption =
        k === 'categoryId'
          ? (val === '0' ? '未分类费用' : categoryName(ctx.base, val))
          : k === 'accountId'
            ? byId(ctx.base.accounts, val)?.name
            : k === 'type'
              ? types[val]
              : (labels[k] || '') + val
      return `<span>${esc(caption)}</span>`
    })
    .join('')
  const all = `<label class="toggle"><input type="checkbox" id="book-all">本页全选</label>`
  const batch = trash
    ? btn('entries:batch:restore', '批量恢复', 'soft')
    : btn('entries:batch:category', '修改分类', 'line') + btn('entries:batch:delete', '批量删除', 'danger')
  const download =
    !trash && s.local
      ? btn('entries:export:csv', 'CSV', 'line', '导出筛选结果 CSV') +
        btn('entries:export:xlsx', 'Excel', 'line', '导出筛选结果 Excel')
      : ''
  return `<section class="ledger-list"><div class="section-title"><h2>${trash ? '回收站' : '账单明细'} · ${data.total}</h2>${buttons}</div>
    ${!trash && tags ? '<div class="ledger-filter book-actions">' + tags + btn('entries:reset', '清除筛选', 'soft') + '</div>' : ''}
    ${useCalendar ? calendarView(summary, ctx) : ''}
    ${
      data.items.length
        ? `<div class="book-actions book-batch">${all}${batch}${download}</div>${rows(data, ctx)}`
        : empty(
            'ledger',
            trash ? '回收站是空的' : '没有符合条件的账单',
            trash ? '' : btn('entries:reset', '查看本期账单', 'soft'),
          )
    }
    <div class="pager">${offset ? btn('entries:back', '上一页', 'line') : ''}${offset + data.items.length < data.total ? btn('entries:next', '下一页', 'line') : ''}</div></section>`
}

function detail(t, ctx) {
  let html = `<h2>${esc(t.title)} · ${ctx.money(t.amount)}</h2><p>${esc([t.date, t.time, types[t.type], categoryName(ctx.base, t.categoryId), t.merchant, t.note, ...(t.tags || [])].filter(Boolean).join(' · '))}</p>`
  html += t.entries
    .map(
      (e) =>
        `<div class="book-day">${esc(byId(ctx.base.accounts, e.accountId)?.name)} <b>${ctx.money(e.delta)}</b></div>`,
    )
    .join('')
  if (t.originalTransactionId) html += btn('entries:detail:' + t.originalTransactionId, '查看原消费', 'soft')
  html += `<small>来源 ${t.source === 'savings' ? '储蓄转入' : esc(t.source)} · 编号 ${t.id}</small><div class="book-actions">`
  if (t.source === 'savings') html += '<p>此转账关联储蓄历史。如需转回，请先在储蓄目标中取出对应金额，再记录反向转账。</p>'
  else if (t.deleted) html += btn('entries:restore:' + t.id, '恢复', 'primary')
  else if (t.type === 'adjustment') html += btn('entries:delete:' + t.id, '删除校准记录', 'danger')
  else
    html +=
      btn('entries:edit:' + t.id, '编辑', 'primary') +
      btn('entries:copy:' + t.id, '复制', 'line') +
      (t.type === 'expense' ? btn('entries:refund:' + t.id, '关联退款', 'soft') : '')
  if (s.local && !ctx.privacy && !t.deleted) html += btn('entries:links:'+t.id, '项目与标签', 'line')
  show(dialog('账单详情', html + '</div>'))
}

async function batch(action, ctx, categoryId = 0) {
  if (
    !confirm(
      '确认对选中的 ' +
        selection.length +
        ' 笔账单执行' +
        { delete: '删除', restore: '恢复', category: '分类修改' }[action] +
        '？',
    )
  )
    return
  await finance('batch', { action, items: selection, categoryId })
  return ctx.saved('批量操作已完成')
}
export async function action(act, ctx) {
  const [cmd, arg] = act.split(':')
  switch (cmd) {
    case 'links': {
      if (!s.local || ctx.privacy) throw Error('仅本机关闭财务隐私后可查看关联')
      const control = modal.querySelector('[data-act="entries:links:'+CSS.escape(arg)+'"]')
      return openRelated(control,{kind:'transaction',instance:s.instance,id:arg},()=>modal.open && s.local && !ctx.privacy)
    }
    case 'template':
      return ctx.openEditor({ ...byId(ctx.base.templates, arg).transaction, date: ctx.today, time: ctx.clock })
    case 'transfer':
      return ctx.openEditor({ type: 'transfer' })
    case 'add':
      return ctx.openEditor({ date: arg })
    case 'filter':
      return filterForm(ctx)
    case 'export':
      return exportRows(query(ctx), arg)
    case 'reset':
      modal.close()
      setFilters()
      break
    case 'type':
      if (arg) filters.type = arg
      else delete filters.type
      offset = 0
      break
    case 'calendar':
      calendar = !calendar
      changeMonth()
      break
    case 'day':
      selectedDay = selectedDay === arg ? '' : arg
      offset = 0
      break
    case 'next':
      offset += pageSize
      window.scrollTo(0, 0)
      break
    case 'back':
      offset = Math.max(0, offset - pageSize)
      window.scrollTo(0, 0)
      break
    case 'batch': {
      const selected = [...document.querySelectorAll('.ledger-list [data-pick]:checked')].map((el) =>
        byId(ctx.items, el.dataset.pick),
      )
      selection = selected.map(({ id, version }) => ({ id, version }))
      if (!selection.length) throw new Error('请先勾选账单')
      if (arg !== 'category') return batch(arg, ctx)
      const type = selected[0].type
      if (!['income', 'expense'].includes(type) || selected.some((x) => x.type !== type))
        throw new Error('仅支持同时修改同类收入或支出')
      return show(
        dialog(
          '修改分类',
          select(
            'categoryId',
            '目标分类',
            '',
            [['', '请选择'], ...catOptions(ctx.base, enabledCategories(ctx.base, type))],
            'required',
          ),
          'entries-category',
        ),
      )
    }
    default: {
      const t = await finance('transaction?id=' + Number(arg))
      if (cmd === 'restore' || cmd === 'delete') {
        if (!confirm('确定' + (cmd === 'restore' ? '恢复' : '删除') + '「' + t.title + '」？')) return
        await finance(cmd, { id: t.id, version: t.version })
        return ctx.saved(cmd === 'restore' ? '账单已恢复' : '已移入回收站')
      }
      if (cmd === 'detail' || t.source === 'savings') return detail(t, ctx)
      if (cmd === 'copy')
        return ctx.openEditor({ ...t, id: 0, version: 0, date: ctx.today, time: ctx.clock, ruleKeyword: '' })
      if (cmd === 'refund')
        return ctx.openEditor({
          type: 'refund',
          accountId: t.accountId,
          title: t.title + '退款',
          originalTransactionId: t.id,
        })
      return ctx.openEditor(t)
    }
  }
  return ctx.render()
}
export function submit(form, ctx) {
  const values = Object.fromEntries(new FormData(form))
  if (form.id === 'entries-category') return batch('category', ctx, +values.categoryId)
  if (values.from && values.to && values.from > values.to) throw new Error('结束日期不能早于开始日期')
  setFilters(Object.fromEntries(Object.entries(values).filter(([, v]) => v.trim())))
  modal.close()
  return ctx.render()
}
document.addEventListener('change', (e) => {
  if (e.target.id === 'book-all')
    for (const row of document.querySelectorAll('.ledger-list [data-pick]')) row.checked = e.target.checked
  if (e.target.matches('[data-pick]'))
    document.querySelector('#book-all').checked = !document.querySelector('.ledger-list [data-pick]:not(:checked)')
})
