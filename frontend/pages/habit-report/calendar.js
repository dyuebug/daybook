import { esc, icon } from '../../shared/ui.js'
import { date } from '../../shared/dates.js'
import { days as weekdays, shade } from '../tasks/habits-view.js'
import { dayLabel } from './summary.js'

const periods={week:'周',month:'月',year:'年'}
const startColumn=day=>(date(day).getUTCDay()+6)%7+1
const weekRow='<div class="hr-week">'+weekdays.map(v=>'<span>'+v+'</span>').join('')+'</div>'

function filters(data,filter) {
  const choice=(key,label)=>`<option value="${esc(key)}" ${filter===key?'selected':''}>${esc(label)}</option>`
  const cats=data.categoryOptions.map(c=>choice('c:'+c,c||'未分类')).join('')
  const items=data.options.map(h=>choice('h:'+h.id,h.name+(h.archived?'（已归档）':''))).join('')
  return `<div class="hr-row hr-filters"><div class="hr-periods">
    ${Object.entries(periods).map(([key,label])=>`<button data-period="${key}" aria-pressed="${key===data.range}">${label}</button>`).join('')}</div>
    <select data-hr-filter aria-label="筛选习惯">${choice('all','全部习惯')}
      ${cats?'<optgroup label="分类">'+cats+'</optgroup>':''}
      <optgroup label="习惯">${items}</optgroup></select></div>`
}

function stamp(d) {
  const from=d.from
  if (d.range==='year') return from.slice(0,4)+' 年'
  if (d.range==='month') return from.slice(0,4)+' 年 '+Number(from.slice(5,7))+' 月'
  return from.replaceAll('-','.')+' – '+(d.to.slice(0,4)===from.slice(0,4)?d.to.slice(5):d.to).replaceAll('-','.')
}

function cell(d,index,today) {
  const column=index?'':'grid-column:'+startColumn(d.date)+';'
  return `style="${column}--fill:${d.completion??0}%" data-hr-day="${d.date}" data-state="${d.state}"
    ${today===d.date?'aria-current="date"':''} title="${dayLabel(d)}"`
}

// 日历只定位服务器给出的自然日。状态、进度和连续单位均由 Go 提供。
function yearGrid(data) {
  const months=Array.from({length:12},()=>[])
  for (const d of data.days) months[Number(d.date.slice(5,7))-1].push(d)
  return '<div class="hr-year">'+months.map((list,i)=>{
    const month=data.from.slice(0,4)+'-'+String(i+1).padStart(2,'0')+'-01'
    return `<button type="button" data-month="${month}" ${month>data.today?'disabled':''} aria-label="查看${i+1}月">
      <strong>${i+1} 月</strong><span class="hr-grid" aria-hidden="true">
      ${list.map((d,k)=>`<i ${cell(d,k,data.today)}></i>`).join('')}</span></button>`
  }).join('')+'</div>'
}

export function dayDetail(d,id,today) {
  const link=id && d.date<=today && !['before_start','ended'].includes(d.state)?
    `<a href="#habit/${id}/${d.date}">查看当天记录 ${icon('chevron-right',15)}</a>`:''
  return '<span>'+dayLabel(d)+'</span>'+link
}

function detailed(data,id,selected) {
  const current=data.days.find(d=>d.date===selected)||data.days.find(d=>d.date===data.today)||data.days[0]
  if (!current) return '<p class="hr-empty">此区间没有可用日期</p>'
  return `${weekRow}<div class="hr-grid hr-detail">
    ${data.days.map((d,k)=>`<button ${cell(d,k,data.today)} aria-label="${dayLabel(d)}" aria-pressed="${current===d}">${+d.date.slice(-2)}</button>`).join('')}
    </div><output class="hr-day-text">${dayDetail(current,id,data.today)}</output>`
}

export function calendar(data,filter,selected) {
  const {streak:s,range}=data
  const item=data.options.find(h=>filter==='h:'+h.id)
  const id=item?.id
  const unit=esc(s.unit)
  const facts=[['current','当前连续'],['longest','最长连续'],['total','累计完成']]
  const hint=id?unit==='周'?'每周目标按达标周计连续，格子表示当日贡献。':'按计划日计算，休息日与跳过日不打断连续。':
    '按全勤日计算，完整周目标只在周日计入全勤。'
  return `<section class="hr-panel hr-streak" style="--tone:${shade(item?.color)}">
    ${filters(data,filter)}
    <div class="hr-totals">${facts.map(([k,label])=>`<div><b><span data-streak="${k}">${s[k]}</span><em>${unit}</em></b>${label}</div>`).join('')}</div>
    <small>截至 ${data.today}。${hint}</small>
    ${data.options.length?'':'<p class="hr-empty">还没有习惯，<a href="#habit">去添加一个</a></p>'}
  </section>
  <section class="hr-panel hr-calendar" style="--tone:${shade(item?.color)}">
    <div class="hr-pager">
      <button data-hr="prev" aria-label="上一个周期" ${data.prev?'':'disabled'}>${icon('chevron-left')}</button>
      <h2>${stamp(data)}</h2>
      <button data-hr="next" aria-label="下一个周期" ${data.next?'':'disabled'}>${icon('chevron-right')}</button>
      <button data-hr="today">今天</button>
    </div>
    <div class="hr-key"><span><i data-state="non_plan"></i>休息</span><span><i data-state="unrecorded"></i>未记录</span>
      <span><i data-state="partial" style="--fill:40%"></i>部分</span><span><i data-state="done"></i>达标</span>
      <span><i data-state="failed"></i>未达标</span>
      ${data.days.some(d=>d.state==='paused'||d.state==='skipped')?'<span><i data-state="skipped"></i>暂停或跳过</span>':''}</div>
    ${range==='year'?yearGrid(data):detailed(data,id,selected)}
    ${range==='year'?'<small>点月份查看每日记录。每行从周一开始，描边标出今天。</small>':''}
  </section>`
}
