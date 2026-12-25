import { show, modal } from '../../app/dialog.js'
import { btn, esc, icon, empty } from '../../shared/ui.js'
import { check, dialog, field } from '../../shared/forms.js'
import { diff } from '../../shared/dates.js'
import {
  activeAccounts,
  byId,
  catOptions,
  categoryName,
  enabledCategories,
  finance,
  itemOptions,
  select,
  types,
} from './api.js'
import { cents, divide, monthDay, percent, period } from './periods.js'
import { calculate } from './calculator.js'

const budgetNames = { month: '月度总预算', year: '年度总预算', category: '分类预算', custom: '自定义预算' }
const units = { day: '天', week: '周', month: '月', quarter: '季度', year: '年' }
const labels = { template: '记账模板', schedule: '周期任务', budget: '预算' }
const title = (heading, actions = '') => `<div class="section-title"><h2>${heading}</h2>${actions}</div>`
const command = (act, label, cls = 'line') => btn('planning:' + act, label, cls)
const control = (act, label, name) => btn('planning:' + act, icon(name, 16), 'plain', label)
const newButton = (kind) => command('edit:' + kind, icon('plus', 16) + '新建' + labels[kind], 'primary')
const controls = (kind, id) =>
  control('edit:' + kind + ':' + id, '编辑' + labels[kind], 'square-pen') +
  control('remove:' + kind + ':' + id, '删除' + labels[kind], 'trash-2')
const paired = (...fields) => '<div class="fp-pair">' + fields.join('') + '</div>'
const dateField = (name, label, value, required = true) =>
  field(name, label, value, 'date', 'min="1900-01-01" max="9998-12-31"' + (required ? ' required' : ''))
const amountField = (value) =>
  field('amount', '金额（元）', value, 'text', 'inputmode="decimal" required placeholder="0.00" maxlength="100"')

export function progress(item, ctx, compact = false) {
  const { today, money } = ctx
  if (ctx.privacy) return '<div class="fp-progress"><small>预算金额与进度已隐藏</small></div>'
  const amount = cents(item.amount),
    used = cents(item.used),
    left = amount - used
  const days = diff(item.to, item.from) + 1
  const remaining = Math.min(days, Math.max(0, diff(item.to, today) + 1))
  const elapsed = Math.min(days, Math.max(0, diff(today, item.from) + 1))
  const warning = used * 100n >= BigInt(item.threshold || 80) * amount
  const status = left < 0n ? '超支' : !left ? '预算用尽' : warning ? '接近预算' : '正常'
  const share = amount > 0n ? Number((used * 10000n) / amount) / 100 : 0
  return `<div class="fp-progress ${left <= 0n ? 'over' : warning ? 'warning' : ''}">
    <div><span>${status} · ${percent(used, amount)}</span><b>${money(used)} / ${money(amount)}</b></div>
    <div class="fp-track"><i style="width:${Math.max(0, Math.min(share, 100))}%"></i><em style="left:${(elapsed * 100) / days}%" title="账期进度"></em></div>
    <div><small>${left < 0n ? '已超' : '剩余'} ${money(left < 0n ? -left : left)}</small>
    <small>${remaining ? '剩 ' + remaining + ' 天 · 日均可用 ' + money(divide(left > 0n ? left : 0n, remaining)) : '账期结束'}</small></div>
    ${compact ? '' : '<small>时间进度 ' + percent(BigInt(elapsed), BigInt(days)) + ' · 提醒阈值 ' + item.threshold + '%</small>'}
  </div>`
}

function budgets(ctx) {
  const all = [...ctx.base.budgets].sort((a, b) => b.from.localeCompare(a.from))
  const grouped = [
    ['执行中', all.filter((b) => b.from <= ctx.today && b.to >= ctx.today)],
    ['尚未开始', all.filter((b) => b.from > ctx.today)],
    ['已结束', all.filter((b) => b.to < ctx.today)],
  ]
  return `<section>${title('预算管理', newButton('budget'))}<small>总预算和分类预算单独计算。竖线代表时间进度，按退款发生日冲减支出。</small>
    ${
      !all.length
        ? empty('ledger', '设置第一份预算，逐日跟踪消费进度')
        : grouped
            .map(([group, items]) =>
              items.length
                ? `
      <h3>${group} · ${items.length}</h3><div class="fp-grid">${items
        .map(
          (b) => `
      <article class="fp-panel">${title(esc(b.name), controls('budget', b.id))}
      <small>${budgetNames[b.kind]} ${esc(categoryName(ctx.base, b.categoryId))} · ${b.from} 至 ${b.to}</small>
      ${progress(b, ctx)}
      <div class="fp-tools">${command('detail:' + b.id, '查看账单', 'muted')}${command('copy:' + b.id, icon('copy', 15) + '复制到下个月', 'soft')}</div></article>`,
        )
        .join('')}</div>`
                : '',
            )
            .join('')
    }
    </section>`
}

function budgetForm(ctx, item = {}, copy = false) {
  const kind = item.kind || 'month'
  const range = kind === 'year' ? period(ctx.today, 'year') : ctx
  let from = item.from || range.from,
    to = item.to || range.to
  const month = (day) => period(day, 'month', ctx.base.settings.monthStart)
  if (copy) {
    const same = month(from)
    if (from === same.from && to === same.to) {
      const next = period(from, 'month', ctx.base.settings.monthStart, 1, 1)
      from = next.from
      to = next.to
    } else {
      from = monthDay(from, 1)
      to = monthDay(to, 1)
    }
  }
  const cats = catOptions(ctx.base, enabledCategories(ctx.base, 'expense'))
  const heading = copy ? '复制预算' : item.id ? '编辑预算' : '新建预算'
  const html =
    field('name', '预算名称', item.name || '', 'text', 'required autofocus maxlength="40"') +
    paired(select('kind', '预算类型', kind, Object.entries(budgetNames)), amountField(item.amount)) +
    select('categoryId', '支出分类', item.categoryId, [[0, '全部支出'], ...cats]) +
    paired(dateField('from', '开始日期', from), dateField('to', '结束日期', to)) +
    field('threshold', '提醒阈值（%）', item.threshold || 80, 'number', 'min="1" max="100" required') +
    '<small>月度及年度预算按开始日期所在账期计算。需要自由调整日期时选择自定义。</small>'
  show(dialog(heading, html, 'planning-budget'), () => {
    const form = modal.querySelector('form')
    form.dataset.id = copy ? 0 : item.id || 0
    const f = form.elements
    function sync() {
      const kind = f.kind.value
      const fixed = kind === 'month' || kind === 'year'
      f.categoryId.disabled = fixed
      f.to.readOnly = fixed
      if (fixed && f.from.value) {
        const p = period(f.from.value, kind, ctx.base.settings.monthStart)
        f.from.value = p.from
        f.to.value = p.to
      }
    }
    f.kind.onchange = sync
    f.from.onchange = sync
    sync()
  })
}

function loans(ctx) {
  const { base, money, today } = ctx
  const sum = (kind) => money(base.loans.filter((l) => l.type === kind).reduce((n, l) => n + cents(l.remaining), 0n))
  const list = (settled) =>
    base.loans
      .filter((l) => (cents(l.remaining) === 0n) === settled)
      .map((l) => {
        const borrowed = l.type === 'borrow'
        const overdue = !settled && l.dueDate && l.dueDate < today
        const account = byId(base.accounts, l.accountId)
        return `<article class="fp-panel">
      ${title((borrowed ? '借入 · ' : '借出 · ') + esc(l.party), control('open:' + l.id, '查看借贷账单', 'square-pen'))}
      <small>${l.date} · ${esc(account?.name)} ${l.dueDate ? ' · 到期 ' + l.dueDate : ''}</small>
      <div class="fp-progress"><div><small>本金 ${money(l.amount)}</small><small>${borrowed ? '已还' : '已收'} ${money(l.paid)}</small></div>
      <div class="fp-track"><i style="width:${ctx.privacy ? '0%' : percent(cents(l.paid), cents(l.amount))}"></i></div>
      <div><b>${settled ? '已结清' : (borrowed ? '待还 ' : '待收 ') + money(l.remaining)}</b>${overdue ? '<span class="fp-alert">已逾期</span>' : ''}
      ${settled ? '' : command('settle:' + l.id, borrowed ? '还款' : '收回', 'soft')}</div></div>
      ${l.note ? '<small>' + esc(l.note) + '</small>' : ''}</article>`
      })
      .join('')
  const closed = list(true)
  return `<section>${title('借贷管理', command('new:borrow', '借入', 'soft') + command('new:lend', '借出', 'soft'))}
    <div class="fp-pair"><div><small>剩余待收</small><strong>${sum('lend')}</strong></div><div><small>剩余待还</small><strong>${sum('borrow')}</strong></div></div>
    <p>本金不计入日常收支，利息单独统计。支持部分和全部结清。</p>
    <div class="fp-grid">${list(false) || '<small>暂无未结清借贷</small>'}</div>
    ${closed ? '<h3>已结清</h3><div class="fp-grid">' + closed + '</div>' : ''}</section>`
}

function templates(ctx, schedule) {
  const kind = schedule ? 'schedule' : 'template'
  const rows = schedule ? ctx.base.schedules.filter((item) => !item.subscription) : ctx.base.templates
  const cards = rows
    .map((item) => {
      const t = item.transaction
      const account = byId(ctx.base.accounts, t.accountId)
      const desc =
        categoryName(ctx.base, t.categoryId) || byId(ctx.base.accounts, t.toAccountId)?.name || t.party || t.title
      const overdue = schedule && !item.paused && item.next && item.next < ctx.today
      return `<article class="fp-panel">${title(esc(item.name), controls(kind, item.id))}
      <div class="fp-line"><b>${esc(types[t.type])} · ${ctx.money(t.amount)}</b><small>${esc(account?.name)} · ${esc(desc)}</small></div>
      ${
        schedule
          ? `<p>每 ${item.interval} ${esc(units[item.unit])} · ${esc(item.time)} · ${item.mode === 'auto' ? '自动记账' : '仅提醒'}<br>
       ${item.paused ? '已暂停' : item.next ? '下次执行 ' + esc(item.next) : '已结束'}</p>
       ${overdue ? '<p class="fp-alert">有逾期待执行任务，如未自动补记，请检查关联账户、分类或借款余额。</p>' : ''}
       <div class="fp-tools">${command('history:' + item.id, '执行历史', 'line')}${command('toggle:' + item.id, item.paused ? '恢复' : '暂停', 'soft')}</div>`
          : `<p>${esc(t.note || t.title)}</p>${command('use:' + item.id, '用模板记一笔', 'soft')}`
      }</article>`
    })
    .join('')
  const subscriptions = schedule ? btn('book:subscriptions', '订阅与固定开销', 'soft') : ''
  return `<section>${title(schedule ? '周期记账' : '快捷记账模板', subscriptions + newButton(kind))}
    <p>${schedule ? '按账本时区执行。短月自动落到月末，恢复运行后会补查遗漏的周期。' : '选择模板后可修改金额、分类和账户，再确认保存。'}</p>
    ${cards ? '<div class="fp-grid">' + cards + '</div>' : empty('ledger', '暂无' + labels[kind])}</section>`
}

function templateForm(ctx, kind, item = {}) {
  const { base, today } = ctx
  const schedule = kind === 'schedule'
  const t = item.transaction || {}
  const accounts = itemOptions(activeAccounts(base))
  const type = t.type || 'expense'
  const cats = (dir) => catOptions(base, enabledCategories(base, dir))
  const transactionTypes = ['expense', 'income', 'transfer', 'repay', 'collect']
  const loanSelect = (name, direction, label) => {
    const options = base.loans
      .filter((l) => l.type === direction && (cents(l.remaining) > 0n || t.loanId === l.id))
      .map((l) => [l.id, l.party + ' · ' + l.date + ' · 剩余 ' + ctx.money(l.remaining)])
    return select(name, label, t.loanId, [['', '请选择未结清的借贷'], ...options], 'required')
  }
  const extra = (name, label) =>
    field(
      name,
      label,
      cents(t[name] || '0') ? t[name] : '',
      'text',
      'inputmode="decimal" placeholder="0.00" maxlength="100"',
    )
  const html =
    field('name', '名称', item.name, 'text', 'required autofocus maxlength="40"') +
    paired(
      select(
        'type',
        '交易类型',
        type,
        transactionTypes.map((k) => [k, types[k]]),
      ),
      amountField(t.amount),
    ) +
    select('accountId', '交易账户', t.accountId || base.settings.defaultAccountId, accounts, 'required') +
    select('toAccountId', '转入账户', t.toAccountId, [[0, '请选择'], ...accounts]) +
    extra('fee', '转账手续费（元）') +
    loanSelect('repay', 'borrow', '关联借入') +
    loanSelect('collect', 'lend', '关联借出') +
    extra('interest', '本次利息（元）') +
    select('expense', '支出分类', t.categoryId, cats('expense')) +
    select('income', '收入分类', t.categoryId, cats('income')) +
    field('title', '事项', t.title || '', 'text', 'maxlength="80"') +
    field('note', '备注', t.note || '') +
    check('includeInStats', '计入收支统计', t.includeInStats ?? true) +
    check('includeInBudget', '计入预算', t.includeInBudget ?? true) +
    (schedule
      ? paired(
          field('interval', '每隔', item.interval || 1, 'number', 'min="1" max="1000" required'),
          select('unit', '周期', item.unit || 'month', Object.entries(units)),
        ) +
        paired(
          dateField('start', '开始日期', item.start || today),
          dateField('end', '结束日期（可选）', item.end || '', false),
        ) +
        paired(
          field('time', '执行时间', item.time || '09:00', 'time', 'required'),
          select('mode', '执行方式', item.mode || 'remind', [
            ['remind', '仅提醒'],
            ['auto', '自动记账'],
          ]),
        ) +
        check('paused', '暂停执行', item.paused)
      : '')
  show(dialog((item.id ? '编辑' : '新建') + labels[kind], html, 'planning-' + kind), () => {
    const form = modal.querySelector('form')
    form.dataset.id = item.id || 0
    const f = form.elements
    function sync() {
      const value = f.type.value
      const shown = {
        expense: value === 'expense',
        income: value === 'income',
        toAccountId: value === 'transfer',
        fee: value === 'transfer',
        repay: value === 'repay',
        collect: value === 'collect',
        interest: ['repay', 'collect'].includes(value),
        includeInStats: ['expense', 'income'].includes(value),
        includeInBudget: value === 'expense',
      }
      for (const [key, visible] of Object.entries(shown)) {
        f[key].disabled = !visible
        f[key].closest('label').hidden = !visible
      }
    }
    f.type.onchange = sync
    sync()
  })
}

export function view(ctx) {
  if (ctx.page === 'budgets') return budgets(ctx)
  if (ctx.page === 'loans') return loans(ctx)
  return templates(ctx, ctx.page === 'schedules')
}

export async function action(act, ctx) {
  const [op, key, id] = act.split(':')
  const { base, openEditor } = ctx
  if (op === 'new') return openEditor({ type: key })
  if (op === 'edit') {
    const item = byId(base[key + 's'], id)
    return key === 'budget' ? budgetForm(ctx, item) : templateForm(ctx, key, item)
  }
  if (op === 'remove') {
    const item = byId(base[key + 's'], id)
    if (!confirm('删除「' + item.name + '」？已有账单将保留。')) return
    await finance(key + '/delete', { id: +id })
    return ctx.saved('已删除' + labels[key])
  }
  if (op === 'copy') return budgetForm(ctx, byId(base.budgets, key), true)
  if (op === 'detail') {
    const { from, to, categoryId } = byId(base.budgets, key)
    return ctx.filter({ from, to, scope: 'budget', ...(categoryId ? { categoryId } : {}) })
  }
  if (op === 'open') {
    const t = await finance('transaction?id=' + key)
    return openEditor(t)
  }
  if (op === 'settle') {
    const l = byId(base.loans, key)
    return openEditor({
      type: l.type === 'borrow' ? 'repay' : 'collect',
      loanId: l.id,
      amount: l.remaining,
      accountId: l.accountId,
      date: ctx.today,
    })
  }
  if (op === 'use') return openEditor({ ...byId(base.templates, key).transaction, date: ctx.today })
  if (op === 'toggle') {
    const task = byId(base.schedules, key)
    await finance('schedule/save', { ...task, paused: !task.paused })
    return ctx.saved(task.paused ? '周期记账已恢复' : '周期记账已暂停')
  }
  if (op === 'history') {
    const states = { remind: '已提醒', auto: '已记账' }
    const rows = base.runs
      .filter((r) => r.scheduleId === +key)
      .map(
        (r) =>
          `<div class="row"><b class="rowbody">${esc(r.date)}</b>${esc(states[r.status] || r.status)}${r.transactionId ? command('open:' + r.transactionId, '查看账单', 'soft') : ''}</div>`,
      )
      .join('')
    show(dialog('执行历史', rows || '<p>暂无执行记录</p>'))
  }
}

export async function submit(form, ctx) {
  const kind = form.id.slice('planning-'.length)
  const v = Object.fromEntries(new FormData(form))
  const id = +form.dataset.id
  const amount = calculate(v.amount)
  const data = { id, name: v.name.trim() }
  if (kind === 'budget') {
    if (v.to < v.from) throw new Error('结束日期不能早于开始日期')
    if (v.kind === 'category' && !+v.categoryId) throw new Error('请选择分类')
    Object.assign(data, {
      amount,
      kind: v.kind,
      categoryId: +v.categoryId || 0,
      from: v.from,
      to: v.to,
      threshold: +v.threshold,
    })
  } else {
    if (v.type === 'transfer' && (!+v.toAccountId || v.toAccountId === v.accountId))
      throw new Error('请选择另一个转入账户')
    const loan = ['repay', 'collect'].includes(v.type)
    const optional = (value) => (!value || /^0([.]0{1,2})?$/.test(value.trim()) ? '0.00' : calculate(value))
    const selected = +v[v.type] || 0
    if (loan && !selected) throw new Error('请选择未结清的借贷')
    data.transaction = {
      type: v.type,
      amount,
      accountId: +v.accountId,
      toAccountId: +v.toAccountId || 0,
      categoryId: loan ? 0 : selected,
      loanId: loan ? selected : 0,
      fee: optional(v.fee),
      interest: optional(v.interest),
      title: v.title.trim() || data.name,
      note: v.note,
      includeInStats: !!v.includeInStats,
      includeInBudget: !!v.includeInBudget,
    }
    if (kind === 'schedule') {
      if (v.end && v.end < v.start) throw new Error('结束日期不能早于开始日期')
      Object.assign(data, {
        unit: v.unit,
        interval: +v.interval,
        start: v.start,
        end: v.end,
        time: v.time,
        mode: v.mode,
        paused: !!v.paused,
      })
      if (
        !data.paused &&
        v.mode === 'auto' &&
        v.start < ctx.today &&
        !confirm('开始日期早于今天，启用后可能自动补记往期账单。确定继续？')
      )
        return
    }
  }
  await finance(kind + '/save', data)
  return ctx.saved(labels[kind] + '已保存')
}
