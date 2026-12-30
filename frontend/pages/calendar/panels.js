import { weekNames } from '../../shared/preferences.js'
import { cn, monthStart } from '../../shared/dates.js'
import { btn, esc, icon } from '../../shared/ui.js'
import { meta } from '../../shared/state.js'
import { almanac } from './almanac.js'
import { details } from './calendar.js'
import { editableTasks, modes, monthDays, step } from './range.js'
import { dayParts } from './layout.js'
import { card, healthValue } from './views.js'

export const labels = {event:'日程',task:'待办',habit:'习惯',focus:'实际专注',count:'倒数日',note:'备忘录',knowledge:'知识库每日记录',health:'健康记录',finance:'账本收支与计划'}
const glyph = {knowledge:'book-open',focus:'timer',finance:'wallet',health:'heart-pulse'}
const short = d => +d.slice(5,7)+'月'+ +d.slice(8)+'日'
const month = d => d.slice(0,4)+'年'+ +d.slice(5,7)+'月'
const title = (m) => {
  if (m.mode === 'year') return m.day.slice(0,4)+'年'
  if (m.mode === 'month') return month(m.day)
  const visible = m.days.filter(Boolean), first = visible[0], last = visible.at(-1)
  if (first === last) return cn(first).split(' ')[0]
  return first.slice(0,4)+'年'+short(first)+' – '+(first.slice(0,4) !== last.slice(0,4) ? last.slice(0,4)+'年' : '')+
    (month(first) === month(last) ? +last.slice(8)+'日' : short(last))
}

function tool(id,name,image,attrs='') {
  return `<button type="button" class="plain" data-cw="${id}" aria-label="${name}" title="${name}" ${attrs}>${icon(image)}</button>`
}

export function toolbar(m) {
  const visible = m.days.filter(Boolean)
  const compact = d => +d.slice(5,7)+'/'+ +d.slice(8)
  const mobile = m.mode === 'month' || m.mode === 'year' ? title(m) :
    visible.length === 1 ? short(m.day) : compact(visible[0])+' – '+compact(visible.at(-1))
  const move = (n,key,label,img) => tool(key,label,img,step(m.mode,m.day,n) === m.day ? 'disabled' : '')
  return `${tool('left','迷你月历与图层','panel-left','aria-controls="cw-layers"')}
    <button type="button" class="line" data-cw="today">今天</button>
    ${move(-1,'prev','上一周期','chevron-left')}${move(1,'next','下一周期','chevron-right')}
    ${btn('jump','<span>'+title(m)+'</span><span>'+mobile+'</span>'+icon('chevron-down',15),'cw-jump','跳转到指定日期 · '+title(m))}
    <small class="cw-zone">${esc(m.zone === 'Local' ? '服务器本地时间' : m.zone)}</small>
    <select aria-label="日历视图" data-cw-view>${Object.entries(modes).map(([mode,name]) =>
      `<option value="${mode}" ${m.mode===mode?'selected':''}>${name}</option>`).join('')}</select>
    ${tool('right','当日详情','panel-right','aria-controls="cw-details"')}`
}

function mini(m) {
  const days = monthDays(m.mini).map(day => {
    if (!day) return '<span></span>'
    return `<button type="button" data-cw-pick="${day}" aria-label="${cn(day)}" aria-pressed="${m.day===day}"
      ${monthStart(day)!==monthStart(m.mini)?'class="cw-muted"':''} ${day===m.today?'aria-current="date"':''}>${+day.slice(8)}</button>`
  }).join('')
  return `<div class="cw-heading"><b>${month(m.mini)}</b>
    ${tool('back','迷你月历上个月','chevron-left')}${tool('forward','迷你月历下个月','chevron-right')}</div>
    <div class="cw-mini">${[...weekNames()].map(d => '<small>'+d+'</small>').join('')}${days}</div>`
}

function choice(type,key,name,on,symbol) {
  return `<label class="cw-choice"><input type="checkbox" data-cw-${type}="${esc(key)}" ${on?'checked':''}>
    ${symbol}<span title="${esc(name)}">${esc(name)}</span></label>`
}

export function layers(m) {
  const calendars = m.calendars.map(c => choice('calendar',c.id,c.name,!m.hidden.includes(c.id),
    `<i style="background:${/^#[a-f0-9]{6}$/i.test(c.color)?c.color:'var(--green)'}"></i>`)).join('')
  const sources = Object.keys(labels).filter(k=>k !== 'event').map(k=>
    choice('layer',k,labels[k],m.layers.includes(k),icon(glyph[k] || meta[k][1],16))).join('')
  return `<div class="cw-mobile-head"><b>日历与图层</b>${tool('dismiss','收起图层','x')}</div>
    <button type="button" class="cw-plan-link soft" data-cw="queue">${icon('circle-check-big',16)}待安排任务${icon('chevron-right',14)}</button>
    <div class="cw-planning">
      <button type="button" class="line" data-cw="search">${icon('search',15)}搜索</button>
      <button type="button" class="line" data-cw="analysis">${icon('chart-no-axes-combined',15)}时间分析</button>
    </div>
    ${m.prefs.canManage ? `<button type="button" class="cw-plan-link line" data-cw="ai">${icon('sparkle',16)}智能日历${icon('chevron-right',14)}</button>` : ''}
    <button type="button" class="cw-plan-link line" data-cw="links">${icon('folder-open',16)}项目与目标${icon('chevron-right',14)}</button>
    ${mini(m)}
    <div class="cw-heading"><b>我的日历</b>${m.prefs.canManage?tool('manage','管理日历','settings'):''}</div>
    ${calendars || '<small>没有可用日历</small>'}
    <div class="cw-heading"><b>业务图层</b></div>${sources}
    ${m.layers.includes('finance') && m.prefs.canManage ? `<label class="cw-choice">
      <input type="checkbox" data-cw-amounts ${m.showAmounts?'checked':''}><span>本次显示金额</span></label>` : ''}
    <small class="cw-note">金额默认隐藏，遵循账本隐私设置</small>
    <small class="cw-note">显示时区 · ${esc(m.zone === 'Local' ? '服务器本地时间' : m.zone)}</small>
    ${m.prefs.canManage ? '<button type="button" class="cw-plan-link line" data-cw="exchange">ICS 导入与导出</button>' : ''}
    <a href="#calendar/classic" class="cw-classic">${icon('calendar-days',16)}经典月历${icon('chevron-right',14)}</a>`
}

function healthSummary(parts) {
  const rows=parts.map(p=>p.item).filter(i=>i.health)
  if (!rows.length) return ''
  const meds=rows.filter(i=>i.health.metric==='med')
  const entries=rows.filter(i=>i.health.metric!=='med').map(i=>{
    const latest=['measurement','pair'].includes(i.health.aggregation)
    return i.title+(latest?' 最近 ':' ')+healthValue(i)
  })
  if (meds.length) entries.push('已服用 '+meds.filter(i=>i.status==='done').length+'/'+meds.length)
  return '<div class="cw-health-summary"><b>健康摘要</b><br>'+esc(entries.join(' · '))+'</div>'
}

export function detail(m) {
  const parts = dayParts(m.day,m.byDay)
  const choices = editableTasks(m.byDay.get(m.day))
  const counts = new Map(), tasks = new Set()
  let planned=0, previews=0
  for (const {item} of parts) {
    if (item.source!=='task') counts.set(item.source,(counts.get(item.source)||0)+1)
    else if (item.timeKind==='preview') previews++
    else {
      tasks.add(item.sourceId)
      if (item.timeKind==='planned') planned++
    }
  }
  const totals = [...counts].map(([key,n])=>(key==='financeSummary'?'账本':labels[key])+' '+n)
    .concat(tasks.size && '待办 '+tasks.size+' 项',planned && '执行 '+planned+' 段',previews && '预览 '+previews+' 项')
    .filter(Boolean).join(' · ')
  const list = m.mode === 'year' ?
    `<button class="soft" data-cw-mode="day" data-cw-date="${m.day}">查看当日 ${m.density[m.day] || 0} 项${icon('arrow-right',15)}</button>` :
    parts.map(p=>card(m,p,'entry')).join('') || '<p class="cw-quiet">当天没有可显示的条目</p>'
  return `<div class="cw-mobile-head"><b>当日详情</b>${tool('dismiss','收起详情','x')}</div>
    <div class="cw-heading"><b>${short(m.day)} · 当日记录</b>${btn('new:choose',icon('plus',15)+'记录','soft','新建记录')}</div>
    ${totals?'<small class="cw-totals">'+totals+'</small>':''}
    <div class="cw-day-actions"><button type="button" class="soft" data-cw="focus">${icon('timer',15)}现在开始专注</button>
      <button type="button" class="soft" data-cw="note">${icon('file-text',15)}写备忘录</button>
      ${choices.length ? '<button type="button" class="line" data-cw="batch">多选任务 · '+choices.length+'</button>' : ''}</div>
    ${healthSummary(parts)}
    <div class="cw-items">${list}</div>
    ${details(m.day,almanac(m.day),m.today)}`
}
