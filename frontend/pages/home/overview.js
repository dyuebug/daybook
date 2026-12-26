import { groupBy, meta, s } from '../../shared/state.js'
import { cn } from '../../shared/dates.js'
import { badge, btn, icon, total } from '../../shared/ui.js'
import { projectedMoney as money, projectedTotal } from '../ledger/api.js'
import { habitIcon, row } from '../../shared/record-row.js'

export const templates = ['阅读 30 分钟', '早睡', '冥想 10 分钟']
function panel(k, title, extra, body) {
  const symbol = k === 'stats' ? 'heart-pulse' : meta[k][1]
  return `<section class="panel-${k}"><div class="section-title">${icon(symbol, 21)}<h2>${title}</h2>${extra}${btn('go:' + k, icon('chevron-right', 17), 'plain', '查看' + meta[k][0])}</div>${body}</section>`
}
function completion(list, pending) {
  if (!list.length) return ''
  const done = list.length - pending
  return `<em style="--done:${(100 * done) / list.length}%" title="已完成 ${done} 项，共 ${list.length} 项">${done} / ${list.length}</em>`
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
const compactRows = (rows) => rows.map((r) => row(r, true)).join('')
const progress = (value, goal) =>
  `<div class="progress"><i style="width:${Math.min(100, (100 * value) / goal)}%"></i></div>`
function greetingAt(hour) {
  if (hour < 6) return '夜深了，早点休息'
  if (hour < 12) return '早上好，开启新的一天'
  return hour < 18 ? '下午好，保持好节奏' : '晚上好，放松一下吧'
}

export function home(upcoming, dueCount = 0) {
  const items = groupBy(s.rows, 'kind')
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
  const greeting = greetingAt(hour)
  const today = s.day === s.today
  const left = `<form id="quick"><button aria-label="添加待办">${icon('plus', 18)}</button><input id="quick-title" aria-label="待办内容" name="title" maxlength="120" required placeholder="添加待办，按回车保存" autocomplete="off">${btn('new:task', icon('calendar-plus', 18), 'plain', '设置待办日期与提醒')}</form>
 ${tasks.length ? compactRows(tasks) : `<label class="idle" for="quick-title"><img src="/journal.svg" alt=""><span><b>还没有待办</b><small>写下想完成的第一件事</small></span></label>`}`
  const habit = habits.length
    ? compactRows(habits)
    : `<p>选一个习惯，开始每日打卡</p><div class="chips">${templates.map((v, i) => btn('template:' + i, icon(habitIcon(v), 17) + v, 'line')).join('')}</div>`
  const metric = (k, title, val, unit, act, caption) =>
    `<div class="metric ${k}">${badge(k)}${btn('go:' + k, `<b>${title}</b><span>${val} <small>${unit}</small></span>${k === 'water' ? progress(water, s.goal) : ''}`, 'metric-info')}${btn(act, icon('plus', 15) + caption, 'soft', title + caption)}</div>`
  const health =
    metric('water', '饮水量', water, `/ ${s.goal} mL`, 'drink', '250 mL') +
    metric('med', '用药', meds.filter((r) => r.done).length, `/ ${meds.length} 次`, 'new:med', '记录') +
    compactRows(meds.filter((r) => !r.done)) +
    metric('weight', '体重', weight?.amount ?? '—', 'kg', 'new:weight', '记录') +
    metric('sport', '运动', sport, '分钟', 'new:sport', '打卡')
  const counts = upcoming.slice(0, 3)
  const countAlert = dueCount ? btn('alerts', icon('bell', 15) + '今日 ' + dueCount, 'soft', '今日提醒') : ''
  const expense = projectedTotal(items('expense')), income = projectedTotal(items('income'))
  const ledger = expense || income
    ? panel('ledger', today ? '今日收支' : '当日收支', btn('new:expense', icon('plus'), 'plain', '记支出'),
        btn('go:ledger', `支出 ${money(expense)} · 收入 ${money(income)}`, 'write'))
    : ''
  // 概览同时显示跨日倒数日，编辑按钮需要能按 ID 找回这些记录。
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
   btn('new:note', icon('plus'), 'plain', '新建备忘录'),
   compactRows(items('note')) || btn('new:note', icon('pencil-line', 17) + '写点什么，留住这一刻…', 'write'),
 )}
 </div><div>
 ${panel('stats', '健康记录', '', health)}
 ${ledger}
 ${panel('count', '倒数日', countAlert + btn('new:count', icon('plus'), 'plain', '新建倒数日'), compactRows(counts) || btn('new:count', icon('calendar-plus', 18) + '添加值得期待的日子', 'write'))}
 </div></div>`
}
