import { esc, icon } from '../../shared/ui.js'
import { add, date, diff } from '../../shared/dates.js'
import { duration } from '../tasks/focus-time.js'

export const percent = (done,total) => total ? Number((100*done/total).toFixed(1))+'%' : '—'
export const blank = label => '<div class="ir-empty">'+esc(label)+'</div>'
export const arrow = icon('chevron-right',16)
export const ring = (done,total) => `<div class="ir-ring">
  <svg viewBox="0 0 104 104" aria-hidden="true"><circle cx="52" cy="52" r="44"/>
    <circle cx="52" cy="52" r="44" pathLength="100" stroke-dasharray="${total ? 100*done/total : 0} 100"/></svg>
  <strong>${percent(done,total)}</strong></div>`

export function dailyRows({from,to},rows) {
  const byDay = new Map(rows.map(row=>[row.date,row]))
  return Array.from({length:diff(to,from)+1},(_,i)=>{
    const day = add(from,i)
    return {created:0,completed:0,seconds:0,date:day,...byDay.get(day)}
  })
}

const x = (index,n) => n===1 ? 300 : 600*index/(n-1)
const keyLabel = {completed:'完成',created:'新增',seconds:'专注'}
const stamp = d => d.slice(5).replace('-','/')
const ticks = (rows,labels) => '<div class="ir-axis">'+labels.map(i=>'<span>'+esc(rows[i])+'</span>').join('')+'</div>'

// 坐标使用 UTC 自然日标签，时长由服务端按个人时区拆分。触控和键盘共用同一读数。
export function trend(rows,keys) {
  const focus = keys[0]==='seconds', n = rows.length
  const top = Math.max(0,...rows.map(r=>Math.max(...keys.map(k=>r[k]))))
  if (!top) return blank(focus?'所选期间没有有效专注记录':'所选期间没有可统计的任务记录')
  const scale = focus ? Math.max(1,Math.ceil(top/60))*60 : top
  const y = value=>144-134*value/scale
  const graph = keys.map(k=>{
    const points = rows.map((r,i)=>x(i,n)+','+y(r[k])).join(' ')
    const dots = n>31 ? '' : rows.map((r,i)=>`<circle cx="${x(i,n)}" cy="${y(r[k])}" r="3.6"/>`).join('')
    return `<g class="ir-${k}"><polyline points="${points}"/>${dots}</g>`
  }).reverse().join('')
  const labels = n===1?[0]:n<5?[0,n-1]:[0,Math.floor((n-1)/2),n-1]
  return `<div class="ir-trend">
    <div class="ir-key">${keys.map(k=>'<span class="ir-'+k+'">'+keyLabel[k]+'</span>').join('')}</div>
    <div class="ir-graph"><small>${focus?scale/60+' 分':scale+' 项'}</small>
      <svg viewBox="0 0 600 150" preserveAspectRatio="none" aria-hidden="true">
        <path d="M0 10 H600 M0 77 H600 M0 144 H600"/>${graph}
        <line y1="0" y2="147"/></svg>
      <input type="range" aria-label="选择趋势日期" min="0" max="${n-1}" value="${n-1}" step="1">
    </div>${ticks(rows.map(r=>stamp(r.date)),labels)}
    <div class="ir-reading" aria-live="polite"></div>
  </div>`
}

export function selectTrend(el,rows,keys,i) {
  if (!el) return
  const r = rows[i]
  const slider = el.querySelector('input')
  const line = el.querySelector('line')
  line.setAttribute('x1',x(i,rows.length))
  line.setAttribute('x2',x(i,rows.length))
  slider.value = i
  const values = keys.map(k=>keyLabel[k]+' '+(k==='seconds'?duration(r[k]):r[k]+' 项'))
  slider.setAttribute('aria-valuetext',[r.date,...values].join('，'))
  el.querySelector('.ir-reading').innerHTML = '<div class="ir-step">'+
    '<button data-step="-1" aria-label="前一天" '+(i?'':'disabled')+'>'+icon('chevron-left',16)+'</button>'+
    '<strong>'+r.date+'</strong><button data-step="1" aria-label="后一天" '+(i===rows.length-1?'disabled':'')+'>'+arrow+'</button></div>'+keys.map((k,j)=>
    k==='seconds' ? '<span>'+values[j]+'</span>' :
    `<button data-drill="${k}" data-day="${r.date}">${values[j]}${arrow}</button>`).join('')
}

export function bars(rows,unit,attrs=()=>'',format=v=>v+' 项') {
  if (!rows.length) return blank('所选期间暂无记录')
  const max = Math.max(1,...rows.map(row=>row[unit]))
  return '<div class="ir-bars">'+rows.map(row=>{
    const action = attrs(row), tag = action?'button':'div'
    const label = esc(row.name), value = format(row[unit])
    return `<${tag} ${action} class="ir-bar"><span>${label}</span><i><b style="width:${100*row[unit]/max}%"></b></i>
      <strong>${value}</strong>${action?arrow:''}</${tag}>`
  }).join('')+'</div>'
}

export function hours(values) {
  const max = Math.max(...values)
  if (!max) return blank('暂无有效专注时段')
  return `<div class="ir-hours">${values.map((seconds,i)=>
    `<button data-hour="${i}" aria-label="${i} 时 · ${duration(seconds)}" aria-pressed="${i===values.indexOf(max)}">
      <i style="height:${seconds*100/max}%"></i></button>`).join('')}</div>
    ${ticks(['0 时','6 时','12 时','18 时','24 时'],[0,1,2,3,4])}
    <div class="ir-hour-read"><select aria-label="选择专注小时">${values.map((_,i)=>
      '<option value="'+i+'" '+(i===values.indexOf(max)?'selected':'')+'>'+i+' 时</option>').join('')}</select>
      <span class="ir-hour-note" aria-live="polite">${hourNote(values,values.indexOf(max))}</span></div>`
}
export const hourNote = (values,i)=>i+' 时至 '+(i+1)+' 时 · '+duration(values[i])

export function heatmap(month,days,from,to) {
  const byDay = new Map(days.map(d=>[d.date,d.ids || []]))
  const start = month+'-01', skip = (date(start).getUTCDay()+6)%7
  const peak = Math.max(1,...days.map(d=>d.ids?.length || 0))
  let cells = '<span></span>'.repeat(skip)
  for (let day=start;day.startsWith(month);day=add(day,1)) {
    const n = byDay.get(day)?.length || 0, level = Math.ceil(n*4/peak)
    const outside = day<from || day>to
    cells += `<button data-heat="${day}" data-level="${level}" aria-label="${day} · ${outside?'区间外':n+' 个习惯有记录'}"
      ${outside?'disabled':''}>${Number(day.slice(8))}</button>`
  }
  return `<div class="ir-month">
    <button data-month="-1" aria-label="上个月" ${month<=from.slice(0,7)?'disabled':''}>${icon('chevron-left')}</button>
    <strong>${month.replace('-',' 年 ')} 月</strong>
    <button data-month="1" aria-label="下个月" ${month>=to.slice(0,7)?'disabled':''}>${arrow}</button>
    </div><div class="ir-heat">${[...'一二三四五六日'].map(d=>'<small>'+d+'</small>').join('')}${cells}</div>
    <small>颜色越深，当天有打卡记录的习惯越多，包含部分完成。点日期查看明细。</small>
    <div class="ir-day" aria-live="polite"></div>`
}
