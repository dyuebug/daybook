import { api, knowledgeScope } from '../../shared/api.js'
import { progress } from '../../shared/controls.js'
import { s } from '../../shared/state.js'
import { badge, btn, esc, icon, total } from '../../shared/ui.js'
import { habitIcon, row } from '../../shared/record-row.js'
import { projectedMoney, projectedPrivacy } from '../ledger/api.js'
import { countEvents } from '../countdown/api.js'
import { localDay, selectEvents } from '../countdown/dates.js'
import { todayReminders } from '../countdown/milestones.js'
import { loadFocus, loadPriorities, renderFocus, renderPriorities } from './priorities.js'
import { loadTimeline, renderTimeline } from './timeline.js'
import { quickCheck, status } from '../tasks/habits-view.js'
import { homeLinks } from '../links/entries.js'

export const templates = ['阅读 30 分钟', '早睡', '冥想 10 分钟']
const get = (path, signal) => api(path, null, undefined, signal)
const link = (page, text) => btn('go:' + page, text + icon('chevron-right', 15), 'home-link')
const note = text => '<p class="home-hint">' + esc(text) + '</p>'
const rowsHTML = (list, limit, render = r => row(r, true)) =>
  list.slice(0, limit).map(render).join('') + (list.length > limit
    ? '<button class="home-link" type="button" data-home-more>还有 ' + (list.length - limit) + ' 项，继续显示</button>' : '')

export function quickForm() {
  return `<form id="quick"><button aria-label="添加待办">${icon('plus', 18)}</button>
    <input id="quick-title" aria-label="待办内容" name="title" maxlength="120" required placeholder="添加待办，按回车保存" autocomplete="off">
    ${btn('new:task', icon('calendar-plus', 18), 'plain', '设置待办日期与提醒')}</form>`
}

function tasks({ items, limit }) {
  const tasks = items('task')
  const done = tasks.filter(t => t.done).length
  // 保留最近完成的原件和撤销入口，大量历史完成项不抢占待办首屏。
  const recent = (a,b) => b.updated - a.updated || b.id - a.id
  const pending = tasks.filter(t => !t.done).sort((a,b) =>
    (!a.time - !b.time) || a.time.localeCompare(b.time) || recent(a,b))
  const completed = tasks.filter(t => t.done).sort(recent)
  const keep = Math.max(2,limit-pending.length)
  const list = [...pending.slice(0,limit),...completed.slice(0,keep),...pending.slice(limit),...completed.slice(keep)]
  const shown = Math.min(pending.length,limit) + Math.min(done,keep)
  return list.length
    ? `<div class="home-line home-progress"><span>已完成 ${done} / ${list.length}</span>
        ${progress('待办完成进度',done,list.length,{inline:true})}</div>` + rowsHTML(list, shown)
    : '<label class="idle" for="quick-title"><img src="/journal.svg" alt=""><span><b>还没有待办</b><small>写下想完成的第一件事</small></span></label>'
}

async function habits({ day, instance, signal, items }) {
  if (!items('habit').length) return null
  if (day > s.habitToday) return null
  const result = await get('tasks/habits?' + new URLSearchParams({instance,date:day,view:'home',compact:1}),signal)
  if (result?.instance !== instance || result.date !== day || !result.home?.cards) throw Error('打卡计划与当前日期不一致')
  return result
}

function habitRows(data, ctx) {
  const {day,items,limit} = ctx
  const list = items('habit').slice().sort((a,b) => b.id - a.id)
  if (!list.length) return note('选一个习惯，开始每日打卡') + '<div class="chips">' +
    templates.map((v,i) => btn('template:'+i,icon(habitIcon(v),16)+v,'line')).join('') + '</div>'
  const map = new Map(data?.items?.map(h => [h.id,h]))
  return note('按个人时区 · ' + (s.habitTimezone === 'Local' ? '服务器本地时间' : s.habitTimezone) + (data ? '' : ' · 未来日期仅供查看')) +
    rowsHTML(list, limit, r => {
      const h = map.get(r.id)
      const info = data?.home.cards[r.id]
      const open = r.habitManaged ? 'go:habit/' + r.id + (data ? '/' + day : '') : 'edit:' + r.id
      let op = btn(open, data ? '详情' : '查看', 'muted')
      if (h && info && !h.archived && h.day.planned && !['limit','quit'].includes(h.day.goal.recordType)) {
        const quick = quickCheck(h,info.link,day)
        const completed = quick?.binary && h.day.recorded && h.day.amount > 0
        if (quick && (!info.link || day === data.today) && !(info.link && info.link.mode === 'exists')) {
          const command = completed ? {path:'tasks/habits',body:{action:'cancel',id:h.id,version:h.version,date:day}} : quick
          // 带备注的历史记录由原详情确认撤销，避免一次点击清除备注。
          if (!completed || !r.habitManaged) {
            ctx.checks.set(h.id,{...command,name:h.name,dayEnd:data.home.dayEnd})
            const text = completed ? '已打卡' : quick.binary ? '打卡' : '+' + quick.body.amount + (h.day.goal.unit || '次')
            op = btn('mark:'+h.id,esc(text),completed?'muted':'soft',completed?'撤销打卡':text)
          }
        }
      }
      return `<div class="row habit ${r.done?'done':''}">${badge('habit',habitIcon(r.title))}
        ${btn(open,'<b>'+esc(r.title)+'</b><small>'+esc(h ? status(h) : '查看计划')+'</small>','rowbody')}${op}</div>`
    })
}

function metric(k,title,value,unit,act,caption) {
  return `<div class="metric ${k}">${badge(k)}${btn('go:'+k,
    `<b>${title}</b><span>${esc(value)} <small>${esc(unit)}</small></span>${k==='water'?progress('饮水目标',value,s.goal,{inline:true}):''}`, 'metric-info')}
    ${btn(act,icon('plus',15)+caption,'soft',title+caption)}</div>`
}

function health({items,limit}) {
  const meds = items('med')
  return metric('med','用药',meds.filter(r=>r.done).length,'/ '+meds.length+' 次','new:med','记录') +
    rowsHTML(meds.filter(r=>!r.done),limit) +
    metric('weight','体重',items('weight').at(-1)?.amount ?? '—','kg','new:weight','记录') +
    metric('sport','运动',total(items('sport')),'分钟','new:sport','打卡')
}

function canShowMoney() {
  try { return projectedPrivacy() === false } catch { return false }
}

async function finance({day,signal,reveal}) {
  // 首页默认只查询账本状态。即使主动查看，也要在收到响应后再次检查隐私。
  const mask = !reveal || !canShowMoney()
  const data = await get('ledger?' + new URLSearchParams({day,view:'home',mask:mask?'1':'0'}),signal)
  if (data?.ready === false) return link('ledger','旧账待迁移 · 查看说明')
  if (data?.ready !== true || typeof data.privacy !== 'boolean') throw Error('账本状态未知')
  const allowed = !data.privacy && canShowMoney()
  const privateMode = mask || !allowed
  if (!privateMode && ![data.expense,data.income].every(Number.isFinite)) throw Error('收支汇总不完整')
  const money = value => privateMode ? '••••' : projectedMoney(value)
  const summary = btn('go:ledger/transactions/'+day,'支出 '+money(data.expense)+' · 收入 '+money(data.income),'write')
  if (!allowed) return summary
  return `<div class="home-line">${summary}<button type="button" class="home-link" data-home-money="${privateMode?'show':'hide'}" aria-label="${privateMode?'显示':'隐藏'}当日收支金额">${icon(privateMode?'eye':'eye-off',18)}</button></div>`
}

async function documents({scope,signal}) {
  const owner = await scope(signal)
  const data = await get('knowledge/home',signal)
  if (!owner || knowledgeScope() !== owner || !Array.isArray(data?.recent)) throw Error('知识库范围已变更')
  return data.recent.slice(0,4).map(d => {
    if (!d.bookId || !d.id) throw Error('文档定位信息缺失')
    return `<a class="home-doc" href="#knowledge/${encodeURIComponent(d.bookId)}/${encodeURIComponent(d.id)}">${icon('file-text',16)}<bdi>${esc(d.title || '无标题')}</bdi></a>`
  }).join('') || note('打开知识库文档后，可在这里继续阅读。')
}

async function countdown({signal}) {
  const today = localDay()
  const list = selectEvents(await countEvents(signal),{},today)
  return {list:list.slice(0,4),due:todayReminders(list,today).length}
}
function counts({list,due}) {
  // 旧编辑器通过 s.rows 查原件，卡片重试时只替换本卡片持有的记录。
  s.rows = s.rows.filter(r => r.kind !== 'count').concat(list)
  return (due ? btn('alerts',icon('bell',15)+'今日 '+due,'soft','今日提醒') : '') +
    (rowsHTML(list,4) || btn('new:count',icon('calendar-plus',18)+'添加值得期待的日子','write'))
}

function shortcuts() {
  return '<div class="home-actions">' + [
    ['home-task','list-todo','待办'],['new:note','notebook-pen','备忘录'],['home-drink','glass-water','喝水 250 mL'],
    ['home-habit','target','习惯打卡'],['new:expense','wallet','记支出'],['go:focus','timer','专注'],
  ].map(([act,name,title]) => btn(act,icon(name,17)+title,'line')).join('') + '</div>'
}

// 只给首页读取设限。保留业务写入自己的超时、回执和离线恢复策略。
export async function boundedRead(signal, read) {
  const ctl = new AbortController()
  const cancel = () => ctl.abort()
  if (signal.aborted) cancel()
  else signal.addEventListener('abort',cancel,{once:true})
  const timer = setTimeout(cancel,15000)
  try { return await read(ctl.signal) }
  finally {
    clearTimeout(timer)
    signal.removeEventListener('abort',cancel)
  }
}

export async function loadDay(day,signal) {
  const rows = await boundedRead(signal,abort => get('list?' + new URLSearchParams({day,view:'home'}),abort))
  if (!Array.isArray(rows)) throw Error('今日记录返回异常')
  return rows
}

const dayKinds = {
  tasks:['task'], habits:['habit'], health:['med','weight','sport'], water:['water'], notes:['note'],
}

// 注册顺序就是桌面默认顺序。即时卡片共用当日快照，订阅卡片只监听既有队列和轮询。
const definitions = [
  ['priorities','今日重点','pin','task',loadPriorities,renderPriorities],
  ['focus','当前专注','timer','focus',loadFocus,renderFocus],
  ['tasks','今日待办','list-todo','task',null,tasks,'task'],
  ['timeline','今日时间轴','calendar-days','calendar',loadTimeline,renderTimeline],
  ['habits','习惯打卡','target','habit',habits,habitRows,'habit'],
  ['quick','快速记录','plus','',null,shortcuts],
  ['health','健康摘要','heart-pulse','health',null,health],
  ['water','饮水进度','glass-water','water',null,({items}) => metric('water','饮水量',total(items('water')),'/ '+s.goal+' mL','drink','250 mL')],
  ['notes','随手记','notebook-pen','note',null,({items,limit}) => rowsHTML(items('note'),limit) || btn('new:note',icon('pencil-line',17)+'写点什么，留住这一刻…','write'),'note'],
  ['countdown','倒数日','timer','count',countdown,counts,'count'],
  ['documents','最近文档','book-open','knowledge',documents],
  ['links','项目与目标','folder-open','projects',homeLinks],
  ['finance','当日收支','wallet','ledger',finance,undefined,'expense'],
  ['notifications','未读通知','bell','',null,null],
  ['sync','同步状态','refresh-cw','',null,null],
]
export const cards = definitions.map(([id,title,icon,page,load,render,add],index) => ({
  id,title,icon,page,add,load,render:render === undefined ? value => value : render,
  position:index,size:'normal',available:ctx => !!ctx.instance,permission:'session',
  core:['priorities','timeline','tasks','habits','focus','quick'].includes(id),
  kinds:dayKinds[id],
  refresh:dayKinds[id]?'day':load?'single':render?'local':'subscription',
  failure:title+'暂时无法读取',
}))

