import { esc } from '../../shared/ui.js'
import { firstDay } from './calendar-time.js'

const labels={before_start:'尚未开始',ended:'已结束',future:'未来',non_plan:'休息',paused:'暂停',
  skipped:'已跳过',unrecorded:'未记录',done:'已达标',partial:'部分完成',contributed:'本周贡献',failed:'未达标'}

export function habitDayLabel({date,state,amount,recorded,unit,goal}) {
  return date+' '+labels[state]+(recorded?' '+amount+(unit || goal?.unit || ''):'')
}

function cell(day,selected) {
  const {date,state,completion} = day
  const hidden = date<firstDay || ['before_start','ended','future'].includes(state)
  const text = habitDayLabel(day)
  const level = Math.max(1,Math.min(4,Math.ceil(completion*4)))
  return `<button type="button" data-heat-date="${date}" data-cell="${state}" data-level="${level}"
    aria-label="${esc(text)}" title="${esc(text)}" aria-pressed="${date===selected}" tabindex="-1" ${hidden?'disabled':''}></button>`
}

function render(chart,days,selected,weeks,sunday) {
  // 接口返回周一到周日。按周日排版时只移动列边界，缺少的首尾位置不生成日期。
  const shift = sunday ? (days.at(-1).date===selected ? 6 : -1) : 0
  const start = days.length-weeks*7+shift
  const visible = Array.from({length:weeks*7},(_,i)=>days[start+i])
  let month='',last=-4,months=''
  for(let col=0;col<weeks;col++) {
    const d=(visible[col*7] || visible[col*7+1]).date
    const stamp=d.slice(0,7)
    if(month===stamp) continue
    const shortFirst = col===0 && visible[14].date.slice(0,7)!==stamp
    if(!shortFirst && col-last>=3 && col<weeks-1) {
      months+=`<span style="grid-column:${col+1}/span 2">${+stamp.slice(5)}月</span>`
      last=col
    }
    month=stamp
  }
  const first=visible.findIndex(d=>d && !['before_start','ended','future'].includes(d.state))
  const hint = first>=7*(weeks-4) ? '<small class="hh-start">'+visible[first].date+' 开始</small>' : ''
  chart.innerHTML=`<div class="hh-months" aria-hidden="true">${months}</div>${hint}
    <div class="hh-weekdays" aria-hidden="true">${[...(sunday?'日二四六':'一三五日')].map(day=>'<span>'+day+'</span>').join('')}</div>
    <div class="hh-cells" role="group" aria-label="近${weeks}周打卡记录">${visible.map(d=>d?cell(d,selected):'<span></span>').join('')}</div>`
  const target=chart.querySelector('[aria-pressed=true]:enabled') || chart.querySelector('button:enabled')
  if(target) target.tabIndex=0
}

function moveFocus(chart,target) {
  if(!target) return
  chart.querySelector('[data-heat-date][tabindex="0"]')?.setAttribute('tabindex','-1')
  target.tabIndex=0
  target.focus({preventScroll:true})
}

// 后台刷新通常只有一张卡有变化。比较实际显示的字段，避免序列化整段历史。
function sameHistory(days,previous) {
  return days===previous || days.length===previous.length && days.every((d,i)=>{
    const p=previous[i]
    return d.date===p.date && d.state===p.state && d.amount===p.amount && d.unit===p.unit &&
      d.completion===p.completion && d.recorded===p.recorded
  })
}

// 离开视口后保留图表尺寸，避免长列表同时常驻数千个交互节点。
export function heatmaps(host,signal) {
  const models=new Map()
  const preference = host.querySelector('#hh-sunday')
  const key = 'daybook.habits.sunday'
  try { preference.checked = localStorage.getItem(key)==='1' } catch { /* 隐私模式只保留本页设置。 */ }
  preference.addEventListener('change',()=>{
    try { localStorage.setItem(key,preference.checked?'1':'0') } catch { /* 仍可切换。 */ }
    for (const [row,model] of models) {
      model.weeks=0
      resize(row)
    }
  },{signal})
  function resize(row,width) {
    const model=models.get(row)
    if(!model) return
    const chart=row.querySelector('.hh-chart')
    width ??= model.width || chart.clientWidth
    if(!width) return
    const weeks=Math.min(24,Math.max(12,Math.floor((width-20)/17)))
    if(model.width!==width) {
      model.width=width
      chart.style.setProperty('--weeks',weeks)
      chart.style.setProperty('--square',(width-20-(weeks-1)*3)/weeks+'px')
    }
    if(model.visible && model.weeks!==weeks) {
      const focus=chart.contains(document.activeElement) && document.activeElement.dataset.heatDate
      render(chart,model.days,model.selected,weeks,preference.checked)
      model.weeks=weeks
      if(focus) moveFocus(chart,chart.querySelector('[data-heat-date="'+focus+'"]:enabled')||chart.querySelector('[tabindex="0"]'))
    }
  }
  const sizes=new ResizeObserver(entries=>entries.forEach(({target,contentRect})=>resize(target,contentRect.width)))
  const visibility=new IntersectionObserver(entries=>{
    for(const entry of entries) {
      const row=entry.target, model=models.get(row)
      if(!model) continue
      model.visible=entry.isIntersecting
      if(model.visible) resize(row)
      else if(!row.contains(document.activeElement)) {
        row.querySelector('.hh-chart').replaceChildren()
        model.weeks=0
      }
    }
  },{root:host,rootMargin:'760px 0px 480px'})
  host.addEventListener('keydown',event=>{
    const current=event.target.closest('[data-heat-date]')
    if(!current) return
    const steps={ArrowLeft:-7,ArrowRight:7,ArrowDown:1,ArrowUp:-1}
    if(!Object.hasOwn(steps,event.key)) return
    event.preventDefault()
    const buttons=current.parentNode.children
    const next=buttons[Array.prototype.indexOf.call(buttons,current)+steps[event.key]]
    if(!next?.matches('button:enabled')) return
    current.tabIndex=-1
    next.tabIndex=0
    next.focus()
  },{signal})
  signal.addEventListener('abort',()=>{sizes.disconnect();visibility.disconnect();models.clear()},{once:true})
  return {
    set(row,days,selected) {
      const prev=models.get(row)
      if(prev && selected===prev.selected && sameHistory(days,prev.days)) return
      models.set(row,{days,selected,visible:prev?.visible,weeks:0,width:prev?.width})
      if(!prev) {sizes.observe(row);visibility.observe(row)}
      else if(prev.visible) resize(row)
    },
    focus(row,date) {
      const model=models.get(row)
      if(!model) return
      model.visible=true
      resize(row)
      const target=row.querySelector('[data-heat-date="'+date+'"]:enabled')
      if(!target) return
      moveFocus(row,target)
      return true
    },
    remove(row) {sizes.unobserve(row);visibility.unobserve(row);models.delete(row)},
  }
}
