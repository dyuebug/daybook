import { modal, show } from '../../app/dialog.js'
import { dialog, field } from '../../shared/forms.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { byId, finance, requestId, select } from './api.js'
import { calculate } from './calculator.js'
import { cents, monthDay } from './periods.js'

const symbols = {
  target: '目标', house: '住房', car: '购车', mountain: '旅行', 'book-open': '学习',
  'heart-pulse': '健康', gift: '礼物', smartphone: '数码', leaf: '备用金',
}
const moves = { deposit: '存入', withdraw: '取出', transfer: '转入', initial: '初始已存' }
const states = { pause: 'paused', archive: 'archived', resume: 'active', restore: 'active' }
const account = (ctx, id) => byId(ctx.base.accounts, id)
const accountName = (ctx, id) => account(ctx, id)?.name || '未关联'
const actionButton = (goal, act, label, style = '') => btn('savings:' + act + ':' + goal.id, label, style)

function statusLabel(g, today) {
  if (g.status === 'paused') return '已暂停'
  if (g.status === 'archived') return '已归档'
  if (g.completed) return icon('circle-check', 16) + '已完成'
  if (today < g.start) return '未开始'
  if (today > g.due) return '已逾期'
  return g.days ? '剩余 ' + g.days + ' 天' : '今天到期'
}

function pace(g, ctx) {
  if (g.completed) return `<p class="savings-note">${icon('circle-check-big', 16)}已达到储蓄目标，资金仍保留在原账户。</p>`
  if (g.status !== 'active') return '<p class="savings-note">恢复后可继续存入，已存资金仍保留，可随时取出。</p>'
  const required = (value) => value ? ctx.money(value) : '已逾期'
  const estimate = g.estimatedDate || '数据不足'
  return `<div class="savings-pace">
    <div><small>每天需存</small><b>${required(g.daily)}</b></div>
    <div><small>每月需存</small><b>${required(g.monthly)}</b></div>
    <div><small>预计完成</small><b>${esc(estimate)}</b></div>
  </div>`
}

function goalCard(g, ctx) {
  const idle = g.status !== 'active'
  const late = ctx.today > g.due && !g.completed
  const canSave = !idle && g.start <= ctx.today
  const linked = g.accountId ? esc(accountName(ctx, g.accountId)) : '按存入账户分配'
  const button = (act, label, style) => actionButton(g, act, label, style)
  const symbol = Object.hasOwn(symbols, g.icon) ? g.icon : 'target'
  return `<section class="savings-card ${idle ? 'is-idle' : late ? 'is-late' : ''}" data-goal="${g.id}">
    <div class="savings-top">
      <span class="symbol">${icon(symbol, 22)}</span>
      <div><h2>${esc(g.name)}</h2><small>${linked}</small></div>
      <span class="savings-status">${statusLabel(g, ctx.today)}</span>
      ${btn('savings:edit:' + g.id, icon('square-pen', 16), 'plain', '编辑目标')}
    </div>
    <div class="savings-line savings-totals"><strong>${ctx.money(g.saved)}</strong><b>${g.percent}%</b></div>
    <progress aria-label="储蓄进度" max="100" value="${g.percent}"></progress>
    <div class="savings-line"><small>目标 ${ctx.money(g.target)}</small><small>还差 ${ctx.money(g.remaining)}</small></div>
    ${pace(g, ctx)}
    ${g.note ? '<p class="savings-note">' + esc(g.note) + '</p>' : ''}
    <div class="savings-actions">
      ${canSave ? button('deposit', icon('plus', 15) + '存入', 'soft') : ''}
      ${cents(g.saved) > 0n ? button('withdraw', '取出', 'line') : ''}
      ${canSave && g.accountId ? button('transfer', '账户转入', 'line') : ''}
      ${button('history', icon('chart-no-axes-combined', 16) + '储蓄历史', 'savings-link')}
    </div>
    <div class="savings-controls">
      <small>${esc(g.start)} 至 ${esc(g.due)}</small>
      ${g.status === 'active' && !g.completed ? button('pause', '暂停') : ''}
      ${g.status === 'paused' ? button('resume', '恢复') : ''}
      ${g.status === 'archived' ? button('restore', '取消归档') : button('archive', '归档')}
    </div>
  </section>`
}

export async function view(ctx) {
  if (ctx.privacy) return `<section class="savings-private">
    <div class="section-title">${icon('eye-off')}<h2>储蓄目标</h2></div>
    <p>隐私模式已隐藏储蓄目标和记录。</p>
    ${btn('book-private', '显示金额并管理储蓄目标', 'soft')}</section>`
  ctx.savings = await finance('savings')
  const { goals } = ctx.savings
  const sum = (key) => ctx.money(goals.reduce((total, g) => total + cents(g[key]), 0n))
  const cards = (items) => `<div class="savings-grid">${items.map((g) => goalCard(g, ctx)).join('')}</div>`
  const archived = goals.filter((g) => g.status === 'archived')
  return `<section class="savings-head">
      <div class="section-title">${icon('target')}<h2>储蓄目标</h2>
      ${btn('savings:new', icon('plus', 16) + '新建目标', 'primary')}</div>
      ${goals.length ? `<div class="savings-summary">
        <div><small>全部已存（含归档）</small><strong>${sum('saved')}</strong></div>
        <div><small>合计还差</small><strong>${sum('remaining')}</strong></div>
        <div><small>已完成 / 全部目标</small><strong>${goals.filter((g) => g.completed).length} / ${goals.length}</strong></div>
      </div>` : '<p>为旅行、购房或备用金设定金额和日期，看看每天需要存多少。</p>'}
      <small>储蓄使用账户已有资金，不额外计入资产与收支。已分配的资金取出后可再次使用。</small>
    </section>
    ${cards(goals.filter((g) => g.status !== 'archived'))}
    ${archived.length ? '<h2 class="section-title">已归档</h2>' + cards(archived) : ''}
    ${goals.length ? '<p>每日和每月所需金额按剩余天数和自然月数计算，包含起止当天。预计完成日期按开始至今的日均净存入估算，初始金额不计入速度。未满一天或净存入非正时不估算。</p>' : ''}`
}

function historyChart(rows, ctx) {
  // 横轴为实际记录次序，同一天的多笔变动也逐笔展示。
  const amounts = rows.map((r) => cents(r.balance))
  const peak = amounts.reduce((max, n) => n > max ? n : max, 0n)
  if (!peak) return ''
  const points = amounts.map((amount, i) => {
    const x = Math.round(((i + 1) * 400) / rows.length)
    return x + ',' + (100 - Number(amount * 10000n / peak) / 100)
  }).join(' ')
  return `<div class="savings-chart"><div class="savings-line"><b>已存金额变化</b><small>最高 ${ctx.money(peak)}</small></div>
    <svg viewBox="0 -4 400 108" preserveAspectRatio="none" role="img" aria-label="按记录顺序展示已存金额变化">
      <path d="M0 100 L${points} L400 100 Z"/><polyline points="0,100 ${points}"/>
    </svg><div class="savings-line"><small>存入前</small><small>共 ${rows.length} 笔 · 已存 ${ctx.money(amounts.at(-1))}</small></div>
  </div>`
}

async function history(g, ctx) {
  const rows = await finance('savings/history?id=' + g.id)
  if (!document.querySelector('.savings-card[data-goal="' + g.id + '"]') || modal.open) return
  const entries = [...rows].reverse().map((r) => {
    const incoming = r.kind !== 'withdraw'
    const from = r.fromAccountId ? esc(accountName(ctx, r.fromAccountId)) + ' → ' : ''
    return `<article>
      <div class="savings-line"><b>${moves[r.kind]}</b><b class="savings-${incoming ? 'in' : 'out'}">${incoming ? '+' : '−'}${ctx.money(r.amount)}</b></div>
      <div class="savings-line"><small>${esc(r.date)} · ${from}${esc(accountName(ctx, r.accountId))}</small><small>已存 ${ctx.money(r.balance)}</small></div>
      ${r.note ? '<small>' + esc(r.note) + '</small>' : ''}
    </article>`
  }).join('')
  show(dialog('储蓄历史 · ' + esc(g.name), `<div class="savings-history">${historyChart(rows, ctx)}${entries || '<p>暂无储蓄记录</p>'}</div>`))
}

function accountOptions(ctx, source = ctx.savings.funds) {
  return source.map(({ accountId, available, amount }) => [
    accountId,
    accountName(ctx, accountId) + (amount ? ' · 可取 ' : ' · 可用 ') + ctx.money(amount || available),
  ])
}

function amountField(name, label, value = '', attrs = '') {
  return field(name, label + '（元）', value, 'text', 'inputmode="decimal" maxlength="100" placeholder="0.00" ' + attrs)
}

function openForm(title, content, id, submit, goal, kind = '') {
  show(dialog(title, content, id, submit), () => {
    const form = modal.querySelector('form')
    Object.assign(form.dataset, { id: goal.id || 0, kind, request: requestId() })
    if (kind || goal.id) return
    const fields = form.elements
    const sync = () => {
      const hidden = +fields.accountId.value > 0 || !fields.initial.value.trim() || /^0(\.0{1,2})?$/.test(fields.initial.value.trim())
      fields.initialAccountId.disabled = hidden
      fields.initialAccountId.closest('label').hidden = hidden
    }
    fields.accountId.onchange = fields.initial.oninput = sync
    sync()
  })
}

function editGoal(g, ctx) {
  const options = accountOptions(ctx)
  const locked = g.allocations?.length > 0
  const iconName = Object.hasOwn(symbols, g.icon) ? g.icon : 'target'
  const icons = Object.entries(symbols).map(([name, label]) =>
    `<label title="${label}"><input type="radio" name="icon" value="${name}" aria-label="${label}" ${name === iconName ? 'checked' : ''}><span>${icon(name)}</span></label>`,
  ).join('')
  const dateAttrs = 'required min="1900-01-01" max="9998-12-31"'
  const content =
    field('name', '目标名称', g.name, 'text', 'required autofocus maxlength="40" placeholder="例如，旅行基金"') +
    `<fieldset class="savings-icons"><legend>目标图标</legend><div>${icons}</div></fieldset>` +
    amountField('target', '目标金额', g.target, 'required') +
    '<div class="pair">' +
    field('start', '开始日期', g.start || ctx.today, 'date', dateAttrs) +
    field('due', '目标完成日期', g.due || monthDay(ctx.today, 12), 'date', dateAttrs) + '</div>' +
    select('accountId', '关联储蓄账户', g.accountId || 0, [[0, '不固定，每次手动存入时选择'], ...options], locked ? 'disabled' : '') +
    (locked ? '<small>已存 ' + ctx.money(g.saved) + '，请先全部取出再更换账户。</small>' : '<small>关联账户后可从其他账户转入，已存资金将保留在关联账户。</small>') +
    (g.id ? '' : amountField('initial', '当前已存金额') +
      select('initialAccountId', '已存资金所在账户', '', [['', '请选择账户'], ...options], 'required') +
      '<small>初始金额从所选账户的可用余额中划分，不会新增收入。</small>') +
    field('note', '备注', g.note, 'text', 'maxlength="750"')
  openForm(g.id ? '编辑储蓄目标' : '新建储蓄目标', content, 'savings-editor', '保存', g)
}

function moveGoal(g, ctx, kind) {
  const transfer = kind === 'transfer'
  const withdraw = kind === 'withdraw'
  const destination = account(ctx, g.accountId)
  let choices = withdraw ? g.allocations : ctx.savings.funds
  if (transfer) {
    choices = choices.filter((f) => f.accountId !== g.accountId &&
      account(ctx, f.accountId)?.includeInAssets === destination.includeInAssets)
    if (!choices.length) throw new Error('请先添加另一个计入总资产设置相同的资产账户')
  } else if (g.accountId) {
    choices = choices.filter((f) => f.accountId === g.accountId)
  }
  const hint = transfer
    ? '将生成一笔转账至「' + esc(destination.name) + '」，同时将转入金额分配到该目标。'
    : withdraw ? '取出后资金仍在原账户，可重新分配。' : '从所选账户可用余额中分配，账户余额不变。'
  const caption = transfer ? '转出账户' : withdraw ? '释放资金的账户' : '资金所在账户'
  const options = accountOptions(ctx, choices)
  const content =
    `<div class="savings-hint">${hint}不计入收入或支出。</div>` +
    select(transfer ? 'fromAccountId' : 'accountId', caption, '', [['', '请选择账户'], ...options].slice(options.length === 1 ? 1 : 0), 'required') +
    amountField('amount', moves[kind] + '金额', '', 'required autofocus') +
    field('date', '日期', ctx.today, 'date', `min="${esc(g.start)}" max="${esc(ctx.today)}" required`) +
    field('note', '备注', '', 'text', 'maxlength="750"')
  openForm(moves[kind] + ' · ' + esc(g.name), content, 'savings-move', '确认' + moves[kind], g, kind)
}

function goalFields(g) {
  const { id, version, name, target, start, due, accountId, icon, note, status } = g
  return { id, version, name, target, start, due, accountId, icon, note, status }
}

export async function action(act, ctx) {
  if (ctx.privacy) return
  const [op, id] = act.split(':')
  if (op === 'new') return editGoal({}, ctx)
  const g = byId(ctx.savings.goals, id)
  if (!g) throw new Error('请刷新后重试')
  if (op === 'edit') return editGoal(g, ctx)
  if (op === 'history') return history(g, ctx)
  if (['deposit', 'withdraw', 'transfer'].includes(op)) return moveGoal(g, ctx, op)
  if (!Object.hasOwn(states, op)) return
  if (op === 'archive' && !confirm('归档「' + g.name + '」？已存资金仍分配给此目标，取出后可再次使用。')) return
  await finance('savings/save', { ...goalFields(g), status: states[op], requestId: requestId() })
  return ctx.saved(op === 'pause' ? '目标已暂停' : op === 'archive' ? '目标已归档' : '目标已恢复')
}

export async function submit(form, ctx) {
  if (ctx.privacy) return
  const { id, request, kind } = form.dataset
  const g = byId(ctx.savings.goals, id)
  const v = Object.fromEntries(new FormData(form))
  const data = { id: +id, version: g?.version || 0, requestId: request }
  const editing = form.id === 'savings-editor'
  if (editing) {
    if (v.start > v.due) throw new Error('目标完成日期不能早于开始日期')
    const initial = v.initial?.trim()
    Object.assign(data, {
      name: v.name.trim(), icon: v.icon, note: v.note.trim(), target: calculate(v.target),
      start: v.start, due: v.due, accountId: +(v.accountId ?? g?.accountId ?? 0),
      status: g?.status || 'active', initialAccountId: +v.initialAccountId || 0,
      initial: initial && !/^0(\.0{1,2})?$/.test(initial) ? calculate(initial) : '0.00',
    })
  } else {
    Object.assign(data, {
      kind, amount: calculate(v.amount), date: v.date, note: v.note.trim(),
      accountId: +v.accountId || g.accountId, fromAccountId: +v.fromAccountId || 0,
    })
  }
  const goal = await finance(editing ? 'savings/save' : 'savings/move', data)
  const message = editing ? '储蓄目标已保存' : '已' + moves[kind] + ctx.money(data.amount)
  return ctx.saved(goal.completed && !g?.completed ? '「' + goal.name + '」储蓄目标已完成！' : message)
}
