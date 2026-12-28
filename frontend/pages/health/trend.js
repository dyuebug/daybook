import { add, diff } from '../../shared/dates.js'
import { esc, icon } from '../../shared/ui.js'
import { moodLabels } from '../../shared/mood.js'

const format = new Intl.NumberFormat('zh-CN',{maximumFractionDigits:3})
export const number = n => n==null?'—':format.format(n)
export const shortDay = day => day.slice(5).replace('-','/')
export function reading(value,secondary,delta=false) {
  const print = v => (delta && v>0?'+':'')+number(v)
  return print(value)+(secondary==null?'':' / '+print(secondary))
}

export function targetText(m) {
  if (m.trend==='range') return number(m.minimum)+' – '+number(m.maximum)
  if (m.trend==='higher' && m.minimum!=null) return '≥ '+number(m.minimum)
  if (m.trend==='lower' && m.maximum!=null) return '≤ '+number(m.maximum)
  return ''
}

const statNames = {latest:'最近值',change:'较前次',average:'平均值'}
export function trend(data,m) {
  const {summary:s,from,to} = data
  const mood = m.code===data.moodMetric
  const daily = ['sum','sleep','med'].includes(m.aggregation)
  const pair = m.aggregation==='pair'
  const target = targetText(m)
  const stats = Object.entries(statNames).map(([k,label])=>{
    if (daily) label = {latest:'最近日合计',change:'较前一记录日',average:'记录日均'}[k]
    if (mood && k==='latest' && s.latest!=null) label+=' · '+moodLabels[s.latest-1]
    return `<div><small>${label}</small><b data-stat="${k}">${reading(s[k],s[k+'Secondary'],k==='change')}</b></div>`
  }).join('')
  const points = s.points || []
  return `<div class="hp-stats">${stats}</div>
    <div class="hp-chart">${points.length?plot(points,from,to,m,mood):'<p class="hp-quiet">这个区间还没有记录</p>'}</div>
    <div class="hp-legend">
      <span>${daily?'按日合计':'每日均值'} · ${esc(m.unit)}</span>
      ${pair?'<span class="hp-pair">收缩压</span><span class="hp-pair">舒张压</span>':''}
      ${target?'<span>个人'+(pair?'收缩压':'')+'目标 '+esc(target)+'</span>':''}
    </div>
    ${points.length?`<p class="hp-extremes">${s.days} 天 · ${s.count} 笔　最低 ${reading(s.minimum,s.minimumSecondary)}　最高 ${reading(s.maximum,s.maximumSecondary)}</p>`:''}
    <small>${daily?'无记录日不按零计入平均。':'最近值、变化及平均按区间内的逐笔测量计算。'}${pair?'两项数值分别统计。':''}</small>`
}

function plot(points,from,to,m,mood) {
  const pair = m.aggregation==='pair'
  const values = points.flatMap(p=>pair?[p.amount,p.secondary]:[p.amount])
  const guides = targetText(m) && !pair ? [m.minimum,m.maximum].filter(v=>v!=null) : []
  const low = Math.min(...values,...guides), high = Math.max(...values,...guides)
  const pad = Math.max((high-low)*.15, high*.025, .01)
  const base = mood?1:m.aggregation==='sum'?0:Math.max(0,low-pad)
  const top = mood?5:Math.max(high+pad,base+.01)
  const range = diff(to,from)
  const x = p => range?6+88*diff(p.date,from)/range:50
  const y = v => 94-(v-base)/(top-base)*88
  const ticks = (mood?[5,4,3,2,1]:[top,(top+base)/2,base]).map(v=>
    `<span class="hp-tick" style="top:${y(v)}%">${number(+v.toPrecision(4))}</span>`).join('')
  const lines = guides.map(v=>`<line class="hp-guide" x1="0" y1="${y(v)}" x2="100" y2="${y(v)}"/>`).join('')
  // 日期定位用 UTC 日差。空缺处断线，避免把未记录的日期误画成连续测量。
  const series = key => {
    const parts=[]
    for (const [i,p] of points.entries()) {
      if (!i || diff(p.date,points[i-1].date)>1) parts.push([])
      parts.at(-1).push(x(p)+','+y(p[key]))
    }
    return parts.filter(part=>part.length>1).map(part=>
      `<polyline class="hp-line ${key}" points="${part.join(' ')}"/>`).join('')
  }
  const description=p=>esc(p.date+' · '+reading(p.amount,p.secondary)+' '+m.unit+' · '+p.count+' 笔')
  const dots=points.map((p,i)=>{
    const second=pair?`<i class="secondary" style="top:${y(p.secondary)}%"></i>`:''
    const text=description(p)
    return `<button type="button" data-point="${i}" style="left:${x(p)}%" tabindex="${i===points.length-1?'0':'-1'}" aria-label="${text}" title="${text}">
      <i style="top:${y(p.amount)}%"></i>${second}</button>`
  }).join('')
  const labels = range?[from,...(range>=6?[add(from,Math.floor(range/2))]:[]),to]:[from]
  return `<div class="hp-plot" style="--point-width:${Math.min(12,88/(range+1))}%;--dot:${range>80?3:range>31?5:8}px">
    ${ticks}<svg viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">${lines}${series('amount')}${pair?series('secondary'):''}</svg>${dots}
    <div class="hp-axis">${labels.map(d=>'<span>'+shortDay(d)+'</span>').join('')}</div>
    </div><div class="hp-point-nav">
      ${points.length>1?`<button type="button" data-step="-1" aria-label="上一记录日">${icon('chevron-left',17)}</button>`:''}
      <div class="hp-point-info" aria-live="polite">${description(points.at(-1))}</div>
      ${points.length>1?`<button type="button" data-step="1" aria-label="下一记录日" disabled>${icon('chevron-right',17)}</button>`:''}
    </div>`
}

export function selectPoint(el,step=0) {
  const chart=el.closest('.hp-chart')
  const previous=chart.querySelector('[data-point][tabindex="0"]')
  const points=chart.querySelectorAll('[data-point]')
  const point=step?points[Number(previous.dataset.point)+step]:el
  if (!point) return
  previous.tabIndex=-1
  point.tabIndex=0
  chart.querySelector('.hp-point-info').textContent=point.title
  for (const arrow of chart.querySelectorAll('[data-step]')) {
    arrow.disabled=!points[Number(point.dataset.point)+Number(arrow.dataset.step)]
  }
  if (!el.dataset.step || el.disabled) point.focus({preventScroll:true})
}
