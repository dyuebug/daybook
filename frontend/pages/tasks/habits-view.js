import { esc, icon } from '../../shared/ui.js'
import { add, cn } from '../../shared/dates.js'
import { firstDay, period } from './calendar-time.js'

export const icons = {
  sprout:'幼苗', check:'完成', 'book-open':'阅读', 'glass-water':'喝水', footprints:'步行', dumbbell:'力量',
  bike:'骑行', moon:'睡眠', 'flower-2':'冥想', brain:'学习', 'notebook-pen':'写作',
  music:'音乐', apple:'饮食', 'heart-pulse':'健康', sun:'日光', target:'目标',
}
export const days = ['一','二','三','四','五','六','日']
export const weekdays = values => values?.length === 7 ? '每天' : '周'+(values || []).map(n=>days[n-1]).join('、')
export const goalLabel = g => (g.kind==='weekly'?'每周':g.kind==='weekdays'?weekdays(g.weekdays):'每天')+
  ' '+g.target+(g.unit || '次')
export const shade = value => /^#[0-9a-f]{6}$/i.test(value) ? value : '#278166'
export const button = (action,label,glyph='',attrs='',text='') =>
  '<button type="button" data-th="'+action+'" aria-label="'+esc(label)+'" title="'+esc(label)+'" '+attrs+'>'+
    (glyph ? icon(glyph,18) : '')+esc(text || (glyph ? '' : label))+'</button>'

function symbol(h) {
  return '<span class="th-symbol" style="--th-color:'+shade(h.color)+'">'+
    icon(Object.hasOwn(icons,h.icon) ? h.icon : 'sprout',21)+'</span>'
}

function status(h) {
  const d = h.day, g = d.goal || h.goal
  if (!d.planned) return d.date < h.startDate ? h.startDate+' 开始' : '非计划日'
  const progress = (d.progress ?? d.amount)+' / '+g.target+(g.unit || '次')
  return (g.kind === 'weekly' ? '本周 ' : '')+progress+(d.done?' · 已达标':'')
}

function quick(h) {
  if (h.archived || !h.day.planned) return ''
  const done = h.day.done
  return button(done?'entry':'check',(done?'已达标，查看记录 ':'打卡加一 ')+h.name,
    done?'check':'plus','class="th-quick'+(done?' th-done':'')+'"')
}

export function habitList(data,selected,archived) {
  const items = data.items.filter(h=>!!h.archived===archived)
  const planned = items.filter(h=>h.day.planned)
  const complete = planned.filter(h=>h.day.done).length
  const label = archived ? '已归档 · '+items.length :
    (data.today===data.date?'今日':'当日')+'达标 '+complete+' / '+planned.length
  const next = add(data.date,1)
  const controls = '<div class="th-tools">'+
    button('prev','前一天','chevron-left',data.date<=firstDay?'disabled':'')+
    '<label class="th-date">'+esc(data.date.slice(5).replace('-','月')+'日')+'<span class="th-weekday"> · 周'+cn(data.date).slice(-1)+
    '</span><input type="date" aria-label="选择打卡日期" id="th-date" value="'+data.date+'" min="'+firstDay+'" max="'+data.today+'"></label>'+
    button('next','后一天','chevron-right',next>data.today?'disabled':'')+
    button('today','今天','',data.date===data.today?'disabled':'')+
    button('add','新建习惯','plus','id="th-add" class="primary"','新建')+'</div>'
  const rows = items.map(h=>{
    const d = h.day, g = d.goal || h.goal
    const amount = d.progress ?? d.amount
    return '<div class="th-row" data-th-id="'+h.id+'"'+(selected===h.id?' data-current':'')+'>'+
      '<button type="button" data-th="open" aria-expanded="'+(selected===h.id)+'">'+symbol(h)+
      '<span class="th-copy"><strong>'+esc(h.name)+'</strong><small>'+esc(status(h))+'</small>'+
      (d.planned?'<progress value="'+Math.min(amount,g.target)+'" max="'+g.target+'" aria-label="目标进度"></progress>':'')+
      '</span></button>'+
      (!archived && d.planned && !d.done ? button('entry','记录数量和备注 '+h.name,'pencil-line') : '')+quick(h)+'</div>'
  }).join('')
  return controls+'<div class="th-summary"><span>'+label+'</span>'+
    button('archived',archived?'进行中':'已归档','','id="th-archive" aria-pressed="'+archived+'"')+'</div>'+
    (rows || '<div class="tk-empty">'+icon('sprout',32)+'<strong>'+(archived?'还没有归档习惯':'新建习惯，开始第一次打卡')+'</strong></div>')
}

export function habitCalendar(data) {
  const dayMap = new Map((data.month || []).map(d=>[d.date,d]))
  const month = data.date.slice(0,7)
  const cells = period('month',data.date).map(day=>{
    if (!day.startsWith(month)) return '<span></span>'
    const d = dayMap.get(day)
    const value = d?.amount ? d.amount+(d.goal?.unit || '次') : ''
    const state = day>data.today ? '未来' : !d?.planned ? '非计划日' : d.done?'已达标':value?'部分完成':'未完成'
    const label = day+' '+state+' '+value
    const cls = d?.amount ? d.done ? 'complete' : 'partial' : d?.planned?'planned':'off'
    return '<button type="button" data-th-day="'+day+'" data-status="'+cls+'" aria-label="'+esc(label)+
      '" title="'+esc(label)+'" aria-pressed="'+(day===data.date)+'"'+(day>data.today?' disabled':'')+'>'+Number(day.slice(8))+'</button>'
  })
  while (cells.at(-1)==='<span></span>' && cells.slice(-7).every(s=>s==='<span></span>')) cells.splice(-7)
  return '<div class="th-month"><div class="th-line">'+button('prev-month','上个月','chevron-left',month===firstDay.slice(0,7)?'disabled':'')+
    '<strong>'+month.replace('-',' 年 ')+' 月</strong>'+button('next-month','下个月','chevron-right',month===data.today.slice(0,7)?'disabled':'')+
    '</div><div class="th-days">'+days.map(day=>'<small>'+day+'</small>').join('')+cells.join('')+
    '</div><small>实色为达标打卡，圆点为部分完成，描边为选中日期。</small></div>'
}

function metrics(h) {
  const g = h.day.goal || h.goal, s = h.stats
  const unit = g.kind==='weekly'?'周':'天'
  const pairs = [['当前连续',s.streak+(s.streakUnit || unit)],['最长连续',s.longest+(s.streakUnit || unit)],['同单位累计',s.total+(g.unit || '次')],
    ['当周达标',s.weekDone+' / '+s.weekTarget+(g.kind==='weekly'?'次':'天')],
    ['当月完成率',s.monthTarget?s.monthRate+'%':'—'],['当月达标',s.monthDone+' / '+s.monthTarget+(s.monthUnit || unit)]]
  return '<dl class="th-metrics">'+pairs.map(([k,v])=>'<div><dt>'+k+'</dt><dd>'+esc(v)+'</dd></div>').join('')+'</dl>'
}

function history(data,offset) {
  const rows = (data.history || []).map(d=>{
    const label = d.amount+(d.goal?.unit || '次')
    return '<button type="button" data-th-day="'+d.date+'" class="th-record"><span>'+d.date+'</span>'+
      '<span>'+esc(d.note)+'</span><strong>'+esc(label)+'</strong></button>'
  })
  return '<h3>打卡记录</h3>'+(rows.join('') || '<small>暂无打卡记录</small>')+
    (offset || data.more ? '<div class="th-line">'+button('newer','上一页','',offset?'':'disabled')+
    button('older','下一页','',data.more?'':'disabled')+'</div>':'')
}

export function habitDetail(data,h,tasks,offset) {
  const index = data.items.filter(v=>!v.archived).findIndex(v=>v.id===h.id)
  const last = index === data.items.filter(v=>!v.archived).length-1
  const d = h.day, g = d.goal || h.goal
  const task = tasks.get(h.taskId)
  const link = task && !task.deletedAt && !task.archivedAt
  const actions = h.archived ? button('restore','恢复') :
    button('edit','编辑','square-pen','','编辑')+button('up','上移','chevron-up',index===0?'disabled':'')+
    button('down','下移','chevron-down',last?'disabled':'')+button('archive','归档')
  return '<div class="th-line">'+button('back','返回习惯列表','arrow-left')+actions+
    button('delete','删除习惯','trash-2','class="th-delete"')+'</div>'+
    '<div class="th-title">'+symbol(h)+'<h2>'+esc(h.name)+'</h2></div>'+
    (h.description?'<p>'+esc(h.description)+'</p>':'')+
    '<small>'+esc(goalLabel(g))+' · '+h.startDate+' 开始</small>'+
    (goalLabel(h.goal)!==goalLabel(g)?'<small>最新目标 · '+esc(goalLabel(h.goal))+(h.goalFrom?' · '+h.goalFrom+' 生效':'')+'</small>':'')+
    (h.taskId ? link ? button('task','打开关联任务','link-2','class="th-task"',task.title) : '<small>关联任务暂不可用</small>':'')+
    (h.reminders || []).map(r=>'<small>'+icon('bell',14)+' '+esc(weekdays(r.weekdays))+' '+esc(r.time)+'</small>').join('')+
    '<div class="th-entry"><div><strong>'+data.date+' · '+esc(status(h))+'</strong>'+
    '<small>当日记录 '+d.amount+esc(g.unit || '次')+'</small>'+(d.note?'<p>'+esc(d.note)+'</p>':'')+'</div>'+
    (!h.archived && d.planned ? (d.done?'':button('entry','记录数量和备注','pencil-line'))+quick(h):'')+
    (!h.archived && d.amount ? button('cancel','取消当日打卡','undo-2'):'')+'</div>'+
    metrics(h)+habitCalendar(data)+history(data,offset)
}
