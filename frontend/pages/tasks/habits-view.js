import { esc, icon } from '../../shared/ui.js'
import { firstDay, period } from './calendar-time.js'
import { habitDayLabel } from './habit-heatmap.js'

export const icons = {
  sprout:'幼苗', check:'完成', 'book-open':'阅读', 'glass-water':'喝水', footprints:'步行', dumbbell:'力量',
  bike:'骑行', moon:'睡眠', 'flower-2':'冥想', brain:'学习', 'notebook-pen':'写作',
  music:'音乐', apple:'饮食', 'heart-pulse':'健康', sun:'日光', target:'目标',
}
export const days = ['一','二','三','四','五','六','日']
// 目标切换期间以服务端为所选日校验过的步长为准。旧服务仅提供习惯级步长。
export const dayStep = h => h.day.step || h.step || 1
export function isBinary(g) {
  return g.recordType==='boolean' || (!g.recordType && g.kind==='daily' && g.target===1)
}

// 在线和离线快捷操作使用相同的原件类型、步长及版本。需要实测值的指标保留表单入口。
export function quickCheck(h,link,date) {
  if (!link) {
    const binary=isBinary(h.day.goal)
    return {path:'tasks/habits',binary,body:{action:'check',id:h.id,version:h.version,date,amount:binary?1:dayStep(h)}}
  }
  const {metric,mode}=link
  if (mode==='exists' || ['sleep','distance','kcal'].includes(metric)) return null
  const action=metric==='water'?{action:'drink'}:{action:'create',metric}
  return {path:'health',body:{...action,date,habitId:h.id,habitVersion:h.version,amount:dayStep(h)}}
}

export const weekdays = values => values?.length === 7 ? '每天' : '周'+(values || []).map(n=>days[n-1]).join('、')
export const goalLabel = g => (g.kind==='weekly'?'每周':g.kind==='weekdays'?weekdays(g.weekdays):'每天')+
  ' '+g.target+(g.unit || '次')
export const shade = value => /^#[0-9a-f]{6}$/i.test(value) ? value : '#278166'
export const button = (action,label,glyph='',attrs='',text='') =>
  '<button type="button" data-th="'+action+'" aria-label="'+esc(label)+'" title="'+esc(label)+'" '+attrs+'>'+
    (glyph ? icon(glyph,18) : '')+esc(text || (glyph ? '' : label))+'</button>'

export function symbol(h) {
  return '<span class="th-symbol" style="--th-color:'+shade(h.color)+'">'+
    icon(Object.hasOwn(icons,h.icon) ? h.icon : 'sprout',21)+'</span>'
}

export function status(h) {
  const d = h.day, g = d.goal || h.goal
  if (!d.planned) return ({paused:'已暂停',ended:'已结束',skipped:'已跳过',before_start:h.startDate+' 开始'})[d.state] || '非计划日'
  if (['limit','quit'].includes(g.recordType)) return !d.recorded ? '待确认' : d.done ? '已达标' : '已超出上限'
  const progress = (d.progress ?? d.amount)+' / '+g.target+(g.unit || '次')
  return (g.kind === 'weekly' ? '本周 ' : '')+progress+(d.done?' · 已达标':'')
}

function eventTime(e) {
  if (!e.occurredAt) return '时间未记录'
  const instant = new Date(e.occurredAt*1000)
  if (e.timezone && e.timezone!=='Local') {
    try {
      return instant.toLocaleTimeString('zh-CN',{timeZone:e.timezone,hour:'2-digit',minute:'2-digit'})
    } catch { /* 缺少原时区时展示精确 UTC 时间。 */ }
  }
  return instant.toISOString().slice(11,16)+' UTC'
}

export function eventSummary(e,unit) {
  const labels={check:'增加',set:'校正',confirm:'明确为零',skip:'跳过',legacy_daily:'历史合计'}
  const text=(labels[e.action]||'打卡')+(['confirm','skip'].includes(e.action)?'':' '+e.amount+(unit||'次'))
  return '<span>'+esc(text)+'<small>'+esc(eventTime(e))+(e.note?' · '+esc(e.note):'')+'</small></span>'
}

function eventList(data,h) {
  if (h.archived || !data.events?.length) return ''
  return '<div class="hh-events"><small>当日明细 · '+data.events.length+' 笔</small>'+data.events.map(e=>{
    const editable = !['confirm','skip'].includes(e.action)
    const attr = 'data-event="'+e.id+'"'
    return '<div class="th-line">'+eventSummary(e,h.day.goal.unit)+
      (editable ? button('editEvent','修改这笔记录','pencil-line',attr):'')+
      button('revokeEvent','撤销这笔记录','undo-2',attr)+'</div>'
  }).join('')+'</div>'
}

function entryActions(data,h) {
  const d=h.day, link=data.home.cards[h.id].link
  if (h.archived || !d.planned) return ''
  const limit=['limit','quit'].includes(d.goal.recordType)
  const quick=limit ? (d.recorded?'':button('confirm','确认零值','','','确认 0')) :
    (d.done || link ? '' : button('check','快速打卡','plus','class="th-quick"'))
  return button('entry',link?'管理健康记录':'记录数量和备注','pencil-line')+quick+
    (!link && d.recorded ? button('cancel','取消当日打卡','undo-2'):'')
}

export function habitCalendar(data) {
  const dayMap = new Map((data.month || []).map(d=>[d.date,d]))
  const month = data.date.slice(0,7)
  const cells = period('month',data.date).map(day=>{
    if (!day.startsWith(month)) return '<span></span>'
    const d = dayMap.get(day)
    const label = d ? habitDayLabel(d) : day+' 非计划日'
    const cls = d?.recorded ? d.state==='done' ? 'complete' : d.state==='failed'?'failed':'partial' : d?.planned?'planned':'off'
    return '<button type="button" data-th-day="'+day+'" data-status="'+cls+'" aria-label="'+esc(label)+
      '" title="'+esc(label)+'" aria-pressed="'+(day===data.date)+'"'+(day>data.today?' disabled':'')+'>'+Number(day.slice(8))+'</button>'
  })
  while (cells.at(-1)==='<span></span>' && cells.slice(-7).every(s=>s==='<span></span>')) cells.splice(-7)
  return '<div class="th-month"><div class="th-line">'+button('prev-month','上个月','chevron-left',month===firstDay.slice(0,7)?'disabled':'')+
    '<strong>'+month.replace('-',' 年 ')+' 月</strong>'+button('next-month','下个月','chevron-right',month===data.today.slice(0,7)?'disabled':'')+
    '</div><div class="th-days">'+days.map(day=>'<small>'+day+'</small>').join('')+cells.join('')+
    '</div><small>实色为达标打卡，圆点为部分完成或本周贡献，描边为选中日期。</small></div>'
}

function metrics(h) {
  const g = h.day.goal || h.goal, s = h.stats
  const unit = g.kind==='weekly'?'周':'天'
  const pairs = [['当前连续',s.streak+(s.streakUnit || unit)],['最长连续',s.longest+(s.streakUnit || unit)],['同单位累计',s.total+(g.unit || '次')],
    ['当周达标',s.weekDone+' / '+s.weekTarget+(g.kind==='weekly'?g.unit || '次':'天')],
    ['当月完成率',s.monthTarget?s.monthRate+'%':'—'],['当月达标',s.monthDone+' / '+s.monthTarget+(s.monthUnit || unit)]]
  return '<dl class="th-metrics">'+pairs.map(([k,v])=>'<div><dt>'+k+'</dt><dd>'+esc(v)+'</dd></div>').join('')+'</dl>'
}

function history(data,offset) {
  const rows = (data.history || []).map(d=>{
    const label = d.state==='skipped'?'已跳过':d.amount+(d.goal?.unit || '次')
    return '<button type="button" data-th-day="'+d.date+'" class="th-record"><span>'+d.date+'</span>'+
      '<span>'+esc(d.note)+'</span><strong>'+esc(label)+'</strong></button>'
  })
  return '<h3>打卡记录</h3>'+(rows.join('') || '<small>暂无打卡记录</small>')+
    (offset || data.more ? '<div class="th-line">'+button('newer','上一页','',offset?'':'disabled')+
    button('older','下一页','',data.more?'':'disabled')+'</div>':'')
}

export function habitDetail(data,h,tasks,offset) {
  const group = data.items.filter(v=>!v.archived && !!v.pinned===!!h.pinned)
  const index = group.findIndex(v=>v.id===h.id)
  const last = index === group.length-1
  const d = h.day, g = d.goal || h.goal
  const task = tasks.get(h.taskId)
  const link = task && !task.deletedAt && !task.archivedAt
  const actions = h.archived ? button('restore','恢复') :
    '<button type="button" data-th="edit" aria-label="编辑" title="编辑">'+icon('square-pen',18)+'<span>编辑</span></button>'+button('up','上移','chevron-up',index===0?'disabled':'')+
    button('down','下移','chevron-down',last?'disabled':'')+button('archive','归档')
  return '<div class="th-line th-toolbar" role="group" aria-label="习惯操作">'+button('back','返回习惯列表','arrow-left')+actions+
    button('delete','删除习惯','trash-2','class="th-delete"')+'</div>'+
    '<div class="th-title">'+symbol(h)+'<h2>'+esc(h.name)+'</h2>'+
    (h.archived?'':h.paused?button('resume','继续'):button('pause','暂停'))+'</div>'+
    (data.date===data.today?'':button('today','回到今天','calendar-days','','回到今天'))+
    (h.description?'<p>'+esc(h.description)+'</p>':'')+
    '<small>'+esc(goalLabel(g))+' · '+h.startDate+' 开始</small>'+
    (h.archived?'':button('links','配置健康指标关联','link-2','',
      data.link?'管理健康关联':data.links?.length?'健康关联与历史':'关联健康指标'))+
    (goalLabel(h.goal)!==goalLabel(g)?'<small>最新目标 · '+esc(goalLabel(h.goal))+(h.goalFrom?' · '+h.goalFrom+' 生效':'')+'</small>':'')+
    (h.taskId ? link ? button('task','打开关联任务','link-2','class="th-task"',task.title) : '<small>关联任务暂不可用</small>':'')+
    (h.reminders || []).map(r=>'<small>'+icon('bell',14)+' '+esc(weekdays(r.weekdays))+' '+esc(r.time)+'</small>').join('')+
    '<div class="th-entry"><div><strong>'+data.date+' · '+esc(status(h))+'</strong>'+
    '<small>'+(d.recorded?'当日合计 '+d.amount+esc(g.unit || '次'):'当日暂无记录')+(data.home.cards[h.id].link?' · 来自健康记录':'')+'</small>'+(d.note?'<p>'+esc(d.note)+'</p>':'')+'</div>'+
    entryActions(data,h)+'</div>'+eventList(data,h)+
    metrics(h)+habitCalendar(data)+history(data,offset)
}
