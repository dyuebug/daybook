export const $ = (sel) => document.querySelector(sel)
export const meta = {
  home: ['今日概览', 'layout-dashboard'],
  calendar: ['全局日历', 'calendar-days'],
  stats: ['数据统计', 'chart-no-axes-combined'],
  task: ['待办管理', 'circle-check-big'],
  habit: ['习惯打卡', 'target'],
  med: ['用药记录', 'pill'],
  water: ['喝水记录', 'glass-water'],
  weight: ['体重记录', 'scale'],
  sport: ['运动打卡', 'bike'],
  count: ['倒数日', 'timer'],
  note: ['记事本', 'notebook-pen'],
  settings: ['设置', 'settings'],
  search: ['搜索结果', 'search'],
}
export const kinds = ['task', 'habit', 'med', 'water', 'weight', 'sport', 'count', 'note']
export const labels = ['待办', '习惯', '用药', '喝水', '体重', '运动', '倒数日', '笔记']
export const label = (k) => labels[kinds.indexOf(k)]
export const s = {
  page: 'home',
  day: '',
  today: '',
  month: '',
  offset: 0,
  rows: [],
  q: '',
  span: 7,
  chart: 'task',
}
export const icon = (name, size = 19) =>
  `<svg width="${size}" height="${size}" aria-hidden="true"><use href="/icons.svg#${name}"/></svg>`
export const esc = (x) =>
  String(x ?? '').replace(
    /[&<>"']/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c],
  )
export const btn = (act, body, cls = '', title = '') =>
  `<button type="button" data-act="${act}" class="${cls}" ${title ? `title="${title}" aria-label="${title}"` : ''}>${body}</button>`
export const badge = (k, i = meta[k][1]) => `<span class="symbol ${k}">${icon(i, 21)}</span>`
export const date = (d) => new Date(d + 'T12:00:00Z')
export const add = (d, n) => new Date(+date(d) + 86400000 * n).toISOString().slice(0, 10)
export const diff = (a, b) => Math.round((date(a) - date(b)) / 86400000)
export const cn = (d) =>
  `${+d.slice(0, 4)}年${+d.slice(5, 7)}月${+d.slice(8)}日  星期${'日一二三四五六'[date(d).getUTCDay()]}`
export const num = (n) => Math.round(n * 100) / 100
export const total = (list, key = 'amount') => num(list.reduce((a, r) => a + r[key], 0))
export const fraction = (list, done = list.filter((r) => r.done).length) => `${done} / ${list.length}`
export const remain = (d) => {
  const n = diff(d, s.today)
  return n === 0 ? '就是今天' : n < 0 ? `已过 ${-n} 天` : `还有 ${n} 天`
}
export const nav = (k) => btn('go:' + k, icon(meta[k][1]) + meta[k][0], s.page === k ? 'selected' : '')
export const empty = (k, msg, action) =>
  `<div class="empty">${badge(k)}<span>${msg}</span>${action || ''}</div>`
export const create = (k, text) => btn('new:' + k, icon('plus', 16) + text, 'soft')
export function shell() {
  const group = (title, keys) =>
    `<div class="group">${title ? `<small>${title}</small>` : ''}${keys.map(nav).join('')}</div>`
  $('#side').innerHTML =
    `<a class="brand" href="#home"><img src="/brand.svg" alt="">日序<span>Daybook</span></a>
 ${group('', ['home', 'calendar', 'stats'])}${group('计划与记录', ['task', 'habit', 'count', 'note'])}${group('健康管理', ['water', 'med', 'weight', 'sport'])}
 <div class="foot">${nav('settings')}<small><i></i> ${s.local ? '本地存储' : '已配对设备'}</small></div>`
  $('#top').innerHTML = `${btn('menu', icon('menu'), 'mobile', '打开导航')}<h1>${meta[s.page][0]}</h1>
 ${btn('search', icon('search', 17) + '<span>搜索记录</span><kbd>Ctrl K</kbd>', 'search', '搜索记录')}
 ${btn('alerts', icon('bell', 21), 'plain bell', '提醒中心')}
 ${btn('new:' + (kinds.includes(s.page) ? s.page : 'choose'), icon('plus') + '新建', 'primary')}`
  $('#bottom').innerHTML = ['home', 'task', 'habit', 'calendar', 'menu']
    .map((k, i) =>
      btn(
        k === 'menu' ? 'menu' : 'go:' + k,
        icon(meta[k]?.[1] || 'menu', 21) + ['今日', '待办', '习惯', '日历', '更多'][i],
        s.page === k ? 'active' : '',
      ),
    )
    .join('')
  document.title = meta[s.page][0] + ' · 日序'
}
const habitIcon = (t) =>
  /读|书/.test(t)
    ? 'book-open'
    : /跑|步/.test(t)
      ? 'footprints'
      : /睡/.test(t)
        ? 'moon'
        : /冥想/.test(t)
          ? 'flower-2'
          : /学/.test(t)
            ? 'brain'
            : 'sprout'
export function row(r, compact = false) {
  const k = r.kind,
    check = ['task', 'habit', 'med'].includes(k)
  const detail = [
    compact ? '' : r.date,
    r.time,
    k === 'habit' ? '每天' : '',
    r.tag,
    k === 'sport' ? `${r.amount} 分钟 · ${r.distance} km · ${r.kcal} kcal` : '',
    !compact ? r.body : '',
  ].filter(Boolean)
  const title = k === 'weight' ? r.amount + ' kg' : k === 'water' ? r.amount + ' mL' : r.title
  const tick = btn(
    'mark:' + r.id,
    r.done ? icon('check', 15) : '',
    `tick ${r.done ? 'on' : ''}`,
    r.done ? '撤销完成' : '标记完成',
  )
  return `<div class="row ${k} ${r.done ? 'done' : ''}">${check && k !== 'habit' ? tick : badge(k, k === 'habit' ? habitIcon(r.title) : meta[k][1])}
 ${btn('edit:' + r.id, `<b>${esc(title)}</b>${detail.length ? `<small>${esc(detail.join('  ·  '))}</small>` : ''}`, 'rowbody')}
 ${r.remind ? icon('bell', 15) : ''}
 ${k === 'habit' ? btn('mark:' + r.id, icon(r.done ? 'check' : 'plus', 15) + (r.done ? '已打卡' : '打卡'), r.done ? 'muted' : 'soft') : ''}
 ${k === 'count' ? `<strong>${remain(r.date)}</strong>` : ''}
 ${k === 'task' && r.tag === '重要' ? icon('flag', 16) : ''}${compact ? '' : btn('edit:' + r.id, icon('square-pen', 16), 'plain', '编辑记录')}</div>`
}
function panel(k, title, extra, body) {
  const symbol = k === 'stats' ? 'heart-pulse' : meta[k][1]
  return `<section class="panel-${k}"><div class="section-title">${icon(symbol, 21)}<h2>${title}</h2>${extra}${btn('go:' + k, icon('chevron-right', 17), 'plain', '查看' + meta[k][0])}</div>${body}</section>`
}
function completion(list, pending) {
  if (!list.length) return ''
  const done = list.length - pending
  return `<em style="--done:${(100 * done) / list.length}%" title="已完成 ${done} 项，共 ${list.length} 项">${fraction(list, done)}</em>`
}
function daySummary(taskCount, habitCount, hasPlans) {
  if (!hasPlans) return icon('sprout', 18) + '从一件小事开始，安排这一天'
  if (!taskCount && !habitCount) return icon('check-check', 18) + '安排都完成了，辛苦啦'
  return [
    taskCount && `<span>${icon('circle-check-big', 16)}<b>${taskCount}</b> 项待办</span>`,
    habitCount && `<span>${icon('target', 16)}<b>${habitCount}</b> 个习惯待打卡</span>`,
  ]
    .filter(Boolean)
    .join('')
}
const progress = (value, goal) =>
  `<div class="progress"><i style="width:${Math.min(100, (100 * value) / goal)}%"></i></div>`
export function home(upcoming) {
  const items = (k) => s.rows.filter((r) => r.kind === k)
  const tasks = items('task').sort((a, b) => a.done - b.done),
    habits = items('habit'),
    meds = items('med')
  const pendingTasks = tasks.filter((r) => !r.done).length
  const pendingHabits = habits.filter((r) => !r.done).length
  const summary = daySummary(pendingTasks, pendingHabits, tasks.length + habits.length > 0)
  const water = total(items('water')),
    weight = items('weight').at(-1),
    sport = total(items('sport'))
  const hour = +s.clock.slice(0, 2)
  const greeting =
    hour < 6
      ? '夜深了，早点休息'
      : hour < 12
        ? '早上好，开启新的一天'
        : hour < 18
          ? '下午好，保持好节奏'
          : '晚上好，放松一下吧'
  const today = s.day === s.today
  const left = `<form id="quick"><button aria-label="添加待办">${icon('plus', 18)}</button><input id="quick-title" aria-label="待办内容" name="title" maxlength="120" required placeholder="添加待办，按回车保存" autocomplete="off">${btn('new:task', icon('calendar-plus', 18), 'plain', '设置待办日期与提醒')}</form>
 ${tasks.length ? tasks.map((r) => row(r, true)).join('') : `<label class="idle" for="quick-title"><img src="/journal.svg" alt=""><span><b>还没有待办</b><small>写下想完成的第一件事</small></span></label>`}`
  const habit = habits.length
    ? habits.map((r) => row(r, true)).join('')
    : `<p>选一个习惯，开始每日打卡</p><div class="chips">${['阅读 30 分钟', '早睡', '冥想 10 分钟'].map((v, i) => btn('template:' + i, icon(habitIcon(v), 17) + v, 'line')).join('')}</div>`
  const metric = (k, title, val, unit, act, caption) =>
    `<div class="metric ${k}">${badge(k)}${btn('go:' + k, `<b>${title}</b><span>${val} <small>${unit}</small></span>${k === 'water' ? progress(water, s.goal) : ''}`, 'metric-info')}${btn(act, icon('plus', 15) + caption, 'soft', title + caption)}</div>`
  const health =
    metric('water', '饮水量', water, `/ ${s.goal} mL`, 'drink', '250 mL') +
    metric('med', '用药', meds.filter((r) => r.done).length, `/ ${meds.length} 次`, 'new:med', '记录') +
    meds
      .filter((r) => !r.done)
      .map((r) => row(r, true))
      .join('') +
    metric('weight', '体重', weight?.amount ?? '—', 'kg', 'new:weight', '记录') +
    metric('sport', '运动', sport, '分钟', 'new:sport', '打卡')
  const counts = upcoming.filter((r) => r.date >= s.today).slice(0, 3)
  counts.forEach((r) => {
    if (!s.rows.some((x) => x.id === r.id)) s.rows.push(r)
  })
  return `<div class="hero"><div class="date">${btn('jump', icon('calendar-days', 16) + cn(s.day), 'date-jump', cn(s.day) + '，跳转日期')}${btn('prev', icon('chevron-left', 16), 'mini', '前一天')}${btn('next', icon('chevron-right', 16), 'mini', '后一天')}${today ? '' : btn('today', '今天', 'mini')}</div>
 <h2>${today ? greeting : '这一天的安排'}</h2><div class="summary">${summary}</div></div>
 <div class="columns"><div>
 ${panel('task', today ? '今日待办' : '当日待办', completion(tasks, pendingTasks) + btn('new:task', icon('plus'), 'plain', '新建待办'), left)}
 ${panel('habit', '习惯打卡', completion(habits, pendingHabits) + btn('new:habit', icon('plus'), 'plain', '新建习惯'), habit)}
 ${panel(
   'note',
   '随手记',
   btn('new:note', icon('plus'), 'plain', '新建笔记'),
   items('note')
     .map((r) => row(r, true))
     .join('') || btn('new:note', icon('pencil-line', 17) + '写点什么，留住这一刻…', 'write'),
 )}
 </div><div>
 ${panel('stats', '健康记录', '', health)}
 ${panel('count', '倒数日', btn('new:count', icon('plus'), 'plain', '新建倒数日'), counts.map((r) => row(r, true)).join('') || btn('new:count', icon('calendar-plus', 18) + '添加值得期待的日子', 'write'))}
 </div></div>`
}
export function list(more) {
  const k = s.page
  return `<section class="listing"><div class="section-title"><h2>${k === 'search' ? '“' + esc(s.q) + '”' : k === 'habit' ? cn(s.today) : '全部' + label(k)}</h2>
 ${k === 'search' ? btn('search', icon('search') + '重新搜索', 'line') : create(k, '新增' + label(k))}</div>
 ${s.rows.map((r) => row(r)).join('') || empty(k, k === 'search' ? '没有匹配的记录' : '还没有' + label(k) + '记录', k === 'search' ? '' : create(k, '添加第一条'))}
 <div class="pager">${s.offset ? btn('back', '上一页', 'line') : ''}${more ? btn('more', '下一页', 'line') : ''}</div></section>`
}
export function stats(ms) {
  const value = (k, rows) =>
    ['task', 'habit', 'med'].includes(k)
      ? total(rows, 'done')
      : k === 'weight'
        ? num(total(rows) / (total(rows, 'n') || 1))
        : total(rows, ['water', 'sport'].includes(k) ? 'amount' : 'n')
  const unit = (k) => ({ water: 'mL', weight: 'kg', sport: '分钟', count: '个', note: '篇' })[k] || '次'
  const k = s.chart,
    items = ms.filter((m) => m.kind === k)
  const days = Array.from({ length: s.span }, (_, i) => add(s.today, i + 1 - s.span))
  const values = days.map((d) =>
    value(
      k,
      items.filter((m) => m.date === d),
    ),
  )
  const max = Math.max(1, ...values)
  const sport = ms.filter((m) => m.kind === 'sport')
  return `<section><div class="section-title"><h2>${days[0]} 至 ${s.today}</h2>${[7, 30, 90].map((n) => btn('span:' + n, n + ' 天', n === s.span ? 'soft' : 'plain')).join('')}</div>
 <div class="totals">${kinds
   .map((t) => {
     const rows = ms.filter((m) => m.kind === t)
     const postfix = ['task', 'med', 'habit'].includes(t) ? '/ ' + total(rows, 'n') : unit(t)
     return btn(
       'chart:' + t,
       `${icon(meta[t][1], 19)}${{ weight: '平均体重', task: '完成待办', med: '已用药', habit: '习惯打卡' }[t] || label(t)}<b>${!rows.length && t === 'weight' ? '—' : value(t, rows)} <small>${postfix}</small></b>`,
       t + (k === t ? ' chosen' : ''),
     )
   })
   .join('')}</div></section>
 <section><div class="section-title"><h2>${label(k)}趋势 · ${unit(k)}</h2></div>
 <div class="bars ${k}">${values.map((v, i) => `<div title="${days[i]} · ${v} ${unit(k)}"><i style="height:${(v / max) * 85}%">${s.span === 7 ? `<b>${v}</b>` : ''}</i></div>`).join('')}</div>
 <div class="axis">${(s.span === 7 ? days : [days[0], days.at(-1)]).map((d) => `<small>${d.slice(5)}</small>`).join('')}</div>
 <p>运动 ${total(sport, 'n')} 次 · 共 ${total(sport)} 分钟 · ${total(sport, 'distance')} km · ${total(sport, 'kcal')} kcal</p></section>`
}
