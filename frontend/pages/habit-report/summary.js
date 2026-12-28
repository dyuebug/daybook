import { esc, icon } from '../../shared/ui.js'
import { symbol, shade } from '../tasks/habits-view.js'
import { shortDay, trend } from '../health/trend.js'

const ranges = {today:'今天',yesterday:'昨天',week:'本周',lastWeek:'上周',month:'本月',lastMonth:'上月',year:'今年',lastYear:'去年',custom:'自定义'}
export const percent = n => n==null?'—':n+'%'
const state = {done:'已达标',partial:'部分完成',failed:'未达标',unrecorded:'未记录',skipped:'已跳过',
  non_plan:'无计划',future:'未来日期',contributed:'已贡献',paused:'已暂停',ended:'已结束',before_start:'尚未开始'}

export function dayLabel(day) {
  const text=state[day.state]||'无计划'
  return day.date+' · '+text+(day.planned?' · '+day.done+'/'+day.planned+' 项 · '+percent(day.completion):'')
}

function ring(n,label='') {
  return `<span class="hr-ring" aria-label="完成度 ${percent(n)}">
    <svg viewBox="0 0 100 100" aria-hidden="true"><circle cx="50" cy="50" r="45"/>
      ${n?`<circle cx="50" cy="50" r="45" pathLength="100" stroke-dasharray="${n} 100"/>`:''}</svg>
    <b>${percent(n)}</b>${label?'<small>'+label+'</small>':''}</span>`
}

function comparison({previous,completionDelta:delta,to,today}) {
  if (!previous) return ''
  const change=delta==null?'暂无可比数据':delta===0?'与上期持平':(delta>0?'上升 ':'下降 ')+Math.abs(delta)+' 个百分点'
  return `<div class="hr-compare"><div>上期完成度 ${percent(previous.summary.completion)} <b>${change}</b></div>
    <small>${to===today?'本期截至今天 · ':''}上期 ${previous.from} 至 ${previous.to}</small></div>`
}

function reportTools({range,prev,next}) {
  const period={week:'week',lastWeek:'week',month:'month',lastMonth:'month'}[range]
  const nav=(key,title,date)=>`<button data-hr="${key}" aria-label="${title}" ${date?'':'disabled'}>${icon('chevron-'+(key==='prev'?'left':'right'),17)}</button>`
  return `<div class="hr-row hr-tools">
    <div class="hr-periods">${period?nav('prev','上一期',prev):''}
      <button data-report="week" aria-pressed="${period==='week'}">周报</button>
      <button data-report="month" aria-pressed="${period==='month'}">月报</button>
      ${period?nav('next','下一期',next):''}</div>
    <button data-hr="export" aria-expanded="false" aria-controls="hr-export">导出</button>
    </div><div id="hr-export" hidden></div>`
}

function summaryCard(data) {
  const {from,to,range,summary:s,today}=data
  const history=to<today && ['week','month'].includes(range)
  const title=history?(range==='week'?'历史周报':'历史月报'):ranges[range]
  const settled=s.settled
  const caption=!s.planned?'这段时间没有安排习惯':s.done===s.planned?'全部达标，做得好！':
    s.done?'每次坚持都算数':'从一件小事开始'
  const options=(history?`<option selected disabled value="history">${title}</option>`:'')+
    Object.entries(ranges).map(([key,label])=>`<option value="${key}" ${!history && key===range?'selected':''}>${label}</option>`).join('')
  return `<section class="hr-panel hr-summary">
    <div class="hr-hero"><div>
      <label class="hr-picker">${icon('calendar-days',16)}<span>${title}</span>${icon('chevron-down',14)}
        <select data-hr-range aria-label="统计周期">${options}</select></label>
      <h2>${caption}</h2>
      <span>${from}${from===to?'':' 至 '+to}</span>
    </div>${ring(s.completion,'总体完成度')}</div>
    <form id="hr-custom" ${range==='custom'?'':'hidden'}>
      <label>开始日期<input type="date" required name="from" min="1900-01-01" max="${today}" value="${from}"></label>
      <label>结束日期<input type="date" required name="to" min="1900-01-01" max="${today}" value="${to}"></label>
      <button type="submit" class="soft">查询</button></form>
    ${reportTools(data)}
    <div class="hr-totals">
      <div><b>${s.done}</b>已达标</div><div><b>${s.planned}</b>计划期数</div>
      <div><b>${percent(s.rate)}</b>完全达标率</div>
    </div>
    ${comparison(data)}
    <details class="hr-method"><summary>${icon('circle-help',14)} 统计说明与已结算进度</summary>
      <p>总体完成度取每个计划期完成度的平均值，单期最高计 100%。完全达标率只计算达标的计划期。每日目标按天、每周目标按周统计。</p>
      <p>限制型和戒除型习惯需有记录且不超过上限才算达标。当天为 0 也要确认，未记录不算达标。</p>
      <p>周目标归入首个有效计划日所在的区间。选择今天可查看本周实时进度。</p>
      <p>已结算 ${settled.planned} 期，达标 ${settled.done} 期，平均完成度 ${percent(settled.completion)}。进行中 ${settled.inProgress} 期，过渡周 ${settled.transition} 个。</p>
    </details>
  </section>`
}

function habit(h) {
  const check=h.planned>0 && h.done===h.planned
  return `<a class="hr-item" data-hr-item="${h.id}" href="#habit/${h.id}" style="--tone:${shade(h.color)}">
    ${symbol(h)}<span class="hr-name"><strong>${esc(h.name)}${check?icon('circle-check',16):''}</strong>
      <small>${h.archived?'已归档 · ':''}${h.planned?'达标 '+h.done+' / '+h.planned+' '+esc(h.unit):'本期无计划'}</small>
    </span>${ring(h.completion)}</a>`
}

function category(c) {
  return `<div class="hr-category"><div><strong>${esc(c.name||'未分类')}</strong>
    <small>达标 ${c.done} / ${c.planned}</small><b>${percent(c.completion)}</b></div>
    <div class="hr-track"><i style="width:${c.completion??0}%"></i></div></div>`
}

function daily(days) {
  if (!days.some(d=>d.planned)) return '<p class="hr-empty">这段时间还没有计划日</p>'
  const bars=days.map(d=>`<button type="button" data-bar="${d.date}" title="${dayLabel(d)}" aria-label="${dayLabel(d)}">
    <span class="hr-column" data-state="${d.state}"><i style="height:${d.completion??0}%"></i></span>
    <small>${shortDay(d.date)}</small></button>`).join('')
  return `<div class="hr-graph"><div class="hr-scale"><span>100%</span><span>50%</span><span>0%</span></div>
    <div class="hr-bars">${bars}</div></div>
    <output class="hr-day-text">${dayLabel(days.at(-1))}</output>
    <small>每日按当天贡献展示。周目标的达标情况见各习惯统计。</small>`
}

function weekdays(values) {
  return `<section class="hr-panel"><h2>星期分布</h2><div class="hr-weekdays">${values.map((d,i)=>
    `<div><small>周${'一二三四五六日'[i]}</small><b>${percent(d.completion)}</b>
      <div class="hr-track"><i style="width:${d.completion??0}%"></i></div></div>`).join('')}</div>
    <small>按计划日贡献统计，横线表示无计划。</small></section>`
}

export function summary(data) {
  return `${summaryCard(data)}
    <div class="hr-columns">
      <section class="hr-panel"><h2>各习惯完成度</h2>
        ${data.items.map(habit).join('')||'<p class="hr-empty">还没有习惯，<a href="#habit">去添加一个</a></p>'}</section>
      <div><section class="hr-panel"><h2>每日完成趋势</h2>${daily(data.days)}</section>
        ${weekdays(data.weekdays)}
        <section class="hr-panel"><h2>分类统计</h2>
          ${data.categories.map(category).join('')||'<p class="hr-empty">暂无分类数据</p>'}</section></div>
    </div>
    <section class="hr-panel hr-health" aria-label="健康数据趋势"></section>
    <section class="hr-panel hr-mood" aria-label="心情趋势" hidden></section>`
}

export function moodChart(data) {
  if (!data.mood) return ''
  const m=data.metrics.find(v=>v.code===data.moodMetric)
  return `<h2>心情趋势</h2>${trend({...data,summary:data.mood},m)}
    <a class="hr-open" href="#health/${esc(m.code)}">查看心情记录 ${icon('arrow-up-right',15)}</a>`
}

export function healthChart(data) {
  const visible=data.metrics.filter(m=>m.code!==data.moodMetric)
  if (!visible.length) return '<h2>健康趋势</h2><a href="#health">暂无可见健康指标，前往健康管理</a>'
  const m=visible.find(m=>m.code===data.metric)
  const options=visible.map(v=>`<option value="${esc(v.code)}" ${v===m?'selected':''}>${esc(v.name)}</option>`).join('')
  return `<div class="hr-row"><h2>健康趋势</h2>
      <select aria-label="健康指标" data-hr-metric>${options}</select></div>
    ${trend(data,m)}<a class="hr-open" href="#health/${esc(m.code)}">查看${esc(m.name)}记录 ${icon('arrow-up-right',15)}</a>`
}
