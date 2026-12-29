import { api } from '../../shared/api.js'
import { add } from '../../shared/dates.js'
import { field } from '../../shared/forms.js'
import { esc } from '../../shared/ui.js'
import { ensureScope } from './knowledge.js'
import { validDay, viewDays, windowFor } from './range.js'
import { priorityNames } from './task-panel.js'
import { action } from './source-dialog.js'

const visible = m => m.calendars.filter(c=>!m.hidden.includes(c.id))
const source = k => k==='finance' ? 'financeSummary' : k
const choice = (k,name) => `<option value="${esc(k)}">${esc(name)}</option>`
const filter = (name,title,items) => `<label>${title}<select name="${name}">${items.map(([k,v])=>choice(k,v)).join('')}</select></label>`
const kind = {planned:'计划',actual:'实际',deadline:'截止',target:'目标',preview:'预览'}
const zone = m => m.zone==='Local' ? '服务器本地时间' : m.zone

export function searchCalendar(dialog,m,open) {
  const days = (m.mode==='year' ? viewDays('month',m.day) : m.days).filter(Boolean)
  const calendars = visible(m)
  const layers = m.layers.filter(k=>k!=='event' || calendars.length)
  const heading = '<small>仅检索已显示图层的标题，最多 42 天。金额与正文不参与搜索。</small>'
  if (!layers.length) return dialog.open('日历搜索','<p>请先选择日历或业务图层。</p>')
  const body = heading + '<form class="cw-search">' +
    field('keyword','标题关键词','','search','maxlength="200" placeholder="输入关键词，或留空筛选"') +
    '<div class="cw-pair">' + field('from','开始日期',days[0],'date','required') +
    field('to','结束日期',days.at(-1),'date','required') + '</div>' +
    filter('source','来源',[['','全部可见来源'],...layers.map(k=>[k,m.labels[k]])]) +
    '<details><summary>更多筛选</summary>' +
    (calendars.length ? filter('calendar','原生日历',[['','全部可见日历'],...calendars.map(c=>[c.id,c.name])]) : '') +
    '<div class="cw-pair">' +
    filter('status','状态',[['','全部'],['busy','忙碌'],['free','空闲'],['pending','待完成'],['done','已完成']]) +
    filter('priority','任务优先级',[['','全部'],...[0,1,2,3].map(i=>[String(i),priorityNames[i]])]) +
    filter('allDay','全天区',[['','不限'],['yes','全天'],['no','非全天']]) +
    filter('recurring','重复',[['','不限'],['yes','重复'],['no','单次']]) + '</div>' +
    field('color','颜色','','text','placeholder="#235689" pattern="#[a-fA-F0-9]{6}"') +
    '</details><button class="primary" type="submit">搜索</button></form>' +
    '<div class="cw-hits" aria-live="polite"></div>'
  const d = dialog.open('日历搜索',body,{more:()=>run(next)})
  if (!d) return
  const form=d.find('form'), fields=form.elements, hits=d.find('.cw-hits')
  let next='', request, rows=[]
  function reset() {
    request?.abort()
    next=''
    rows=[]
    hits.replaceChildren()
    d.message('')
  }
  d.signal.addEventListener('abort',()=>request?.abort(),{once:true})
  form.addEventListener('input',reset,{signal:d.signal})
  form.addEventListener('submit',e=>{e.preventDefault();run('')},{signal:d.signal})
  form.addEventListener('keydown',e=>{if (e.key==='Enter' && e.isComposing) e.preventDefault()},{signal:d.signal})
  hits.addEventListener('click',e=>{
    const row=rows[e.target.closest('[data-hit]')?.dataset.hit]
    if (row) { d.close(); open(row) }
  },{signal:d.signal})
  async function run(after) {
    if (!after) reset()
    const {from,to,source:selected,calendar,keyword,status,priority,allDay,recurring,color}=fields
    if (!validDay(from.value) || !validDay(to.value) || to.value<from.value || add(from.value,41)<to.value)
      return d.message('请选择连续 1 至 42 天。')
    const sources=(selected.value?[selected.value]:layers).map(source)
    const input={instance:m.instance,zone:m.prefs.timezone,from:from.value,until:add(to.value,1),sources:sources.join(','),
      calendarIds:calendar?.value || calendars.map(c=>c.id).join(','),keyword:keyword.value,status:status.value,color:color.value,after}
    if (priority.value) input.priority=Number(priority.value)
    for (const f of [allDay,recurring]) if (f.value) input[f.name]=f.value==='yes'
    request?.abort()
    const {signal}=request=new AbortController()
    d.message('正在搜索…')
    try {
      if (sources.includes('knowledge')) await ensureScope(signal)
      if (signal.aborted) return
      const data=await api('calendar/search',input,undefined,signal)
      if (!d.current() || signal.aborted) return
      if (data.instance!==m.instance) throw new Error('数据已切换，请重新打开日历。')
      next=data.next
      d.find('[data-source-action="more"]')?.remove()
      const offset=rows.length
      rows.push(...data.results)
      hits.insertAdjacentHTML('beforeend',data.results.map((r,i)=>{
        const label=m.labels[r.source==='financeSummary'?'finance':r.source]
        return `<button type="button" data-hit="${offset+i}"><small>${esc([r.day,r.start?.slice(11,16)||r.clock,label,kind[r.timeKind]].filter(Boolean).join(' · '))}</small><span>${esc(r.title)}</span></button>`
      }).join('')+(next?action('more','加载更多'):''))
      d.message((data.complete?'':'部分图层不可用。')+(rows.length?'已显示 '+rows.length+' 条':'未找到符合条件的条目'))
    } catch(e) { if (!signal.aborted) d.message(e.message) }
  }
}

const duration = sec => [Math.floor(sec/3600)+'小时',Math.floor(sec%3600/60)+'分',sec%60+'秒']
  .filter(s=>!s.startsWith('0')).join('') || '0分'
function times(slots) {
  return slots.map(({start,end})=>{
    const same=start.slice(19)===end.slice(19)
    const stamp=s=>s.slice(11,s.slice(17,19)==='00'?16:19)+(same?'':s.slice(19))
    return stamp(start)+'–'+(start.slice(0,10)===end.slice(0,10)?'':'次日 ')+stamp(end)
  }).join('、') || '无'
}
function report(m,r,days) {
  const t=r.totals
  const detail=visible(m).filter(c=>r.byCalendar[c.id]).map(c=>esc(c.name)+' '+duration(r.byCalendar[c.id]))
  if (r.layers.task) detail.push('任务执行块 '+duration(r.taskSeconds))
  const focus=r.layers.focus ? '实际专注 '+duration(t.focusSeconds) : '实际专注图层已关闭'
  const end=days.at(-1)>r.reviewToday?r.reviewToday:days.at(-1)
  const review=end>=days[0]?'#insights/'+days[0]+'/'+end:'#insights'
  return `<p>${days[0]}${days.length>1?' 至 '+days.at(-1):''} · ${esc(zone(m))}</p>
    <div class="ct-plan"><strong>计划 ${duration(t.plannedSeconds)} · ${focus}</strong>
      <span>${detail.join(' · ') || '无定时计划'}</span>
      <span>忙碌 ${duration(t.busySeconds)} · 冲突 ${duration(t.conflictSeconds)}</span>
      <span>工作时间 ${duration(t.workSeconds)} · 空闲 ${duration(t.freeSeconds)}</span>
      ${r.layers.task?'<span>相关任务当前已完成 '+r.doneCount+' / '+r.taskCount+'</span>':''}
      ${r.layers.habit?'<span>已到期习惯目标达标 '+r.habitDone+' / '+r.habits+'（周目标按周）</span>':''}
    </div>
    <small>只分析可见日历和启用的图层。计划按定时条目相加，忙碌时段取并集，全天忙碌只占工作时间。专注按实际记录单列。</small>
    ${r.days.map(day=>`<section class="cw-slots">
      <strong>${day.date}</strong><div>空闲 · ${day.workSeconds?times(day.free):'非工作时间'}</div>
      <div>冲突 · ${times(day.conflicts)}</div></section>`).join('')}
    <div class="ct-actions"><a class="soft" href="${review}">效率复盘</a></div>
    <small>复盘按任务时区，${end<days[0]?'所选日期尚未到来，将打开常用范围。':'统计至 '+end+'。'}</small>`
}

export function analyzeCalendar(dialog,m,get) {
  const calendarIds=visible(m).map(c=>c.id).join(',')
  const sources=m.layers.filter(k=>['task','event','habit','focus'].includes(k))
  if (!calendarIds && !sources.includes('task')) return dialog.open('时间分析','<p>请先选择日历或待办图层。</p>')
  const d=dialog.open('时间分析','<div class="ct-actions">'+action('day','当日')+action('week','本周')+
    '</div><div class="cw-report" aria-live="polite"></div>',{day:()=>show('day'),week:()=>show('week')})
  if (!d) return
  let seq=0
  async function show(mode) {
    const current=++seq, days=viewDays(mode,m.day).filter(Boolean)
    for (const k of ['day','week']) d.find('[data-source-action="'+k+'"]').disabled=k===mode
    d.find('.cw-report').textContent='正在计算…'
    try {
      const r=await get('analysis',{...windowFor(days),zone:m.prefs.timezone,sources:sources.join(','),calendarIds},d.signal)
      if (d.current() && seq===current) d.find('.cw-report').innerHTML=report(m,r,days)
    } catch(e) {
      if (d.current() && seq===current) {
        d.find('.cw-report').textContent=e.message
        d.find('[data-source-action="'+mode+'"]').disabled=false
      }
    }
  }
  show(m.mode==='week'?'week':'day')
}
