import { modal, show } from '../../app/dialog.js'
import { btn, esc, icon, empty } from '../../shared/ui.js'
import { check, dialog, field } from '../../shared/forms.js'
import { diff, add } from '../../shared/dates.js'
import {
  activeAccounts, byId, catOptions, categoryName, enabledCategories, finance, itemOptions, select, symbol,
} from './api.js'
import { calculate } from './calculator.js'

const cycles = { month: '月付', quarter: '季付', half: '半年付', year: '年付' }
const units = { month: '个月', quarter: '个季度', year: '年' }
const states = { active: '有效', paused: '已暂停', cancelled: '已取消', expired: '已到期' }
const results = {
  pending: '待确认', auto: '自动入账', paid: '确认付款', matched: '已关联账单',
  skipped: '已跳过', expired: '到期未续费', removed: '账单已删除',
}
const command = (act, label, style = 'line') => btn('subscriptions:' + act, label, style)
const pair = (a, b) => '<div class="fp-pair">' + a + b + '</div>'
const cycle = (p) => {
  if (p.unit === 'month' && p.interval === 6) return 'half'
  return p.interval > 1 ? 'custom' : p.unit || 'month'
}
const cycleLabel = (p) => cycles[cycle(p)] || `每 ${p.interval} ${units[p.unit]}`
const account = (ctx, id) => esc(byId(ctx.base.accounts, id)?.name)

function summary(ctx) {
  const { subscriptions: data, money } = ctx
  const metric = (label, value) => `<div><small>${label}</small><strong>${value}</strong></div>`
  const category = ({ categoryId, monthly, percent }) => {
    const item = byId(ctx.base.categories, categoryId)
    return `<div class="sub-category">
      ${symbol(item, 'tag')}
      <div><div class="fp-line"><span>${esc(categoryName(ctx.base, categoryId))}</span>
      <b>${money(monthly)} · ${percent}%</b></div>
      <progress max="100" value="${percent}" aria-label="月均费用占比"></progress></div>
    </div>`
  }
  return `<section class="subscriptions-head">
    <div class="section-title">${icon('repeat-2')}<h2>订阅与固定开销</h2>
    ${command('new', icon('plus', 16) + '新建订阅', 'primary')}</div>
    <div class="subscriptions-summary">
      ${metric('本月即将扣费', money(data.upcoming))}
      ${metric('有效订阅', data.activeCount + ' 项')}
      ${metric('月均成本', money(data.monthly))}
      ${metric('年均成本', money(data.yearly))}
    </div>
    <small>月均和年均按有效订阅的单期费用折算。即将扣费含今天，预计金额不计入账本收支。</small>
  </section>
  ${data.items.length ? `<div class="sub-report">
    <section><h2>固定开销</h2>
      <table><thead><tr><th>周期</th><th>计划金额</th><th>已入账</th></tr></thead>
      <tbody><tr><th>本月</th><td>${money(data.monthDue)}</td><td>${money(data.monthPaid)}</td></tr>
      <tr><th>今年</th><td>${money(data.yearDue)}</td><td>${money(data.yearPaid)}</td></tr></tbody></table>
      <small>按自然月和自然年统计。计划按应付日汇总，已入账按账单日期汇总，含自动记账。请以支付渠道的扣款记录为准。</small>
    </section>
    <section><h2>月均费用占比</h2>
      ${data.categories.map(category).join('') || '<p>暂无有效订阅</p>'}
    </section>
  </div>` : ''}`
}

function pending(ctx) {
  const rows = ctx.subscriptions.runs.filter((r) => r.status === 'pending')
  if (!rows.length) return ''
  return `<section class="subscriptions-pending"><h2>待确认付款 · ${rows.length}</h2>
    <small>请核对实际付款。已经记过的支出可以直接关联，未付款可跳过本期。</small>
    ${rows.map((r) => {
      const key = r.scheduleId + ':' + r.date
      return `<div class="sub-row">
        <div><b>${esc(r.title || ctx.plans.get(r.scheduleId).name)}</b><small>应付日 ${esc(r.date)}</small></div>
        <strong>${ctx.money(r.amount)}</strong>
        <div class="book-actions">
          ${command('skip:' + key, '跳过')}
          ${command('pay:' + key, '核对付款', 'soft')}
        </div>
      </div>`
    }).join('')}
  </section>`
}

function subscriptionCard({ plan: p, monthly, yearly, soon }, ctx) {
  const { transaction: t, subscription: sub, id } = p
  const running = sub.status === 'active'
  const status = running && p.start > ctx.today ? '未开始' : states[sub.status]
  const left = p.next ? diff(p.next, ctx.today) : 0
  const date = sub.autoRenew ? '预计扣费' : '到期'
  const next = left === 0 ? '今天' : left < 0 ? '已过期，待处理' : left + ' 天后'
  const op = (name, label, style) => command(name + ':' + id, label, style)
  return `<section class="subscriptions-card" data-plan="${id}">
    <div class="sub-title">
      ${symbol(byId(ctx.base.categories, t.categoryId), 'repeat-2')}
      <div><h2>${esc(p.name)}</h2><small>${esc(categoryName(ctx.base, t.categoryId))} <span class="sub-account">· ${account(ctx, t.accountId)}</span></small></div>
      <span class="sub-state${running ? '' : ' idle'}">${status}</span>
      ${sub.status === 'expired' ? '' : btn('subscriptions:edit:' + id, icon('square-pen', 16), 'plain', '编辑订阅')}
    </div>
    <div class="fp-line sub-price">
      <strong>${ctx.money(t.amount)} <small>${cycleLabel(p)}</small></strong>
      <small>月均 ${ctx.money(monthly)} · 年均 ${ctx.money(yearly)}</small>
    </div>
    ${running && p.next ? `<div class="fp-line sub-due${soon || left < 0 ? ' soon' : ''}">
      <span>${icon('calendar-clock', 16)}${date} · ${esc(p.next)}</span><b>${next}</b>
    </div>` : ''}
    <small>${sub.autoRenew ? '自动续费 · ' + (p.mode === 'auto' ? '自动记账' : '待确认记账') : '到期不续费'} · ${sub.remindDays ? '提前 ' + sub.remindDays + ' 天提醒' : '当天提醒'}</small>
    ${t.note ? '<small class="sub-note">' + esc(t.note) + '</small>' : ''}
    <div class="sub-tools">
      ${op('history', '扣费记录', 'soft')}
      ${running ? op('pause', '暂停') : op('resume', sub.status === 'paused' ? '恢复' : '重新启用')}
      ${running || sub.status === 'paused' ? op('cancel', '取消订阅', 'sub-cancel') : ''}
    </div>
  </section>`
}

export async function view(ctx) {
  if (ctx.privacy) return `<section class="subscriptions-private">
    <div class="section-title">${icon('eye-off')}<h2>订阅与固定开销</h2></div>
    <p>隐私模式已隐藏订阅计划和扣费记录。</p>
    ${btn('book-private', '显示金额并管理订阅', 'soft')}</section>`
  ctx.subscriptions = await finance('subscriptions')
  const { items } = ctx.subscriptions
  ctx.plans = new Map(items.map(({ plan }) => [plan.id, plan]))
  const group = (name, rows) => rows.length ? `<h3 class="sub-group">${name} · ${rows.length}</h3>
    <div class="sub-grid">${rows.map((x) => subscriptionCard(x, ctx)).join('')}</div>` : ''
  const running = items.filter((x) => x.plan.subscription.status === 'active')
    .sort((a, b) => a.plan.next.localeCompare(b.plan.next))
  return summary(ctx) + pending(ctx) +
    group('即将扣费或到期', running.filter((x) => x.soon)) +
    group('进行中与待开始', running.filter((x) => !x.soon)) +
    group('暂停与已结束', items.filter((x) => x.plan.subscription.status !== 'active')) +
    (items.length ? '' : `<section>${empty('ledger', '从会员、手机套餐或每月房租开始，提前安排下一笔开销。')}</section>`)
}

function history(p, ctx) {
  const rows = ctx.subscriptions.runs.filter((r) => r.scheduleId === p.id).map((r) => `
    <article class="sub-row">
      <div><b>${results[r.status] || '待核对'} · ${ctx.money(r.amount)}</b>
      <small>应付 ${esc(r.date)}${r.paidDate ? ' · 账单 ' + esc(r.paidDate) : ''}</small></div>
      ${r.transactionId && r.status !== 'removed' ? btn('entries:detail:' + r.transactionId, '查看账单', 'soft') : ''}
    </article>`)
  show(dialog('扣费记录 · ' + esc(p.name), `<div class="subscriptions-history">
    <small>${esc(p.start)} 开始 · ${cycleLabel(p)} · ${esc(p.time)} 执行</small>
    ${rows.join('') || '<p>尚无执行记录</p>'}</div>`))
}

function edit(p, ctx, resume = false) {
  const { transaction: t = {}, subscription: sub = {} } = p
  const { base, today } = ctx
  const date = (name, label, value) =>
    field(name, label, value, 'date', 'required min="1900-01-01" max="9998-12-31"')
  const choices = (id, rows) => [['', id && !rows.some(([key]) => key === id) ? '原选项不可用，请重选' : '请选择'], ...rows]
  const accounts = choices(t.accountId, itemOptions(activeAccounts(base)))
  const cats = choices(t.categoryId, catOptions(base, enabledCategories(base, 'expense')))
  const unit = cycle(p)
  const next = p.id ? (resume && p.next < today ? '' : p.next) : today
  const content =
    field('name', '订阅名称', p.name, 'text', 'required autofocus maxlength="40" placeholder="例如，云服务器"') +
    pair(field('amount', '每期金额（元）', t.amount, 'text', 'required inputmode="decimal" placeholder="0.00" maxlength="100"'),
      select('unit', '订阅周期', unit, Object.entries({ ...cycles, custom: '自定义' }))) +
    '<div class="sub-interval">' +
    pair(field('interval', '每隔', p.interval || 1, 'number', 'required min="1" max="12" step="1"'),
      select('customUnit', '周期单位', p.unit || 'month', Object.entries(units))) + '</div>' +
    pair(select('accountId', '付款账户', t.accountId || base.settings.defaultAccountId, accounts, 'required'),
      select('categoryId', '费用分类', t.categoryId || '', cats, 'required')) +
    pair(date('start', '开始日期', p.start || today), date('next', '下次扣费日期', next)) +
    pair(field('time', '账本执行时间', p.time || '09:00', 'time', 'required'),
      field('remindDays', '提前提醒天数', sub.remindDays ?? 3, 'number', 'required min="0" max="365" step="1"')) +
    check('autoRenew', '商家会自动续费', sub.autoRenew ?? true) +
    select('mode', '账本处理方式', p.mode || 'remind', [['remind', '仅提醒，付款后确认'], ['auto', '到期自动记账']]) +
    '<p class="sub-help"></p>' +
    field('note', '备注', t.note, 'text', 'maxlength="750"')
  const heading = resume ? '重新启用订阅' : p.id ? '编辑订阅' : '新建订阅'
  show(dialog(heading, content, 'subscriptions-editor'), () => {
    const form = modal.querySelector('form')
    form.dataset.id = p.id || 0
    form.dataset.status = resume ? 'active' : sub.status || 'active'
    const f = form.elements
    const sync = () => {
      form.querySelector('.sub-interval').hidden = f.interval.disabled = f.unit.value !== 'custom'
      f.mode.disabled = !f.autoRenew.checked
      if (f.mode.disabled) f.mode.value = 'remind'
      f.next.closest('label').firstChild.textContent = f.autoRenew.checked ? '下次扣费日期' : '到期日期'
      f.next.min = resume && today > f.start.value ? today : f.start.value || '1900-01-01'
      const hint = !f.autoRenew.checked ? '到期后结束订阅，不生成支出。' :
        f.mode.value === 'auto' ? '到期时自动生成支出，含过去未处理的期次。请核对下次日期。' :
          '到期后等待你确认付款，或关联已有账单。'
      form.querySelector('.sub-help').textContent = hint + '只影响账本，不会操作商家或银行账户。'
    }
    f.unit.onchange = f.mode.onchange = f.autoRenew.onchange = f.start.onchange = sync
    sync()
  })
}

async function payment(p, r, ctx) {
  const id = r.accountId || p.transaction.accountId
  const from = add(r.date, -1)
  const to = add(r.date, 1)
  const query = new URLSearchParams({
    type: 'expense', accountId: id, from: from < '1900-01-01' ? '1900-01-01' : from,
    to: to > ctx.today ? ctx.today : to, limit: 100,
  })
  const { items } = await finance('transactions?' + query)
  if (!document.querySelector('.subscriptions-pending') || modal.open || ctx.privacy) return
  const used = new Set(ctx.base.runs.map((run) => run.transactionId))
  const candidates = items.filter((t) => !used.has(t.id) && t.source !== 'schedule' && !t.subscriptionId)
    .map((t) => [t.id, `${t.date} · ${ctx.money(t.amount)} · ${t.title} #${t.id}`])
  const content = `<p>应付日 ${r.date} · ${account(ctx, id)} · <b>${ctx.money(r.amount)}</b></p>` +
    (candidates.length ? select('candidate', '应付日前后一天的已有支出', '', [['', '请核对是否已经记账'], ...candidates]) : '') +
    field('transactionId', '关联账单编号（可选）', '', 'number', 'min="1" step="1" placeholder="填写编号即可关联已有支出"') +
    field('paidDate', '实际付款日期', r.date, 'date', `required min="1900-01-01" max="${ctx.today}"`) +
    check('separate', '已核对相似账单，确认这是另一笔支出') +
    '<p class="sub-help">填写编号只关联已有支出。留空会先查重，再按本期金额记账。</p>'
  show(dialog('核对付款 · ' + esc(r.title || p.name), content, 'subscriptions-pay', '确认付款'), () => {
    const form = modal.querySelector('form')
    Object.assign(form.dataset, { id: p.id, date: r.date })
    const f = form.elements
    const sync = () => {
      const linked = !!f.transactionId.value
      if (linked) f.separate.checked = false
      f.paidDate.disabled = f.separate.disabled = linked
      if (f.candidate) f.candidate.value = f.transactionId.value
      form.querySelector('.primary').textContent = linked ? '确认关联' : '确认付款'
    }
    if (f.candidate) f.candidate.onchange = () => {
      f.transactionId.value = f.candidate.value
      sync()
    }
    f.transactionId.oninput = sync
  })
}

export async function action(act, ctx) {
  if (ctx.privacy || !ctx.plans) return
  const [op, raw, date] = act.split(':')
  if (op === 'new') return edit({}, ctx)
  const p = ctx.plans.get(+raw)
  if (!p) throw new Error('订阅已变更，请刷新后重试')
  const sub = p.subscription
  if (op === 'history') return history(p, ctx)
  if (op === 'edit') return edit(p, ctx, sub.status === 'expired')
  if (op === 'pay' || op === 'skip') {
    const r = ctx.subscriptions.runs.find((r) => r.scheduleId === p.id && r.date === date && r.status === 'pending')
    if (!r) throw new Error('本期已处理，请刷新后重试')
    if (op === 'pay') return payment(p, r, ctx)
    if (!confirm(`跳过「${p.name}」${date} 这期付款？本期不会生成账单。`)) return
    await finance('subscriptions/resolve', { id: p.id, date, action: 'skip' })
    return ctx.saved('已跳过本期')
  }
  const status = { pause: 'paused', resume: 'active', cancel: 'cancelled' }[op]
  if (!status) return
  if (op === 'resume' && (sub.status !== 'paused' || p.next < ctx.today)) return edit(p, ctx, true)
  if (op === 'cancel' && !confirm(`在账本中取消「${p.name}」？保留历史账单和待确认付款。请另行前往商家关闭续费。`)) return
  await finance('subscriptions/save', { ...p, subscription: { ...sub, status } })
  return ctx.saved(op === 'resume' ? '订阅已恢复' : '订阅' + states[status])
}

export async function submit(form, ctx) {
  if (ctx.privacy) return
  const data = Object.fromEntries(new FormData(form))
  const id = +form.dataset.id
  if (form.id === 'subscriptions-pay') {
    await finance('subscriptions/resolve', {
      id, date: form.dataset.date, action: 'pay', paidDate: data.paidDate || '',
      transactionId: +data.transactionId || 0, separate: !!data.separate,
    })
    return ctx.saved('本期付款已核对')
  }
  const p = ctx.plans.get(id)
  const subscription = {
    status: form.dataset.status, version: p?.subscription.version || 0,
    autoRenew: !!data.autoRenew, remindDays: +data.remindDays,
  }
  const plan = {
    id, name: data.name.trim(), subscription, start: data.start, next: data.next, time: data.time,
    mode: data.mode || 'remind',
    unit: data.unit === 'custom' ? data.customUnit : data.unit === 'half' ? 'month' : data.unit,
    interval: data.unit === 'half' ? 6 : +data.interval || 1,
    transaction: {
      accountId: +data.accountId, categoryId: +data.categoryId,
      amount: calculate(data.amount), note: data.note.trim(),
    },
  }
  await finance('subscriptions/save', plan)
  return ctx.saved('订阅已保存')
}
