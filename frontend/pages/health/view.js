import { esc, icon } from '../../shared/ui.js'
import { cn } from '../../shared/dates.js'
import { moodFace, moodLabels } from '../../shared/mood.js'
import { sleepTimes } from '../tasks/habit-measurements.js'
import { number, reading, trend, targetText } from './trend.js'

const looks = new Map([
  ['water',['glass-water','#287fd1']],['sport',['activity','#149275']],['weight',['scale','#bd547d']],
  ['bloodPressure',['heart-pulse','#d65a55']],['steps',['footprints','#c4712a']],['sleep',['moon','#805ec6']],
  ['height',['person-standing','#339496']],['bodyFat',['scale','#b77c26']],['heartRate',['heart-pulse','#d65a55']],
  ['distance',['bike','#198674']],['med',['pill','#7770c6']],['kcal',['flame','#d07338']],
])
const look = key => looks.get(key) || ['chart-no-axes-combined','#28856c']
const control = (action,label,glyph,style='',detail='') =>
  `<button type="button" data-hp="${action}" class="${style}"${detail?' aria-label="'+esc(label+' '+detail)+'"':''}>${glyph?icon(glyph,16):''}${esc(label)}</button>`
const linkToOld = key=>['med','water','weight','sport'].includes(key) ? `<a href="#${key}">原记录列表${icon('arrow-up-right',15)}</a>`:''

function todayCard(m,data) {
  const [glyph,color]=look(m.code)
  const v=data.overview[m.code]
  const amount=m.code==='med' && v.count ? v.amount+' / '+v.count :
    m.code==='sleep' && v.amount!=null ? Math.floor(v.amount/60)+'时'+String(v.amount%60).padStart(2,'0') :
    reading(v.amount,v.secondary).replace(' / ','/')
  const unit=m.code==='sleep' && v.amount!=null?'分':m.unit
  return `<button type="button" class="hp-card" data-hp-metric="${esc(m.code)}" aria-pressed="${m.code===data.metric}" style="--tone:${color}">
    <span>${icon(glyph,17)}<span title="${esc(m.name)}">${esc(m.name)}</span></span>
    <strong>${esc(amount)}${v.amount==null?'':`<small>${esc(unit)}</small>`}</strong>
    </button>`
}

function moodRow(data,m) {
  if (!m) return ''
  const {amount}=data.overview[m.code]
  const face=amount==null?icon('cloud-sun',23):moodFace(amount,27)
  const label=amount==null?'今天心情如何？':'心情 · '+moodLabels[amount-1]+' '+amount+'分'
  return `<div class="hp-mood">
    <button type="button" data-hp-metric="${esc(m.code)}" aria-pressed="${m.code===data.metric}" aria-label="${esc(label)}，查看心情趋势与历史">
      ${face}${esc(label)}${icon('chevron-right',15)}
    </button>
    ${control('noteMood','记心情','plus')}
  </div>`
}

function overview(data,expanded) {
  const primary = [...looks.keys()].slice(0,6)
  const visible = data.metrics.filter(m=>!m.hidden)
  const top = primary.map(code=>visible.find(m=>m.code===code)).filter(Boolean)
  const mood = visible.find(m=>m.code===data.moodMetric)
  const extra = visible.filter(m=>!primary.includes(m.code) && m!==mood)
  const hidden=data.metrics.filter(m=>m.hidden)
  const shown = expanded || extra.some(m=>m.code===data.metric) || hidden.some(m=>m.code===data.metric)
  return `<section class="hp-overview">
    <div class="hp-bar"><h2>今日概览</h2><small>${cn(data.today)}</small></div>
    <div class="hp-cards">${top.map(m=>todayCard(m,data)).join('')}</div>
    ${moodRow(data,mood)}
    <details class="hp-more" ${shown?'open':''}><summary>更多指标与设置 ${icon('chevron-down',15)}</summary>
      <div class="hp-cards">${extra.map(m=>todayCard(m,data)).join('')}</div>
      <div class="hp-links">${control('custom','自定义指标','plus','soft')}
      ${hidden.map(m=>`<button type="button" data-hp-metric="${m.code}">${esc(m.name)}（已隐藏）</button>`).join('')}</div>
    </details>
  </section>`
}

function rangePicker(data,span) {
  const presets=[['1','今日'],['7','近 7 天'],['30','近 30 天'],['custom','自定义']]
  return `<div class="hp-ranges" role="group" aria-label="统计区间">${presets.map(([value,label])=>
    `<button type="button" data-span="${value}" aria-pressed="${span===value}">${label}</button>`).join('')}</div>
    <form id="hp-range" ${span==='custom'?'':'hidden'}>
      <div class="hp-shortcuts">${control('week','本周','')+control('month','本月','')}</div>
      <label>从<input required name="from" type="date" min="1900-01-01" max="9998-12-31" value="${data.from}"></label>
      <label>至<input required name="to" type="date" min="1900-01-01" max="9998-12-31" value="${data.to}"></label>
      <button class="soft" type="submit">查询</button>
    </form>`
}

function historyRow(r,m,isMood) {
  let value=reading(r.amount,r.secondary)+' '+r.unit
  const desc=[]
  if (isMood) {
    value=moodLabels[r.amount-1]+' · '+value
  } else if (r.metric==='med') {
    value=r.title+' '+r.tag
    desc.push(r.done?'已服用':r.remind?'待服用 · 站内提醒':'未服用')
  } else if (r.metric==='sport') {
    desc.push(r.title,r.distance && number(r.distance)+' km',r.kcal && number(r.kcal)+' kcal')
    if (m.code==='distance' || m.code==='kcal') {
      desc.splice(1,2,number(r.amount)+' 分钟')
      value=number(r[m.code])+' '+m.unit
    }
  } else if (r.metric==='sleep') {
    const {start,end,locked}=sleepTimes(r)
    desc.push(start.join(' ')+' → '+end.join(' ')+(locked?' UTC':''))
  }
  if (r.bmi!=null) desc.push('BMI '+number(r.bmi))
  desc.push(r.body)
  const detail=[r.date,r.time,value].filter(Boolean).join(' ')
  return `<article class="hp-record" data-hp-id="${r.id}">
    ${isMood?moodFace(r.amount,30):''}
    <div><b>${esc(value)}</b><small>${esc(r.date)}　${esc(r.time||'时间未知')}</small>
      ${desc.some(Boolean)?'<p>'+esc(desc.filter(Boolean).join(' · '))+'</p>':''}</div>
    ${control('edit','编辑','','',detail)+control('delete','删除','','hp-delete',detail)}
  </article>`
}

function history(data,m,offset) {
  const rows = data.items.map(r=>historyRow(r,m,m.code===data.moodMetric)).join('')
  return `<section class="hp-history">
    <div class="hp-bar"><h2>历史记录</h2>${linkToOld(m.code)}</div>
    <small>${data.from} 至 ${data.to} · ${data.summary.count} 笔</small>
    ${rows||'<p class="hp-quiet">这段时间还没有记录。<br>可调整日期或在上方添加记录。</p>'}
    ${offset||data.more?`<div class="hp-pages">${offset?control('prev','上一页','chevron-left'):''}
      ${data.more?control('next','下一页','chevron-right'):''}</div>`:''}
  </section>`
}

function linked(links,m) {
  if (m.code==='med') return '<small>用药保留原有服用状态与站内提醒，独立管理。</small>'
  const rows=links.map(h=>{
    const d=h.day
    const state=!d.planned?'非计划日':d.done?'已达标':'待完成'
    const text=d.goal.kind==='weekly'?'本周 '+number(d.progress)+' / '+number(d.goal.target)+' 次':
      h.mode==='exists'?'有记录即打卡':number(d.amount)+' / '+number(d.goal.target)+' '+d.goal.unit
    return `<a href="#habit/${h.id}"><b>${esc(h.name)}</b><span>${esc(text)} · ${state}</span>${icon('chevron-right',16)}</a>`
  }).join('')
  return `<div class="hp-habits">
    <div class="hp-bar">${icon('link-2',16)}<strong>今日关联习惯</strong><a href="#habit">管理习惯 ${icon('arrow-up-right',15)}</a></div>
    ${rows||'<small>打开习惯详情，选择「关联健康指标」即可用测量打卡。</small>'}
  </div>`
}

export function dashboard(data,span,offset,expanded) {
  const m=data.metrics.find(m=>m.code===data.metric)
  const [glyph,color]=m.code===data.moodMetric?['cloud-sun','#bc7941']:look(m.code)
  const target=targetText(m)
  return `${overview(data,expanded)}
    <div class="hp-split" style="--tone:${color}">
      <section class="hp-analysis">
        <div class="hp-bar hp-title"><span>${icon(glyph,22)}</span><h2 title="${esc(m.name)}">${esc(m.name)}</h2>
          ${control('goal','目标设置','target')}</div>
        <div class="hp-actions">
          ${m.code==='water'?control('drink','今天 +250 mL','','soft'):''}
          ${control('add',m.code==='med'?'记录用药':m.code==='sport'?'记录运动':'新增记录','plus','primary')}
        </div>
        ${target?`<p class="hp-target">${m.aggregation==='pair'?'收缩压':'个人'}目标　${esc(target)} ${esc(m.unit)}</p>`:''}
        ${rangePicker(data,span)}
        ${trend(data,m)}
        ${linked(data.linkedHabits,m)}
      </section>
      ${history(data,m,offset)}
    </div>`
}
